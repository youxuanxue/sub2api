package bridge

import (
	"net/http"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
)

// ctxKeyUpstreamResponseHeaders stores a pre-strip snapshot of upstream response
// headers for billing/correlation. Client-facing writers still strip supplier
// identity; usage capture must read this snapshot instead of the allowlisted
// writer headers (x-openai-request-id is not client-allowlisted).
const ctxKeyUpstreamResponseHeaders = "tk_upstream_response_headers"

// upstreamHeaderFilter drops supplier identity headers before they reach the
// client. New API's response copy writes every upstream header onto the gin
// writer; the native OpenAI path already allowlists headers, and this wrapper
// applies that same policy on the adaptor path.
type upstreamHeaderFilter struct {
	gin.ResponseWriter
	preexisting http.Header
	captureInto *http.Header
	once        sync.Once
}

func filterUpstreamResponseHeaders(c *gin.Context) func() {
	if c == nil || c.Writer == nil {
		return func() {}
	}
	captured := make(http.Header)
	c.Set(ctxKeyUpstreamResponseHeaders, &captured)
	original := c.Writer
	c.Writer = &upstreamHeaderFilter{
		ResponseWriter: original,
		preexisting:    cloneHeader(original.Header()),
		captureInto:    &captured,
	}
	return func() { c.Writer = original }
}

// CapturedUpstreamResponseHeaders returns the pre-strip upstream response
// header snapshot captured by filterUpstreamResponseHeaders, or nil.
func CapturedUpstreamResponseHeaders(c *gin.Context) http.Header {
	if c == nil {
		return nil
	}
	raw, ok := c.Get(ctxKeyUpstreamResponseHeaders)
	if !ok || raw == nil {
		return nil
	}
	ptr, ok := raw.(*http.Header)
	if !ok || ptr == nil || len(*ptr) == 0 {
		return nil
	}
	return cloneHeader(*ptr)
}

func cloneHeader(src http.Header) http.Header {
	dst := make(http.Header, len(src))
	for key, values := range src {
		dst[key] = append([]string(nil), values...)
	}
	return dst
}

func (w *upstreamHeaderFilter) strip() {
	w.once.Do(func() {
		if w.captureInto != nil {
			*w.captureInto = cloneHeader(w.Header())
		}
		responseheaders.RetainClientResponseHeaders(w.Header(), w.preexisting, nil)
	})
}

func (w *upstreamHeaderFilter) WriteHeader(code int) {
	w.strip()
	w.ResponseWriter.WriteHeader(code)
}

func (w *upstreamHeaderFilter) WriteHeaderNow() {
	w.strip()
	w.ResponseWriter.WriteHeaderNow()
}

func (w *upstreamHeaderFilter) Flush() {
	w.strip()
	w.ResponseWriter.Flush()
}

func (w *upstreamHeaderFilter) Write(p []byte) (int, error) {
	w.strip()
	return w.ResponseWriter.Write(p)
}

func (w *upstreamHeaderFilter) WriteString(s string) (int, error) {
	w.strip()
	return w.ResponseWriter.WriteString(s)
}
