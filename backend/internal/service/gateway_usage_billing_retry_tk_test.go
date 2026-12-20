package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type retryTestUsageBillingRepo struct {
	UsageBillingRepository
	calls     atomic.Int32
	failUntil int32
	err       error
}

func (r *retryTestUsageBillingRepo) Apply(_ context.Context, _ *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	n := r.calls.Add(1)
	if n <= r.failUntil {
		return nil, r.err
	}
	return &UsageBillingApplyResult{Applied: true}, nil
}

func TestApplyUsageBillingRetriesTransientErrorIdempotently(t *testing.T) {
	origBackoff := tkUsageBillingRetryBackoff
	tkUsageBillingRetryBackoff = []time.Duration{0, 0}
	t.Cleanup(func() { tkUsageBillingRetryBackoff = origBackoff })

	transientErrors := []struct {
		name string
		err  error
	}{
		{"driver bad conn", driver.ErrBadConn},
		{"context deadline exceeded", context.DeadlineExceeded},
		{"postgres deadlock", errors.New("pq: deadlock detected (SQLSTATE 40P01)")},
		{"postgres serialization", errors.New("ERROR: could not serialize access due to concurrent update (SQLSTATE 40001)")},
		{"connection reset", errors.New("read tcp 10.0.0.1:5432: connection reset by peer")},
	}

	for _, tc := range transientErrors {
		t.Run("recovers/"+tc.name, func(t *testing.T) {
			repo := &retryTestUsageBillingRepo{failUntil: 2, err: tc.err}
			p := &postUsageBillingParams{
				Cost:    &CostBreakdown{TotalCost: 0.1, ActualCost: 0.025},
				User:    &User{ID: 16},
				APIKey:  &APIKey{ID: 101},
				Account: &Account{ID: 259},
			}
			applied, _, err := applyUsageBilling(context.Background(), "req-transient-"+tc.name, nil, p, &billingDeps{deferredService: &DeferredService{}}, repo)
			require.NoError(t, err)
			require.True(t, applied)
			require.Equal(t, int32(3), repo.calls.Load())
		})
	}

	nonTransientErrors := []struct {
		name string
		err  error
	}{
		{"request conflict", ErrUsageBillingRequestConflict},
		{"request id required", ErrUsageBillingRequestIDRequired},
		{"generic permanent error", errors.New("permanent billing constraint violation")},
	}

	for _, tc := range nonTransientErrors {
		t.Run("no_retry/"+tc.name, func(t *testing.T) {
			repo := &retryTestUsageBillingRepo{failUntil: 5, err: tc.err}
			p := &postUsageBillingParams{
				Cost:    &CostBreakdown{TotalCost: 0.1, ActualCost: 0.025},
				User:    &User{ID: 16},
				APIKey:  &APIKey{ID: 101},
				Account: &Account{ID: 259},
			}
			applied, _, err := applyUsageBilling(context.Background(), "req-perm-"+tc.name, nil, p, &billingDeps{deferredService: &DeferredService{}}, repo)
			require.ErrorIs(t, err, tc.err)
			require.False(t, applied)
			require.Equal(t, int32(1), repo.calls.Load(), "non-transient error must not retry")
		})
	}
}

func TestGLM54FallbackDuringStaleRuntimeRegistry(t *testing.T) {
	t.Cleanup(func() { rebuildTKOverlayUnion(nil) })

	// Build a valid runtime envelope cloned from the embedded registry with
	// glm-5.4 removed, simulating a binary deploy before Publish Pricing Registry.
	var raw map[string]any
	require.NoError(t, json.Unmarshal(tkPricingOverlayRaw, &raw))
	delete(raw, "glm-5.4")
	staleBytes, err := json.Marshal(raw)
	require.NoError(t, err)

	sum := sha256.Sum256(staleBytes)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, err = zw.Write(staleBytes)
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	envelopeBytes, err := json.Marshal(map[string]any{
		"_snapshot": map[string]any{
			"schema_version":  1,
			"source_commit":   "0123456789abcdef0123456789abcdef01234567",
			"registry_sha256": hex.EncodeToString(sum[:]),
		},
		"_registry_gzip_base64": base64.StdEncoding.EncodeToString(gz.Bytes()),
	})
	require.NoError(t, err)

	rebuildTKOverlayUnion(envelopeBytes)
	svc := NewBillingService(nil, &PricingService{})

	pricing, err := svc.GetModelPricing("glm-5.4")
	require.NoError(t, err, "glm-5.4 must fall back to glm-5.3/glm-5 instead of failing unpriced when runtime registry is stale")
	require.NotNil(t, pricing)
	require.Positive(t, pricing.InputPricePerToken)
	require.Positive(t, pricing.OutputPricePerToken)

	cost, err := svc.CalculateCost("glm-5.4", UsageTokens{InputTokens: 5414, OutputTokens: 2224}, 0.01)
	require.NoError(t, err)
	require.Positive(t, cost.TotalCost)
	require.Positive(t, cost.ActualCost)

	// Restore embedded complete registry and verify exact glm-5.4 owner returns directly.
	rebuildTKOverlayUnion(nil)
	ps := &PricingService{pricingData: make(map[string]*LiteLLMModelPricing)}
	applyTKPricingOverlay(ps.pricingData)
	svcRestored := NewBillingService(nil, ps)
	exactPricing, err := svcRestored.GetModelPricing("glm-5.4")
	require.NoError(t, err)
	require.NotNil(t, exactPricing)
	require.False(t, svcRestored.IsServedViaFamilyFloor("glm-5.4"))
}
