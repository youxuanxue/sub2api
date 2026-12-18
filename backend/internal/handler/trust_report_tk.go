package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const (
	// maxTrustReportRequestBodyBytes allows JSON escaping overhead on top of the 2 MiB HTML limit.
	maxTrustReportRequestBodyBytes = 8 * 1024 * 1024
	// maxTrustReportPromoBodyBytes allows base64 JSON payload for formal PDF + WeChat long PNG + 4 Moments PNGs.
	maxTrustReportPromoBodyBytes = 32 * 1024 * 1024

	trustReportContentTypeHTML = "text/html; charset=utf-8"
	trustReportPublicCSP       = "frame-ancestors 'self'"

	trustReportNotPublishedHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Trust &amp; Eval Report Not Published</title>
  <style>
    body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; margin: 0; padding: 48px 24px; background: #0f172a; color: #e2e8f0; display: flex; align-items: center; justify-content: center; min-height: 100vh; box-sizing: border-box; }
    main { max-width: 520px; text-align: center; }
    h1 { font-size: 20px; font-weight: 600; margin: 0 0 12px; color: #f8fafc; }
    p { font-size: 14px; line-height: 1.6; margin: 0; color: #94a3b8; }
  </style>
</head>
<body>
  <main>
    <h1>Trust &amp; Eval Report Not Yet Published</h1>
    <p>The TokenKey Trust &amp; Eval report has not been published yet. Please check back later.</p>
  </main>
</body>
</html>
`
)

// TrustReportStore abstracts persistence for the public trust report page.
type TrustReportStore interface {
	IsTrustReportPublicEnabled(ctx context.Context) bool
	IsTrustReportCustomerEnabled(ctx context.Context) bool
	GetTrustReportHTML(ctx context.Context) (string, error)
	GetTrustReport(ctx context.Context) (html string, meta *service.TrustReportMeta, configured bool, err error)
	SaveTrustReport(ctx context.Context, html, title string) (*service.TrustReportMeta, error)
}

// TrustReportPromoStore is an optional extension implemented by SettingService for matched promotion deliverables.
type TrustReportPromoStore interface {
	GetTrustReportPromoMeta(ctx context.Context) (*service.TrustReportPromoMeta, error)
	SaveTrustReportPromo(ctx context.Context, in service.TrustReportPromoSaveInput) (*service.TrustReportPromoMeta, error)
	GetTrustReportPromoPDF(ctx context.Context) (data []byte, filename string, err error)
	GetTrustReportPromoLongImage(ctx context.Context) (data []byte, filename string, err error)
	GetTrustReportPromoTableImage(ctx context.Context) (data []byte, filename string, err error)
	GetTrustReportPromoMoments(ctx context.Context) (*service.TrustReportPromoMomentsPayload, error)
}

// TrustReportHandler serves the public /trust HTML report and admin publish/status endpoints.
type TrustReportHandler struct {
	store TrustReportStore
}

// NewTrustReportHandler constructs a TrustReportHandler backed by the given store.
func NewTrustReportHandler(store TrustReportStore) *TrustReportHandler {
	return &TrustReportHandler{store: store}
}

// TrustReportAdminResponse is the payload returned by GET/PUT /api/v1/admin/trust-report.
type TrustReportAdminResponse struct {
	Configured      bool                          `json:"configured"`
	PublicEnabled   bool                          `json:"public_enabled"`
	CustomerEnabled bool                          `json:"customer_enabled"`
	Bytes           int                           `json:"bytes"`
	SHA256          string                        `json:"sha256"`
	UpdatedAt       string                        `json:"updated_at"`
	Title           string                        `json:"title"`
	HTML            string                        `json:"html,omitempty"`
	Promo           *service.TrustReportPromoMeta `json:"promo,omitempty"`
}

type trustReportPutRequest struct {
	HTML  string `json:"html"`
	Title string `json:"title"`
}

type trustReportPromoPutRequest struct {
	PDFFilename        string                                `json:"pdf_filename"`
	PDFBase64          string                                `json:"pdf_b64"`
	LongImageFilename  string                                `json:"long_image_filename"`
	LongImageBase64    string                                `json:"long_image_b64"`
	TableImageFilename string                                `json:"table_image_filename,omitempty"`
	TableImageBase64   string                                `json:"table_image_b64,omitempty"`
	MomentsCopy        string                                `json:"moments_copy"`
	MomentsCards       []service.TrustReportPromoCardPayload `json:"moments_cards"`
}

func writeTrustReportHTML(c *gin.Context, status int, html string) {
	c.Header("Content-Type", trustReportContentTypeHTML)
	if c.Request != nil && c.Request.Method == http.MethodHead {
		c.Status(status)
		return
	}
	c.Data(status, trustReportContentTypeHTML, []byte(html))
}

// ServePublic handles GET/HEAD /trust and GET/HEAD /trust/.
func (h *TrustReportHandler) ServePublic(c *gin.Context) {
	// Override global SecurityHeaders middleware (which defaults to X-Frame-Options: DENY
	// and strict nonce CSP) so same-origin /trust-center iframe embedding and inline
	// styles/scripts in the self-contained HTML report both work cleanly.
	c.Header("X-Frame-Options", "SAMEORIGIN")
	c.Header("Content-Security-Policy", trustReportPublicCSP)

	if h == nil || h.store == nil || !h.store.IsTrustReportPublicEnabled(c.Request.Context()) {
		c.Header("Cache-Control", "no-cache")
		writeTrustReportHTML(c, http.StatusNotFound, trustReportNotPublishedHTML)
		return
	}

	html, err := h.store.GetTrustReportHTML(c.Request.Context())
	if err != nil {
		c.Header("Cache-Control", "no-store")
		writeTrustReportHTML(c, http.StatusInternalServerError, `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Error</title></head><body><p>Failed to load trust report.</p></body></html>`)
		return
	}
	if strings.TrimSpace(html) == "" {
		c.Header("Cache-Control", "no-cache")
		writeTrustReportHTML(c, http.StatusNotFound, trustReportNotPublishedHTML)
		return
	}

	c.Header("Cache-Control", "public, max-age=60")
	writeTrustReportHTML(c, http.StatusOK, html)
}

func (h *TrustReportHandler) promoStore() TrustReportPromoStore {
	if h == nil || h.store == nil {
		return nil
	}
	ps, _ := h.store.(TrustReportPromoStore)
	return ps
}

// AdminGet handles GET /api/v1/admin/trust-report.
func (h *TrustReportHandler) AdminGet(c *gin.Context) {
	if h == nil || h.store == nil {
		response.Success(c, TrustReportAdminResponse{Configured: false, PublicEnabled: false})
		return
	}

	ctx := c.Request.Context()
	publicEnabled := h.store.IsTrustReportPublicEnabled(ctx)
	customerEnabled := h.store.IsTrustReportCustomerEnabled(ctx)
	var promoMeta *service.TrustReportPromoMeta
	if ps := h.promoStore(); ps != nil {
		promoMeta, _ = ps.GetTrustReportPromoMeta(ctx)
	}

	html, meta, configured, err := h.store.GetTrustReport(ctx)
	if err != nil {
		response.InternalError(c, "Failed to load trust report")
		return
	}
	if !configured || meta == nil {
		response.Success(c, TrustReportAdminResponse{
			Configured:      false,
			PublicEnabled:   publicEnabled,
			CustomerEnabled: customerEnabled,
			Promo:           promoMeta,
		})
		return
	}

	resp := TrustReportAdminResponse{
		Configured:      true,
		PublicEnabled:   publicEnabled,
		CustomerEnabled: customerEnabled,
		Bytes:           meta.Bytes,
		SHA256:          meta.SHA256,
		UpdatedAt:       meta.UpdatedAt,
		Title:           meta.Title,
		Promo:           promoMeta,
	}
	if includeHTML := strings.TrimSpace(c.Query("include_html")); includeHTML == "1" || strings.EqualFold(includeHTML, "true") {
		resp.HTML = html
	}
	response.Success(c, resp)
}

// AdminPut handles PUT /api/v1/admin/trust-report.
func (h *TrustReportHandler) AdminPut(c *gin.Context) {
	if h == nil || h.store == nil {
		response.InternalError(c, "Trust report storage is not configured")
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTrustReportRequestBodyBytes)
	var req trustReportPutRequest
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			response.BadRequest(c, "Trust report HTML exceeds maximum size of 2 MiB")
			return
		}
		response.InvalidRequest(c)
		return
	}

	if errMsg := validateTrustReportHTML(req.HTML); errMsg != "" {
		response.BadRequest(c, errMsg)
		return
	}

	ctx := c.Request.Context()
	meta, err := h.store.SaveTrustReport(ctx, req.HTML, req.Title)
	if err != nil {
		response.InternalError(c, "Failed to save trust report")
		return
	}

	var promoMeta *service.TrustReportPromoMeta
	if ps := h.promoStore(); ps != nil {
		promoMeta, _ = ps.GetTrustReportPromoMeta(ctx)
	}
	response.Success(c, TrustReportAdminResponse{
		Configured:      true,
		PublicEnabled:   h.store.IsTrustReportPublicEnabled(ctx),
		CustomerEnabled: h.store.IsTrustReportCustomerEnabled(ctx),
		Bytes:           meta.Bytes,
		SHA256:          meta.SHA256,
		UpdatedAt:       meta.UpdatedAt,
		Title:           meta.Title,
		Promo:           promoMeta,
	})
}

var pngMagicHeader = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// AdminPutPromo handles PUT /api/v1/admin/trust-report/promo.
func (h *TrustReportHandler) AdminPutPromo(c *gin.Context) {
	ps := h.promoStore()
	if ps == nil {
		response.InternalError(c, "Trust report storage is not configured")
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTrustReportPromoBodyBytes)
	var req trustReportPromoPutRequest
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			response.BadRequest(c, "Promotion bundle exceeds maximum size of 32 MiB")
			return
		}
		response.InvalidRequest(c)
		return
	}

	pdfBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.PDFBase64))
	if err != nil || len(pdfBytes) < 8 || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		response.BadRequest(c, "pdf_b64 must be a valid base64-encoded PDF document")
		return
	}
	if len(pdfBytes) > service.MaxTrustReportPromoAssetBytes {
		response.BadRequest(c, "Formal PDF exceeds maximum size of 12 MiB")
		return
	}

	longBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.LongImageBase64))
	if err != nil || len(longBytes) < 8 || !bytes.HasPrefix(longBytes, pngMagicHeader) {
		response.BadRequest(c, "long_image_b64 must be a valid base64-encoded PNG image")
		return
	}
	if len(longBytes) > service.MaxTrustReportPromoAssetBytes {
		response.BadRequest(c, "WeChat long image exceeds maximum size of 12 MiB")
		return
	}

	var tableBytes []byte
	if trimmedTable := strings.TrimSpace(req.TableImageBase64); trimmedTable != "" {
		var tErr error
		tableBytes, tErr = base64.StdEncoding.DecodeString(trimmedTable)
		if tErr != nil || len(tableBytes) < 8 || !bytes.HasPrefix(tableBytes, pngMagicHeader) {
			response.BadRequest(c, "table_image_b64 must be a valid base64-encoded PNG image")
			return
		}
		if len(tableBytes) > service.MaxTrustReportPromoAssetBytes {
			response.BadRequest(c, "WeChat table long image exceeds maximum size of 12 MiB")
			return
		}
	}

	momentsCopy := strings.TrimSpace(req.MomentsCopy)
	if momentsCopy == "" {
		response.BadRequest(c, "moments_copy must not be empty")
		return
	}
	if len(req.MomentsCards) == 0 || len(req.MomentsCards) > 9 {
		response.BadRequest(c, "moments_cards must contain between 1 and 9 PNG images")
		return
	}

	cleanCards := make([]service.TrustReportPromoCardPayload, 0, len(req.MomentsCards))
	cardMetas := make([]service.TrustReportPromoCardMeta, 0, len(req.MomentsCards))
	for i, card := range req.MomentsCards {
		cardB64 := strings.TrimSpace(card.PNGBase64)
		rawPNG, decErr := base64.StdEncoding.DecodeString(cardB64)
		if decErr != nil || len(rawPNG) < 8 || !bytes.HasPrefix(rawPNG, pngMagicHeader) {
			response.BadRequest(c, fmt.Sprintf("moments_cards[%d].png_b64 must be a valid base64-encoded PNG image", i))
			return
		}
		if len(rawPNG) > service.MaxTrustReportPromoAssetBytes {
			response.BadRequest(c, fmt.Sprintf("moments_cards[%d] exceeds maximum size of 12 MiB", i))
			return
		}
		fname := strings.TrimSpace(card.Filename)
		if fname == "" {
			fname = fmt.Sprintf("moments_%02d.png", i+1)
		}
		title := strings.TrimSpace(card.Title)
		if title == "" {
			title = fmt.Sprintf("Card %d", i+1)
		}
		cleanCards = append(cleanCards, service.TrustReportPromoCardPayload{
			Filename:  fname,
			Title:     title,
			PNGBase64: base64.StdEncoding.EncodeToString(rawPNG),
		})
		cardMetas = append(cardMetas, service.TrustReportPromoCardMeta{
			Filename: fname,
			Title:    title,
			Bytes:    len(rawPNG),
		})
	}

	meta, err := ps.SaveTrustReportPromo(c.Request.Context(), service.TrustReportPromoSaveInput{
		PDFFilename:        req.PDFFilename,
		PDFBytes:           pdfBytes,
		LongImageFilename:  req.LongImageFilename,
		LongImageBytes:     longBytes,
		TableImageFilename: req.TableImageFilename,
		TableImageBytes:    tableBytes,
		MomentsCopy:        momentsCopy,
		MomentsCards:       cleanCards,
		MomentsCardMetas:   cardMetas,
	})
	if err != nil {
		response.InternalError(c, "Failed to save promotion bundle")
		return
	}
	response.Success(c, meta)
}

func formatAttachmentDisposition(fallbackASCII, utf8Filename string) string {
	clean := strings.TrimSpace(utf8Filename)
	if clean == "" {
		clean = fallbackASCII
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, fallbackASCII, url.PathEscape(clean))
}

// AdminDownloadPromoPDF handles GET /api/v1/admin/trust-report/promo/pdf.
func (h *TrustReportHandler) AdminDownloadPromoPDF(c *gin.Context) {
	ps := h.promoStore()
	if ps == nil {
		response.NotFound(c, "Formal PDF report has not been uploaded yet")
		return
	}
	data, filename, err := ps.GetTrustReportPromoPDF(c.Request.Context())
	if err != nil {
		response.InternalError(c, "Failed to load formal PDF report")
		return
	}
	if len(data) == 0 {
		response.NotFound(c, "Formal PDF report has not been uploaded yet")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Header("Content-Disposition", formatAttachmentDisposition("tokenkey-formal-eval-report.pdf", filename))
	c.Data(http.StatusOK, "application/pdf", data)
}

// AdminDownloadPromoLongImage handles GET /api/v1/admin/trust-report/promo/long-image.
func (h *TrustReportHandler) AdminDownloadPromoLongImage(c *gin.Context) {
	ps := h.promoStore()
	if ps == nil {
		response.NotFound(c, "WeChat long image has not been uploaded yet")
		return
	}
	data, filename, err := ps.GetTrustReportPromoLongImage(c.Request.Context())
	if err != nil {
		response.InternalError(c, "Failed to load WeChat long image")
		return
	}
	if len(data) == 0 {
		response.NotFound(c, "WeChat long image has not been uploaded yet")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Header("Content-Disposition", formatAttachmentDisposition("tokenkey-wechat-eval-long.png", filename))
	c.Data(http.StatusOK, "image/png", data)
}

// AdminDownloadPromoTableImage handles GET /api/v1/admin/trust-report/promo/table-image.
func (h *TrustReportHandler) AdminDownloadPromoTableImage(c *gin.Context) {
	ps := h.promoStore()
	if ps == nil {
		response.NotFound(c, "WeChat table long image has not been uploaded yet")
		return
	}
	data, filename, err := ps.GetTrustReportPromoTableImage(c.Request.Context())
	if err != nil {
		response.InternalError(c, "Failed to load WeChat table long image")
		return
	}
	if len(data) == 0 {
		response.NotFound(c, "WeChat table long image has not been uploaded yet")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Header("Content-Disposition", formatAttachmentDisposition("tokenkey-wechat-eval-table.png", filename))
	c.Data(http.StatusOK, "image/png", data)
}

// AdminGetPromoMoments handles GET /api/v1/admin/trust-report/promo/moments.
func (h *TrustReportHandler) AdminGetPromoMoments(c *gin.Context) {
	ps := h.promoStore()
	if ps == nil {
		response.NotFound(c, "WeChat Moments promotion pack has not been uploaded yet")
		return
	}
	payload, err := ps.GetTrustReportPromoMoments(c.Request.Context())
	if err != nil {
		response.InternalError(c, "Failed to load WeChat Moments promotion pack")
		return
	}
	if payload == nil || len(payload.Cards) == 0 {
		response.NotFound(c, "WeChat Moments promotion pack has not been uploaded yet")
		return
	}
	response.Success(c, payload)
}

func validateTrustReportHTML(raw string) string {
	trimmed := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if trimmed == "" {
		return "Trust report HTML must not be empty"
	}
	if len(raw) > service.MaxTrustReportHTMLBytes {
		return "Trust report HTML exceeds maximum size of 2 MiB"
	}
	prefixLen := len(trimmed)
	if prefixLen > 16 {
		prefixLen = 16
	}
	prefix := strings.ToLower(trimmed[:prefixLen])
	if !strings.HasPrefix(prefix, "<!doctype html") && !strings.HasPrefix(prefix, "<html") {
		return "Trust report HTML must start with <!doctype html or <html"
	}
	return ""
}
