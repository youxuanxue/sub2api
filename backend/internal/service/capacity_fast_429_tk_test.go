//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func resetGatewayCapacityWaitCacheForTest() {
	tkGatewayCapacityWaitCache.Store((*tkDurationOptCacheEntry)(nil))
}

func TestGatewayCapacityWaitTimeout_Semantics(t *testing.T) {
	orig := tkGatewayCapacityWaitCache.Load()
	t.Cleanup(func() {
		if orig == nil {
			tkGatewayCapacityWaitCache.Store((*tkDurationOptCacheEntry)(nil))
		} else {
			tkGatewayCapacityWaitCache.Store(orig)
		}
	})

	// Nil settingService preserves caller's explicit timeout untouched.
	var nilSvc *SettingService
	dur, ok := tkClampCapacityWaitTimeout(context.Background(), nilSvc, 45*time.Second)
	require.True(t, ok)
	require.Equal(t, 45*time.Second, dur)

	cases := []struct {
		name      string
		raw       string
		base      time.Duration
		wantDur   time.Duration
		wantWait  bool
		wantCache bool
	}{
		{name: "empty uses 2500ms default cap", raw: "", base: 120 * time.Second, wantDur: 2500 * time.Millisecond, wantWait: true},
		{name: "smaller base is preserved", raw: "", base: 800 * time.Millisecond, wantDur: 800 * time.Millisecond, wantWait: true},
		{name: "zero skips waiting for instant 429", raw: "0", base: 30 * time.Second, wantDur: 0, wantWait: false},
		{name: "negative disables cap for rollback", raw: "-1", base: 120 * time.Second, wantDur: 120 * time.Second, wantWait: true},
		{name: "custom positive ms caps large base", raw: "1500", base: 45 * time.Second, wantDur: 1500 * time.Millisecond, wantWait: true},
		{name: "custom huge ms clamped at 120000ms", raw: "999999", base: 200 * time.Second, wantDur: 120 * time.Second, wantWait: true},
		{name: "invalid string falls back to 2500ms", raw: "abc", base: 30 * time.Second, wantDur: 2500 * time.Millisecond, wantWait: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetGatewayCapacityWaitCacheForTest()
			svc := &SettingService{settingRepo: &settingRepoStubForLBTest{values: map[string]string{
				SettingKeyGatewayCapacityWaitTimeoutMS: tc.raw,
			}}}
			gotDur, gotWait := tkClampCapacityWaitTimeout(context.Background(), svc, tc.base)
			require.Equal(t, tc.wantWait, gotWait)
			require.Equal(t, tc.wantDur, gotDur)
		})
	}
}
