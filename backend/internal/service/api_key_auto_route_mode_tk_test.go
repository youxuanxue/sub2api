//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeAPIKeyAutoRouteMode(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"off", ""},
		{"NONE", ""},
		{"disabled", ""},
		{"auto", "auto"},
		{"AUTO", "auto"},
		{"tokenkey/auto", "auto"},
		{"auto-code", "auto-code"},
		{"tokenkey/auto-code", "auto-code"},
		{"auto-quality", "auto-quality"},
		{"tokenkey/auto-quality", "auto-quality"},
		{"auto-eco", "auto-eco"},
		{"tokenkey/auto-eco", "auto-eco"},
	}
	for _, tc := range cases {
		got, err := NormalizeAPIKeyAutoRouteMode(tc.raw)
		require.NoError(t, err, "input=%q", tc.raw)
		require.Equal(t, tc.want, got, "input=%q", tc.raw)
	}

	_, err := NormalizeAPIKeyAutoRouteMode("turbo-invalid")
	require.True(t, errors.Is(err, ErrInvalidAPIKeyAutoRouteMode))
}

func TestAPIKeyAutoRouteMode_CreateUpdateAndSnapshotRoundTrip(t *testing.T) {
	modeCode := "auto-code"
	k := &APIKey{
		ID:     77,
		UserID: 8,
		Key:    "sk-test-autopilot-snapshot",
		Name:   "codeg-universal-key",
		Status: StatusActive,
		User:   &User{ID: 8, Status: StatusActive, Role: RoleUser},
	}
	require.NoError(t, applyAPIKeyAutoRouteModeCreate(k, CreateAPIKeyRequest{AutoRouteMode: &modeCode}))
	require.Equal(t, TKAutoRouteModeAutoCode, k.AutoRouteMode)
	require.Equal(t, TKAutoRouteModelCode, k.EffectiveAutoRouteVirtualModel())

	// Auth cache snapshot v32 round-trip preserves AutoRouteMode.
	svc := &APIKeyService{}
	snap := svc.snapshotFromAPIKey(context.Background(), k)
	require.NotNil(t, snap)
	require.Equal(t, apiKeyAuthSnapshotVersion, snap.Version)
	require.Equal(t, TKAutoRouteModeAutoCode, snap.AutoRouteMode)

	restored := svc.snapshotToAPIKey(k.Key, snap)
	require.NotNil(t, restored)
	require.Equal(t, TKAutoRouteModeAutoCode, restored.AutoRouteMode)
	require.Equal(t, TKAutoRouteModelCode, restored.EffectiveAutoRouteVirtualModel())

	// Update to empty string turns off per-key auto routing and marks AutoRouteMode dirty.
	off := ""
	var fields APIKeyUpdateFields
	require.NoError(t, applyAPIKeyAutoRouteModeUpdate(restored, UpdateAPIKeyRequest{AutoRouteMode: &off}, &fields))
	require.True(t, fields.AutoRouteMode)
	require.False(t, fields.IsEmpty())
	require.Equal(t, "", restored.AutoRouteMode)
	require.Equal(t, "", restored.EffectiveAutoRouteVirtualModel())
}
