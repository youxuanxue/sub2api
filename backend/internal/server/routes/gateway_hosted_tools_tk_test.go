//go:build unit

package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func setupHostedToolsTestEngine(
	protocol hostedToolProtocol,
	apiKey *service.APIKey,
	downstream gin.HandlerFunc,
) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	path := "/v1/chat/completions"
	if protocol == hostedToolProtocolResponses {
		path = "/v1/responses"
	}
	r.POST(path, func(c *gin.Context) {
		if apiKey != nil {
			c.Set(string(middleware.ContextKeyAPIKey), apiKey)
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: apiKey.UserID})
		}
		c.Next()
	}, tkWrapHostedToolsLoop(protocol, downstream))
	return r
}

func TestHostedToolsLoop_ChatCompletionsMultiStepAndBillingLedger(t *testing.T) {
	t.Setenv("TK_HOSTED_TOOLS_CANARY_KEY_IDS", "5,845")

	service.SetHostedWebSearchHook(func(_ context.Context, req websearch.SearchRequest) (*websearch.SearchResponse, error) {
		return &websearch.SearchResponse{
			Query: req.Query,
			Results: []websearch.SearchResult{
				{Title: "Q4 Revenue", URL: "https://example.com/q4", Snippet: "Revenue grew from 120M to 156M."},
			},
		}, nil
	})
	defer service.SetHostedWebSearchHook(nil)

	var (
		mu      sync.Mutex
		records []service.HostedToolCallRecord
	)
	service.SetHostedToolBillingSink(service.HostedToolBillingSinkFunc(func(_ context.Context, rec service.HostedToolCallRecord) {
		mu.Lock()
		records = append(records, rec)
		mu.Unlock()
	}))
	defer service.SetHostedToolBillingSink(nil)

	var seenTurns [][]byte
	downstream := func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		seenTurns = append(seenTurns, body)

		if len(seenTurns) == 1 {
			// Turn 1: assert hosted tools were injected and return 2 tool_calls.
			require.Equal(t, "auto", gjson.GetBytes(body, "tool_choice").String())
			require.Len(t, gjson.GetBytes(body, "tools").Array(), 2)
			c.JSON(http.StatusOK, gin.H{
				"id":      "chatcmpl-step1",
				"object":  "chat.completion",
				"created": 1735300000,
				"model":   "gpt-6.2-astra",
				"choices": []gin.H{{
					"index":         0,
					"finish_reason": "tool_calls",
					"message": gin.H{
						"role":    "assistant",
						"content": nil,
						"tool_calls": []gin.H{
							{
								"id":   "call_ws_1",
								"type": "function",
								"function": gin.H{
									"name":      service.HostedToolWebSearch,
									"arguments": `{"query":"Q4 Revenue"}`,
								},
							},
							{
								"id":   "call_calc_2",
								"type": "function",
								"function": gin.H{
									"name":      service.HostedToolSafeCalc,
									"arguments": `{"expression":"pct_change(120, 156)"}`,
								},
							},
						},
					},
				}},
			})
			return
		}

		// Turn 2: assert both tool observations were fed back cleanly.
		msgs := gjson.GetBytes(body, "messages").Array()
		require.Len(t, msgs, 4) // user + assistant(tool_calls) + 2x tool
		require.Equal(t, "tool", msgs[2].Get("role").String())
		require.Contains(t, msgs[2].Get("content").String(), "156M")
		require.Equal(t, "tool", msgs[3].Get("role").String())
		require.Contains(t, msgs[3].Get("content").String(), `"result":30`)

		c.JSON(http.StatusOK, gin.H{
			"id":      "chatcmpl-final",
			"object":  "chat.completion",
			"created": 1735300005,
			"model":   "gpt-6.2-astra",
			"choices": []gin.H{{
				"index":         0,
				"finish_reason": "stop",
				"message": gin.H{
					"role":    "assistant",
					"content": "Q4 revenue grew by 30% (120M -> 156M).",
				},
			}},
			"usage": gin.H{"prompt_tokens": 120, "completion_tokens": 18, "total_tokens": 138},
		})
	}

	apiKey := &service.APIKey{
		ID:     845,
		UserID: 1,
		HostedTools: service.HostedToolsConfig{
			Enabled:      true,
			Tools:        []string{service.HostedToolWebSearch, service.HostedToolSafeCalc},
			MaxSteps:     4,
			IncludeTrace: true,
			BillingMode:  service.HostedToolBillingModePerCall,
		},
	}
	r := setupHostedToolsTestEngine(hostedToolProtocolChat, apiKey, downstream)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{
		"model": "gpt-6.2-astra",
		"messages": [{"role": "user", "content": "Search Q4 revenue and compute growth %"}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-Id", "req-t13-chat-1")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, seenTurns, 2)
	require.Equal(t, "active", rec.Header().Get(hostedToolsHeaderMode))
	require.Equal(t, "2", rec.Header().Get(hostedToolsHeaderSteps))
	require.Equal(t, "2", rec.Header().Get(hostedToolsHeaderCalls))
	require.Equal(t, "tk_web_search,tk_safe_calc", rec.Header().Get(hostedToolsHeaderUsed))
	require.Equal(t, "0.0080", rec.Header().Get(hostedToolsHeaderCostUSD))

	content := gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.content").String()
	require.Contains(t, content, "<details>")
	require.Contains(t, content, "Q4 revenue grew by 30%")

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, records, 2)
	require.Equal(t, "req-t13-chat-1", records[0].RequestID)
	require.Equal(t, int64(845), records[0].APIKeyID)
	require.InDelta(t, 0.003, records[0].BilledUSD, 1e-6)
	require.InDelta(t, 0.005, records[1].BilledUSD, 1e-6)
}

func TestHostedToolsLoop_ChatCompletionsStreamingSSE(t *testing.T) {
	t.Setenv("TK_HOSTED_TOOLS_CANARY_KEY_IDS", "845")

	turn := 0
	downstream := func(c *gin.Context) {
		turn++
		body, _ := io.ReadAll(c.Request.Body)
		// Internal turns must always run non-streaming so tool_calls are parsed safely.
		require.False(t, gjson.GetBytes(body, "stream").Bool())
		if turn == 1 {
			c.JSON(http.StatusOK, gin.H{
				"id":    "chatcmpl-s1",
				"model": "gpt-6.2-astra",
				"choices": []gin.H{{
					"index":         0,
					"finish_reason": "tool_calls",
					"message": gin.H{
						"role": "assistant",
						"tool_calls": []gin.H{{
							"id":       "call_1",
							"type":     "function",
							"function": gin.H{"name": service.HostedToolSafeCalc, "arguments": `{"expression":"21*2"}`},
						}},
					},
				}},
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"id":      "chatcmpl-s2",
			"model":   "gpt-6.2-astra",
			"created": 1735300010,
			"choices": []gin.H{{
				"index":         0,
				"finish_reason": "stop",
				"message":       gin.H{"role": "assistant", "content": "The answer is 42."},
			}},
		})
	}

	apiKey := &service.APIKey{
		ID:     845,
		UserID: 1,
		HostedTools: service.HostedToolsConfig{
			Enabled: true,
			Tools:   []string{service.HostedToolSafeCalc},
		},
	}
	r := setupHostedToolsTestEngine(hostedToolProtocolChat, apiKey, downstream)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{
		"model": "gpt-6.2-astra",
		"stream": true,
		"messages": [{"role": "user", "content": "21*2=?"}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
	require.Equal(t, "1", rec.Header().Get(hostedToolsHeaderCalls))
	sse := rec.Body.String()
	require.Contains(t, sse, `"object":"chat.completion.chunk"`)
	require.Contains(t, sse, "The answer is 42.")
	require.Contains(t, sse, "data: [DONE]")
}

func TestHostedToolsLoop_ResponsesMultiStepAndSSE(t *testing.T) {
	t.Setenv("TK_HOSTED_TOOLS_CANARY_KEY_IDS", "5")

	turn := 0
	downstream := func(c *gin.Context) {
		turn++
		body, _ := io.ReadAll(c.Request.Body)
		if turn == 1 {
			require.Equal(t, "function", gjson.GetBytes(body, "tools.0.type").String())
			require.Contains(t, gjson.GetBytes(body, "tools.#.name").Raw, service.HostedToolSafeCalc)
			c.JSON(http.StatusOK, gin.H{
				"id":     "resp_step1",
				"object": "response",
				"status": "completed",
				"output": []gin.H{{
					"type":      "function_call",
					"call_id":   "fc_1",
					"name":      service.HostedToolSafeCalc,
					"arguments": `{"expression":"compound(100, 0.1, 2)"}`,
				}},
			})
			return
		}
		input := gjson.GetBytes(body, "input").Array()
		require.Len(t, input, 3) // user message + function_call + function_call_output
		require.Equal(t, "function_call_output", input[2].Get("type").String())
		require.Contains(t, input[2].Get("output").String(), `"result":121`)

		c.JSON(http.StatusOK, gin.H{
			"id":          "resp_step2",
			"object":      "response",
			"status":      "completed",
			"output_text": "Compounded total is 121.",
			"output": []gin.H{{
				"type": "message",
				"role": "assistant",
				"content": []gin.H{{
					"type": "output_text",
					"text": "Compounded total is 121.",
				}},
			}},
		})
	}

	apiKey := &service.APIKey{ID: 5, UserID: 1}
	r := setupHostedToolsTestEngine(hostedToolProtocolResponses, apiKey, downstream)

	// Opt-in via canary header on key #5 with stream=true.
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{
		"model": "gpt-6.3-astra",
		"stream": true,
		"input": "Compound 100 at 10% for 2 years"
	}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(hostedToolsHeaderControl, "on")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
	require.Equal(t, "tk_safe_calc", rec.Header().Get(hostedToolsHeaderUsed))
	require.Contains(t, rec.Body.String(), "event: response.output_text.delta")
	require.Contains(t, rec.Body.String(), "Compounded total is 121.")
	require.Contains(t, rec.Body.String(), "event: response.completed")
}

func TestHostedToolsLoop_FailOpenGuardsAndCostCap(t *testing.T) {
	t.Setenv("TK_HOSTED_TOOLS_CANARY_KEY_IDS", "845")

	t.Run("non-canary key passes straight through untouched", func(t *testing.T) {
		var seenBody []byte
		r := setupHostedToolsTestEngine(hostedToolProtocolChat, &service.APIKey{
			ID:          777,
			HostedTools: service.HostedToolsConfig{Enabled: true, Tools: []string{service.HostedToolSafeCalc}},
		}, func(c *gin.Context) {
			seenBody, _ = io.ReadAll(c.Request.Body)
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		raw := `{"model":"gpt-6.2-astra","messages":[{"role":"user","content":"hi"}]}`
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(raw))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.Empty(t, rec.Header().Get(hostedToolsHeaderMode))
		require.False(t, gjson.GetBytes(seenBody, "tools").Exists())
	})

	t.Run("client-supplied tools pass straight through untouched", func(t *testing.T) {
		var seenToolsLen int
		r := setupHostedToolsTestEngine(hostedToolProtocolChat, &service.APIKey{
			ID:          845,
			HostedTools: service.HostedToolsConfig{Enabled: true, Tools: []string{service.HostedToolSafeCalc}},
		}, func(c *gin.Context) {
			body, _ := io.ReadAll(c.Request.Body)
			seenToolsLen = len(gjson.GetBytes(body, "tools").Array())
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		raw := `{"model":"gpt-6.2-astra","tools":[{"type":"function","function":{"name":"bash"}}],"messages":[{"role":"user","content":"ls"}]}`
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(raw))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.Empty(t, rec.Header().Get(hostedToolsHeaderMode))
		require.Equal(t, 1, seenToolsLen)
	})

	t.Run("upstream error on turn 1 fails open without retrying", func(t *testing.T) {
		calls := 0
		r := setupHostedToolsTestEngine(hostedToolProtocolChat, &service.APIKey{
			ID:          845,
			HostedTools: service.HostedToolsConfig{Enabled: true, Tools: []string{service.HostedToolSafeCalc}},
		}, func(c *gin.Context) {
			calls++
			c.JSON(http.StatusTooManyRequests, gin.H{"error": gin.H{"message": "rate limited"}})
		})
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-6.2-astra","messages":[{"role":"user","content":"hi"}]}`))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusTooManyRequests, rec.Code)
		require.Equal(t, 1, calls)
	})

	t.Run("max_steps strips tools on final turn and cost cap blocks overspend", func(t *testing.T) {
		var lastReqHadTools bool
		turn := 0
		r := setupHostedToolsTestEngine(hostedToolProtocolChat, &service.APIKey{
			ID:     845,
			UserID: 1,
			HostedTools: service.HostedToolsConfig{
				Enabled:           true,
				Tools:             []string{service.HostedToolSafeCalc},
				MaxSteps:          1,
				BillingMode:       service.HostedToolBillingModePerCall,
				MaxToolCostPerReq: 0.001, // lower than $0.005 safe_calc price -> budget_blocked
			},
		}, func(c *gin.Context) {
			turn++
			body, _ := io.ReadAll(c.Request.Body)
			lastReqHadTools = gjson.GetBytes(body, "tools").Exists()
			if turn == 1 {
				c.JSON(http.StatusOK, gin.H{
					"choices": []gin.H{{
						"finish_reason": "tool_calls",
						"message": gin.H{
							"role": "assistant",
							"tool_calls": []gin.H{{
								"id":       "call_cap",
								"type":     "function",
								"function": gin.H{"name": service.HostedToolSafeCalc, "arguments": `{"expression":"1+1"}`},
							}},
						},
					}},
				})
				return
			}
			var parsed map[string]any
			require.NoError(t, json.Unmarshal(body, &parsed))
			require.Contains(t, string(body), "cost limit reached")
			c.JSON(http.StatusOK, gin.H{
				"choices": []gin.H{{
					"finish_reason": "stop",
					"message":       gin.H{"role": "assistant", "content": "Done within budget."},
				}},
			})
		})

		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-6.2-astra","messages":[{"role":"user","content":"1+1"}]}`))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, 2, turn)
		require.False(t, lastReqHadTools)
		require.Equal(t, "0.0000", rec.Header().Get(hostedToolsHeaderCostUSD))
		require.Contains(t, rec.Body.String(), "Done within budget.")
	})
}
