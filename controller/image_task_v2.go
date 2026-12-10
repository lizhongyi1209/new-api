package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

const (
	imageTaskV2Object         = "image.task"
	imageTaskV2MaxBatch       = 50
	imageTaskV2MaxMetadata    = 16
	imageTaskV2MetadataKeyMax = 64
	imageTaskV2MetadataValMax = 512
	imageTaskV2IdemKeyMax     = 128
	imageTaskV2PollSeconds    = "3"
)

// Model families of /v2/images. Each family owns one provider_options key.
const (
	imageFamilyGemini     = "gemini"
	imageFamilyOpenAI     = "openai"
	imageFamilySeedream   = "seedream"
	imageFamilyMidjourney = "midjourney"
	imageFamilyMiniMax    = "minimax"
)

// imageTaskV2Fields lists the members each object of a v2 request may carry;
// anything else is rejected so a misspelled parameter never fails silently.
var imageTaskV2Fields = map[string][]string{
	"":                          {"model", "prompt", "task", "n", "images", "resolution", "aspect_ratio", "size", "quality", "output", "provider_options", "metadata"},
	"images[]":                  {"url", "data", "mime_type", "reference_type"},
	"output":                    {"format", "compression", "background"},
	"provider_options":          {imageFamilyGemini, imageFamilyOpenAI, imageFamilySeedream, imageFamilyMiniMax},
	"provider_options.gemini":   {"response_modalities", "media_resolution", "thinking_level", "include_thoughts", "google_search", "search_types"},
	"provider_options.openai":   {"moderation", "input_fidelity", "complexity", "mask", "markup", "frame_count", "frame_duration_ms"},
	"provider_options.seedream": {"watermark", "layer_decomposition"},
	"provider_options.minimax":  {"watermark", "disable_prompt_enhanced"},
}

func imageModelFamily(modelName string) string {
	name := strings.ToLower(strings.TrimSpace(modelName))
	switch {
	case strings.HasPrefix(name, "nano-banana"),
		strings.HasPrefix(name, "gemini") && (strings.Contains(name, "image") || strings.Contains(name, "banana")):
		// Other gemini-* names are text or video models.
		return imageFamilyGemini
	case strings.HasPrefix(name, "gpt-image"):
		return imageFamilyOpenAI
	case strings.HasPrefix(name, "dola-seedream"):
		return imageFamilySeedream
	case strings.HasPrefix(name, "mj-"):
		return imageFamilyMidjourney
	case service.IsMiniMaxH3ImageModelName(name):
		return imageFamilyMiniMax
	}
	return ""
}

func imageTaskV2Reject(c *gin.Context, status int, apiErr dto.ImageTaskV2Error) {
	c.JSON(status, gin.H{"error": apiErr})
}

func invalidImageTaskV2(param, message string) *dto.ImageTaskV2Error {
	return &dto.ImageTaskV2Error{Code: "invalid_request", Param: param, Message: message}
}

// SubmitImageTaskV2 handles POST /v2/images: it validates the request, reserves
// quota, creates the task and answers 202 with the queued task object.
func SubmitImageTaskV2(c *gin.Context) {
	handlerStartedAt := time.Now()
	relaycommon.CaptureClientRequestSnapshot(c)

	var body []byte
	storage, err := common.GetBodyStorage(c)
	if err == nil {
		body, err = storage.Bytes()
	}
	if err != nil {
		imageTaskV2Reject(c, http.StatusBadRequest, *invalidImageTaskV2("", fmt.Sprintf("could not read the request body: %v", err)))
		return
	}
	v2Req, apiErr := decodeImageTaskV2Request(body)
	if apiErr != nil {
		imageTaskV2Reject(c, http.StatusBadRequest, *apiErr)
		return
	}
	req, apiErr := imageTaskV2ToGenerateImageRequest(v2Req)
	if apiErr != nil {
		imageTaskV2Reject(c, http.StatusBadRequest, *apiErr)
		return
	}
	if err := service.ValidateGenerateImageRequest(req); err != nil {
		imageTaskV2Reject(c, http.StatusBadRequest, *invalidImageTaskV2(imageTaskV2ErrorParam(err.Error()), err.Error()))
		return
	}
	asyncReq := service.GenerateImageToAsyncRequest(req)
	if err := service.ValidateAsyncImageReferences(asyncReq); err != nil {
		imageTaskV2Reject(c, http.StatusBadRequest, dto.ImageTaskV2Error{
			Code: "reference_unreadable", Param: "images", Message: err.Error(),
		})
		return
	}

	userID := c.GetInt("id")
	var idempotency *model.ImageTaskIdempotency
	if key := strings.TrimSpace(c.GetHeader("Idempotency-Key")); key != "" {
		if len(key) > imageTaskV2IdemKeyMax {
			imageTaskV2Reject(c, http.StatusBadRequest, *invalidImageTaskV2("Idempotency-Key",
				fmt.Sprintf("Idempotency-Key must be at most %d characters", imageTaskV2IdemKeyMax)))
			return
		}
		digest := sha256.Sum256(body)
		requestHash := hex.EncodeToString(digest[:])
		record, created, err := model.ReserveImageTaskIdempotencyKey(userID, key, requestHash)
		if err != nil {
			imageTaskV2Reject(c, http.StatusInternalServerError, dto.ImageTaskV2Error{Code: "internal_error", Message: "could not check the Idempotency-Key", Retryable: true})
			return
		}
		if !created {
			replayImageTaskV2Idempotency(c, userID, record, requestHash)
			return
		}
		idempotency = record
	}

	requested := 1
	if req.N != nil {
		requested = int(*req.N)
	}
	task, submitErr := submitGenerateImageTask(c, req, asyncReq, handlerStartedAt, func(task *model.Task) {
		task.PrivateData.ImageAPI = &model.ImageTaskAPI{Version: "v2", Metadata: v2Req.Metadata, RequestedImages: requested}
	})
	if submitErr != nil {
		if idempotency != nil {
			_ = model.ReleaseImageTaskIdempotencyKey(idempotency.Id)
		}
		imageTaskV2Reject(c, submitErr.status, imageTaskV2SubmitError(submitErr))
		return
	}
	if idempotency != nil {
		if err := model.BindImageTaskIdempotencyKey(idempotency.Id, task.TaskID); err != nil {
			logger.LogWarn(c, fmt.Sprintf("image v2: bind Idempotency-Key to task %s failed: %v", task.TaskID, err))
		}
	}
	c.Header("Location", "/v2/images/"+task.TaskID)
	c.Header("Retry-After", imageTaskV2PollSeconds)
	c.JSON(http.StatusAccepted, buildImageTaskV2(task))
}

func replayImageTaskV2Idempotency(c *gin.Context, userID int, record *model.ImageTaskIdempotency, requestHash string) {
	if record.RequestHash != requestHash {
		imageTaskV2Reject(c, http.StatusConflict, dto.ImageTaskV2Error{
			Code: "idempotency_conflict", Param: "Idempotency-Key",
			Message: "this Idempotency-Key was used with a different request body",
		})
		return
	}
	if record.TaskID == "" {
		c.Header("Retry-After", "1")
		imageTaskV2Reject(c, http.StatusConflict, dto.ImageTaskV2Error{
			Code: "idempotency_in_progress", Param: "Idempotency-Key", Retryable: true,
			Message: "the first request with this Idempotency-Key is still being processed",
		})
		return
	}
	task, exists, err := model.GetByTaskId(userID, record.TaskID)
	if err != nil || !exists {
		imageTaskV2Reject(c, http.StatusInternalServerError, dto.ImageTaskV2Error{Code: "internal_error", Message: "could not load the task of this Idempotency-Key", Retryable: true})
		return
	}
	c.Header("Location", "/v2/images/"+task.TaskID)
	c.JSON(http.StatusOK, buildImageTaskV2(task))
}

func imageTaskV2SubmitError(submitErr *generateImageSubmitError) dto.ImageTaskV2Error {
	apiErr := dto.ImageTaskV2Error{Code: submitErr.code, Message: submitErr.message}
	switch {
	case apiErr.Code != "":
	case submitErr.errType == "invalid_request_error":
		apiErr.Code = "invalid_request"
	default:
		apiErr.Code = "internal_error"
	}
	apiErr.Retryable = submitErr.status == http.StatusTooManyRequests || submitErr.status >= http.StatusInternalServerError
	return apiErr
}

// decodeImageTaskV2Request rejects unknown members at every level before
// decoding, then bounds the echoed metadata.
func decodeImageTaskV2Request(body []byte) (*dto.ImageTaskV2Request, *dto.ImageTaskV2Error) {
	var raw map[string]json.RawMessage
	if err := common.Unmarshal(body, &raw); err != nil {
		return nil, invalidImageTaskV2("", "the request body must be a JSON object")
	}
	if apiErr := checkImageTaskV2Members(raw, ""); apiErr != nil {
		return nil, apiErr
	}
	if images, ok := raw["images"]; ok {
		var items []map[string]json.RawMessage
		if err := common.Unmarshal(images, &items); err != nil {
			return nil, invalidImageTaskV2("images", "images must be an array of objects with url, or data and mime_type")
		}
		for i, item := range items {
			if apiErr := checkImageTaskV2Members(item, "images[]"); apiErr != nil {
				apiErr.Param = strings.Replace(apiErr.Param, "images[]", fmt.Sprintf("images[%d]", i), 1)
				return nil, apiErr
			}
		}
	}
	for _, object := range []string{"output", "provider_options"} {
		value, ok := raw[object]
		if !ok {
			continue
		}
		var members map[string]json.RawMessage
		if err := common.Unmarshal(value, &members); err != nil {
			return nil, invalidImageTaskV2(object, object+" must be an object")
		}
		if apiErr := checkImageTaskV2Members(members, object); apiErr != nil {
			return nil, apiErr
		}
		if object != "provider_options" {
			continue
		}
		for family, options := range members {
			var optionMembers map[string]json.RawMessage
			if err := common.Unmarshal(options, &optionMembers); err != nil {
				return nil, invalidImageTaskV2("provider_options."+family, "provider_options."+family+" must be an object")
			}
			if apiErr := checkImageTaskV2Members(optionMembers, "provider_options."+family); apiErr != nil {
				return nil, apiErr
			}
		}
	}

	var req dto.ImageTaskV2Request
	if err := common.Unmarshal(body, &req); err != nil {
		return nil, invalidImageTaskV2("", fmt.Sprintf("invalid request: %v", err))
	}
	if len(req.Metadata) > imageTaskV2MaxMetadata {
		return nil, invalidImageTaskV2("metadata", fmt.Sprintf("metadata holds at most %d keys", imageTaskV2MaxMetadata))
	}
	for key, value := range req.Metadata {
		if key == "" || len(key) > imageTaskV2MetadataKeyMax || len(value) > imageTaskV2MetadataValMax {
			return nil, invalidImageTaskV2("metadata", fmt.Sprintf("metadata keys must be 1-%d characters and values at most %d characters",
				imageTaskV2MetadataKeyMax, imageTaskV2MetadataValMax))
		}
	}
	return &req, nil
}

func checkImageTaskV2Members(members map[string]json.RawMessage, object string) *dto.ImageTaskV2Error {
	allowed := imageTaskV2Fields[object]
	names := make([]string, 0, len(members))
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		known := false
		for _, candidate := range allowed {
			if candidate == name {
				known = true
				break
			}
		}
		if known {
			continue
		}
		param := name
		if object != "" {
			param = object + "." + name
		}
		return &dto.ImageTaskV2Error{Code: "unknown_parameter", Param: param, Message: fmt.Sprintf("unknown parameter: %s", param)}
	}
	return nil
}

// imageTaskV2ToGenerateImageRequest maps a v2 request onto the unified image
// request, so both API versions share validation, billing and execution.
func imageTaskV2ToGenerateImageRequest(v2 *dto.ImageTaskV2Request) (*dto.GenerateImageRequest, *dto.ImageTaskV2Error) {
	family := imageModelFamily(v2.Model)
	if strings.TrimSpace(v2.Model) == "" {
		return nil, invalidImageTaskV2("model", "model is required")
	}
	if family == "" {
		return nil, &dto.ImageTaskV2Error{Code: "unsupported_model", Param: "model", Message: fmt.Sprintf("model %s is not served by /v2/images", v2.Model)}
	}
	req := &dto.GenerateImageRequest{
		Model:       v2.Model,
		Prompt:      v2.Prompt,
		N:           v2.N,
		AspectRatio: strings.TrimSpace(v2.AspectRatio),
		Quality:     v2.Quality,
	}
	if task := strings.TrimSpace(v2.Task); task != "" {
		req.Task = &task
	}
	resolution, size := strings.TrimSpace(v2.Resolution), strings.TrimSpace(v2.Size)
	switch {
	case resolution != "" && size != "":
		return nil, invalidImageTaskV2("size", "send either resolution (with aspect_ratio) or size, not both")
	case resolution != "":
		req.Size = resolution
	default:
		req.Size = size
	}
	if family == imageFamilyGemini && v2.N != nil && *v2.N != 1 {
		return nil, invalidImageTaskV2("n", "n must be 1 for Gemini image models")
	}
	// Gemini takes a resolution tier and an aspect ratio. A value the model
	// does not list is rejected here: the upstream request would otherwise
	// drop it and bill a default-size image as if it were the one asked for.
	if family == imageFamilyGemini {
		capability, _ := imageModelCapability(v2.Model)
		if size != "" {
			return nil, invalidImageTaskV2("size", fmt.Sprintf("%s takes resolution (one of %s) and aspect_ratio, not a pixel size", v2.Model, strings.Join(capability.Resolutions, ", ")))
		}
		if resolution != "" {
			req.Size = strings.ToUpper(resolution)
			if !slices.Contains(capability.Resolutions, req.Size) {
				return nil, invalidImageTaskV2("resolution", fmt.Sprintf("resolution must be one of %s for %s", strings.Join(capability.Resolutions, ", "), v2.Model))
			}
		}
		if req.AspectRatio != "" && !slices.Contains(capability.AspectRatios, req.AspectRatio) {
			return nil, invalidImageTaskV2("aspect_ratio", fmt.Sprintf("aspect_ratio must be one of %s for %s", strings.Join(capability.AspectRatios, ", "), v2.Model))
		}
	}
	// A mask is the images[] entry with reference_type "mask", as in Gemini's
	// image_metadata; the image it edits is the one marked "base_image" and is
	// moved to the front.
	baseIndex := -1
	for i, input := range v2.Images {
		url, data := strings.TrimSpace(input.URL), strings.TrimSpace(input.Data)
		value := url
		switch {
		case url != "" && data == "":
		case data != "" && url == "":
			mimeType := strings.TrimSpace(input.MimeType)
			if mimeType == "" {
				return nil, invalidImageTaskV2(fmt.Sprintf("images[%d].mime_type", i), "mime_type is required with data")
			}
			value = "data:" + mimeType + ";base64," + data
		default:
			return nil, invalidImageTaskV2(fmt.Sprintf("images[%d]", i), "each image needs exactly one of url or data")
		}
		switch strings.ToLower(strings.TrimSpace(input.ReferenceType)) {
		case "":
		case "base_image":
			if baseIndex >= 0 {
				return nil, invalidImageTaskV2(fmt.Sprintf("images[%d].reference_type", i), "only one image can be the base_image")
			}
			baseIndex = len(req.Images)
		case "mask":
			if req.Mask != nil {
				return nil, invalidImageTaskV2(fmt.Sprintf("images[%d].reference_type", i), "only one image can be the mask")
			}
			if family != imageFamilyOpenAI && !service.IsNanoBanana3ModelName(v2.Model) {
				return nil, invalidImageTaskV2(fmt.Sprintf("images[%d].reference_type", i), fmt.Sprintf("a mask is only supported by gpt-image and Nano Banana 3 models, not %s", v2.Model))
			}
			req.Mask = &dto.ImageReference{ImageURL: &value}
			continue
		default:
			return nil, invalidImageTaskV2(fmt.Sprintf("images[%d].reference_type", i), "reference_type must be base_image or mask")
		}
		if data != "" {
			req.Images = append(req.Images, dto.GenerateImageInput{InlineData: &dto.GenerateImageInlineData{MimeType: strings.TrimSpace(input.MimeType), Data: data}})
		} else {
			req.Images = append(req.Images, dto.GenerateImageInput{Value: &value})
		}
	}
	if req.Mask != nil && service.IsNanoBanana3ModelName(v2.Model) && baseIndex < 0 {
		return nil, invalidImageTaskV2("images", "a mask needs one image with reference_type base_image")
	}
	if baseIndex > 0 {
		base := req.Images[baseIndex]
		req.Images = append([]dto.GenerateImageInput{base}, append(req.Images[:baseIndex:baseIndex], req.Images[baseIndex+1:]...)...)
	}
	if output := v2.Output; output != nil {
		req.OutputFormat = output.Format
		req.OutputCompression = output.Compression
		req.Background = output.Background
	}
	if options := v2.ProviderOptions; options != nil {
		for name, present := range map[string]bool{
			imageFamilyGemini:   options.Gemini != nil,
			imageFamilyOpenAI:   options.OpenAI != nil,
			imageFamilySeedream: options.Seedream != nil,
			imageFamilyMiniMax:  options.MiniMax != nil,
		} {
			if present && name != family {
				return nil, invalidImageTaskV2("provider_options."+name,
					fmt.Sprintf("provider_options.%s does not apply to %s; this model takes provider_options.%s", name, v2.Model, family))
			}
		}
		if gemini := options.Gemini; gemini != nil {
			req.ResponseModalities = gemini.ResponseModalities
			req.MediaResolution = gemini.MediaResolution
			req.ThinkingLevel = gemini.ThinkingLevel
			req.IncludeThoughts = gemini.IncludeThoughts
			req.GoogleSearch = gemini.GoogleSearch
			req.SearchTypes = gemini.SearchTypes
		}
		if openai := options.OpenAI; openai != nil {
			if openai.Mask != nil && req.Mask != nil {
				return nil, invalidImageTaskV2("provider_options.openai.mask", "send the mask once, as mask")
			}
			req.Moderation = openai.Moderation
			req.InputFidelity = openai.InputFidelity
			req.Complexity = openai.Complexity
			if openai.Mask != nil {
				req.Mask = openai.Mask
			}
			req.Markup = openai.Markup
			req.FrameCount = openai.FrameCount
			req.FrameDurationMs = openai.FrameDurationMs
		}
		if seedream := options.Seedream; seedream != nil {
			req.Watermark = seedream.Watermark
			req.LayerDecomposition = seedream.LayerDecomposition
		}
		if miniMax := options.MiniMax; miniMax != nil {
			req.Watermark = miniMax.Watermark
			req.DisablePromptEnhanced = miniMax.DisablePromptEnhanced
		}
	}
	return req, nil
}

// imageTaskV2ErrorParam names the request field a validation message is
// about when the message starts with it ("n must be ...", "images[0]: ...").
func imageTaskV2ErrorParam(message string) string {
	field := message
	if i := strings.IndexAny(field, " :"); i > 0 {
		field = field[:i]
	}
	if strings.HasPrefix(field, "images[") || slices.Contains(imageTaskV2Fields[""], field) {
		return field
	}
	for object, members := range imageTaskV2Fields {
		for _, member := range members {
			if member != field {
				continue
			}
			if object == "" || object == "images[]" {
				return field
			}
			return object + "." + field
		}
	}
	switch field {
	case "output_format":
		return "output.format"
	case "output_compression":
		return "output.compression"
	case "background":
		return "output.background"
	}
	return ""
}

// GetImageTaskV2 handles GET /v2/images/:id.
func GetImageTaskV2(c *gin.Context) {
	task, exists, err := model.GetByTaskId(c.GetInt("id"), c.Param("id"))
	if err != nil {
		imageTaskV2Reject(c, http.StatusInternalServerError, dto.ImageTaskV2Error{Code: "internal_error", Message: "could not load the task", Retryable: true})
		return
	}
	if !exists || task.Platform != constant.TaskPlatformGenerateImage {
		imageTaskV2Reject(c, http.StatusNotFound, dto.ImageTaskV2Error{Code: "not_found", Param: "id", Message: "task not found"})
		return
	}
	result := buildImageTaskV2(task)
	if result.Status == "queued" || result.Status == "running" {
		c.Header("Retry-After", imageTaskV2PollSeconds)
	}
	c.JSON(http.StatusOK, result)
}

// ListImageTasksV2 handles GET /v2/images?ids=a,b: up to 50 of the caller's
// tasks in one poll. Unknown ids are left out.
func ListImageTasksV2(c *gin.Context) {
	ids := make([]string, 0)
	seen := make(map[string]bool)
	for _, id := range strings.Split(c.Query("ids"), ",") {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		imageTaskV2Reject(c, http.StatusBadRequest, *invalidImageTaskV2("ids", "ids is required, as comma-separated task ids"))
		return
	}
	if len(ids) > imageTaskV2MaxBatch {
		imageTaskV2Reject(c, http.StatusBadRequest, *invalidImageTaskV2("ids", fmt.Sprintf("ids holds at most %d task ids", imageTaskV2MaxBatch)))
		return
	}
	tasks, err := model.GetByTaskIdsForPlatforms(c.GetInt("id"), []constant.TaskPlatform{constant.TaskPlatformGenerateImage}, ids)
	if err != nil {
		imageTaskV2Reject(c, http.StatusInternalServerError, dto.ImageTaskV2Error{Code: "internal_error", Message: "could not load the tasks", Retryable: true})
		return
	}
	order := make(map[string]int, len(ids))
	for i, id := range ids {
		order[id] = i
	}
	sort.Slice(tasks, func(i, j int) bool { return order[tasks[i].TaskID] < order[tasks[j].TaskID] })
	list := dto.ImageTaskV2List{Object: "list", Data: make([]dto.ImageTaskV2, 0, len(tasks))}
	for _, task := range tasks {
		list.Data = append(list.Data, buildImageTaskV2(task))
	}
	c.JSON(http.StatusOK, list)
}

// buildImageTaskV2 renders a unified image task, from either API version, as
// the v2 task object. It never exposes upstream ids, channels or quota.
func buildImageTaskV2(task *model.Task) dto.ImageTaskV2 {
	result := dto.ImageTaskV2{
		ID:        task.TaskID,
		Object:    imageTaskV2Object,
		Model:     task.Properties.OriginModelName,
		CreatedAt: task.SubmitTime,
		Images:    []dto.ImageTaskV2Image{},
	}
	if task.StartTime > 0 {
		startedAt := task.StartTime
		result.StartedAt = &startedAt
	}
	requested := 0
	if api := task.PrivateData.ImageAPI; api != nil {
		result.Metadata = api.Metadata
		requested = api.RequestedImages
	}
	switch task.Status {
	case model.TaskStatusSuccess:
		result.Status = "succeeded"
	case model.TaskStatusFailure:
		result.Status = "failed"
	case model.TaskStatusInProgress:
		result.Status = "running"
	default:
		result.Status = "queued"
	}
	if task.Status != model.TaskStatusSuccess && task.Status != model.TaskStatusFailure {
		return result
	}
	if task.FinishTime > 0 {
		completedAt := task.FinishTime
		result.CompletedAt = &completedAt
	}
	result.Billing = imageTaskV2Billing(task.Quota)
	if task.Status == model.TaskStatusFailure {
		result.Error = imageTaskV2FailureError(task)
		result.Usage = &dto.ImageTaskV2Usage{Images: 0, Requested: requested}
		return result
	}
	var stored dto.GenerateImageResult
	if err := common.Unmarshal(task.Data, &stored); err == nil {
		for _, image := range stored.Images {
			rendered := dto.ImageTaskV2Image{
				URL: image.Url, B64JSON: image.B64Json, MimeType: image.MimeType, OutputFormat: image.OutputFormat,
				ZIndex: image.ZIndex, BoundingBox: image.BoundingBox, Name: image.Name, Description: image.Description,
			}
			if width, height, ok := strings.Cut(image.Size, "x"); ok {
				rendered.Width, _ = strconv.Atoi(width)
				rendered.Height, _ = strconv.Atoi(height)
			}
			result.Images = append(result.Images, rendered)
		}
	}
	// Token counts are always reported; an upstream that returns none reads 0.
	inputTokens, outputTokens, imageOutputTokens := 0, 0, 0
	if usage := task.PrivateData.ImageUsage; usage != nil {
		inputTokens, outputTokens, imageOutputTokens = usage.InputTokens, usage.OutputTokens, usage.ImageOutputTokens
	}
	result.Usage = &dto.ImageTaskV2Usage{
		Images: len(result.Images), Requested: requested,
		InputTokens: &inputTokens, OutputTokens: &outputTokens, ImageOutputTokens: &imageOutputTokens,
	}
	return result
}

// imageTaskV2Billing converts a task's settled quota into the site's display
// currency: CNY when prices are shown in yuan, otherwise USD.
func imageTaskV2Billing(quota int) *dto.ImageTaskV2Bill {
	amount := float64(quota) / common.QuotaPerUnit
	currency := "USD"
	if operation_setting.IsCNYDisplay() {
		amount *= operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)
		currency = "CNY"
	}
	return &dto.ImageTaskV2Bill{Amount: math.Round(amount*1e6) / 1e6, Currency: currency, Quota: quota}
}

// imageTaskV2FailureError classifies a failed task for the client. Message
// keeps the recorded failure reason; retryable says whether resubmitting the
// same request can succeed.
func imageTaskV2FailureError(task *model.Task) *dto.ImageTaskV2Error {
	reason := task.FailReason
	apiErr := &dto.ImageTaskV2Error{Code: "generation_failed", Message: reason}
	detail := task.PrivateData.ErrorDetail
	switch {
	case strings.Contains(reason, "执行中断"):
		apiErr.Code, apiErr.Retryable = "interrupted", true
	case strings.HasPrefix(reason, "任务超时"):
		apiErr.Code, apiErr.Retryable = "timeout", true
	case detail != nil && detail.UpstreamStatus == http.StatusOK, strings.Contains(reason, "未返回图片"):
		apiErr.Code, apiErr.Retryable = "no_image_generated", true
	case strings.Contains(reason, "对象存储"):
		apiErr.Code, apiErr.Retryable = "storage_failed", true
	case strings.Contains(reason, "参考图") || strings.Contains(reason, "重建请求"):
		apiErr.Code = "reference_unreadable"
	case detail != nil && detail.RetryAction != "":
		apiErr.Code, apiErr.Retryable = "upstream_unavailable", true
	case detail != nil && detail.UpstreamStatus >= 400 && detail.UpstreamStatus < 500:
		apiErr.Code = "upstream_rejected"
		code := strings.ToLower(detail.UpstreamCode)
		if strings.Contains(code, "moderation") || strings.Contains(code, "safety") || strings.Contains(code, "content_policy") {
			apiErr.Code = "content_blocked"
		}
	case detail != nil && detail.UpstreamStatus >= 500:
		apiErr.Code, apiErr.Retryable = "upstream_unavailable", true
	}
	return apiErr
}

// ListImageModelsV2 handles GET /v2/image/models: the image models the key
// may call on /v2/images and the parameters each accepts.
func ListImageModelsV2(c *gin.Context) {
	names, err := tokenVisibleModelNames(c)
	if err != nil {
		imageTaskV2Reject(c, http.StatusInternalServerError, dto.ImageTaskV2Error{Code: "internal_error", Message: "could not list the models", Retryable: true})
		return
	}
	models := make([]dto.ImageModelV2, 0)
	for _, name := range names {
		if capability, ok := imageModelCapability(name); ok {
			models = append(models, capability)
		}
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": models})
}

var geminiImageAspectRatios = []string{"1:1", "2:3", "3:2", "3:4", "4:3", "4:5", "5:4", "9:16", "16:9", "21:9"}

// geminiImageLongAspectRatios are the extra ratios of Gemini 3.1 Flash Image,
// Nano Banana 2.1 and Nano Banana 3.
var geminiImageLongAspectRatios = []string{"1:4", "1:8", "4:1", "8:1"}

// imageModelCapability states the parameters a model accepts, as the public
// model documentation and the unified request validator define them.
func imageModelCapability(name string) (dto.ImageModelV2, bool) {
	capability := dto.ImageModelV2{ID: name, Object: "image.model", Family: imageModelFamily(name)}
	lower := strings.ToLower(name)
	switch capability.Family {
	case imageFamilyGemini:
		capability.MaxImages = 1
		capability.Resolutions = []string{"1K", "2K", "4K"}
		if strings.Contains(lower, "nano-banana-3") {
			capability.Resolutions = append(capability.Resolutions, "8K")
		}
		capability.AspectRatios = geminiImageAspectRatios
		if strings.Contains(lower, "3.1-flash") || strings.Contains(lower, "nano-banana-2.1") || strings.Contains(lower, "nano-banana-3") {
			capability.AspectRatios = append(append([]string(nil), geminiImageAspectRatios...), geminiImageLongAspectRatios...)
		}
		if service.IsNanoBanana3ModelName(name) {
			capability.Backgrounds = []string{"auto", "transparent", "opaque"}
			capability.Tasks = []string{service.ImageTaskGenerate, service.ImageTaskUpscale, service.ImageTaskSVGLayering, service.ImageTaskLayerDecomposition, service.ImageTaskSegmentation}
			capability.AcceptsMask = true
		}
		capability.ProviderOptionKey = imageFamilyGemini
		capability.ProviderOptions = imageTaskV2Fields["provider_options.gemini"]
	case imageFamilyOpenAI:
		capability.MaxImages = dto.MaxImageN
		capability.AcceptsPixelSize = true
		capability.Qualities = []string{"low", "medium", "high", "auto"}
		if kitdto.SupportsExtendedImageQuality(name) {
			capability.Qualities = append(capability.Qualities, "xhigh", "max")
		}
		capability.OutputFormats = []string{"png", "jpeg", "webp"}
		capability.Backgrounds = []string{"auto", "transparent", "opaque"}
		capability.AcceptsMask = true
		if strings.HasPrefix(lower, "gpt-image-2.6") {
			capability.OutputFormats = append(capability.OutputFormats, "svg", "gif")
		}
		capability.ProviderOptionKey = imageFamilyOpenAI
		capability.ProviderOptions = imageTaskV2Fields["provider_options.openai"]
	case imageFamilySeedream:
		capability.MaxImages = 1
		capability.MaxReferences = 10
		capability.AcceptsPixelSize = true
		capability.OutputFormats = []string{"png", "jpeg"}
		capability.ProviderOptionKey = imageFamilySeedream
		capability.ProviderOptions = []string{"watermark"}
		// The upstream accepts the 1K, 1.5K and 2K presets on both models.
		// Seedream 5.5 has no 4K preset; 4K-class output is a pixel size of
		// at most 8,294,400 pixels (for example 3840x2160).
		capability.Resolutions = []string{"1K", "1.5K", "2K"}
		if strings.HasPrefix(lower, "dola-seedream-5-0-pro") {
			capability.ProviderOptions = imageTaskV2Fields["provider_options.seedream"]
			capability.Tasks = []string{service.ImageTaskGenerate, service.ImageTaskLayerDecomposition}
		}
	case imageFamilyMidjourney:
		capability.MaxImages = 1
		capability.MaxReferences = 1
	case imageFamilyMiniMax:
		capability.MaxImages = 10
		capability.MaxReferences = 16
		capability.Resolutions = service.MiniMaxH3ImageResolutions
		capability.AspectRatios = service.MiniMaxH3ImageAspectRatios
		capability.AcceptsPixelSize = true
		capability.OutputFormats = []string{"png", "jpeg", "webp"}
		capability.ProviderOptionKey = imageFamilyMiniMax
		capability.ProviderOptions = imageTaskV2Fields["provider_options.minimax"]
	default:
		return dto.ImageModelV2{}, false
	}
	return capability, true
}
