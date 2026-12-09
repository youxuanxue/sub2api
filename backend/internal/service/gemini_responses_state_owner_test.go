package service

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGeminiResponsesHistoryOwnerAndRetention(t *testing.T) {
	ctx := context.Background()
	svc := &GeminiMessagesCompatService{}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	body := []byte(`{"input":"hello"}`)
	_, items, store, _, err := svc.resolveGeminiResponsesPreviousHistory(ctx, c, body)
	require.NoError(t, err)
	require.True(t, store)
	svc.saveGeminiResponsesState(ctx, c, "anonymous", items, nil)
	_, found := svc.localResponsesState.Get("anonymous")
	require.False(t, found)
	c.Set("api_key", &APIKey{UserID: 17, ID: 33})
	svc.saveGeminiResponsesState(ctx, c, "owned", items, nil)
	require.WithinDuration(t, time.Now().Add(24*time.Hour), svc.localResponsesState.entries["owned"].expiresAt, time.Second)
	_, history, store, _, err := svc.resolveGeminiResponsesPreviousHistory(ctx, c, []byte(`{"previous_response_id":"owned","input":"continue","store":false}`))
	require.NoError(t, err)
	require.False(t, store)
	require.Len(t, history, 2)
	c.Set("api_key", &APIKey{UserID: 18, ID: 34})
	_, err = svc.loadGeminiResponsesState(ctx, c, "owned")
	require.ErrorIs(t, err, ErrGeminiResponsesStateNotFound)
	legacy, err := json.Marshal(geminiResponsesStoredState{Items: items})
	require.NoError(t, err)
	svc.localResponsesState.Set("unowned", legacy, time.Hour)
	_, err = svc.loadGeminiResponsesState(ctx, c, "unowned")
	require.ErrorIs(t, err, ErrGeminiResponsesStateNotFound)
}
