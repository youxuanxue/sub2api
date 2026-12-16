package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	// SettingKeyTKTrustReportHTML stores the published self-contained HTML report served at GET /trust.
	SettingKeyTKTrustReportHTML = "tk_trust_report_html"
	// SettingKeyTKTrustReportMeta stores JSON metadata for the published trust report.
	SettingKeyTKTrustReportMeta = "tk_trust_report_meta"
	// SettingKeyTrustReportPublicEnabled controls whether unauthenticated /trust is publicly visible (default false).
	SettingKeyTrustReportPublicEnabled = "trust_report_public_enabled"
	// SettingKeyTrustReportCustomerEnabled controls whether logged-in terminal customers see /trust-center in their console sidebar (default false).
	SettingKeyTrustReportCustomerEnabled = "trust_report_customer_enabled"
	// MaxTrustReportHTMLBytes caps the published HTML payload at 2 MiB.
	MaxTrustReportHTMLBytes = 2 * 1024 * 1024
)

// TrustReportMeta captures published trust report metadata persisted in settings.
type TrustReportMeta struct {
	UpdatedAt string `json:"updated_at"`
	Bytes     int    `json:"bytes"`
	SHA256    string `json:"sha256"`
	Title     string `json:"title"`
}

// GetTrustReportHTML returns the published trust report HTML verbatim, or "" when not configured.
func (s *SettingService) GetTrustReportHTML(ctx context.Context) (string, error) {
	if s == nil || s.settingRepo == nil {
		return "", nil
	}
	val, err := s.settingRepo.GetValue(ctx, SettingKeyTKTrustReportHTML)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return "", nil
		}
		return "", err
	}
	return val, nil
}

// GetTrustReport loads both the published HTML and metadata. When HTML is present
// but metadata is missing or malformed, bytes and sha256 are computed from HTML.
func (s *SettingService) GetTrustReport(ctx context.Context) (string, *TrustReportMeta, bool, error) {
	if s == nil || s.settingRepo == nil {
		return "", nil, false, nil
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{
		SettingKeyTKTrustReportHTML,
		SettingKeyTKTrustReportMeta,
	})
	if err != nil {
		return "", nil, false, err
	}
	rawHTML := values[SettingKeyTKTrustReportHTML]
	if strings.TrimSpace(rawHTML) == "" {
		return "", nil, false, nil
	}

	var meta TrustReportMeta
	if rawMeta := strings.TrimSpace(values[SettingKeyTKTrustReportMeta]); rawMeta != "" {
		_ = json.Unmarshal([]byte(rawMeta), &meta)
	}
	if meta.Bytes <= 0 {
		meta.Bytes = len(rawHTML)
	}
	if meta.SHA256 == "" {
		sum := sha256.Sum256([]byte(rawHTML))
		meta.SHA256 = hex.EncodeToString(sum[:])
	}
	return rawHTML, &meta, true, nil
}

// SaveTrustReport atomically persists the trust report HTML and computed metadata.
func (s *SettingService) SaveTrustReport(ctx context.Context, html, title string) (*TrustReportMeta, error) {
	if s == nil || s.settingRepo == nil {
		return nil, errors.New("setting repository not configured")
	}
	sum := sha256.Sum256([]byte(html))
	meta := &TrustReportMeta{
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Bytes:     len(html),
		SHA256:    hex.EncodeToString(sum[:]),
		Title:     strings.TrimSpace(title),
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	if err := s.settingRepo.SetMultiple(ctx, map[string]string{
		SettingKeyTKTrustReportHTML: html,
		SettingKeyTKTrustReportMeta: string(metaJSON),
	}); err != nil {
		return nil, err
	}
	return meta, nil
}

// IsTrustReportPublicEnabled reports whether the trust & eval report is exposed
// to unauthenticated visitors at GET/HEAD /trust.
// Fail-closed: nil receiver, missing setting, read error, or any non-"true" value returns false.
func (s *SettingService) IsTrustReportPublicEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return false
	}
	val, err := s.settingRepo.GetValue(ctx, SettingKeyTrustReportPublicEnabled)
	if err != nil {
		return false
	}
	return val == "true"
}

// IsTrustReportCustomerEnabled reports whether the global customer-console switch
// for /trust-center and GET /api/v1/user/trust-report is enabled (default false).
// Fail-closed: nil receiver, missing setting, read error, or any non-"true" value returns false.
func (s *SettingService) IsTrustReportCustomerEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return false
	}
	val, err := s.settingRepo.GetValue(ctx, SettingKeyTrustReportCustomerEnabled)
	if err != nil {
		return false
	}
	return val == "true"
}

func tkMergeDefaultTrustReportSettings(defaults map[string]string) {
	defaults[SettingKeyTrustReportPublicEnabled] = "false"
	defaults[SettingKeyTrustReportCustomerEnabled] = "false"
}

func tkApplyTrustReportParsed(settings map[string]string, result *SystemSettings) {
	if result == nil {
		return
	}
	result.TrustReportPublicEnabled = settings[SettingKeyTrustReportPublicEnabled] == "true"
	result.TrustReportCustomerEnabled = settings[SettingKeyTrustReportCustomerEnabled] == "true"
}

func (s *SettingService) tkAppendTrustReportSettingUpdates(updates map[string]string, settings *SystemSettings) {
	if updates == nil || settings == nil {
		return
	}
	updates[SettingKeyTrustReportPublicEnabled] = strconv.FormatBool(settings.TrustReportPublicEnabled)
	updates[SettingKeyTrustReportCustomerEnabled] = strconv.FormatBool(settings.TrustReportCustomerEnabled)
}
