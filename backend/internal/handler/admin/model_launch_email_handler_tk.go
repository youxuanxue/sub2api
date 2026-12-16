package admin

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type modelLaunchUserLister interface {
	ListUsers(ctx context.Context, page, pageSize int, filters service.UserListFilters, sortBy, sortOrder string) ([]service.User, int64, error)
}

type modelLaunchEmailSender interface {
	SendEmail(ctx context.Context, to, subject, body string) error
	GetSMTPConfig(ctx context.Context) (*service.SMTPConfig, error)
}

type modelLaunchAnnouncementCreator interface {
	Create(ctx context.Context, input *service.CreateAnnouncementInput) (*service.Announcement, error)
}

// ModelLaunchEmailHandler powers the Admin Model Launch Email Studio:
// 5-skin visual templates, pre-seeded MiniMax-M4 & GPT-6.3-Astra drafts,
// 4-layer anti-bounce recipient preview, self-test send, and paced broadcast
// with optional synced in-app bell announcement.
type ModelLaunchEmailHandler struct {
	settingService           *service.SettingService
	emailSender              modelLaunchEmailSender
	notificationEmailService *service.NotificationEmailService
	userLister               modelLaunchUserLister
	announcementCreator      modelLaunchAnnouncementCreator
	mxLookup                 func(ctx context.Context, domain string) (bool, error)
	paceInterval             time.Duration

	broadcastMu sync.Mutex
	inFlight    bool
	wg          sync.WaitGroup
}

func NewModelLaunchEmailHandler(
	settingService *service.SettingService,
	emailSender modelLaunchEmailSender,
	notificationEmailService *service.NotificationEmailService,
	userLister modelLaunchUserLister,
	announcementCreator modelLaunchAnnouncementCreator,
) *ModelLaunchEmailHandler {
	return &ModelLaunchEmailHandler{
		settingService:           settingService,
		emailSender:              emailSender,
		notificationEmailService: notificationEmailService,
		userLister:               userLister,
		announcementCreator:      announcementCreator,
		paceInterval:             1100 * time.Millisecond,
	}
}

// NewModelLaunchEmailHandlerFromAdminHandlers constructs the companion handler
// from existing admin handlers without modifying Wire provider signatures.
func NewModelLaunchEmailHandlerFromAdminHandlers(
	settingHandler *SettingHandler,
	userHandler *UserHandler,
	announcementHandler *AnnouncementHandler,
	fallbackSettingService *service.SettingService,
) *ModelLaunchEmailHandler {
	var (
		settingSvc *service.SettingService
		emailSvc   modelLaunchEmailSender
		notifSvc   *service.NotificationEmailService
		userList   modelLaunchUserLister
		annCreator modelLaunchAnnouncementCreator
	)
	if settingHandler != nil {
		settingSvc = settingHandler.settingService
		if settingHandler.emailService != nil {
			emailSvc = settingHandler.emailService
		}
		notifSvc = settingHandler.notificationEmailService
	}
	if settingSvc == nil {
		settingSvc = fallbackSettingService
	}
	if userHandler != nil && userHandler.adminService != nil {
		userList = userHandler.adminService
	}
	if announcementHandler != nil && announcementHandler.announcementService != nil {
		annCreator = announcementHandler.announcementService
	}
	return NewModelLaunchEmailHandler(settingSvc, emailSvc, notifSvc, userList, annCreator)
}

// WaitForIdle waits for any background paced broadcast goroutines to complete (used in unit tests).
func (h *ModelLaunchEmailHandler) WaitForIdle() {
	if h != nil {
		h.wg.Wait()
	}
}

func ensureFullAdminForModelLaunch(c *gin.Context) bool {
	if p := adminaccess.FromContext(c.Request.Context()); p != nil && !p.Policy.FullAccess {
		response.Forbidden(c, "Full admin session required for model launch email operations")
		return false
	}
	return true
}

func requestOriginFromContext(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	if origin := strings.TrimSpace(c.GetHeader("Origin")); origin != "" {
		return origin
	}
	scheme := "https"
	if proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); proto != "" {
		scheme = strings.ToLower(strings.Split(proto, ",")[0])
	} else if c.Request.TLS == nil && strings.HasPrefix(c.Request.Host, "localhost") {
		scheme = "http"
	}
	if host := strings.TrimSpace(c.Request.Host); host != "" {
		return scheme + "://" + host
	}
	return ""
}

func (h *ModelLaunchEmailHandler) resolveSiteAndOrigin(ctx context.Context, c *gin.Context) (siteName, origin string) {
	siteName = "TokenKey"
	if h != nil && h.settingService != nil {
		siteName, origin = h.settingService.ResolveModelLaunchSiteInfo(ctx)
	}
	if origin == "" {
		origin = requestOriginFromContext(c)
	}
	return siteName, origin
}

// GetState handles GET /api/v1/admin/model-launch-emails/state
func (h *ModelLaunchEmailHandler) GetState(c *gin.Context) {
	if !ensureFullAdminForModelLaunch(c) {
		return
	}
	ctx := c.Request.Context()
	drafts := service.BuiltInModelLaunchEmailDrafts()
	campaigns := []service.ModelLaunchCampaignRecord{}
	if h != nil && h.settingService != nil {
		if loaded, err := h.settingService.GetModelLaunchEmailDrafts(ctx); err == nil {
			drafts = loaded
		}
		if loadedCamp, err := h.settingService.GetModelLaunchCampaigns(ctx); err == nil {
			campaigns = loadedCamp
		}
	}
	smtpConfigured := false
	smtpFromName := ""
	if h != nil && h.emailSender != nil {
		if cfg, err := h.emailSender.GetSMTPConfig(ctx); err == nil && cfg != nil && strings.TrimSpace(cfg.Host) != "" {
			smtpConfigured = true
			smtpFromName = strings.TrimSpace(cfg.FromName)
		}
	}
	siteName, _ := h.resolveSiteAndOrigin(ctx, c)
	response.Success(c, gin.H{
		"skins":           service.ListModelLaunchEmailSkins(),
		"drafts":          drafts,
		"campaigns":       campaigns,
		"smtp_configured": smtpConfigured,
		"smtp_from_name":  smtpFromName,
		"site_name":       siteName,
	})
}

// SaveDraft handles POST /api/v1/admin/model-launch-emails/drafts
func (h *ModelLaunchEmailHandler) SaveDraft(c *gin.Context) {
	if !ensureFullAdminForModelLaunch(c) {
		return
	}
	if h == nil || h.settingService == nil {
		response.InternalError(c, "setting service is not configured")
		return
	}
	var req service.ModelLaunchEmailDraft
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid draft payload: "+err.Error())
		return
	}
	if len(req.Models) == 0 {
		response.BadRequest(c, "At least one model card is required")
		return
	}
	drafts, saved, err := h.settingService.SaveModelLaunchEmailDraft(c.Request.Context(), req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{
		"drafts": drafts,
		"saved":  saved,
	})
}

// DeleteDraft handles DELETE /api/v1/admin/model-launch-emails/drafts/:id
func (h *ModelLaunchEmailHandler) DeleteDraft(c *gin.Context) {
	if !ensureFullAdminForModelLaunch(c) {
		return
	}
	if h == nil || h.settingService == nil {
		response.InternalError(c, "setting service is not configured")
		return
	}
	draftID := strings.TrimSpace(c.Param("id"))
	if draftID == "" {
		response.BadRequest(c, "draft id is required")
		return
	}
	drafts, err := h.settingService.DeleteModelLaunchEmailDraft(c.Request.Context(), draftID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"drafts": drafts})
}

// Preview handles POST /api/v1/admin/model-launch-emails/preview
func (h *ModelLaunchEmailHandler) Preview(c *gin.Context) {
	if !ensureFullAdminForModelLaunch(c) {
		return
	}
	var req service.ModelLaunchEmailDraft
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid preview payload: "+err.Error())
		return
	}
	ctx := c.Request.Context()
	siteName, origin := h.resolveSiteAndOrigin(ctx, c)
	brandName := service.ResolveBrandDisplayName(req.Brand, siteName, origin)
	sampleUnsub := origin + "/api/v1/settings/email-unsubscribe?token=preview"
	if origin == "" {
		sampleUnsub = "/api/v1/settings/email-unsubscribe?token=preview"
	}
	rendered, err := service.RenderModelLaunchEmail(req, brandName, origin, sampleUnsub)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, rendered)
}

func (h *ModelLaunchEmailHandler) loadActiveUsers(ctx context.Context) ([]service.User, error) {
	if h == nil || h.userLister == nil {
		return nil, errors.New("user service is not configured")
	}
	includeSubs := false
	filters := service.UserListFilters{
		Status:               service.StatusActive,
		IncludeSubscriptions: &includeSubs,
	}
	all := make([]service.User, 0, 256)
	for page := 1; page <= 100; page++ {
		items, total, err := h.userLister.ListUsers(ctx, page, 1000, filters, "id", "asc")
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) == 0 || int64(len(all)) >= total {
			break
		}
	}
	return all, nil
}

// PreviewRecipients handles POST /api/v1/admin/model-launch-emails/recipients-preview
func (h *ModelLaunchEmailHandler) PreviewRecipients(c *gin.Context) {
	if !ensureFullAdminForModelLaunch(c) {
		return
	}
	var req service.ModelLaunchRecipientFilterInput
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			response.BadRequest(c, "Invalid filter payload: "+err.Error())
			return
		}
	}
	ctx := c.Request.Context()
	users, err := h.loadActiveUsers(ctx)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	_, audit := service.ResolveModelLaunchRecipients(ctx, users, req, h.settingService, h.notificationEmailService, h.mxLookup)
	response.Success(c, audit)
}

type sendModelLaunchTestRequest struct {
	TestEmail string                        `json:"test_email" binding:"required"`
	Draft     service.ModelLaunchEmailDraft `json:"draft" binding:"required"`
}

// SendTest handles POST /api/v1/admin/model-launch-emails/send-test
func (h *ModelLaunchEmailHandler) SendTest(c *gin.Context) {
	if !ensureFullAdminForModelLaunch(c) {
		return
	}
	if h == nil || h.emailSender == nil {
		response.BadRequest(c, "SMTP email service is not configured")
		return
	}
	var req sendModelLaunchTestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid test send request: "+err.Error())
		return
	}
	parsed, err := mail.ParseAddress(strings.TrimSpace(req.TestEmail))
	if err != nil || parsed == nil || strings.TrimSpace(parsed.Address) == "" {
		response.BadRequest(c, "Invalid test_email address")
		return
	}
	targetEmail := strings.TrimSpace(parsed.Address)
	ctx := c.Request.Context()
	siteName, origin := h.resolveSiteAndOrigin(ctx, c)
	brandName := service.ResolveBrandDisplayName(req.Draft.Brand, siteName, origin)

	unsubURL := ""
	if h.notificationEmailService != nil {
		if built, err := h.notificationEmailService.BuildModelReleaseUnsubscribeURL(ctx, targetEmail, origin); err == nil {
			unsubURL = built
		}
	}
	rendered, err := service.RenderModelLaunchEmail(req.Draft, brandName, origin, unsubURL)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	testSubject := "[TEST] " + rendered.Subject
	if err := h.emailSender.SendEmail(ctx, targetEmail, testSubject, rendered.HTML); err != nil {
		response.BadRequest(c, "Failed to send test email: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"sent_to":     targetEmail,
		"subject":     testSubject,
		"byte_length": rendered.ByteLength,
	})
}

type sendModelLaunchBroadcastRequest struct {
	CampaignID             string                                  `json:"campaign_id"`
	Confirm                bool                                    `json:"confirm"`
	SyncAnnouncement       bool                                    `json:"sync_announcement"`
	AnnouncementNotifyMode string                                  `json:"announcement_notify_mode"` // "silent" | "popup"
	Filter                 service.ModelLaunchRecipientFilterInput `json:"filter"`
	Draft                  service.ModelLaunchEmailDraft           `json:"draft" binding:"required"`
}

// SendBroadcast handles POST /api/v1/admin/model-launch-emails/send
func (h *ModelLaunchEmailHandler) SendBroadcast(c *gin.Context) {
	if !ensureFullAdminForModelLaunch(c) {
		return
	}
	var req sendModelLaunchBroadcastRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid broadcast request: "+err.Error())
		return
	}
	if !req.Confirm {
		response.BadRequest(c, "Explicit confirm=true is required before broadcasting customer emails")
		return
	}

	ctx := c.Request.Context()
	siteName, origin := h.resolveSiteAndOrigin(ctx, c)
	brandName := service.ResolveBrandDisplayName(req.Draft.Brand, siteName, origin)
	previewRendered, err := service.RenderModelLaunchEmail(req.Draft, brandName, origin, "")
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	users, err := h.loadActiveUsers(ctx)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	recipients, audit := service.ResolveModelLaunchRecipients(ctx, users, req.Filter, h.settingService, h.notificationEmailService, h.mxLookup)
	if len(recipients) == 0 && !req.SyncAnnouncement {
		response.BadRequest(c, "No eligible customer emails matched after anti-bounce filtering")
		return
	}
	if len(recipients) > 0 {
		if h == nil || h.emailSender == nil {
			response.BadRequest(c, "SMTP email service is not configured")
			return
		}
		if cfg, err := h.emailSender.GetSMTPConfig(ctx); err != nil || cfg == nil || strings.TrimSpace(cfg.Host) == "" {
			response.BadRequest(c, "SMTP host is not configured")
			return
		}
	}

	h.broadcastMu.Lock()
	if h.inFlight {
		h.broadcastMu.Unlock()
		response.BadRequest(c, "Another model launch email broadcast is currently in progress")
		return
	}
	if len(recipients) > 0 {
		h.inFlight = true
	}
	h.broadcastMu.Unlock()

	campaignID := strings.TrimSpace(req.CampaignID)
	if campaignID == "" {
		campaignID = service.DeterministicModelLaunchCampaignID(req.Draft.ID, previewRendered.Subject, time.Now().UTC())
	}

	var announcementID int64
	if req.SyncAnnouncement && h.announcementCreator != nil {
		notifyMode := strings.TrimSpace(req.AnnouncementNotifyMode)
		if notifyMode != "popup" {
			notifyMode = "silent"
		}
		var actorID *int64
		if subj, ok := middleware2.GetAuthSubjectFromContext(c); ok && subj.UserID > 0 {
			uid := subj.UserID
			actorID = &uid
		}
		created, annErr := h.announcementCreator.Create(ctx, &service.CreateAnnouncementInput{
			Title:      previewRendered.AnnouncementTitle,
			Content:    previewRendered.AnnouncementMarkdown,
			Status:     "active",
			NotifyMode: notifyMode,
			ActorID:    actorID,
		})
		if annErr != nil {
			if len(recipients) > 0 {
				h.broadcastMu.Lock()
				h.inFlight = false
				h.broadcastMu.Unlock()
			}
			response.ErrorFrom(c, annErr)
			return
		}
		if created != nil {
			announcementID = created.ID
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	record := service.ModelLaunchCampaignRecord{
		CampaignID:     campaignID,
		DraftID:        strings.TrimSpace(req.Draft.ID),
		Subject:        previewRendered.Subject,
		SkinID:         service.ResolveModelLaunchEmailSkin(req.Draft.SkinID).ID,
		Audience:       audit.Audience,
		Status:         "sending",
		TotalEligible:  len(recipients),
		AnnouncementID: announcementID,
		StartedAt:      nowStr,
	}
	if len(recipients) == 0 {
		record.Status = "completed"
		record.CompletedAt = nowStr
		if h.settingService != nil {
			_ = h.settingService.UpsertModelLaunchCampaign(ctx, record)
		}
		response.Success(c, gin.H{
			"campaign": record,
			"audit":    audit,
		})
		return
	}

	if h.settingService != nil {
		_ = h.settingService.UpsertModelLaunchCampaign(ctx, record)
	}

	initialResponseRecord := record
	draftCopy := req.Draft
	pace := h.paceInterval
	h.wg.Add(1)
	go func(bgRecord service.ModelLaunchCampaignRecord) {
		defer h.wg.Done()
		defer func() {
			h.broadcastMu.Lock()
			h.inFlight = false
			h.broadcastMu.Unlock()
		}()

		bgCtx := context.Background()
		for idx, rec := range recipients {
			if idx > 0 && pace > 0 {
				time.Sleep(pace)
			}
			if h.notificationEmailService != nil {
				if already, err := h.notificationEmailService.HasModelReleaseDelivery(bgCtx, campaignID, rec.Email); err == nil && already {
					bgRecord.SkippedCount++
					continue
				}
				if unsub, err := h.notificationEmailService.IsUnsubscribed(bgCtx, rec.Email, service.NotificationEmailEventModelRelease); err == nil && unsub {
					bgRecord.SkippedCount++
					continue
				}
			}

			unsubURL := ""
			if h.notificationEmailService != nil {
				if built, err := h.notificationEmailService.BuildModelReleaseUnsubscribeURL(bgCtx, rec.Email, origin); err == nil {
					unsubURL = built
				}
			}
			rendered, rErr := service.RenderModelLaunchEmail(draftCopy, brandName, origin, unsubURL)
			if rErr != nil {
				bgRecord.FailedCount++
				bgRecord.LastError = rErr.Error()
				continue
			}

			sendCtx, cancel := context.WithTimeout(bgCtx, 25*time.Second)
			sendErr := h.emailSender.SendEmail(sendCtx, rec.Email, rendered.Subject, rendered.HTML)
			cancel()
			if sendErr != nil {
				bgRecord.FailedCount++
				bgRecord.LastError = "delivery failed for one or more recipients"
				slog.Warn("model launch email send failed", "campaign_id", campaignID, "recipient_masked", service.MaskEmailForAudit(rec.Email), "err", sendErr)
				continue
			}
			bgRecord.SentCount++
			if h.notificationEmailService != nil {
				_ = h.notificationEmailService.RecordModelReleaseDelivery(bgCtx, campaignID, rec.Email)
			}
			if h.settingService != nil && (bgRecord.SentCount%5 == 0) {
				_ = h.settingService.UpsertModelLaunchCampaign(bgCtx, bgRecord)
			}
		}

		bgRecord.CompletedAt = time.Now().UTC().Format(time.RFC3339)
		switch {
		case bgRecord.FailedCount == 0:
			bgRecord.Status = "completed"
		case bgRecord.SentCount > 0:
			bgRecord.Status = "partial_failed"
		default:
			bgRecord.Status = "failed"
		}
		if h.settingService != nil {
			_ = h.settingService.UpsertModelLaunchCampaign(bgCtx, bgRecord)
		}
	}(record)

	response.Success(c, gin.H{
		"campaign": initialResponseRecord,
		"audit":    audit,
	})
}
