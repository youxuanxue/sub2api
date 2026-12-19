package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/google/uuid"
)

type kiroRefusalStore interface {
	KiroRefusalGuard(ctx context.Context, scope, session, id, outcome string) (string, error)
}

type kiroGuardKey struct{}

// KiroRefusalGuard lives for one inbound request, including its fallback attempts.
type KiroRefusalGuard struct {
	store                     kiroRefusalStore
	settings                  *SettingService
	scope, session, id, model string
	keyID                     int64
	recorded                  bool
	filteredAll               atomic.Bool
}

func (s *GatewayService) CheckKiroRefusals(ctx context.Context, keyID int64, model string, req *ParsedRequest) (context.Context, *KiroRefusalGuard) {
	model = claude.DenormalizeModelID(strings.ToLower(strings.TrimSpace(model)))
	store, ok := s.cache.(kiroRefusalStore)
	if !ok || keyID <= 0 || model == "" || !kiroSupportsModel(model) {
		return ctx, nil
	}
	g := &KiroRefusalGuard{store: store, settings: s.settingService, keyID: keyID, model: model,
		scope: fmt.Sprintf("key:%d", keyID), id: req.RequestID}
	var session string
	if u := ParseMetadataUserID(req.MetadataUserID); u != nil {
		session = u.SessionID
	}
	if session == "" {
		switch req.ExplicitStickyKey.Source {
		case StickyKeySourceClientSessionID, StickyKeySourceClientConversationID, StickyKeySourceClientClaudeCodeSessionID, StickyKeySourceClientXSessionID:
			session = req.ExplicitStickyKey.Value
		}
	}
	if session != "" {
		g.session = fmt.Sprintf("%x", sha256.Sum256([]byte(session)))
	}
	switch g.run(ctx, "check") {
	case "key-blocked", "session-blocked":
		ctx = context.WithValue(WithKiroContentFilterBypass(ctx), kiroGuardKey{}, g)
	}
	return ctx, g
}

func (g *KiroRefusalGuard) run(ctx context.Context, outcome string) string {
	ctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	result, err := g.store.KiroRefusalGuard(ctx, g.scope, g.session, g.id, outcome)
	if err != nil {
		slog.Warn("gateway.kiro_refusal_cache_failed", "error", err)
		return ""
	}
	return result
}

func noteKiroRefusalFilter(ctx context.Context, remaining int) {
	if g, _ := ctx.Value(kiroGuardKey{}).(*KiroRefusalGuard); g != nil {
		g.filteredAll.Store(remaining == 0)
	}
}

const KiroRefusalCooldownMessage = "Repeated content rejections. This key is temporarily diverted from Kiro."

func (g *KiroRefusalGuard) Limited(err error) bool {
	return g != nil && g.filteredAll.Load() && (errors.Is(err, ErrUniversalCapacityUnavailable) || errors.Is(err, ErrNoAvailableAccounts))
}

func (g *KiroRefusalGuard) Record(ctx context.Context, account *Account, success bool, err error) {
	if g == nil || g.recorded || account == nil || !account.IsKiro() {
		return
	}
	outcome := "success"
	if err != nil {
		var filtered *KiroContentFilteredError
		var restricted *KiroModelTemporarilyRestrictedError
		if errors.As(err, &restricted) || !errors.As(err, &filtered) {
			return
		}
		outcome = "refusal"
	} else if !success {
		return
	}
	g.recorded = true
	if g.id == "" {
		g.id = uuid.NewString()
	}
	result := g.run(context.WithoutCancel(ctx), outcome)
	if rest, opened := strings.CutPrefix(result, "alert:"); opened {
		tier, counts := "1h", rest
		if t, c, ok := strings.Cut(rest, ":"); ok && t != "" && c != "" {
			tier, counts = t, c
		}
		slog.Warn("gateway.kiro_key_refusal_cooldown", "api_key_id", g.keyID, "model", g.model, "refusals", counts, "cooldown", tier)
		go g.notify(tier, counts)
	} else if result == "session-opened" {
		slog.Warn("gateway.kiro_session_refusal_cooldown", "api_key_id", g.keyID, "model", g.model, "cooldown", "30m")
	}
}

func (g *KiroRefusalGuard) notify(tier, counts string) {
	if g.settings == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), opsFeishuWebhookTimeout)
	defer cancel()
	cfg, err := (&OpsService{settingRepo: g.settings.settingRepo}).GetEmailNotificationConfig(ctx)
	if err != nil {
		slog.Warn("gateway.kiro_refusal_alert_config_failed")
		return
	}
	if !cfg.Feishu.Enabled || strings.TrimSpace(cfg.Feishu.WebhookURL) == "" {
		return
	}
	body := fmt.Sprintf("Key ID: %d\nModel: %s\nRefusals (10m, cross-model): %s\nKiro cooldown: %s", g.keyID, escapeFeishuText(g.model), counts, escapeFeishuText(tier))
	payload := feishuCardPayload(cfg.Feishu, time.Now, "orange", "Kiro content refusal guard", body)
	if err := sendFeishuPayload(ctx, nil, cfg.Feishu, payload); err != nil {
		slog.Warn("gateway.kiro_refusal_alert_failed", "api_key_id", g.keyID)
	}
}
