//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type refusalCacheStub struct {
	GatewayCache
	outcomes []string
	err      error
}

func (c *refusalCacheStub) KiroRefusalGuard(_ context.Context, _, _, _, outcome string) (string, error) {
	c.outcomes = append(c.outcomes, outcome)
	return "key-blocked", c.err
}

func TestKiroRefusalClassification(t *testing.T) {
	cache := &refusalCacheStub{err: errors.New("redis unavailable")}
	s := &GatewayService{cache: cache}
	ctx, g := s.CheckKiroRefusals(context.Background(), 729, "claude-opus-5-5", &ParsedRequest{})
	require.False(t, IsKiroContentFilterBypassed(ctx))
	require.Empty(t, g.session)
	a := &Account{Platform: PlatformKiro}
	g.Record(ctx, a, false, &KiroModelTemporarilyRestrictedError{})
	g.Record(ctx, a, false, errors.New("429"))
	g.Record(ctx, &Account{Platform: PlatformAnthropic}, true, nil)
	g.Record(ctx, a, true, nil)
	g.Record(ctx, a, false, &KiroContentFilteredError{})
	require.Equal(t, []string{"check", "success"}, cache.outcomes)
	cache.err = nil
	ctx, g = s.CheckKiroRefusals(ctx, 729, "claude-opus-5-5", &ParsedRequest{ExplicitStickyKey: StickyKey{Source: StickyKeySourceClientSessionID, Value: "private"}})
	require.Equal(t, "key:729", g.scope, "scope must be cross-model per API key")
	require.NotEmpty(t, g.session)
	require.NotContains(t, g.session, "private")
	require.Empty(t, tkFilterCandidatePathsByTrafficProfile(ctx, []*candidateExecutionPath{{account: a}}))
	require.True(t, g.Limited(ErrUniversalCapacityUnavailable))
	require.False(t, g.Limited(errors.New("other")))
}

type refusalSettings struct {
	SettingRepository
	url string
}

func (s refusalSettings) GetValue(context.Context, string) (string, error) {
	return fmt.Sprintf(`{"feishu":{"enabled":true,"webhook_url":%q}}`, s.url), nil
}

func TestKiroRefusalFeishu(t *testing.T) {
	body := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body <- string(data)
		_, _ = io.WriteString(w, `{"code":0}`)
	}))
	defer server.Close()
	g := &KiroRefusalGuard{keyID: 729, model: "claude-opus-5-5", settings: &SettingService{settingRepo: refusalSettings{url: server.URL}}}
	g.notify("1h", "3/4")
	select {
	case payload := <-body:
		for _, field := range []string{"729", "claude-opus-5-5", "3/4", "1h"} {
			require.Contains(t, payload, field)
		}
	case <-time.After(time.Second):
		t.Fatal("missing alert")
	}
}
