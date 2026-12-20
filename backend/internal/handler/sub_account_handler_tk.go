package handler

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// SubAccountHandler exposes self-service single-level enterprise sub-account management
// endpoints under /api/v1/sub-accounts/* (tk_123).
type SubAccountHandler struct {
	svc *service.SubAccountService
}

// NewSubAccountHandler constructs a SubAccountHandler.
func NewSubAccountHandler(svc *service.SubAccountService) *SubAccountHandler {
	return &SubAccountHandler{svc: svc}
}

type createSubAccountRequest struct {
	Email          string   `json:"email" binding:"required,email"`
	Password       string   `json:"password" binding:"required,min=6"`
	Username       string   `json:"username"`
	Notes          string   `json:"notes"`
	Concurrency    *int     `json:"concurrency"`
	RPMLimit       *int     `json:"rpm_limit"`
	AllowedGroups  *[]int64 `json:"allowed_groups"`
	InitialBalance float64  `json:"initial_balance"`
}

type updateSubAccountRequest struct {
	Username      *string  `json:"username"`
	Notes         *string  `json:"notes"`
	Concurrency   *int     `json:"concurrency"`
	RPMLimit      *int     `json:"rpm_limit"`
	AllowedGroups *[]int64 `json:"allowed_groups"`
}

type updateSubAccountStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=active disabled"`
}

type resetSubAccountPasswordRequest struct {
	Password string `json:"password" binding:"required,min=6"`
}

type transferSubAccountBalanceRequest struct {
	Amount float64 `json:"amount" binding:"required,gt=0"`
	Notes  string  `json:"notes"`
}

type reclaimSubAccountBalanceRequest struct {
	Amount     float64 `json:"amount"`
	ReclaimAll bool    `json:"reclaim_all"`
	Notes      string  `json:"notes"`
}

func (h *SubAccountHandler) requireParentID(c *gin.Context) (int64, bool) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return 0, false
	}
	if h == nil || h.svc == nil {
		response.ErrorFrom(c, service.ErrSubAccountManagementDisabled)
		return 0, false
	}
	return subject.UserID, true
}

func parseSubAccountIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid sub-account ID")
		return 0, false
	}
	return id, true
}

// List handles GET /api/v1/sub-accounts.
func (h *SubAccountHandler) List(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	res, err := h.svc.ListSubAccounts(c.Request.Context(), parentID, c.DefaultQuery("period", "month"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// Summary handles GET /api/v1/sub-accounts/summary.
func (h *SubAccountHandler) Summary(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	res, err := h.svc.GetUsageSummary(c.Request.Context(), parentID, c.DefaultQuery("period", "month"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// Get handles GET /api/v1/sub-accounts/:id.
func (h *SubAccountHandler) Get(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	childID, ok := parseSubAccountIDParam(c)
	if !ok {
		return
	}
	res, err := h.svc.GetSubAccount(c.Request.Context(), parentID, childID, c.DefaultQuery("period", "month"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// Create handles POST /api/v1/sub-accounts.
func (h *SubAccountHandler) Create(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	var req createSubAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	item, transfer, err := h.svc.CreateSubAccount(c.Request.Context(), parentID, service.CreateSubAccountInput{
		Email:          req.Email,
		Password:       req.Password,
		Username:       req.Username,
		Notes:          req.Notes,
		Concurrency:    req.Concurrency,
		RPMLimit:       req.RPMLimit,
		AllowedGroups:  req.AllowedGroups,
		InitialBalance: req.InitialBalance,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"sub_account": item,
		"transfer":    transfer,
	})
}

// Update handles PUT /api/v1/sub-accounts/:id.
func (h *SubAccountHandler) Update(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	childID, ok := parseSubAccountIDParam(c)
	if !ok {
		return
	}
	var req updateSubAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	item, err := h.svc.UpdateSubAccount(c.Request.Context(), parentID, childID, service.UpdateSubAccountInput{
		Username:      req.Username,
		Notes:         req.Notes,
		Concurrency:   req.Concurrency,
		RPMLimit:      req.RPMLimit,
		AllowedGroups: req.AllowedGroups,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

// UpdateStatus handles PUT /api/v1/sub-accounts/:id/status.
func (h *SubAccountHandler) UpdateStatus(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	childID, ok := parseSubAccountIDParam(c)
	if !ok {
		return
	}
	var req updateSubAccountStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	item, err := h.svc.SetSubAccountStatus(c.Request.Context(), parentID, childID, req.Status)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

// ResetPassword handles POST /api/v1/sub-accounts/:id/reset-password.
func (h *SubAccountHandler) ResetPassword(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	childID, ok := parseSubAccountIDParam(c)
	if !ok {
		return
	}
	var req resetSubAccountPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.svc.ResetSubAccountPassword(c.Request.Context(), parentID, childID, req.Password); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "Password reset successfully"})
}

// Transfer handles POST /api/v1/sub-accounts/:id/transfer.
func (h *SubAccountHandler) Transfer(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	childID, ok := parseSubAccountIDParam(c)
	if !ok {
		return
	}
	var req transferSubAccountBalanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	res, err := h.svc.TransferBalance(c.Request.Context(), parentID, childID, req.Amount, req.Notes)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// Reclaim handles POST /api/v1/sub-accounts/:id/reclaim.
func (h *SubAccountHandler) Reclaim(c *gin.Context) {
	parentID, ok := h.requireParentID(c)
	if !ok {
		return
	}
	childID, ok := parseSubAccountIDParam(c)
	if !ok {
		return
	}
	var req reclaimSubAccountBalanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	res, err := h.svc.ReclaimBalance(c.Request.Context(), parentID, childID, req.Amount, req.ReclaimAll, req.Notes)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}
