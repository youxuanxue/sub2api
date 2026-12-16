//go:build unit

package handler

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWrapUsageRecordTaskContext_PreservesTKAutoRouteDecision(t *testing.T) {
	decision := &service.TKAutoRouteDecision{
		RequestedModel: service.TKAutoRouteModelCode,
		ResolvedModel:  "claude-sonnet-5-5",
		BaselineModel:  "claude-opus-5-5",
		Mode:           service.TKAutoRouteModeAutoCode,
		Tier:           service.TKAutoRouteTierMedium,
		Reason:         "auto_code_standard",
	}
	reqCtx := service.WithTKAutoRouteDecision(context.Background(), decision)

	var observed *service.TKAutoRouteDecision
	wrapped, _ := wrapUsageRecordTaskContext(reqCtx, func(workerCtx context.Context) {
		if d, ok := service.TKAutoRouteDecisionFromContext(workerCtx); ok {
			observed = d
		}
	})
	wrapped(context.Background())

	require.NotNil(t, observed)
	require.Equal(t, "tokenkey/auto-code", observed.RequestedModel)
	require.Equal(t, "claude-sonnet-5-5", observed.ResolvedModel)
}
