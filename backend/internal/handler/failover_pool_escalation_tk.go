package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// tkAttachFreshPoolOverloadTracker attaches a fresh request-scoped
// PoolOverloadTracker onto c.Request so consecutive upstream overload switches
// in the same supplier pool automatically escalate to heterogeneous backup pools.
func tkAttachFreshPoolOverloadTracker(c *gin.Context) {
	if c == nil || c.Request == nil {
		return
	}
	c.Request = c.Request.WithContext(service.WithFreshPoolOverloadTracker(c.Request.Context()))
}

// tkAttachFreshPoolOverloadTrackerCtx attaches a fresh PoolOverloadTracker to
// ctx and syncs c.Request when present.
func tkAttachFreshPoolOverloadTrackerCtx(c *gin.Context, ctx context.Context) context.Context {
	next := service.WithFreshPoolOverloadTracker(ctx)
	if c != nil && c.Request != nil {
		c.Request = c.Request.WithContext(next)
	}
	return next
}
