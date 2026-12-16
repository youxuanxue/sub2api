//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type memModelLaunchSettingRepo struct {
	mu   sync.Mutex
	data map[string]string
}

func newMemModelLaunchSettingRepo() *memModelLaunchSettingRepo {
	return &memModelLaunchSettingRepo{data: make(map[string]string)}
}

func (m *memModelLaunchSettingRepo) Get(_ context.Context, key string) (*service.Setting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[key]
	if !ok {
		return nil, service.ErrSettingNotFound
	}
	return &service.Setting{Key: key, Value: v}, nil
}

func (m *memModelLaunchSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[key]
	if !ok {
		return "", service.ErrSettingNotFound
	}
	return v, nil
}

func (m *memModelLaunchSettingRepo) Set(_ context.Context, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = value
	return nil
}

func (m *memModelLaunchSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := m.data[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (m *memModelLaunchSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range settings {
		m.data[k] = v
	}
	return nil
}

func (m *memModelLaunchSettingRepo) GetAll(_ context.Context) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]string, len(m.data))
	for k, v := range m.data {
		out[k] = v
	}
	return out, nil
}

func (m *memModelLaunchSettingRepo) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

type stubModelLaunchUserLister struct {
	users []service.User
}

func (s *stubModelLaunchUserLister) ListUsers(_ context.Context, page, _ int, _ service.UserListFilters, _, _ string) ([]service.User, int64, error) {
	if page > 1 {
		return nil, int64(len(s.users)), nil
	}
	return s.users, int64(len(s.users)), nil
}

type sentModelLaunchEmail struct {
	To      string
	Subject string
	Body    string
}

type stubModelLaunchEmailSender struct {
	mu   sync.Mutex
	sent []sentModelLaunchEmail
}

func (s *stubModelLaunchEmailSender) SendEmail(_ context.Context, to, subject, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, sentModelLaunchEmail{To: to, Subject: subject, Body: body})
	return nil
}

func (s *stubModelLaunchEmailSender) GetSMTPConfig(_ context.Context) (*service.SMTPConfig, error) {
	return &service.SMTPConfig{Host: "smtp.gmail.com", Port: 465, FromName: "TokenKey"}, nil
}

type stubModelLaunchAnnouncementCreator struct {
	created []*service.CreateAnnouncementInput
}

func (s *stubModelLaunchAnnouncementCreator) Create(_ context.Context, input *service.CreateAnnouncementInput) (*service.Announcement, error) {
	s.created = append(s.created, input)
	return &service.Announcement{ID: 88, Title: input.Title}, nil
}

func TestModelLaunchEmailHandlerEndToEndAndScopedKeyBlock(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := newMemModelLaunchSettingRepo()
	settingSvc := service.NewSettingService(repo, &config.Config{})
	notifSvc := service.NewNotificationEmailService(repo, nil)
	sender := &stubModelLaunchEmailSender{}
	annCreator := &stubModelLaunchAnnouncementCreator{}
	users := &stubModelLaunchUserLister{
		users: []service.User{
			{ID: 1, Email: "admin@tokenkey.dev", Role: service.RoleAdmin, Status: service.StatusActive},
			{ID: 2, Email: "corp@tk.com", Role: service.RoleUser, Status: service.StatusActive},
			{ID: 3, Email: "alice@gmail.com", Username: "Alice", Role: service.RoleUser, Status: service.StatusActive, TotalRecharged: 100, TrustReportEnabled: true},
			{ID: 4, Email: "bob@163.com", Username: "Bob", Role: service.RoleUser, Status: service.StatusActive, TotalRecharged: 10},
		},
	}

	h := NewModelLaunchEmailHandler(settingSvc, sender, notifSvc, users, annCreator)
	h.paceInterval = 0

	r := gin.New()
	g := r.Group("/api/v1/admin/model-launch-emails")
	g.GET("/state", h.GetState)
	g.POST("/drafts", h.SaveDraft)
	g.POST("/recipients-preview", h.PreviewRecipients)
	g.POST("/send-test", h.SendTest)
	g.POST("/send", h.SendBroadcast)

	// 1. Restricted scoped admin key must be denied (403)
	reqScoped := httptest.NewRequest(http.MethodGet, "/api/v1/admin/model-launch-emails/state", nil)
	reqScoped = reqScoped.WithContext(adminaccess.WithPrincipal(reqScoped.Context(), &adminaccess.Principal{
		Policy: adminaccess.Policy{GlobalPermissions: []string{"announcements.read"}},
	}))
	wScoped := httptest.NewRecorder()
	r.ServeHTTP(wScoped, reqScoped)
	require.Equal(t, http.StatusForbidden, wScoped.Code)

	// 2. Full admin GET /state returns all 5 skins and 3 built-in drafts
	wState := httptest.NewRecorder()
	r.ServeHTTP(wState, httptest.NewRequest(http.MethodGet, "/api/v1/admin/model-launch-emails/state", nil))
	require.Equal(t, http.StatusOK, wState.Code)
	require.Contains(t, wState.Body.String(), "preset-minimax-m4")
	require.Contains(t, wState.Body.String(), "preset-gpt-6-3-astra")
	require.Contains(t, wState.Body.String(), `"smtp_configured":true`)

	// 3. Dry-run recipients preview masks PII and strips @tk.com + admin
	wRec := httptest.NewRecorder()
	r.ServeHTTP(wRec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/model-launch-emails/recipients-preview", bytes.NewBufferString(`{"audience":"all_customers"}`)))
	require.Equal(t, http.StatusOK, wRec.Code)
	require.Contains(t, wRec.Body.String(), `"eligible_count":2`)
	require.Contains(t, wRec.Body.String(), `"filtered_placeholder_count":1`)
	require.NotContains(t, wRec.Body.String(), "alice@gmail.com") // masked only!

	// 4. Send test email sends ONLY to test_email with [TEST] prefix
	draft := service.BuiltInModelLaunchEmailDrafts()[0]
	testPayload, _ := json.Marshal(map[string]any{
		"test_email": "founder@gmail.com",
		"draft":      draft,
	})
	wTest := httptest.NewRecorder()
	r.ServeHTTP(wTest, httptest.NewRequest(http.MethodPost, "/api/v1/admin/model-launch-emails/send-test", bytes.NewReader(testPayload)))
	require.Equal(t, http.StatusOK, wTest.Code)
	require.Len(t, sender.sent, 1)
	require.Equal(t, "founder@gmail.com", sender.sent[0].To)
	require.Contains(t, sender.sent[0].Subject, "[TEST]")

	// 5. Broadcast without confirm=true is rejected
	badSend, _ := json.Marshal(map[string]any{
		"confirm": false,
		"draft":   draft,
	})
	wNoConfirm := httptest.NewRecorder()
	r.ServeHTTP(wNoConfirm, httptest.NewRequest(http.MethodPost, "/api/v1/admin/model-launch-emails/send", bytes.NewReader(badSend)))
	require.Equal(t, http.StatusBadRequest, wNoConfirm.Code)

	// 6. Broadcast without explicit campaign_id derives deterministic daily campaign_id,
	// sends to 2 real customers, creates announcement, and deduplicates repeat UI retries
	goodSend, _ := json.Marshal(map[string]any{
		"confirm":           true,
		"sync_announcement": true,
		"filter":            map[string]any{"audience": "all_customers"},
		"draft":             draft,
	})
	wSend := httptest.NewRecorder()
	r.ServeHTTP(wSend, httptest.NewRequest(http.MethodPost, "/api/v1/admin/model-launch-emails/send", bytes.NewReader(goodSend)))
	require.Equal(t, http.StatusOK, wSend.Code)
	h.WaitForIdle()

	require.Len(t, annCreator.created, 1)
	require.Len(t, sender.sent, 3) // 1 test + 2 real customers

	// Repeat without campaign_id must derive the identical deterministic campaign_id and skip already-delivered recipients
	wRepeat := httptest.NewRecorder()
	repeatPayload, _ := json.Marshal(map[string]any{
		"confirm":           true,
		"sync_announcement": false,
		"filter":            map[string]any{"audience": "all_customers"},
		"draft":             draft,
	})
	r.ServeHTTP(wRepeat, httptest.NewRequest(http.MethodPost, "/api/v1/admin/model-launch-emails/send", bytes.NewReader(repeatPayload)))
	require.Equal(t, http.StatusOK, wRepeat.Code)
	h.WaitForIdle()
	require.Len(t, sender.sent, 3) // Still 3 — zero duplicate emails!
}
