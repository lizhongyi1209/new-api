package gemini

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func GeminiTextGenerationHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	// 读取响应体
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	logger.LogDebug(c, "Gemini native response body: %s", responseBody)

	// 解析为 Gemini 原生响应格式
	var geminiResponse dto.GeminiChatResponse
	err = common.Unmarshal(responseBody, &geminiResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	info.ObserveResponseModel(gjson.GetBytes(responseBody, "modelVersion").Str)
	var grounding geminiGroundingCounter
	grounding.observe(&geminiResponse)
	grounding.commit(info)
	countGeminiBillableFunctionCalls(info, &geminiResponse)

	if len(geminiResponse.Candidates) == 0 && geminiResponse.PromptFeedback != nil && geminiResponse.PromptFeedback.BlockReason != nil {
		info.PerformanceBusinessRejection = true
		common.SetContextKey(c, constant.ContextKeyAdminRejectReason, fmt.Sprintf("gemini_block_reason=%s", *geminiResponse.PromptFeedback.BlockReason))
	}

	// 计算使用量（优先上游 UsageMetadata，缺失时本地估算并保留 Gemini 计费语义）
	usage := buildUsageFromGeminiResponse(c, info, &geminiResponse)

	// Upload inline_data images to the selected storage and return fileData URLs.
	strategy := info.ChannelOtherSettings.ImageOutputStrategy
	shouldRewrite := dto.IsImageOutputStorageStrategy(strategy) ||
		(strategy == "" && strings.EqualFold(c.Query("image_format"), "url"))
	if shouldRewrite {
		uploadStrategy := strategy
		if uploadStrategy == "" {
			uploadStrategy = dto.ImageOutputStrategyR2
		}
		if err := replaceInlineDataWithStorageURLs(c, &geminiResponse, uploadStrategy); err != nil {
			if dto.IsImageOutputTemporaryStrategy(strategy) {
				return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			}
			logger.LogError(c, "image storage upload failed, falling back to raw response: "+err.Error())
			service.IOCopyBytesGracefully(c, resp, responseBody)
			return &usage, nil
		}
		modifiedBody, err := common.Marshal(geminiResponse)
		if err != nil {
			if dto.IsImageOutputTemporaryStrategy(strategy) {
				return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			}
			service.IOCopyBytesGracefully(c, resp, responseBody)
			return &usage, nil
		}
		service.IOCopyBytesGracefully(c, resp, modifiedBody)
		return &usage, nil
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)

	return &usage, nil
}

// replaceInlineDataWithStorageURLs uploads every image inline_data part without re-encoding it
// and replaces the part with a fileData URL. An image the upstream returned as
// its own fileData link, which may expire, is copied to the same storage, and
// a text part that only repeats those links is dropped.
func replaceInlineDataWithStorageURLs(c *gin.Context, resp *dto.GeminiChatResponse, strategy string) error {
	for ci := range resp.Candidates {
		parts := resp.Candidates[ci].Content.Parts
		upstreamLinks := make(map[string]bool)
		for _, part := range parts {
			if part.FileData != nil && strings.HasPrefix(part.FileData.MimeType, "image/") {
				upstreamLinks[strings.TrimSpace(part.FileData.FileUri)] = true
			}
		}
		kept := parts[:0]
		for _, part := range parts {
			if part.Text != "" && !part.Thought && len(upstreamLinks) > 0 {
				repeatsLinks := true
				for _, line := range strings.Fields(part.Text) {
					if !upstreamLinks[line] {
						repeatsLinks = false
						break
					}
				}
				if repeatsLinks {
					continue
				}
			}
			kept = append(kept, part)
		}
		resp.Candidates[ci].Content.Parts = kept
		for pi := range resp.Candidates[ci].Content.Parts {
			part := &resp.Candidates[ci].Content.Parts[pi]
			if part.FileData != nil && upstreamLinks[strings.TrimSpace(part.FileData.FileUri)] {
				downloadStartedAt := time.Now()
				mimeType, imageBytes, downloadStats, err := service.GetImageBytesFromUrl(part.FileData.FileUri)
				if err != nil {
					return err
				}
				downloadDuration := time.Since(downloadStartedAt)
				uploadStartedAt := time.Now()
				url, err := service.UploadImageBytesWithOutputStrategy(c.Request.Context(), mimeType, imageBytes, strategy, c.Request.Host)
				if err != nil {
					return err
				}
				relaycommon.RecordOutputStorageTiming(c, strategy, len(imageBytes), downloadDuration, downloadStats.Attempts(), downloadStats.Chunks(), time.Since(uploadStartedAt))
				part.FileData = &dto.GeminiFileData{MimeType: mimeType, FileUri: url}
				continue
			}
			if part.InlineData == nil || !strings.HasPrefix(part.InlineData.MimeType, "image/") {
				continue
			}
			uploadStartedAt := time.Now()
			url, err := service.UploadBase64ImageWithOutputStrategy(part.InlineData.MimeType, part.InlineData.Data, strategy, c.Request.Host)
			if err != nil {
				return err
			}
			relaycommon.RecordOutputStorageTiming(c, strategy, len(part.InlineData.Data)*3/4, 0, 0, 0, time.Since(uploadStartedAt))
			mimeType := part.InlineData.MimeType
			part.FileData = &dto.GeminiFileData{
				MimeType: mimeType,
				FileUri:  url,
			}
			part.InlineData = nil
		}
	}
	return nil
}

func NativeGeminiEmbeddingHandler(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	logger.LogDebug(c, "Gemini native embedding response body: %s", responseBody)

	var metadata *dto.GeminiEmbeddingUsageMetadata
	if info.IsGeminiBatchEmbedding {
		var geminiResponse dto.GeminiBatchEmbeddingResponse
		err = common.Unmarshal(responseBody, &geminiResponse)
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		metadata = geminiResponse.UsageMetadata
	} else {
		var geminiResponse dto.GeminiEmbeddingResponse
		err = common.Unmarshal(responseBody, &geminiResponse)
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		metadata = geminiResponse.UsageMetadata
	}

	var usage *dto.Usage
	if upstream := metadata.GeminiUsageMetadata(); upstream != nil {
		upstreamUsage := buildUsageFromGeminiMetadata(upstream, info.GetEstimatePromptTokens())
		usage = &upstreamUsage
	} else {
		usage = service.ResponseText2Usage(c, "", info.UpstreamModelName, info.GetEstimatePromptTokens())
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)

	return usage, nil
}

func GeminiTextGenerationStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	helper.SetEventStreamHeaders(c)

	return geminiStreamHandler(c, info, resp, func(data string, geminiResponse *dto.GeminiChatResponse) bool {
		if dto.IsImageOutputStorageStrategy(info.ChannelOtherSettings.ImageOutputStrategy) {
			if err := replaceInlineDataWithStorageURLs(c, geminiResponse, info.ChannelOtherSettings.ImageOutputStrategy); err != nil {
				logger.LogError(c, "image storage upload failed: "+err.Error())
				return false
			}
			rewritten, err := common.Marshal(geminiResponse)
			if err != nil {
				logger.LogError(c, "failed to marshal image stream response: "+err.Error())
				return false
			}
			data = string(rewritten)
		}
		err := helper.StringData(c, data)
		if err != nil {
			logger.LogError(c, "failed to write stream data: "+err.Error())
			return false
		}
		info.SendResponseCount++
		return true
	})
}
