package service

import (
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// ErrInvalidAPIKeyAutoRouteMode is returned when a create/update payload passes
// an unrecognized auto_route_mode value.
var ErrInvalidAPIKeyAutoRouteMode = infraerrors.BadRequest(
	"INVALID_AUTO_ROUTE_MODE",
	"auto_route_mode must be empty or one of: auto, auto-code, auto-quality, auto-eco",
)

// NormalizeAPIKeyAutoRouteMode validates and normalizes a user- or admin-supplied
// auto_route_mode string into one of "", "auto", "auto-code", "auto-quality", or "auto-eco".
func NormalizeAPIKeyAutoRouteMode(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "off", "none", "disabled":
		return "", nil
	case TKAutoRouteModeAuto, TKAutoRouteModelGeneral:
		return TKAutoRouteModeAuto, nil
	case TKAutoRouteModeAutoCode, TKAutoRouteModelCode:
		return TKAutoRouteModeAutoCode, nil
	case TKAutoRouteModeAutoQuality, TKAutoRouteModelQuality:
		return TKAutoRouteModeAutoQuality, nil
	case TKAutoRouteModeAutoEco, TKAutoRouteModelEco:
		return TKAutoRouteModeAutoEco, nil
	default:
		return "", ErrInvalidAPIKeyAutoRouteMode
	}
}

// VirtualModelForAPIKeyAutoRouteMode maps a normalized per-key auto_route_mode
// ("auto", "auto-code", "auto-quality", "auto-eco") to its virtual model string
// ("tokenkey/auto*"), or "" when off/unrecognized.
func VirtualModelForAPIKeyAutoRouteMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case TKAutoRouteModeAuto:
		return TKAutoRouteModelGeneral
	case TKAutoRouteModeAutoCode:
		return TKAutoRouteModelCode
	case TKAutoRouteModeAutoQuality:
		return TKAutoRouteModelQuality
	case TKAutoRouteModeAutoEco:
		return TKAutoRouteModelEco
	default:
		return ""
	}
}

// EffectiveAutoRouteVirtualModel returns the virtual Autopilot model ("tokenkey/auto*")
// bound to this API key, or "" when per-key Autopilot default mode is disabled.
func (k *APIKey) EffectiveAutoRouteVirtualModel() string {
	if k == nil {
		return ""
	}
	return VirtualModelForAPIKeyAutoRouteMode(k.AutoRouteMode)
}

// IsTKNonTextOrMediaModel reports whether a client-requested model belongs to a
// non-text modality (image, video, audio, TTS, transcription, embedding, rerank)
// according to the active pricing registry SSOT or canonical media model patterns.
// Implicit per-API-key auto_route_mode must never rewrite non-text/media models.
func IsTKNonTextOrMediaModel(model string) bool {
	return protocolProbeModelIsNonText(model)
}

func applyAPIKeyAutoRouteModeCreate(apiKey *APIKey, req CreateAPIKeyRequest) error {
	if apiKey == nil || req.AutoRouteMode == nil {
		return nil
	}
	normalized, err := NormalizeAPIKeyAutoRouteMode(*req.AutoRouteMode)
	if err != nil {
		return err
	}
	apiKey.AutoRouteMode = normalized
	return nil
}

func applyAPIKeyAutoRouteModeUpdate(apiKey *APIKey, req UpdateAPIKeyRequest, fields *APIKeyUpdateFields) error {
	if apiKey == nil || req.AutoRouteMode == nil {
		return nil
	}
	normalized, err := NormalizeAPIKeyAutoRouteMode(*req.AutoRouteMode)
	if err != nil {
		return err
	}
	if apiKey.AutoRouteMode != normalized {
		apiKey.AutoRouteMode = normalized
		if fields != nil {
			fields.AutoRouteMode = true
		}
	}
	return nil
}
