package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAIResponsesTerminalAtEOF(t *testing.T) {
	for _, mode := range []string{"normal", "async", "passthrough"} {
		for _, complete := range []bool{false, true} {
			name := "truncated"
			if complete {
				name = "complete"
			}
			t.Run(mode+"/"+name, func(t *testing.T) {
				head := "data: " + `{"type":"response.completed","response":{"id":"resp_example","padding":"`
				line := head + strings.Repeat("x", 16384-len(head))
				if complete {
					line += `","usage":{"input_tokens":3,"output_tokens":2}}}`
				}
				upstream := "event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","delta":"hello"}` + "\n\nevent: response.completed\n" + line
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
				resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(upstream))}
				cfg := &config.Config{}
				if mode == "async" {
					cfg.Gateway.StreamDataIntervalTimeout = 30
				}
				svc := &OpenAIGatewayService{cfg: cfg, toolCorrector: NewCodexToolCorrector()}
				account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
				var err error
				if mode == "passthrough" {
					_, err = svc.handleStreamingResponsePassthrough(c.Request.Context(), resp, c, account, time.Now(), "model", "model")
				} else {
					_, err = svc.handleStreamingResponse(c.Request.Context(), resp, c, account, time.Now(), "model", "model")
				}
				require.Contains(t, recorder.Body.String(), "hello")
				if complete {
					require.NoError(t, err)
					require.Contains(t, recorder.Body.String(), `"type":"response.completed"`)
				} else {
					require.ErrorIs(t, err, ErrOpenAIUpstreamStreamTruncated)
					require.NotContains(t, recorder.Body.String(), `"type":"response.completed"`)
				}
			})
		}
	}
}
