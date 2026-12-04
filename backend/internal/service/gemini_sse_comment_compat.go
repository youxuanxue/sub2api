package service

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// geminiClientRejectsSSEComments 判断下游会不会被非 "data:" SSE 帧打断。
//
// Antigravity CLI uses Go SDK framing without the SDK marker. Older Node SDKs
// also need heartbeat suppression because their parser stalls on non-data frames.
func geminiClientRejectsSSEComments(clientHint string) bool {
	hint := strings.ToLower(strings.TrimSpace(clientHint))
	if hint == "" {
		return false
	}
	// Real agy wire identity (fingerprint owner BuildUserAgent). Must be checked
	// before google-genai-sdk, because aidev_client never carries that marker.
	if strings.Contains(hint, "aidev_client") || strings.Contains(hint, "antigravity/cli/") {
		return true
	}
	_, version, ok := strings.Cut(hint, "google-genai-sdk/")
	if !ok {
		return false
	}
	if strings.Contains(hint, "gl-go/") || strings.Contains(hint, "gl-python/") {
		return true
	}
	if strings.Contains(hint, "gl-node/") {
		return jsGenAIVersionRejectsSSEComments(version)
	}
	return false
}

// jsGenAIVersionRejectsSSEComments 判断 js-genai 版本是否早于 1.32.0（能忽略注释的第一个版本）。
// version 以 "google-genai-sdk/" 之后的内容开头，例如 "1.30.0 gl-node/v24.22.3"。
// 解析不出版本时按新版本处理，保持原有的发心跳行为。
func jsGenAIVersionRejectsSSEComments(version string) bool {
	version, _, _ = strings.Cut(version, " ")
	majorStr, rest, ok := strings.Cut(version, ".")
	if !ok {
		return false
	}
	minorStr, _, _ := strings.Cut(rest, ".")
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return false
	}
	minor, err := strconv.Atoi(minorStr)
	if err != nil {
		return false
	}
	return major < 1 || (major == 1 && minor < 32)
}

// downstreamRejectsSSEComments 从请求头识别下游客户端（同时看 User-Agent 与 X-Goog-Api-Client）。
func downstreamRejectsSSEComments(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	return geminiClientRejectsSSEComments(c.GetHeader("User-Agent")) ||
		geminiClientRejectsSSEComments(c.GetHeader("X-Goog-Api-Client"))
}

// Only positively identified recent JS SDKs get upstream comment frames.
// Unknown clients retain the Gemini CLI whitespace heartbeat.
func geminiClientAcceptsRawSSEComments(c *gin.Context) bool {
	if c == nil || c.Request == nil || downstreamRejectsSSEComments(c) {
		return false
	}
	for _, hint := range []string{c.GetHeader("User-Agent"), c.GetHeader("X-Goog-Api-Client")} {
		_, version, found := strings.Cut(strings.ToLower(hint), "google-genai-sdk/")
		if found && strings.Contains(version, "gl-node/") {
			major, _, ok := strings.Cut(version, ".")
			if _, err := strconv.Atoi(major); ok && err == nil {
				return true
			}
		}
	}
	return false
}
