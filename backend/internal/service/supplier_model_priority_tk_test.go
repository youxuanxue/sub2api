//go:build unit

package service

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
)

func TestSupplierModelPriority_EffectivePriorityForModel(t *testing.T) {
	t.Run("nil account returns zero", func(t *testing.T) {
		var nilAcc *Account
		require.Equal(t, 0, nilAcc.EffectivePriorityForModel("claude-opus-4-6"))
	})

	t.Run("single-account mode computes base plus rounded ratio percent", func(t *testing.T) {
		acc := &Account{
			ID:       14,
			Priority: 100,
			Extra: map[string]any{
				SupplierSingleAccountModeExtraKey: true,
				SupplierModelRatiosExtraKey: map[string]float64{
					"claude-opus-4-6":   0.18,
					"claude-sonnet-4-6": 0.354,
					"claude-haiku-4-5":  0.355,
					"full-price-model":  1.0,
				},
			},
		}

		require.Equal(t, 118, acc.EffectivePriorityForModel("claude-opus-4-6"))
		require.Equal(t, 118, acc.EffectivePriorityForModel("CLAUDE-OPUS-4-6"), "case-insensitive lookup")
		require.Equal(t, 135, acc.EffectivePriorityForModel("claude-sonnet-4-6"))
		require.Equal(t, 136, acc.EffectivePriorityForModel("claude-haiku-4-5"))
		require.Equal(t, 200, acc.EffectivePriorityForModel("full-price-model"))
		require.Equal(t, 100, acc.EffectivePriorityForModel("unknown-model"), "missing model falls back to base priority")
		require.Equal(t, 100, acc.EffectivePriorityForModel(""), "empty model falls back to base priority")
	})

	t.Run("json unmarshaled map[string]any and json.Number work", func(t *testing.T) {
		acc := &Account{
			ID:       15,
			Priority: 110,
			Extra: map[string]any{
				SupplierSingleAccountModeExtraKey: true,
				SupplierModelRatiosExtraKey: map[string]any{
					"Claude-Opus-4-6": 0.24,
					"gpt-5.2":         json.Number("0.42"),
					"invalid-zero":    0.0,
					"invalid-over":    1.5,
					"invalid-nan":     math.NaN(),
				},
			},
		}

		require.Equal(t, 134, acc.EffectivePriorityForModel("claude-opus-4-6"))
		require.Equal(t, 152, acc.EffectivePriorityForModel("gpt-5.2"))
		require.Equal(t, 110, acc.EffectivePriorityForModel("invalid-zero"))
		require.Equal(t, 110, acc.EffectivePriorityForModel("invalid-over"))
		require.Equal(t, 110, acc.EffectivePriorityForModel("invalid-nan"))
	})

	t.Run("legacy band and non-supplier accounts return base priority unchanged", func(t *testing.T) {
		legacy := &Account{
			ID:       20,
			Priority: 120,
			Extra: map[string]any{
				SupplierSourceIDExtraKey:     int64(7),
				SupplierDiscountBandExtraKey: 2,
				SupplierModelRatiosExtraKey:  map[string]float64{"claude-opus-4-6": 0.18},
			},
		}
		require.Equal(t, 120, legacy.EffectivePriorityForModel("claude-opus-4-6"))

		disabledMode := &Account{
			ID:       21,
			Priority: 120,
			Extra: map[string]any{
				SupplierSingleAccountModeExtraKey: false,
				SupplierModelRatiosExtraKey:       map[string]float64{"claude-opus-4-6": 0.18},
			},
		}
		require.Equal(t, 120, disabledMode.EffectivePriorityForModel("claude-opus-4-6"))

		ordinary := &Account{ID: 22, Priority: 50}
		require.Equal(t, 50, ordinary.EffectivePriorityForModel("claude-opus-4-6"))
	})

	t.Run("clamps int32 overflow safely", func(t *testing.T) {
		acc := &Account{
			ID:       23,
			Priority: postgresInt32Max - 10,
			Extra: map[string]any{
				SupplierSingleAccountModeExtraKey: true,
				SupplierModelRatiosExtraKey:       map[string]float64{"m": 0.5},
			},
		}
		require.Equal(t, postgresInt32Max, acc.EffectivePriorityForModel("m"))
	})
}

func TestSupplierModelPriority_DynamicSchedulerSelectionAcrossSameAccounts(t *testing.T) {
	supplierA := &Account{
		ID:       101,
		Name:     "supplier-a/main",
		Platform: PlatformNewAPI,
		Type:     AccountTypeAPIKey,
		Priority: 100,
		Status:   StatusActive,
		Extra: map[string]any{
			SupplierSingleAccountModeExtraKey: true,
			SupplierModelRatiosExtraKey: map[string]float64{
				"model-x": 0.18, // effective 118 (wins model-x)
				"model-y": 0.35, // effective 135 (loses model-y)
			},
		},
	}
	supplierB := &Account{
		ID:       102,
		Name:     "supplier-b/main",
		Platform: PlatformNewAPI,
		Type:     AccountTypeAPIKey,
		Priority: 100,
		Status:   StatusActive,
		Extra: map[string]any{
			SupplierSingleAccountModeExtraKey: true,
			SupplierModelRatiosExtraKey: map[string]float64{
				"model-x": 0.25, // effective 125 (loses model-x)
				"model-y": 0.22, // effective 122 (wins model-y)
			},
		},
	}

	t.Run("gateway load-aware filterByMinPriority", func(t *testing.T) {
		forX := filterByMinPriority([]accountWithLoad{
			{account: supplierA, loadInfo: &AccountLoadInfo{AccountID: supplierA.ID}, requestedModel: "model-x"},
			{account: supplierB, loadInfo: &AccountLoadInfo{AccountID: supplierB.ID}, requestedModel: "model-x"},
		})
		require.Len(t, forX, 1)
		require.Equal(t, supplierA.ID, forX[0].account.ID)

		forY := filterByMinPriority([]accountWithLoad{
			{account: supplierA, loadInfo: &AccountLoadInfo{AccountID: supplierA.ID}, requestedModel: "model-y"},
			{account: supplierB, loadInfo: &AccountLoadInfo{AccountID: supplierB.ID}, requestedModel: "model-y"},
		})
		require.Len(t, forY, 1)
		require.Equal(t, supplierB.ID, forY[0].account.ID)
	})

	t.Run("gateway fallback sortAccountsByPriorityAndLastUsed", func(t *testing.T) {
		listX := []*Account{supplierB, supplierA}
		sortAccountsByPriorityAndLastUsed(listX, false, "model-x")
		require.Equal(t, supplierA.ID, listX[0].ID)

		listY := []*Account{supplierA, supplierB}
		sortAccountsByPriorityAndLastUsed(listY, false, "model-y")
		require.Equal(t, supplierB.ID, listY[0].ID)
	})

	t.Run("universal candidatePathLess", func(t *testing.T) {
		pathAX := &candidateExecutionPath{account: supplierA, model: "model-x"}
		pathBX := &candidateExecutionPath{account: supplierB, model: "model-x"}
		require.True(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, pathAX, pathBX))
		require.False(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, pathBX, pathAX))

		pathAY := &candidateExecutionPath{account: supplierA, model: "model-y"}
		pathBY := &candidateExecutionPath{account: supplierB, model: "model-y"}
		require.True(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, pathBY, pathAY))
		require.False(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, pathAY, pathBY))
	})

	t.Run("openai gateway isBetterAccount and scheduler candidate priority", func(t *testing.T) {
		svc := &OpenAIGatewayService{}
		require.True(t, svc.isBetterAccount(supplierA, supplierB, "model-x"))
		require.False(t, svc.isBetterAccount(supplierB, supplierA, "model-x"))
		require.True(t, svc.isBetterAccount(supplierB, supplierA, "model-y"))
		require.False(t, svc.isBetterAccount(supplierA, supplierB, "model-y"))

		require.Equal(t, 118, openAIAccountSchedulingPriority(supplierA, "model-x"))
		require.Equal(t, 125, openAIAccountSchedulingPriority(supplierB, "model-x"))
		require.Equal(t, 135, openAIAccountSchedulingPriority(supplierA, "model-y"))
		require.Equal(t, 122, openAIAccountSchedulingPriority(supplierB, "model-y"))

		candAX := openAIAccountCandidateScore{account: supplierA, loadInfo: &AccountLoadInfo{}, requestedModel: "model-x"}
		candBX := openAIAccountCandidateScore{account: supplierB, loadInfo: &AccountLoadInfo{}, requestedModel: "model-x"}
		require.True(t, isOpenAIAccountCandidateBetter(candAX, candBX))

		candAY := openAIAccountCandidateScore{account: supplierA, loadInfo: &AccountLoadInfo{}, requestedModel: "model-y"}
		candBY := openAIAccountCandidateScore{account: supplierB, loadInfo: &AccountLoadInfo{}, requestedModel: "model-y"}
		require.True(t, isOpenAIAccountCandidateBetter(candBY, candAY))
	})

	t.Run("gemini compat isBetterGeminiAccount", func(t *testing.T) {
		svc := &GeminiMessagesCompatService{}
		require.True(t, svc.isBetterGeminiAccount(supplierA, supplierB, "model-x"))
		require.False(t, svc.isBetterGeminiAccount(supplierB, supplierA, "model-x"))
		require.True(t, svc.isBetterGeminiAccount(supplierB, supplierA, "model-y"))
		require.False(t, svc.isBetterGeminiAccount(supplierA, supplierB, "model-y"))
	})
}

func TestSupplierSingleAccountSync_RatioChangesUpdateInPlaceWithoutTeleporting(t *testing.T) {
	r18, r35 := 0.18, 0.35
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 14, SupplierName: "tokensea", SupplierLane: "anthropic",
		ChannelType:         newapiconstant.ChannelTypeAnthropic,
		Endpoint:            "https://agent.tokensea.ai",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		AccountConcurrency: 1000,
		Models: []SupplierSourceModel{
			{ClientModelID: "claude-opus-4-6", UpstreamModelID: "claude-opus-4-6", PurchaseRatio: &r18},
			{ClientModelID: "claude-sonnet-4-6", UpstreamModelID: "claude-sonnet-4-6", PurchaseRatio: &r35},
			{ClientModelID: "claude-default", UpstreamModelID: "claude-default", PurchaseRatio: nil},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	// Step 1: Initial sync creates exactly ONE stable 1:1 account holding all 3 models.
	res1, err := svc.Sync(context.Background(), 14)
	require.NoError(t, err)
	require.Empty(t, res1.FailedStep)
	require.Equal(t, 1, accounts.createCalls)
	require.Len(t, accounts.managed, 1)

	stableAccountID := accounts.managed[0].ID
	require.Equal(t, "tokensea/anthropic", accounts.managed[0].Name)
	require.Equal(t, 100, accounts.managed[0].Priority)
	require.True(t, accounts.managed[0].IsSupplierSingleAccountMode())
	require.Equal(t, 118, accounts.managed[0].EffectivePriorityForModel("claude-opus-4-6"))
	require.Equal(t, 135, accounts.managed[0].EffectivePriorityForModel("claude-sonnet-4-6"))
	require.Equal(t, 200, accounts.managed[0].EffectivePriorityForModel("claude-default"), "nil purchase ratio must default to 1.0 (+100)")

	// Step 2: Re-sync with no changes is a complete no-op.
	accounts.updated = nil
	resNoop, err := svc.Sync(context.Background(), 14)
	require.NoError(t, err)
	require.Empty(t, resNoop.Changes)
	require.Empty(t, accounts.updated)
	require.Equal(t, 1, accounts.createCalls)

	// Step 3: Cross old band cliff 0.18 -> 0.24 -> 0.65: MUST stay on the EXACT SAME account ID!
	for _, nextRatio := range []float64{0.24, 0.65} {
		ratioVal := nextRatio
		repo.stored.Models[0].PurchaseRatio = &ratioVal
		accounts.updated = nil

		res, syncErr := svc.Sync(context.Background(), 14)
		require.NoError(t, syncErr)
		require.Empty(t, res.FailedStep)
		require.Equal(t, 1, accounts.createCalls, "ratio change must never spawn a new account")
		require.Len(t, accounts.managed, 1)
		require.Equal(t, stableAccountID, accounts.managed[0].ID, "account ID must stay stable")
		require.Equal(t, map[string]string{
			"claude-opus-4-6":   "claude-opus-4-6",
			"claude-sonnet-4-6": "claude-sonnet-4-6",
			"claude-default":    "claude-default",
		}, supplierModelMapping(accounts.managed[0].Credentials), "all models must stay on the same account")
		require.Equal(t, 100+int(math.Round(nextRatio*100)), accounts.managed[0].EffectivePriorityForModel("claude-opus-4-6"))
		require.Equal(t, 135, accounts.managed[0].EffectivePriorityForModel("claude-sonnet-4-6"))
		require.True(t, accounts.managed[0].Schedulable)
	}
}

func TestSupplierSingleAccountSync_MigratesExistingSingleBandAccountInPlace(t *testing.T) {
	r18, r45 := 0.18, 0.45
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 14, SupplierName: "tokensea", SupplierLane: "anthropic",
		ChannelType:         newapiconstant.ChannelTypeAnthropic,
		Endpoint:            "https://agent.tokensea.ai",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		AccountConcurrency: 1000,
		Models: []SupplierSourceModel{
			{ClientModelID: "claude-opus-4-6", UpstreamModelID: "claude-opus-4-6", PurchaseRatio: &r18},
			{ClientModelID: "claude-sonnet-4-6", UpstreamModelID: "claude-sonnet-4-6", PurchaseRatio: &r45},
		},
	}}
	// Pre-existing clean single-account source (e.g. #14 tokensea/anthropic on band 2).
	existing := supplierSyncManagedAccount(136, 14, 2, 120, map[string]string{"claude-opus-4-6": "claude-opus-4-6"}, true)
	existing.Name = "tokensea/anthropic · 档位 2"
	existing.ChannelType = newapiconstant.ChannelTypeAnthropic
	existing.Credentials = supplierManagedCredentials(
		"https://agent.tokensea.ai", "secret",
		map[string]string{"claude-opus-4-6": "claude-opus-4-6"},
		newapiconstant.ChannelTypeAnthropic,
	)
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{existing}}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	res, err := svc.Sync(context.Background(), 14)

	require.NoError(t, err)
	require.Empty(t, res.FailedStep)
	require.Zero(t, accounts.createCalls, "migrating existing single account must not create a new account")
	require.Len(t, accounts.managed, 1)
	require.Equal(t, int64(136), accounts.managed[0].ID, "existing managed account ID must be preserved")
	require.Equal(t, "tokensea/anthropic", accounts.managed[0].Name)
	require.Equal(t, 100, accounts.managed[0].Priority)
	require.True(t, accounts.managed[0].IsSupplierSingleAccountMode())
	require.Equal(t, 2, accounts.managed[0].Extra[SupplierDiscountBandExtraKey], "existing band identity preserved")
	require.Equal(t, 118, accounts.managed[0].EffectivePriorityForModel("claude-opus-4-6"))
	require.Equal(t, 145, accounts.managed[0].EffectivePriorityForModel("claude-sonnet-4-6"))
	require.Equal(t, map[string]string{
		"claude-opus-4-6":   "claude-opus-4-6",
		"claude-sonnet-4-6": "claude-sonnet-4-6",
	}, supplierModelMapping(accounts.managed[0].Credentials))
}

func TestSupplierLegacyMultiBandSource_PreservesMultiBandBehavior(t *testing.T) {
	r18, r55 := 0.18, 0.55
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 9, SupplierName: "cloudwise", SupplierLane: "openai",
		ChannelType:         newapiconstant.ChannelTypeOpenAI,
		Endpoint:            "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		AccountConcurrency: 1000,
		Models: []SupplierSourceModel{
			{ClientModelID: "cheap-model", UpstreamModelID: "cheap-model", PurchaseRatio: &r18},
			{ClientModelID: "mid-model", UpstreamModelID: "mid-model", PurchaseRatio: &r55},
		},
	}}
	band1 := supplierSyncManagedAccount(201, 9, 1, 110, map[string]string{"cheap-model": "cheap-model"}, true)
	band1.Name = supplierManagedAccountName(repo.stored, 1)
	band3 := supplierSyncManagedAccount(202, 9, 3, 130, map[string]string{"mid-model": "mid-model"}, true)
	band3.Name = supplierManagedAccountName(repo.stored, 3)
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{band1, band3}}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	res, err := svc.Sync(context.Background(), 9)

	require.NoError(t, err)
	require.Empty(t, res.FailedStep)
	require.Empty(t, res.Changes)
	require.Len(t, accounts.managed, 2)
	for _, acc := range accounts.managed {
		require.False(t, acc.IsSupplierSingleAccountMode(), "legacy >=2 band source must remain in multi-band mode")
	}
}

func TestSupplierModelPriority_ReservedExtraKeyGuards(t *testing.T) {
	for _, key := range []string{
		SupplierSourceIDExtraKey,
		SupplierDiscountBandExtraKey,
		SupplierModelRatiosExtraKey,
		SupplierSingleAccountModeExtraKey,
	} {
		err := ValidateSupplierReservedAccountExtra(map[string]any{key: true})
		require.ErrorIs(t, err, ErrSupplierReservedAccountExtra, "key=%s must be reserved", key)
	}

	stripped := StripSupplierReservedAccountExtra(map[string]any{
		SupplierSourceIDExtraKey:          int64(7),
		SupplierDiscountBandExtraKey:      1,
		SupplierSingleAccountModeExtraKey: true,
		SupplierModelRatiosExtraKey:       map[string]float64{"m": 0.2},
		"operator_note":                   "keep",
	})
	require.Equal(t, map[string]any{"operator_note": "keep"}, stripped)

	account := &Account{Extra: map[string]any{
		SupplierSourceIDExtraKey:          int64(7),
		SupplierDiscountBandExtraKey:      1,
		SupplierSingleAccountModeExtraKey: true,
		SupplierModelRatiosExtraKey:       map[string]float64{"claude-opus-4-6": 0.18},
	}}
	preserved := PreserveSupplierManagedExtraKeys(account, map[string]any{"operator_note": "updated"})
	require.Equal(t, int64(7), preserved[SupplierSourceIDExtraKey])
	require.Equal(t, 1, preserved[SupplierDiscountBandExtraKey])
	require.Equal(t, true, preserved[SupplierSingleAccountModeExtraKey])
	require.Equal(t, map[string]float64{"claude-opus-4-6": 0.18}, preserved[SupplierModelRatiosExtraKey])
	require.Equal(t, "updated", preserved["operator_note"])

	// Mutating the preserved map must not alias the original account Extra.
	preservedRatios, ok := preserved[SupplierModelRatiosExtraKey].(map[string]float64)
	require.True(t, ok)
	preservedRatios["claude-opus-4-6"] = 0.99
	origRatios, ok := account.Extra[SupplierModelRatiosExtraKey].(map[string]float64)
	require.True(t, ok)
	require.Equal(t, 0.18, origRatios["claude-opus-4-6"])

	// Duplicating a managed account must strip all 4 supplier keys.
	duplicated, err := duplicateAccountExtra(account.Extra)
	require.NoError(t, err)
	for _, key := range []string{
		SupplierSourceIDExtraKey,
		SupplierDiscountBandExtraKey,
		SupplierModelRatiosExtraKey,
		SupplierSingleAccountModeExtraKey,
	} {
		require.NotContains(t, duplicated, key)
	}
}
