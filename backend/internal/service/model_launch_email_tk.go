package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/mail"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// NotificationEmailEventModelRelease is the optional notification email event
	// used for customer unsubscribe tokens and per-campaign delivery idempotency
	// on new model launch emails. Registered in notificationEmailEventDefinitions
	// via init() so GET /api/v1/settings/email-unsubscribe?token=... works natively
	// without altering the upstream transactional template list order.
	NotificationEmailEventModelRelease = "product.model_release"

	SettingKeyTKModelLaunchEmailDrafts         = "tk_model_launch_email_drafts"
	SettingKeyTKModelLaunchEmailDeletedPresets = "tk_model_launch_email_deleted_presets"
	SettingKeyTKModelLaunchEmailCampaigns      = "tk_model_launch_email_campaigns"

	ModelLaunchAudienceAllCustomers     = "all_customers"
	ModelLaunchAudienceRechargedOrPaid  = "recharged_or_paid"
	ModelLaunchAudienceTrustWhitelisted = "trust_whitelisted_only"

	maxModelLaunchSavedDrafts      = 40
	maxModelLaunchCampaignRecords  = 30
	maxModelLaunchDraftPayloadSize = 512 * 1024
	modelLaunchUsersPageSize       = 200
)

func init() {
	notificationEmailEventDefinitions[NotificationEmailEventModelRelease] = NotificationEmailEventInfo{
		Event:        NotificationEmailEventModelRelease,
		Label:        "New model release announcements",
		Description:  "Optional product updates when flagship AI models launch on the gateway.",
		Category:     "product",
		Optional:     true,
		Placeholders: append(append([]string{}, notificationEmailCommonPlaceholders...), "unsubscribe_url"),
	}
}

// ModelLaunchEmailSkin describes one of the 5 light-mode visual themes preserved
// for side-by-side comparison and 1-click switching before/after site redesign.
type ModelLaunchEmailSkin struct {
	ID            string `json:"id"`
	Code          string `json:"code"`
	NameZh        string `json:"name_zh"`
	NameEn        string `json:"name_en"`
	BenchmarkNote string `json:"benchmark_note"`
	CanvasBg      string `json:"canvas_bg"`
	CardBg        string `json:"card_bg"`
	Border        string `json:"border"`
	Ink           string `json:"ink"`
	SubInk        string `json:"sub_ink"`
	Muted         string `json:"muted"`
	Primary       string `json:"primary"`
	PrimaryInk    string `json:"primary_ink"`
	Accent        string `json:"accent"`
	PillBg        string `json:"pill_bg"`
	PillText      string `json:"pill_text"`
	PriceCardBg   string `json:"price_card_bg"`
	CodeBg        string `json:"code_bg"`
	BannerBg      string `json:"banner_bg"`
}

type ModelLaunchMetric struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Sub   string `json:"sub,omitempty"`
}

type ModelLaunchCardItem struct {
	ModelID            string   `json:"model_id"`
	DisplayName        string   `json:"display_name"`
	Vendor             string   `json:"vendor"`
	Badge              string   `json:"badge"`
	Summary            string   `json:"summary"`
	InputPer1M         string   `json:"input_per_1m"`
	OutputPer1M        string   `json:"output_per_1m"`
	CacheReadPer1M     string   `json:"cache_read_per_1m,omitempty"`
	CacheSavingsLabel  string   `json:"cache_savings_label,omitempty"`
	ContextWindowLabel string   `json:"context_window_label,omitempty"`
	MaxOutputLabel     string   `json:"max_output_label,omitempty"`
	Tags               []string `json:"tags,omitempty"`
}

type ModelLaunchEmailDraft struct {
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	BuiltIn        bool                  `json:"built_in"`
	SkinID         string                `json:"skin_id"`
	Brand          string                `json:"brand"`  // "auto" | "tokenkey" | "callmodel"
	Locale         string                `json:"locale"` // "zh" | "en"
	Eyebrow        string                `json:"eyebrow"`
	Subject        string                `json:"subject"`
	Preheader      string                `json:"preheader"`
	Headline       string                `json:"headline"`
	Intro          string                `json:"intro"`
	Metrics        []ModelLaunchMetric   `json:"metrics"`
	Models         []ModelLaunchCardItem `json:"models"`
	QuickstartNote string                `json:"quickstart_note"`
	CTALabel       string                `json:"cta_label"`
	CTAURL         string                `json:"cta_url"`
	UpdatedAt      string                `json:"updated_at"`
}

type ModelLaunchEmailRendered struct {
	Subject              string `json:"subject"`
	HTML                 string `json:"html"`
	ByteLength           int    `json:"byte_length"`
	AnnouncementTitle    string `json:"announcement_title"`
	AnnouncementMarkdown string `json:"announcement_markdown"`
}

type ModelLaunchRecipientFilterInput struct {
	Audience               string `json:"audience"`
	ExcludeAdmins          *bool  `json:"exclude_admins,omitempty"`
	ExcludeInternalDomains *bool  `json:"exclude_internal_domains,omitempty"`
	CheckMX                bool   `json:"check_mx"`
}

type ModelLaunchResolvedRecipient struct {
	Email      string
	Name       string
	UserID     int64
	IsExtra    bool
	LocaleHint string
}

type ModelLaunchRecipientAuditResult struct {
	Audience                  string   `json:"audience"`
	TotalActiveUsers          int      `json:"total_active_users"`
	AudienceMatchedUsers      int      `json:"audience_matched_users"`
	EligibleCount             int      `json:"eligible_count"`
	FilteredAdminCount        int      `json:"filtered_admin_count"`
	FilteredPlaceholderCount  int      `json:"filtered_placeholder_count"`
	FilteredUnsubscribedCount int      `json:"filtered_unsubscribed_count"`
	FilteredInvalidOrMXCount  int      `json:"filtered_invalid_or_mx_count"`
	FilteredBlacklistedCount  int      `json:"filtered_blacklisted_count"`
	ConsoleOnlyUsersCount     int      `json:"console_only_users_count"`
	MaskedSamples             []string `json:"masked_samples"`
}

type ModelLaunchCampaignRecord struct {
	CampaignID     string `json:"campaign_id"`
	DraftID        string `json:"draft_id,omitempty"`
	Subject        string `json:"subject"`
	SkinID         string `json:"skin_id"`
	Audience       string `json:"audience"`
	Status         string `json:"status"` // "sending" | "completed" | "partial_failed" | "failed"
	TotalEligible  int    `json:"total_eligible"`
	SentCount      int    `json:"sent_count"`
	SkippedCount   int    `json:"skipped_count"`
	FailedCount    int    `json:"failed_count"`
	AnnouncementID int64  `json:"announcement_id,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	StartedAt      string `json:"started_at"`
	CompletedAt    string `json:"completed_at,omitempty"`
}

var modelLaunchBuiltInPlaceholderDomains = map[string]struct{}{
	"tk.com":      {},
	"2fa.vc":      {},
	"example.com": {},
	"example.org": {},
	"example.net": {},
	"localhost":   {},
	"invalid":     {},
	"test":        {},
	"local":       {},
}

var modelLaunchInternalBrandDomains = map[string]struct{}{
	"tokenkey.dev":     {},
	"callmodel.io":     {},
	"galaxywaveai.com": {},
}

// ListModelLaunchEmailSkins returns all 5 preserved light-mode skins:
// 00 (Current Site Teal) + the user-selected 01, 02, 04, 05 Astra light concepts.
func ListModelLaunchEmailSkins() []ModelLaunchEmailSkin {
	return []ModelLaunchEmailSkin{
		{
			ID:            "00",
			Code:          "current_teal",
			NameZh:        "00 · 现网清爽青绿（过渡默认）",
			NameEn:        "00 · Current Site Teal",
			BenchmarkNote: "TokenKey / CallModel 现网同色系（#14B8A6 清透青绿 + 纯白卡片）",
			CanvasBg:      "#F3F8F7",
			CardBg:        "#FFFFFF",
			Border:        "#D7EAE6",
			Ink:           "#0F172A",
			SubInk:        "#475569",
			Muted:         "#64748B",
			Primary:       "#0D9488",
			PrimaryInk:    "#FFFFFF",
			Accent:        "#0284C7",
			PillBg:        "#CCFBF1",
			PillText:      "#0F766E",
			PriceCardBg:   "#F0FDFA",
			CodeBg:        "#F8FAFC",
			BannerBg:      "#E6FAF6",
		},
		{
			ID:            "01",
			Code:          "aurora_coral",
			NameZh:        "01 · 晨曦策展厅（暖乳白 × 朱砂珊瑚橙）",
			NameEn:        "01 · Aurora Atelier (Cream × Coral)",
			BenchmarkNote: "Anthropic Claude / Airbnb Editorial 买手店暖乳白画册风",
			CanvasBg:      "#FAF7F2",
			CardBg:        "#FFFFFF",
			Border:        "#EFE6DA",
			Ink:           "#1C1917",
			SubInk:        "#57534E",
			Muted:         "#78716C",
			Primary:       "#FF5232",
			PrimaryInk:    "#FFFFFF",
			Accent:        "#0D9488",
			PillBg:        "#FFF1EE",
			PillText:      "#C83218",
			PriceCardBg:   "#FFFDF9",
			CodeBg:        "#FAF6F0",
			BannerBg:      "#FFF4EE",
		},
		{
			ID:            "02",
			Code:          "sky_robin",
			NameZh:        "02 · 晴空领航台（清透白 × 知更鸟青）",
			NameEn:        "02 · Sky Navigator (White × Robin Teal)",
			BenchmarkNote: "Deel / Otta / 现代云原生 SaaS 清爽门户名片风",
			CanvasBg:      "#F0F7F9",
			CardBg:        "#FFFFFF",
			Border:        "#DCECEF",
			Ink:           "#0F1E2E",
			SubInk:        "#4B637A",
			Muted:         "#647D94",
			Primary:       "#00969E",
			PrimaryInk:    "#FFFFFF",
			Accent:        "#FF6B35",
			PillBg:        "#E6F7F8",
			PillText:      "#00767D",
			PriceCardBg:   "#F7FCFD",
			CodeBg:        "#F4F9FB",
			BannerBg:      "#E8F6F8",
		},
		{
			ID:            "04",
			Code:          "daylight_iris",
			NameZh:        "04 · 日光浮岛集（日光奶霜 × 电光鸢尾紫）",
			NameEn:        "04 · Daylight Bento (Milk × Iris Violet)",
			BenchmarkNote: "Stripe / Linear Light / Cloudwise 浅色高对比 Bento 参数卡风",
			CanvasBg:      "#F8F7FC",
			CardBg:        "#FFFFFF",
			Border:        "#E5E0F5",
			Ink:           "#18152E",
			SubInk:        "#524D70",
			Muted:         "#6E688F",
			Primary:       "#5B3DF5",
			PrimaryInk:    "#FFFFFF",
			Accent:        "#E11D48",
			PillBg:        "#EFEAFE",
			PillText:      "#4A2CD9",
			PriceCardBg:   "#FBFAFF",
			CodeBg:        "#F5F4FB",
			BannerBg:      "#F1EDFE",
		},
		{
			ID:            "05",
			Code:          "riviera_sapphire",
			NameZh:        "05 · 蔚蓝礼宾台（珍珠白 × 宝石蓝活力橘）",
			NameEn:        "05 · Riviera Concierge (Pearl × Sapphire)",
			BenchmarkNote: "Ramp / Together AI Light 金融级旗舰礼宾与活力价格撞色风",
			CanvasBg:      "#F2F6FC",
			CardBg:        "#FFFFFF",
			Border:        "#DCE5F4",
			Ink:           "#0F1B33",
			SubInk:        "#475878",
			Muted:         "#64748B",
			Primary:       "#1D4ED8",
			PrimaryInk:    "#FFFFFF",
			Accent:        "#EA580C",
			PillBg:        "#E8F0FE",
			PillText:      "#1E40AF",
			PriceCardBg:   "#F8FAFF",
			CodeBg:        "#F4F7FC",
			BannerBg:      "#EAF1FE",
		},
	}
}

func ResolveModelLaunchEmailSkin(skinID string) ModelLaunchEmailSkin {
	trimmed := strings.TrimSpace(strings.ToLower(skinID))
	skins := ListModelLaunchEmailSkins()
	for _, s := range skins {
		if strings.ToLower(s.ID) == trimmed || strings.ToLower(s.Code) == trimmed {
			return s
		}
	}
	return skins[0]
}

// BuiltInModelLaunchEmailDrafts returns pre-seeded drafts for MiniMax-M4,
// GPT-6.3-Astra, and a Dual-Flagship edition so ops has ready-to-use templates
// for past & upcoming launches without sending anything automatically.
func BuiltInModelLaunchEmailDrafts() []ModelLaunchEmailDraft {
	return []ModelLaunchEmailDraft{
		{
			ID:        "preset-minimax-m4",
			Name:      "MiniMax-M4 旗舰上新（预备稿）",
			BuiltIn:   true,
			SkinID:    "02",
			Brand:     "auto",
			Locale:    "zh",
			Eyebrow:   "NEW FLAGSHIP LIVE · 新模型已就绪",
			Subject:   "MiniMax-M4 现已上线：2.74T 原生多模态与 1M 超长上下文，输入仅 $0.80/M",
			Preheader: "2.74T MoE（66B 激活参数）、1M 原生上下文、缓存读取低至 $0.05/M（立省 94%），同一 API Key 即刻调用。",
			Headline:  "MiniMax-M4 满血登陆工作台。",
			Intro:     "2.74 万亿总参数、每 Token 66B 激活参数与 1,000,000 原生多模态上下文。专为长程 Agent 编程、跨文件代码重构、视觉理解与高频生产工作流打造——现已通过 1:1 满血通道接入，无需更换 SDK，改一行模型名即可调用。",
			Metrics: []ModelLaunchMetric{
				{Value: "2.74T", Label: "总参数规模", Sub: "MoE · 66B 激活"},
				{Value: "1M", Label: "原生上下文", Sub: "最大输出 131K"},
				{Value: "$0.80", Label: "输入 / 1M", Sub: "输出 $3.10 / 1M"},
				{Value: "-94%", Label: "缓存命中立省", Sub: "低至 $0.05 / 1M"},
			},
			Models: []ModelLaunchCardItem{
				{
					ModelID:            "minimax-m4",
					DisplayName:        "MiniMax-M4",
					Vendor:             "MiniMax",
					Badge:              "NEW · 长程 Agent 性价比王牌",
					Summary:            "原生多模态旗舰，兼顾一线闭源级代码/工具调用表现与极低推理成本，适合高并发生产与大规模代码库巡检。",
					InputPer1M:         "$0.80",
					OutputPer1M:        "$3.10",
					CacheReadPer1M:     "$0.05",
					CacheSavingsLabel:  "缓存省 94%",
					ContextWindowLabel: "1,000,000 Context",
					MaxOutputLabel:     "131,072 Max Output",
					Tags:               []string{"1:1 原厂满血", "原生多模态", "Agent 工具调用"},
				},
			},
			QuickstartNote: "保持现有 Base URL 与 API Key 不变，仅需将请求中的 model 设为 \"minimax-m4\" 即可零配置切换。",
			CTALabel:       "前往控制台查看模型与价格 →",
			CTAURL:         "",
			UpdatedAt:      "2026-12-16T00:00:00Z",
		},
		{
			ID:        "preset-gpt-6-3-astra",
			Name:      "GPT-6.3-Astra 旗舰上新（预备稿）",
			BuiltIn:   true,
			SkinID:    "01",
			Brand:     "auto",
			Locale:    "zh",
			Eyebrow:   "FLAGSHIP PREMIERE · 殿堂级推理旗舰上线",
			Subject:   "GPT-6.3-Astra 现已上线：922K 上下文与原厂深度推理，缓存读取立省 95%",
			Preheader: "OpenAI Astra 旗舰推理系列现已开放直连：922K 上下文、128K 输出，缓存读取低至 $0.40/M。",
			Headline:  "GPT-6.3-Astra 正式开放直连。",
			Intro:     "作为面向核心系统架构、复杂工程交付与精密产品决策的新一代旗舰，GPT-6.3-Astra 具备 922,000 超大上下文窗口与 128,000 最大输出容量，完整保留原厂深度思考链路与多步工具编排能力。",
			Metrics: []ModelLaunchMetric{
				{Value: "922K", Label: "超长上下文", Sub: "跨模块全库推理"},
				{Value: "128K", Label: "最大单次输出", Sub: "完整长文与代码"},
				{Value: "$8.00", Label: "输入 / 1M", Sub: "输出 $40.00 / 1M"},
				{Value: "-95%", Label: "缓存读取优惠", Sub: "低至 $0.40 / 1M"},
			},
			Models: []ModelLaunchCardItem{
				{
					ModelID:            "gpt-6.3-astra",
					DisplayName:        "GPT-6.3-Astra",
					Vendor:             "OpenAI",
					Badge:              "FLAGSHIP · 首席架构与深度推理",
					Summary:            "原厂深度思考、复杂代码交付与高确定性多步决策表现极为稳健，适合高价值研发与核心业务 Agent。",
					InputPer1M:         "$8.00",
					OutputPer1M:        "$40.00",
					CacheReadPer1M:     "$0.40",
					CacheSavingsLabel:  "缓存省 95%",
					ContextWindowLabel: "922,000 Context",
					MaxOutputLabel:     "128,000 Max Output",
					Tags:               []string{"原厂深度推理", "1:1 满血直通", "OpenAI / Responses 兼容"},
				},
			},
			QuickstartNote: "支持 Chat Completions 与 Responses API 协议，在 Cursor / Claude Code / Codex 或自有代码中指定 model: \"gpt-6.3-astra\" 即可调用。",
			CTALabel:       "立即进入模型广场体验 →",
			CTAURL:         "",
			UpdatedAt:      "2026-12-16T00:00:00Z",
		},
		{
			ID:        "preset-dual-gpt63-minimaxm4",
			Name:      "GPT-6.3-Astra × MiniMax-M4 双星合刊",
			BuiltIn:   true,
			SkinID:    "05",
			Brand:     "auto",
			Locale:    "zh",
			Eyebrow:   "DOUBLE FEATURE DROP · 双旗舰同步就绪",
			Subject:   "双旗舰上新：GPT-6.3-Astra 深度推理与 MiniMax-M4 高性价比多模态同步上线",
			Preheader: "核心架构决策交给 GPT-6.3-Astra，高频长程执行交给 MiniMax-M4（$0.80/M 输入），一把 Key 自由编排。",
			Headline:  "一主一辅，两颗新旗舰同日就位。",
			Intro:     "把复杂架构规划交给 GPT-6.3-Astra（922K 上下文 · 原厂深度推理），把高频代码执行与多模态长文档处理交给 MiniMax-M4（1M 上下文 · 输入仅 $0.80/M）。同一端点、同一把 API Key，零改造组合调度。",
			Metrics: []ModelLaunchMetric{
				{Value: "2 款", Label: "新旗舰直通", Sub: "同一端点即刻可用"},
				{Value: "1M", Label: "最高上下文", Sub: "长程多模态无压力"},
				{Value: "$0.80", Label: "M4 输入 / 1M", Sub: "主力高频性价比"},
				{Value: "95%", Label: "最高缓存立省", Sub: "长会话成本骤降"},
			},
			Models: []ModelLaunchCardItem{
				{
					ModelID:            "gpt-6.3-astra",
					DisplayName:        "GPT-6.3-Astra",
					Vendor:             "OpenAI",
					Badge:              "深度架构主脑",
					Summary:            "922K 上下文 + 128K 输出，适合复杂方案规划、核心代码审校与疑难推理决策。",
					InputPer1M:         "$8.00",
					OutputPer1M:        "$40.00",
					CacheReadPer1M:     "$0.40",
					CacheSavingsLabel:  "缓存省 95%",
					ContextWindowLabel: "922K Context",
					MaxOutputLabel:     "128K Max Output",
					Tags:               []string{"首席架构师", "原厂加密思考"},
				},
				{
					ModelID:            "minimax-m4",
					DisplayName:        "MiniMax-M4",
					Vendor:             "MiniMax",
					Badge:              "高频执行王牌",
					Summary:            "2.74T MoE（66B 激活），1M 原生多模态上下文，高并发子任务与日常编码首选。",
					InputPer1M:         "$0.80",
					OutputPer1M:        "$3.10",
					CacheReadPer1M:     "$0.05",
					CacheSavingsLabel:  "缓存省 94%",
					ContextWindowLabel: "1M Context",
					MaxOutputLabel:     "131K Max Output",
					Tags:               []string{"原生多模态", "极致性价比"},
				},
			},
			QuickstartNote: "推荐编排：Planner 选用 \"gpt-6.3-astra\"，Executor 选用 \"minimax-m4\"，在保持旗舰交付质量的同时大幅压降综合 Token 成本。",
			CTALabel:       "打开工作台对比新模型 →",
			CTAURL:         "",
			UpdatedAt:      "2026-12-16T00:00:00Z",
		},
	}
}

func (s *NotificationEmailService) BuildModelReleaseUnsubscribeURL(ctx context.Context, email, fallbackOrigin string) (string, error) {
	if s == nil || s.settingRepo == nil {
		return "", errors.New("notification email service not configured")
	}
	token, err := s.createUnsubscribeToken(ctx, email, NotificationEmailEventModelRelease)
	if err != nil {
		return "", err
	}
	path := "/api/v1/settings/email-unsubscribe?token=" + url.QueryEscape(token)
	base := sanitizeHTTPOrigin(s.baseURL(ctx))
	if base == "" {
		base = sanitizeHTTPOrigin(fallbackOrigin)
	}
	if base == "" {
		return path, nil
	}
	return base + path, nil
}

// ResolveModelLaunchSiteInfo nil-safely resolves configured site_name and
// trusted frontend/API origin from DB settings or server config.
func (s *SettingService) ResolveModelLaunchSiteInfo(ctx context.Context) (siteName, trustedOrigin string) {
	siteName = "TokenKey"
	if s == nil {
		return siteName, ""
	}
	if s.settingRepo != nil {
		if v, err := s.settingRepo.GetValue(ctx, SettingKeySiteName); err == nil && strings.TrimSpace(v) != "" {
			siteName = strings.TrimSpace(v)
		}
		for _, k := range []string{SettingKeyFrontendURL, SettingKeyAPIBaseURL} {
			if v, err := s.settingRepo.GetValue(ctx, k); err == nil {
				if origin := sanitizeHTTPOrigin(v); origin != "" {
					trustedOrigin = origin
					break
				}
			}
		}
	}
	if trustedOrigin == "" && s.cfg != nil {
		trustedOrigin = sanitizeHTTPOrigin(s.cfg.Server.FrontendURL)
	}
	return siteName, trustedOrigin
}

// DeterministicModelLaunchCampaignID derives a stable daily campaign identifier
// from draft identity + rendered subject so retries across app-a / app-b or UI
// clicks on the same day remain idempotent per recipient.
func DeterministicModelLaunchCampaignID(draftID, renderedSubject string, now time.Time) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(draftID) + "\x00" + strings.TrimSpace(renderedSubject)))
	return fmt.Sprintf("mlaunch-%s-%s", now.UTC().Format("20060102"), hex.EncodeToString(sum[:])[:12])
}

func (s *NotificationEmailService) HasModelReleaseDelivery(ctx context.Context, campaignID, email string) (bool, error) {
	if s == nil || s.settingRepo == nil {
		return false, nil
	}
	key := notificationEmailDeliveryKey(NotificationEmailEventModelRelease, "model_launch_campaign", campaignID, email, "")
	if key == "" {
		return false, nil
	}
	return s.deliveryExists(ctx, key)
}

func (s *NotificationEmailService) RecordModelReleaseDelivery(ctx context.Context, campaignID, email string) error {
	if s == nil || s.settingRepo == nil {
		return nil
	}
	key := notificationEmailDeliveryKey(NotificationEmailEventModelRelease, "model_launch_campaign", campaignID, email, "")
	if key == "" {
		return nil
	}
	return s.settingRepo.Set(ctx, key, time.Now().UTC().Format(time.RFC3339Nano))
}

func sanitizeHTTPOrigin(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !parsed.IsAbs() {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return ""
	}
	return scheme + "://" + parsed.Host
}

func sanitizeSafeCTAURL(raw, fallbackOrigin string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		parsed, err := url.Parse(trimmed)
		if err == nil && parsed.IsAbs() {
			scheme := strings.ToLower(parsed.Scheme)
			if (scheme == "http" || scheme == "https") && parsed.Host != "" {
				return trimmed
			}
		}
	}
	origin := sanitizeHTTPOrigin(fallbackOrigin)
	if origin != "" {
		return origin + "/models"
	}
	return "https://tokenkey.dev/models"
}

// GetModelLaunchEmailDrafts merges built-in presets with admin-saved overrides/drafts.
func (s *SettingService) GetModelLaunchEmailDrafts(ctx context.Context) ([]ModelLaunchEmailDraft, error) {
	builtIns := BuiltInModelLaunchEmailDrafts()
	if s == nil || s.settingRepo == nil {
		return builtIns, nil
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{
		SettingKeyTKModelLaunchEmailDrafts,
		SettingKeyTKModelLaunchEmailDeletedPresets,
	})
	if err != nil {
		return nil, err
	}

	deletedPresets := map[string]bool{}
	if rawDeleted := strings.TrimSpace(values[SettingKeyTKModelLaunchEmailDeletedPresets]); rawDeleted != "" {
		var ids []string
		if json.Unmarshal([]byte(rawDeleted), &ids) == nil {
			for _, id := range ids {
				deletedPresets[strings.TrimSpace(id)] = true
			}
		}
	}

	var stored []ModelLaunchEmailDraft
	if raw := strings.TrimSpace(values[SettingKeyTKModelLaunchEmailDrafts]); raw != "" {
		if err := json.Unmarshal([]byte(raw), &stored); err != nil {
			return nil, fmt.Errorf("decode model launch email drafts: %w", err)
		}
	}

	storedByID := make(map[string]ModelLaunchEmailDraft, len(stored))
	for _, d := range stored {
		if id := strings.TrimSpace(d.ID); id != "" {
			storedByID[id] = d
		}
	}

	out := make([]ModelLaunchEmailDraft, 0, len(builtIns)+len(stored))
	seen := make(map[string]bool, len(builtIns)+len(stored))
	for _, b := range builtIns {
		if override, ok := storedByID[b.ID]; ok {
			override.BuiltIn = true
			out = append(out, override)
			seen[b.ID] = true
			continue
		}
		if deletedPresets[b.ID] {
			continue
		}
		out = append(out, b)
		seen[b.ID] = true
	}
	for _, d := range stored {
		id := strings.TrimSpace(d.ID)
		if id == "" || seen[id] {
			continue
		}
		out = append(out, d)
		seen[id] = true
	}
	return out, nil
}

// SaveModelLaunchEmailDraft upserts a draft in settings storage.
func (s *SettingService) SaveModelLaunchEmailDraft(ctx context.Context, draft ModelLaunchEmailDraft) ([]ModelLaunchEmailDraft, ModelLaunchEmailDraft, error) {
	if s == nil || s.settingRepo == nil {
		return nil, ModelLaunchEmailDraft{}, errors.New("setting repository not configured")
	}
	draft.ID = strings.TrimSpace(draft.ID)
	if draft.ID == "" {
		buf := make([]byte, 6)
		_, _ = rand.Read(buf)
		draft.ID = "draft-" + hex.EncodeToString(buf)
	}
	draft.Name = strings.TrimSpace(draft.Name)
	if draft.Name == "" {
		draft.Name = "新模型上新草稿"
	}
	draft.SkinID = ResolveModelLaunchEmailSkin(draft.SkinID).ID
	if draft.Locale != "en" {
		draft.Locale = "zh"
	}
	if draft.Brand != "tokenkey" && draft.Brand != "callmodel" {
		draft.Brand = "auto"
	}
	draft.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	var stored []ModelLaunchEmailDraft
	if raw, err := s.settingRepo.GetValue(ctx, SettingKeyTKModelLaunchEmailDrafts); err == nil && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &stored)
	}

	replaced := false
	for i := range stored {
		if stored[i].ID == draft.ID {
			stored[i] = draft
			replaced = true
			break
		}
	}
	if !replaced {
		stored = append([]ModelLaunchEmailDraft{draft}, stored...)
	}
	if len(stored) > maxModelLaunchSavedDrafts {
		stored = stored[:maxModelLaunchSavedDrafts]
	}

	payload, err := json.Marshal(stored)
	if err != nil {
		return nil, ModelLaunchEmailDraft{}, err
	}
	if len(payload) > maxModelLaunchDraftPayloadSize {
		return nil, ModelLaunchEmailDraft{}, errors.New("draft storage payload exceeds 512KB limit")
	}
	if err := s.settingRepo.Set(ctx, SettingKeyTKModelLaunchEmailDrafts, string(payload)); err != nil {
		return nil, ModelLaunchEmailDraft{}, err
	}
	all, err := s.GetModelLaunchEmailDrafts(ctx)
	return all, draft, err
}

// DeleteModelLaunchEmailDraft deletes a custom draft (or resets an overridden built-in preset back to its factory default).
func (s *SettingService) DeleteModelLaunchEmailDraft(ctx context.Context, draftID string) ([]ModelLaunchEmailDraft, error) {
	if s == nil || s.settingRepo == nil {
		return nil, errors.New("setting repository not configured")
	}
	target := strings.TrimSpace(draftID)
	if target == "" {
		return s.GetModelLaunchEmailDrafts(ctx)
	}

	var stored []ModelLaunchEmailDraft
	if raw, err := s.settingRepo.GetValue(ctx, SettingKeyTKModelLaunchEmailDrafts); err == nil && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &stored)
	}
	next := make([]ModelLaunchEmailDraft, 0, len(stored))
	for _, d := range stored {
		if strings.TrimSpace(d.ID) != target {
			next = append(next, d)
		}
	}
	payload, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyTKModelLaunchEmailDrafts, string(payload)); err != nil {
		return nil, err
	}
	return s.GetModelLaunchEmailDrafts(ctx)
}

func (s *SettingService) GetModelLaunchCampaigns(ctx context.Context) ([]ModelLaunchCampaignRecord, error) {
	if s == nil || s.settingRepo == nil {
		return []ModelLaunchCampaignRecord{}, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyTKModelLaunchEmailCampaigns)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return []ModelLaunchCampaignRecord{}, nil
		}
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return []ModelLaunchCampaignRecord{}, nil
	}
	var records []ModelLaunchCampaignRecord
	if err := json.Unmarshal([]byte(raw), &records); err != nil {
		return []ModelLaunchCampaignRecord{}, nil
	}
	return records, nil
}

func (s *SettingService) UpsertModelLaunchCampaign(ctx context.Context, rec ModelLaunchCampaignRecord) error {
	if s == nil || s.settingRepo == nil {
		return nil
	}
	records, _ := s.GetModelLaunchCampaigns(ctx)
	replaced := false
	for i := range records {
		if records[i].CampaignID == rec.CampaignID {
			records[i] = rec
			replaced = true
			break
		}
	}
	if !replaced {
		records = append([]ModelLaunchCampaignRecord{rec}, records...)
	}
	if len(records) > maxModelLaunchCampaignRecords {
		records = records[:maxModelLaunchCampaignRecords]
	}
	payload, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return s.settingRepo.Set(ctx, SettingKeyTKModelLaunchEmailCampaigns, string(payload))
}

func ResolveBrandDisplayName(brandChoice, configuredSiteName, origin string) string {
	switch strings.ToLower(strings.TrimSpace(brandChoice)) {
	case "tokenkey":
		return "TokenKey"
	case "callmodel":
		return "CallModel"
	}
	lowerOrigin := strings.ToLower(origin)
	if strings.Contains(lowerOrigin, "galaxywaveai") || strings.Contains(lowerOrigin, "callmodel") {
		return "CallModel"
	}
	if strings.Contains(lowerOrigin, "tokenkey") {
		return "TokenKey"
	}
	trimmedSite := strings.TrimSpace(configuredSiteName)
	if trimmedSite != "" {
		return trimmedSite
	}
	return "TokenKey"
}

// RenderModelLaunchEmail builds a clean, Gmail/AppleMail/QQMail/163/Outlook-safe
// table-based HTML email (< 24 KB, zero dark code blocks, escaped fields) in any
// of the 5 preserved light color palettes, plus an optional synced bell announcement Markdown.
func RenderModelLaunchEmail(draft ModelLaunchEmailDraft, brandName, fallbackOrigin, unsubscribeURL string) (ModelLaunchEmailRendered, error) {
	skin := ResolveModelLaunchEmailSkin(draft.SkinID)
	isEn := strings.ToLower(strings.TrimSpace(draft.Locale)) == "en"
	if strings.TrimSpace(brandName) == "" {
		brandName = "TokenKey"
	}

	models := draft.Models
	if len(models) == 0 {
		return ModelLaunchEmailRendered{}, errors.New("at least one model card is required")
	}
	if len(models) > 3 {
		models = models[:3]
	}

	modelNames := make([]string, 0, len(models))
	for _, m := range models {
		name := strings.TrimSpace(m.DisplayName)
		if name == "" {
			name = strings.TrimSpace(m.ModelID)
		}
		if name != "" {
			modelNames = append(modelNames, name)
		}
	}
	joinedNames := strings.Join(modelNames, " & ")
	if joinedNames == "" {
		joinedNames = "New Flagship Model"
	}

	subject := sanitizeEmailHeader(strings.TrimSpace(draft.Subject))
	if subject == "" {
		if isEn {
			subject = fmt.Sprintf("[%s] %s is now live on the gateway", brandName, joinedNames)
		} else {
			subject = fmt.Sprintf("[%s] %s 现已上线：1:1 满血直连即刻可用", brandName, joinedNames)
		}
	} else if !strings.HasPrefix(subject, "[") {
		subject = fmt.Sprintf("[%s] %s", brandName, subject)
	}
	subject = sanitizeEmailHeader(subject)

	eyebrow := strings.TrimSpace(draft.Eyebrow)
	if eyebrow == "" {
		if isEn {
			eyebrow = "NEW MODEL RELEASE · LIVE IN CONSOLE"
		} else {
			eyebrow = "NEW MODEL RELEASE · 新模型已上线"
		}
	}

	headline := strings.TrimSpace(draft.Headline)
	if headline == "" {
		if isEn {
			headline = joinedNames + " has landed."
		} else {
			headline = joinedNames + " 现已满血登陆工作台。"
		}
	}

	intro := strings.TrimSpace(draft.Intro)
	if intro == "" {
		if isEn {
			intro = "Available immediately with your existing API key and endpoint — zero SDK changes required."
		} else {
			intro = "现已通过 1:1 满血通道正式开放，沿用您现有的 Base URL 与 API Key，改一行模型名即可零配置调用。"
		}
	}

	preheader := strings.TrimSpace(draft.Preheader)
	if preheader == "" {
		preheader = intro
	}

	ctaLabel := strings.TrimSpace(draft.CTALabel)
	if ctaLabel == "" {
		if isEn {
			ctaLabel = "Open Model Marketplace →"
		} else {
			ctaLabel = "前往模型广场与工作台体验 →"
		}
	}
	ctaURL := sanitizeSafeCTAURL(draft.CTAURL, fallbackOrigin)
	safeUnsubURL := strings.TrimSpace(unsubscribeURL)
	if safeUnsubURL != "" && !isSafeNotificationEmailURL(safeUnsubURL) {
		safeUnsubURL = ""
	}

	var b strings.Builder
	b.Grow(16384)
	w := func(s string) { _, _ = b.WriteString(s) }
	langAttr := "zh-CN"
	if isEn {
		langAttr = "en"
	}

	w(`<!doctype html><html lang="` + langAttr + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light only"><title>`)
	w(html.EscapeString(subject))
	w(`</title></head><body style="margin:0;padding:0;background-color:` + skin.CanvasBg + `;color:` + skin.Ink + `;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Hiragino Sans GB','Microsoft YaHei',sans-serif;-webkit-font-smoothing:antialiased;">`)
	// Hidden inbox preheader
	w(`<div style="display:none;max-height:0;overflow:hidden;opacity:0;mso-hide:all;">` + html.EscapeString(preheader) + `&#8199;&#65279;&#847;</div>`)

	w(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:` + skin.CanvasBg + `;padding:28px 12px;"><tr><td align="center">`)
	w(`<table role="presentation" width="600" cellpadding="0" cellspacing="0" border="0" style="width:100%;max-width:600px;background-color:` + skin.CardBg + `;border:1px solid ` + skin.Border + `;border-radius:20px;overflow:hidden;box-shadow:0 10px 30px rgba(15,23,42,0.05);">`)

	// Top light brand header banner (never dark/black!)
	tagline := "1:1 Verified Full-Power AI Gateway"
	if !isEn {
		tagline = "1:1 满血旗舰模型直通工作台"
	}
	w(`<tr><td style="background-color:` + skin.BannerBg + `;border-bottom:1px solid ` + skin.Border + `;padding:18px 28px;">`)
	w(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr>`)
	w(`<td style="font-size:17px;font-weight:800;letter-spacing:-0.02em;color:` + skin.Ink + `;">`)
	w(`<span style="display:inline-block;width:10px;height:10px;border-radius:99px;background-color:` + skin.Primary + `;margin-right:8px;vertical-align:middle;"></span>`)
	w(html.EscapeString(brandName))
	w(`</td>`)
	w(`<td align="right" style="font-size:12px;font-weight:600;color:` + skin.PillText + `;">` + html.EscapeString(tagline) + `</td>`)
	w(`</tr></table></td></tr>`)

	// Hero copy
	w(`<tr><td style="padding:28px 28px 12px 28px;">`)
	w(`<div style="display:inline-block;background-color:` + skin.PillBg + `;color:` + skin.PillText + `;font-size:11px;font-weight:700;letter-spacing:0.06em;padding:5px 11px;border-radius:999px;text-transform:uppercase;">` + html.EscapeString(eyebrow) + `</div>`)
	w(`<h1 style="margin:14px 0 10px 0;font-size:26px;line-height:1.28;font-weight:800;letter-spacing:-0.02em;color:` + skin.Ink + `;">` + html.EscapeString(headline) + `</h1>`)
	w(`<p style="margin:0;font-size:14px;line-height:1.7;color:` + skin.SubInk + `;">` + html.EscapeString(intro) + `</p>`)
	w(`</td></tr>`)

	// Metrics strip (up to 4 items)
	if len(draft.Metrics) > 0 {
		metrics := draft.Metrics
		if len(metrics) > 4 {
			metrics = metrics[:4]
		}
		colWidth := fmt.Sprintf("%d%%", 100/len(metrics))
		w(`<tr><td style="padding:10px 28px 12px 28px;">`)
		w(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:` + skin.PriceCardBg + `;border:1px solid ` + skin.Border + `;border-radius:14px;"><tr>`)
		for i, m := range metrics {
			borderRight := ""
			if i < len(metrics)-1 {
				borderRight = "border-right:1px solid " + skin.Border + ";"
			}
			w(`<td width="` + colWidth + `" align="center" valign="top" style="padding:14px 8px;` + borderRight + `">`)
			w(`<div style="font-size:19px;font-weight:800;color:` + skin.Primary + `;line-height:1.2;">` + html.EscapeString(strings.TrimSpace(m.Value)) + `</div>`)
			w(`<div style="margin-top:4px;font-size:11px;font-weight:700;color:` + skin.Ink + `;">` + html.EscapeString(strings.TrimSpace(m.Label)) + `</div>`)
			if sub := strings.TrimSpace(m.Sub); sub != "" {
				w(`<div style="margin-top:2px;font-size:10px;color:` + skin.Muted + `;">` + html.EscapeString(sub) + `</div>`)
			}
			w(`</td>`)
		}
		w(`</tr></table></td></tr>`)
	}

	// Featured model cards
	lblInput := "输入价格 / 1M"
	lblOutput := "输出价格 / 1M"
	lblCache := "缓存读取 / 1M"
	lblModelID := "调用模型 ID"
	if isEn {
		lblInput = "Input / 1M tokens"
		lblOutput = "Output / 1M tokens"
		lblCache = "Cache Read / 1M"
		lblModelID = "Model ID"
	}

	for _, m := range models {
		disp := strings.TrimSpace(m.DisplayName)
		if disp == "" {
			disp = strings.TrimSpace(m.ModelID)
		}
		w(`<tr><td style="padding:10px 28px;">`)
		w(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:` + skin.CardBg + `;border:1.5px solid ` + skin.Border + `;border-radius:16px;padding:18px 20px;">`)
		w(`<tr><td>`)
		w(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr>`)
		w(`<td><span style="font-size:18px;font-weight:800;color:` + skin.Ink + `;">` + html.EscapeString(disp) + `</span>`)
		if vendor := strings.TrimSpace(m.Vendor); vendor != "" {
			w(`<span style="margin-left:8px;font-size:12px;font-weight:600;color:` + skin.Muted + `;">· ` + html.EscapeString(vendor) + `</span>`)
		}
		w(`</td>`)
		if badge := strings.TrimSpace(m.Badge); badge != "" {
			w(`<td align="right"><span style="display:inline-block;background-color:` + skin.PillBg + `;color:` + skin.PillText + `;font-size:11px;font-weight:700;padding:4px 10px;border-radius:999px;">` + html.EscapeString(badge) + `</span></td>`)
		}
		w(`</tr></table>`)

		if summary := strings.TrimSpace(m.Summary); summary != "" {
			w(`<p style="margin:10px 0 12px 0;font-size:13px;line-height:1.65;color:` + skin.SubInk + `;">` + html.EscapeString(summary) + `</p>`)
		}

		// Pricing box
		w(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:` + skin.PriceCardBg + `;border:1px solid ` + skin.Border + `;border-radius:12px;margin-bottom:12px;"><tr>`)
		w(`<td width="33%" style="padding:11px 12px;border-right:1px solid ` + skin.Border + `;">`)
		w(`<div style="font-size:11px;color:` + skin.Muted + `;">` + lblInput + `</div>`)
		w(`<div style="margin-top:3px;font-size:16px;font-weight:800;color:` + skin.Ink + `;">` + html.EscapeString(nonEmptyOr(m.InputPer1M, "—")) + `</div>`)
		w(`</td>`)
		w(`<td width="33%" style="padding:11px 12px;border-right:1px solid ` + skin.Border + `;">`)
		w(`<div style="font-size:11px;color:` + skin.Muted + `;">` + lblOutput + `</div>`)
		w(`<div style="margin-top:3px;font-size:16px;font-weight:800;color:` + skin.Ink + `;">` + html.EscapeString(nonEmptyOr(m.OutputPer1M, "—")) + `</div>`)
		w(`</td>`)
		w(`<td width="34%" style="padding:11px 12px;">`)
		w(`<div style="font-size:11px;color:` + skin.Muted + `;">` + lblCache + `</div>`)
		cacheLine := nonEmptyOr(m.CacheReadPer1M, "—")
		w(`<div style="margin-top:3px;font-size:16px;font-weight:800;color:` + skin.Accent + `;">` + html.EscapeString(cacheLine))
		if sav := strings.TrimSpace(m.CacheSavingsLabel); sav != "" {
			w(` <span style="font-size:11px;font-weight:700;">(` + html.EscapeString(sav) + `)</span>`)
		}
		w(`</div></td></tr></table>`)

		// Specs + copyable Model ID chip (light background!)
		w(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr>`)
		w(`<td style="font-size:12px;color:` + skin.SubInk + `;">`)
		w(`<span style="color:` + skin.Muted + `;">` + lblModelID + `: </span>`)
		w(`<code style="background-color:` + skin.CodeBg + `;border:1px solid ` + skin.Border + `;border-radius:6px;padding:3px 8px;font-family:'SFMono-Regular',Consolas,Menlo,monospace;font-size:12px;font-weight:700;color:` + skin.Primary + `;">` + html.EscapeString(strings.TrimSpace(m.ModelID)) + `</code>`)
		w(`</td>`)
		var specs []string
		if cw := strings.TrimSpace(m.ContextWindowLabel); cw != "" {
			specs = append(specs, cw)
		}
		if mo := strings.TrimSpace(m.MaxOutputLabel); mo != "" {
			specs = append(specs, mo)
		}
		if len(specs) > 0 {
			w(`<td align="right" style="font-size:11px;font-weight:600;color:` + skin.Muted + `;">` + html.EscapeString(strings.Join(specs, " · ")) + `</td>`)
		}
		w(`</tr></table>`)

		if len(m.Tags) > 0 {
			w(`<div style="margin-top:10px;">`)
			for i, tag := range m.Tags {
				if i >= 4 {
					break
				}
				if t := strings.TrimSpace(tag); t != "" {
					w(`<span style="display:inline-block;margin:2px 6px 2px 0;padding:3px 9px;background-color:` + skin.CodeBg + `;border:1px solid ` + skin.Border + `;border-radius:999px;font-size:11px;color:` + skin.SubInk + `;">` + html.EscapeString(t) + `</span>`)
				}
			}
			w(`</div>`)
		}
		w(`</td></tr></table></td></tr>`)
	}

	// Light-mode quickstart note
	if note := strings.TrimSpace(draft.QuickstartNote); note != "" {
		qsTitle := "⚡ 10 秒零改造接入："
		if isEn {
			qsTitle = "⚡ 10-Second Zero-Code Switch:"
		}
		w(`<tr><td style="padding:8px 28px 6px 28px;">`)
		w(`<div style="background-color:` + skin.CodeBg + `;border:1px solid ` + skin.Border + `;border-radius:12px;padding:12px 15px;font-size:12px;line-height:1.65;color:` + skin.SubInk + `;">`)
		w(`<strong style="color:` + skin.Ink + `;">` + qsTitle + `</strong> ` + html.EscapeString(note))
		w(`</div></td></tr>`)
	}

	// Primary CTA Button
	w(`<tr><td align="center" style="padding:18px 28px 24px 28px;">`)
	w(`<a href="` + html.EscapeString(ctaURL) + `" target="_blank" rel="noopener" style="display:inline-block;background-color:` + skin.Primary + `;color:` + skin.PrimaryInk + `;text-decoration:none;font-size:14px;font-weight:700;padding:13px 28px;border-radius:999px;">` + html.EscapeString(ctaLabel) + `</a>`)
	w(`</td></tr>`)

	// Footer with 1-click unsubscribe
	w(`<tr><td style="background-color:` + skin.CodeBg + `;border-top:1px solid ` + skin.Border + `;padding:16px 28px;font-size:11px;line-height:1.6;color:` + skin.Muted + `;text-align:center;">`)
	if isEn {
		w(`You are receiving this product update because you hold an active account on ` + html.EscapeString(brandName) + `.`)
		if safeUnsubURL != "" {
			w(` <a href="` + html.EscapeString(safeUnsubURL) + `" style="color:` + skin.SubInk + `;text-decoration:underline;">Unsubscribe from model release updates</a>.`)
		}
	} else {
		w(`您收到此邮件是因为您在 ` + html.EscapeString(brandName) + ` 拥有有效开发者账户（仅重要旗舰模型上新时发送）。`)
		if safeUnsubURL != "" {
			w(` 如不希望继续接收新模型上线通知，可随时 <a href="` + html.EscapeString(safeUnsubURL) + `" style="color:` + skin.SubInk + `;text-decoration:underline;">一键退订此类产品通知</a>。`)
		}
	}
	w(`</td></tr></table></td></tr></table></body></html>`)

	renderedHTML := b.String()

	// Build clean Markdown for optional synced In-App Bell Announcement
	var md strings.Builder
	wmd := func(s string) { _, _ = md.WriteString(s) }
	wmd("### " + headline + "\n\n")
	wmd(intro + "\n\n")
	for _, m := range models {
		disp := nonEmptyOr(m.DisplayName, m.ModelID)
		if isEn {
			wmd(fmt.Sprintf("- **`%s`** (%s) — Input **%s / 1M** · Output **%s / 1M**", m.ModelID, disp, nonEmptyOr(m.InputPer1M, "—"), nonEmptyOr(m.OutputPer1M, "—")))
			if c := strings.TrimSpace(m.CacheReadPer1M); c != "" {
				wmd(fmt.Sprintf(" · Cache Read **%s / 1M**", c))
			}
		} else {
			wmd(fmt.Sprintf("- **`%s`** (%s) — 输入 **%s / 1M** · 输出 **%s / 1M**", m.ModelID, disp, nonEmptyOr(m.InputPer1M, "—"), nonEmptyOr(m.OutputPer1M, "—")))
			if c := strings.TrimSpace(m.CacheReadPer1M); c != "" {
				wmd(fmt.Sprintf(" · 缓存读取 **%s / 1M**", c))
			}
		}
		if cw := strings.TrimSpace(m.ContextWindowLabel); cw != "" {
			wmd(" · " + cw)
		}
		wmd("\n")
	}
	if note := strings.TrimSpace(draft.QuickstartNote); note != "" {
		wmd("\n> " + note + "\n")
	}

	return ModelLaunchEmailRendered{
		Subject:              subject,
		HTML:                 renderedHTML,
		ByteLength:           len(renderedHTML),
		AnnouncementTitle:    headline,
		AnnouncementMarkdown: strings.TrimSpace(md.String()),
	}, nil
}

func nonEmptyOr(val, fallback string) string {
	if t := strings.TrimSpace(val); t != "" {
		return t
	}
	return fallback
}

// MaskEmailForAudit masks an email address (e.g. "zhangsan@gmail.com" -> "z***n@gmail.com")
// so admin dry-run previews confirm real domain composition without exposing raw PII.
func MaskEmailForAudit(raw string) string {
	trimmed := strings.TrimSpace(raw)
	at := strings.LastIndexByte(trimmed, '@')
	if at <= 0 || at >= len(trimmed)-1 {
		return "***"
	}
	local := []rune(trimmed[:at])
	domain := trimmed[at+1:]
	if len(local) <= 1 {
		return "*@" + domain
	}
	if len(local) == 2 {
		return string(local[0]) + "*@" + domain
	}
	return string(local[0]) + "***" + string(local[len(local)-1]) + "@" + domain
}

func isPlaceholderOrInternalEmailDomain(domain string, excludeInternal bool) bool {
	d := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(domain, ".")))
	if d == "" || !strings.Contains(d, ".") {
		return true
	}
	for blocked := range modelLaunchBuiltInPlaceholderDomains {
		if d == blocked || strings.HasSuffix(d, "."+blocked) {
			return true
		}
	}
	if excludeInternal {
		for internal := range modelLaunchInternalBrandDomains {
			if d == internal || strings.HasSuffix(d, "."+internal) {
				return true
			}
		}
	}
	return false
}

// DefaultMXLookup verifies whether a domain publishes MX (or fallback A/AAAA) records.
func DefaultMXLookup(ctx context.Context, domain string) (bool, error) {
	resolver := net.DefaultResolver
	mxs, err := resolver.LookupMX(ctx, domain)
	if err == nil && len(mxs) > 0 {
		return true, nil
	}
	addrs, addrErr := resolver.LookupIPAddr(ctx, domain)
	if addrErr == nil && len(addrs) > 0 {
		return true, nil
	}
	return false, err
}

// ResolveModelLaunchRecipients runs the 4-layer anti-bounce & anti-relay recipient pipeline:
// 1) Audience filter (all_customers / recharged_or_paid / trust_whitelisted_only + exclude_admins)
// 2) Merge primary email + verified active balance_notify_extra_emails, case-insensitive dedup
// 3) Strip placeholder/disposable/internal domains (@tk.com, @2fa.vc, @example.*, etc.), registration blacklist, & optional MX check
// 4) Strip users who clicked 1-click unsubscribe for product.model_release
func ResolveModelLaunchRecipients(
	ctx context.Context,
	users []User,
	input ModelLaunchRecipientFilterInput,
	settingSvc *SettingService,
	notifSvc *NotificationEmailService,
	mxLookup func(ctx context.Context, domain string) (bool, error),
) ([]ModelLaunchResolvedRecipient, ModelLaunchRecipientAuditResult) {
	audience := strings.TrimSpace(input.Audience)
	switch audience {
	case ModelLaunchAudienceRechargedOrPaid, ModelLaunchAudienceTrustWhitelisted:
	default:
		audience = ModelLaunchAudienceAllCustomers
	}
	excludeAdmins := true
	if input.ExcludeAdmins != nil {
		excludeAdmins = *input.ExcludeAdmins
	}
	excludeInternal := true
	if input.ExcludeInternalDomains != nil {
		excludeInternal = *input.ExcludeInternalDomains
	}
	if mxLookup == nil {
		mxLookup = DefaultMXLookup
	}

	audit := ModelLaunchRecipientAuditResult{
		Audience:      audience,
		MaskedSamples: []string{},
	}

	seenEmails := make(map[string]bool)
	mxCache := make(map[string]bool)
	var mxMu sync.Mutex
	checkDomainMX := func(domain string) bool {
		if !input.CheckMX {
			return true
		}
		mxMu.Lock()
		cached, ok := mxCache[domain]
		mxMu.Unlock()
		if ok {
			return cached
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		valid, _ := mxLookup(lookupCtx, domain)
		mxMu.Lock()
		mxCache[domain] = valid
		mxMu.Unlock()
		return valid
	}

	eligible := make([]ModelLaunchResolvedRecipient, 0, len(users))

	for i := range users {
		u := &users[i]
		if u.DeletedAt != nil || !u.IsActive() {
			continue
		}
		audit.TotalActiveUsers++

		if excludeAdmins && u.IsAdmin() {
			audit.FilteredAdminCount++
			continue
		}

		switch audience {
		case ModelLaunchAudienceRechargedOrPaid:
			if u.TotalRecharged <= 0 && u.Balance <= 0 {
				continue
			}
		case ModelLaunchAudienceTrustWhitelisted:
			if !u.TrustReportEnabled {
				continue
			}
		}
		audit.AudienceMatchedUsers++

		type candidateAddr struct {
			raw     string
			isExtra bool
		}
		candidates := make([]candidateAddr, 0, 1+len(u.BalanceNotifyExtraEmails))
		if strings.TrimSpace(u.Email) != "" {
			candidates = append(candidates, candidateAddr{raw: u.Email, isExtra: false})
		}
		for _, extra := range u.BalanceNotifyExtraEmails {
			if extra.Verified && !extra.Disabled && strings.TrimSpace(extra.Email) != "" {
				candidates = append(candidates, candidateAddr{raw: extra.Email, isExtra: true})
			}
		}

		userHasDeliverableEmail := false
		for _, cand := range candidates {
			trimmed := strings.TrimSpace(cand.raw)
			parsed, err := mail.ParseAddress(trimmed)
			addr := trimmed
			if err == nil && parsed != nil && parsed.Address != "" {
				addr = strings.TrimSpace(parsed.Address)
			}
			lower := strings.ToLower(addr)
			at := strings.LastIndexByte(lower, '@')
			if err != nil || at <= 0 || at >= len(lower)-1 || strings.ContainsAny(lower, " \t\r\n") {
				audit.FilteredInvalidOrMXCount++
				continue
			}
			if seenEmails[lower] {
				userHasDeliverableEmail = true
				continue
			}
			domain := lower[at+1:]
			if isPlaceholderOrInternalEmailDomain(domain, excludeInternal) {
				seenEmails[lower] = true
				audit.FilteredPlaceholderCount++
				continue
			}
			if settingSvc != nil && settingSvc.IsRegistrationEmailBlacklisted(ctx, lower) {
				seenEmails[lower] = true
				audit.FilteredBlacklistedCount++
				continue
			}
			if notifSvc != nil {
				if unsub, err := notifSvc.IsUnsubscribed(ctx, lower, NotificationEmailEventModelRelease); err == nil && unsub {
					seenEmails[lower] = true
					audit.FilteredUnsubscribedCount++
					continue
				}
			}
			if !checkDomainMX(domain) {
				seenEmails[lower] = true
				audit.FilteredInvalidOrMXCount++
				continue
			}

			seenEmails[lower] = true
			userHasDeliverableEmail = true
			displayName := strings.TrimSpace(u.Username)
			if displayName == "" {
				displayName = addr[:at]
			}
			eligible = append(eligible, ModelLaunchResolvedRecipient{
				Email:   addr,
				Name:    displayName,
				UserID:  u.ID,
				IsExtra: cand.isExtra,
			})
		}

		if !userHasDeliverableEmail {
			audit.ConsoleOnlyUsersCount++
		}
	}

	sort.Slice(eligible, func(i, j int) bool {
		return strings.ToLower(eligible[i].Email) < strings.ToLower(eligible[j].Email)
	})

	audit.EligibleCount = len(eligible)
	for i := 0; i < len(eligible) && i < 12; i++ {
		audit.MaskedSamples = append(audit.MaskedSamples, MaskEmailForAudit(eligible[i].Email))
	}
	return eligible, audit
}
