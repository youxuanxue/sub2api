package service

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"

	"golang.org/x/sync/singleflight"
)

// UniversalRoutingResolver 解析“全能 Key”每个请求应落到的后端组。
//
// 流程（授权/计费见 docs/approved/universal-key-routing.md，候选规则见
// docs/approved/candidate-eligibility-ssot.md）：
//  1. 取 key 主人的权限跨度（GetAvailableGroups，带短 TTL 缓存，热路径命中 0 次 DB）；
//  2. 按入口端点形状（+ /antigravity 的 forcedPlatform）得到候选平台集合；
//  3. 在授权候选中用共享 evaluator 分别判断请求支持与当前容量，再按可用订阅优先、
//     同计费层健康容量优先、group.sort_order/id 选组。合法 converter 不受平台 hint 排除。
//
// 解析成功后，调用方（middleware.MaybeResolveUniversal）把请求“伪装”成绑定该后端组的
// 普通 key（替换 apiKey.Group/GroupID）；下游调度重新检查实时状态，计费使用已绑定组。
type UniversalRoutingResolver struct {
	lister availableGroupsLister
	ttl    time.Duration

	sf    singleflight.Group
	mu    sync.RWMutex
	cache map[int64]*spanCacheEntry

	// modelsProvider/supportProvider serve the compatibility path when no candidate
	// evaluator is wired. Production model-bearing requests use candidateEvaluator;
	// its errors do not fall back to these providers. All fields are guarded by mu.
	modelsProvider         availableModelsProvider
	supportProvider        groupModelSupportProvider
	subscriptionGate       subscriptionGroupUsability
	candidateEvaluator     groupCandidateEvaluator
	router                 *protocolrouter.Router
	candidateGateway       *GatewayService
	candidateOpenAI        *OpenAIGatewayService
	candidateSubscriptions *SubscriptionService
	autoRouter             *TKAutoRouter
}

// subscriptionGroupUsability 判断订阅型后端组此刻能否接请求。
// 到期、停用、日/周/月额度满都算不可用，解析器随后改走余额专属组。
type subscriptionGroupUsability interface {
	SubscriptionGroupUsable(ctx context.Context, userID int64, group *Group) (bool, error)
}

// availableGroupsLister 由 *APIKeyService 满足，给出某用户当前有权绑定的全部分组
// （公开组 + 专属授权 + 生效订阅）。新授权天然反映在结果里（受 TTL 限制最多滞后一个 TTL）。
type availableGroupsLister interface {
	GetAvailableGroups(ctx context.Context, userID int64) ([]Group, error)
}

type spanCacheEntry struct {
	groups  []Group
	expires time.Time
}

// ErrUniversalNoEntitledGroup 表示该全能 key 主人没有任何被授权的后端组能服务此端点/平台。
// middleware 据此按入口协议（anthropic/google/openai）写出对应形状的错误。
var ErrUniversalNoEntitledGroup = errors.New("universal key: no entitled backing group for this request")

// ErrUniversalUnsupportedModel means the request reached an authorized candidate
// span, but no candidate admits the requested model. This is a client request
// error, not transient routing capacity or an internal resolver failure.
var ErrUniversalUnsupportedModel = errors.New("universal key: unsupported model")

const (
	defaultUniversalSpanTTL = 30 * time.Second
	// 缓存超过该条目数时,写路径清扫已过期条目(界定内存,避免无界增长)。
	spanCacheSweepThreshold = 1024
	// TTL 抖动桶数(秒);把同批用户的过期时刻摊开到一个窗口内。
	spanCacheJitterBuckets = 17
)

// NewUniversalRoutingResolver 构造解析器（含进程内权限跨度缓存）。lister 一般是 *APIKeyService。
func NewUniversalRoutingResolver(lister availableGroupsLister) *UniversalRoutingResolver {
	return &UniversalRoutingResolver{
		lister: lister,
		ttl:    defaultUniversalSpanTTL,
		cache:  make(map[int64]*spanCacheEntry),
	}
}

// SetAvailableModelsProvider 后期注入「组可服务模型集」真值源(见 universal_routing_tk_serving.go)。
// 由 APIKeyService.SetUniversalAvailableModelsProvider 在 GatewayService 构造后调用。nil-safe。
func (r *UniversalRoutingResolver) SetAvailableModelsProvider(p availableModelsProvider) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.modelsProvider = p
	r.mu.Unlock()
}

// SetModelSupportProvider 后期注入 direct-scheduler 同口径的组模型+协议支持判定源。
// nil-safe; provider 取数未知时 Resolve 会退回 availableModelsProvider。
func (r *UniversalRoutingResolver) SetModelSupportProvider(p groupModelSupportProvider) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.supportProvider = p
	r.mu.Unlock()
}

// SetSubscriptionUsability 后期注入订阅可用性闸（SubscriptionService）。
// nil = 不检查，保持「持订阅优先」的旧行为（测试/未接线）。
func (r *UniversalRoutingResolver) SetSubscriptionUsability(g subscriptionGroupUsability) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.subscriptionGate = g
	r.mu.Unlock()
}

// providerSnapshot 取当前 provider(受 mu 保护读)。
func (r *UniversalRoutingResolver) providerSnapshot() (availableModelsProvider, groupModelSupportProvider) {
	r.mu.RLock()
	modelsProvider := r.modelsProvider
	supportProvider := r.supportProvider
	r.mu.RUnlock()
	return modelsProvider, supportProvider
}

// Resolve 返回该请求应落到的后端组。shape 为入口端点形状，model 为请求模型名（可空）。
// 先调用 WithRequest 传入实际请求；forcedPlatform 非空时只在该平台内解析。
func (r *UniversalRoutingResolver) Resolve(ctx context.Context, apiKey *APIKey, shape UniversalShape, model, forcedPlatform string) (*Group, error) {
	if r == nil || apiKey == nil {
		return nil, ErrUniversalNoEntitledGroup
	}
	if apiKey.IsUniversal() {
		ctx = WithUniversalKeyRouting(ctx)
	}
	span, err := r.span(ctx, apiKey.UserID)
	if err != nil {
		return nil, err
	}

	candidates := universalCandidatePlatforms(shape, forcedPlatform, spanHasMessagesDispatch(span), model)
	if _, routed := ProtocolRoutingRequest(ctx); routed && forcedPlatform == "" && shape == ShapeOpenAIChat {
		// Text eligibility is decided by Plan, including valid converters. Catalog
		// hints are only a degraded fallback and cannot exclude a proven route.
		candidates = append(candidates, PlatformAnthropic, PlatformGemini, PlatformAntigravity)
	}
	if len(candidates) == 0 {
		return nil, ErrUniversalNoEntitledGroup
	}
	candidateSet := make(map[string]struct{}, len(candidates))
	for _, p := range candidates {
		candidateSet[p] = struct{}{}
	}

	eligible := make([]Group, 0, len(span))
	for i := range span {
		g := span[i]
		if !g.IsActive() {
			continue
		}
		if isUniversalProbeGroup(g) {
			continue
		}
		if _, ok := candidateSet[g.Platform]; ok {
			if !universalGroupAllowsShape(g, shape) {
				continue
			}
			eligible = append(eligible, g)
		}
	}
	if len(eligible) == 0 {
		return nil, ErrUniversalNoEntitledGroup
	}

	r.mu.RLock()
	evaluate := r.candidateEvaluator
	r.mu.RUnlock()
	if evaluate != nil && model != "" {
		ctx = context.WithValue(ctx, ctxkey.UserID, apiKey.UserID)
		return r.pickCandidateBackingGroup(ctx, apiKey.UserID, eligible, model, shape, evaluate)
	}

	// Compatibility path for model-less or evaluator-less callers, including
	// capability discovery's separately constructed resolver. Provider filtering
	// and platform hints here are not the production candidate eligibility gate.
	if model != "" {
		if modelsProvider, supportProvider := r.providerSnapshot(); modelsProvider != nil || supportProvider != nil {
			served := make([]Group, 0, len(eligible))
			knownAll := true
			for i := range eligible {
				if supportProvider != nil {
					gid := eligible[i].ID
					serves, known := supportProvider(ctx, &gid, eligible[i].Platform, model, shape)
					if !known {
						knownAll = false
						continue
					}
					if serves {
						served = append(served, eligible[i])
					}
					continue
				}
				if groupServesModel(ctx, modelsProvider, eligible[i], model) {
					served = append(served, eligible[i])
				}
			}
			if !knownAll && modelsProvider != nil {
				served = served[:0]
				for i := range eligible {
					if groupServesModel(ctx, modelsProvider, eligible[i], model) {
						served = append(served, eligible[i])
					}
				}
				knownAll = true
			}
			if len(served) > 0 {
				eligible = served
			} else if knownAll {
				if hint := universalRequestPlatformHint(shape, model); hint != "" {
					return nil, ErrUniversalNoEntitledGroup
				}
			} else if hint := universalRequestPlatformHint(shape, model); hint != "" && modelsProvider != nil {
				return nil, ErrUniversalNoEntitledGroup
			}
		}
	}

	// 模型平台提示：若提示命中且跨度内有该平台的 eligible 组，仅在这些组里挑（偏向，
	// 非硬过滤——提示未命中则退回全体 eligible）。这样 openai-compat 形状下能把
	// grok-4→grok、gpt-5→openai、seedream→newapi 偏向到对的平台。
	if hint := universalRequestPlatformHint(shape, model); hint != "" {
		hinted := eligible[:0:0]
		for _, g := range eligible {
			if g.Platform == hint {
				hinted = append(hinted, g)
			}
		}
		if len(hinted) > 0 {
			eligible = hinted
		}
	}

	// Image-generation endpoints enforce groups.allow_image_generation after routing.
	// Without this gate the resolver can land on a newapi vendor group that serves
	// imagen/seedream but still has the column at default false (migration 134 only
	// backfilled openai/gemini/antigravity), yielding a confusing permission_error.
	if universalShapeRequiresImageGenerationEnabled(shape) {
		imageEligible := filterGroupsAllowImageGeneration(eligible)
		if len(imageEligible) == 0 {
			return nil, ErrUniversalNoEntitledGroup
		}
		eligible = imageEligible
	}

	return r.pickUsableBackingGroup(ctx, apiKey.UserID, eligible)
}

func (r *UniversalRoutingResolver) pickUsableBackingGroup(ctx context.Context, userID int64, eligible []Group) (*Group, error) {
	var evaluationErr error
	for len(eligible) > 0 {
		picked := pickUniversalBackingGroup(eligible)
		if picked == nil {
			break
		}
		usable, err := r.subscriptionGroupUsable(ctx, userID, picked)
		if err != nil {
			evaluationErr = err
		} else if usable {
			return picked, nil
		}
		filtered := eligible[:0]
		for i := range eligible {
			if eligible[i].ID != picked.ID {
				filtered = append(filtered, eligible[i])
			}
		}
		eligible = filtered
	}
	if evaluationErr != nil {
		return nil, evaluationErr
	}
	return nil, ErrUniversalNoEntitledGroup
}

func (r *UniversalRoutingResolver) subscriptionGroupUsable(ctx context.Context, userID int64, group *Group) (bool, error) {
	if group == nil || !group.IsSubscriptionType() {
		return group != nil, nil
	}
	r.mu.RLock()
	gate := r.subscriptionGate
	r.mu.RUnlock()
	if gate == nil {
		return true, nil
	}
	usable, err := gate.SubscriptionGroupUsable(ctx, userID, group)
	if err != nil {
		slog.WarnContext(ctx, "universal_routing.subscription_evaluation_failed", "user_id", userID, "group_id", group.ID, "error", err)
	}
	return usable, err
}

func universalShapeRequiresImageGenerationEnabled(shape UniversalShape) bool {
	switch shape {
	case ShapeOpenAIImages, ShapeOpenAIImagesEdit:
		return true
	default:
		return false
	}
}

func filterGroupsAllowImageGeneration(groups []Group) []Group {
	if len(groups) == 0 {
		return nil
	}
	out := make([]Group, 0, len(groups))
	for _, g := range groups {
		if g.AllowImageGeneration {
			out = append(out, g)
		}
	}
	return out
}

// span 取（带缓存的）用户权限跨度。命中且未过期 → 0 次 DB；未命中走 singleflight 合并重算。
func (r *UniversalRoutingResolver) span(ctx context.Context, userID int64) ([]Group, error) {
	r.mu.RLock()
	entry := r.cache[userID]
	r.mu.RUnlock()
	if entry != nil && time.Now().Before(entry.expires) {
		return entry.groups, nil
	}

	v, err, _ := r.sf.Do(strconv.FormatInt(userID, 10), func() (any, error) {
		groups, err := r.lister.GetAvailableGroups(ctx, userID)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		r.mu.Lock()
		// 写时清扫已过期条目,防止不再活跃的用户条目无限堆积(无需后台 goroutine)。
		// 仅在缓存超过软阈值时清扫,避免小缓存下每次 miss 的 O(n) 开销。
		if len(r.cache) > spanCacheSweepThreshold {
			for uid, e := range r.cache {
				if !now.Before(e.expires) {
					delete(r.cache, uid)
				}
			}
		}
		r.cache[userID] = &spanCacheEntry{groups: groups, expires: now.Add(r.jitteredTTL(userID))}
		r.mu.Unlock()
		return groups, nil
	})
	if err != nil {
		return nil, err
	}
	groups, _ := v.([]Group)
	return groups, nil
}

// Invalidate 主动失效某用户的跨度缓存（授权/订阅变更时调用；TTL 是兜底）。
// 由 APIKeyService.InvalidateAuthCacheByUserID 在用户授权变更时调用。
func (r *UniversalRoutingResolver) Invalidate(userID int64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.cache, userID)
	r.mu.Unlock()
}

// InvalidateAll 清空整个跨度缓存（分组配置/状态变更影响面广时调用）。
// 由 APIKeyService.InvalidateAuthCacheByGroupID 调用。
func (r *UniversalRoutingResolver) InvalidateAll() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.cache = make(map[int64]*spanCacheEntry)
	r.mu.Unlock()
}

// jitteredTTL 在基础 TTL 上叠加由 userID 派生的抖动（0..jitterBuckets-1 秒），
// 摊开过期时刻避免同一秒集中 miss 打 DB。
func (r *UniversalRoutingResolver) jitteredTTL(userID int64) time.Duration {
	base := r.ttl
	if base <= 0 {
		base = defaultUniversalSpanTTL
	}
	bucket := userID % spanCacheJitterBuckets
	if bucket < 0 {
		bucket += spanCacheJitterBuckets
	}
	return base + time.Duration(bucket)*time.Second
}

// universalGroupAllowsShape applies direct-key per-group endpoint policy after
// platform candidates are formed. This keeps universal routing from selecting a
// group that the same endpoint would reject for a direct key bound to that group.
func universalGroupAllowsShape(g Group, shape UniversalShape) bool {
	switch shape {
	case ShapeAnthropicMessages:
		if !IsOpenAICompatPlatform(g.Platform) {
			return true
		}
		if g.Platform == PlatformGrok {
			return true
		}
		return g.AllowMessagesDispatch
	case ShapeAnthropicCountTokens:
		if !IsOpenAICompatPlatform(g.Platform) {
			return true
		}
		if g.Platform == PlatformGrok {
			return true
		}
		return g.AllowMessagesDispatch
	default:
		return true
	}
}

// spanHasMessagesDispatch 报告跨度内是否有开了 messages-dispatch 的 OpenAI-compatible
// 组，或 Grok messages 直通组（决定 Anthropic-shaped 入口是否把 openai-compat 平台
// 并入候选；具体组仍由 universalGroupAllowsShape 逐一过滤）。
func spanHasMessagesDispatch(span []Group) bool {
	for i := range span {
		if isUniversalProbeGroup(span[i]) {
			continue
		}
		if span[i].AllowMessagesDispatch || span[i].Platform == PlatformGrok {
			return true
		}
	}
	return false
}

// __tk_probe_* is the reserved debug namespace used by tokenkey-account-model-probe.
// These direct-key-only groups must never leak into universal-key routing.
func isUniversalProbeGroup(g Group) bool {
	return strings.HasPrefix(g.Name, "__tk_probe_")
}

// pickUniversalBackingGroup 在候选后端组里按确定规则挑一个：可用订阅优先 → sort_order → id。
// （跨度里的订阅型组都是“已持有订阅”的，因为 GetAvailableGroups 已过滤掉未持有的订阅组。
// 到期/额度满由 pickUsableBackingGroup 再滤一层，改走余额专属组。）
func pickUniversalBackingGroup(eligible []Group) *Group {
	if len(eligible) == 0 {
		return nil
	}
	best := 0
	for i := 1; i < len(eligible); i++ {
		if lessUniversalBacking(eligible[i], eligible[best]) {
			best = i
		}
	}
	g := eligible[best]
	return &g
}

func lessUniversalBacking(a, b Group) bool {
	if as, bs := a.IsSubscriptionType(), b.IsSubscriptionType(); as != bs {
		return as // 持订阅的排前
	}
	if a.SortOrder != b.SortOrder {
		return a.SortOrder < b.SortOrder
	}
	return a.ID < b.ID
}
