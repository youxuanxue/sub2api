package service

import (
	"slices"
)

// ModelAllowlistEnabled reports whether this API key enforces a per-key model allowlist.
func (k *APIKey) ModelAllowlistEnabled() bool {
	return k != nil && k.ModelAllowlist.Enabled
}

// AllowsModel reports whether model is permitted by the intersection of the
// per-key model allowlist and (for non-universal keys) the bound group's allowlist.
// A nil API key imposes no per-key restriction.
func (k *APIKey) AllowsModel(model string) bool {
	if k == nil {
		return true
	}
	if k.ModelAllowlistEnabled() && !k.ModelAllowlist.Allows(model) {
		return false
	}
	if !k.IsUniversal() && k.Group != nil && k.Group.ModelAllowlistEnabled() && !k.Group.ModelAllowlist.Allows(model) {
		return false
	}
	return true
}

// NormalizeAPIKeyModelAllowlist validates and normalizes a per-API-key model allowlist
// by reusing normalizeGroupModelAllowlist (TrimSpace, case-insensitive dedupe preserving
// order, HTTP 400 INVALID_MODEL_ALLOWLIST when enabled=true with an empty list).
func NormalizeAPIKeyModelAllowlist(cfg GroupModelAllowlist) (GroupModelAllowlist, error) {
	return normalizeGroupModelAllowlist(cfg)
}

func apiKeyModelAllowlistEqual(a, b GroupModelAllowlist) bool {
	return a.Enabled == b.Enabled && slices.Equal(a.Models, b.Models)
}

func applyAPIKeyModelAllowlistCreate(apiKey *APIKey, req CreateAPIKeyRequest) error {
	if apiKey == nil || req.ModelAllowlist == nil {
		return nil
	}
	normalized, err := NormalizeAPIKeyModelAllowlist(*req.ModelAllowlist)
	if err != nil {
		return err
	}
	apiKey.ModelAllowlist = normalized
	return nil
}

func applyAPIKeyModelAllowlistUpdate(apiKey *APIKey, req UpdateAPIKeyRequest, fields *APIKeyUpdateFields) error {
	if apiKey == nil || req.ModelAllowlist == nil {
		return nil
	}
	normalized, err := NormalizeAPIKeyModelAllowlist(*req.ModelAllowlist)
	if err != nil {
		return err
	}
	if !apiKeyModelAllowlistEqual(apiKey.ModelAllowlist, normalized) {
		apiKey.ModelAllowlist = normalized
		if fields != nil {
			fields.ModelAllowlist = true
		}
	}
	return nil
}
