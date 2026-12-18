package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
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
	// SettingKeyTKTrustReportPromoMeta stores compact metadata for the matched promotion deliverables.
	SettingKeyTKTrustReportPromoMeta = "tk_trust_report_promo_meta"
	// SettingKeyTKTrustReportPromoPDF stores the base64-encoded formal executive/SOE PDF report.
	SettingKeyTKTrustReportPromoPDF = "tk_trust_report_promo_pdf_b64"
	// SettingKeyTKTrustReportPromoLongImage stores the base64-encoded WeChat outreach long PNG image.
	SettingKeyTKTrustReportPromoLongImage = "tk_trust_report_promo_long_b64"
	// SettingKeyTKTrustReportPromoTableImage stores the base64-encoded pure leaderboard table long PNG image for WeChat reference.
	SettingKeyTKTrustReportPromoTableImage = "tk_trust_report_promo_table_b64"
	// SettingKeyTKTrustReportPromoMoments stores JSON containing the Moments copy text + base64 3:4 PNG cards.
	SettingKeyTKTrustReportPromoMoments = "tk_trust_report_promo_moments_json"
	// SettingKeyTrustReportPublicEnabled controls whether unauthenticated /trust is publicly visible (default false).
	SettingKeyTrustReportPublicEnabled = "trust_report_public_enabled"
	// SettingKeyTrustReportCustomerEnabled controls whether logged-in terminal customers see /trust-center in their console sidebar (default false).
	SettingKeyTrustReportCustomerEnabled = "trust_report_customer_enabled"
	// MaxTrustReportHTMLBytes caps the published HTML payload at 2 MiB.
	MaxTrustReportHTMLBytes = 2 * 1024 * 1024
	// MaxTrustReportPromoAssetBytes caps each individual binary promotion deliverable (PDF / PNG) at 12 MiB.
	MaxTrustReportPromoAssetBytes = 12 * 1024 * 1024
)

// TrustReportMeta captures published trust report metadata persisted in settings.
type TrustReportMeta struct {
	UpdatedAt string `json:"updated_at"`
	Bytes     int    `json:"bytes"`
	SHA256    string `json:"sha256"`
	Title     string `json:"title"`
}

// TrustReportPromoCardMeta describes one WeChat Moments 3:4 card without embedding its binary payload.
type TrustReportPromoCardMeta struct {
	Filename string `json:"filename"`
	Title    string `json:"title"`
	Bytes    int    `json:"bytes"`
}

// TrustReportPromoMeta summarizes the 3 matched promotion deliverables attached to the active trust report.
type TrustReportPromoMeta struct {
	UpdatedAt          string                     `json:"updated_at"`
	PDFFilename        string                     `json:"pdf_filename"`
	PDFBytes           int                        `json:"pdf_bytes"`
	LongImageFilename  string                     `json:"long_image_filename"`
	LongImageBytes     int                        `json:"long_image_bytes"`
	TableImageFilename string                     `json:"table_image_filename,omitempty"`
	TableImageBytes    int                        `json:"table_image_bytes,omitempty"`
	MomentsCopy        string                     `json:"moments_copy"`
	MomentsCards       []TrustReportPromoCardMeta `json:"moments_cards"`
}

// TrustReportPromoCardPayload carries a single Moments 3:4 PNG card (base64-encoded) and title.
type TrustReportPromoCardPayload struct {
	Filename  string `json:"filename"`
	Title     string `json:"title"`
	PNGBase64 string `json:"png_b64"`
}

// TrustReportPromoMomentsPayload is returned by GET /api/v1/admin/trust-report/promo/moments.
type TrustReportPromoMomentsPayload struct {
	CopyText string                        `json:"copy_text"`
	Cards    []TrustReportPromoCardPayload `json:"cards"`
}

// TrustReportPromoSaveInput holds validated binary & text deliverables to persist atomically.
type TrustReportPromoSaveInput struct {
	PDFFilename        string
	PDFBytes           []byte
	LongImageFilename  string
	LongImageBytes     []byte
	TableImageFilename string
	TableImageBytes    []byte
	MomentsCopy        string
	MomentsCards       []TrustReportPromoCardPayload
	MomentsCardMetas   []TrustReportPromoCardMeta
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

// GetTrustReportPromoMeta loads compact metadata for the matched promotion bundle, or nil if not uploaded.
func (s *SettingService) GetTrustReportPromoMeta(ctx context.Context) (*TrustReportPromoMeta, error) {
	if s == nil || s.settingRepo == nil {
		return nil, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyTKTrustReportPromoMeta)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return nil, nil
		}
		return nil, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var meta TrustReportPromoMeta
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// SaveTrustReportPromo atomically persists the formal PDF, WeChat long PNG, and Moments 4-card + copy pack.
func (s *SettingService) SaveTrustReportPromo(ctx context.Context, in TrustReportPromoSaveInput) (*TrustReportPromoMeta, error) {
	if s == nil || s.settingRepo == nil {
		return nil, errors.New("setting repository not configured")
	}
	pdfFilename := strings.TrimSpace(in.PDFFilename)
	if pdfFilename == "" {
		pdfFilename = "TokenKey-大模型真实性与硬能力评测报告-正式解读版.pdf"
	}
	longFilename := strings.TrimSpace(in.LongImageFilename)
	if longFilename == "" {
		longFilename = "TokenKey-五维模型评测-微信客户触达长图.png"
	}
	tableFilename := strings.TrimSpace(in.TableImageFilename)
	if len(in.TableImageBytes) > 0 && tableFilename == "" {
		tableFilename = "TokenKey-V4模型纯能力大表-微信参考长图.png"
	}
	meta := &TrustReportPromoMeta{
		UpdatedAt:          time.Now().UTC().Format(time.RFC3339),
		PDFFilename:        pdfFilename,
		PDFBytes:           len(in.PDFBytes),
		LongImageFilename:  longFilename,
		LongImageBytes:     len(in.LongImageBytes),
		TableImageFilename: tableFilename,
		TableImageBytes:    len(in.TableImageBytes),
		MomentsCopy:        strings.TrimSpace(in.MomentsCopy),
		MomentsCards:       in.MomentsCardMetas,
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	momentsPayload := TrustReportPromoMomentsPayload{
		CopyText: meta.MomentsCopy,
		Cards:    in.MomentsCards,
	}
	momentsJSON, err := json.Marshal(momentsPayload)
	if err != nil {
		return nil, err
	}
	updates := map[string]string{
		SettingKeyTKTrustReportPromoMeta:      string(metaJSON),
		SettingKeyTKTrustReportPromoPDF:       base64.StdEncoding.EncodeToString(in.PDFBytes),
		SettingKeyTKTrustReportPromoLongImage: base64.StdEncoding.EncodeToString(in.LongImageBytes),
		SettingKeyTKTrustReportPromoMoments:   string(momentsJSON),
	}
	if len(in.TableImageBytes) > 0 {
		updates[SettingKeyTKTrustReportPromoTableImage] = base64.StdEncoding.EncodeToString(in.TableImageBytes)
	}
	if err := s.settingRepo.SetMultiple(ctx, updates); err != nil {
		return nil, err
	}
	return meta, nil
}

// GetTrustReportPromoPDF loads and decodes the stored formal executive PDF report.
func (s *SettingService) GetTrustReportPromoPDF(ctx context.Context) ([]byte, string, error) {
	if s == nil || s.settingRepo == nil {
		return nil, "", nil
	}
	vals, err := s.settingRepo.GetMultiple(ctx, []string{
		SettingKeyTKTrustReportPromoMeta,
		SettingKeyTKTrustReportPromoPDF,
	})
	if err != nil {
		return nil, "", err
	}
	b64 := strings.TrimSpace(vals[SettingKeyTKTrustReportPromoPDF])
	if b64 == "" {
		return nil, "", nil
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, "", err
	}
	filename := "TokenKey-大模型真实性与硬能力评测报告-正式解读版.pdf"
	if rawMeta := strings.TrimSpace(vals[SettingKeyTKTrustReportPromoMeta]); rawMeta != "" {
		var meta TrustReportPromoMeta
		if json.Unmarshal([]byte(rawMeta), &meta) == nil && strings.TrimSpace(meta.PDFFilename) != "" {
			filename = strings.TrimSpace(meta.PDFFilename)
		}
	}
	return data, filename, nil
}

// GetTrustReportPromoLongImage loads and decodes the stored WeChat outreach long PNG image.
func (s *SettingService) GetTrustReportPromoLongImage(ctx context.Context) ([]byte, string, error) {
	if s == nil || s.settingRepo == nil {
		return nil, "", nil
	}
	vals, err := s.settingRepo.GetMultiple(ctx, []string{
		SettingKeyTKTrustReportPromoMeta,
		SettingKeyTKTrustReportPromoLongImage,
	})
	if err != nil {
		return nil, "", err
	}
	b64 := strings.TrimSpace(vals[SettingKeyTKTrustReportPromoLongImage])
	if b64 == "" {
		return nil, "", nil
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, "", err
	}
	filename := "TokenKey-五维模型评测-微信客户触达长图.png"
	if rawMeta := strings.TrimSpace(vals[SettingKeyTKTrustReportPromoMeta]); rawMeta != "" {
		var meta TrustReportPromoMeta
		if json.Unmarshal([]byte(rawMeta), &meta) == nil && strings.TrimSpace(meta.LongImageFilename) != "" {
			filename = strings.TrimSpace(meta.LongImageFilename)
		}
	}
	return data, filename, nil
}

// GetTrustReportPromoTableImage loads and decodes the stored pure leaderboard table long PNG image.
func (s *SettingService) GetTrustReportPromoTableImage(ctx context.Context) ([]byte, string, error) {
	if s == nil || s.settingRepo == nil {
		return nil, "", nil
	}
	vals, err := s.settingRepo.GetMultiple(ctx, []string{
		SettingKeyTKTrustReportPromoMeta,
		SettingKeyTKTrustReportPromoTableImage,
	})
	if err != nil {
		return nil, "", err
	}
	b64 := strings.TrimSpace(vals[SettingKeyTKTrustReportPromoTableImage])
	if b64 == "" {
		return nil, "", nil
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, "", err
	}
	filename := "TokenKey-V4模型纯能力大表-微信参考长图.png"
	if rawMeta := strings.TrimSpace(vals[SettingKeyTKTrustReportPromoMeta]); rawMeta != "" {
		var meta TrustReportPromoMeta
		if json.Unmarshal([]byte(rawMeta), &meta) == nil && strings.TrimSpace(meta.TableImageFilename) != "" {
			filename = strings.TrimSpace(meta.TableImageFilename)
		}
	}
	return data, filename, nil
}

// GetTrustReportPromoMoments loads the Moments copy text and 3:4 PNG card payloads.
func (s *SettingService) GetTrustReportPromoMoments(ctx context.Context) (*TrustReportPromoMomentsPayload, error) {
	if s == nil || s.settingRepo == nil {
		return nil, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyTKTrustReportPromoMoments)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return nil, nil
		}
		return nil, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var payload TrustReportPromoMomentsPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, err
	}
	return &payload, nil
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
