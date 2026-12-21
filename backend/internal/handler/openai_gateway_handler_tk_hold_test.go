package handler

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// The output-token count feeds the pre-flight hold. Explicit field spellings
// must still be honored as hard reserve inputs, while omitted ceilings use the
// low UX reserve instead of a model-sized maximum that can poison auth balance
// snapshots for several minutes.
func TestTkParseMaxOutputTokens(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{"chat max_tokens", `{"max_tokens":1024}`, 1024},
		{"chat max_completion_tokens", `{"max_completion_tokens":2048}`, 2048},
		{"responses max_output_tokens", `{"max_output_tokens":4096}`, 4096},
		{"max of multiple fields", `{"max_tokens":100,"max_output_tokens":300,"max_completion_tokens":200}`, 300},
		{"absent falls back to low reserve", `{}`, tkHoldDefaultOutputReserveTokens},
		{"zero falls back to low reserve", `{"max_tokens":0}`, tkHoldDefaultOutputReserveTokens},
		{"negative falls back to low reserve", `{"max_tokens":-5}`, tkHoldDefaultOutputReserveTokens},
	}
	for _, tc := range cases {
		if got := tkParseMaxOutputTokens([]byte(tc.body)); got != tc.want {
			t.Errorf("%s: tkParseMaxOutputTokens(%s) = %d, want %d", tc.name, tc.body, got, tc.want)
		}
	}
}

func TestTkDefaultOutputReserveTokens_StaysLow(t *testing.T) {
	if tkHoldDefaultOutputReserveTokens != 256 {
		t.Fatalf("default output reserve = %d, want 256", tkHoldDefaultOutputReserveTokens)
	}
	if tkParseMaxOutputTokens([]byte(`{}`)) != tkHoldDefaultOutputReserveTokens {
		t.Fatal("omitted max token fields must use the low default reserve")
	}
}

// The hand-off protocol is the release-ordering half of the overdraft
// invariant: once a usage-record task owns the refund, the handler's deferred
// release must become a no-op — otherwise the hold is refunded while the bill
// is still queued and the funds are re-exposed to concurrent admission.
func TestTkHoldHandle_HandOffDisablesDeferredRelease(t *testing.T) {
	h := &OpenAIGatewayHandler{gatewayService: &service.OpenAIGatewayService{}}
	hh := &tkHoldHandle{h: h, ctx: context.Background(), requestID: "local:req-1"}

	if got := hh.HandOffToSettlement(); got != "local:req-1" {
		t.Fatalf("HandOffToSettlement() = %q, want the hold request id", got)
	}
	if !hh.settling {
		t.Fatal("hand-off must mark the handle as settling")
	}
	// Must be a no-op (and must not panic on the zero gateway service): the
	// settlement transaction owns the refund now.
	hh.ReleaseUnlessSettling()
}

// A nil handle (request not gated: subscription / unpriced / no capability)
// must make both lifecycle calls safe no-ops so call sites need no nil checks.
func TestTkHoldHandle_NilSafe(t *testing.T) {
	var hh *tkHoldHandle
	hh.ReleaseUnlessSettling()
	if got := hh.HandOffToSettlement(); got != "" {
		t.Fatalf("nil handle HandOffToSettlement() = %q, want empty", got)
	}
}

type candidateHoldRepository struct {
	service.UsageBillingRepository
	events     []string
	releaseErr error
	holds      []*service.HoldCommand
	reject     bool
}

func (r *candidateHoldRepository) ReserveBalanceHold(_ context.Context, command *service.HoldCommand) (bool, error) {
	r.events = append(r.events, "reserve")
	r.holds = append(r.holds, command)
	return !r.reject, nil
}

func (r *candidateHoldRepository) ReleaseBalanceHold(context.Context, string) (bool, error) {
	r.events = append(r.events, "release")
	return true, r.releaseErr
}

func (r *candidateHoldRepository) ReleaseExpiredBalanceHolds(context.Context, time.Time, int) (int, error) {
	return 0, nil
}

// Applied must be true to model a COMMITTED settlement: that is the only path
// that consumes the handed-off hold in its own transaction. A result with
// Applied=false means the bill was refused (dedup/fingerprint), in which case
// nothing consumed the hold and the settlement path releases it instead.
func (r *candidateHoldRepository) Apply(context.Context, *service.UsageBillingCommand) (*service.UsageBillingApplyResult, error) {
	return &service.UsageBillingApplyResult{Applied: true}, nil
}

func TestTkHoldRebindReleasesOldReservationBeforeReservingNewOrigin(t *testing.T) {
	repo := &candidateHoldRepository{}
	gateway := service.NewOpenAIGatewayService(nil, nil, repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	handle := &tkHoldHandle{h: &OpenAIGatewayHandler{gatewayService: gateway}, ctx: context.Background(), requestID: "request"}
	reserve := func(string) (bool, bool) { repo.events = append(repo.events, "reserve"); return true, false }
	require.NoError(t, handle.rebind("request", false, reserve))
	require.Equal(t, []string{"release", "reserve"}, repo.events)
	require.Equal(t, "request", handle.requestID)

	require.NoError(t, handle.rebind("request", true, reserve))
	require.Equal(t, []string{"release", "reserve", "release"}, repo.events)
	require.Empty(t, handle.requestID, "subscription requests do not retain a balance reservation")

	require.NoError(t, handle.rebind("request", false, reserve))
	require.Equal(t, "request", handle.HandOffToSettlement())
	require.ErrorIs(t, handle.rebind("request", false, reserve), service.ErrUsageBillingRequestConflict)
	handle.ReleaseUnlessSettling()
	require.Equal(t, []string{"release", "reserve", "release", "reserve"}, repo.events)
}

func TestTkHoldDormantSubscriptionCanReserveAfterBalanceFallback(t *testing.T) {
	handle := &tkHoldHandle{}
	calls := 0
	reserve := func(string) (bool, bool) { calls++; return true, false }
	require.NoError(t, handle.rebind("request", true, reserve))
	require.Zero(t, calls)
	require.NoError(t, handle.rebind("request", false, reserve))
	require.Equal(t, 1, calls)
	require.Equal(t, "request", handle.HandOffToSettlement())
}

func TestTkHoldRebindRejectsInsufficientBalanceWithoutAReservation(t *testing.T) {
	handle := &tkHoldHandle{}
	require.ErrorIs(t, handle.rebind("request", false, func(string) (bool, bool) { return false, true }), service.ErrInsufficientBalance)
	require.Empty(t, handle.requestID)
	require.Empty(t, handle.HandOffToSettlement())
}

func TestTkHoldRebindDoesNotReuseReservationAfterFailedRelease(t *testing.T) {
	repo := &candidateHoldRepository{releaseErr: errors.New("database unavailable")}
	gateway := service.NewOpenAIGatewayService(nil, nil, repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	handle := &tkHoldHandle{h: &OpenAIGatewayHandler{gatewayService: gateway}, ctx: context.Background(), requestID: "request"}
	err := handle.rebind("request", false, func(string) (bool, bool) { t.Fatal("must not reserve before release succeeds"); return false, false })
	require.ErrorIs(t, err, service.ErrBillingServiceUnavailable)
	require.Equal(t, "request", handle.requestID, "deferred cleanup retains the original hold")
	require.Equal(t, []string{"release"}, repo.events)
}

func TestTkHoldWebSocketNextTurnCannotReuseSettlingReservation(t *testing.T) {
	repo := &candidateHoldRepository{}
	cfg := &config.Config{}
	usage := &openAIWSUsageHandlerUsageLogRepoStub{}
	gateway := service.NewOpenAIGatewayService(nil, usage, repo, nil, nil, nil, nil, cfg, nil, nil,
		service.NewBillingService(cfg, nil), nil, nil, nil, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	h := &OpenAIGatewayHandler{gatewayService: gateway}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.RequestID, "candidate-ws"))
	group := &service.Group{ID: 10, RateMultiplier: 1}
	key := &service.APIKey{ID: 7, UserID: 9, User: &service.User{ID: 9}, Group: group, GroupID: &group.ID}
	hold := h.tkNewWSResponsesTurnHold(c, key)
	for turn := 1; turn <= 2; turn++ {
		require.NoError(t, hold.Reserve("gpt-4", []byte(`{"model":"gpt-4","input":"hello"}`)))
		require.True(t, hold.HasHold())
		previous := hold.handle
		h.tkWSAfterTurnSubmitUsage(tkWSAfterTurnUsageInput{
			Ctx: c.Request.Context(), C: c, ReqLog: zap.NewNop(), APIKey: key,
			Account: &service.Account{ID: 63, Platform: service.PlatformOpenAI}, TurnHold: hold,
			TurnPricing: &openAIWSTurnPricing{}, Turn: turn, TurnStart: time.Now(),
			Result: &service.OpenAIForwardResult{RequestID: repo.holds[turn-1].RequestID, Model: "gpt-4", OpenAIWSMode: true,
				UpstreamTerminalEvent: "response.failed"},
			TurnRequestedModel: "gpt-4", TurnUpstreamModel: "gpt-4",
		})
		require.True(t, previous.settling)
		require.False(t, hold.HasHold())
		previous.ReleaseUnlessSettling()
	}
	require.NotEqual(t, repo.holds[0].RequestID, repo.holds[1].RequestID)
	repo.reject = true
	require.Error(t, hold.Reserve("gpt-4", []byte(`{"model":"gpt-4","input":"unfunded turn"}`)))
	require.False(t, hold.HasHold())
	require.Empty(t, hold.HandOffForTurn())
	require.Equal(t, []string{"reserve", "reserve", "reserve"}, repo.events, "settlement owns prior holds even while the next turn is rejected")
}

func TestTkEstimatePromptTokensForHold_PureTextFastPath(t *testing.T) {
	body := []byte(`{"model":"gpt-6.3-astra","input":"hello world, plain text without any inline media"}`)
	orig := append([]byte(nil), body...)
	got := tkEstimatePromptTokensForHold(body)
	require.Equal(t, len(body), got)
	require.Equal(t, orig, body, "body must never be mutated")
	require.Equal(t, 0, tkEstimatePromptTokensForHold(nil))
}

func TestTkEstimatePromptTokensForHold_OpenAIResponses6MBImage(t *testing.T) {
	imgPayload := bytes.Repeat([]byte("A"), 6_000_000)
	textPayload := bytes.Repeat([]byte("x"), 20_000)
	body := make([]byte, 0, 6_025_000)
	body = append(body, `{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_text","text":"`...)
	body = append(body, textPayload...)
	body = append(body, `"},{"type":"input_image","image_url":"data:image/png;base64,`...)
	body = append(body, imgPayload...)
	body = append(body, `"}]}]}`...)
	orig := append([]byte(nil), body...)

	got := tkEstimatePromptTokensForHold(body)
	require.Equal(t, orig, body, "body must never be mutated")
	want := len(body) - len(imgPayload) + tkHoldPerImageTokenEstimate
	require.Equal(t, want, got)
	require.Less(t, got, 25_000, "6 MB inline image must not be counted as 6M text tokens")
	require.Greater(t, got, 20_000)

	bs := service.NewBillingService(&config.Config{}, nil)
	beforeUSD, err := bs.EstimateTokenHold("gpt-6.3-astra", "", "", len(body), tkHoldDefaultOutputReserveTokens, 1.0)
	require.NoError(t, err)
	afterUSD, err := bs.EstimateTokenHold("gpt-6.3-astra", "", "", got, tkHoldDefaultOutputReserveTokens, 1.0)
	require.NoError(t, err)
	t.Logf("gpt-6.3-astra 6MB image hold USD: before=$%.4f (prompt=%d) -> after=$%.4f (prompt=%d)", beforeUSD, len(body), afterUSD, got)
	// Note: with MaxInputTokens clamp, beforeUSD may already be clamped if we call EstimateTokenHold
	// on raw len(body). Log both so CI/review can verify exact figures.
	require.Less(t, afterUSD, 1.0, "after fix hold must be under $1 for 6MB image + 20KB text")
}

func TestTkEstimatePromptTokensForHold_OpenAIChatMultiImage(t *testing.T) {
	img1 := bytes.Repeat([]byte("B"), 50_000)
	img2 := bytes.Repeat([]byte("C"), 80_000)
	body := make([]byte, 0, 140_000)
	body = append(body, `{"model":"gpt-6.3-astra","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,`...)
	body = append(body, img1...)
	body = append(body, `"}},{"type":"image_url","image_url":{"url":"data:image\/jpeg;base64,`...)
	body = append(body, img2...)
	body = append(body, `"}}]}]}`...)

	got := tkEstimatePromptTokensForHold(body)
	want := len(body) - len(img1) - len(img2) + 2*tkHoldPerImageTokenEstimate
	require.Equal(t, want, got)
}

func TestTkEstimatePromptTokensForHold_AnthropicStructuredImageAnyKeyOrder(t *testing.T) {
	imgPayload := bytes.Repeat([]byte("D"), 100_000)
	// Deliberately place "data" before "media_type" and "type".
	body := make([]byte, 0, 101_000)
	body = append(body, `{"model":"claude-sonnet-4","messages":[{"role":"user","content":[{"type":"image","source":{"data":"`...)
	body = append(body, imgPayload...)
	body = append(body, `","media_type":"image/png","type":"base64"}}]}]}`...)

	got := tkEstimatePromptTokensForHold(body)
	want := len(body) - len(imgPayload) + tkHoldPerImageTokenEstimate
	require.Equal(t, want, got)
}

func TestTkEstimatePromptTokensForHold_DoesNotDiscountPDFOrShortProse(t *testing.T) {
	pdfPayload := bytes.Repeat([]byte("E"), 50_000)
	pdfDataURI := make([]byte, 0, 51_000)
	pdfDataURI = append(pdfDataURI, `{"model":"claude-sonnet-4","messages":[{"role":"user","content":[{"type":"file","file_url":"data:application/pdf;base64,`...)
	pdfDataURI = append(pdfDataURI, pdfPayload...)
	pdfDataURI = append(pdfDataURI, `"}]}]}`...)
	require.Equal(t, len(pdfDataURI), tkEstimatePromptTokensForHold(pdfDataURI), "non-image PDF data URI must not be discounted")

	pdfAnthropic := make([]byte, 0, 51_000)
	pdfAnthropic = append(pdfAnthropic, `{"model":"claude-sonnet-4","messages":[{"role":"user","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"`...)
	pdfAnthropic = append(pdfAnthropic, pdfPayload...)
	pdfAnthropic = append(pdfAnthropic, `"}}]}]}`...)
	require.Equal(t, len(pdfAnthropic), tkEstimatePromptTokensForHold(pdfAnthropic), "non-image Anthropic PDF block must not be discounted")

	prose := []byte(`{"model":"gpt-6.3-astra","input":"example: data:image/png;base64,abc"}`)
	require.Equal(t, len(prose), tkEstimatePromptTokensForHold(prose), "short prose mention must not be discounted")
}
