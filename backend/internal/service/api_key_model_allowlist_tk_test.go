package service

import (
	"context"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestNormalizeAPIKeyModelAllowlist(t *testing.T) {
	t.Run("trims deduplicates case-insensitively and preserves order and wildcards", func(t *testing.T) {
		got, err := NormalizeAPIKeyModelAllowlist(GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"  gpt-6.2 ", "Claude-Sonnet-*", "GPT-6.2", "", "  ", "claude-sonnet-*", "gemini-3-pro"},
		})
		require.NoError(t, err)
		require.True(t, got.Enabled)
		require.Equal(t, []string{"gpt-6.2", "Claude-Sonnet-*", "gemini-3-pro"}, got.Models)
	})

	t.Run("rejects enabled with empty or whitespace-only models", func(t *testing.T) {
		_, err := NormalizeAPIKeyModelAllowlist(GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"  ", ""},
		})
		require.Error(t, err)
		require.Equal(t, 400, infraerrors.Code(err))
		require.Equal(t, "INVALID_MODEL_ALLOWLIST", infraerrors.Reason(err))
	})

	t.Run("allows disabled with empty list", func(t *testing.T) {
		got, err := NormalizeAPIKeyModelAllowlist(GroupModelAllowlist{
			Enabled: false,
			Models:  []string{"  "},
		})
		require.NoError(t, err)
		require.False(t, got.Enabled)
		require.Empty(t, got.Models)
	})
}

func TestAPIKeyModelAllowlist_CreateUpdateAndAuthSnapshotV33RoundTrip(t *testing.T) {
	k := &APIKey{
		ID:     88,
		UserID: 9,
		Key:    "sk-test-model-allowlist-v33",
		Name:   "scoped-employee-key",
		Status: StatusActive,
		User:   &User{ID: 9, Status: StatusActive, Role: RoleUser},
	}

	// Create normalizes allowlist.
	require.NoError(t, applyAPIKeyModelAllowlistCreate(k, CreateAPIKeyRequest{
		ModelAllowlist: &GroupModelAllowlist{
			Enabled: true,
			Models:  []string{" gpt-6.2 ", "gpt-6.2", "claude-sonnet-*"},
		},
	}))
	require.True(t, k.ModelAllowlistEnabled())
	require.Equal(t, []string{"gpt-6.2", "claude-sonnet-*"}, k.ModelAllowlist.Models)

	// Invalid create (enabled + empty) fails.
	require.Error(t, applyAPIKeyModelAllowlistCreate(&APIKey{}, CreateAPIKeyRequest{
		ModelAllowlist: &GroupModelAllowlist{Enabled: true, Models: []string{}},
	}))

	// Snapshot v33+ round-trip preserves ModelAllowlist.
	svc := &APIKeyService{}
	snap := svc.snapshotFromAPIKey(context.Background(), k)
	require.NotNil(t, snap)
	require.GreaterOrEqual(t, apiKeyAuthSnapshotVersion, 33)
	require.Equal(t, apiKeyAuthSnapshotVersion, snap.Version)
	require.Equal(t, k.ModelAllowlist, snap.ModelAllowlist)

	restored := svc.snapshotToAPIKey(k.Key, snap)
	require.NotNil(t, restored)
	require.Equal(t, k.ModelAllowlist, restored.ModelAllowlist)

	// Stale v32 snapshot without per-key model_allowlist is rejected.
	staleSnap := *snap
	staleSnap.Version = 32
	gotKey, ok, err := svc.applyAuthCacheEntry(k.Key, &APIKeyAuthCacheEntry{Snapshot: &staleSnap})
	require.NoError(t, err)
	require.False(t, ok)
	require.Nil(t, gotKey)

	// No-op update does NOT mark ModelAllowlist dirty.
	var noOpFields APIKeyUpdateFields
	require.NoError(t, applyAPIKeyModelAllowlistUpdate(restored, UpdateAPIKeyRequest{
		ModelAllowlist: &GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"gpt-6.2", "claude-sonnet-*"},
		},
	}, &noOpFields))
	require.False(t, noOpFields.ModelAllowlist)
	require.True(t, noOpFields.IsEmpty())

	// Disabling allowlist marks ModelAllowlist dirty and clears enabled flag.
	var disableFields APIKeyUpdateFields
	require.NoError(t, applyAPIKeyModelAllowlistUpdate(restored, UpdateAPIKeyRequest{
		ModelAllowlist: &GroupModelAllowlist{Enabled: false},
	}, &disableFields))
	require.True(t, disableFields.ModelAllowlist)
	require.False(t, disableFields.IsEmpty())
	require.False(t, restored.ModelAllowlistEnabled())
}

func TestAutoRouteModelAdmitterForRequest_PrunesByAPIKeyModelAllowlist(t *testing.T) {
	key := &APIKey{
		ID:          101,
		UserID:      12,
		RoutingMode: RoutingModeUniversal,
		ModelAllowlist: GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"gpt-6.2", "claude-sonnet-*"},
		},
	}

	t.Run("nil resolver still enforces per-key model allowlist", func(t *testing.T) {
		var nilResolver *UniversalRoutingResolver
		admitter := nilResolver.AutoRouteModelAdmitterForRequest(context.Background(), key, ShapeOpenAIChat, "/v1/chat/completions", nil, "")
		require.NotNil(t, admitter)
		require.True(t, admitter("gpt-6.2"))
		require.True(t, admitter("claude-sonnet-4-6"))
		require.False(t, admitter("claude-opus-4-6"))
		require.False(t, admitter("deepseek-v4.1-flash"))
		require.False(t, admitter(""))
	})

	t.Run("resolver without lister still wraps per-key model allowlist", func(t *testing.T) {
		resolver := NewUniversalRoutingResolver(nil)
		admitter := resolver.AutoRouteModelAdmitterForRequest(context.Background(), key, ShapeOpenAIChat, "/v1/chat/completions", nil, "")
		require.NotNil(t, admitter)
		require.True(t, admitter("gpt-6.2"))
		require.True(t, admitter("claude-sonnet-5-5"))
		require.False(t, admitter("claude-opus-4-6"))
	})

	t.Run("direct key without group still enforces per-key model allowlist", func(t *testing.T) {
		directKey := &APIKey{
			ID:          102,
			UserID:      12,
			RoutingMode: RoutingModeDirect,
			ModelAllowlist: GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"gpt-5.4"},
			},
		}
		resolver := NewUniversalRoutingResolver(nil)
		admitter := resolver.AutoRouteModelAdmitterForRequest(context.Background(), directKey, ShapeOpenAIChat, "/v1/chat/completions", nil, "")
		require.NotNil(t, admitter)
		require.True(t, admitter("gpt-5.4"))
		require.False(t, admitter("gpt-6.2"))
	})
}
