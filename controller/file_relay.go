package controller

import (
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// File download relay: free, token-authenticated downloads of files that chat
// models created with code execution. See service/file_relay.go.

// RelayAnthropicFileContent serves GET /v1/files/:id/content.
func RelayAnthropicFileContent(c *gin.Context) {
	fileID := c.Param("id")
	relayFileDownload(c, service.FileRelayRequest{
		Kind:         service.FileRelayKindAnthropicFile,
		AffinityID:   fileID,
		UpstreamPath: "/v1/files/" + fileID + "/content",
	})
}

// RelayAnthropicFileMetadata serves GET /v1/files/:id.
func RelayAnthropicFileMetadata(c *gin.Context) {
	fileID := c.Param("id")
	relayFileDownload(c, service.FileRelayRequest{
		Kind:         service.FileRelayKindAnthropicFile,
		AffinityID:   fileID,
		UpstreamPath: "/v1/files/" + fileID,
	})
}

// RelayOpenAIContainerFileContent serves
// GET /v1/containers/:container_id/files/:file_id/content.
func RelayOpenAIContainerFileContent(c *gin.Context) {
	containerID := c.Param("container_id")
	fileID := c.Param("file_id")
	if !service.ValidFileRelayID(fileID) {
		writeFileRelayError(c, http.StatusNotFound, "file not found", "file_not_found")
		return
	}
	relayFileDownload(c, service.FileRelayRequest{
		Kind:         service.FileRelayKindOpenAIContainer,
		AffinityID:   containerID,
		UpstreamPath: "/v1/containers/" + containerID + "/files/" + fileID + "/content",
	})
}

var fileRelayPassHeaders = []string{"Content-Type", "Content-Disposition", "Content-Length"}

func relayFileDownload(c *gin.Context, req service.FileRelayRequest) {
	if !service.ValidFileRelayID(req.AffinityID) {
		writeFileRelayError(c, http.StatusNotFound, "file not found", "file_not_found")
		return
	}
	req.Model = strings.TrimSpace(c.GetHeader(service.FileRelayModelHeader))
	if req.Model != "" && common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled) {
		limit, _ := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
		limitMap, _ := limit.(map[string]bool)
		if !middleware.TokenModelLimitAllows(limitMap, req.Model) {
			writeFileRelayError(c, http.StatusForbidden, "this token cannot use model "+req.Model, "model_not_allowed")
			return
		}
	}

	result, relayErr := service.RelayFileDownload(c, req)
	if relayErr != nil {
		code := "file_not_found"
		if relayErr.Status != http.StatusNotFound {
			code = "upstream_error"
		}
		writeFileRelayError(c, relayErr.Status, relayErr.Message, code)
		return
	}
	defer result.Close()

	for _, name := range fileRelayPassHeaders {
		if value := result.Response.Header.Get(name); value != "" {
			c.Writer.Header().Set(name, value)
		}
	}
	c.Writer.Header().Set("Cache-Control", "private, no-store")
	c.Status(result.Response.StatusCode)
	if _, err := io.Copy(c.Writer, result.Response.Body); err != nil {
		common.SysLog(common.LogText("file relay: copy body failed: %v", err))
	}
}

func writeFileRelayError(c *gin.Context, status int, message string, code string) {
	c.JSON(status, gin.H{
		"error": types.OpenAIError{
			Message: message,
			Type:    "invalid_request_error",
			Code:    code,
		},
	})
}
