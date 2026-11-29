package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

type ImageAdaptor interface {
	Init(info *relaycommon.RelayInfo)
	ConvertImageRequest(c *gin.Context, info *relaycommon.RelayInfo, request kitdto.ImageRequest) (any, error)
	DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (any, error)
}

type GeminiAdaptor interface {
	Init(info *relaycommon.RelayInfo)
	DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (any, error)
}

var GetImageAdaptorFunc func(apiType int) ImageAdaptor
var GetGeminiAdaptorFunc func(apiType int) GeminiAdaptor
var CalculatePriceFunc func(c *gin.Context, info *relaycommon.RelayInfo) (types.PriceData, error)

func ApplyModelMapping(originModelName string, modelMappingJSON *string) string {
	if modelMappingJSON == nil || *modelMappingJSON == "" || *modelMappingJSON == "{}" {
		return originModelName
	}

	var modelMap map[string]string
	if err := common.Unmarshal([]byte(*modelMappingJSON), &modelMap); err != nil {
		return originModelName
	}

	currentModel := originModelName
	visited := map[string]bool{currentModel: true}
	for {
		if mappedModel, exists := modelMap[currentModel]; exists && mappedModel != "" {
			if visited[mappedModel] {
				break
			}
			visited[mappedModel] = true
			currentModel = mappedModel
		} else {
			break
		}
	}
	return currentModel
}

func mappedAsyncImageRequest(imageReq *dto.ImageRequest, relayInfo *relaycommon.RelayInfo) *dto.ImageRequest {
	if imageReq == nil {
		return nil
	}
	mappedReq := *imageReq
	if relayInfo != nil && relayInfo.ChannelMeta != nil {
		mappedReq.SetModelName(relayInfo.UpstreamModelName)
	}
	return &mappedReq
}

func newAsyncOpenAIImageRequest(asyncReq *dto.AsyncImageRequest, resolvedImage, resolvedImages json.RawMessage) *dto.ImageRequest {
	if asyncReq == nil {
		return nil
	}
	return &dto.ImageRequest{
		Model:              asyncReq.Model,
		Prompt:             asyncReq.Prompt,
		N:                  asyncReq.N,
		Size:               asyncReq.Size,
		AspectRatio:        asyncReq.AspectRatio,
		Quality:            asyncReq.Quality,
		Background:         stringPtrToRawMessage(asyncReq.Background),
		Moderation:         stringPtrToRawMessage(asyncReq.Moderation),
		ResponseFormat:     asyncReq.ResponseFormat,
		OutputFormat:       stringPtrToRawMessage(asyncReq.OutputFormat),
		OutputCompression:  intPtrToRawMessage(asyncReq.OutputCompression),
		PartialImages:      intPtrToRawMessage(asyncReq.PartialImages),
		Complexity:         stringPtrToRawMessage(asyncReq.Complexity),
		FrameCount:         intPtrToRawMessage(asyncReq.FrameCount),
		FrameDurationMs:    intPtrToRawMessage(asyncReq.FrameDurationMs),
		InputFidelity:      stringPtrToRawMessage(asyncReq.InputFidelity),
		Watermark:          asyncReq.Watermark,
		LayerDecomposition: asyncReq.LayerDecomposition,
		Style:              asyncReq.Style,
		User:               asyncReq.User,
		Image:              resolvedImage,
		Images:             resolvedImages,
		Mask:               imageReferenceToRawMessage(asyncReq.Mask),
		Markup:             imageReferenceToRawMessage(asyncReq.Markup),
	}
}

// intPtrToRawMessage keeps an explicit zero value visible: unset stays nil and
// an explicit 0 still marshals as 0.
func intPtrToRawMessage(value *int) json.RawMessage {
	if value == nil {
		return nil
	}
	raw, err := common.Marshal(*value)
	if err != nil {
		return nil
	}
	return raw
}

func newAsyncSeedreamImageRequest(asyncReq *dto.AsyncImageRequest) (*dto.ImageRequest, error) {
	imageReq := newAsyncOpenAIImageRequest(asyncReq, nil, nil)
	if imageReq == nil {
		return nil, nil
	}
	if len(asyncReq.Images) > 0 {
		image, err := common.Marshal(asyncReq.Images)
		if err != nil {
			return nil, err
		}
		imageReq.Image = image
	} else {
		imageReq.Image = asyncReq.Image
	}
	imageReq.Images = nil
	imageReq.Mask = nil
	return imageReq, nil
}

func asyncImageRequestUsesEdits(imageReq *dto.ImageRequest) bool {
	if imageReq == nil {
		return false
	}
	// Markup is an edit-only feature: it annotates the first input image, so its
	// presence means the request must go through the edits endpoint.
	return hasJSONRawValue(imageReq.Image) || hasJSONRawValue(imageReq.Images) ||
		hasJSONRawValue(imageReq.Mask) || hasJSONRawValue(imageReq.Markup)
}

func asyncOpenAIImageRelayMode(imageReq *dto.ImageRequest) int {
	if asyncImageRequestUsesEdits(imageReq) {
		return relayconstant.RelayModeImagesEdits
	}
	return relayconstant.RelayModeImagesGenerations
}

func asyncImageRequestURLPath(relayMode int, upstreamModelName string) string {
	switch relayMode {
	case relayconstant.RelayModeImagesGenerations:
		return "/v1/images/generations"
	case relayconstant.RelayModeImagesEdits:
		return "/v1/images/edits"
	case relayconstant.RelayModeGemini:
		return "/v1beta/models/" + upstreamModelName + ":generateContent"
	default:
		return ""
	}
}

func hasJSONRawValue(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false
	}

	switch trimmed[0] {
	case '"':
		var value string
		if err := common.Unmarshal(trimmed, &value); err != nil {
			return true
		}
		return strings.TrimSpace(value) != ""
	case '[':
		var values []json.RawMessage
		if err := common.Unmarshal(trimmed, &values); err != nil {
			return true
		}
		return len(values) > 0
	case '{':
		var values map[string]json.RawMessage
		if err := common.Unmarshal(trimmed, &values); err != nil {
			return true
		}
		return len(values) > 0
	default:
		return true
	}
}

func prepareAsyncOpenAIImageRequest(imageReq *dto.ImageRequest, relayInfo *relaycommon.RelayInfo) *dto.ImageRequest {
	upstreamReq := mappedAsyncImageRequest(imageReq, relayInfo)
	if upstreamReq == nil {
		return nil
	}
	if relaycommon.IsGPTImage(relayInfo) {
		upstreamReq.ResponseFormat = ""
	}
	// The async edit path builds its own multipart body from these fields, so the
	// same provider-specific stripping the sync path applies belongs here.
	if relaycommon.RequiresOmittedInputFidelity(relayInfo) {
		upstreamReq.InputFidelity = nil
	}
	if !relayInfo.GetChannelOtherSettings().AllowSafetyIdentifier {
		upstreamReq.SafetyIdentifier = nil
	}
	if relayInfo == nil || relayInfo.RelayMode != relayconstant.RelayModeImagesEdits {
		return upstreamReq
	}
	normalizeAsyncImageEditRequest(upstreamReq)
	return upstreamReq
}

func normalizeAsyncImageEditRequest(imageReq *dto.ImageRequest) {
	if imageReq == nil || hasJSONRawValue(imageReq.Image) || !hasJSONRawValue(imageReq.Images) {
		return
	}

	var images []json.RawMessage
	if err := common.Unmarshal(imageReq.Images, &images); err != nil || len(images) == 0 {
		return
	}
	if len(images) == 1 {
		imageReq.Image = images[0]
	} else {
		imageReq.Image = imageReq.Images
	}
	imageReq.Images = nil
}

func buildAsyncOpenAIImageRequestBody(c *gin.Context, adaptor ImageAdaptor, relayInfo *relaycommon.RelayInfo, imageReq *dto.ImageRequest) (io.Reader, int, error) {
	if relayInfo != nil && relayInfo.RelayMode == relayconstant.RelayModeImagesEdits {
		body, err := buildAsyncOpenAIImageEditMultipartBody(c, imageReq)
		if err != nil {
			return nil, 0, err
		}
		return body, body.Len(), nil
	}

	requestJSON, err := common.Marshal(imageReq)
	if err != nil {
		return nil, 0, err
	}
	var kitRequest kitdto.ImageRequest
	if err := common.Unmarshal(requestJSON, &kitRequest); err != nil {
		return nil, 0, err
	}
	if imageReq.BillingParameters != nil {
		kitRequest.BillingParameters = &kitdto.ImageBillingParameters{
			N:            imageReq.BillingParameters.N,
			PromptExtend: imageReq.BillingParameters.PromptExtend,
		}
	}
	convertedRequest, err := adaptor.ConvertImageRequest(c, relayInfo, kitRequest)
	if err != nil {
		return nil, 0, err
	}
	jsonData, err := common.Marshal(convertedRequest)
	if err != nil {
		return nil, 0, err
	}
	return bytes.NewReader(jsonData), len(jsonData), nil
}

func buildAsyncOpenAIImageEditMultipartBody(c *gin.Context, imageReq *dto.ImageRequest) (*bytes.Buffer, error) {
	if imageReq == nil {
		return nil, fmt.Errorf("image request is nil")
	}

	var requestBody bytes.Buffer
	writer := multipart.NewWriter(&requestBody)
	if err := writeAsyncImageEditFields(writer, imageReq); err != nil {
		return nil, err
	}

	images, err := asyncImageValuesFromRaw(imageReq.Image)
	if err != nil {
		return nil, fmt.Errorf("parse image field failed: %w", err)
	}
	if len(images) == 0 {
		images, err = asyncImageValuesFromRaw(imageReq.Images)
		if err != nil {
			return nil, fmt.Errorf("parse images field failed: %w", err)
		}
	}
	if len(images) == 0 {
		return nil, fmt.Errorf("image is required")
	}
	for i, imageValue := range images {
		fieldName := "image"
		if len(images) > 1 {
			fieldName = "image[]"
		}
		if err := writeAsyncImageMultipartPart(writer, fieldName, fmt.Sprintf("image_%d", i), imageValue); err != nil {
			return nil, fmt.Errorf("write image %d failed: %w", i, err)
		}
	}
	masks, err := asyncImageValuesFromRaw(imageReq.Mask)
	if err != nil {
		return nil, fmt.Errorf("parse mask field failed: %w", err)
	}
	if len(masks) > 0 {
		if err := writeAsyncImageMultipartPart(writer, "mask", "mask", masks[0]); err != nil {
			return nil, fmt.Errorf("write mask failed: %w", err)
		}
	}

	markups, err := asyncImageValuesFromRaw(imageReq.Markup)
	if err != nil {
		return nil, fmt.Errorf("parse markup field failed: %w", err)
	}
	if len(markups) > 0 {
		if err := writeAsyncImageMultipartPart(writer, "markup", "markup", markups[0]); err != nil {
			return nil, fmt.Errorf("write markup failed: %w", err)
		}
	}

	if err := writer.Close(); err != nil {
		return nil, err
	}
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	return &requestBody, nil
}

func writeAsyncImageEditFields(writer *multipart.Writer, imageReq *dto.ImageRequest) error {
	if err := writer.WriteField("model", imageReq.Model); err != nil {
		return err
	}
	if err := writer.WriteField("prompt", imageReq.Prompt); err != nil {
		return err
	}
	if imageReq.N != nil {
		if err := writer.WriteField("n", strconv.FormatUint(uint64(*imageReq.N), 10)); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		name  string
		value string
	}{
		{name: "size", value: imageReq.Size},
		{name: "quality", value: imageReq.Quality},
		{name: "response_format", value: imageReq.ResponseFormat},
		{name: "aspect_ratio", value: imageReq.AspectRatio},
	} {
		if field.value == "" {
			continue
		}
		if err := writer.WriteField(field.name, field.value); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		name  string
		value json.RawMessage
	}{
		{name: "style", value: imageReq.Style},
		{name: "user", value: imageReq.User},
		{name: "background", value: imageReq.Background},
		{name: "moderation", value: imageReq.Moderation},
		{name: "output_format", value: imageReq.OutputFormat},
		{name: "output_compression", value: imageReq.OutputCompression},
		{name: "partial_images", value: imageReq.PartialImages},
		{name: "input_fidelity", value: imageReq.InputFidelity},
		{name: "complexity", value: imageReq.Complexity},
		{name: "frame_count", value: imageReq.FrameCount},
		{name: "frame_duration_ms", value: imageReq.FrameDurationMs},
		{name: "safety_identifier", value: imageReq.SafetyIdentifier},
	} {
		if err := writeAsyncImageRawField(writer, field.name, field.value); err != nil {
			return err
		}
	}
	if imageReq.Stream != nil {
		if err := writer.WriteField("stream", strconv.FormatBool(*imageReq.Stream)); err != nil {
			return err
		}
	}
	if imageReq.Watermark != nil {
		if err := writer.WriteField("watermark", strconv.FormatBool(*imageReq.Watermark)); err != nil {
			return err
		}
	}
	return nil
}

func writeAsyncImageRawField(writer *multipart.Writer, name string, raw json.RawMessage) error {
	if !hasJSONRawValue(raw) {
		return nil
	}
	var value string
	if err := common.Unmarshal(raw, &value); err == nil {
		return writer.WriteField(name, value)
	}
	return writer.WriteField(name, string(bytes.TrimSpace(raw)))
}

func asyncImageValuesFromRaw(raw json.RawMessage) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if !hasJSONRawValue(trimmed) {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var values []string
		if err := common.Unmarshal(trimmed, &values); err != nil {
			return nil, err
		}
		return values, nil
	}
	if trimmed[0] == '"' {
		var value string
		if err := common.Unmarshal(trimmed, &value); err != nil {
			return nil, err
		}
		if strings.TrimSpace(value) == "" {
			return nil, nil
		}
		return []string{value}, nil
	}

	var ref dto.ImageReference
	if err := common.Unmarshal(trimmed, &ref); err != nil {
		return nil, err
	}
	if ref.ImageURL != nil && strings.TrimSpace(*ref.ImageURL) != "" {
		return []string{strings.TrimSpace(*ref.ImageURL)}, nil
	}
	return nil, nil
}

func writeAsyncImageMultipartPart(writer *multipart.Writer, fieldName, filenamePrefix, imageValue string) error {
	mimeType, data, err := asyncImageBinaryFromValue(imageValue)
	if err != nil {
		return err
	}
	filename := filenamePrefix + "." + asyncImageExtension(mimeType)

	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, filename))
	h.Set("Content-Type", mimeType)

	part, err := writer.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = part.Write(data)
	return err
}

func asyncImageBinaryFromValue(imageValue string) (string, []byte, error) {
	imageValue = strings.TrimSpace(imageValue)
	if strings.HasPrefix(imageValue, "http://") || strings.HasPrefix(imageValue, "https://") {
		mimeType, b64, err := GetImageFromUrlWithLimit(imageValue, AsyncImageMaxURLSizeMB)
		if err != nil {
			return "", nil, err
		}
		data, err := base64.StdEncoding.DecodeString(b64)
		return mimeType, data, err
	}

	mimeType := "image/png"
	b64Data := imageValue
	if strings.HasPrefix(imageValue, "data:") {
		mimeType, b64Data = parseDataURI(imageValue)
		if mimeType == "" || b64Data == "" {
			return "", nil, fmt.Errorf("failed to parse data URI")
		}
	}
	data, err := base64.StdEncoding.DecodeString(b64Data)
	if err != nil {
		return "", nil, err
	}
	return mimeType, data, nil
}

func asyncImageExtension(mimeType string) string {
	switch strings.ToLower(mimeType) {
	case "image/jpeg", "image/jpg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	case "image/svg+xml":
		return "svg"
	default:
		return "png"
	}
}

// AsyncImageMaxURLSizeMB bounds gateway downloads independently from Gemini's
// serialized request-body limit. URL bytes sent as fileData are not part of the
// generateContent JSON body.
const AsyncImageMaxURLSizeMB = 50

// ValidateAsyncImageRequest validates both the reference encoding and the
// documented GPT Image parameter contract for the legacy async image endpoint.
// The endpoint reaches upstream through the same edits/generations split as the
// sync route, so it must apply the same rules before any quota is reserved.
func ValidateAsyncImageRequest(req *dto.AsyncImageRequest) error {
	if err := ValidateAsyncImageReferences(req); err != nil {
		return err
	}

	background, outputFormat, complexity := "", "", ""
	if req.Background != nil {
		background = *req.Background
	}
	if req.OutputFormat != nil {
		outputFormat = *req.OutputFormat
	}
	if req.Complexity != nil {
		complexity = *req.Complexity
	}

	target := kitdto.ImageTargetGenerations
	if len(req.Images) > 0 || len(req.Image) > 0 || req.Mask != nil || req.Markup != nil {
		target = kitdto.ImageTargetEdits
	}

	options := kitdto.ImageGenerationOptions{
		Model:             req.Model,
		Target:            target,
		N:                 req.N,
		Size:              req.Size,
		Quality:           req.Quality,
		Background:        background,
		OutputFormat:      outputFormat,
		OutputCompression: req.OutputCompression,
		PartialImages:     req.PartialImages,
		Markup:            req.Markup != nil,
		Mask:              req.Mask != nil,
		Complexity:        complexity,
		FrameCount:        req.FrameCount,
		FrameDurationMs:   req.FrameDurationMs,
	}
	return options.Validate()
}

// ValidateAsyncImageReferences validates reference encoding and URL safety.
// Gemini request size is checked only after the final upstream body has been
// Base64 encoded and JSON serialized.
func ValidateAsyncImageReferences(req *dto.AsyncImageRequest) error {
	if len(req.Image) > 0 {
		var imageValue string
		if err := common.Unmarshal(req.Image, &imageValue); err == nil {
			if err := validateSingleImageReference(imageValue); err != nil {
				return fmt.Errorf("image 字段验证失败: %w", err)
			}
		}
	}

	for i, img := range req.Images {
		if err := validateSingleImageReference(img); err != nil {
			return fmt.Errorf("images[%d] 验证失败: %w", i, err)
		}
	}

	// Mask and markup are single-image references that the edit multipart body
	// forwards as dedicated file parts.
	for _, reference := range []struct {
		field string
		value *dto.ImageReference
	}{
		{field: "mask", value: req.Mask},
		{field: "markup", value: req.Markup},
	} {
		if reference.value == nil {
			continue
		}
		if (reference.value.FileID != nil) == (reference.value.ImageURL != nil) {
			return fmt.Errorf("%s must provide exactly one of file_id or image_url", reference.field)
		}
		if reference.value.ImageURL != nil {
			if err := validateSingleImageReference(*reference.value.ImageURL); err != nil {
				return fmt.Errorf("%s 验证失败: %w", reference.field, err)
			}
		}
	}

	return nil
}

func validateSingleImageReference(imageValue string) error {
	imageValue = strings.TrimSpace(imageValue)
	if imageValue == "" {
		return nil
	}

	if strings.HasPrefix(imageValue, "http://") || strings.HasPrefix(imageValue, "https://") {
		if err := ValidateSSRFProtectedFetchURL(imageValue); err != nil {
			return fmt.Errorf("URL 图片地址不允许访问: %w", err)
		}
		return nil
	}

	base64Str := imageValue
	if idx := strings.Index(base64Str, ","); idx != -1 {
		base64Str = base64Str[idx+1:]
	}
	if _, err := base64.StdEncoding.DecodeString(base64Str); err != nil {
		return fmt.Errorf("base64 解码失败: %w", err)
	}
	return nil
}

// RecordAsyncImageSubmitLog records a usage log at task submission time.
// It returns the log ID so the task can update the log with actual data on completion.
func RecordAsyncImageSubmitLog(c *gin.Context, task *model.Task, imageReq *dto.AsyncImageRequest, relayInfo *relaycommon.RelayInfo) int {
	quota := relayInfo.PriceData.Quota

	model.UpdateUserUsedQuotaAndRequestCount(task.UserId, quota)
	model.UpdateChannelUsedQuota(task.ChannelId, quota)

	imageN := uint(1)
	if imageReq.N != nil {
		imageN = *imageReq.N
	}

	quality := strings.TrimSpace(imageReq.Quality)
	if quality == "" {
		quality = "standard"
	}

	var logContent []string
	if len(imageReq.Size) > 0 {
		logContent = append(logContent, fmt.Sprintf("大小 %s", imageReq.Size))
	}
	if len(quality) > 0 {
		logContent = append(logContent, fmt.Sprintf("品质 %s", quality))
	}
	if imageN > 0 {
		logContent = append(logContent, fmt.Sprintf("生成数量 %d", imageN))
	}
	logContent = append(logContent, fmt.Sprintf("异步任务 %s（已提交）", task.TaskID))

	other := make(map[string]interface{})
	other["model_ratio"] = relayInfo.PriceData.ModelRatio
	other["group_ratio"] = relayInfo.PriceData.GroupRatioInfo.GroupRatio
	other["model_price"] = relayInfo.PriceData.ModelPrice
	other["user_group_ratio"] = relayInfo.PriceData.GroupRatioInfo.GroupSpecialRatio
	other["async_task_id"] = task.TaskID
	other["request_path"] = c.Request.URL.Path
	other["per_call_billing"] = relayInfo.PriceData.UsePrice
	other["completion_ratio"] = ratio_setting.GetCompletionRatio(imageReq.Model)
	if relayInfo.TieredBillingSnapshot != nil {
		other["billing_mode"] = "tiered_expr"
		other["expr_b64"] = base64.StdEncoding.EncodeToString([]byte(relayInfo.TieredBillingSnapshot.ExprString))
		other["matched_tier"] = relayInfo.TieredBillingSnapshot.EstimatedTier
	}
	if relayInfo.IsModelMapped {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = relayInfo.UpstreamModelName
	}

	adminInfo := make(map[string]interface{})
	adminInfo["use_channel"] = []string{fmt.Sprintf("%d", task.ChannelId)}
	logOther := model.NewLogOther()
	logOther.MergePublic(other)
	logOther.MergeAdmin(adminInfo)
	AppendClientRequestAuditInfo(c, logOther)

	tokenName := ""
	if task.Properties.TokenId > 0 {
		if token, err := model.GetTokenById(task.Properties.TokenId); err == nil {
			tokenName = token.Name
		}
	}

	logId := model.RecordConsumeLog(c, task.UserId, model.RecordConsumeLogParams{
		ChannelId:         task.ChannelId,
		UpstreamRequestID: task.GetUpstreamTaskID(),
		PromptTokens:      0,
		CompletionTokens:  0,
		ModelName:         imageReq.Model,
		TokenName:         tokenName,
		Quota:             quota,
		Content:           []*common.Message{common.NewMessage(strings.Join(logContent, ", "))},
		TokenId:           task.Properties.TokenId,
		UseTimeSeconds:    0,
		IsStream:          false,
		Group:             task.Group,
		Other:             logOther,
	})

	task.PrivateData.SubmitLogID = logId
	return logId
}

// RecordAsyncGeminiSubmitLog records a usage log at Gemini task submission time.
// It returns the log ID so the task can update the log with actual data on completion.
func RecordAsyncGeminiSubmitLog(c *gin.Context, task *model.Task, modelName string, relayInfo *relaycommon.RelayInfo) int {
	quota := relayInfo.PriceData.Quota

	model.UpdateUserUsedQuotaAndRequestCount(task.UserId, quota)
	model.UpdateChannelUsedQuota(task.ChannelId, quota)

	logContent := fmt.Sprintf("Gemini 图片生成，异步任务 %s（已提交）", task.TaskID)

	other := make(map[string]interface{})
	other["model_ratio"] = relayInfo.PriceData.ModelRatio
	other["group_ratio"] = relayInfo.PriceData.GroupRatioInfo.GroupRatio
	other["model_price"] = relayInfo.PriceData.ModelPrice
	other["user_group_ratio"] = relayInfo.PriceData.GroupRatioInfo.GroupSpecialRatio
	other["async_task_id"] = task.TaskID
	other["request_path"] = "/async/v1beta/models/" + modelName + ":generateContent"
	other["per_call_billing"] = relayInfo.PriceData.UsePrice
	other["completion_ratio"] = ratio_setting.GetCompletionRatio(modelName)
	if relayInfo.TieredBillingSnapshot != nil {
		other["billing_mode"] = "tiered_expr"
		other["expr_b64"] = base64.StdEncoding.EncodeToString([]byte(relayInfo.TieredBillingSnapshot.ExprString))
		other["matched_tier"] = relayInfo.TieredBillingSnapshot.EstimatedTier
	}
	if relayInfo.IsModelMapped {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = relayInfo.UpstreamModelName
	}

	adminInfo := make(map[string]interface{})
	adminInfo["use_channel"] = []string{fmt.Sprintf("%d", task.ChannelId)}
	logOther := model.NewLogOther()
	logOther.MergePublic(other)
	logOther.MergeAdmin(adminInfo)
	AppendClientRequestAuditInfo(c, logOther)

	tokenName := ""
	if task.Properties.TokenId > 0 {
		if token, err := model.GetTokenById(task.Properties.TokenId); err == nil {
			tokenName = token.Name
		}
	}

	logId := model.RecordConsumeLog(c, task.UserId, model.RecordConsumeLogParams{
		ChannelId:         task.ChannelId,
		UpstreamRequestID: task.GetUpstreamTaskID(),
		PromptTokens:      0,
		CompletionTokens:  0,
		ModelName:         modelName,
		TokenName:         tokenName,
		Quota:             quota,
		Content:           []*common.Message{common.NewMessage(logContent)},
		TokenId:           task.Properties.TokenId,
		UseTimeSeconds:    0,
		IsStream:          false,
		Group:             task.Group,
		Other:             logOther,
	})

	task.PrivateData.SubmitLogID = logId
	return logId
}

func ProcessAsyncImageTask(ctx context.Context, task *model.Task) {
	// 失败时退还预扣额度；上游已报告 token 消耗（已计费）则不退，只看消耗不看返图
	defer func() {
		if task.Status == model.TaskStatusFailure {
			RefundFailedTaskQuotaByUpstreamUsage(ctx, task)
		}
	}()

	var asyncReq dto.AsyncImageRequest
	if err := task.GetData(&asyncReq); err != nil {
		logger.LogError(ctx, fmt.Sprintf("async_image: failed to parse task data: %v", err))
		task.Status = model.TaskStatusFailure
		task.FailReason = "解析任务数据失败"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	// Resolve reference image: download URL → base64 data URI for upstream
	var resolvedImage json.RawMessage
	if len(asyncReq.Image) > 0 {
		var imageStr string
		if err := common.Unmarshal(asyncReq.Image, &imageStr); err == nil {
			if strings.HasPrefix(imageStr, "http://") || strings.HasPrefix(imageStr, "https://") {
				mimeType, base64Data, err := GetImageFromUrlWithLimit(imageStr, AsyncImageMaxURLSizeMB)
				if err != nil {
					logger.LogError(ctx, fmt.Sprintf("async_image: download reference image failed: %v", err))
					task.Status = model.TaskStatusFailure
					task.FailReason = fmt.Sprintf("下载参考图片失败: %v", err)
					task.Progress = "100%"
					task.FinishTime = time.Now().Unix()
					_ = task.Update()
					return
				}
				resolved := fmt.Sprintf("data:%s;base64,%s", mimeType, base64Data)
				resolvedImage, _ = common.Marshal(resolved)
			} else {
				resolvedImage = asyncReq.Image
			}
		} else {
			resolvedImage = asyncReq.Image
		}
	}

	var resolvedImagesJSON json.RawMessage
	if len(asyncReq.Images) > 0 {
		resolvedImages := make([]string, 0, len(asyncReq.Images))
		for _, imgURL := range asyncReq.Images {
			if strings.HasPrefix(imgURL, "http://") || strings.HasPrefix(imgURL, "https://") {
				mimeType, base64Data, err := GetImageFromUrlWithLimit(imgURL, AsyncImageMaxURLSizeMB)
				if err != nil {
					logger.LogError(ctx, fmt.Sprintf("async_image: download reference image failed: %v", err))
					task.Status = model.TaskStatusFailure
					task.FailReason = fmt.Sprintf("下载参考图片失败: %v", err)
					task.Progress = "100%"
					task.FinishTime = time.Now().Unix()
					_ = task.Update()
					return
				}
				resolvedImages = append(resolvedImages, fmt.Sprintf("data:%s;base64,%s", mimeType, base64Data))
			} else {
				resolvedImages = append(resolvedImages, imgURL)
			}
		}
		resolvedImagesJSON, _ = common.Marshal(resolvedImages)
	}

	imageReq := newAsyncOpenAIImageRequest(&asyncReq, resolvedImage, resolvedImagesJSON)

	// Create a new gin context for async execution
	c := &gin.Context{
		Request: &http.Request{
			Method: "POST",
			Header: http.Header{
				"Content-Type": []string{"application/json"},
			},
			Body: http.NoBody,
		},
	}

	// Get username for logging
	username := ""
	if user, err := model.GetUserById(task.UserId, false); err == nil {
		username = user.Username
	}
	c.Set("username", username)

	channel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("async_image: failed to get channel: %v", err))
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("获取渠道信息失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	apiType, _ := common.ChannelType2APIType(channel.Type)
	key, keyIndex, keyErr := channel.GetNextEnabledKey()
	if keyErr != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("获取渠道密钥失败: %v", keyErr.Error())
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	upstreamModelName := ApplyModelMapping(imageReq.Model, channel.ModelMapping)
	isModelMapped := upstreamModelName != imageReq.Model

	relayMode := asyncOpenAIImageRelayMode(imageReq)
	relayInfo := &relaycommon.RelayInfo{
		UserId:     task.UserId,
		UserGroup:  common.GetContextKeyString(c, constant.ContextKeyUserGroup),
		UsingGroup: task.Group,
		Request:    imageReq,
		RelayMode:  relayMode,
		TaskRelayInfo: &relaycommon.TaskRelayInfo{
			PublicTaskID: task.TaskID,
		},
		OriginModelName: imageReq.Model,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:          channel.Type,
			ChannelId:            channel.Id,
			ChannelIsMultiKey:    channel.ChannelInfo.IsMultiKey,
			ChannelMultiKeyIndex: keyIndex,
			ChannelBaseUrl:       channel.GetBaseURL(),
			ApiType:              apiType,
			ApiVersion:           channel.Other,
			ApiKey:               key,
			UpstreamModelName:    upstreamModelName,
			IsModelMapped:        isModelMapped,
			ChannelOtherSettings: channel.GetOtherSettings(),
		},
	}
	relayInfo.RequestURLPath = asyncImageRequestURLPath(relayInfo.RelayMode, upstreamModelName)

	task.Status = model.TaskStatusInProgress
	task.StartTime = time.Now().Unix()
	task.Progress = "50%"
	_ = task.Update()

	if GetImageAdaptorFunc == nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = "内部错误：适配器未初始化"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	adaptor := GetImageAdaptorFunc(relayInfo.ApiType)
	if adaptor == nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("不支持的 API 类型: %d", relayInfo.ApiType)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}
	adaptor.Init(relayInfo)

	// Calculate price for billing
	if CalculatePriceFunc != nil {
		if priceData, err := CalculatePriceFunc(c, relayInfo); err == nil {
			relayInfo.PriceData = priceData
		}
	}

	upstreamImageReq := prepareAsyncOpenAIImageRequest(imageReq, relayInfo)
	relayInfo.Request = upstreamImageReq

	requestBody, requestBodyLen, err := buildAsyncOpenAIImageRequestBody(c, adaptor, relayInfo, upstreamImageReq)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("转换请求失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	logger.LogInfo(ctx, fmt.Sprintf("async_image: calling upstream with model=%s, baseUrl=%s, apiType=%d",
		relayInfo.ChannelMeta.UpstreamModelName, relayInfo.ChannelMeta.ChannelBaseUrl, relayInfo.ChannelMeta.ApiType))
	logger.LogInfo(ctx, fmt.Sprintf("async_image: request body length=%d bytes", requestBodyLen))

	resp, err := adaptor.DoRequest(c, relayInfo, requestBody)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("请求上游失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	httpResp := resp.(*http.Response)
	if httpResp.StatusCode != http.StatusOK {
		relayErr := RelayErrorHandler(ctx, httpResp, false)
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("上游返回错误: %s", relayErr.Error())
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	bodyBytes, err := io.ReadAll(httpResp.Body)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("读取响应失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	var imageResp dto.ImageResponse
	if err := common.Unmarshal(bodyBytes, &imageResp); err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("解析响应失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	promptTokens, completionTokens, tokenDetails, upstreamModelVersion := extractOpenAIImageUsage(bodyBytes)

	if len(imageResp.Data) == 0 {
		task.PrivateData.ErrorDetail = imageUpstreamUsageDetail(promptTokens, completionTokens)
		task.Status = model.TaskStatusFailure
		task.FailReason = "上游未返回图片数据"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	var uploadedURLs []string
	var resultData map[string]interface{}

	strategy := relayInfo.ChannelOtherSettings.ImageOutputStrategy
	if strategy == "" || strategy == dto.ImageOutputStrategyPassthrough {
		resultData = map[string]interface{}{"data": imageResp.Data}
	} else {
		// Apply the channel strategy and return URLs from the selected storage.
		for _, imgData := range imageResp.Data {
			if imgData.B64Json != "" {
				// Detect actual mime type from base64 data
				mimeType := detectImageMimeType(imgData.B64Json)
				publicURL, err := UploadBase64ImageWithOutputStrategy(mimeType, imgData.B64Json, strategy, task.Properties.RequestHost)
				if err != nil {
					logger.LogError(ctx, fmt.Sprintf("async_image: storage upload failed: %v", err))
					task.Status = model.TaskStatusFailure
					task.FailReason = fmt.Sprintf("上传图片到对象存储失败: %v", err)
					task.Progress = "100%"
					task.FinishTime = time.Now().Unix()
					_ = task.Update()
					return
				}
				uploadedURLs = append(uploadedURLs, publicURL)
			} else if imgData.Url != "" {
				// Download from the upstream URL and re-upload to selected storage.
				// Note: This downloads the generated image from upstream, not user input, so we use default limit
				mimeType, imageBytes, err := GetImageBytesFromUrl(imgData.Url)
				if err != nil {
					logger.LogError(ctx, fmt.Sprintf("async_image: download upstream image failed: %v", err))
					task.Status = model.TaskStatusFailure
					task.FailReason = fmt.Sprintf("下载上游图片失败: %v", err)
					task.Progress = "100%"
					task.FinishTime = time.Now().Unix()
					_ = task.Update()
					return
				}
				publicURL, err := UploadImageBytesWithOutputStrategy(ctx, mimeType, imageBytes, strategy, task.Properties.RequestHost)
				if err != nil {
					logger.LogError(ctx, fmt.Sprintf("async_image: storage upload failed: %v", err))
					task.Status = model.TaskStatusFailure
					task.FailReason = fmt.Sprintf("上传图片到对象存储失败: %v", err)
					task.Progress = "100%"
					task.FinishTime = time.Now().Unix()
					_ = task.Update()
					return
				}
				uploadedURLs = append(uploadedURLs, publicURL)
			}
		}
		resultData = map[string]interface{}{
			"urls": uploadedURLs,
		}
		if len(uploadedURLs) > 0 {
			task.PrivateData.ResultURL = uploadedURLs[0]
		}
	}

	task.SetData(resultData)
	task.Status = model.TaskStatusSuccess
	task.Progress = "100%"
	task.FinishTime = time.Now().Unix()
	_ = task.Update()

	// Use the frozen expression for tiered tasks and the existing ratio path otherwise.
	tokenDetails["generated_image_count"] = len(imageResp.Data)
	SettleAsyncImageTaskBilling(ctx, task, promptTokens, completionTokens, tokenDetails)

	// 零用量退款检查：仅在既无 token 用量又无返图时退款；正常返图但不回显 usage 的上游照常扣费
	RefundZeroUsageTaskQuota(ctx, task, promptTokens, completionTokens, len(imageResp.Data), "async_image")

	// Update submission-time log with actual completion data
	useTime := int(task.FinishTime - task.StartTime)
	actualImageCount := len(imageResp.Data)
	updateContent := buildAsyncImageCompleteContent(imageReq, actualImageCount, task.TaskID)
	otherUpdates := map[string]interface{}{
		"task_status":           "SUCCESS",
		"generated_image_count": actualImageCount,
	}
	if isModelMapped {
		otherUpdates["is_model_mapped"] = true
		otherUpdates["upstream_model_name"] = upstreamModelName
	}
	if upstreamModelVersion != "" {
		otherUpdates["upstream_model_version"] = upstreamModelVersion
	}
	for k, v := range tokenDetails {
		otherUpdates[k] = v
	}
	model.UpdateConsumeLogOnComplete(task.PrivateData.SubmitLogID, useTime, promptTokens, completionTokens, updateContent, otherUpdates)

	// Persist upstream model name on task properties
	task.Properties.UpstreamModelName = upstreamModelName
	_ = task.Update()

	logger.LogInfo(ctx, fmt.Sprintf("async_image: task %s completed, generated %d images", task.TaskID, actualImageCount))
}

// stripThoughtSignature removes thoughtSignature from all parts in a Gemini response.
// Gemini thinking models include a massive base64-encoded thoughtSignature in each part,
// which can be several megabytes and bloats the stored task data.
func stripThoughtSignature(geminiResp map[string]interface{}) {
	candidates, ok := geminiResp["candidates"].([]interface{})
	if !ok {
		return
	}
	for _, candidate := range candidates {
		candidateMap, ok := candidate.(map[string]interface{})
		if !ok {
			continue
		}
		content, ok := candidateMap["content"].(map[string]interface{})
		if !ok {
			continue
		}
		parts, ok := content["parts"].([]interface{})
		if !ok {
			continue
		}
		for _, part := range parts {
			if partMap, ok := part.(map[string]interface{}); ok {
				delete(partMap, "thoughtSignature")
			}
		}
	}
}

// detectImageMimeType decodes a prefix of the base64 string and uses
// http.DetectContentType to determine the actual image format. Falls back
// to "image/png" if detection fails or the data is too short.
func detectImageMimeType(b64 string) string {
	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(decoded) < 12 {
		return "image/png"
	}
	// SVG output is XML, which content sniffing reports as text/plain.
	if isSVGImageBytes(decoded) {
		return "image/svg+xml"
	}
	ct := http.DetectContentType(decoded[:512])
	if ct == "application/octet-stream" {
		return "image/png"
	}
	return ct
}

// ProcessUnifiedImageTask is the standalone async processor for the unified
// /async/v1/images/generations endpoint. It handles Gemini native image models
// independently from the legacy /async/v1beta path.
func ProcessUnifiedImageTask(ctx context.Context, task *model.Task, requestData ...map[string]interface{}) {
	defer func() {
		if r := recover(); r != nil {
			logger.LogError(ctx, fmt.Sprintf("unified_image: panic recovered: %v", r))
			task.Status = model.TaskStatusFailure
			task.FailReason = fmt.Sprintf("内部错误 (panic): %v", r)
			task.Progress = "100%"
			task.FinishTime = time.Now().Unix()
			_ = task.Update()
		}
		if task.Status == model.TaskStatusFailure {
			if task.Action == "generateContent" {
				SetGenerateContentRequestOmittedData(task, "failure")
				_ = task.Update()
			}
			RefundFailedTaskQuotaByUpstreamUsage(ctx, task)
		}
	}()

	// Create a new gin context for async execution
	c := &gin.Context{
		Request: &http.Request{
			Method: "POST",
			Header: http.Header{
				"Content-Type": []string{"application/json"},
			},
			Body: http.NoBody,
		},
	}

	username := ""
	if user, err := model.GetUserById(task.UserId, false); err == nil {
		username = user.Username
	}
	c.Set("username", username)

	task.Status = model.TaskStatusInProgress
	task.StartTime = time.Now().Unix()
	task.Progress = "50%"
	_ = task.Update()

	var requestBody map[string]interface{}
	if len(requestData) > 0 {
		requestBody = requestData[0]
	}
	if requestBody == nil {
		if err := task.GetData(&requestBody); err != nil {
			task.Status = model.TaskStatusFailure
			task.FailReason = fmt.Sprintf("解析请求数据失败: %v", err)
			task.Progress = "100%"
			task.FinishTime = time.Now().Unix()
			_ = task.Update()
			return
		}
	}
	if omitted, _ := requestBody["omitted"].(bool); omitted {
		task.Status = model.TaskStatusFailure
		task.FailReason = "任务请求数据已省略，无法重新处理"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	// Extract client-side params before forwarding to upstream
	delete(requestBody, "image_compression") // 丢弃已废弃的客户端参数，避免透传上游

	// Apply Gemini request normalization (set default role for first content)
	if contents, ok := requestBody["contents"].([]interface{}); ok && len(contents) > 0 {
		if firstContent, ok := contents[0].(map[string]interface{}); ok {
			if _, hasRole := firstContent["role"]; !hasRole {
				firstContent["role"] = "user"
			}
		}
	}

	jsonData, err := marshalGeminiGenerateContentRequest(requestBody)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = err.Error()
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	channel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("获取渠道信息失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	apiType, _ := common.ChannelType2APIType(channel.Type)
	key, keyIndex, keyErr := channel.GetNextEnabledKey()
	if keyErr != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("获取渠道密钥失败: %v", keyErr.Error())
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	upstreamModelName := ApplyModelMapping(task.Properties.OriginModelName, channel.ModelMapping)
	isModelMapped := upstreamModelName != task.Properties.OriginModelName

	relayInfo := &relaycommon.RelayInfo{
		UserId:          task.UserId,
		UserGroup:       common.GetContextKeyString(c, constant.ContextKeyUserGroup),
		UsingGroup:      task.Group,
		RelayMode:       relayconstant.RelayModeGemini,
		OriginModelName: task.Properties.OriginModelName,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:          channel.Type,
			ChannelId:            channel.Id,
			ChannelIsMultiKey:    channel.ChannelInfo.IsMultiKey,
			ChannelMultiKeyIndex: keyIndex,
			ChannelBaseUrl:       channel.GetBaseURL(),
			ApiType:              apiType,
			ApiVersion:           channel.Other,
			ApiKey:               key,
			UpstreamModelName:    upstreamModelName,
			IsModelMapped:        isModelMapped,
			ChannelOtherSettings: channel.GetOtherSettings(),
		},
	}

	if GetGeminiAdaptorFunc == nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = "内部错误：Gemini 适配器未初始化"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	adaptor := GetGeminiAdaptorFunc(relayInfo.ApiType)
	if adaptor == nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("不支持的 API 类型: %d", relayInfo.ApiType)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}
	adaptor.Init(relayInfo)

	// Calculate price for billing
	if CalculatePriceFunc != nil {
		if priceData, err := CalculatePriceFunc(c, relayInfo); err == nil {
			relayInfo.PriceData = priceData
		}
	}

	logger.LogInfo(ctx, fmt.Sprintf("unified_image: calling upstream model=%s, baseUrl=%s, apiType=%d",
		relayInfo.ChannelMeta.UpstreamModelName, relayInfo.ChannelMeta.ChannelBaseUrl, relayInfo.ChannelMeta.ApiType))
	logger.LogInfo(ctx, fmt.Sprintf("unified_image: request body length=%d bytes", len(jsonData)))

	resp, err := adaptor.DoRequest(c, relayInfo, bytes.NewReader(jsonData))
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("unified_image: upstream request failed: %v", err))
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("请求上游失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	httpResp := resp.(*http.Response)
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(httpResp.Body)
		logger.LogError(ctx, fmt.Sprintf("unified_image: upstream error status=%d, body=%s", httpResp.StatusCode, string(bodyBytes)))
		relayErr := RelayErrorHandler(ctx, httpResp, false)
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("上游返回错误: %s", relayErr.Error())
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	bodyBytes, err := io.ReadAll(httpResp.Body)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("读取响应失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	var geminiResp map[string]interface{}
	if err := common.Unmarshal(bodyBytes, &geminiResp); err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("解析响应失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	// Preserve modality and cache facts consistently across Gemini image entrances.
	promptTokens, completionTokens, tokenDetails := extractGeminiUsage(geminiResp)

	// Strip thoughtSignature before storing
	stripThoughtSignature(geminiResp)

	strategy := relayInfo.ChannelOtherSettings.ImageOutputStrategy
	// Extract images from Gemini response and apply the channel output strategy.
	var uploadedURLs []string
	imageCount := 0
	if candidates, ok := geminiResp["candidates"].([]interface{}); ok && len(candidates) > 0 {
		for _, candidate := range candidates {
			if candidateMap, ok := candidate.(map[string]interface{}); ok {
				if content, ok := candidateMap["content"].(map[string]interface{}); ok {
					if parts, ok := content["parts"].([]interface{}); ok {
						filteredParts := make([]interface{}, 0, len(parts))
						for _, part := range parts {
							partMap, _ := part.(map[string]interface{})
							if partMap == nil {
								filteredParts = append(filteredParts, part)
								continue
							}
							isThought, _ := partMap["thought"].(bool)
							if isThought {
								continue
							}
							if inlineData, ok := partMap["inlineData"].(map[string]interface{}); ok {
								if base64Data, ok := inlineData["data"].(string); ok {
									if strategy == "" || strategy == dto.ImageOutputStrategyPassthrough {
										imageCount++
										filteredParts = append(filteredParts, part)
										continue
									}
									mimeType := "image/png"
									if mt, ok := inlineData["mimeType"].(string); ok {
										mimeType = mt
									}
									publicURL, err := UploadBase64ImageWithOutputStrategy(mimeType, base64Data, strategy, task.Properties.RequestHost)
									if err != nil {
										logger.LogError(ctx, fmt.Sprintf("unified_image: storage upload failed: %v", err))
										task.Status = model.TaskStatusFailure
										task.FailReason = fmt.Sprintf("上传图片到对象存储失败: %v", err)
										task.Progress = "100%"
										task.FinishTime = time.Now().Unix()
										_ = task.Update()
										return
									}
									imageCount++
									uploadedURLs = append(uploadedURLs, publicURL)
									delete(partMap, "inlineData")
									partMap["imageUrl"] = publicURL
								}
							}
							filteredParts = append(filteredParts, part)
						}
						content["parts"] = filteredParts
					}
				}
			}
		}
	}

	if imageCount == 0 {
		task.PrivateData.ErrorDetail = imageUpstreamUsageDetail(promptTokens, completionTokens)
		task.Status = model.TaskStatusFailure
		task.FailReason = "上游未返回图片数据"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	// Store result with standard urls format for fetch
	resultData := map[string]interface{}{
		"urls": uploadedURLs,
	}
	if strategy == "" || strategy == dto.ImageOutputStrategyPassthrough {
		resultData = geminiResp
	}
	task.SetData(resultData)
	if len(uploadedURLs) > 0 {
		task.PrivateData.ResultURL = uploadedURLs[0]
	}
	task.Status = model.TaskStatusSuccess
	task.Progress = "100%"
	task.FinishTime = time.Now().Unix()
	_ = task.Update()

	// Settle billing with actual token usage (tiered_expr or per-token models)
	if tokenDetails == nil {
		tokenDetails = make(map[string]interface{})
	}
	tokenDetails["generated_image_count"] = imageCount
	SettleAsyncImageTaskBilling(ctx, task, promptTokens, completionTokens, tokenDetails)

	// 零用量退款检查：仅在既无 token 用量又无返图时退款；正常返图但不回显 usage 的上游照常扣费
	RefundZeroUsageTaskQuota(ctx, task, promptTokens, completionTokens, imageCount, "unified_image")

	// Update submission-time log with actual completion data
	useTime := int(task.FinishTime - task.StartTime)
	updateContent := fmt.Sprintf("统一图片生成，生成 %d 张图片，异步任务 %s（已完成）", imageCount, task.TaskID)
	otherUpdates := map[string]interface{}{
		"task_status":           "SUCCESS",
		"generated_image_count": imageCount,
	}
	for k, v := range tokenDetails {
		otherUpdates[k] = v
	}
	if isModelMapped {
		otherUpdates["is_model_mapped"] = true
		otherUpdates["upstream_model_name"] = upstreamModelName
	}
	if modelVersion, ok := geminiResp["modelVersion"].(string); ok && modelVersion != "" {
		otherUpdates["upstream_model_version"] = modelVersion
	}
	model.UpdateConsumeLogOnComplete(task.PrivateData.SubmitLogID, useTime, promptTokens, completionTokens, updateContent, otherUpdates)

	// Persist upstream model info on task properties
	task.Properties.UpstreamModelName = upstreamModelName
	_ = task.Update()
}

type GeminiFileDataOptions struct {
	Enabled       bool
	downloadImage func(string, int) (string, string, error)
}

type GenerateImageInputPreparation struct {
	ClientFormat   string
	UpstreamFormat string
	Conversion     string
	Fallback       string
	ImageCount     int
	InputBytes     int64
	Download       time.Duration
	Decode         time.Duration
	StorageWrite   time.Duration
	Total          time.Duration
}

type geminiPreparedImagePart struct {
	part           map[string]interface{}
	clientFormat   string
	upstreamFormat string
	conversion     string
	fallback       string
	inputBytes     int64
	download       time.Duration
	decode         time.Duration
	storageWrite   time.Duration
}

// ConvertAsyncImageToGeminiNative preserves the legacy converter contract: URLs
// are downloaded and every image is sent upstream as inlineData.
func ConvertAsyncImageToGeminiNative(ctx context.Context, asyncReq *dto.AsyncImageRequest) (map[string]interface{}, error) {
	inputs := make([]dto.GenerateImageInput, 0, len(asyncReq.Images)+1)
	if len(asyncReq.Image) > 0 {
		var imageValue string
		if err := common.Unmarshal(asyncReq.Image, &imageValue); err == nil {
			inputs = append(inputs, dto.GenerateImageInput{Value: &imageValue})
		} else {
			var imageObject struct {
				B64JSON string `json:"b64_json"`
			}
			if err := common.Unmarshal(asyncReq.Image, &imageObject); err == nil && imageObject.B64JSON != "" {
				inputs = append(inputs, dto.GenerateImageInput{InlineData: &dto.GenerateImageInlineData{
					MimeType: "image/png",
					Data:     imageObject.B64JSON,
				}})
			}
		}
	}
	for _, imageValue := range asyncReq.Images {
		value := imageValue
		inputs = append(inputs, dto.GenerateImageInput{Value: &value})
	}
	nativeReq, _, err := PrepareGenerateImageGeminiNative(ctx, asyncReq, inputs, GeminiFileDataOptions{})
	return nativeReq, err
}

// PrepareGenerateImageGeminiNative converts the unified image inputs according
// to the selected channel's declared fileData capability.
func PrepareGenerateImageGeminiNative(
	ctx context.Context,
	asyncReq *dto.AsyncImageRequest,
	inputs []dto.GenerateImageInput,
	options GeminiFileDataOptions,
) (map[string]interface{}, GenerateImageInputPreparation, error) {
	startedAt := time.Now()
	preparation := GenerateImageInputPreparation{
		ClientFormat:   "none",
		UpstreamFormat: "none",
		Conversion:     "passthrough",
		Fallback:       "none",
		ImageCount:     len(inputs),
	}
	parts := []interface{}{map[string]interface{}{"text": asyncReq.Prompt}}
	clientFormats := make(map[string]struct{})
	upstreamFormats := make(map[string]struct{})
	conversions := make(map[string]struct{})
	fallbacks := make(map[string]struct{})

	for i, input := range inputs {
		prepared, err := prepareGeminiImageInput(ctx, input, options)
		if err != nil {
			preparation.Total = time.Since(startedAt)
			return nil, preparation, fmt.Errorf("images[%d]: %w", i, err)
		}
		parts = append(parts, prepared.part)
		clientFormats[prepared.clientFormat] = struct{}{}
		upstreamFormats[prepared.upstreamFormat] = struct{}{}
		conversions[prepared.conversion] = struct{}{}
		if prepared.fallback != "none" {
			fallbacks[prepared.fallback] = struct{}{}
		}
		preparation.InputBytes += prepared.inputBytes
		preparation.Download += prepared.download
		preparation.Decode += prepared.decode
		preparation.StorageWrite += prepared.storageWrite
	}

	preparation.ClientFormat = summarizeGenerateImageInputValues(clientFormats, "none")
	preparation.UpstreamFormat = summarizeGenerateImageInputValues(upstreamFormats, "none")
	preparation.Conversion = summarizeGenerateImageInputValues(conversions, "passthrough")
	preparation.Fallback = summarizeGenerateImageInputValues(fallbacks, "none")
	preparation.Total = time.Since(startedAt)
	nativeReq := buildGeminiNativeImageRequest(asyncReq, parts)
	if err := ValidateGeminiGenerateContentRequestSize(nativeReq); err != nil {
		return nil, preparation, err
	}
	return nativeReq, preparation, nil
}

func prepareGeminiImageInput(ctx context.Context, input dto.GenerateImageInput, options GeminiFileDataOptions) (geminiPreparedImagePart, error) {
	if input.FileData != nil {
		mimeType := normalizeGenerateImageMIMEType(input.FileData.MimeType)
		fileURI := strings.TrimSpace(input.FileData.FileURI)
		if options.Enabled {
			return geminiPreparedImagePart{
				part:           geminiFileDataPart(mimeType, fileURI),
				clientFormat:   "file_data",
				upstreamFormat: "file_data",
				conversion:     "passthrough",
				fallback:       "none",
			}, nil
		}
		return downloadGeminiImageToInline(fileURI, mimeType, "file_data", "none", options.downloadImage)
	}

	if input.Value != nil {
		value := strings.TrimSpace(*input.Value)
		if isHTTPImageURL(value) {
			if options.Enabled {
				if mimeType := inferImageMIMETypeFromURL(value); mimeType != "" {
					return geminiPreparedImagePart{
						part:           geminiFileDataPart(mimeType, value),
						clientFormat:   "legacy_url",
						upstreamFormat: "file_data",
						conversion:     "passthrough",
						fallback:       "none",
					}, nil
				}
				return downloadGeminiImageToInline(value, "", "legacy_url", "mime_unknown", options.downloadImage)
			}
			return downloadGeminiImageToInline(value, "", "legacy_url", "none", options.downloadImage)
		}
		mimeType := "image/png"
		base64Data := value
		if strings.HasPrefix(value, "data:") {
			mimeType, base64Data = parseDataURI(value)
			if mimeType == "" || base64Data == "" {
				return geminiPreparedImagePart{}, fmt.Errorf("invalid data URL")
			}
		}
		return prepareGeminiBase64Input(ctx, mimeType, base64Data, "legacy_base64", options)
	}

	if input.InlineData != nil {
		return prepareGeminiBase64Input(
			ctx,
			normalizeGenerateImageMIMEType(input.InlineData.MimeType),
			strings.TrimSpace(input.InlineData.Data),
			"inline_data",
			options,
		)
	}
	return geminiPreparedImagePart{}, fmt.Errorf("image input is empty")
}

func prepareGeminiBase64Input(ctx context.Context, mimeType, base64Data, clientFormat string, options GeminiFileDataOptions) (geminiPreparedImagePart, error) {
	if !options.Enabled {
		return geminiPreparedImagePart{
			part:           geminiInlineDataPart(mimeType, base64Data),
			clientFormat:   clientFormat,
			upstreamFormat: "inline_data",
			conversion:     "passthrough",
			fallback:       "none",
			inputBytes:     int64(base64.StdEncoding.DecodedLen(len(base64Data))),
		}, nil
	}

	decodeStartedAt := time.Now()
	raw, err := base64.StdEncoding.DecodeString(base64Data)
	decodeDuration := time.Since(decodeStartedAt)
	if err != nil {
		return geminiPreparedImagePart{}, fmt.Errorf("base64 decode failed: %w", err)
	}

	writeStartedAt := time.Now()
	attachment, storeErr := StoreTemporaryInputAttachmentToR2(
		ctx,
		bytes.NewReader(raw),
		"image."+temporaryInputExtensionForMIME(mimeType),
	)
	writeDuration := time.Since(writeStartedAt)
	if storeErr == nil {
		return geminiPreparedImagePart{
			part:           geminiFileDataPart(attachment.ContentType, attachment.URL),
			clientFormat:   clientFormat,
			upstreamFormat: "file_data",
			conversion:     "r2_to_file_data",
			fallback:       "none",
			inputBytes:     int64(len(raw)),
			decode:         decodeDuration,
			storageWrite:   writeDuration,
		}, nil
	}

	if errors.Is(storeErr, ErrTemporaryInputEmpty) || errors.Is(storeErr, ErrTemporaryInputTooLarge) {
		return geminiPreparedImagePart{}, storeErr
	}
	return geminiPreparedImagePart{
		part:           geminiInlineDataPart(mimeType, base64Data),
		clientFormat:   clientFormat,
		upstreamFormat: "inline_data",
		conversion:     "passthrough",
		fallback:       "storage_error",
		inputBytes:     int64(len(raw)),
		decode:         decodeDuration,
		storageWrite:   writeDuration,
	}, nil
}

func downloadGeminiImageToInline(
	fileURI, declaredMIMEType, clientFormat, fallback string,
	downloadImage func(string, int) (string, string, error),
) (geminiPreparedImagePart, error) {
	if downloadImage == nil {
		downloadImage = GetImageFromUrlWithLimit
	}
	downloadStartedAt := time.Now()
	mimeType, base64Data, err := downloadImage(fileURI, AsyncImageMaxURLSizeMB)
	downloadDuration := time.Since(downloadStartedAt)
	if err != nil {
		var urlError *url.Error
		if errors.As(err, &urlError) {
			return geminiPreparedImagePart{}, fmt.Errorf("download reference image failed during %s: %v", urlError.Op, urlError.Err)
		}
		return geminiPreparedImagePart{}, fmt.Errorf("download reference image failed: %w", err)
	}
	mimeType = normalizeGenerateImageMIMEType(mimeType)
	if declaredMIMEType != "" && !sameGenerateImageMIMEType(declaredMIMEType, mimeType) {
		return geminiPreparedImagePart{}, fmt.Errorf("downloaded image MIME type %s does not match declared MIME type %s", mimeType, declaredMIMEType)
	}
	return geminiPreparedImagePart{
		part:           geminiInlineDataPart(mimeType, base64Data),
		clientFormat:   clientFormat,
		upstreamFormat: "inline_data",
		conversion:     "download_to_inline",
		fallback:       fallback,
		inputBytes:     int64(base64.StdEncoding.DecodedLen(len(base64Data))),
		download:       downloadDuration,
	}, nil
}

func geminiInlineDataPart(mimeType, data string) map[string]interface{} {
	return map[string]interface{}{
		"inlineData": map[string]interface{}{
			"mimeType": mimeType,
			"data":     data,
		},
	}
}

func geminiFileDataPart(mimeType, fileURI string) map[string]interface{} {
	return map[string]interface{}{
		"fileData": map[string]interface{}{
			"mimeType": mimeType,
			"fileUri":  fileURI,
		},
	}
}

func inferImageMIMETypeFromURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	switch strings.ToLower(path.Ext(parsed.Path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".heic":
		return "image/heic"
	case ".heif":
		return "image/heif"
	case ".avif":
		return "image/avif"
	default:
		return ""
	}
}

func temporaryInputExtensionForMIME(mimeType string) string {
	switch normalizeGenerateImageMIMEType(mimeType) {
	case "image/jpeg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	case "image/bmp":
		return "bmp"
	case "image/tiff":
		return "tiff"
	case "image/heic":
		return "heic"
	case "image/heif":
		return "heif"
	case "image/avif":
		return "avif"
	default:
		return "png"
	}
}

func normalizeGenerateImageMIMEType(value string) string {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(value))
	if err != nil {
		return strings.ToLower(strings.TrimSpace(value))
	}
	mediaType = strings.ToLower(mediaType)
	if mediaType == "image/jpg" {
		return "image/jpeg"
	}
	return mediaType
}

func sameGenerateImageMIMEType(first, second string) bool {
	return normalizeGenerateImageMIMEType(first) == normalizeGenerateImageMIMEType(second)
}

func summarizeGenerateImageInputValues(values map[string]struct{}, emptyValue string) string {
	if len(values) == 0 {
		return emptyValue
	}
	if len(values) > 1 {
		return "mixed"
	}
	for value := range values {
		return value
	}
	return emptyValue
}

func buildGeminiNativeImageRequest(asyncReq *dto.AsyncImageRequest, parts []interface{}) map[string]interface{} {
	imageConfig := map[string]interface{}{}
	if asyncReq.AspectRatio != "" {
		imageConfig["aspectRatio"] = asyncReq.AspectRatio
	}
	if asyncReq.Size != "" {
		size := strings.ToUpper(strings.TrimSpace(asyncReq.Size))
		switch size {
		case "1K", "2K", "4K":
			imageConfig["imageSize"] = size
		default:
			if strings.Contains(size, ":") && asyncReq.AspectRatio == "" {
				imageConfig["aspectRatio"] = size
			}
		}
	}
	modalities := asyncReq.ResponseModalities
	if len(modalities) == 0 {
		modalities = []string{"TEXT", "IMAGE"}
	}
	generationConfig := map[string]interface{}{
		"responseModalities": modalities,
	}
	if asyncReq.MediaResolution != "" {
		generationConfig["mediaResolution"] = asyncReq.MediaResolution
	}
	if len(imageConfig) > 0 {
		generationConfig["imageConfig"] = imageConfig
	}
	thinkingConfig := map[string]interface{}{}
	if asyncReq.ThinkingLevel != nil {
		thinkingLevel := strings.TrimSpace(*asyncReq.ThinkingLevel)
		if thinkingLevel != "" {
			thinkingConfig["thinkingLevel"] = thinkingLevel
		}
	}
	if asyncReq.IncludeThoughts != nil {
		thinkingConfig["includeThoughts"] = *asyncReq.IncludeThoughts
	}
	if len(thinkingConfig) > 0 {
		generationConfig["thinkingConfig"] = thinkingConfig
	}

	return map[string]interface{}{
		"contents": []interface{}{
			map[string]interface{}{
				"role":  "user",
				"parts": parts,
			},
		},
		"generationConfig": generationConfig,
	}
}

// parseDataURI extracts mimeType and base64 data from a data URI string.
func parseDataURI(uri string) (mimeType, data string) {
	if !strings.HasPrefix(uri, "data:") {
		return "", ""
	}
	uri = uri[5:]
	sepIdx := strings.Index(uri, ";")
	if sepIdx < 0 {
		return "", ""
	}
	mimeType = uri[:sepIdx]
	rest := uri[sepIdx+1:]
	if !strings.HasPrefix(rest, "base64,") {
		return "", ""
	}
	data = rest[7:]
	return
}

// sizeToAspectRatio converts OpenAI size strings to Gemini aspectRatio format.
func sizeToAspectRatio(size string) string {
	switch size {
	case "1024x1024", "512x512", "256x256":
		return "1:1"
	case "1536x1024":
		return "3:2"
	case "1024x1536":
		return "2:3"
	case "1024x1792":
		return "9:16"
	case "1792x1024":
		return "16:9"
	default:
		return ""
	}
}

func buildAsyncImageCompleteContent(imageReq *dto.ImageRequest, actualImageCount int, taskID string) string {
	quality := "standard"
	if imageReq.Quality == "hd" {
		quality = "hd"
	}
	var parts []string
	if len(imageReq.Size) > 0 {
		parts = append(parts, fmt.Sprintf("大小 %s", imageReq.Size))
	}
	parts = append(parts, fmt.Sprintf("品质 %s", quality))
	parts = append(parts, fmt.Sprintf("生成 %d 张图片", actualImageCount))
	parts = append(parts, fmt.Sprintf("异步任务 %s（已完成）", taskID))
	return strings.Join(parts, ", ")
}

func ProcessAsyncGeminiTask(ctx context.Context, task *model.Task, requestData ...map[string]interface{}) {
	// 失败时退还预扣额度；上游已报告 token 消耗（已计费）则不退，只看消耗不看返图
	defer func() {
		if task.Status == model.TaskStatusFailure {
			SetGenerateContentRequestOmittedData(task, "failure")
			_ = task.Update()
			RefundFailedTaskQuotaByUpstreamUsage(ctx, task)
		}
	}()

	// Create a new gin context for async execution
	c := &gin.Context{
		Request: &http.Request{
			Method: "POST",
			Header: http.Header{
				"Content-Type": []string{"application/json"},
			},
			Body: http.NoBody,
		},
	}

	// Get username for logging
	username := ""
	if user, err := model.GetUserById(task.UserId, false); err == nil {
		username = user.Username
	}
	c.Set("username", username)

	task.Status = model.TaskStatusInProgress
	task.StartTime = time.Now().Unix()
	task.Progress = "50%"
	_ = task.Update()

	var requestBody map[string]interface{}
	if len(requestData) > 0 {
		requestBody = requestData[0]
	}
	if requestBody == nil {
		if err := task.GetData(&requestBody); err != nil {
			task.Status = model.TaskStatusFailure
			task.FailReason = fmt.Sprintf("解析请求数据失败: %v", err)
			task.Progress = "100%"
			task.FinishTime = time.Now().Unix()
			_ = task.Update()
			return
		}
	}
	if omitted, _ := requestBody["omitted"].(bool); omitted {
		task.Status = model.TaskStatusFailure
		task.FailReason = "任务请求数据已省略，无法重新处理"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	// Extract client-side params before forwarding to upstream
	delete(requestBody, "image_compression") // 丢弃已废弃的客户端参数，避免透传上游

	// Apply Gemini request normalization (set default role for first content)
	if contents, ok := requestBody["contents"].([]interface{}); ok && len(contents) > 0 {
		if firstContent, ok := contents[0].(map[string]interface{}); ok {
			if _, hasRole := firstContent["role"]; !hasRole {
				firstContent["role"] = "user"
				logger.LogInfo(ctx, fmt.Sprintf("async_gemini: set default role=user for first content"))
			}
		}
	} else {
		logger.LogError(ctx, fmt.Sprintf("async_gemini: failed to normalize contents, type=%T", requestBody["contents"]))
	}

	jsonData, err := marshalGeminiGenerateContentRequest(requestBody)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = err.Error()
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	logger.LogDebug(ctx, "async_gemini: request body after normalization: %s", string(jsonData))

	channel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("获取渠道信息失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	apiType, _ := common.ChannelType2APIType(channel.Type)
	key, keyIndex, keyErr := channel.GetNextEnabledKey()
	if keyErr != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("获取渠道密钥失败: %v", keyErr.Error())
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	upstreamModelName := ApplyModelMapping(task.Properties.OriginModelName, channel.ModelMapping)
	isModelMapped := upstreamModelName != task.Properties.OriginModelName

	relayInfo := &relaycommon.RelayInfo{
		UserId:          task.UserId,
		UserGroup:       common.GetContextKeyString(c, constant.ContextKeyUserGroup),
		UsingGroup:      task.Group,
		RelayMode:       relayconstant.RelayModeGemini,
		OriginModelName: task.Properties.OriginModelName,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:          channel.Type,
			ChannelId:            channel.Id,
			ChannelIsMultiKey:    channel.ChannelInfo.IsMultiKey,
			ChannelMultiKeyIndex: keyIndex,
			ChannelBaseUrl:       channel.GetBaseURL(),
			ApiType:              apiType,
			ApiVersion:           channel.Other,
			ApiKey:               key,
			UpstreamModelName:    upstreamModelName,
			IsModelMapped:        isModelMapped,
			ChannelOtherSettings: channel.GetOtherSettings(),
		},
	}

	if GetGeminiAdaptorFunc == nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = "内部错误：Gemini 适配器未初始化"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	adaptor := GetGeminiAdaptorFunc(relayInfo.ApiType)
	if adaptor == nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("不支持的 API 类型: %d", relayInfo.ApiType)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}
	adaptor.Init(relayInfo)

	// Calculate price for billing
	if CalculatePriceFunc != nil {
		if priceData, err := CalculatePriceFunc(c, relayInfo); err == nil {
			relayInfo.PriceData = priceData
		}
	}

	// Debug: log request details
	logger.LogInfo(ctx, fmt.Sprintf("async_gemini: calling upstream with model=%s, baseUrl=%s, apiType=%d",
		relayInfo.ChannelMeta.UpstreamModelName, relayInfo.ChannelMeta.ChannelBaseUrl, relayInfo.ChannelMeta.ApiType))
	logger.LogInfo(ctx, fmt.Sprintf("async_gemini: request body length=%d bytes", len(jsonData)))

	httpResp, relayErr, err := doGenerateImageRequestWithStatusRetry(ctx, task, func() (any, error) {
		return adaptor.DoRequest(c, relayInfo, bytes.NewReader(jsonData))
	})
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("async_gemini: DoRequest failed: %v", err))
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("请求上游失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	defer httpResp.Body.Close()

	if relayErr != nil {
		logger.LogError(ctx, fmt.Sprintf("async_gemini: upstream error status=%d: %s", httpResp.StatusCode, relayErr.Error()))
		failGenerateImageTaskWithRelayError(task, relayErr, httpResp.Header)
		return
	}

	bodyBytes, err := io.ReadAll(httpResp.Body)
	if err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("读取响应失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	var geminiResp map[string]interface{}
	if err := common.Unmarshal(bodyBytes, &geminiResp); err != nil {
		task.Status = model.TaskStatusFailure
		task.FailReason = fmt.Sprintf("解析响应失败: %v", err)
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	// Preserve modality and cache facts consistently across Gemini image entrances.
	promptTokens, completionTokens, tokenDetails := extractGeminiUsage(geminiResp)

	// Strip thoughtSignature from parts before storing (it can be megabytes of base64)
	stripThoughtSignature(geminiResp)

	strategy := relayInfo.ChannelOtherSettings.ImageOutputStrategy
	// Strip thought parts and apply the channel output strategy.
	// Thought parts (text + images) are internal model artifacts — discard them.
	var firstImageURL string
	imageCount := 0
	if candidates, ok := geminiResp["candidates"].([]interface{}); ok && len(candidates) > 0 {
		for _, candidate := range candidates {
			if candidateMap, ok := candidate.(map[string]interface{}); ok {
				if content, ok := candidateMap["content"].(map[string]interface{}); ok {
					if parts, ok := content["parts"].([]interface{}); ok {
						filteredParts := make([]interface{}, 0, len(parts))
						for _, part := range parts {
							partMap, _ := part.(map[string]interface{})
							if partMap == nil {
								filteredParts = append(filteredParts, part)
								continue
							}
							// Discard all thought parts (text and images)
							isThought, _ := partMap["thought"].(bool)
							if isThought {
								continue
							}
							// Upload the final image to the selected storage.
							if inlineData, ok := partMap["inlineData"].(map[string]interface{}); ok {
								if base64Data, ok := inlineData["data"].(string); ok {
									if strategy == "" || strategy == dto.ImageOutputStrategyPassthrough {
										imageCount++
										filteredParts = append(filteredParts, part)
										continue
									}
									mimeType := "image/png"
									if mt, ok := inlineData["mimeType"].(string); ok {
										mimeType = mt
									}
									publicURL, err := UploadBase64ImageWithOutputStrategy(mimeType, base64Data, strategy, task.Properties.RequestHost)
									if err != nil {
										logger.LogError(ctx, fmt.Sprintf("async_gemini: storage upload failed: %v", err))
										task.Status = model.TaskStatusFailure
										task.FailReason = fmt.Sprintf("上传图片到对象存储失败: %v", err)
										task.Progress = "100%"
										task.FinishTime = time.Now().Unix()
										_ = task.Update()
										return
									}
									imageCount++
									delete(partMap, "inlineData")
									partMap["imageUrl"] = publicURL
									if firstImageURL == "" {
										firstImageURL = publicURL
									}
								}
							}
							filteredParts = append(filteredParts, part)
						}
						content["parts"] = filteredParts
					}
				}
			}
		}
	}

	if imageCount == 0 {
		// 与其余生图平台对齐：无图即判失败；退不退款由 defer 按上游消耗决定
		task.PrivateData.ErrorDetail = imageUpstreamUsageDetail(promptTokens, completionTokens)
		task.Status = model.TaskStatusFailure
		task.FailReason = "上游未返回图片数据"
		task.Progress = "100%"
		task.FinishTime = time.Now().Unix()
		_ = task.Update()
		return
	}

	task.SetData(geminiResp)
	if firstImageURL != "" {
		task.PrivateData.ResultURL = firstImageURL
	}
	task.Status = model.TaskStatusSuccess
	task.Progress = "100%"
	task.FinishTime = time.Now().Unix()
	_ = task.Update()

	// Update submission-time log with actual completion data
	useTime := int(task.FinishTime - task.StartTime)
	updateContent := fmt.Sprintf("Gemini 图片生成，生成 %d 张图片，异步任务 %s（已完成）", imageCount, task.TaskID)
	otherUpdates := map[string]interface{}{
		"task_status":           "SUCCESS",
		"generated_image_count": imageCount,
		"admin_info":            imageTaskAdminInfo(task),
	}
	for k, v := range tokenDetails {
		otherUpdates[k] = v
	}
	if isModelMapped {
		otherUpdates["is_model_mapped"] = true
		otherUpdates["upstream_model_name"] = upstreamModelName
	}
	// Record actual model version from upstream Gemini response
	if modelVersion, ok := geminiResp["modelVersion"].(string); ok && modelVersion != "" {
		otherUpdates["upstream_model_version"] = modelVersion
	}
	model.UpdateConsumeLogOnComplete(task.PrivateData.SubmitLogID, useTime, promptTokens, completionTokens, updateContent, otherUpdates)

	// Persist upstream model name on task properties
	task.Properties.UpstreamModelName = upstreamModelName
	_ = task.Update()

	// Settle billing with actual token usage (tiered_expr or per-token models)
	if tokenDetails == nil {
		tokenDetails = make(map[string]interface{})
	}
	tokenDetails["generated_image_count"] = imageCount
	SettleAsyncImageTaskBilling(ctx, task, promptTokens, completionTokens, tokenDetails)

	// 零用量退款检查：仅在既无 token 用量又无返图时退款；正常返图但不回显 usage 的上游照常扣费
	RefundZeroUsageTaskQuota(ctx, task, promptTokens, completionTokens, imageCount, "async_gemini")

	logger.LogInfo(ctx, fmt.Sprintf("async_gemini: task %s completed, generated %d images, tokens: p=%d c=%d", task.TaskID, imageCount, promptTokens, completionTokens))
}
