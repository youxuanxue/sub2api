package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

var ensureNewAPIDepsOnce sync.Once

func ensureNewAPIDeps() {
	ensureNewAPIDepsOnce.Do(func() {
		// TK never calls newapi common.InitEnv(), so transport tuning vars are zero
		// values unless set here (zero MaxIdleConnsPerHost falls back to Go's
		// DefaultMaxIdleConnsPerHost=2, zero IdleConnTimeout never reaps idle conns).
		// Mirror upstream InitEnv defaults; must run before InitHttpClient, which
		// reads these when building its transport.
		if common.RelayMaxIdleConns <= 0 {
			common.RelayMaxIdleConns = 500
		}
		if common.RelayMaxIdleConnsPerHost <= 0 {
			common.RelayMaxIdleConnsPerHost = 100
		}
		if common.RelayIdleConnTimeout <= 0 {
			common.RelayIdleConnTimeout = 90
		}
		if service.GetHttpClient() == nil {
			service.InitHttpClient()
		}
		if newapiconstant.StreamingTimeout <= 0 {
			newapiconstant.StreamingTimeout = 300
		}
		if newapiconstant.StreamScannerMaxBufferMB <= 0 {
			newapiconstant.StreamScannerMaxBufferMB = 128
		}
	})
}

// DispatchOutcome is the result of a bridge dispatch (response bytes are written to c).
type DispatchOutcome struct {
	Usage *dto.Usage

	Model         string
	UpstreamModel string
	Stream        bool
	Duration      time.Duration
	// FirstTokenMs is the elapsed time until the first upstream SSE event.
	// It is populated only when the relay observed a streamed response.
	FirstTokenMs    *int
	AdaptorRelayFmt types.RelayFormat
	AdaptorAPIType  int
	// ImageCount is the number of images requested (image generations only, default 1).
	// Propagated so the gateway bills per-image (output_cost_per_image) instead of by
	// tokens; without it imagen via the bridge silently falls back to token billing.
	ImageCount int
	// ImageUsage is the image token breakdown recovered from the client-facing
	// response (images, chat completions, and responses bridge dispatches).
	// New API's dto.Usage drops output_tokens_details / completion_tokens_details.image_tokens,
	// so this is the source for image output/input tokens on the bridge path.
	ImageUsage *ImageUsageDetails
	// UpstreamHeaders is the pre-strip upstream response header snapshot used for
	// usage_logs.upstream_request_id correlation. Client responses still use the
	// allowlist filter and must not be the source of these values.
	UpstreamHeaders http.Header
}

func attachCapturedUpstreamHeaders(c *gin.Context, out *DispatchOutcome) *DispatchOutcome {
	if out == nil {
		return nil
	}
	out.UpstreamHeaders = CapturedUpstreamResponseHeaders(c)
	return out
}

func firstTokenMs(info *relaycommon.RelayInfo, stream bool) *int {
	if info == nil || !stream || !info.HasSendResponse() {
		return nil
	}
	ms := int(info.FirstResponseTime.Sub(info.StartTime).Milliseconds())
	if ms < 0 {
		return nil
	}
	return &ms
}

func installBodyStorage(c *gin.Context, body []byte) error {
	stor, err := common.CreateBodyStorage(body)
	if err != nil {
		return err
	}
	c.Set(common.KeyBodyStorage, stor)
	return nil
}

// bindChatUpstreamRequestContext opts chat into caller-owned transport
// cancellation. Bounded attempts use the attempt ctx; other chat dispatches use
// the inbound request context. Returns a restore func for the original request.
func bindChatUpstreamRequestContext(c *gin.Context, ctx context.Context, bounded bool) func() {
	request := c.Request
	upstreamCtx := request.Context()
	if bounded {
		upstreamCtx = ctx
	}
	c.Request = request.WithContext(relaycommon.WithUpstreamRequestContext(upstreamCtx))
	return func() { c.Request = request }
}

// normalizeBridgeV1RequestPath rewrites unprefixed TokenKey gateway routes
// (e.g. /responses, /responses/compact, /chat/completions, /embeddings,
// /images/generations) to their canonical /v1/* paths before new-api
// GenRelayInfo builds upstream URLs. Without this, channel_type=1 OpenAI
// adaptors forward /responses directly to <base_url>/responses (missing /v1),
// which on relays like tokensea returns HTTP 200 HTML/empty EOF and causes
// Codex "Reconnecting 1/5" loops (prod 2026-12-17, account 139).
// Returns a restore func so caller access logs keep the original inbound path.
func normalizeBridgeV1RequestPath(c *gin.Context) func() {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return func() {}
	}
	origPath := c.Request.URL.Path
	switch {
	case origPath == "/responses" || strings.HasPrefix(origPath, "/responses/"),
		origPath == "/chat/completions" || strings.HasPrefix(origPath, "/chat/completions/"),
		origPath == "/embeddings" || strings.HasPrefix(origPath, "/embeddings/"),
		origPath == "/images/generations" || strings.HasPrefix(origPath, "/images/generations/"):
		c.Request.URL.Path = "/v1" + origPath
		return func() { c.Request.URL.Path = origPath }
	default:
		return func() {}
	}
}

// DispatchChatCompletions runs the New API adaptor for OpenAI Chat Completions.
func DispatchChatCompletions(ctx context.Context, c *gin.Context, in ChannelContextInput, body []byte) (*DispatchOutcome, *types.NewAPIError) {
	ensureNewAPIDeps()
	defer normalizeBridgeV1RequestPath(c)()
	defer bindChatUpstreamRequestContext(c, ctx, in.BoundedChatAttempt)()
	if err := installBodyStorage(c, body); err != nil {
		return nil, types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
	}

	var req dto.GeneralOpenAIRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	PopulateContextKeys(c, in)
	SetOriginalModel(c, req.Model)
	if c.GetString(common.RequestIdKey) == "" {
		SetRequestID(c, NewRequestID())
	}

	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAI, &req, nil)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeGenRelayInfoFailed, types.ErrOptionWithSkipRetry())
	}

	start := time.Now()
	originalWriter := c.Writer
	usageObserver := &imageUsageObserver{ResponseWriter: originalWriter}
	observer := &chatImageObserver{ResponseWriter: usageObserver}
	c.Writer = observer
	defer func() { c.Writer = originalWriter }()
	relayInfo.DisablePing = in.BoundedChatAttempt
	usage, apiErr := RunOpenAITextRelay(c, relayInfo)
	dur := time.Since(start)
	if apiErr != nil {
		return nil, apiErr
	}

	upstream := relayInfo.OriginModelName
	if relayInfo.ChannelMeta != nil && relayInfo.UpstreamModelName != "" {
		upstream = relayInfo.UpstreamModelName
	}

	apiType := 0
	if relayInfo.ChannelMeta != nil {
		apiType = relayInfo.ApiType
	}

	out := &DispatchOutcome{
		Usage:           usage,
		Model:           req.Model,
		UpstreamModel:   upstream,
		Stream:          lo.FromPtrOr(req.Stream, false),
		Duration:        dur,
		FirstTokenMs:    firstTokenMs(relayInfo, lo.FromPtrOr(req.Stream, false)),
		AdaptorRelayFmt: types.RelayFormatOpenAI,
		AdaptorAPIType:  apiType,
		ImageCount:      observer.imageCount(),
	}
	if imageUsage, ok := usageObserver.Details(); ok {
		out.ImageUsage = &imageUsage
	}
	return attachCapturedUpstreamHeaders(c, out), nil
}

// DispatchResponses runs the New API adaptor for OpenAI Responses API.
func DispatchResponses(_ context.Context, c *gin.Context, in ChannelContextInput, body []byte) (*DispatchOutcome, *types.NewAPIError) {
	ensureNewAPIDeps()
	defer normalizeBridgeV1RequestPath(c)()
	if err := installBodyStorage(c, body); err != nil {
		return nil, types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
	}

	var req dto.OpenAIResponsesRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	PopulateContextKeys(c, in)
	SetOriginalModel(c, req.Model)
	if c.GetString(common.RequestIdKey) == "" {
		SetRequestID(c, NewRequestID())
	}

	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAIResponses, &req, nil)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeGenRelayInfoFailed, types.ErrOptionWithSkipRetry())
	}

	start := time.Now()
	originalWriter := c.Writer
	usageObserver := &imageUsageObserver{ResponseWriter: originalWriter}
	c.Writer = usageObserver
	defer func() { c.Writer = originalWriter }()
	usage, apiErr := RunOpenAIResponsesRelay(c, relayInfo)
	dur := time.Since(start)
	if apiErr != nil {
		return nil, apiErr
	}

	upstream := relayInfo.OriginModelName
	if relayInfo.ChannelMeta != nil && relayInfo.UpstreamModelName != "" {
		upstream = relayInfo.UpstreamModelName
	}
	apiType := 0
	if relayInfo.ChannelMeta != nil {
		apiType = relayInfo.ApiType
	}

	out := &DispatchOutcome{
		Usage:           usage,
		Model:           req.Model,
		UpstreamModel:   upstream,
		Stream:          lo.FromPtrOr(req.Stream, false),
		Duration:        dur,
		FirstTokenMs:    firstTokenMs(relayInfo, lo.FromPtrOr(req.Stream, false)),
		AdaptorRelayFmt: types.RelayFormatOpenAIResponses,
		AdaptorAPIType:  apiType,
	}
	if imageUsage, ok := usageObserver.Details(); ok {
		out.ImageUsage = &imageUsage
	}
	return attachCapturedUpstreamHeaders(c, out), nil
}

// DispatchEmbeddings runs the New API adaptor for /v1/embeddings.
func DispatchEmbeddings(_ context.Context, c *gin.Context, in ChannelContextInput, body []byte) (*DispatchOutcome, *types.NewAPIError) {
	ensureNewAPIDeps()
	defer normalizeBridgeV1RequestPath(c)()
	if err := installBodyStorage(c, body); err != nil {
		return nil, types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
	}

	var req dto.EmbeddingRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	PopulateContextKeys(c, in)
	SetOriginalModel(c, req.Model)
	if c.GetString(common.RequestIdKey) == "" {
		SetRequestID(c, NewRequestID())
	}

	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatEmbedding, &req, nil)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeGenRelayInfoFailed, types.ErrOptionWithSkipRetry())
	}

	start := time.Now()
	usage, apiErr := RunEmbeddingRelay(c, relayInfo)
	dur := time.Since(start)
	if apiErr != nil {
		return nil, apiErr
	}

	upstream := relayInfo.OriginModelName
	if relayInfo.ChannelMeta != nil && relayInfo.UpstreamModelName != "" {
		upstream = relayInfo.UpstreamModelName
	}
	apiType := 0
	if relayInfo.ChannelMeta != nil {
		apiType = relayInfo.ApiType
	}

	return attachCapturedUpstreamHeaders(c, &DispatchOutcome{
		Usage:           usage,
		Model:           req.Model,
		UpstreamModel:   upstream,
		Stream:          false,
		Duration:        dur,
		AdaptorRelayFmt: types.RelayFormatEmbedding,
		AdaptorAPIType:  apiType,
	}), nil
}

// DispatchImageGenerations runs the New API adaptor for /v1/images/generations.
func DispatchImageGenerations(_ context.Context, c *gin.Context, in ChannelContextInput, body []byte) (*DispatchOutcome, *types.NewAPIError) {
	ensureNewAPIDeps()
	defer normalizeBridgeV1RequestPath(c)()
	if err := installBodyStorage(c, body); err != nil {
		return nil, types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
	}

	var req dto.ImageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	PopulateContextKeys(c, in)
	SetOriginalModel(c, req.Model)
	if c.GetString(common.RequestIdKey) == "" {
		SetRequestID(c, NewRequestID())
	}

	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAIImage, &req, nil)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeGenRelayInfoFailed, types.ErrOptionWithSkipRetry())
	}

	start := time.Now()
	usage, imageUsage, hasImageUsage, apiErr := RunImageRelayWithUsage(c, relayInfo)
	dur := time.Since(start)
	if apiErr != nil {
		return nil, apiErr
	}

	upstream := relayInfo.OriginModelName
	if relayInfo.ChannelMeta != nil && relayInfo.UpstreamModelName != "" {
		upstream = relayInfo.UpstreamModelName
	}
	apiType := 0
	if relayInfo.ChannelMeta != nil {
		apiType = relayInfo.ApiType
	}

	imageCount := 1
	if req.N != nil && *req.N > 0 {
		imageCount = int(*req.N)
	}

	out := &DispatchOutcome{
		Usage:           usage,
		Model:           req.Model,
		UpstreamModel:   upstream,
		Stream:          false,
		Duration:        dur,
		AdaptorRelayFmt: types.RelayFormatOpenAIImage,
		AdaptorAPIType:  apiType,
		ImageCount:      imageCount,
	}
	if hasImageUsage {
		out.ImageUsage = &imageUsage
	}
	return attachCapturedUpstreamHeaders(c, out), nil
}

// DescribeRelayFormat returns a short metric label for logs.
func DescribeRelayFormat(f types.RelayFormat) string {
	if f == "" {
		return "unknown"
	}
	return string(f)
}
