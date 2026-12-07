package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsCrawler(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ua   string
		want bool
	}{
		{name: "empty", ua: "", want: false},
		{name: "browser", ua: "Mozilla/5.0 Chrome/120", want: false},
		{name: "googlebot", ua: "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", want: true},
		{name: "telegram", ua: "TelegramBot (like TwitterBot)", want: true},
		{name: "slack", ua: "Slackbot-LinkExpanding 1.0 (+https://api.slack.com/robots)", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, isCrawler(tt.ua))
		})
	}
}

func TestPrerenderMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name       string
		path       string
		ua         string
		wantStatus int
		wantHeader string
		wantBody   string
	}{
		{
			name:       "normal user falls through",
			path:       "/home",
			ua:         "Mozilla/5.0",
			wantStatus: http.StatusOK,
		},
		{
			name:       "googlebot home prerender",
			path:       "/home",
			ua:         "Googlebot",
			wantStatus: http.StatusOK,
			wantHeader: "1",
			wantBody:   "TokenKey - AI API Gateway",
		},
		{
			name:       "googlebot pricing prerender",
			path:       "/pricing",
			ua:         "Googlebot",
			wantStatus: http.StatusOK,
			wantHeader: "1",
			wantBody:   "TokenKey 定价",
		},
		{
			name:       "googlebot quickstart prerender",
			path:       "/quickstart",
			ua:         "TelegramBot",
			wantStatus: http.StatusOK,
			wantHeader: "1",
			wantBody:   "Quick Start",
		},
		{
			name:       "googlebot models prerender",
			path:       "/models",
			ua:         "Googlebot",
			wantStatus: http.StatusOK,
			wantHeader: "1",
			wantBody:   "Model Marketplace",
		},
		{
			name:       "crawler unknown route falls through",
			path:       "/dashboard",
			ua:         "Googlebot",
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			router.Use(PrerenderMiddleware())
			router.GET("/*path", func(c *gin.Context) {
				c.String(http.StatusOK, "spa")
			})

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Host = "tokenkey.dev"
			if tt.ua != "" {
				req.Header.Set("User-Agent", tt.ua)
			}
			router.ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantHeader != "" {
				assert.Equal(t, tt.wantHeader, w.Header().Get("X-Prerender"))
			} else {
				assert.Empty(t, w.Header().Get("X-Prerender"))
			}
			if tt.wantBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantBody)
			} else {
				assert.Equal(t, "spa", w.Body.String())
			}
		})
	}
}

func TestPrerenderMiddlewareRootPath(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	router.Use(PrerenderMiddleware())
	router.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, "spa")
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "tokenkey.dev"
	req.Header.Set("User-Agent", "Googlebot")
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "1", w.Header().Get("X-Prerender"))
	assert.Contains(t, w.Body.String(), "TokenKey - AI API Gateway")
	assert.Contains(t, w.Body.String(), `href="https://tokenkey.dev/"`)
}

func TestPrerenderMiddlewareChinaExportHomepage(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, path := range []string{"/", "/home"} {
		t.Run(path, func(t *testing.T) {
			router := gin.New()
			router.Use(PrerenderMiddleware())
			router.GET("/*path", func(c *gin.Context) {
				c.String(http.StatusOK, "spa")
			})

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Host = "callmodel.io:443"
			req.Header.Set("User-Agent", "Googlebot")
			router.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, "1", w.Header().Get("X-Prerender"))
			assert.Contains(t, w.Body.String(), "China's leading AI models. One API.")
			assert.Contains(t, w.Body.String(), `href="https://callmodel.io/"`)
			assert.Contains(t, w.Body.String(), "Start with a free trial. No credit card required.")
			assert.NotContains(t, w.Body.String(), "$1")
			assert.NotContains(t, w.Body.String(), "1M DeepSeek tokens")

			structuredData := regexp.MustCompile(`<script type="application/ld\+json">([^<]+)</script>`).FindStringSubmatch(w.Body.String())
			require.Len(t, structuredData, 2)
			var website map[string]any
			require.NoError(t, json.Unmarshal([]byte(structuredData[1]), &website))
			assert.Equal(t, "https://schema.org", website["@context"])
			assert.Equal(t, "WebSite", website["@type"])
			assert.Equal(t, "CallModel", website["name"])
			assert.Equal(t, "https://callmodel.io/", website["url"])
		})
	}
}

func TestChinaExportHomepageHostIsExact(t *testing.T) {
	t.Parallel()

	assert.True(t, isChinaExportHomepageHost("CALLMODEL.IO.:443"))
	assert.True(t, isChinaExportHomepageHost("app.callmodel.io"))
	assert.True(t, isChinaExportHomepageHost("APP.CALLMODEL.IO.:443"))
	assert.False(t, isChinaExportHomepageHost("callmodel.io.example.com"))
	assert.False(t, isChinaExportHomepageHost("global.tokenkey.dev"))
	assert.False(t, isChinaExportHomepageHost("tokenkey.dev"))
}

func TestPrerenderMiddlewareCallModelProductPagesKeepFacadeBrand(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		path      string
		wantTitle string
		wantCanon string
	}{
		{path: "/pricing", wantTitle: "CallModel 定价 - AI API Pricing", wantCanon: "https://callmodel.io/pricing"},
		{path: "/quickstart", wantTitle: "Quick Start - CallModel AI API Gateway", wantCanon: "https://callmodel.io/quickstart"},
		{path: "/models", wantTitle: "Model Marketplace - CallModel AI API Gateway", wantCanon: "https://callmodel.io/models"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			router := gin.New()
			router.Use(PrerenderMiddleware())
			router.GET("/*path", func(c *gin.Context) {
				c.String(http.StatusOK, "spa")
			})

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Host = "callmodel.io"
			req.Header.Set("User-Agent", "Googlebot")
			router.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			assert.Contains(t, body, tc.wantTitle)
			assert.Contains(t, body, `href="`+tc.wantCanon+`"`)
			assert.Contains(t, body, `content="`+tc.wantCanon+`"`)
			assert.NotContains(t, body, "TokenKey")
			assert.NotContains(t, body, "https://tokenkey.dev/")
		})
	}
}
