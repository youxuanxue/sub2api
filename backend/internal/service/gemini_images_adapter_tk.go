package service

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
)

// UsesGeminiImagesAdapter selects the facade by request operation and model
// family. The actual account still requires the native Gemini protocol Plan.
func UsesGeminiImagesAdapter(shape UniversalShape, model string) bool {
	return shape == ShapeOpenAIImages && antigravity.IsImageModel(model)
}

func PrepareGeminiImagesRequest(body []byte) (string, []byte, error) {
	return apicompat.ImagesToGeminiGeneration(body)
}

// Keep Images providers on their media contract; Gemini, AG, and NewAPI Gemini
// (channel_type=24) use the native Plan.
func usesNativeGeminiImages(account *Account) bool {
	if account == nil {
		return false
	}
	return account.Platform == PlatformAntigravity || account.Platform == PlatformGemini || account.IsNewAPIGeminiAPIKey()
}

func geminiImagesCandidateContext(ctx context.Context, shape UniversalShape, model string, account *Account) context.Context {
	if UsesGeminiImagesAdapter(shape, model) && account != nil && !usesNativeGeminiImages(account) {
		return context.WithValue(ctx, protocolRoutingContextKey{}, false)
	}
	return ctx
}

type geminiImagesExecutionKey struct{}

// WithGeminiImagesExecution binds reselection to the dispatched Images protocol.
// Admission still considers all providers; the native and Images handlers cannot
// execute each other's wire format once dispatch has selected one of them.
func WithGeminiImagesExecution(ctx context.Context) context.Context {
	request := CandidateRequestFromContext(ctx)
	if request == nil || !UsesGeminiImagesAdapter(request.shape, request.model) {
		return ctx
	}
	if request.current == nil || request.current.account == nil {
		return ctx
	}
	return context.WithValue(ctx, geminiImagesExecutionKey{}, usesNativeGeminiImages(request.current.account))
}

// CandidateUsesNativeGeminiImages reports whether the admitted /images/generations
// request is bound to a native Gemini execution account (including NewAPI
// ChannelTypeGemini accounts inside a newapi group).
func CandidateUsesNativeGeminiImages(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	if native, bound := ctx.Value(geminiImagesExecutionKey{}).(bool); bound {
		return native
	}
	request := CandidateRequestFromContext(ctx)
	return request != nil &&
		UsesGeminiImagesAdapter(request.shape, request.model) &&
		request.current != nil &&
		usesNativeGeminiImages(request.current.account)
}
