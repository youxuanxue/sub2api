package middleware

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// abortIfUserEmailVerificationRequired rejects API Key gateway requests from
// non-admin accounts whose email_verification_required gate is active and
// email_verified_at is still nil. Existing accounts (email_verification_required=false)
// pass untouched.
func abortIfUserEmailVerificationRequired(c *gin.Context, apiKey *service.APIKey) bool {
	if apiKey == nil || apiKey.User == nil || !apiKey.User.NeedsEmailVerificationGate() {
		return false
	}
	service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonLocalPolicyDenied)
	AbortWithError(c, http.StatusForbidden, service.UserEmailVerificationRequiredCode, service.UserEmailVerificationRequiredMessage)
	return true
}

// abortIfUserEmailVerificationRequiredGoogle mirrors abortIfUserEmailVerificationRequired
// using the Google/Gemini error envelope for /v1beta endpoints.
func abortIfUserEmailVerificationRequiredGoogle(c *gin.Context, apiKey *service.APIKey) bool {
	if apiKey == nil || apiKey.User == nil || !apiKey.User.NeedsEmailVerificationGate() {
		return false
	}
	service.MarkOpsClientPolicyDenied(c, service.OpsClientPolicyDeniedReasonLocalPolicyDenied)
	abortWithGoogleError(c, http.StatusForbidden, service.UserEmailVerificationRequiredMessage)
	return true
}
