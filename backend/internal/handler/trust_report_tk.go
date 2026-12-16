package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const (
	// maxTrustReportRequestBodyBytes allows JSON escaping overhead on top of the 2 MiB HTML limit.
	maxTrustReportRequestBodyBytes = 8 * 1024 * 1024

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
	Configured      bool   `json:"configured"`
	PublicEnabled   bool   `json:"public_enabled"`
	CustomerEnabled bool   `json:"customer_enabled"`
	Bytes           int    `json:"bytes"`
	SHA256          string `json:"sha256"`
	UpdatedAt       string `json:"updated_at"`
	Title           string `json:"title"`
	HTML            string `json:"html,omitempty"`
}

type trustReportPutRequest struct {
	HTML  string `json:"html"`
	Title string `json:"title"`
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

// AdminGet handles GET /api/v1/admin/trust-report.
func (h *TrustReportHandler) AdminGet(c *gin.Context) {
	if h == nil || h.store == nil {
		response.Success(c, TrustReportAdminResponse{Configured: false, PublicEnabled: false})
		return
	}

	ctx := c.Request.Context()
	publicEnabled := h.store.IsTrustReportPublicEnabled(ctx)
	customerEnabled := h.store.IsTrustReportCustomerEnabled(ctx)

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

	response.Success(c, TrustReportAdminResponse{
		Configured:      true,
		PublicEnabled:   h.store.IsTrustReportPublicEnabled(ctx),
		CustomerEnabled: h.store.IsTrustReportCustomerEnabled(ctx),
		Bytes:           meta.Bytes,
		SHA256:          meta.SHA256,
		UpdatedAt:       meta.UpdatedAt,
		Title:           meta.Title,
	})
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
