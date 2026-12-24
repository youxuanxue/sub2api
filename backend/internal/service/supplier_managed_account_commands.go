package service

import (
	"context"
	"log/slog"
	"maps"
	"strings"
)

type SupplierManagedAccountCreateInput struct {
	SourceID          int64
	DiscountBand      int
	SingleAccountMode bool
	ModelRatios       map[string]float64
	Name              string
	Endpoint          string
	ChannelType       int
	Credential        string
	Priority          int
	Concurrency       int
}

type SupplierManagedAccountUpdateInput struct {
	AccountID           int64
	SourceID            int64
	DiscountBand        int
	SingleAccountMode   bool
	ModelRatios         map[string]float64
	MetadataOnly        bool
	Adopt               bool
	Name                string
	Endpoint            string
	ChannelType         int
	Credential          string
	ModelMapping        map[string]string
	Priority            int
	Concurrency         int
	Status              string
	Schedulable         bool
	ProtocolProbePassed bool
}

type SupplierManagedAccountCommands interface {
	CreateSupplierManagedAccount(ctx context.Context, input SupplierManagedAccountCreateInput) (*Account, error)
	UpdateSupplierManagedAccount(ctx context.Context, input SupplierManagedAccountUpdateInput) (*Account, error)
	UpdateSupplierManagedAccountConcurrency(ctx context.Context, accountID, sourceID int64, discountBand, concurrency int) (*Account, error)
	EnsureSupplierRoutingGroups(ctx context.Context, accountID int64, channelType int) error
}

type supplierProjectionAccountUpdater interface {
	UpdateSupplierMetadata(ctx context.Context, accountID int64, name string, priority int) error
	UpdateSupplierConcurrency(ctx context.Context, accountID int64, concurrency int) error
	UpdateSupplierProjection(ctx context.Context, account *Account, protocolProbePassed bool) error
}

type supplierManagedAccountReader interface {
	GetSupplierAccount(ctx context.Context, accountID int64) (*Account, error)
}

func ProvideSupplierManagedAccountCommands(admin AdminService) SupplierManagedAccountCommands {
	commands, ok := admin.(SupplierManagedAccountCommands)
	if !ok {
		panic("admin service does not implement supplier-managed account commands")
	}
	return commands
}

func (s *adminServiceImpl) CreateSupplierManagedAccount(
	ctx context.Context,
	input SupplierManagedAccountCreateInput,
) (*Account, error) {
	if err := validateSupplierManagedAccountCommand(
		input.SourceID,
		input.DiscountBand,
		input.Name,
		input.Endpoint,
		input.Credential,
	); err != nil {
		return nil, err
	}
	transport, err := resolveSupplierManagedTransport(input.Endpoint, input.ChannelType)
	if err != nil {
		return nil, err
	}
	routingGroupIDs, err := s.supplierAnthropicRoutingGroupIDs(ctx, transport.ChannelType)
	if err != nil {
		return nil, err
	}
	extra := map[string]any{
		SupplierSourceIDExtraKey:     input.SourceID,
		SupplierDiscountBandExtraKey: input.DiscountBand,
	}
	if input.SingleAccountMode {
		extra[SupplierSingleAccountModeExtraKey] = true
		extra[SupplierModelRatiosExtraKey] = cloneSupplierFloatMap(input.ModelRatios)
	}
	initialSchedulable := false
	return s.createAccount(ctx, &CreateAccountInput{
		Name: input.Name, Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		ChannelType:          transport.ChannelType,
		Credentials:          supplierManagedCredentials(input.Endpoint, input.Credential, map[string]string{}, input.ChannelType),
		Extra:                extra,
		Concurrency:          ResolveSupplierSourceAccountConcurrency(input.Concurrency),
		Priority:             input.Priority,
		GroupIDs:             routingGroupIDs,
		SkipDefaultGroupBind: true,
	}, accountCreateOptions{
		allowSupplierReservedExtra: true,
		initialSchedulable:         &initialSchedulable,
	})
}

func (s *adminServiceImpl) UpdateSupplierManagedAccount(
	ctx context.Context,
	input SupplierManagedAccountUpdateInput,
) (*Account, error) {
	if s == nil || s.accountRepo == nil || input.AccountID <= 0 {
		return nil, ErrSupplierSourceInvalidInput
	}
	reader, ok := s.accountRepo.(supplierManagedAccountReader)
	if !ok {
		return nil, ErrSupplierProjectionReaderMissing
	}
	account, err := reader.GetSupplierAccount(ctx, input.AccountID)
	if err != nil {
		return nil, err
	}
	account = cloneSupplierProjectionAccount(account)
	if err := validateSupplierManagedIdentity(input.SourceID, input.DiscountBand); err != nil {
		return nil, err
	}
	if input.Adopt {
		if IsSupplierManagedAccount(account) || input.MetadataOnly {
			return nil, ErrSupplierSourceIdentityConflict
		}
	} else {
		sourceID, sourceOK := supplierSourceIDFromAccount(account)
		band, bandOK := supplierDiscountBandFromAccount(account)
		if !sourceOK || !bandOK || sourceID != input.SourceID || band != input.DiscountBand {
			return nil, ErrSupplierSourceIdentityConflict
		}
	}
	if input.MetadataOnly {
		name := strings.TrimSpace(input.Name)
		if name == "" {
			return nil, ErrSupplierSourceInvalidInput
		}
		account.Name = name
		account.Priority = input.Priority
		if err := updateSupplierMetadata(ctx, s.accountRepo, account); err != nil {
			return nil, err
		}
		return account, nil
	}
	if err := validateSupplierManagedAccountCommand(
		input.SourceID,
		input.DiscountBand,
		input.Name,
		input.Endpoint,
		input.Credential,
	); err != nil {
		return nil, err
	}
	if len(input.ModelMapping) > 0 && !input.ProtocolProbePassed {
		return nil, ErrSupplierProjectionProtocolNotReady
	}

	transport, err := resolveSupplierManagedTransport(input.Endpoint, input.ChannelType)
	if err != nil {
		return nil, err
	}
	account.Name = strings.TrimSpace(input.Name)
	account.Platform = PlatformNewAPI
	account.Type = AccountTypeAPIKey
	account.ChannelType = transport.ChannelType
	account.Credentials = supplierManagedCredentials(input.Endpoint, input.Credential, input.ModelMapping, input.ChannelType)
	account.Extra = maps.Clone(account.Extra)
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
	if input.Status == "" {
		account.Status = StatusActive
	} else {
		account.Status = input.Status
	}
	account.Schedulable = input.Schedulable && len(input.ModelMapping) > 0
	if err := updateSupplierProjection(ctx, s.accountRepo, account, input.ProtocolProbePassed); err != nil {
		return nil, err
	}
	if account.Status == StatusActive {
		s.clearRecoveredSupplierCredentialFaultOnProjection(ctx, account.ID)
	}
	return account, nil
}

func (s *adminServiceImpl) clearRecoveredSupplierCredentialFaultOnProjection(ctx context.Context, accountID int64) {
	if s == nil || s.accountRepo == nil || accountID <= 0 {
		return
	}
	faultStore, ok := s.accountRepo.(SupplierCredentialFaultStore)
	if !ok {
		return
	}
	faultAccounts, err := faultStore.ListSupplierCredentialFaultAccounts(ctx)
	if err != nil {
		slog.Warn("supplier_projection_fault_cleanup_lookup_failed", "account_id", accountID, "error", err)
		return
	}
	for index := range faultAccounts {
		snapshot := &faultAccounts[index]
		if snapshot.ID != accountID || !IsSupplierCredentialFault(snapshot.ErrorMessage) {
			continue
		}
		if _, clearErr := faultStore.UpdateSupplierCredentialFault(ctx, snapshot, ""); clearErr != nil {
			slog.Warn("supplier_projection_fault_cleanup_write_failed", "account_id", accountID, "error", clearErr)
		}
		return
	}
}

func (s *adminServiceImpl) UpdateSupplierManagedAccountConcurrency(
	ctx context.Context,
	accountID, sourceID int64,
	discountBand, concurrency int,
) (*Account, error) {
	if s == nil || s.accountRepo == nil || accountID <= 0 || concurrency <= 0 ||
		concurrency > SupplierSourceMaxAccountConcurrency {
		return nil, ErrSupplierSourceInvalidInput
	}
	reader, ok := s.accountRepo.(supplierManagedAccountReader)
	if !ok {
		return nil, ErrSupplierProjectionReaderMissing
	}
	account, err := reader.GetSupplierAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	account = cloneSupplierProjectionAccount(account)
	if err := validateSupplierManagedIdentity(sourceID, discountBand); err != nil {
		return nil, err
	}
	managedSourceID, sourceOK := supplierSourceIDFromAccount(account)
	managedBand, bandOK := supplierDiscountBandFromAccount(account)
	if !sourceOK || !bandOK || managedSourceID != sourceID || managedBand != discountBand {
		return nil, ErrSupplierSourceIdentityConflict
	}
	updater, ok := s.accountRepo.(supplierProjectionAccountUpdater)
	if !ok {
		return nil, ErrSupplierProjectionUpdaterMissing
	}
	if err := updater.UpdateSupplierConcurrency(ctx, account.ID, concurrency); err != nil {
		return nil, err
	}
	account.Concurrency = concurrency
	return account, nil
}

func updateSupplierMetadata(ctx context.Context, repo AccountRepository, account *Account) error {
	updater, ok := repo.(supplierProjectionAccountUpdater)
	if !ok {
		return ErrSupplierProjectionUpdaterMissing
	}
	return updater.UpdateSupplierMetadata(ctx, account.ID, account.Name, account.Priority)
}

func updateSupplierProjection(ctx context.Context, repo AccountRepository, account *Account, protocolProbePassed bool) error {
	updater, ok := repo.(supplierProjectionAccountUpdater)
	if !ok {
		return ErrSupplierProjectionUpdaterMissing
	}
	return updater.UpdateSupplierProjection(ctx, account, protocolProbePassed)
}

func validateSupplierManagedIdentity(sourceID int64, discountBand int) error {
	if sourceID <= 0 || discountBand < 1 || discountBand > 6 {
		return ErrSupplierSourceInvalidInput
	}
	return nil
}

func validateSupplierManagedAccountCommand(sourceID int64, discountBand int, name, endpoint, credential string) error {
	if err := validateSupplierManagedIdentity(sourceID, discountBand); err != nil {
		return err
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(credential) == "" {
		return ErrSupplierSourceInvalidInput
	}
	if _, err := NormalizeSupplierEndpoint(endpoint); err != nil {
		return err
	}
	return nil
}

func supplierManagedCredentials(endpoint, credential string, modelMapping map[string]string, channelType int) map[string]any {
	mapping := make(map[string]any, len(modelMapping))
	for clientModelID, upstreamModelID := range modelMapping {
		mapping[clientModelID] = upstreamModelID
	}
	baseURL := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if transport, err := resolveSupplierManagedTransport(endpoint, channelType); err == nil {
		baseURL = transport.Endpoint
	}
	credentials := map[string]any{
		"api_key":       strings.TrimSpace(credential),
		"model_mapping": mapping,
	}
	// Account-self exclusive endpoint declaration — scheduling identity
	// reads this, not supplier_source_id. Shared with FinalizeAccountCredentials.
	applyExclusiveSupplierProtocolEndpoints(credentials, baseURL, channelType)
	return FinalizeAccountCredentials(credentials, channelType)
}
