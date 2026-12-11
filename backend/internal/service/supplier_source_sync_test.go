package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
)

func TestUS048_FMGoSeedanceSyncProjectsOfficialClientsOnly(t *testing.T) {
	ratio := 0.5
	notes := "inventory: feimiao-v2.5-720p-15s feimiao-v2-431-720p-15s feimiao-v2-mini-720p-10s"
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 10, SupplierName: "feimiao", SupplierLane: "feimiao-svip",
		ChannelType:         newapiconstant.ChannelTypeDoubaoVideo,
		Endpoint:            "https://www.fmgo.top",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Notes: notes,
		Models: []SupplierSourceModel{
			{ClientModelID: "doubao-seedance-2-0-260128", UpstreamModelID: "feimiao-v2-431-720p-15s", PurchaseRatio: &ratio},
			{ClientModelID: "doubao-seedance-2-0-fast-260128", UpstreamModelID: "feimiao-v2-431-fast-720p-15s", PurchaseRatio: &ratio},
			{ClientModelID: "doubao-seedance-2-5-260628", UpstreamModelID: "feimiao-v2.5-720p-15s", PurchaseRatio: &ratio},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 10)

	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotEmpty(t, accounts.updated)
	require.Equal(t, map[string]string{
		"doubao-seedance-2-0-260128":      "feimiao-v2-431-720p-15s",
		"doubao-seedance-2-0-fast-260128": "feimiao-v2-431-fast-720p-15s",
		"doubao-seedance-2-5-260628":      "feimiao-v2.5-720p-15s",
	}, accounts.updated[0].ModelMapping)
	for clientID := range accounts.updated[0].ModelMapping {
		require.False(t, strings.HasPrefix(clientID, "feimiao-v2"), "SKU %q leaked as client", clientID)
	}
	require.Len(t, accounts.updated[0].ModelMapping, 3)
}

func TestUS048_SupplierSyncGroupsSameBandModelsIntoOneAccount(t *testing.T) {
	ratio05, ratio055 := 0.5, 0.55
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "deepseek-v4-pro", UpstreamModelID: "deepseek-v4-pro", PurchaseRatio: &ratio05},
			{ClientModelID: "qwen-3.7-max", UpstreamModelID: "qwen-3.7-max", PurchaseRatio: &ratio055},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.Equal(t, 1, accounts.createCalls)
	require.True(t, accounts.created[0].SingleAccountMode)
	require.Equal(t, 100, accounts.created[0].Priority)
	require.Equal(t, "佳杰/stbl-5", accounts.created[0].Name)
	require.NotEmpty(t, accounts.updated)
	require.Equal(t, map[string]string{
		"deepseek-v4-pro": "deepseek-v4-pro",
		"qwen-3.7-max":    "qwen-3.7-max",
	}, accounts.updated[0].ModelMapping)
	require.Equal(t, map[string]float64{
		"deepseek-v4-pro": 0.5,
		"qwen-3.7-max":    0.55,
	}, accounts.updated[0].ModelRatios)
	require.True(t, accounts.updated[0].Schedulable)
	require.NotZero(t, accounts.getCalls, "addition must be read back before any removal can start")
}

func TestUS048_SupplierProbeAccountCarriesManagedIdentity(t *testing.T) {
	source := &SupplierSource{ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1"}
	account := supplierProbeAccount(nil, source, "secret", supplierTargetBand{
		Band: 3, Priority: 130, Mapping: map[string]string{"client-model": "vendor-model"},
	})

	require.True(t, IsSupplierManagedAccount(account))
	require.Equal(t, int64(7), account.Extra[SupplierSourceIDExtraKey])
	require.Equal(t, 3, account.Extra[SupplierDiscountBandExtraKey])
}

func TestUS048_ValidateFailureReturnsEveryResultAndWritesNothing(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "FMGo", SupplierLane: "seedance", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "model-ok", UpstreamModelID: "model-ok", PurchaseRatio: &ratio},
			{ClientModelID: "doubao-seedance-2-0-260128", UpstreamModelID: "feimiao-seedance-2-0-260128", PurchaseRatio: &ratio},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{}
	probe := &supplierSyncProbeFake{results: map[string]SupplierProbeResult{
		"feimiao-seedance-2-0-260128": {Status: SupplierProbeStatusProtocolUnsupported, Detail: "supplier protocol unsupported"},
	}}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Validate(context.Background(), 7)

	require.ErrorIs(t, err, ErrSupplierSourceProbeFailed)
	require.Len(t, result.ProbeResults, 2)
	require.Equal(t, SupplierProbeStatusPassed, result.ProbeResults[0].Status)
	require.Equal(t, SupplierProbeStatusProtocolUnsupported, result.ProbeResults[1].Status)
	require.Zero(t, accounts.createCalls)
	require.Empty(t, accounts.updated)
}

func TestUS048_SupplierSyncProjectsWithoutCallingProbe(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "deepseek-v4-pro", UpstreamModelID: "deepseek-v4-pro", PurchaseRatio: &ratio},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.Equal(t, 1, accounts.createCalls)
	require.NotEmpty(t, accounts.updated)
	require.True(t, accounts.updated[0].ProtocolProbePassed)
}

func TestUS048_SupplierSyncProjectsEvenWhenValidateWouldFail(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "FMGo", SupplierLane: "seedance", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "model-ok", UpstreamModelID: "model-ok", PurchaseRatio: &ratio},
			{ClientModelID: "doubao-seedance-2-0-260128", UpstreamModelID: "feimiao-seedance-2-0-260128", PurchaseRatio: &ratio},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{}
	probe := &supplierSyncProbeFake{results: map[string]SupplierProbeResult{
		"feimiao-seedance-2-0-260128": {Status: SupplierProbeStatusProtocolUnsupported, Detail: "supplier protocol unsupported"},
	}}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.Empty(t, result.FailedStep)
	require.Equal(t, 1, accounts.createCalls)
	require.NotEmpty(t, accounts.updated)
}

func TestUS048_SupplierSyncMetadataOnlySkipsProbe(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}}
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{{
		ID: 41, Name: "existing", Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: 1,
		Credentials: supplierManagedCredentials(
			"https://supplier.example/v1", "secret", map[string]string{"model": "model"}, 1),
		Extra: map[string]any{
			SupplierSourceIDExtraKey:          int64(7),
			SupplierDiscountBandExtraKey:      3,
			SupplierSingleAccountModeExtraKey: true,
			SupplierModelRatiosExtraKey:       map[string]float64{"model": 0.5},
		},
		Priority: 102, Status: StatusActive, Schedulable: true, Concurrency: SupplierSourceDefaultAccountConcurrency,
	}}}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.Len(t, accounts.updated, 1)
	require.True(t, accounts.updated[0].MetadataOnly)
	require.Equal(t, "佳杰/stbl-5", accounts.updated[0].Name)
	require.Equal(t, 100, accounts.updated[0].Priority)
}

func TestUS048_SupplierSyncNameChangeUpdatesAccountWithoutProbe(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰科技", SupplierLane: "stbl-6", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}}
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{{
		ID: 41, Name: "佳杰/stbl-5", Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: 1,
		Credentials: supplierManagedCredentials(
			"https://supplier.example/v1", "secret", map[string]string{"model": "model"}, 1),
		Extra: map[string]any{
			SupplierSourceIDExtraKey:          int64(7),
			SupplierDiscountBandExtraKey:      3,
			SupplierSingleAccountModeExtraKey: true,
			SupplierModelRatiosExtraKey:       map[string]float64{"model": 0.5},
		},
		Priority: 100, Status: StatusActive, Schedulable: true, Concurrency: SupplierSourceDefaultAccountConcurrency,
	}}}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.Len(t, accounts.updated, 1)
	require.Equal(t, "佳杰科技/stbl-6", accounts.updated[0].Name)
}

func TestUS048_SupplierSyncMovesModelByAddingBeforeRemoving(t *testing.T) {
	ratio := 0.7
	stayRatio := 0.15
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "stay", UpstreamModelID: "stay", PurchaseRatio: &stayRatio},
			{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio},
		},
	}}
	// Legacy multi-band source (>=2 managed accounts) keeps add-before-remove semantics.
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{
		supplierSyncManagedAccount(40, 7, 1, 110, map[string]string{"stay": "stay"}, true),
		{
			ID: 41, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: 1,
			Credentials: supplierManagedCredentials(
				"https://supplier.example/v1", "secret", map[string]string{"model": "model"}, 1),
			Extra:    map[string]any{SupplierSourceIDExtraKey: int64(7), SupplierDiscountBandExtraKey: 3},
			Priority: 130, Status: StatusActive, Schedulable: true, Concurrency: SupplierSourceDefaultAccountConcurrency,
		},
	}}
	accounts.managed[0].Name = supplierManagedAccountName(repo.stored, 1)
	accounts.managed[1].Name = supplierManagedAccountName(repo.stored, 3)
	probe := &supplierSyncProbeFake{}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	_, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	addIndex, removeIndex := -1, -1
	for index, operation := range accounts.operations {
		if operation == "update:band=4:models=1" {
			addIndex = index
		}
		if operation == "update:band=3:models=0" {
			removeIndex = index
		}
	}
	require.GreaterOrEqual(t, addIndex, 0)
	require.Greater(t, removeIndex, addIndex)
}

func TestUS048_SupplierSyncStopsBeforeRemovalWhenVerifiedProjectionWriteFails(t *testing.T) {
	ratio := 0.7
	stayRatio := 0.15
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "stay", UpstreamModelID: "stay", PurchaseRatio: &stayRatio},
			{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio},
		},
	}}
	// Legacy multi-band source (>=2 managed accounts): stop before removing from band 3 when band 4 fails.
	accounts := &supplierSyncAccountStoreFake{
		managed: []*Account{
			supplierSyncManagedAccount(40, 7, 1, 110, map[string]string{"stay": "stay"}, true),
			supplierSyncManagedAccount(41, 7, 3, 130, map[string]string{"model": "model"}, true),
		},
		updateErrAt: 2, // update #1 is band 1 (unchanged/idempotent add pass), update #2 is band 4
		updateErr:   ErrSupplierProjectionProtocolNotReady,
	}
	accounts.managed[0].Name = supplierManagedAccountName(repo.stored, 1)
	accounts.managed[1].Name = supplierManagedAccountName(repo.stored, 3)
	probe := &supplierSyncProbeFake{}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.ErrorIs(t, err, ErrSupplierProjectionProtocolNotReady)
	require.Equal(t, "add_band_4", result.FailedStep)
	require.Contains(t, accounts.operations, "update:band=4:models=1")
	require.NotContains(t, accounts.operations, "update:band=3:models=0")
	require.Equal(t, "created", result.Changes[len(result.Changes)-1].Action)
	require.Empty(t, result.Changes[len(result.Changes)-1].AddedModels)
	require.False(t, result.Changes[len(result.Changes)-1].SchedulableAfter)
}

func TestUS048_SupplierSyncClearsEmptyBandWithoutDeletingAccount(t *testing.T) {
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{},
	}}
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{supplierSyncManagedAccount(
		41, 7, 3, 130, map[string]string{"model": "model"}, true,
	)}}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.Len(t, accounts.managed, 1)
	require.Equal(t, int64(41), accounts.managed[0].ID)
	require.Empty(t, supplierModelMapping(accounts.managed[0].Credentials))
	require.False(t, accounts.managed[0].Schedulable)
	require.Contains(t, accounts.operations, "update:band=3:models=0")
}

func TestUS048_SupplierSyncAdditionFailureStopsBeforeRemovalAndRetryConverges(t *testing.T) {
	stayRatio, ratio05, ratio07 := 0.15, 0.5, 0.7
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "stay-model", UpstreamModelID: "stay-model", PurchaseRatio: &stayRatio},
			{ClientModelID: "move-model", UpstreamModelID: "move-model", PurchaseRatio: &ratio05},
			{ClientModelID: "new-model", UpstreamModelID: "new-model", PurchaseRatio: &ratio07},
		},
	}}
	// Legacy multi-band source (>=2 managed accounts): add failure stops before removal and retry converges.
	accounts := &supplierSyncAccountStoreFake{
		managed: []*Account{
			supplierSyncManagedAccount(40, 7, 1, 110, map[string]string{"stay-model": "stay-model"}, true),
			supplierSyncManagedAccount(41, 7, 2, 120, map[string]string{"move-model": "move-model"}, true),
		},
		updateErrAt: 3, // #1 band 1, #2 band 3, #3 band 4 fails
	}
	accounts.managed[0].Name = supplierManagedAccountName(repo.stored, 1)
	accounts.managed[1].Name = supplierManagedAccountName(repo.stored, 2)
	probe := &supplierSyncProbeFake{}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	firstResult, firstErr := svc.Sync(context.Background(), 7)

	require.Error(t, firstErr)
	require.Equal(t, "add_band_4", firstResult.FailedStep)
	require.Contains(t, accounts.operations, "update:band=3:models=1")
	require.NotContains(t, accounts.operations, "update:band=2:models=0")
	require.Equal(t, map[string]string{"move-model": "move-model"}, supplierModelMapping(accounts.managed[1].Credentials))
	require.Equal(t, "created", firstResult.Changes[len(firstResult.Changes)-1].Action)
	require.Empty(t, firstResult.Changes[len(firstResult.Changes)-1].AddedModels)
	require.False(t, firstResult.Changes[len(firstResult.Changes)-1].SchedulableAfter)

	accounts.updateErrAt = 0
	accounts.operations = nil
	secondResult, secondErr := svc.Sync(context.Background(), 7)

	require.NoError(t, secondErr)
	require.Empty(t, secondResult.FailedStep)
	require.Contains(t, accounts.operations, "update:band=2:models=0")
	managedByBand, err := supplierAccountsByBand(accounts.managed)
	require.NoError(t, err)
	require.Empty(t, supplierModelMapping(managedByBand[2].Credentials))
	require.False(t, managedByBand[2].Schedulable)
	require.Equal(t, map[string]string{"move-model": "move-model"}, supplierModelMapping(managedByBand[3].Credentials))
	require.Equal(t, map[string]string{"new-model": "new-model"}, supplierModelMapping(managedByBand[4].Credentials))
}

func TestUS048_SupplierSyncReadbackFailureReportsTheCompletedAddition(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}}
	accounts := &supplierSyncAccountStoreFake{getErrAt: 1}
	svc := NewSupplierSourceService(
		repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{},
	)

	result, err := svc.Sync(context.Background(), 7)

	require.Error(t, err)
	require.Equal(t, "verify_single_account", result.FailedStep)
	require.Len(t, result.Changes, 1)
	require.Equal(t, "created", result.Changes[0].Action)
	require.Equal(t, []string{"model"}, result.Changes[0].AddedModels)
	require.True(t, result.Changes[0].SchedulableAfter)
}

func TestUS048_SupplierSyncCreateUpdateFailureRetryConverges(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}}
	accounts := &supplierSyncAccountStoreFake{updateErrAt: 1}
	svc := NewSupplierSourceService(
		repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{},
	)

	firstResult, firstErr := svc.Sync(context.Background(), 7)

	require.Error(t, firstErr)
	require.Equal(t, "update_single_account", firstResult.FailedStep)
	require.Len(t, accounts.managed, 1)
	require.Empty(t, supplierModelMapping(accounts.managed[0].Credentials))
	require.False(t, accounts.managed[0].Schedulable)
	require.Len(t, firstResult.Changes, 1)
	require.Equal(t, "created", firstResult.Changes[0].Action)
	require.Empty(t, firstResult.Changes[0].AddedModels)

	accounts.updateErrAt = 0
	accounts.operations = nil
	secondResult, secondErr := svc.Sync(context.Background(), 7)

	require.NoError(t, secondErr)
	require.Empty(t, secondResult.FailedStep)
	require.Equal(t, map[string]string{"model": "model"}, supplierModelMapping(accounts.managed[0].Credentials))
	require.True(t, accounts.managed[0].Schedulable)
}

func TestUS048_ExistingSupplierAccountIsAdoptedOnlyOnUniqueNarrowMatch(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "百度", SupplierLane: "千帆", ChannelType: newapiconstant.ChannelTypeBaiduV2, Endpoint: "https://qianfan.baidubce.com",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "deepseek-v4-pro", UpstreamModelID: "deepseek-v4-pro", PurchaseRatio: &ratio},
			{ClientModelID: "qwen-3.7-max", UpstreamModelID: "qwen-3.7-max", PurchaseRatio: &ratio},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{matches: []*Account{{
		ID: 90, Name: "百度千帆", Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeBaiduV2,
		Credentials: supplierManagedCredentials(
			"https://qianfan.baidubce.com", "secret",
			map[string]string{"deepseek-v4-pro": "deepseek-v4-pro"}, newapiconstant.ChannelTypeBaiduV2),
		GroupIDs: []int64{4, 9}, Status: StatusActive, Schedulable: true,
	}}}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Zero(t, accounts.createCalls)
	require.NotEmpty(t, accounts.updated)
	require.True(t, accounts.updated[0].Adopt)
	require.Equal(t, int64(90), accounts.updated[0].AccountID)
	require.Equal(t, "adopted", result.Changes[0].Action)
}

func TestUS048_NonActiveExactAccountMatchBlocksDuplicateSupplierAccountCreation(t *testing.T) {
	ratio := 0.5
	for _, status := range []string{StatusDisabled, StatusError} {
		t.Run(status, func(t *testing.T) {
			repo := &supplierSourceRepoFake{stored: &SupplierSource{
				ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
				EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
				Models: []SupplierSourceModel{{
					ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio,
				}},
			}}
			accounts := &supplierSyncAccountStoreFake{matches: []*Account{{
				ID: 90, Name: "existing exact account", Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
				ChannelType: newapiconstant.ChannelTypeOpenAI,
				Credentials: supplierManagedCredentials(
					"https://supplier.example/v1", "secret", map[string]string{"model": "model"}, 1),
				Status: status, Schedulable: false,
			}}}
			probe := &supplierSyncProbeFake{failIfCalled: true}
			svc := NewSupplierSourceService(
				repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{},
			)

			result, err := svc.Sync(context.Background(), 7)

			require.ErrorIs(t, err, ErrSupplierSourceIdentityConflict)
			require.Equal(t, "match_existing_account", result.FailedStep)
			require.Zero(t, accounts.createCalls)
			require.Empty(t, accounts.updated)
		})
	}
}

func TestUS048_IncompatibleTransportExactMatchDoesNotBlockParallelProjection(t *testing.T) {
	// Wrong-transport same key/endpoint is a separate identity — create BaiduV2 projection,
	// do not rewrite or adopt the OpenAI misconfigured account.
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "百度", SupplierLane: "qianfan", ChannelType: newapiconstant.ChannelTypeBaiduV2, Endpoint: "https://qianfan.baidubce.com",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{
			ClientModelID: "deepseek-v4-flash-0731", UpstreamModelID: "deepseek-v4-flash-0731", PurchaseRatio: &ratio,
		}},
	}}
	existing := &Account{
		ID: 90, Name: "百度千帆误配 OpenAI", Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeOpenAI,
		Credentials: supplierManagedCredentials(
			"https://qianfan.baidubce.com", "secret", map[string]string{"deepseek-v4-flash-0731": "deepseek-v4-flash-0731"}, newapiconstant.ChannelTypeOpenAI),
		Status: StatusActive, Schedulable: false,
	}
	accounts := &supplierSyncAccountStoreFake{matches: []*Account{existing}}
	svc := NewSupplierSourceService(
		repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{},
	)

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.FailedStep)
	require.Equal(t, 1, accounts.createCalls)
	require.Equal(t, newapiconstant.ChannelTypeOpenAI, existing.ChannelType, "incompatible OpenAI account must remain untouched")
}

func TestUS048_MultiBandExactAccountMatchBlocksDuplicateSupplierAccountCreation(t *testing.T) {
	// In 1:1 single-account mode, a single unmanaged exact match whose model_mapping
	// is a subset of the source's models is safely adopted without creating duplicates.
	ratio03, ratio05 := 0.3, 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "model-band-2", UpstreamModelID: "model-band-2", PurchaseRatio: &ratio03},
			{ClientModelID: "model-band-3", UpstreamModelID: "model-band-3", PurchaseRatio: &ratio05},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{matches: []*Account{{
		ID: 90, Name: "existing exact account", Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeOpenAI,
		Credentials: supplierManagedCredentials(
			"https://supplier.example/v1", "secret", map[string]string{"model-band-2": "model-band-2"}, 1),
		Status: StatusActive, Schedulable: true,
	}}}
	svc := NewSupplierSourceService(
		repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{},
	)

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.FailedStep)
	require.Zero(t, accounts.createCalls)
	require.Len(t, accounts.updated, 1)
	require.True(t, accounts.updated[0].Adopt)
	require.True(t, accounts.updated[0].SingleAccountMode)
	require.Equal(t, int64(90), accounts.updated[0].AccountID)
	require.Equal(t, map[string]float64{"model-band-2": 0.3, "model-band-3": 0.5}, accounts.updated[0].ModelRatios)
}

func TestUS048_SupplierSyncRepairsNonEmptySchedulingProjectionWithoutProbe(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}}
	account := supplierSyncSingleAccount(41, 7, 3, 100, map[string]string{"model": "model"}, map[string]float64{"model": 0.5}, false)
	account.Name = supplierSingleAccountName(repo.stored)
	account.Status = StatusError
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{account}}
	svc := NewSupplierSourceService(
		repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{},
	)

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.NotEmpty(t, accounts.updated)
	require.False(t, accounts.updated[0].MetadataOnly)
	require.Equal(t, StatusActive, accounts.managed[0].Status)
	require.True(t, accounts.managed[0].Schedulable)
}

func TestUS048_SupplierSyncRepairsEmptySchedulingProjectionWithoutProbe(t *testing.T) {
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{},
	}}
	account := supplierSyncSingleAccount(41, 7, 3, 100, map[string]string{}, map[string]float64{}, true)
	account.Name = supplierSingleAccountName(repo.stored)
	account.Status = StatusDisabled
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{account}}
	svc := NewSupplierSourceService(
		repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{},
	)

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.NotEmpty(t, accounts.updated)
	require.False(t, accounts.updated[0].MetadataOnly)
	require.Equal(t, StatusActive, accounts.managed[0].Status)
	require.False(t, accounts.managed[0].Schedulable)
}

func TestUS048_QianfanBaiduV2ExactMatchIsAdopted(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "百度", SupplierLane: "千帆", ChannelType: newapiconstant.ChannelTypeBaiduV2, Endpoint: "https://qianfan.baidubce.com/v2",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{
			ClientModelID: "glm-5.1", UpstreamModelID: "glm-5.1", PurchaseRatio: &ratio,
		}},
	}}
	accounts := &supplierSyncAccountStoreFake{matches: []*Account{{
		ID: 90, Name: "百度千帆", Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeBaiduV2,
		Credentials: supplierManagedCredentials(
			"https://qianfan.baidubce.com", "secret",
			map[string]string{"glm-5.1": "glm-5.1"}, newapiconstant.ChannelTypeBaiduV2),
		GroupIDs: []int64{4, 9}, Status: StatusActive, Schedulable: true,
	}}}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Zero(t, accounts.createCalls)
	require.True(t, accounts.updated[0].Adopt)
	require.Equal(t, int64(90), accounts.updated[0].AccountID)
	require.Equal(t, "adopted", result.Changes[0].Action)
}

func TestUS048_IncompatibleTransportCandidatesAreIgnoredForOpenAISupplier(t *testing.T) {
	// BaiduV2 account with same key must not block OpenAI supplier projection — different transport identity.
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://token.vstecscloud.com/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{
			ClientModelID: "deepseek-v4-pro", UpstreamModelID: "deepseek-v4-pro", PurchaseRatio: &ratio,
		}},
	}}
	accounts := &supplierSyncAccountStoreFake{matches: []*Account{{
		ID: 90, Name: "wrong transport", Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeBaiduV2,
		Credentials: supplierManagedCredentials(
			"https://token.vstecscloud.com/v1", "secret",
			map[string]string{"deepseek-v4-pro": "deepseek-v4-pro"}, 1),
		GroupIDs: []int64{4, 9}, Status: StatusActive, Schedulable: true,
	}}}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.FailedStep)
	require.Equal(t, 1, accounts.createCalls)
}

func TestUS048_ExistingSupplierAccountMultipleMatchesStopBeforeProbeOrWrite(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "百度", SupplierLane: "千帆", ChannelType: newapiconstant.ChannelTypeBaiduV2, Endpoint: "https://qianfan.baidubce.com",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}}
	match := &Account{
		ID: 90, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: newapiconstant.ChannelTypeBaiduV2,
		Credentials: supplierManagedCredentials("https://qianfan.baidubce.com", "secret", map[string]string{"model": "model"}, 46),
	}
	second := cloneSupplierProjectionAccount(match)
	second.ID = 91
	accounts := &supplierSyncAccountStoreFake{matches: []*Account{match, second}}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.ErrorIs(t, err, ErrSupplierSourceMultipleMatches)
	require.Empty(t, result.ProbeResults)
	require.Zero(t, accounts.createCalls)
	require.Empty(t, accounts.updated)
}

func TestUS048_OpenAISupplierAccountsDoNotBlockAnthropicParallelSourceSync(t *testing.T) {
	// Same CloudWise credential already projected under OpenAI chat (source 9 / bands 3–5)
	// must not 409 an Anthropic messages source that needs its own managed accounts.
	fableRatio := 0.85
	opusRatio := 0.2
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 13, SupplierName: "cloudwise", SupplierLane: "anthropic",
		ChannelType: newapiconstant.ChannelTypeAnthropic, Endpoint: "https://api.cloudwise.ai/api",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		AccountConcurrency: 1000,
		Models: []SupplierSourceModel{
			{ClientModelID: "claude-fable-5", UpstreamModelID: "claude-fable-5", PurchaseRatio: &fableRatio},
			{ClientModelID: "claude-opus-4-6", UpstreamModelID: "claude-opus-4-6", PurchaseRatio: &opusRatio},
		},
	}}
	openaiBand3 := supplierSyncManagedAccount(113, 9, 3, 130, map[string]string{"gpt-5.2": "gpt-5.2"}, true)
	openaiBand3.ChannelType = newapiconstant.ChannelTypeOpenAI
	openaiBand3.Credentials = supplierManagedCredentials(
		"https://api.cloudwise.ai/api", "secret",
		map[string]string{"gpt-5.2": "gpt-5.2"}, newapiconstant.ChannelTypeOpenAI,
	)
	openaiBand4 := supplierSyncManagedAccount(114, 9, 4, 140, map[string]string{"hy3": "hy3"}, true)
	openaiBand4.ChannelType = newapiconstant.ChannelTypeOpenAI
	openaiBand4.Credentials = supplierManagedCredentials(
		"https://api.cloudwise.ai/api", "secret",
		map[string]string{"hy3": "hy3"}, newapiconstant.ChannelTypeOpenAI,
	)
	openaiBand5 := supplierSyncManagedAccount(115, 9, 5, 150, map[string]string{"claude-fable-5": "claude-fable-5"}, true)
	openaiBand5.ChannelType = newapiconstant.ChannelTypeOpenAI
	openaiBand5.Credentials = supplierManagedCredentials(
		"https://api.cloudwise.ai/api", "secret",
		map[string]string{"claude-fable-5": "claude-fable-5"}, newapiconstant.ChannelTypeOpenAI,
	)
	accounts := &supplierSyncAccountStoreFake{
		matches: []*Account{openaiBand3, openaiBand4, openaiBand5},
	}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 13)

	require.NoError(t, err)
	require.Empty(t, result.FailedStep)
	require.Equal(t, 1, accounts.createCalls, "Anthropic source should create one stable 1:1 account")
	require.NotEmpty(t, accounts.updated)
	require.Equal(t, map[string]float64{
		"claude-fable-5":  0.85,
		"claude-opus-4-6": 0.2,
	}, accounts.updated[0].ModelRatios)
	require.NotEmpty(t, result.Changes)
}

func TestUS048_SameTransportOtherSourceManagedStillConflicts(t *testing.T) {
	// Parallel sources share identity only when channel_type differs. Same transport + same
	// credential/endpoint owned by another supplier source must still IdentityConflict.
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 14, SupplierName: "cloudwise", SupplierLane: "openai-dup",
		ChannelType: newapiconstant.ChannelTypeOpenAI, Endpoint: "https://api.cloudwise.ai/api",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{
			ClientModelID: "gpt-5.2", UpstreamModelID: "gpt-5.2", PurchaseRatio: &ratio,
		}},
	}}
	otherSource := supplierSyncManagedAccount(113, 9, 3, 130, map[string]string{"gpt-5.2": "gpt-5.2"}, true)
	otherSource.ChannelType = newapiconstant.ChannelTypeOpenAI
	otherSource.Credentials = supplierManagedCredentials(
		"https://api.cloudwise.ai/api", "secret",
		map[string]string{"gpt-5.2": "gpt-5.2"}, newapiconstant.ChannelTypeOpenAI,
	)
	accounts := &supplierSyncAccountStoreFake{matches: []*Account{otherSource}}
	svc := NewSupplierSourceService(
		repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{},
	)

	result, err := svc.Sync(context.Background(), 14)

	require.ErrorIs(t, err, ErrSupplierSourceIdentityConflict)
	require.Equal(t, "match_existing_account", result.FailedStep)
	require.Zero(t, accounts.createCalls)
}

func TestUS048_SupplierSyncSameBandRatioChangeDoesNotTouchAccounts(t *testing.T) {
	ratio := 0.59
	stayRatio := 0.15
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰新名称", SupplierLane: "stbl-5-new", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "stay", UpstreamModelID: "stay", PurchaseRatio: &stayRatio},
			{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio},
		},
	}}
	// Legacy multi-band source (>=2 managed accounts): same-band ratio change is a no-op.
	acc1 := supplierSyncManagedAccount(40, 7, 1, 110, map[string]string{"stay": "stay"}, true)
	acc1.Name = supplierManagedAccountName(repo.stored, 1)
	acc3 := supplierSyncManagedAccount(41, 7, 3, 130, map[string]string{"model": "model"}, true)
	acc3.Name = supplierManagedAccountName(repo.stored, 3)
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{acc1, acc3}}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.Empty(t, result.Changes)
	require.Empty(t, accounts.updated)
}

func TestUS048_SupplierSyncCrossBandMoveUpdatesDestinationPriority(t *testing.T) {
	stayRatio := 0.15
	ratio := 0.7 // band 4 → priority 140
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "tokensea", SupplierLane: "anthropic", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "stay", UpstreamModelID: "stay", PurchaseRatio: &stayRatio},
			{ClientModelID: "claude", UpstreamModelID: "claude", PurchaseRatio: &ratio},
		},
	}}
	// Legacy multi-band source (>=2 managed accounts): stale band-3 account moves model to band 4.
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{
		supplierSyncManagedAccount(132, 7, 1, 110, map[string]string{"stay": "stay"}, true),
		supplierSyncManagedAccount(133, 7, 3, 103, map[string]string{"claude": "claude"}, true),
	}}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.FailedStep)
	var destination *Account
	for _, account := range accounts.managed {
		band, ok := supplierDiscountBandFromAccount(account)
		require.True(t, ok)
		if band == 4 {
			destination = account
		}
		if band == 3 {
			require.Empty(t, supplierModelMapping(account.Credentials))
			require.False(t, account.Schedulable)
			require.Equal(t, 130, account.Priority, "cleared band keeps formula priority for its own band")
		}
	}
	require.NotNil(t, destination, "cross-band move must create/update the destination band account")
	require.Equal(t, 140, destination.Priority)
	require.Equal(t, map[string]string{"claude": "claude"}, supplierModelMapping(destination.Credentials))
	require.True(t, destination.Schedulable)
}

func TestUS048_SupplierSyncBasePriorityChangeWithMappingChangeUpdatesPriority(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "tokensea", SupplierLane: "anthropic", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 200,
		Models: []SupplierSourceModel{
			{ClientModelID: "claude", UpstreamModelID: "claude", PurchaseRatio: &ratio},
			{ClientModelID: "claude-extra", UpstreamModelID: "claude-extra", PurchaseRatio: &ratio},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{supplierSyncSingleAccount(
		133, 7, 3, 100, map[string]string{"claude": "claude"}, map[string]float64{"claude": 0.5}, true,
	)}}
	accounts.managed[0].Name = supplierSingleAccountName(repo.stored)
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.FailedStep)
	require.Equal(t, 200, accounts.managed[0].Priority,
		"base_priority bump during a mapping sync must rewrite projected priority")
	require.Equal(t, 250, accounts.managed[0].EffectivePriorityForModel("claude"))
	require.Equal(t, map[string]string{
		"claude": "claude", "claude-extra": "claude-extra",
	}, supplierModelMapping(accounts.managed[0].Credentials))
}

// Tokensea regression: source base_priority=110 while projected accounts still sit on
// the previous base=100 values (120/140/150). Scheduling drift forces the structural
// path; if that path fails, priority must still have been rewritten by the leading
// metadata pass — otherwise the admin UI shows source 110 vs accounts 120/140/150.
func TestUS048_SupplierSyncBasePriorityUpdatesEvenWhenStructuralProjectionFails(t *testing.T) {
	ratio02, ratio06, ratio08 := 0.3, 0.7, 0.9
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 9, SupplierName: "tokensea", SupplierLane: "anthropic", ChannelType: 14,
		Endpoint:            "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 110,
		Models: []SupplierSourceModel{
			{ClientModelID: "claude-a", UpstreamModelID: "claude-a", PurchaseRatio: &ratio02},
			{ClientModelID: "claude-b", UpstreamModelID: "claude-b", PurchaseRatio: &ratio06},
			{ClientModelID: "claude-c", UpstreamModelID: "claude-c", PurchaseRatio: &ratio08},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{
		managed: []*Account{
			supplierSyncManagedAccount(133, 9, 2, 120, map[string]string{"claude-a": "claude-a"}, false),
			supplierSyncManagedAccount(134, 9, 4, 140, map[string]string{"claude-b": "claude-b"}, false),
			supplierSyncManagedAccount(135, 9, 5, 150, map[string]string{"claude-c": "claude-c"}, false),
		},
		updateErrAt: 4, // after 3 metadata-only priority writes, fail the first structural write
		updateErr:   ErrSupplierProjectionProtocolNotReady,
	}
	for _, account := range accounts.managed {
		band, ok := supplierDiscountBandFromAccount(account)
		require.True(t, ok)
		account.Name = supplierManagedAccountName(repo.stored, band)
		account.ChannelType = 14
		account.Credentials = supplierManagedCredentials(
			"https://supplier.example/v1", "secret", supplierModelMapping(account.Credentials), 14,
		)
	}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 9)

	require.ErrorIs(t, err, ErrSupplierProjectionProtocolNotReady)
	require.NotEmpty(t, result.FailedStep)
	require.Equal(t, []int64{133, 134, 135}, accounts.routingGroupCalls,
		"Anthropic routing ensure must run even when structural projection fails")
	byID := map[int64]*Account{}
	for _, account := range accounts.managed {
		byID[account.ID] = account
	}
	require.Equal(t, 130, byID[133].Priority, "band 2 must move from base100 to base110 even when structural sync fails")
	require.Equal(t, 150, byID[134].Priority, "band 4 must move from base100 to base110 even when structural sync fails")
	require.Equal(t, 160, byID[135].Priority, "band 5 must move from base100 to base110 even when structural sync fails")
	metadataWrites := 0
	for _, update := range accounts.updated {
		if update.MetadataOnly {
			metadataWrites++
			require.Contains(t, []int{130, 150, 160}, update.Priority)
		}
	}
	require.Equal(t, 3, metadataWrites)
}

func TestUS048_SupplierSyncMetadataOnlyAcceptsJSONNumberDiscountBand(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "tokensea", SupplierLane: "anthropic", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "claude", UpstreamModelID: "claude", PurchaseRatio: &ratio}},
	}}
	account := supplierSyncSingleAccount(133, 7, 3, 102, map[string]string{"claude": "claude"}, map[string]float64{"claude": 0.5}, true)
	account.Name = supplierSingleAccountName(repo.stored)
	account.Extra[SupplierDiscountBandExtraKey] = json.Number("3")
	account.Extra[SupplierSourceIDExtraKey] = json.Number("7")
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{account}}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.FailedStep)
	require.Equal(t, 100, accounts.managed[0].Priority)
	require.True(t, accounts.updated[0].MetadataOnly)
}

func TestUS048_SupplierSyncEarlyErrorsAlwaysReportFailedStep(t *testing.T) {
	ratio := 0.5
	source := &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: 1, Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}

	tests := []struct {
		name      string
		repo      *supplierSourceRepoFake
		accounts  *supplierSyncAccountStoreFake
		encryptor SecretEncryptor
		wantStep  string
		wantErr   error
	}{
		{
			name: "load source", repo: &supplierSourceRepoFake{}, accounts: &supplierSyncAccountStoreFake{},
			encryptor: supplierSyncEncryptor{}, wantStep: "load_source",
		},
		{
			name: "empty credential",
			repo: &supplierSourceRepoFake{stored: func() *SupplierSource {
				copied := *source
				copied.EncryptedCredential = "  "
				return &copied
			}()},
			accounts:  &supplierSyncAccountStoreFake{},
			encryptor: supplierSyncEncryptor{}, wantStep: "load_credential",
			wantErr: ErrSupplierSourceInvalidInput,
		},
		{
			name: "load managed accounts", repo: &supplierSourceRepoFake{stored: source},
			accounts:  &supplierSyncAccountStoreFake{listErr: errors.New("injected list failure")},
			encryptor: supplierSyncEncryptor{}, wantStep: "load_managed_accounts",
		},
		{
			name: "match existing account", repo: &supplierSourceRepoFake{stored: source},
			accounts:  &supplierSyncAccountStoreFake{matchErr: errors.New("injected match failure")},
			encryptor: supplierSyncEncryptor{}, wantStep: "match_existing_account",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewSupplierSourceService(
				tt.repo, tt.accounts, &supplierSyncProbeFake{}, tt.encryptor, supplierSourceTestFingerprinter{},
			)

			result, err := svc.Sync(context.Background(), 7)

			require.Error(t, err)
			require.Equal(t, tt.wantStep, result.FailedStep)
			require.NotNil(t, result.Changes)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			}
		})
	}
}

func TestRestoreManagedAPIKeyThenSyncProjectsPlaintext(t *testing.T) {
	const managedKey = "sk-managed-plain"
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 10, SupplierName: "feimiao", SupplierLane: "default", ChannelType: 1,
		Endpoint: "https://supplier.example/v1", EncryptedCredential: "legacy-ciphertext",
		CredentialFingerprint: "fp:legacy", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}}
	account := supplierSyncManagedAccount(118, 10, 3, 100, map[string]string{"model": "model"}, true)
	account.Credentials["api_key"] = managedKey
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{account}}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	restored, err := svc.RestoreCredentialFromManagedAccounts(context.Background(), 10)

	require.NoError(t, err)
	require.Equal(t, managedKey, restored.EncryptedCredential)
	require.Equal(t, "fp:"+managedKey, restored.CredentialFingerprint)
	require.Equal(t, managedKey, repo.stored.EncryptedCredential)

	account.Credentials["api_key"] = "stale-key"
	result, err := svc.Sync(context.Background(), 10)

	require.NoError(t, err)
	require.Empty(t, result.FailedStep)
	projected := ""
	for _, update := range accounts.updated {
		if update.Credential != "" {
			projected = update.Credential
		}
	}
	require.Equal(t, managedKey, projected)
	require.Equal(t, managedKey, accounts.managed[0].GetCredential("api_key"))
}

func TestRestoreCredentialRejectsConflictingManagedAPIKeys(t *testing.T) {
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 10, SupplierName: "feimiao", SupplierLane: "default", ChannelType: 1,
		Endpoint: "https://supplier.example/v1", EncryptedCredential: "legacy-ciphertext",
		CredentialFingerprint: "fp:legacy",
	}}
	first := supplierSyncManagedAccount(1, 10, 3, 100, map[string]string{"model": "model"}, true)
	second := supplierSyncManagedAccount(2, 10, 4, 100, map[string]string{"other": "other"}, true)
	first.Credentials["api_key"] = "sk-one"
	second.Credentials["api_key"] = "sk-two"
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{first, second}}
	svc := NewSupplierSourceService(repo, accounts, nil, nil, supplierSourceTestFingerprinter{})

	_, err := svc.RestoreCredentialFromManagedAccounts(context.Background(), 10)

	require.ErrorIs(t, err, ErrSupplierSourceCredentialRestoreConflict)
	require.Equal(t, 0, repo.updateCalls)
	require.Equal(t, "legacy-ciphertext", repo.stored.EncryptedCredential)
}

func TestRestoreCredentialRejectsMissingManagedAPIKey(t *testing.T) {
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 10, SupplierName: "feimiao", SupplierLane: "default", ChannelType: 1,
		Endpoint: "https://supplier.example/v1", EncryptedCredential: "legacy-ciphertext",
		CredentialFingerprint: "fp:legacy",
	}}
	account := supplierSyncManagedAccount(118, 10, 3, 100, map[string]string{"model": "model"}, true)
	account.Credentials["api_key"] = "   "
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{account}}
	svc := NewSupplierSourceService(repo, accounts, nil, nil, supplierSourceTestFingerprinter{})

	_, err := svc.RestoreCredentialFromManagedAccounts(context.Background(), 10)

	require.ErrorIs(t, err, ErrSupplierSourceCredentialRestoreEmpty)
	require.Equal(t, 0, repo.updateCalls)
	require.Equal(t, "legacy-ciphertext", repo.stored.EncryptedCredential)
}

func supplierSyncManagedAccount(id, sourceID int64, band, priority int, mapping map[string]string, schedulable bool) *Account {
	return &Account{
		ID: id, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: 1,
		Credentials: supplierManagedCredentials("https://supplier.example/v1", "secret", mapping, 1),
		Extra: map[string]any{
			SupplierSourceIDExtraKey: sourceID, SupplierDiscountBandExtraKey: band,
		},
		Priority: priority, Status: StatusActive, Schedulable: schedulable,
		Concurrency: SupplierSourceDefaultAccountConcurrency,
	}
}

func supplierSyncSingleAccount(
	id, sourceID int64,
	band, basePriority int,
	mapping map[string]string,
	ratios map[string]float64,
	schedulable bool,
) *Account {
	account := supplierSyncManagedAccount(id, sourceID, band, basePriority, mapping, schedulable)
	account.Extra[SupplierSingleAccountModeExtraKey] = true
	account.Extra[SupplierModelRatiosExtraKey] = cloneSupplierFloatMap(ratios)
	return account
}

type supplierSyncEncryptor struct{}

func (supplierSyncEncryptor) Encrypt(value string) (string, error) { return "enc:" + value, nil }
func (supplierSyncEncryptor) Decrypt(value string) (string, error) {
	return strings.TrimPrefix(value, "enc:"), nil
}

type supplierSyncProbeFake struct {
	results      map[string]SupplierProbeResult
	failIfCalled bool
}

func (p *supplierSyncProbeFake) ProbeSupplierModel(_ context.Context, input SupplierProbeInput) SupplierProbeResult {
	if p.failIfCalled {
		panic("priority-only sync must not probe")
	}
	if result, ok := p.results[input.UpstreamModelID]; ok {
		return result
	}
	return SupplierProbeResult{Status: SupplierProbeStatusPassed, Protocol: "openai_chat_completions"}
}

type supplierSyncAccountStoreFake struct {
	managed                  []*Account
	matches                  []*Account
	created                  []SupplierManagedAccountCreateInput
	updated                  []SupplierManagedAccountUpdateInput
	concurrencyUpdates       []int
	routingGroupCalls        []int64
	routingGroupChannelTypes []int
	routingGroupErr          error
	operations               []string
	createCalls              int
	getCalls                 int
	nextID                   int64
	updateErrAt              int
	updateErr                error
	getErrAt                 int
	listErr                  error
	matchErr                 error
}

func (f *supplierSyncAccountStoreFake) UpdateManagedAccountConcurrency(
	_ context.Context,
	accountID, sourceID int64,
	discountBand, concurrency int,
) (*Account, error) {
	f.concurrencyUpdates = append(f.concurrencyUpdates, concurrency)
	for index, account := range f.managed {
		if account.ID != accountID {
			continue
		}
		managedSourceID, sourceOK := supplierSourceIDFromAccount(account)
		managedBand, bandOK := supplierDiscountBandFromAccount(account)
		if !sourceOK || !bandOK || managedSourceID != sourceID || managedBand != discountBand {
			return nil, ErrSupplierSourceIdentityConflict
		}
		account.Concurrency = concurrency
		f.managed[index] = account
		return cloneSupplierProjectionAccount(account), nil
	}
	return nil, ErrAccountNotFound
}

func (f *supplierSyncAccountStoreFake) EnsureRoutingGroups(_ context.Context, accountID int64, channelType int) error {
	if f.routingGroupErr != nil {
		return f.routingGroupErr
	}
	f.routingGroupCalls = append(f.routingGroupCalls, accountID)
	f.routingGroupChannelTypes = append(f.routingGroupChannelTypes, channelType)
	return nil
}

func (f *supplierSyncAccountStoreFake) ListManagedAccounts(context.Context, int64) ([]*Account, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	result := make([]*Account, 0, len(f.managed))
	for _, account := range f.managed {
		result = append(result, cloneSupplierProjectionAccount(account))
	}
	return result, nil
}

func (f *supplierSyncAccountStoreFake) FindCredentialEndpointMatches(_ context.Context, match SupplierAccountMatch) ([]*Account, error) {
	if f.matchErr != nil {
		return nil, f.matchErr
	}
	result := make([]*Account, 0, len(f.matches))
	for _, account := range f.matches {
		if !supplierReusableAccountTransport(account, match.Endpoint, match.ChannelType) {
			continue
		}
		result = append(result, cloneSupplierProjectionAccount(account))
	}
	return result, nil
}

func (f *supplierSyncAccountStoreFake) CreateManagedAccount(_ context.Context, input SupplierManagedAccountCreateInput) (*Account, error) {
	f.createCalls++
	f.created = append(f.created, input)
	f.operations = append(f.operations, "create:band="+string(rune('0'+input.DiscountBand)))
	if f.nextID == 0 {
		f.nextID = 100
	}
	f.nextID++
	transport, _ := resolveSupplierManagedTransport(input.Endpoint, input.ChannelType)
	extra := map[string]any{SupplierSourceIDExtraKey: input.SourceID, SupplierDiscountBandExtraKey: input.DiscountBand}
	if input.SingleAccountMode {
		extra[SupplierSingleAccountModeExtraKey] = true
		extra[SupplierModelRatiosExtraKey] = cloneSupplierFloatMap(input.ModelRatios)
	}
	account := &Account{
		ID: f.nextID, Name: input.Name, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: transport.ChannelType,
		Credentials: supplierManagedCredentials(input.Endpoint, input.Credential, map[string]string{}, input.ChannelType),
		Extra:       extra,
		Priority:    input.Priority, Status: StatusActive, Schedulable: false,
	}
	f.managed = append(f.managed, account)
	return cloneSupplierProjectionAccount(account), nil
}

func (f *supplierSyncAccountStoreFake) UpdateManagedAccount(_ context.Context, input SupplierManagedAccountUpdateInput) (*Account, error) {
	f.updated = append(f.updated, input)
	f.operations = append(f.operations, syncOperationLabel(input))
	if len(input.ModelMapping) > 0 && !input.ProtocolProbePassed {
		return nil, ErrSupplierProjectionProtocolNotReady
	}
	if f.updateErrAt > 0 && len(f.updated) == f.updateErrAt {
		if f.updateErr != nil {
			return nil, f.updateErr
		}
		return nil, errors.New("injected update failure")
	}
	for index, account := range f.managed {
		if account.ID != input.AccountID {
			continue
		}
		if input.MetadataOnly {
			account.Name = input.Name
			account.Priority = input.Priority
		} else {
			transport, _ := resolveSupplierManagedTransport(input.Endpoint, input.ChannelType)
			account.Name = input.Name
			account.ChannelType = transport.ChannelType
			account.Credentials = supplierManagedCredentials(input.Endpoint, input.Credential, input.ModelMapping, input.ChannelType)
			if account.Extra == nil {
				account.Extra = make(map[string]any, 4)
			}
			account.Extra[SupplierSourceIDExtraKey] = input.SourceID
			account.Extra[SupplierDiscountBandExtraKey] = input.DiscountBand
			if input.SingleAccountMode {
				account.Extra[SupplierSingleAccountModeExtraKey] = true
				account.Extra[SupplierModelRatiosExtraKey] = cloneSupplierFloatMap(input.ModelRatios)
			}
			account.Priority = input.Priority
			account.Concurrency = ResolveSupplierSourceAccountConcurrency(input.Concurrency)
			account.Status = input.Status
			account.Schedulable = input.Schedulable && len(input.ModelMapping) > 0
		}
		f.managed[index] = account
		return cloneSupplierProjectionAccount(account), nil
	}
	if input.Adopt {
		transport, _ := resolveSupplierManagedTransport(input.Endpoint, input.ChannelType)
		extra := map[string]any{SupplierSourceIDExtraKey: input.SourceID, SupplierDiscountBandExtraKey: input.DiscountBand}
		if input.SingleAccountMode {
			extra[SupplierSingleAccountModeExtraKey] = true
			extra[SupplierModelRatiosExtraKey] = cloneSupplierFloatMap(input.ModelRatios)
		}
		account := &Account{
			ID: input.AccountID, Name: input.Name, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: transport.ChannelType,
			Credentials: supplierManagedCredentials(input.Endpoint, input.Credential, input.ModelMapping, input.ChannelType),
			Extra:       extra,
			Priority:    input.Priority, Status: input.Status, Schedulable: input.Schedulable,
		}
		f.managed = append(f.managed, account)
		return cloneSupplierProjectionAccount(account), nil
	}
	return nil, ErrAccountNotFound
}

func (f *supplierSyncAccountStoreFake) GetAccount(_ context.Context, accountID int64) (*Account, error) {
	f.getCalls++
	if f.getErrAt > 0 && f.getCalls == f.getErrAt {
		return nil, errors.New("injected readback failure")
	}
	for _, account := range f.managed {
		if account.ID == accountID {
			return cloneSupplierProjectionAccount(account), nil
		}
	}
	return nil, ErrAccountNotFound
}

func syncOperationLabel(input SupplierManagedAccountUpdateInput) string {
	return "update:band=" + string(rune('0'+input.DiscountBand)) + ":models=" + string(rune('0'+len(input.ModelMapping)))
}

func TestUS048_SupplierSyncAnthropicEnsuresClaudeRoutingGroup(t *testing.T) {
	ratio := 0.16
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 14, SupplierName: "tokensea", SupplierLane: "anthropic",
		ChannelType:         newapiconstant.ChannelTypeAnthropic,
		Endpoint:            "https://agent.tokensea.ai",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{
			{ClientModelID: "claude-opus-4-6", UpstreamModelID: "claude-opus-4-6", PurchaseRatio: &ratio},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{
		supplierSyncManagedAccount(136, 14, 1, 110, map[string]string{"claude-opus-4-6": "claude-opus-4-6"}, true),
		supplierSyncManagedAccount(133, 14, 2, 120, map[string]string{}, false),
	}}
	for _, account := range accounts.managed {
		band, ok := supplierDiscountBandFromAccount(account)
		require.True(t, ok)
		account.Name = supplierManagedAccountName(repo.stored, band)
		account.ChannelType = newapiconstant.ChannelTypeAnthropic
		account.Credentials = supplierManagedCredentials(
			"https://agent.tokensea.ai", "secret", supplierModelMapping(account.Credentials),
			newapiconstant.ChannelTypeAnthropic,
		)
	}
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	_, err := svc.Sync(context.Background(), 14)

	require.NoError(t, err)
	require.Contains(t, accounts.routingGroupCalls, int64(136))
	require.Contains(t, accounts.routingGroupCalls, int64(133))
	for _, channelType := range accounts.routingGroupChannelTypes {
		require.Equal(t, newapiconstant.ChannelTypeAnthropic, channelType)
	}
}

func TestUS048_SupplierSyncOpenAISkipsClaudeRoutingGroup(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", ChannelType: newapiconstant.ChannelTypeOpenAI,
		Endpoint:            "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		Models: []SupplierSourceModel{{ClientModelID: "model", UpstreamModelID: "model", PurchaseRatio: &ratio}},
	}}
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{supplierSyncManagedAccount(
		41, 7, 3, 130, map[string]string{"model": "model"}, true,
	)}}
	accounts.managed[0].Name = supplierManagedAccountName(repo.stored, 3)
	svc := NewSupplierSourceService(repo, accounts, &supplierSyncProbeFake{failIfCalled: true}, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	_, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, accounts.routingGroupCalls)
}

func TestUS048_SupplierSyncAppliesSourceAccountConcurrency(t *testing.T) {
	ratio := 0.5
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		AccountConcurrency: 1000,
		Models: []SupplierSourceModel{
			{ClientModelID: "deepseek-v4-pro", UpstreamModelID: "deepseek-v4-pro", PurchaseRatio: &ratio},
		},
	}}
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{{
		ID: 41, Name: "佳杰/stbl-5", Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: 1,
		Credentials: supplierManagedCredentials(
			"https://supplier.example/v1", "secret",
			map[string]string{"deepseek-v4-pro": "deepseek-v4-pro"}, 1),
		Extra: map[string]any{
			SupplierSourceIDExtraKey:          int64(7),
			SupplierDiscountBandExtraKey:      3,
			SupplierSingleAccountModeExtraKey: true,
			SupplierModelRatiosExtraKey:       map[string]float64{"deepseek-v4-pro": 0.5},
		},
		Priority: 100, Status: StatusActive, Schedulable: true, Concurrency: 1,
	}}}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	_, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Equal(t, []int{1000}, accounts.concurrencyUpdates)
	require.Empty(t, accounts.updated, "concurrency-only sync must not use projection/metadata writes")
	require.Equal(t, 1000, accounts.managed[0].Concurrency)
}

func TestUS048_SupplierSyncProtocolIdentityDriftRepairsWithoutProbe(t *testing.T) {
	ratio := 0.5
	capabilityID := int64(797)
	repo := &supplierSourceRepoFake{stored: &SupplierSource{
		ID: 7, SupplierName: "佳杰", SupplierLane: "stbl-5", Endpoint: "https://supplier.example/v1",
		EncryptedCredential: "secret", CredentialFingerprint: "fp:secret", BasePriority: 100,
		AccountConcurrency: 1000,
		Models: []SupplierSourceModel{{
			ClientModelID: "deepseek-v4-pro", UpstreamModelID: "deepseek-v4-pro", PurchaseRatio: &ratio,
		}},
	}}
	accounts := &supplierSyncAccountStoreFake{managed: []*Account{{
		ID: 41, Name: "佳杰/stbl-5", Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: 1,
		Credentials: map[string]any{
			"base_url": "https://supplier.example/v1", "api_key": "secret",
			"model_mapping": map[string]string{"deepseek-v4-pro": "deepseek-v4-pro"},
		},
		Extra: map[string]any{
			SupplierSourceIDExtraKey:          int64(7),
			SupplierDiscountBandExtraKey:      3,
			SupplierSingleAccountModeExtraKey: true,
			SupplierModelRatiosExtraKey:       map[string]float64{"deepseek-v4-pro": 0.5},
		},
		Priority: 100, Status: StatusActive, Schedulable: true, Concurrency: 1000,
		ProtocolEndpointCapabilityID: &capabilityID,
		ProtocolEndpointCapability:   &ProtocolEndpointCapability{ID: capabilityID, CapabilityKey: "stale-identity"},
	}}}
	probe := &supplierSyncProbeFake{failIfCalled: true}
	svc := NewSupplierSourceService(repo, accounts, probe, supplierSyncEncryptor{}, supplierSourceTestFingerprinter{})

	result, err := svc.Sync(context.Background(), 7)

	require.NoError(t, err)
	require.Empty(t, result.ProbeResults)
	require.NotEmpty(t, accounts.updated)
	require.True(t, accounts.updated[0].ProtocolProbePassed)
}

func TestSupplierAccountNeedsProtocolRepublishDetectsTransportDrift(t *testing.T) {
	account := &Account{
		Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: newapiconstant.ChannelTypeOpenAI,
		Credentials: supplierManagedCredentials(
			"https://qianfan.baidubce.com", "secret", map[string]string{"glm-5.3": "glm-5.3"},
			newapiconstant.ChannelTypeOpenAI,
		),
		ProtocolEndpointCapabilityID: func() *int64 { id := int64(797); return &id }(),
	}
	require.True(t, supplierAccountNeedsProtocolRepublish(
		account, "https://qianfan.baidubce.com", newapiconstant.ChannelTypeBaiduV2,
	))
}

func TestSupplierAccountNeedsProtocolRepublishDetectsLegacyNonExclusiveCredentials(t *testing.T) {
	// Pre-fix managed rows only had bare base_url; sync must republish exclusive shape.
	account := &Account{
		Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: 1,
		Credentials: map[string]any{
			"base_url":      "https://supplier.example/v1",
			"api_key":       "secret",
			"model_mapping": map[string]string{"model": "model"},
		},
	}
	require.False(t, accountDeclaresExclusiveProtocolEndpoints(account))
	require.True(t, supplierAccountNeedsProtocolRepublish(account, "https://supplier.example/v1", 1))

	migrated := &Account{
		Platform: PlatformNewAPI, Type: AccountTypeAPIKey, ChannelType: 1,
		Credentials: supplierManagedCredentials(
			"https://supplier.example/v1", "secret", map[string]string{"model": "model"}, 1),
	}
	require.False(t, supplierAccountNeedsProtocolRepublish(migrated, "https://supplier.example/v1", 1))
}

func TestSupplierAccountNeedsProtocolRepublishSkipsAlignedMediaOnlyAccount(t *testing.T) {
	account := &Account{
		Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeDoubaoVideo,
		Credentials: supplierManagedCredentials(
			"https://www.fmgo.top", "secret",
			map[string]string{"doubao-seedance-2-0-260128": "feimiao-v2-431-720p-15s"},
			newapiconstant.ChannelTypeDoubaoVideo,
		),
	}

	require.False(t, supplierAccountNeedsProtocolRepublish(
		account, "https://www.fmgo.top", newapiconstant.ChannelTypeDoubaoVideo,
	))
}

func TestSupplierAccountNeedsProtocolRepublishCleansStaleMediaOnlyCapability(t *testing.T) {
	capabilityID := int64(797)
	account := &Account{
		Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeDoubaoVideo,
		Credentials: supplierManagedCredentials(
			"https://www.fmgo.top", "secret",
			map[string]string{"doubao-seedance-2-0-260128": "feimiao-v2-431-720p-15s"},
			newapiconstant.ChannelTypeDoubaoVideo,
		),
		ProtocolEndpointCapabilityID: &capabilityID,
	}

	require.True(t, supplierAccountNeedsProtocolRepublish(
		account, "https://www.fmgo.top", newapiconstant.ChannelTypeDoubaoVideo,
	))
}
