package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	// SupplierModelRatiosExtraKey stores normalized client_model_id -> purchase_ratio
	// on 1:1 supplier-managed accounts for per-model dynamic scheduling priority.
	SupplierModelRatiosExtraKey = "supplier_model_ratios"

	// SupplierSingleAccountModeExtraKey marks a supplier-managed account as using
	// 1:1 stable projection with per-model dynamic priority (base + round(ratio*100)).
	SupplierSingleAccountModeExtraKey = "supplier_single_account_mode"

	// SupplierSingleAccountDefaultBand is the nominal band marker persisted on
	// brand-new or adopted 1:1 supplier-managed accounts so legacy identity checks remain valid.
	SupplierSingleAccountDefaultBand = 1
)

// IsSupplierSingleAccountMode reports whether the account is a 1:1 supplier-managed
// account using per-model dynamic priority.
func (a *Account) IsSupplierSingleAccountMode() bool {
	if a == nil || a.Extra == nil {
		return false
	}
	enabled, ok := a.Extra[SupplierSingleAccountModeExtraKey].(bool)
	return ok && enabled
}

// SupplierModelRatio returns the configured purchase ratio (0 < ratio <= 1) for modelID
// on this account, matching exact key first and then case-insensitively.
func (a *Account) SupplierModelRatio(modelID string) (float64, bool) {
	if a == nil || a.Extra == nil {
		return 0, false
	}
	trimmed := strings.TrimSpace(modelID)
	if trimmed == "" {
		return 0, false
	}
	rawRatios, exists := a.Extra[SupplierModelRatiosExtraKey]
	if !exists || rawRatios == nil {
		return 0, false
	}
	lower := strings.ToLower(trimmed)
	switch typed := rawRatios.(type) {
	case map[string]float64:
		if ratio, ok := typed[trimmed]; ok {
			return validateSupplierRatioFloat(ratio)
		}
		if ratio, ok := typed[lower]; ok {
			return validateSupplierRatioFloat(ratio)
		}
		for key, ratio := range typed {
			if strings.EqualFold(strings.TrimSpace(key), trimmed) {
				return validateSupplierRatioFloat(ratio)
			}
		}
	case map[string]any:
		if raw, ok := typed[trimmed]; ok {
			return parseSupplierRatioAny(raw)
		}
		if raw, ok := typed[lower]; ok {
			return parseSupplierRatioAny(raw)
		}
		for key, raw := range typed {
			if strings.EqualFold(strings.TrimSpace(key), trimmed) {
				return parseSupplierRatioAny(raw)
			}
		}
	}
	return 0, false
}

// EffectivePriorityForModel returns the scheduling priority for modelID.
// For 1:1 supplier-managed accounts carrying a valid ratio for modelID, it returns
// account.Priority + round(ratio * 100) clamped safely to int32.
// For legacy multi-band accounts, non-supplier accounts, or missing ratios, it
// returns account.Priority unchanged.
func (a *Account) EffectivePriorityForModel(modelID string) int {
	if a == nil {
		return 0
	}
	if !a.IsSupplierSingleAccountMode() {
		return a.Priority
	}
	ratio, ok := a.SupplierModelRatio(modelID)
	if !ok {
		return a.Priority
	}
	offset := int64(math.Round(ratio * 100))
	return clampSupplierPriorityInt32(int64(a.Priority) + offset)
}

// SupplierDynamicPriorityOffset returns the priority offset round(ratio * 100)
// for a model's purchase ratio. A nil ratio is treated as full price (1.0 -> 100),
// matching SupplierDiscountBandForRatio's full-price fallback.
func SupplierDynamicPriorityOffset(ratio *float64) (int, error) {
	val, err := resolveSupplierPurchaseRatio(ratio)
	if err != nil {
		return 0, err
	}
	return int(math.Round(val * 100)), nil
}

// SupplierDynamicModelPriority returns basePriority + round(ratio * 100), clamped
// safely within Postgres int32 bounds.
func SupplierDynamicModelPriority(basePriority int, ratio *float64) (int, error) {
	offset, err := SupplierDynamicPriorityOffset(ratio)
	if err != nil {
		return 0, err
	}
	return clampSupplierPriorityInt32(int64(basePriority) + int64(offset)), nil
}

func resolveSupplierPurchaseRatio(ratio *float64) (float64, error) {
	if ratio == nil {
		return 1.0, nil
	}
	val, ok := validateSupplierRatioFloat(*ratio)
	if !ok {
		return 0, ErrSupplierSourceInvalidPurchaseRatio
	}
	return val, nil
}

func validateSupplierRatioFloat(ratio float64) (float64, bool) {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 || ratio > 1 {
		return 0, false
	}
	return ratio, true
}

func parseSupplierRatioAny(raw any) (float64, bool) {
	switch typed := raw.(type) {
	case float64:
		return validateSupplierRatioFloat(typed)
	case float32:
		return validateSupplierRatioFloat(float64(typed))
	case int:
		return validateSupplierRatioFloat(float64(typed))
	case int64:
		return validateSupplierRatioFloat(float64(typed))
	case int32:
		return validateSupplierRatioFloat(float64(typed))
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		return validateSupplierRatioFloat(parsed)
	default:
		return 0, false
	}
}

func clampSupplierPriorityInt32(value int64) int {
	if value > postgresInt32Max {
		return postgresInt32Max
	}
	if value < postgresInt32Min {
		return postgresInt32Min
	}
	return int(value)
}

func supplierSingleAccountName(source *SupplierSource) string {
	return fmt.Sprintf("%s/%s", source.SupplierName, source.SupplierLane)
}

func supplierSingleAccountTargets(source *SupplierSource) (map[string]string, map[string]float64, error) {
	if source == nil {
		return nil, nil, ErrSupplierSourceInvalidInput
	}
	mapping := make(map[string]string, len(source.Models))
	ratios := make(map[string]float64, len(source.Models))
	for _, model := range source.Models {
		ratio, err := resolveSupplierPurchaseRatio(model.PurchaseRatio)
		if err != nil {
			return nil, nil, err
		}
		mapping[model.ClientModelID] = model.UpstreamModelID
		ratios[strings.ToLower(strings.TrimSpace(model.ClientModelID))] = ratio
	}
	return mapping, ratios, nil
}

func supplierAccountModelRatios(account *Account) map[string]float64 {
	if account == nil || account.Extra == nil {
		return map[string]float64{}
	}
	raw, exists := account.Extra[SupplierModelRatiosExtraKey]
	if !exists || raw == nil {
		return map[string]float64{}
	}
	out := make(map[string]float64)
	switch typed := raw.(type) {
	case map[string]float64:
		for key, val := range typed {
			if valid, ok := validateSupplierRatioFloat(val); ok {
				out[strings.ToLower(strings.TrimSpace(key))] = valid
			}
		}
	case map[string]any:
		for key, val := range typed {
			if valid, ok := parseSupplierRatioAny(val); ok {
				out[strings.ToLower(strings.TrimSpace(key))] = valid
			}
		}
	}
	return out
}

func supplierModelRatiosEqual(account *Account, target map[string]float64) bool {
	actual := supplierAccountModelRatios(account)
	if len(actual) != len(target) {
		return false
	}
	for key, want := range target {
		got, ok := actual[key]
		if !ok || math.Abs(got-want) > 1e-9 {
			return false
		}
	}
	return true
}

func cloneSupplierFloatMap(input map[string]float64) map[string]float64 {
	if input == nil {
		return map[string]float64{}
	}
	out := make(map[string]float64, len(input))
	for k, v := range input {
		out[k] = v
	}
	return out
}

func supplierSingleAccountPriorityPreviewEntries(source *SupplierSource) ([]SupplierPriorityPreviewEntry, error) {
	if source == nil {
		return nil, ErrSupplierSourceInvalidInput
	}
	modelsByOffset := make(map[int][]string)
	for _, model := range source.Models {
		offset, err := SupplierDynamicPriorityOffset(model.PurchaseRatio)
		if err != nil {
			return nil, err
		}
		modelsByOffset[offset] = append(modelsByOffset[offset], model.ClientModelID)
	}
	offsets := make([]int, 0, len(modelsByOffset))
	for offset := range modelsByOffset {
		offsets = append(offsets, offset)
	}
	sort.Ints(offsets)
	entries := make([]SupplierPriorityPreviewEntry, 0, len(offsets))
	for _, offset := range offsets {
		modelIDs := modelsByOffset[offset]
		sort.Strings(modelIDs)
		entries = append(entries, SupplierPriorityPreviewEntry{
			SourceID:          source.ID,
			SupplierName:      source.SupplierName,
			SupplierLane:      source.SupplierLane,
			SingleAccountMode: true,
			DiscountBand:      0,
			DiscountPriority:  offset,
			Priority:          clampSupplierPriorityInt32(int64(source.BasePriority) + int64(offset)),
			ClientModelIDs:    modelIDs,
		})
	}
	return entries, nil
}

func (s *SupplierSourceService) syncSingleAccountMode(
	ctx context.Context,
	source *SupplierSource,
	credential string,
	managed []*Account,
	result *SupplierSourceSyncResult,
) (*SupplierSourceSyncResult, error) {
	targetMapping, targetRatios, err := supplierSingleAccountTargets(source)
	if err != nil {
		result.FailedStep = "build_targets"
		return result, err
	}

	var existing *Account
	band := SupplierSingleAccountDefaultBand
	if len(managed) == 1 {
		existing = cloneSupplierProjectionAccount(managed[0])
		existingBand, ok := supplierDiscountBandFromAccount(existing)
		if !ok {
			result.FailedStep = "index_managed_accounts"
			return result, ErrSupplierSourceIdentityConflict
		}
		band = existingBand
	}

	var adoptAccount *Account
	if existing == nil && len(targetMapping) > 0 {
		adoptAccount, err = s.findReusableSingleAccount(ctx, source, credential, targetMapping)
		if err != nil {
			result.FailedStep = "match_existing_account"
			return result, err
		}
	}

	targetName := supplierSingleAccountName(source)
	targetPriority := source.BasePriority

	// Leading metadata convergence (name + base_priority) before structural projection.
	if existing != nil && (existing.Name != targetName || existing.Priority != targetPriority) {
		before := cloneSupplierProjectionAccount(existing)
		updated, updateErr := s.accounts.UpdateManagedAccount(ctx, SupplierManagedAccountUpdateInput{
			AccountID:         existing.ID,
			SourceID:          source.ID,
			DiscountBand:      band,
			SingleAccountMode: true,
			Name:              targetName,
			Priority:          targetPriority,
			MetadataOnly:      true,
		})
		if updateErr != nil {
			result.FailedStep = "metadata_single_account"
			return result, updateErr
		}
		existing = cloneSupplierProjectionAccount(updated)
		change := supplierAccountChange(before, updated, band, "updated")
		change.SingleAccountMode = true
		result.Changes = append(result.Changes, change)
	}

	// Ensure Anthropic routing group membership before structural projection.
	if existing != nil && supplierNeedsAnthropicRoutingGroup(source.ChannelType) {
		if err := s.accounts.EnsureRoutingGroups(ctx, existing.ID, source.ChannelType); err != nil {
			result.FailedStep = "routing_group_single_account"
			return result, err
		}
	}

	if existing == nil && len(targetMapping) == 0 && adoptAccount == nil {
		return result, nil
	}

	structureChanged := existing == nil ||
		!existing.IsSupplierSingleAccountMode() ||
		!supplierModelRatiosEqual(existing, targetRatios) ||
		!supplierAccountStructureMatches(existing, source.Endpoint, source.ChannelType, credential, targetMapping) ||
		supplierAccountNeedsProtocolRepublish(existing, source.Endpoint, source.ChannelType) ||
		!supplierSchedulingProjectionMatches(existing, targetMapping)

	if !structureChanged {
		wantConcurrency := ResolveSupplierSourceAccountConcurrency(source.AccountConcurrency)
		if len(targetMapping) > 0 && existing.Concurrency != wantConcurrency {
			before := cloneSupplierProjectionAccount(existing)
			updated, concErr := s.accounts.UpdateManagedAccountConcurrency(
				ctx, existing.ID, source.ID, band, wantConcurrency,
			)
			if concErr != nil {
				result.FailedStep = "concurrency_single_account"
				return result, concErr
			}
			readback, readbackErr := s.accounts.GetAccount(ctx, updated.ID)
			if readbackErr != nil {
				result.FailedStep = "concurrency_single_account"
				return result, readbackErr
			}
			change := supplierAccountChange(before, readback, band, "updated")
			change.SingleAccountMode = true
			result.Changes = append(result.Changes, change)
		}
		return result, nil
	}

	account := existing
	before := cloneSupplierProjectionAccount(existing)
	adopt := false
	created := false
	if account == nil {
		if adoptAccount != nil {
			account = adoptAccount
			before = cloneSupplierProjectionAccount(adoptAccount)
			adopt = true
		} else {
			createInput := SupplierManagedAccountCreateInput{
				SourceID:          source.ID,
				DiscountBand:      band,
				SingleAccountMode: true,
				ModelRatios:       cloneSupplierFloatMap(targetRatios),
				Name:              targetName,
				Endpoint:          source.Endpoint,
				ChannelType:       source.ChannelType,
				Credential:        credential,
				Priority:          targetPriority,
				Concurrency:       source.AccountConcurrency,
			}
			account, err = s.accounts.CreateManagedAccount(ctx, createInput)
			if err != nil {
				result.FailedStep = "create_single_account"
				return result, err
			}
			created = true
		}
	}

	updateInput := SupplierManagedAccountUpdateInput{
		AccountID:           account.ID,
		SourceID:            source.ID,
		DiscountBand:        band,
		SingleAccountMode:   true,
		ModelRatios:         cloneSupplierFloatMap(targetRatios),
		Name:                targetName,
		Endpoint:            source.Endpoint,
		ChannelType:         source.ChannelType,
		Credential:          credential,
		ModelMapping:        cloneSupplierStringMap(targetMapping),
		Priority:            targetPriority,
		Concurrency:         source.AccountConcurrency,
		Status:              StatusActive,
		Schedulable:         len(targetMapping) > 0,
		Adopt:               adopt,
		ProtocolProbePassed: len(targetMapping) > 0,
	}
	updated, updateErr := s.accounts.UpdateManagedAccount(ctx, updateInput)
	if updateErr != nil {
		if created {
			change := supplierAccountChange(before, account, band, "created")
			change.SingleAccountMode = true
			result.Changes = append(result.Changes, change)
		}
		result.FailedStep = "update_single_account"
		return result, updateErr
	}

	action := "updated"
	switch {
	case created:
		action = "created"
	case adopt:
		action = "adopted"
	case len(targetMapping) == 0:
		action = "cleared"
	}

	readback, readbackErr := s.accounts.GetAccount(ctx, updated.ID)
	if readbackErr != nil {
		change := supplierAccountChange(before, updated, band, action)
		change.SingleAccountMode = true
		result.Changes = append(result.Changes, change)
		result.FailedStep = "verify_single_account"
		return result, readbackErr
	}
	if len(targetMapping) > 0 {
		if verifyErr := verifySupplierSingleAccountPresent(readback, source.ID, band, targetPriority, targetMapping, targetRatios); verifyErr != nil {
			change := supplierAccountChange(before, readback, band, action)
			change.SingleAccountMode = true
			result.Changes = append(result.Changes, change)
			result.FailedStep = "verify_single_account"
			return result, verifyErr
		}
	}
	change := supplierAccountChange(before, readback, band, action)
	change.SingleAccountMode = true
	result.Changes = append(result.Changes, change)

	if supplierNeedsAnthropicRoutingGroup(source.ChannelType) {
		if err := s.accounts.EnsureRoutingGroups(ctx, readback.ID, source.ChannelType); err != nil {
			result.FailedStep = "routing_group_single_account"
			return result, err
		}
	}
	return result, nil
}

func (s *SupplierSourceService) findReusableSingleAccount(
	ctx context.Context,
	source *SupplierSource,
	credential string,
	targetMapping map[string]string,
) (*Account, error) {
	matches, err := s.accounts.FindCredentialEndpointMatches(ctx, SupplierAccountMatch{
		Endpoint:              source.Endpoint,
		CredentialFingerprint: source.CredentialFingerprint,
		ChannelType:           source.ChannelType,
	})
	if err != nil {
		return nil, err
	}
	relevantMatches := make([]*Account, 0, len(matches))
	for _, match := range matches {
		managedSourceID, managedMatch := supplierSourceIDFromAccount(match)
		if managedMatch && managedSourceID == source.ID {
			continue
		}
		relevantMatches = append(relevantMatches, match)
	}
	if len(relevantMatches) == 0 {
		return nil, nil
	}
	if len(relevantMatches) > 1 {
		return nil, ErrSupplierSourceMultipleMatches
	}
	match := relevantMatches[0]
	if IsSupplierManagedAccount(match) ||
		match.Status != StatusActive ||
		!supplierReusableAccountTransport(match, source.Endpoint, source.ChannelType) {
		return nil, ErrSupplierSourceIdentityConflict
	}
	if !supplierMappingIsSubsetOfTarget(supplierModelMapping(match.Credentials), targetMapping) {
		return nil, ErrSupplierSourceIdentityConflict
	}
	baseURL, _ := match.Credentials["base_url"].(string)
	if !supplierManagedEndpointsEqual(baseURL, source.Endpoint) {
		return nil, ErrSupplierSourceIdentityConflict
	}
	apiKey, _ := match.Credentials["api_key"].(string)
	if strings.TrimSpace(apiKey) != strings.TrimSpace(credential) {
		return nil, ErrSupplierSourceIdentityConflict
	}
	return cloneSupplierProjectionAccount(match), nil
}

func verifySupplierSingleAccountPresent(
	account *Account,
	sourceID int64,
	band int,
	priority int,
	targetMapping map[string]string,
	targetRatios map[string]float64,
) error {
	managedSourceID, sourceOK := supplierSourceIDFromAccount(account)
	managedBand, bandOK := supplierDiscountBandFromAccount(account)
	if !sourceOK || !bandOK || managedSourceID != sourceID || managedBand != band ||
		!account.IsSupplierSingleAccountMode() ||
		account.Priority != priority || !account.Schedulable || account.Status != StatusActive {
		return ErrSupplierProjectionReadbackMismatch
	}
	actual := supplierModelMapping(account.Credentials)
	for clientModelID, upstreamModelID := range targetMapping {
		if actual[clientModelID] != upstreamModelID {
			return ErrSupplierProjectionReadbackMismatch
		}
	}
	if !supplierModelRatiosEqual(account, targetRatios) {
		return ErrSupplierProjectionReadbackMismatch
	}
	return nil
}
