package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
)

func (s *APIKeyService) CreateAsAdmin(ctx context.Context, userID int64, req CreateAPIKeyRequest) (*APIKey, error) {
	if _, err := s.userRepo.GetByID(ctx, userID); err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}

	if len(req.IPWhitelist) > 0 {
		if invalid := ip.ValidateIPPatterns(req.IPWhitelist); len(invalid) > 0 {
			return nil, fmt.Errorf("%w: %v", ErrInvalidIPPattern, invalid)
		}
	}
	if len(req.IPBlacklist) > 0 {
		if invalid := ip.ValidateIPPatterns(req.IPBlacklist); len(invalid) > 0 {
			return nil, fmt.Errorf("%w: %v", ErrInvalidIPPattern, invalid)
		}
	}

	routingMode := RoutingModeDirect
	switch {
	case req.RoutingMode != nil:
		routingMode = strings.TrimSpace(*req.RoutingMode)
	case req.GroupID == nil:
		routingMode = RoutingModeUniversal
	}
	if routingMode != RoutingModeDirect && routingMode != RoutingModeUniversal {
		return nil, ErrInvalidRoutingMode
	}
	routingPreference := RoutingPreferenceDefault
	if req.RoutingPreference != nil {
		if err := validateRoutingPreference(*req.RoutingPreference); err != nil {
			return nil, err
		}
		if value := strings.TrimSpace(*req.RoutingPreference); value != "" {
			routingPreference = value
		}
	}

	effectiveGroupID := apiKeyGroupIDForRoutingMode(routingMode, req.GroupID)

	if effectiveGroupID != nil {
		group, err := s.groupRepo.GetByID(ctx, *effectiveGroupID)
		if err != nil {
			return nil, fmt.Errorf("get group: %w", err)
		}
		if group.Status != StatusActive {
			return nil, infraerrors.BadRequest("GROUP_NOT_ACTIVE", "target group is not active")
		}
	}

	key, err := s.selectKeyForCreation(ctx, userID, req.CustomKey)
	if err != nil {
		return nil, err
	}

	apiKey := &APIKey{
		UserID:            userID,
		Key:               key,
		Name:              html.EscapeString(req.Name),
		GroupID:           effectiveGroupID,
		RoutingMode:       routingMode,
		RoutingPreference: routingPreference,
		Status:            StatusActive,
		IPWhitelist:       req.IPWhitelist,
		IPBlacklist:       req.IPBlacklist,
		Quota:             req.Quota,
		QuotaUsed:         0,
		RateLimit5h:       req.RateLimit5h,
		RateLimit1d:       req.RateLimit1d,
		RateLimit7d:       req.RateLimit7d,
	}

	if req.ExpiresInDays != nil && *req.ExpiresInDays > 0 {
		expiresAt := time.Now().AddDate(0, 0, *req.ExpiresInDays)
		apiKey.ExpiresAt = &expiresAt
	}

	if err := applyAPIKeyQuotaNotifyCreate(apiKey, req); err != nil {
		return nil, err
	}
	if err := applyAPIKeyAutoRouteModeCreate(apiKey, req); err != nil {
		return nil, err
	}
	if err := applyAPIKeyModelAllowlistCreate(apiKey, req); err != nil {
		return nil, err
	}

	if err := s.apiKeyRepo.Create(ctx, apiKey); err != nil {
		if req.CustomKey != nil && *req.CustomKey != "" && errors.Is(err, ErrAPIKeyExists) {
			return nil, ErrAPIKeyUnavailable
		}
		return nil, fmt.Errorf("create api key: %w", err)
	}

	s.InvalidateAuthCacheByKey(ctx, apiKey.Key)
	s.compileAPIKeyIPRules(apiKey)

	return apiKey, nil
}
