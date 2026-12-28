package schema

import (
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
	"github.com/Wei-Shaw/sub2api/internal/domain"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// APIKey holds the schema definition for the APIKey entity.
type APIKey struct {
	ent.Schema
}

func (APIKey) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "api_keys"},
	}
}

func (APIKey) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
		mixins.SoftDeleteMixin{},
	}
}

func (APIKey) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("user_id"),
		field.String("key").
			MaxLen(128).
			NotEmpty().
			Unique(),
		field.String("name").
			MaxLen(100).
			NotEmpty(),
		field.Int64("group_id").
			Optional().
			Nillable(),
		field.String("status").
			MaxLen(20).
			Default(domain.StatusActive),
		// 路由模式：direct（默认，绑定固定分组的旧行为）| universal（全能 Key：
		// 按请求模型+端点，在 key 主人有权访问的专属分组跨度内实时解析后端组）。
		// 默认 direct，保证存量 key 行为不变；新建 key 由 service 层默认置为 universal。
		// 见 docs/approved/universal-key-routing.md。
		field.Enum("routing_mode").
			Values("direct", "universal").
			Default("direct").
			Comment("API Key 路由模式：direct 绑定固定分组 | universal 全能 Key 按模型实时解析后端组"),
		field.Enum("routing_preference").
			Values("default", "tokensea_first").
			Default("default").
			Comment("API Key 供应偏好：default 默认调度 | tokensea_first 优先 tokensea Anthropic"),
		field.Time("last_used_at").
			Optional().
			Nillable().
			Comment("Last usage time of this API key"),
		field.JSON("ip_whitelist", []string{}).
			Optional().
			Comment("Allowed IPs/CIDRs, e.g. [\"192.168.1.100\", \"10.0.0.0/8\"]"),
		field.JSON("ip_blacklist", []string{}).
			Optional().
			Comment("Blocked IPs/CIDRs"),

		// ========== Quota fields ==========
		// Quota limit in USD (0 = unlimited)
		field.Float("quota").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Default(0).
			Comment("Quota limit in USD for this API key (0 = unlimited)"),
		// Used quota amount
		field.Float("quota_used").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Default(0).
			Comment("Used quota amount in USD"),
		// Expiration time (nil = never expires)
		field.Time("expires_at").
			Optional().
			Nillable().
			Comment("Expiration time for this API key (null = never expires)"),

		// ========== Rate limit fields ==========
		// Rate limit configuration (0 = unlimited)
		field.Float("rate_limit_5h").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Default(0).
			Comment("Rate limit in USD per 5 hours (0 = unlimited)"),
		field.Float("rate_limit_1d").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Default(0).
			Comment("Rate limit in USD per day (0 = unlimited)"),
		field.Float("rate_limit_7d").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Default(0).
			Comment("Rate limit in USD per 7 days (0 = unlimited)"),
		// Rate limit usage tracking
		field.Float("usage_5h").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Default(0).
			Comment("Used amount in USD for the current 5h window"),
		field.Float("usage_1d").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Default(0).
			Comment("Used amount in USD for the current 1d window"),
		field.Float("usage_7d").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Default(0).
			Comment("Used amount in USD for the current 7d window"),
		// Window start times
		field.Time("window_5h_start").
			Optional().
			Nillable().
			Comment("Start time of the current 5h rate limit window"),
		field.Time("window_1d_start").
			Optional().
			Nillable().
			Comment("Start time of the current 1d rate limit window"),
		field.Time("window_7d_start").
			Optional().
			Nillable().
			Comment("Start time of the current 7d rate limit window"),

		// ========== Quota notification fields (TokenKey) ==========
		field.Bool("quota_notify_enabled").
			Default(false).
			Comment("Enable per-API-key quota warning & exhaustion notifications"),
		field.String("quota_notify_email").
			MaxLen(255).
			Default("").
			Comment("Optional email recipient for per-API-key quota notifications"),
		field.Text("quota_notify_webhook_url").
			Default("").
			Comment("Optional HTTPS webhook URL (Feishu/WeCom/DingTalk/generic) for per-API-key quota notifications"),
		field.Int("quota_notify_threshold_pct").
			Default(80).
			Comment("Warning threshold percentage (1-99, default 80) for per-API-key quota notifications"),

		// ========== Autopilot smart routing mode (TokenKey) ==========
		field.String("auto_route_mode").
			MaxLen(32).
			Default("").
			Comment("Optional per-API-key default TokenKey Autopilot smart routing mode ('', 'auto', 'auto-code', 'auto-quality', 'auto-eco')"),

		// ========== Per-API-key model allowlist (TokenKey) ==========
		field.JSON("model_allowlist", domain.GroupModelAllowlist{}).
			Optional().
			Comment("Optional per-API-key model allowlist JSON {enabled: bool, models: string[]}"),

		// ========== Per-API-key server-side hosted tools (TokenKey TKDEV-T13) ==========
		field.JSON("hosted_tools", domain.HostedToolsConfig{}).
			Optional().
			Comment("Optional per-API-key server-side hosted tools config JSON"),

		// ========== Per-API-key Enterprise Tool-Call DLP policy (TokenKey) ==========
		field.JSON("tool_dlp_policy", domain.APIKeyToolDLPPolicy{}).
			Optional().
			Comment("Optional per-API-key Enterprise Tool-Call DLP firewall policy JSON"),
	}
}

func (APIKey) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("api_keys").
			Field("user_id").
			Unique().
			Required(),
		edge.From("group", Group.Type).
			Ref("api_keys").
			Field("group_id").
			Unique(),
		edge.To("usage_logs", UsageLog.Type),
	}
}

func (APIKey) Indexes() []ent.Index {
	return []ent.Index{
		// key 字段已在 Fields() 中声明 Unique()，无需重复索引
		index.Fields("user_id"),
		index.Fields("group_id"),
		index.Fields("status"),
		index.Fields("deleted_at"),
		index.Fields("last_used_at"),
		// Index for quota queries
		index.Fields("quota", "quota_used"),
		index.Fields("expires_at"),
	}
}
