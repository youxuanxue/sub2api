package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type fakeTrustReportSettingRepo struct {
	data map[string]string
}

func newFakeTrustReportSettingRepo() *fakeTrustReportSettingRepo {
	return &fakeTrustReportSettingRepo{data: make(map[string]string)}
}

func (r *fakeTrustReportSettingRepo) Get(_ context.Context, key string) (*service.Setting, error) {
	v, ok := r.data[key]
	if !ok {
		return nil, service.ErrSettingNotFound
	}
	return &service.Setting{Key: key, Value: v}, nil
}

func (r *fakeTrustReportSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	v, ok := r.data[key]
	if !ok {
		return "", service.ErrSettingNotFound
	}
	return v, nil
}

func (r *fakeTrustReportSettingRepo) Set(_ context.Context, key, value string) error {
	r.data[key] = value
	return nil
}

func (r *fakeTrustReportSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.data[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *fakeTrustReportSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	for k, v := range settings {
		r.data[k] = v
	}
	return nil
}

func (r *fakeTrustReportSettingRepo) GetAll(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(r.data))
	for k, v := range r.data {
		out[k] = v
	}
	return out, nil
}

func (r *fakeTrustReportSettingRepo) Delete(_ context.Context, key string) error {
	delete(r.data, key)
	return nil
}

func newTestTrustReportRouter(repo *fakeTrustReportSettingRepo) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// Mount real global SecurityHeaders middleware to verify /trust cleanly overrides
	// X-Frame-Options: DENY and strict nonce CSP.
	r.Use(middleware2.SecurityHeaders(config.CSPConfig{Enabled: true}, nil))

	settingSvc := service.NewSettingService(repo, &config.Config{})
	h := NewTrustReportHandler(settingSvc)

	r.GET("/trust", h.ServePublic)
	r.GET("/trust/", h.ServePublic)
	r.HEAD("/trust", h.ServePublic)
	r.HEAD("/trust/", h.ServePublic)
	r.GET("/api/v1/admin/trust-report", h.AdminGet)
	r.PUT("/api/v1/admin/trust-report", h.AdminPut)
	r.PUT("/api/v1/admin/trust-report/promo", h.AdminPutPromo)
	r.GET("/api/v1/admin/trust-report/promo/pdf", h.AdminDownloadPromoPDF)
	r.GET("/api/v1/admin/trust-report/promo/long-image", h.AdminDownloadPromoLongImage)
	r.GET("/api/v1/admin/trust-report/promo/table-image", h.AdminDownloadPromoTableImage)
	r.GET("/api/v1/admin/trust-report/promo/moments", h.AdminGetPromoMoments)
	return r
}

type trustReportEnvelope struct {
	Code    int                      `json:"code"`
	Message string                   `json:"message"`
	Data    TrustReportAdminResponse `json:"data"`
}

func TestTrustReport_PublicEmptyReturns404HTML(t *testing.T) {
	repo := newFakeTrustReportSettingRepo()
	repo.data[service.SettingKeyTrustReportPublicEnabled] = "true"
	r := newTestTrustReportRouter(repo)

	for _, path := range []string{"/trust", "/trust/"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusNotFound, w.Code, "path=%s", path)
		require.Equal(t, "text/html; charset=utf-8", w.Header().Get("Content-Type"), "path=%s", path)
		require.Equal(t, "no-cache", w.Header().Get("Cache-Control"), "path=%s", path)
		require.Equal(t, "SAMEORIGIN", w.Header().Get("X-Frame-Options"), "path=%s", path)
		require.Equal(t, "frame-ancestors 'self'", w.Header().Get("Content-Security-Policy"), "path=%s", path)
		require.Contains(t, strings.ToLower(w.Body.String()), "<!doctype html>")
		require.Contains(t, strings.ToLower(w.Body.String()), "not yet published")

		wHead := httptest.NewRecorder()
		r.ServeHTTP(wHead, httptest.NewRequest(http.MethodHead, path, nil))
		require.Equal(t, http.StatusNotFound, wHead.Code, "HEAD path=%s", path)
		require.Equal(t, "text/html; charset=utf-8", wHead.Header().Get("Content-Type"), "HEAD path=%s", path)
		require.Equal(t, "no-cache", wHead.Header().Get("Cache-Control"), "HEAD path=%s", path)
		require.Empty(t, wHead.Body.String(), "HEAD body must be empty for path=%s", path)
	}
}

func TestTrustReport_AdminGetWhenEmpty(t *testing.T) {
	repo := newFakeTrustReportSettingRepo()
	r := newTestTrustReportRouter(repo)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report", nil)
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var env trustReportEnvelope
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &env))
	require.Equal(t, 0, env.Code)
	require.False(t, env.Data.Configured)
	require.False(t, env.Data.PublicEnabled)
	require.Zero(t, env.Data.Bytes)
	require.Empty(t, env.Data.SHA256)
	require.Empty(t, env.Data.UpdatedAt)
	require.Empty(t, env.Data.Title)
	require.Empty(t, env.Data.HTML)
}

func TestTrustReport_AdminPutValidation(t *testing.T) {
	repo := newFakeTrustReportSettingRepo()
	r := newTestTrustReportRouter(repo)

	oversizedHTML := "<!doctype html><html><body>" + strings.Repeat("a", service.MaxTrustReportHTMLBytes) + "</body></html>"

	tests := []struct {
		name string
		body string
	}{
		{
			name: "invalid JSON",
			body: `{not-json`,
		},
		{
			name: "empty html",
			body: `{"html":"","title":"Empty"}`,
		},
		{
			name: "whitespace html",
			body: `{"html":"   \n\t  ","title":"Whitespace"}`,
		},
		{
			name: "plain text non-html",
			body: `{"html":"hello world","title":"Text"}`,
		},
		{
			name: "html fragment without doctype or html root",
			body: `{"html":"<div>fragment</div>","title":"Fragment"}`,
		},
		{
			name: "exceeds 2MiB limit",
			body: mustMarshalJSON(t, map[string]string{
				"html":  oversizedHTML,
				"title": "Too Big",
			}),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/trust-report", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())
		})
	}
}

func TestTrustReport_PublishServeAndAdminGet(t *testing.T) {
	repo := newFakeTrustReportSettingRepo()
	r := newTestTrustReportRouter(repo)

	sampleHTML := "<!DOCTYPE html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><style>body{color:#111}</style></head><body><h1>TokenKey Trust Report</h1><script>window.__ok=true;</script></body></html>"
	sum := sha256.Sum256([]byte(sampleHTML))
	expectedSHA := hex.EncodeToString(sum[:])

	putBody := mustMarshalJSON(t, map[string]string{
		"html":  sampleHTML,
		"title": "  TokenKey Q4 Trust & Eval Report  ",
	})
	wPut := httptest.NewRecorder()
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/admin/trust-report", bytes.NewBufferString(putBody))
	reqPut.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wPut, reqPut)

	require.Equal(t, http.StatusOK, wPut.Code, wPut.Body.String())
	var putEnv trustReportEnvelope
	require.NoError(t, json.Unmarshal(wPut.Body.Bytes(), &putEnv))
	require.Equal(t, 0, putEnv.Code)
	require.True(t, putEnv.Data.Configured)
	require.False(t, putEnv.Data.PublicEnabled, "default trust_report_public_enabled is false")
	require.False(t, putEnv.Data.CustomerEnabled, "default trust_report_customer_enabled is false")
	require.Equal(t, len(sampleHTML), putEnv.Data.Bytes)
	require.Equal(t, expectedSHA, putEnv.Data.SHA256)
	require.Equal(t, "TokenKey Q4 Trust & Eval Report", putEnv.Data.Title)
	_, err := time.Parse(time.RFC3339, putEnv.Data.UpdatedAt)
	require.NoError(t, err, "updated_at must be valid RFC3339")

	// Verify setting keys persisted cleanly.
	require.Equal(t, sampleHTML, repo.data[service.SettingKeyTKTrustReportHTML])
	require.NotEmpty(t, repo.data[service.SettingKeyTKTrustReportMeta])

	// While trust_report_public_enabled is unset/false, GET & HEAD /trust MUST return 404
	// even though HTML is persisted, while AdminGet still returns metadata + HTML preview.
	for _, path := range []string{"/trust", "/trust/"} {
		wHidden := httptest.NewRecorder()
		r.ServeHTTP(wHidden, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, wHidden.Code, "hidden GET path=%s", path)
		require.Equal(t, "no-cache", wHidden.Header().Get("Cache-Control"), "hidden GET path=%s", path)
		require.Contains(t, strings.ToLower(wHidden.Body.String()), "not yet published")

		wHiddenHead := httptest.NewRecorder()
		r.ServeHTTP(wHiddenHead, httptest.NewRequest(http.MethodHead, path, nil))
		require.Equal(t, http.StatusNotFound, wHiddenHead.Code, "hidden HEAD path=%s", path)
		require.Equal(t, "no-cache", wHiddenHead.Header().Get("Cache-Control"), "hidden HEAD path=%s", path)
		require.Empty(t, wHiddenHead.Body.String(), "hidden HEAD body must be empty")
	}

	// AdminGet with include_html=1 still returns the HTML preview while hidden from public.
	wAdminHidden := httptest.NewRecorder()
	r.ServeHTTP(wAdminHidden, httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report?include_html=1", nil))
	require.Equal(t, http.StatusOK, wAdminHidden.Code)
	var adminHiddenEnv trustReportEnvelope
	require.NoError(t, json.Unmarshal(wAdminHidden.Body.Bytes(), &adminHiddenEnv))
	require.True(t, adminHiddenEnv.Data.Configured)
	require.False(t, adminHiddenEnv.Data.PublicEnabled)
	require.Equal(t, sampleHTML, adminHiddenEnv.Data.HTML)

	// Flip trust_report_public_enabled and trust_report_customer_enabled ON.
	repo.data[service.SettingKeyTrustReportPublicEnabled] = "true"
	repo.data[service.SettingKeyTrustReportCustomerEnabled] = "true"

	// Verify GET/HEAD /trust and /trust/ now return 200 OK + required framing/caching headers.
	for _, path := range []string{"/trust", "/trust/"} {
		wPub := httptest.NewRecorder()
		reqPub := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(wPub, reqPub)

		require.Equal(t, http.StatusOK, wPub.Code, "path=%s", path)
		require.Equal(t, sampleHTML, wPub.Body.String(), "path=%s", path)
		require.Equal(t, "text/html; charset=utf-8", wPub.Header().Get("Content-Type"), "path=%s", path)
		require.Equal(t, "public, max-age=60", wPub.Header().Get("Cache-Control"), "path=%s", path)
		require.Equal(t, "SAMEORIGIN", wPub.Header().Get("X-Frame-Options"), "path=%s", path)
		require.Equal(t, "frame-ancestors 'self'", wPub.Header().Get("Content-Security-Policy"), "path=%s", path)

		wHead := httptest.NewRecorder()
		r.ServeHTTP(wHead, httptest.NewRequest(http.MethodHead, path, nil))
		require.Equal(t, http.StatusOK, wHead.Code, "HEAD path=%s", path)
		require.Empty(t, wHead.Body.String(), "HEAD body must be empty for path=%s", path)
		require.Equal(t, "text/html; charset=utf-8", wHead.Header().Get("Content-Type"), "HEAD path=%s", path)
		require.Equal(t, "public, max-age=60", wHead.Header().Get("Cache-Control"), "HEAD path=%s", path)
		require.Equal(t, "SAMEORIGIN", wHead.Header().Get("X-Frame-Options"), "HEAD path=%s", path)
		require.Equal(t, "frame-ancestors 'self'", wHead.Header().Get("Content-Security-Policy"), "HEAD path=%s", path)
	}

	// Verify GET /api/v1/admin/trust-report omits html by default and reflects public_enabled=true.
	wGet := httptest.NewRecorder()
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report", nil)
	r.ServeHTTP(wGet, reqGet)

	require.Equal(t, http.StatusOK, wGet.Code)
	require.NotContains(t, wGet.Body.String(), `"html"`)
	var getEnv trustReportEnvelope
	require.NoError(t, json.Unmarshal(wGet.Body.Bytes(), &getEnv))
	require.True(t, getEnv.Data.Configured)
	require.True(t, getEnv.Data.PublicEnabled)
	require.True(t, getEnv.Data.CustomerEnabled)
	require.Equal(t, len(sampleHTML), getEnv.Data.Bytes)
	require.Equal(t, expectedSHA, getEnv.Data.SHA256)
	require.Equal(t, putEnv.Data.UpdatedAt, getEnv.Data.UpdatedAt)
	require.Equal(t, "TokenKey Q4 Trust & Eval Report", getEnv.Data.Title)
	require.Empty(t, getEnv.Data.HTML)

	// Verify GET /api/v1/admin/trust-report?include_html=1 includes raw HTML.
	wGetHTML := httptest.NewRecorder()
	reqGetHTML := httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report?include_html=1", nil)
	r.ServeHTTP(wGetHTML, reqGetHTML)

	require.Equal(t, http.StatusOK, wGetHTML.Code)
	var getHTMLEnv trustReportEnvelope
	require.NoError(t, json.Unmarshal(wGetHTML.Body.Bytes(), &getHTMLEnv))
	require.True(t, getHTMLEnv.Data.Configured)
	require.Equal(t, sampleHTML, getHTMLEnv.Data.HTML)
}

func TestTrustReport_AcceptsHTMLRootTagCaseInsensitive(t *testing.T) {
	repo := newFakeTrustReportSettingRepo()
	repo.data[service.SettingKeyTrustReportPublicEnabled] = "true"
	r := newTestTrustReportRouter(repo)

	rawHTML := "  \n<HTML lang=\"zh-CN\"><head><title>Eval</title></head><body>ok</body></HTML>"
	putBody := mustMarshalJSON(t, map[string]string{
		"html":  rawHTML,
		"title": "Root Tag Variant",
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/trust-report", strings.NewReader(putBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	wPub := httptest.NewRecorder()
	r.ServeHTTP(wPub, httptest.NewRequest(http.MethodGet, "/trust", nil))
	require.Equal(t, http.StatusOK, wPub.Code)
	require.Equal(t, rawHTML, wPub.Body.String())
}

func TestTrustReport_PromoBundleUploadAndDownload(t *testing.T) {
	repo := newFakeTrustReportSettingRepo()
	r := newTestTrustReportRouter(repo)

	// Before upload, promo endpoints return 404.
	for _, p := range []string{
		"/api/v1/admin/trust-report/promo/pdf",
		"/api/v1/admin/trust-report/promo/long-image",
		"/api/v1/admin/trust-report/promo/table-image",
		"/api/v1/admin/trust-report/promo/moments",
	} {
		w404 := httptest.NewRecorder()
		r.ServeHTTP(w404, httptest.NewRequest(http.MethodGet, p, nil))
		require.Equal(t, http.StatusNotFound, w404.Code, "path=%s", p)
	}

	// Reject non-PDF / non-PNG input.
	wBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPut, "/api/v1/admin/trust-report/promo", strings.NewReader(`{"pdf_b64":"aGVsbG8="}`))
	reqBad.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wBad, reqBad)
	require.Equal(t, http.StatusBadRequest, wBad.Code)

	fakePDF := []byte("%PDF-1.4\n1 0 obj<<>>endobj\n%%EOF\n")
	fakePNG := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("IHDR-demo-image")...)
	fakeTablePNG := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("IHDR-pure-table-image")...)
	fakeCard := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("IHDR-moments-card-1")...)

	promoBody := mustMarshalJSON(t, map[string]any{
		"pdf_filename":         "TokenKey-正式评测报告.pdf",
		"pdf_b64":              base64.StdEncoding.EncodeToString(fakePDF),
		"long_image_filename":  "TokenKey-微信长图.png",
		"long_image_b64":       base64.StdEncoding.EncodeToString(fakePNG),
		"table_image_filename": "TokenKey-纯能力大表长图.png",
		"table_image_b64":      base64.StdEncoding.EncodeToString(fakeTablePNG),
		"moments_copy":         "把评测标尺拉长到全球最高 83 分，真实代差一目了然。",
		"moments_cards": []map[string]string{
			{
				"filename": "moments_01_leaderboard.png",
				"title":    "图1 · 全球总榜",
				"png_b64":  base64.StdEncoding.EncodeToString(fakeCard),
			},
		},
	})
	wPut := httptest.NewRecorder()
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/admin/trust-report/promo", strings.NewReader(promoBody))
	reqPut.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wPut, reqPut)
	require.Equal(t, http.StatusOK, wPut.Code, wPut.Body.String())

	// AdminGet now exposes promo metadata without heavy binary blobs.
	wAdmin := httptest.NewRecorder()
	r.ServeHTTP(wAdmin, httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report", nil))
	require.Equal(t, http.StatusOK, wAdmin.Code)
	var env trustReportEnvelope
	require.NoError(t, json.Unmarshal(wAdmin.Body.Bytes(), &env))
	require.NotNil(t, env.Data.Promo)
	require.Equal(t, len(fakePDF), env.Data.Promo.PDFBytes)
	require.Equal(t, len(fakePNG), env.Data.Promo.LongImageBytes)
	require.Equal(t, len(fakeTablePNG), env.Data.Promo.TableImageBytes)
	require.Len(t, env.Data.Promo.MomentsCards, 1)

	// Download PDF binary.
	wPDF := httptest.NewRecorder()
	r.ServeHTTP(wPDF, httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report/promo/pdf", nil))
	require.Equal(t, http.StatusOK, wPDF.Code)
	require.Equal(t, "application/pdf", wPDF.Header().Get("Content-Type"))
	require.Contains(t, wPDF.Header().Get("Content-Disposition"), "attachment; filename=\"tokenkey-formal-eval-report.pdf\"")
	require.Equal(t, fakePDF, wPDF.Body.Bytes())

	// Download WeChat long PNG binary.
	wPNG := httptest.NewRecorder()
	r.ServeHTTP(wPNG, httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report/promo/long-image", nil))
	require.Equal(t, http.StatusOK, wPNG.Code)
	require.Equal(t, "image/png", wPNG.Header().Get("Content-Type"))
	require.Equal(t, fakePNG, wPNG.Body.Bytes())

	// Download WeChat pure leaderboard table PNG binary.
	wTbl := httptest.NewRecorder()
	r.ServeHTTP(wTbl, httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report/promo/table-image", nil))
	require.Equal(t, http.StatusOK, wTbl.Code)
	require.Equal(t, "image/png", wTbl.Header().Get("Content-Type"))
	require.Contains(t, wTbl.Header().Get("Content-Disposition"), "attachment; filename=\"tokenkey-wechat-eval-table.png\"")
	require.Equal(t, fakeTablePNG, wTbl.Body.Bytes())

	// Fetch Moments copy + 3:4 PNG cards JSON.
	wMom := httptest.NewRecorder()
	r.ServeHTTP(wMom, httptest.NewRequest(http.MethodGet, "/api/v1/admin/trust-report/promo/moments", nil))
	require.Equal(t, http.StatusOK, wMom.Code)
	var momEnv struct {
		Code int                                    `json:"code"`
		Data service.TrustReportPromoMomentsPayload `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wMom.Body.Bytes(), &momEnv))
	require.Equal(t, 0, momEnv.Code)
	require.Contains(t, momEnv.Data.CopyText, "83 分")
	require.Len(t, momEnv.Data.Cards, 1)
	require.Equal(t, "moments_01_leaderboard.png", momEnv.Data.Cards[0].Filename)
}

func mustMarshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}
