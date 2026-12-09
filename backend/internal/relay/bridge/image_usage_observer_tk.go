package bridge

import (
	"bytes"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// maxImageUsageCaptureBytes bounds what imageUsageObserver keeps in memory.
// Images and Chat Completions responses carry base64 payloads that can reach
// many MB; usage lives in the same JSON object, so the observer retains only a
// bounded window instead of the full body.
const maxImageUsageCaptureBytes = 64 << 10

// ImageUsageDetails is the subset of the OpenAI Images/Chat usage shape that
// New API's dto.Usage drops: dto.Usage has no output_tokens_details or
// completion_tokens_details.image_tokens, so image output tokens never reach
// TokenKey billing. Without it, token-priced image owners (gpt-image-2/2.5/2.6)
// fail closed and Gemini image models via Chat Completions get underbilled as
// plain text output tokens.
type ImageUsageDetails struct {
	ImageInputTokens  int
	ImageOutputTokens int
	TextOutputTokens  int
}

// imageUsageObserver tees the adaptor's client-facing writes for bridge
// dispatches (/v1/images/generations, /v1/chat/completions, /v1/responses) and
// recovers the image token breakdown from the upstream usage object. It never
// alters the bytes sent to the client.
//
// Non-streaming JSON: usage is normally the last top-level key, so the
// observer keeps the head and a rolling tail of the body. Streaming SSE:
// complete data lines are parsed directly; oversized data lines (e.g. a single
// chunk containing both a base64 image and terminal usage) retain a bounded
// rolling tail so their usage object is still recovered.
type imageUsageObserver struct {
	gin.ResponseWriter
	mu           sync.Mutex
	status       int
	head         []byte
	tail         []byte
	total        int
	lineBuf      bytes.Buffer
	lineOverflow bool
	lineTail     []byte
	sse          *ImageUsageDetails
}

func (w *imageUsageObserver) WriteHeader(code int) {
	w.mu.Lock()
	if w.status == 0 {
		w.status = code
	}
	w.mu.Unlock()
	w.ResponseWriter.WriteHeader(code)
}

func (w *imageUsageObserver) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.observe(p)
	w.mu.Unlock()
	return w.ResponseWriter.Write(p)
}

func (w *imageUsageObserver) WriteString(s string) (int, error) { return w.Write([]byte(s)) }
func (w *imageUsageObserver) Unwrap() http.ResponseWriter       { return w.ResponseWriter }

func (w *imageUsageObserver) observe(p []byte) {
	if len(p) == 0 {
		return
	}
	w.total += len(p)
	if room := maxImageUsageCaptureBytes - len(w.head); room > 0 {
		if room > len(p) {
			room = len(p)
		}
		w.head = append(w.head, p[:room]...)
	}
	w.tail = appendBoundedTail(w.tail, p)
	w.observeSSE(p)
}

func appendBoundedTail(dst, p []byte) []byte {
	if len(p) >= maxImageUsageCaptureBytes {
		dst = append(dst[:0], p[len(p)-maxImageUsageCaptureBytes:]...)
		return dst
	}
	dst = append(dst, p...)
	if len(dst) > maxImageUsageCaptureBytes {
		dst = append(dst[:0], dst[len(dst)-maxImageUsageCaptureBytes:]...)
	}
	return dst
}

// observeSSE scans complete "data:" lines. Lines longer than the capture bound
// (base64 image payloads) switch to a bounded rolling tail so usage at the end
// of an oversized chunk is still recovered without buffering the full payload.
func (w *imageUsageObserver) observeSSE(p []byte) {
	for len(p) > 0 {
		idx := bytes.IndexByte(p, '\n')
		if idx < 0 {
			w.appendSSELineFragment(p)
			return
		}
		w.appendSSELineFragment(p[:idx])
		w.finishSSELine()
		p = p[idx+1:]
	}
}

func (w *imageUsageObserver) appendSSELineFragment(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	if !w.lineOverflow && w.lineBuf.Len()+len(chunk) <= maxImageUsageCaptureBytes {
		_, _ = w.lineBuf.Write(chunk)
		return
	}
	if !w.lineOverflow {
		w.lineOverflow = true
		w.lineTail = appendBoundedTail(w.lineTail[:0], w.lineBuf.Bytes())
		w.lineBuf.Reset()
	}
	w.lineTail = appendBoundedTail(w.lineTail, chunk)
}

func (w *imageUsageObserver) finishSSELine() {
	if w.lineOverflow {
		if d, ok := imageUsageDetailsFromJSONFragment(w.lineTail); ok {
			w.sse = &d
		}
		w.lineOverflow = false
		w.lineTail = w.lineTail[:0]
		return
	}
	if w.lineBuf.Len() > 0 {
		w.processSSELine(w.lineBuf.Bytes())
		w.lineBuf.Reset()
	}
}

func (w *imageUsageObserver) processSSELine(line []byte) {
	line = bytes.TrimSpace(line)
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
	if len(payload) == 0 || !gjson.ValidBytes(payload) {
		return
	}
	if d, ok := imageUsageDetailsFromUsage(gjson.GetBytes(payload, "usage")); ok {
		w.sse = &d
	}
}

// Details returns the image token breakdown observed on the client-facing
// response, or ok=false when no usage object carried image tokens.
func (w *imageUsageObserver) Details() (ImageUsageDetails, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	status := w.status
	if status == 0 && w.ResponseWriter != nil {
		status = w.Status()
	}
	if status >= http.StatusBadRequest {
		return ImageUsageDetails{}, false
	}
	if w.lineOverflow || w.lineBuf.Len() > 0 {
		w.finishSSELine()
	}
	if w.sse != nil {
		return *w.sse, true
	}
	var body []byte
	if w.total <= maxImageUsageCaptureBytes {
		body = w.head
	} else {
		body = w.tail
	}
	return imageUsageDetailsFromJSONFragment(body)
}

// imageUsageDetailsFromJSONFragment reads usage from a complete JSON body, or
// from the tail fragment of one when the body exceeded the capture window.
func imageUsageDetailsFromJSONFragment(body []byte) (ImageUsageDetails, bool) {
	if len(body) == 0 {
		return ImageUsageDetails{}, false
	}
	if gjson.ValidBytes(body) {
		return imageUsageDetailsFromUsage(gjson.GetBytes(body, "usage"))
	}
	idx := bytes.LastIndex(body, []byte(`"usage"`))
	if idx < 0 {
		return ImageUsageDetails{}, false
	}
	rest := body[idx+len(`"usage"`):]
	colon := bytes.IndexByte(rest, ':')
	if colon < 0 {
		return ImageUsageDetails{}, false
	}
	value := gjson.ParseBytes(bytes.TrimSpace(rest[colon+1:]))
	return imageUsageDetailsFromUsage(value)
}

func imageUsageDetailsFromUsage(usage gjson.Result) (ImageUsageDetails, bool) {
	if !usage.Exists() || !usage.IsObject() {
		return ImageUsageDetails{}, false
	}
	d := ImageUsageDetails{
		ImageInputTokens:  int(firstPositive(usage.Get("input_tokens_details.image_tokens"), usage.Get("prompt_tokens_details.image_tokens"))),
		ImageOutputTokens: int(firstPositive(usage.Get("output_tokens_details.image_tokens"), usage.Get("completion_tokens_details.image_tokens"))),
		TextOutputTokens:  int(firstPositive(usage.Get("output_tokens_details.text_tokens"), usage.Get("completion_tokens_details.text_tokens"))),
	}
	if d.ImageOutputTokens <= 0 && d.ImageInputTokens <= 0 {
		return ImageUsageDetails{}, false
	}
	return d, true
}

func firstPositive(values ...gjson.Result) int64 {
	for _, v := range values {
		if n := v.Int(); n > 0 {
			return n
		}
	}
	return 0
}
