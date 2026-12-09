package service

import (
	"net/http"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/net/http/httpguts"
)

// AccountExtraUpstreamRequestIDHeader 是账户 extra 中的键，值为直接上游声明请求标识的响应头名。
// 未指定时按平台默认候选头顺序探测并记录第一条非空值。
const AccountExtraUpstreamRequestIDHeader = "upstream_request_id_header"

const (
	maxUpstreamRequestIDHeaderNameLen = 64
	// maxUsageUpstreamRequestIDLen 与 usage_logs.upstream_request_id VARCHAR(128) 对齐。
	maxUsageUpstreamRequestIDLen = 128
)

// defaultUpstreamRequestIDHeaderCandidates 是未配置账户时的探测顺序。
// 平台优先官方/惯用头，再回落中继与通用头；显式账户配置会跳过该列表、只读指定头。
func defaultUpstreamRequestIDHeaderCandidates(platform string) []string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case PlatformAnthropic:
		return []string{"request-id", "x-openai-request-id", "x-oneapi-request-id", "x-request-id"}
	case PlatformGemini, PlatformAntigravity:
		return []string{"x-goog-request-id", "x-openai-request-id", "x-oneapi-request-id", "x-request-id"}
	case PlatformGrok:
		return []string{"xai-request-id", "x-openai-request-id", "x-request-id"}
	case PlatformOpenAI, PlatformNewAPI:
		return []string{"x-openai-request-id", "x-oneapi-request-id", "x-request-id", "request-id"}
	default:
		return []string{
			"x-openai-request-id",
			"x-oneapi-request-id",
			"request-id",
			"x-request-id",
			"x-goog-request-id",
			"xai-request-id",
		}
	}
}

// UpstreamRequestIDHeaderName 返回账户指定的上游请求标识头名，未指定时为空串。
func UpstreamRequestIDHeaderName(account *Account) string {
	if account == nil {
		return ""
	}
	return strings.TrimSpace(account.GetExtraString(AccountExtraUpstreamRequestIDHeader))
}

// UpstreamRequestIDFromHeaders 从直接上游的响应头解析请求标识。
// 账户配置了头名时只读该头；未配置时按平台默认候选顺序取第一条非空值。
func UpstreamRequestIDFromHeaders(account *Account, h http.Header) string {
	if len(h) == 0 || account == nil {
		return ""
	}
	if name := UpstreamRequestIDHeaderName(account); name != "" {
		return strings.TrimSpace(h.Get(name))
	}
	for _, name := range defaultUpstreamRequestIDHeaderCandidates(account.Platform) {
		if id := strings.TrimSpace(h.Get(name)); id != "" {
			return id
		}
	}
	return ""
}

// usageUpstreamRequestIDPtr 生成落库到 usage_logs.upstream_request_id 的值。
// WS 轮次没有 HTTP 响应头，保持 nil；超长时截断到列宽而不是让整条用量行失败。
func usageUpstreamRequestIDPtr(account *Account, h http.Header, wsMode bool) *string {
	if wsMode {
		return nil
	}
	id := UpstreamRequestIDFromHeaders(account, h)
	if id == "" {
		return nil
	}
	if len(id) > maxUsageUpstreamRequestIDLen {
		id = id[:maxUsageUpstreamRequestIDLen]
		for len(id) > 0 && !utf8.ValidString(id) {
			id = id[:len(id)-1]
		}
	}
	if id == "" {
		return nil
	}
	return &id
}

// ValidateUpstreamRequestIDHeaderExtra 校验并规范化 extra 中的上游请求标识头名：
// 必须是合法的 HTTP 头字段名且不超过 64 字节；空白值视为未指定并从 extra 中移除。
func ValidateUpstreamRequestIDHeaderExtra(extra map[string]any) error {
	if extra == nil {
		return nil
	}
	raw, ok := extra[AccountExtraUpstreamRequestIDHeader]
	if !ok || raw == nil {
		return nil
	}
	name, ok := raw.(string)
	if !ok {
		return infraerrors.BadRequest("INVALID_UPSTREAM_REQUEST_ID_HEADER",
			"upstream_request_id_header must be a string")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		delete(extra, AccountExtraUpstreamRequestIDHeader)
		return nil
	}
	if len(name) > maxUpstreamRequestIDHeaderNameLen || !httpguts.ValidHeaderFieldName(name) {
		return infraerrors.BadRequest("INVALID_UPSTREAM_REQUEST_ID_HEADER",
			"upstream_request_id_header must be a valid HTTP header name of at most 64 bytes")
	}
	extra[AccountExtraUpstreamRequestIDHeader] = name
	return nil
}
