//go:build unit

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// End-to-end proof for the image billing handoff: DispatchImageGenerations
// against a tokensea-shaped upstream must surface the image output token count,
// which New API's dto.Usage cannot carry.
//
// The response body mirrors a real 2026-11-11 agent.tokensea.ai
// /v1/images/generations reply.
func TestDispatchImageGenerations_RecoversImageOutputTokens(t *testing.T) {
	ensureNewAPIDeps()

	const upstreamBody = `{"created":1794398461,"data":[{"b64_json":"iVBORw0KGgo="}],` +
		`"output_format":"png","quality":"low","size":"1024x1024",` +
		`"usage":{"input_tokens":12,"input_tokens_details":{"image_tokens":0,"text_tokens":12},` +
		`"output_tokens":196,"output_tokens_details":{"image_tokens":196,"text_tokens":0},` +
		`"total_tokens":208}}`

	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(upstreamBody))
	}))
	defer srv.Close()

	body, err := json.Marshal(map[string]any{
		"model":  "gpt-image-2.5-flare",
		"prompt": "a green leaf",
		"n":      1,
		"size":   "1024x1024",
	})
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req

	mapping, err := json.Marshal(map[string]string{"gpt-image-2.5-flare": "gpt-image-2.5-flare"})
	require.NoError(t, err)

	out, apiErr := DispatchImageGenerations(context.Background(), c, ChannelContextInput{
		ChannelType:      newapiconstant.ChannelTypeOpenAI,
		ChannelID:        454,
		BaseURL:          srv.URL,
		APIKey:           "sk-test",
		ModelMappingJSON: string(mapping),
	}, body)
	require.Nil(t, apiErr)

	require.Equal(t, "/v1/images/generations", gotPath)
	require.NotNil(t, out)
	require.NotNil(t, out.Usage)
	require.Equal(t, 1, out.ImageCount)
	require.Contains(t, rec.Body.String(), "iVBORw0KGgo=", "client must receive the full image payload")

	require.NotNil(t, out.ImageUsage, "observed image usage must be attached to the outcome")
	require.Equal(t, 196, out.ImageUsage.ImageOutputTokens)
	require.Zero(t, out.ImageUsage.ImageInputTokens)
}

// End-to-end proof for Gemini image generation dispatched via /v1/chat/completions
// on a newapi Gemini (channel_type=24) or OpenAI-compatible relay:
// DispatchChatCompletions must recover completion_tokens_details.image_tokens
// so TokenKey bills image output tokens at output_cost_per_image_token instead
// of plain text output price.
func TestDispatchChatCompletions_RecoversGeminiImageOutputTokens(t *testing.T) {
	ensureNewAPIDeps()

	t.Run("gemini_channel_type_24", func(t *testing.T) {
		const geminiUpstreamBody = `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/jpeg","data":"iVBORw0KGgo="}}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":1120,"thoughtsTokenCount":246,"totalTokenCount":1375,"promptTokensDetails":[{"modality":"TEXT","tokenCount":9}],"candidatesTokensDetails":[{"modality":"IMAGE","tokenCount":1120}]}}`

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(geminiUpstreamBody))
		}))
		defer srv.Close()

		body, err := json.Marshal(map[string]any{
			"model":    "gemini-3.1-flash-image",
			"messages": []map[string]any{{"role": "user", "content": "Draw a small green triangle"}},
		})
		require.NoError(t, err)

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		c.Request = req

		mapping, err := json.Marshal(map[string]string{"gemini-3.1-flash-image": "gemini-3.1-flash-image"})
		require.NoError(t, err)

		out, apiErr := DispatchChatCompletions(context.Background(), c, ChannelContextInput{
			ChannelType:      newapiconstant.ChannelTypeGemini,
			ChannelID:        653,
			BaseURL:          srv.URL,
			APIKey:           "sk-test",
			ModelMappingJSON: string(mapping),
		}, body)
		require.Nil(t, apiErr)
		require.NotNil(t, out)
		require.NotNil(t, out.Usage)
		require.Contains(t, rec.Body.String(), "iVBORw0KGgo=")
		require.NotNil(t, out.ImageUsage, "observed image usage must be attached to chat dispatch outcome")
		require.Equal(t, 1120, out.ImageUsage.ImageOutputTokens)
	})

	t.Run("openai_compat_channel_type_1", func(t *testing.T) {
		const chatUpstreamBody = `{"id":"chatcmpl-1","object":"chat.completion","created":1796800000,"model":"gemini-3-pro-image","choices":[{"index":0,"message":{"role":"assistant","content":"![image](data:image/jpeg;base64,iVBORw0KGgo=)"},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":1120,"total_tokens":1129,"prompt_tokens_details":{"text_tokens":9,"image_tokens":0},"completion_tokens_details":{"text_tokens":0,"image_tokens":1120,"reasoning_tokens":0}}}`

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(chatUpstreamBody))
		}))
		defer srv.Close()

		body, err := json.Marshal(map[string]any{
			"model":    "gemini-3-pro-image",
			"messages": []map[string]any{{"role": "user", "content": "Draw a small green triangle"}},
		})
		require.NoError(t, err)

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		c.Request = req

		mapping, err := json.Marshal(map[string]string{"gemini-3-pro-image": "gemini-3-pro-image"})
		require.NoError(t, err)

		out, apiErr := DispatchChatCompletions(context.Background(), c, ChannelContextInput{
			ChannelType:      newapiconstant.ChannelTypeOpenAI,
			ChannelID:        653,
			BaseURL:          srv.URL,
			APIKey:           "sk-test",
			ModelMappingJSON: string(mapping),
		}, body)
		require.Nil(t, apiErr)
		require.NotNil(t, out)
		require.NotNil(t, out.ImageUsage)
		require.Equal(t, 1120, out.ImageUsage.ImageOutputTokens)
	})
}
