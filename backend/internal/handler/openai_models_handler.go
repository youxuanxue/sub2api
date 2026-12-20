package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *GatewayHandler) pinnedOpenAIModels(c *gin.Context, group *service.Group) {
	if c.Request.Context().Err() != nil {
		return
	}
	if h.openAIGatewayService == nil {
		writeOpenAIModelsError(c, http.StatusInternalServerError, "api_error", "OpenAI model discovery is not configured")
		return
	}
	etag := c.GetHeader("If-None-Match")
	if c.Param("model") != "" {
		etag = "" // A collection ETag cannot validate a single-model representation.
	}
	apiKey, _ := middleware.GetAPIKeyFromContext(c)
	if apiKey != nil && apiKey.ModelAllowlistEnabled() {
		etag = "" // Per-key allowlist changes the visible model subset.
	}
	response, account, err := h.openAIGatewayService.FetchPinnedOpenAIModelsList(
		c.Request.Context(), group, h.maxAccountSwitches, etag,
	)
	if c.Request.Context().Err() != nil {
		return
	}
	if err != nil {
		if errors.Is(err, service.ErrNoPinnedCodexModelsAccounts) {
			writeOpenAIModelsError(c, http.StatusServiceUnavailable, "upstream_error", "No available OpenAI model discovery accounts")
			return
		}
		writeOpenAIModelsError(c, infraerrors.Code(err), "upstream_error", infraerrors.Message(err))
		return
	}
	if apiKey != nil && apiKey.ModelAllowlistEnabled() && response != nil && len(response.Body) > 0 {
		if filtered, ok := filterOpenAIModelsCatalogBody(response.Body, apiKey.ModelAllowlist); ok {
			copied := *response
			copied.Body = filtered
			copied.ETag = ""
			copied.NotModified = false
			response = &copied
		}
	}
	setOpsSelectedAccountFrom(c, account)
	writeOpenAIModelsResponse(c, response)
}

func filterOpenAIModelsCatalogBody(body []byte, allowlist service.GroupModelAllowlist) ([]byte, bool) {
	if !allowlist.Enabled {
		return body, true
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, false
	}
	rawData, ok := envelope["data"]
	if !ok {
		return body, true
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawData, &items); err != nil {
		return nil, false
	}
	kept := make([]json.RawMessage, 0, len(items))
	for _, raw := range items {
		var entry struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return nil, false
		}
		if allowlist.Allows(entry.ID) {
			kept = append(kept, raw)
		}
	}
	merged, err := json.Marshal(kept)
	if err != nil {
		return nil, false
	}
	envelope["data"] = merged
	out, err := json.Marshal(envelope)
	if err != nil {
		return nil, false
	}
	return out, true
}

func writeOpenAIModelsError(c *gin.Context, status int, errorType, message string) {
	c.JSON(status, gin.H{"error": gin.H{"type": errorType, "message": message}})
}

func writeOpenAIModelsResponse(c *gin.Context, manifest *service.OpenAIModelsResponse) {
	if c.Param("model") != "" {
		writeRetrievedModel(c, manifest.Body)
		return
	}
	if manifest.ETag != "" {
		c.Header("ETag", manifest.ETag)
	}
	if manifest.NotModified {
		c.Status(http.StatusNotModified)
		c.Writer.WriteHeaderNow()
		return
	}
	c.Data(http.StatusOK, "application/json", manifest.Body)
}

// Both discovery endpoints consume the same final catalogue, after group/platform
// selection and allowlist filtering. Preserve every field on the selected entry.
func writeModelsListResponse(c *gin.Context, models any) {
	writeModelCatalog(c, gin.H{"object": "list", "data": models})
}

func writeModelCatalog(c *gin.Context, response any) {
	if c.Param("model") == "" {
		c.JSON(http.StatusOK, response)
		return
	}
	body, err := json.Marshal(response)
	if err != nil {
		writeOpenAIModelsError(c, http.StatusInternalServerError, "api_error", "Failed to encode model catalogue")
		return
	}
	writeRetrievedModel(c, body)
}

func writeRetrievedModel(c *gin.Context, body []byte) {
	var catalog struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &catalog); err != nil {
		writeOpenAIModelsError(c, http.StatusBadGateway, "upstream_error", "Invalid model catalogue")
		return
	}
	modelID := strings.TrimPrefix(c.Param("model"), "/")
	for _, raw := range catalog.Data {
		var model map[string]json.RawMessage
		if err := json.Unmarshal(raw, &model); err != nil {
			writeOpenAIModelsError(c, http.StatusBadGateway, "upstream_error", "Invalid model catalogue entry")
			return
		}
		var id string
		if err := json.Unmarshal(model["id"], &id); err != nil {
			writeOpenAIModelsError(c, http.StatusBadGateway, "upstream_error", "Invalid model catalogue ID")
			return
		}
		if id == modelID {
			c.Data(http.StatusOK, "application/json", raw)
			return
		}
	}
	// TK: unsupported-model SSOT owns status + OpenAI shape.
	notFound := service.TkUnsupportedModelErrorWithMessage(service.TkErrorWireOpenAI,
		fmt.Sprintf("Model %q does not exist or is not available for this group", modelID))
	notFound.Param = "model"
	c.JSON(notFound.Status, notFound.Body())
}
