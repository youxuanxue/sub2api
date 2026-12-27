package routes

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	headerToolDLPMode       = "X-TokenKey-Tool-DLP-Mode"
	headerToolDLPAction     = "X-TokenKey-Tool-DLP-Action"
	headerToolDLPFindings   = "X-TokenKey-Tool-DLP-Findings"
	headerToolDLPCategories = "X-TokenKey-Tool-DLP-Categories"

	maxToolDLPRequestBufferBytes  = 4 << 20
	maxToolDLPResponseBufferBytes = 2 << 20
)

// tkWrapToolDLPFirewall wraps a gateway inference handler with Enterprise Tool-Call DLP inspection.
// Zero-overhead fast path for keys without ToolDLPPolicy enabled or outside the canary allowlist.
// Strictly Fail-Open on oversized bodies, malformed payloads, or unexpected errors.
func tkWrapToolDLPFirewall(endpoint string, next gin.HandlerFunc) gin.HandlerFunc {
	return tkWrapToolDLPFirewallWithEngine(endpoint, service.DefaultToolDLPFirewall(), next)
}

func tkWrapToolDLPFirewallWithEngine(endpoint string, firewall *service.ToolDLPFirewall, next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c == nil || c.Request == nil || firewall == nil {
			next(c)
			return
		}
		apiKey, ok := middleware.GetAPIKeyFromContext(c)
		if !ok || apiKey == nil || !apiKey.ToolDLPPolicyEnabled() || !service.IsToolDLPCanaryAllowed(apiKey.ID) {
			next(c)
			return
		}

		body, restoreOnly, err := readBoundedBodyForToolDLP(c.Request.Body, maxToolDLPRequestBufferBytes)
		if err != nil {
			// Fail-Open: restore whatever was read and forward transparently.
			if restoreOnly != nil {
				c.Request.Body = restoreOnly
			}
			next(c)
			return
		}
		if restoreOnly != nil {
			// Body exceeded maxToolDLPRequestBufferBytes -> Fail-Open passthrough.
			c.Request.Body = restoreOnly
			next(c)
			return
		}

		meta := service.ToolDLPRequestMeta{
			RequestID: strings.TrimSpace(c.GetHeader("X-Request-Id")),
			UserID:    apiKey.UserID,
			APIKeyID:  apiKey.ID,
			Endpoint:  endpoint,
			Model:     strings.TrimSpace(gjson.GetBytes(body, "model").String()),
		}

		ingressDecision := firewall.InspectIngress(c.Request.Context(), apiKey.ToolDLPPolicy, meta, body)
		applyToolDLPHeaders(c.Writer.Header(), ingressDecision)

		if ingressDecision.Blocked {
			writeToolDLPBlockedError(c, endpoint, ingressDecision)
			return
		}

		effectiveBody := body
		if ingressDecision.Mutated && len(ingressDecision.SanitizedBody) > 0 {
			effectiveBody = ingressDecision.SanitizedBody
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(effectiveBody))
		c.Request.ContentLength = int64(len(effectiveBody))

		// For non-streaming requests, also inspect model-emitted tool calls on egress
		// before returning destructive shell/SQL payloads to the client harness.
		isStream := gjson.GetBytes(effectiveBody, "stream").Bool()
		if isStream {
			next(c)
			return
		}

		capture := newToolDLPResponseBuffer(c.Writer, maxToolDLPResponseBufferBytes)
		origWriter := c.Writer
		c.Writer = capture
		next(c)
		c.Writer = origWriter

		if capture.passedThrough {
			return
		}

		statusCode := capture.status
		if statusCode == 0 {
			statusCode = http.StatusOK
		}
		respBytes := capture.buf.Bytes()
		contentType := strings.ToLower(origWriter.Header().Get("Content-Type"))

		if statusCode >= 200 && statusCode < 300 && strings.Contains(contentType, "application/json") && len(respBytes) > 0 {
			egressDecision := firewall.InspectEgress(c.Request.Context(), apiKey.ToolDLPPolicy, meta, respBytes)
			if len(egressDecision.Findings) > 0 {
				mergeToolDLPHeaders(origWriter.Header(), ingressDecision, egressDecision)
				if egressDecision.Blocked {
					origWriter.Header().Del("Content-Length")
					writeToolDLPBlockedError(c, endpoint, egressDecision)
					return
				}
				if egressDecision.Mutated && len(egressDecision.SanitizedBody) > 0 {
					respBytes = egressDecision.SanitizedBody
					origWriter.Header().Set("Content-Length", strconv.Itoa(len(respBytes)))
				}
			}
		}

		origWriter.WriteHeader(statusCode)
		if len(respBytes) > 0 {
			_, _ = origWriter.Write(respBytes)
		}
	}
}

func readBoundedBodyForToolDLP(rc io.ReadCloser, maxBytes int64) ([]byte, io.ReadCloser, error) {
	if rc == nil {
		return nil, nil, nil
	}
	limited := io.LimitReader(rc, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, io.NopCloser(io.MultiReader(bytes.NewReader(data), rc)), err
	}
	if int64(len(data)) > maxBytes {
		return nil, struct {
			io.Reader
			io.Closer
		}{
			Reader: io.MultiReader(bytes.NewReader(data), rc),
			Closer: rc,
		}, nil
	}
	_ = rc.Close()
	return data, nil, nil
}

func applyToolDLPHeaders(h http.Header, decision service.ToolDLPDecision) {
	if h == nil || !decision.Evaluated {
		return
	}
	if decision.PolicyMode != "" {
		h.Set(headerToolDLPMode, decision.PolicyMode)
	}
	if decision.Action != "" {
		h.Set(headerToolDLPAction, decision.Action)
	}
	h.Set(headerToolDLPFindings, strconv.Itoa(len(decision.Findings)))
	if len(decision.Categories) > 0 {
		h.Set(headerToolDLPCategories, strings.Join(decision.Categories, ","))
	}
}

func mergeToolDLPHeaders(h http.Header, ingress, egress service.ToolDLPDecision) {
	if h == nil {
		return
	}
	totalFindings := len(ingress.Findings) + len(egress.Findings)
	action := egress.Action
	if ingress.Action == service.ToolDLPActionRedacted && action == service.ToolDLPActionAudit {
		action = service.ToolDLPActionRedacted
	}
	catSet := make(map[string]struct{}, len(ingress.Categories)+len(egress.Categories))
	cats := make([]string, 0, len(ingress.Categories)+len(egress.Categories))
	for _, c := range append(append([]string(nil), ingress.Categories...), egress.Categories...) {
		if _, ok := catSet[c]; ok {
			continue
		}
		catSet[c] = struct{}{}
		cats = append(cats, c)
	}
	if egress.PolicyMode != "" {
		h.Set(headerToolDLPMode, egress.PolicyMode)
	}
	h.Set(headerToolDLPAction, action)
	h.Set(headerToolDLPFindings, strconv.Itoa(totalFindings))
	if len(cats) > 0 {
		h.Set(headerToolDLPCategories, strings.Join(cats, ","))
	}
}

func writeToolDLPBlockedError(c *gin.Context, endpoint string, decision service.ToolDLPDecision) {
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalPolicyDenied)
	msg := decision.BlockReason
	if msg == "" {
		msg = "Blocked by TokenKey Enterprise Tool-Call DLP firewall"
	}
	errObj := gin.H{
		"type":       "permission_error",
		"code":       "TOOL_DLP_BLOCKED",
		"message":    msg,
		"categories": decision.Categories,
	}
	if strings.Contains(endpoint, "/messages") {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"type":  "error",
			"error": errObj,
		})
		return
	}
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"error": errObj,
	})
}

// toolDLPResponseBuffer captures small JSON responses for egress DLP scanning and automatically
// falls back to direct passthrough on SSE streams or responses exceeding maxBytes (Fail-Open).
type toolDLPResponseBuffer struct {
	gin.ResponseWriter
	buf           bytes.Buffer
	status        int
	maxBytes      int
	passedThrough bool
}

func newToolDLPResponseBuffer(w gin.ResponseWriter, maxBytes int) *toolDLPResponseBuffer {
	return &toolDLPResponseBuffer{
		ResponseWriter: w,
		status:         http.StatusOK,
		maxBytes:       maxBytes,
	}
}

func (w *toolDLPResponseBuffer) WriteHeader(code int) {
	w.status = code
	if w.passedThrough {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if strings.Contains(strings.ToLower(w.Header().Get("Content-Type")), "text/event-stream") {
		w.switchToPassthrough()
	}
}

func (w *toolDLPResponseBuffer) WriteHeaderNow() {
	if w.passedThrough {
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *toolDLPResponseBuffer) Write(data []byte) (int, error) {
	if w.passedThrough {
		return w.ResponseWriter.Write(data)
	}
	if strings.Contains(strings.ToLower(w.Header().Get("Content-Type")), "text/event-stream") ||
		w.buf.Len()+len(data) > w.maxBytes {
		w.switchToPassthrough()
		return w.ResponseWriter.Write(data)
	}
	return w.buf.Write(data)
}

func (w *toolDLPResponseBuffer) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *toolDLPResponseBuffer) Flush() {
	if !w.passedThrough {
		w.switchToPassthrough()
	}
	w.ResponseWriter.Flush()
}

func (w *toolDLPResponseBuffer) switchToPassthrough() {
	if w.passedThrough {
		return
	}
	w.passedThrough = true
	w.ResponseWriter.WriteHeader(w.status)
	if w.buf.Len() > 0 {
		_, _ = w.ResponseWriter.Write(w.buf.Bytes())
		w.buf.Reset()
	}
}
