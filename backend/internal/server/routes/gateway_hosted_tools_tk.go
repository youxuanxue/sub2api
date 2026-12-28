package routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type hostedToolProtocol string

const (
	hostedToolProtocolChat      hostedToolProtocol = "chat_completions"
	hostedToolProtocolResponses hostedToolProtocol = "responses"

	hostedToolsHeaderControl = "X-TokenKey-Hosted-Tools"
	hostedToolsHeaderMode    = "X-TokenKey-Hosted-Tools-Mode"
	hostedToolsHeaderSteps   = "X-TokenKey-Hosted-Tools-Steps"
	hostedToolsHeaderCalls   = "X-TokenKey-Hosted-Tools-Calls"
	hostedToolsHeaderUsed    = "X-TokenKey-Hosted-Tools-Used"
	hostedToolsHeaderCostUSD = "X-TokenKey-Hosted-Tools-Cost-USD"

	hostedToolsMaxIngressBodyBytes = 1 << 20 // 1 MiB safety cap for server-side loop inspection
)

type hostedToolCallIntent struct {
	CallID    string
	Name      string
	Arguments string
	RawItem   json.RawMessage
}

// tkWrapHostedToolsLoop wraps /v1/chat/completions or /v1/responses dispatchers
// with TokenKey's server-side hosted tools loop (Meta-Harness Option 2 / TKDEV-T13).
//
// Invariant: strictly fail-open. Any ineligible key, client-provided tools[],
// malformed payload, or pre-tool error falls through transparently to `next`.
func tkWrapHostedToolsLoop(protocol hostedToolProtocol, next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c == nil || c.Request == nil || next == nil {
			if next != nil {
				next(c)
			}
			return
		}

		apiKey, ok := middleware.GetAPIKeyFromContext(c)
		if !ok || apiKey == nil {
			next(c)
			return
		}
		cfg, active := service.EffectiveHostedToolsForRequest(apiKey, c.GetHeader(hostedToolsHeaderControl))
		if !active {
			next(c)
			return
		}

		rawBody, err := readAndRestoreRequestBodyBounded(c.Request, hostedToolsMaxIngressBodyBytes)
		if err != nil || len(rawBody) == 0 || !gjson.ValidBytes(rawBody) {
			next(c)
			return
		}
		if !shouldRunHostedToolsLoop(protocol, rawBody) {
			next(c)
			return
		}

		var userID int64
		if subject, ok := middleware.GetAuthSubjectFromContext(c); ok {
			userID = subject.UserID
		} else if apiKey.UserID > 0 {
			userID = apiKey.UserID
		}
		reqID := strings.TrimSpace(c.GetHeader("X-Request-Id"))
		if reqID == "" {
			reqID = strings.TrimSpace(c.GetHeader("X-Client-Request-Id"))
		}

		runHostedToolsLoop(c, protocol, next, apiKey.ID, userID, reqID, cfg, rawBody)
	}
}

func readAndRestoreRequestBodyBounded(req *http.Request, limit int64) ([]byte, error) {
	if req == nil || req.Body == nil {
		return nil, nil
	}
	limited := io.LimitReader(req.Body, limit+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		// Reconstruct original stream without buffering entire oversized body.
		req.Body = io.NopCloser(io.MultiReader(bytes.NewReader(data), req.Body))
		return nil, io.ErrShortBuffer
	}
	req.Body = io.NopCloser(bytes.NewReader(data))
	req.ContentLength = int64(len(data))
	return data, nil
}

func shouldRunHostedToolsLoop(protocol hostedToolProtocol, body []byte) bool {
	// Never interfere when the caller already supplies client-side tools
	// (e.g. Claude Code, Codex CLI, Cline, OpenClaw).
	if tools := gjson.GetBytes(body, "tools"); tools.IsArray() && len(tools.Array()) > 0 {
		return false
	}
	if funcs := gjson.GetBytes(body, "functions"); funcs.IsArray() && len(funcs.Array()) > 0 {
		return false
	}
	if n := gjson.GetBytes(body, "n"); n.Exists() && n.Int() > 1 {
		return false
	}
	switch protocol {
	case hostedToolProtocolChat:
		msgs := gjson.GetBytes(body, "messages")
		return msgs.IsArray() && len(msgs.Array()) > 0
	case hostedToolProtocolResponses:
		if prev := strings.TrimSpace(gjson.GetBytes(body, "previous_response_id").String()); prev != "" {
			// Stateful server-side continuation stays untouched in MVP.
			return false
		}
		return gjson.GetBytes(body, "input").Exists()
	default:
		return false
	}
}

func runHostedToolsLoop(
	c *gin.Context,
	protocol hostedToolProtocol,
	next gin.HandlerFunc,
	apiKeyID, userID int64,
	reqID string,
	cfg service.HostedToolsConfig,
	origBody []byte,
) {
	clientStream := gjson.GetBytes(origBody, "stream").Bool()
	allowedTools := make(map[string]struct{}, len(cfg.Tools))
	for _, name := range cfg.Tools {
		allowedTools[name] = struct{}{}
	}

	turnBody, err := injectHostedToolsIntoRequest(protocol, origBody, cfg.Tools)
	if err != nil {
		// Fail-open: restore original body and pass straight through.
		c.Request.Body = io.NopCloser(bytes.NewReader(origBody))
		c.Request.ContentLength = int64(len(origBody))
		next(c)
		return
	}

	maxSteps := cfg.MaxSteps
	if maxSteps <= 0 {
		maxSteps = service.DefaultHostedToolsMaxSteps
	}
	if maxSteps > service.MaxHostedToolsSteps {
		maxSteps = service.MaxHostedToolsSteps
	}

	var (
		allRecords    []service.HostedToolCallRecord
		totalToolCost float64
		stepsUsed     int
		finalRec      *httptest.ResponseRecorder
	)

	// Up to maxSteps tool-capable turns + 1 final answer turn if tools were still requested on the last step.
	for step := 1; step <= maxSteps+1; step++ {
		stepsUsed = step
		isFinalForcedTurn := step == maxSteps+1
		callBody := turnBody
		if isFinalForcedTurn {
			callBody = stripHostedToolsForFinalAnswer(protocol, turnBody)
		}

		rec := invokeHostedLoopTurn(c, next, callBody)
		finalRec = rec

		if rec.Code < 200 || rec.Code >= 300 || !gjson.ValidBytes(rec.Body.Bytes()) {
			// Fail-open: if turn 1 fails cleanly before any tool ran, retry original untouched body once?
			// Returning the upstream error directly avoids double-billing on auth/quota/rate-limit errors.
			break
		}

		if isFinalForcedTurn {
			break
		}

		calls, assistantRaw := extractHostedToolCalls(protocol, rec.Body.Bytes(), allowedTools)
		if len(calls) == 0 {
			break
		}

		outputs := make([]string, len(calls))
		for i, call := range calls {
			spec, _ := service.LookupHostedToolSpec(call.Name)
			projectedCost := 0.0
			if cfg.BillingMode != service.HostedToolBillingModeIncluded {
				projectedCost = spec.UnitPriceUSD
			}
			if cfg.MaxToolCostPerReq > 0 && totalToolCost+projectedCost > cfg.MaxToolCostPerReq+1e-9 {
				blockedRec := service.HostedToolCallRecord{
					RequestID:    reqID,
					APIKeyID:     apiKeyID,
					UserID:       userID,
					ToolName:     call.Name,
					StepIndex:    step,
					Status:       "budget_blocked",
					UnitPriceUSD: spec.UnitPriceUSD,
					BilledUSD:    0,
					BillingMode:  cfg.BillingMode,
					ErrorSummary: "per-request hosted tool cost cap reached",
					CreatedAt:    time.Now().UTC(),
				}
				service.RecordHostedToolCall(c.Request.Context(), blockedRec)
				allRecords = append(allRecords, blockedRec)
				outputs[i] = `{"ok":false,"error":"per-request hosted tool cost limit reached; summarize using already collected observations"}`
				continue
			}

			out, toolRec := service.ExecuteHostedTool(c.Request.Context(), call.Name, call.Arguments, cfg.BillingMode)
			toolRec.RequestID = reqID
			toolRec.APIKeyID = apiKeyID
			toolRec.UserID = userID
			toolRec.StepIndex = step
			service.RecordHostedToolCall(c.Request.Context(), toolRec)
			allRecords = append(allRecords, toolRec)
			totalToolCost = math.Round((totalToolCost+toolRec.BilledUSD)*10000) / 10000
			outputs[i] = out
		}

		nextBody, appendErr := appendHostedToolTurn(protocol, turnBody, assistantRaw, calls, outputs)
		if appendErr != nil {
			// Fail-open: return last valid model response rather than failing the request.
			break
		}
		turnBody = nextBody
	}

	if finalRec == nil {
		c.Request.Body = io.NopCloser(bytes.NewReader(origBody))
		c.Request.ContentLength = int64(len(origBody))
		next(c)
		return
	}

	finalBody := finalRec.Body.Bytes()
	if finalRec.Code >= 200 && finalRec.Code < 300 && cfg.IncludeTrace && len(allRecords) > 0 {
		finalBody = prependHostedToolTrace(protocol, finalBody, allRecords, totalToolCost)
	}

	writeHostedToolsAuditHeaders(c.Writer.Header(), stepsUsed, allRecords, totalToolCost)

	if clientStream && finalRec.Code >= 200 && finalRec.Code < 300 && gjson.ValidBytes(finalBody) {
		writeHostedToolsFinalSSE(c, protocol, finalBody)
		return
	}

	copyNonHopHeaders(c.Writer.Header(), finalRec.Header())
	contentType := finalRec.Header().Get("Content-Type")
	if contentType == "" {
		contentType = "application/json; charset=utf-8"
	}
	c.Data(finalRec.Code, contentType, finalBody)
}

func injectHostedToolsIntoRequest(protocol hostedToolProtocol, origBody []byte, toolNames []string) ([]byte, error) {
	var toolDefs []map[string]any
	switch protocol {
	case hostedToolProtocolChat:
		toolDefs = service.ChatCompletionsToolDefs(toolNames)
	case hostedToolProtocolResponses:
		toolDefs = service.ResponsesToolDefs(toolNames)
	default:
		return origBody, fmt.Errorf("unsupported protocol: %s", protocol)
	}
	if len(toolDefs) == 0 {
		return origBody, fmt.Errorf("no valid hosted tool definitions")
	}

	body, err := sjson.SetBytes(origBody, "tools", toolDefs)
	if err != nil {
		return origBody, err
	}
	body, err = sjson.SetBytes(body, "tool_choice", "auto")
	if err != nil {
		return origBody, err
	}
	body, err = sjson.SetBytes(body, "stream", false)
	if err != nil {
		return origBody, err
	}
	if protocol == hostedToolProtocolChat && gjson.GetBytes(body, "stream_options").Exists() {
		body, _ = sjson.DeleteBytes(body, "stream_options")
	}
	return body, nil
}

func stripHostedToolsForFinalAnswer(protocol hostedToolProtocol, body []byte) []byte {
	out, err := sjson.DeleteBytes(body, "tools")
	if err == nil {
		body = out
	}
	out, err = sjson.DeleteBytes(body, "tool_choice")
	if err == nil {
		body = out
	}
	_ = protocol
	return body
}

func invokeHostedLoopTurn(orig *gin.Context, next gin.HandlerFunc, body []byte) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	subCtx, _ := gin.CreateTestContext(rec)

	reqCopy := orig.Request.Clone(orig.Request.Context())
	reqCopy.Body = io.NopCloser(bytes.NewReader(body))
	reqCopy.ContentLength = int64(len(body))
	reqCopy.Header = orig.Request.Header.Clone()
	reqCopy.Header.Del("Accept-Encoding")
	reqCopy.Header.Set("Content-Type", "application/json")
	subCtx.Request = reqCopy

	if len(orig.Params) > 0 {
		subCtx.Params = append(gin.Params(nil), orig.Params...)
	}
	if len(orig.Keys) > 0 {
		subCtx.Keys = make(map[string]any, len(orig.Keys))
		for k, v := range orig.Keys {
			subCtx.Keys[k] = v
		}
	}

	next(subCtx)
	return rec
}

func extractHostedToolCalls(
	protocol hostedToolProtocol,
	respBody []byte,
	allowed map[string]struct{},
) ([]hostedToolCallIntent, json.RawMessage) {
	switch protocol {
	case hostedToolProtocolChat:
		msg := gjson.GetBytes(respBody, "choices.0.message")
		if !msg.Exists() {
			return nil, nil
		}
		tc := msg.Get("tool_calls")
		if !tc.IsArray() {
			return nil, nil
		}
		arr := tc.Array()
		if len(arr) == 0 {
			return nil, nil
		}
		calls := make([]hostedToolCallIntent, 0, len(arr))
		for _, item := range arr {
			name := strings.TrimSpace(item.Get("function.name").String())
			if _, ok := allowed[name]; !ok {
				// If any requested tool is not one of our hosted tools, do not hijack.
				return nil, nil
			}
			callID := strings.TrimSpace(item.Get("id").String())
			if callID == "" {
				callID = fmt.Sprintf("call_tk_%d", len(calls)+1)
			}
			args := item.Get("function.arguments").String()
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			calls = append(calls, hostedToolCallIntent{
				CallID:    callID,
				Name:      name,
				Arguments: args,
				RawItem:   json.RawMessage(item.Raw),
			})
		}
		return calls, json.RawMessage(msg.Raw)

	case hostedToolProtocolResponses:
		output := gjson.GetBytes(respBody, "output")
		if !output.IsArray() {
			return nil, nil
		}
		var calls []hostedToolCallIntent
		for _, item := range output.Array() {
			if item.Get("type").String() != "function_call" {
				continue
			}
			name := strings.TrimSpace(item.Get("name").String())
			if _, ok := allowed[name]; !ok {
				return nil, nil
			}
			callID := strings.TrimSpace(item.Get("call_id").String())
			if callID == "" {
				callID = strings.TrimSpace(item.Get("id").String())
			}
			if callID == "" {
				callID = fmt.Sprintf("call_tk_%d", len(calls)+1)
			}
			args := item.Get("arguments").String()
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			calls = append(calls, hostedToolCallIntent{
				CallID:    callID,
				Name:      name,
				Arguments: args,
				RawItem:   json.RawMessage(item.Raw),
			})
		}
		return calls, nil
	default:
		return nil, nil
	}
}

func appendHostedToolTurn(
	protocol hostedToolProtocol,
	turnBody []byte,
	assistantMsgRaw json.RawMessage,
	calls []hostedToolCallIntent,
	outputs []string,
) ([]byte, error) {
	switch protocol {
	case hostedToolProtocolChat:
		msgsRes := gjson.GetBytes(turnBody, "messages")
		var messages []json.RawMessage
		if err := json.Unmarshal([]byte(msgsRes.Raw), &messages); err != nil {
			return nil, err
		}
		messages = append(messages, assistantMsgRaw)
		for i, call := range calls {
			toolMsg, err := json.Marshal(map[string]any{
				"role":         "tool",
				"tool_call_id": call.CallID,
				"name":         call.Name,
				"content":      outputs[i],
			})
			if err != nil {
				return nil, err
			}
			messages = append(messages, toolMsg)
		}
		encoded, err := json.Marshal(messages)
		if err != nil {
			return nil, err
		}
		return sjson.SetRawBytes(turnBody, "messages", encoded)

	case hostedToolProtocolResponses:
		inputRes := gjson.GetBytes(turnBody, "input")
		var items []json.RawMessage
		switch {
		case inputRes.IsArray():
			if err := json.Unmarshal([]byte(inputRes.Raw), &items); err != nil {
				return nil, err
			}
		case inputRes.Type == gjson.String:
			userItem, err := json.Marshal(map[string]any{
				"type":    "message",
				"role":    "user",
				"content": inputRes.String(),
			})
			if err != nil {
				return nil, err
			}
			items = append(items, userItem)
		default:
			return nil, fmt.Errorf("unsupported responses input type")
		}
		for i, call := range calls {
			fcItem, err := json.Marshal(map[string]any{
				"type":      "function_call",
				"call_id":   call.CallID,
				"name":      call.Name,
				"arguments": call.Arguments,
			})
			if err != nil {
				return nil, err
			}
			outItem, err := json.Marshal(map[string]any{
				"type":    "function_call_output",
				"call_id": call.CallID,
				"output":  outputs[i],
			})
			if err != nil {
				return nil, err
			}
			items = append(items, fcItem, outItem)
		}
		encoded, err := json.Marshal(items)
		if err != nil {
			return nil, err
		}
		return sjson.SetRawBytes(turnBody, "input", encoded)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", protocol)
	}
}

func formatHostedToolTraceMarkdown(records []service.HostedToolCallRecord, totalCost float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<details>\n<summary>🛠 TokenKey 托管工具轨迹（%d 次调用 · $%.4f）</summary>\n\n", len(records), totalCost)
	for _, r := range records {
		fmt.Fprintf(&b, "- Step %d · `%s` · %s · %dms · $%.4f\n", r.StepIndex, r.ToolName, r.Status, r.DurationMs, r.BilledUSD)
	}
	_, _ = b.WriteString("\n</details>\n\n")
	return b.String()
}

func prependHostedToolTrace(protocol hostedToolProtocol, body []byte, records []service.HostedToolCallRecord, totalCost float64) []byte {
	trace := formatHostedToolTraceMarkdown(records, totalCost)
	switch protocol {
	case hostedToolProtocolChat:
		content := gjson.GetBytes(body, "choices.0.message.content")
		if content.Type == gjson.String {
			if updated, err := sjson.SetBytes(body, "choices.0.message.content", trace+content.String()); err == nil {
				return updated
			}
		}
	case hostedToolProtocolResponses:
		outArr := gjson.GetBytes(body, "output")
		if outArr.IsArray() {
			for i, item := range outArr.Array() {
				if item.Get("type").String() != "message" {
					continue
				}
				contentArr := item.Get("content")
				if !contentArr.IsArray() {
					continue
				}
				for j, part := range contentArr.Array() {
					if part.Get("type").String() == "output_text" {
						path := fmt.Sprintf("output.%d.content.%d.text", i, j)
						if updated, err := sjson.SetBytes(body, path, trace+part.Get("text").String()); err == nil {
							return updated
						}
					}
				}
			}
		}
	}
	return body
}

func writeHostedToolsAuditHeaders(hdr http.Header, steps int, records []service.HostedToolCallRecord, totalCost float64) {
	hdr.Set(hostedToolsHeaderMode, "active")
	hdr.Set(hostedToolsHeaderSteps, strconv.Itoa(steps))
	hdr.Set(hostedToolsHeaderCalls, strconv.Itoa(len(records)))
	hdr.Set(hostedToolsHeaderCostUSD, fmt.Sprintf("%.4f", totalCost))
	if len(records) > 0 {
		seen := make(map[string]struct{}, len(records))
		used := make([]string, 0, len(records))
		for _, r := range records {
			if _, dup := seen[r.ToolName]; !dup {
				seen[r.ToolName] = struct{}{}
				used = append(used, r.ToolName)
			}
		}
		hdr.Set(hostedToolsHeaderUsed, strings.Join(used, ","))
	}
}

func copyNonHopHeaders(dst, src http.Header) {
	for k, vals := range src {
		lower := strings.ToLower(k)
		switch lower {
		case "content-length", "transfer-encoding", "connection", "content-encoding":
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func writeHostedToolsFinalSSE(c *gin.Context, protocol hostedToolProtocol, finalBody []byte) {
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Status(http.StatusOK)

	switch protocol {
	case hostedToolProtocolChat:
		id := gjson.GetBytes(finalBody, "id").String()
		if id == "" {
			id = "chatcmpl-tk-hosted"
		}
		model := gjson.GetBytes(finalBody, "model").String()
		created := gjson.GetBytes(finalBody, "created").Int()
		if created == 0 {
			created = time.Now().Unix()
		}
		content := gjson.GetBytes(finalBody, "choices.0.message.content").String()
		finishReason := gjson.GetBytes(finalBody, "choices.0.finish_reason").String()
		if finishReason == "" {
			finishReason = "stop"
		}

		writeSSEJSON := func(v any) {
			b, err := json.Marshal(v)
			if err != nil {
				return
			}
			_, _ = c.Writer.WriteString("data: " + string(b) + "\n\n")
		}

		writeSSEJSON(map[string]any{
			"id":      id,
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   model,
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]any{"role": "assistant", "content": content},
				"finish_reason": nil,
			}},
		})
		endChunk := map[string]any{
			"id":      id,
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   model,
			"choices": []map[string]any{{
				"index":         0,
				"delta":         map[string]any{},
				"finish_reason": finishReason,
			}},
		}
		if usage := gjson.GetBytes(finalBody, "usage"); usage.Exists() {
			endChunk["usage"] = json.RawMessage(usage.Raw)
		}
		writeSSEJSON(endChunk)
		_, _ = c.Writer.WriteString("data: [DONE]\n\n")
		c.Writer.Flush()

	case hostedToolProtocolResponses:
		text := extractResponsesOutputText(finalBody)
		if text != "" {
			delta, _ := json.Marshal(map[string]any{
				"type":  "response.output_text.delta",
				"delta": text,
			})
			_, _ = c.Writer.WriteString("event: response.output_text.delta\ndata: " + string(delta) + "\n\n")
		}
		completed, _ := json.Marshal(map[string]any{
			"type":     "response.completed",
			"response": json.RawMessage(finalBody),
		})
		_, _ = c.Writer.WriteString("event: response.completed\ndata: " + string(completed) + "\n\n")
		c.Writer.Flush()
	}
}

func extractResponsesOutputText(body []byte) string {
	if ot := gjson.GetBytes(body, "output_text"); ot.Type == gjson.String && ot.String() != "" {
		return ot.String()
	}
	var parts []string
	gjson.GetBytes(body, "output").ForEach(func(_, item gjson.Result) bool {
		if item.Get("type").String() != "message" {
			return true
		}
		item.Get("content").ForEach(func(_, c gjson.Result) bool {
			if c.Get("type").String() == "output_text" {
				if t := c.Get("text").String(); t != "" {
					parts = append(parts, t)
				}
			}
			return true
		})
		return true
	})
	return strings.Join(parts, "")
}
