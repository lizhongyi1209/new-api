package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gabriel-vasile/mimetype"
	"github.com/gin-gonic/gin"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
	"golang.org/x/sync/errgroup"
)

// imageProvider 标识一个生图模型应走哪条处理路径。
type imageProvider string

const (
	imageProviderGeminiNative imageProvider = "gemini_native"
	imageProviderOpenAIImage  imageProvider = "openai_image"
	imageProviderTencentVodMJ imageProvider = "tencent_vod_mj"
)

const imageRetryActionResubmit = "resubmit"

const (
	geminiGenerateContentMaxBodyBytes = 20 * 1024 * 1024
	nanoBananaResizeMaxAttempts       = 8
)

func marshalGeminiGenerateContentRequest(requestBody map[string]interface{}) ([]byte, error) {
	jsonData, err := common.Marshal(requestBody)
	if err != nil {
		return nil, fmt.Errorf("序列化 Gemini 请求失败: %w", err)
	}
	if len(jsonData) > geminiGenerateContentMaxBodyBytes {
		return nil, fmt.Errorf(
			"Gemini 请求体（含 Base64 和其他参数）为 %.2f MiB，超过 %d MiB 限制",
			float64(len(jsonData))/1024/1024,
			geminiGenerateContentMaxBodyBytes/1024/1024,
		)
	}
	return jsonData, nil
}

// ValidateGeminiGenerateContentRequestSize checks the exact serialized body
// that will be sent upstream. fileData content is not present in this body,
// while inlineData Base64, prompts, and all other parameters are included.
func ValidateGeminiGenerateContentRequestSize(requestBody map[string]interface{}) error {
	_, err := marshalGeminiGenerateContentRequest(requestBody)
	return err
}

// imageRoute 是一条分发规则：模型名匹配 match 时走对应 provider。
// provider 与 action 一起决定提交时如何构造任务、处理时走哪个分支。
// 扩展新 provider 只需在 imageRoutes 增加一条规则，并在 ProcessGenerateImageTask 增加一个 case。
type imageRoute struct {
	match    func(modelName string) bool
	provider imageProvider
	action   string
}

// imageRoutes 是统一生图端点的分发注册表，按顺序匹配，第一条命中即生效。
var imageRoutes = []imageRoute{
	{match: isGeminiImageModelName, provider: imageProviderGeminiNative, action: "generateContent"},
	{match: isSeedreamModelName, provider: imageProviderOpenAIImage, action: "seedreamGenerate"},
	{match: isTencentVodMJModelName, provider: imageProviderTencentVodMJ, action: "vodMJGenerate"},
}

// isTencentVodMJModelName reports whether the model belongs to the Tencent VOD
// Midjourney family. Those models are driven by the VOD AIGC image API, which
// takes MJ prompt flags rather than the OpenAI image schema.
func isTencentVodMJModelName(modelName string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelName)), "mj-")
}

// isGeminiImageModelName 判定模型是否走 Gemini 原生生图路径。
// 以 gemini 或 nano-banana 开头的模型使用 Gemini 原生请求格式。
//
// 客户端参数规则（nano-banana* / gemini* 模型）：
//   - response_modalities 可选，默认不传；
//   - media_resolution 可选，透传到 generationConfig.mediaResolution；
//   - 内嵌图片字节会与文本提示、系统指令一起计入 20MB 总请求大小；
//   - n 用不到，默认不传，传入视为废弃；
//   - google_search 可选，只有 true 时启用 Google Search grounding；
//   - 不需要图片预签名上传。
func isGeminiImageModelName(modelName string) bool {
	normalizedModelName := strings.ToLower(strings.TrimSpace(modelName))
	return isNanoBananaModelName(normalizedModelName) ||
		strings.HasPrefix(normalizedModelName, "gemini")
}

func isNanoBananaModelName(modelName string) bool {
	return strings.HasPrefix(modelName, "nano-banana")
}

// IsNanoBanana3ModelName reports whether the model is a Nano Banana 3
// variant (gemini-nano-banana-3 with or without a -sp/-sd suffix), the only
// Gemini image family that renders a transparent background.
func IsNanoBanana3ModelName(modelName string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(modelName)), "nano-banana-3")
}

func isSeedreamModelName(modelName string) bool {
	normalizedModelName := strings.ToLower(strings.TrimSpace(modelName))
	return strings.HasPrefix(normalizedModelName, "dola-seedream")
}

func isSeedream5ProModelName(modelName string) bool {
	normalizedModelName := strings.ToLower(strings.TrimSpace(modelName))
	return strings.HasPrefix(normalizedModelName, "dola-seedream-5-0-pro-260628")
}

// resolveImageRoute 根据模型名 + 渠道类型选出处理路径。
// Gemini 原生路径要求渠道本身是 Gemini/Vertex；否则即使模型名匹配也回退到通用 OpenAI image 路径。
// VOD MJ 路径同样要求渠道类型匹配，避免普通渠道声明同名模型时被误路由。
func resolveImageRoute(modelName string, channelType int) imageRoute {
	isGeminiChannel := channelType == constant.ChannelTypeGemini || channelType == constant.ChannelTypeVertexAi
	for _, r := range imageRoutes {
		if !r.match(modelName) {
			continue
		}
		if r.provider == imageProviderGeminiNative && !isGeminiChannel {
			continue
		}
		if r.provider == imageProviderTencentVodMJ && channelType != constant.ChannelTypeTencentVodMJ {
			continue
		}
		return r
	}
	// 兜底：通用 OpenAI image 适配器路径。
	return imageRoute{provider: imageProviderOpenAIImage, action: "generate"}
}

// ResolveImageRoute 是 resolveImageRoute 的导出包装，供控制器在提交阶段决定任务构造方式。
// 返回 (action, isGeminiNative)。
func ResolveImageRoute(modelName string, channelType int) (action string, isGeminiNative bool) {
	r := resolveImageRoute(modelName, channelType)
	return r.action, r.provider == imageProviderGeminiNative
}

const generateImageMaskImageURLMaxLength = 20971520

var generateImageQualityValues = map[string]struct{}{
	"low":      {},
	"medium":   {},
	"high":     {},
	"xhigh":    {},
	"max":      {},
	"auto":     {},
	"standard": {},
	"hd":       {},
}

var generateImageOutputFormatValues = map[string]struct{}{
	"png":  {},
	"jpeg": {},
	"webp": {},
	"svg":  {},
	"gif":  {},
}

var generateImageBackgroundValues = map[string]struct{}{
	"auto":        {},
	"transparent": {},
	"opaque":      {},
}

var generateImageModerationValues = map[string]struct{}{
	"auto": {},
	"low":  {},
}

// Image operations other than generation, selected by the task field.
// upscale and svg_layering are Nano Banana 3's imageConfig.task values;
// layer_decomposition and segmentation are the gateway's names for the
// prompt-driven operations Google documents for the model.
const (
	ImageTaskGenerate           = "generate"
	ImageTaskUpscale            = "upscale"
	ImageTaskSVGLayering        = "svg_layering"
	ImageTaskLayerDecomposition = "layer_decomposition"
	ImageTaskSegmentation       = "segmentation"
)

// MaxUpscaleImages is Google's limit of source images in one upscale.
const MaxUpscaleImages = 14

// validateGenerateImageTask applies Google's rules for each Nano Banana 3
// operation. "generate" is the default and is dropped.
func validateGenerateImageTask(req *dto.GenerateImageRequest) error {
	if req.Task == nil {
		return nil
	}
	task := strings.ToLower(strings.TrimSpace(*req.Task))
	switch task {
	case "", ImageTaskGenerate:
		req.Task = nil
		return nil
	case ImageTaskUpscale, ImageTaskSVGLayering, ImageTaskLayerDecomposition, ImageTaskSegmentation:
	default:
		return fmt.Errorf("task must be one of generate, upscale, svg_layering, layer_decomposition, segmentation")
	}
	*req.Task = task
	// Seedream 5.0 Pro decomposes layers through its own top-level field,
	// whose rules the Seedream validation applies.
	if task == ImageTaskLayerDecomposition && isSeedream5ProModelName(req.Model) {
		enabled := true
		req.LayerDecomposition = &enabled
		req.Task = nil
		return nil
	}
	if !IsNanoBanana3ModelName(req.Model) {
		if task == ImageTaskLayerDecomposition {
			return fmt.Errorf("task layer_decomposition is only supported by Nano Banana 3 and Seedream 5.0 Pro models")
		}
		return fmt.Errorf("task %s is only supported by Nano Banana 3 models", task)
	}
	searching := req.GoogleSearch != nil && *req.GoogleSearch || len(req.SearchTypes) > 0
	size := strings.ToUpper(strings.TrimSpace(req.Size))
	if size != "" && size != "1K" && size != "2K" && size != "4K" && size != "8K" {
		return fmt.Errorf("resolution must be one of 1K, 2K, 4K, 8K when task is %s", task)
	}
	switch task {
	case ImageTaskUpscale:
		if len(req.Images) == 0 || len(req.Images) > MaxUpscaleImages {
			return fmt.Errorf("images must contain 1 to %d items when task is upscale", MaxUpscaleImages)
		}
		if strings.TrimSpace(req.Prompt) != "" {
			return fmt.Errorf("prompt is not accepted when task is upscale; send only the images")
		}
		if strings.TrimSpace(req.AspectRatio) != "" {
			return fmt.Errorf("aspect_ratio is not accepted when task is upscale; each output keeps the aspect ratio of its input")
		}
		if req.Background != nil {
			return fmt.Errorf("background is not accepted when task is upscale")
		}
		if searching {
			return fmt.Errorf("google_search is not accepted when task is upscale")
		}
		if req.Mask != nil {
			return fmt.Errorf("mask is not accepted when task is upscale")
		}
		if size == "" {
			size = "2K"
		}
		if size == "1K" {
			return fmt.Errorf("resolution must be one of 2K, 4K, 8K when task is upscale")
		}
		if size == "8K" {
			for i, input := range req.Images {
				width, height, ok := inlineGenerateImageSize(input)
				if !ok {
					continue
				}
				if (width+31)/32*((height+31)/32) <= 2048 && max(width, height) < 4096 {
					return fmt.Errorf("images[%d] is %dx%d; an 8K upscale needs a 2K-tier input (more than 2048 tiles of 32x32 px, or a long side of at least 4096 px). Upscale it to 2K first", i, width, height)
				}
			}
		}
	case ImageTaskSVGLayering:
		if strings.TrimSpace(req.Prompt) == "" {
			return fmt.Errorf("prompt is required when task is svg_layering")
		}
		if searching {
			return fmt.Errorf("google_search is not accepted when task is svg_layering")
		}
	case ImageTaskLayerDecomposition, ImageTaskSegmentation:
		if len(req.Images) == 0 {
			return fmt.Errorf("images must contain the image to %s when task is %s", map[string]string{ImageTaskLayerDecomposition: "decompose", ImageTaskSegmentation: "segment"}[task], task)
		}
		if strings.TrimSpace(req.Prompt) == "" {
			return fmt.Errorf("prompt is required when task is %s; name the objects", task)
		}
		if task == ImageTaskSegmentation {
			if req.Background != nil && !strings.EqualFold(strings.TrimSpace(*req.Background), "transparent") {
				return fmt.Errorf("background must be transparent or omitted when task is segmentation")
			}
			transparent := "transparent"
			req.Background = &transparent
		}
	}
	if size != "" {
		req.Size = size
	}
	return nil
}

// inlineGenerateImageSize reads the pixel size of a base64 input. A URL input
// is not fetched at validation and reports ok=false.
func inlineGenerateImageSize(input dto.GenerateImageInput) (width, height int, ok bool) {
	value := input.LegacyString()
	if !strings.HasPrefix(value, "data:") {
		return 0, 0, false
	}
	_, data := parseDataURI(value)
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return 0, 0, false
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, false
	}
	return config.Width, config.Height, true
}

// validateGenerateImageGeminiMask applies the Nano Banana 3 mask contract: a
// lossless PNG of the same size as the first image, white (> 127) where the
// image may change and black where it must stay. Base64 masks are checked
// here; a mask URL is checked when the gateway fetches it.
func validateGenerateImageGeminiMask(req *dto.GenerateImageRequest) error {
	if req.Task != nil {
		return fmt.Errorf("mask is not accepted when task is %s", *req.Task)
	}
	if len(req.Images) == 0 {
		return fmt.Errorf("mask needs the image it edits, marked reference_type base_image")
	}
	if req.Mask.ImageURL == nil {
		return fmt.Errorf("mask must be a url or base64 data for Nano Banana 3")
	}
	maskValue := strings.TrimSpace(*req.Mask.ImageURL)
	if !strings.HasPrefix(maskValue, "data:") {
		return nil
	}
	if mimeType, _ := parseDataURI(maskValue); mimeType != "image/png" {
		return fmt.Errorf("mask must be a PNG image (mime_type image/png)")
	}
	maskImage, _, err := decodeGeminiInlineImage("", maskValue)
	if err != nil {
		return fmt.Errorf("mask is not a readable PNG image: %v", err)
	}
	bounds := maskImage.Bounds()
	white := false
	for y := bounds.Min.Y; y < bounds.Max.Y && !white; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if color.GrayModel.Convert(maskImage.At(x, y)).(color.Gray).Y > 127 {
				white = true
				break
			}
		}
	}
	if !white {
		return fmt.Errorf("mask needs at least one white pixel (value above 127) marking the area to edit")
	}
	width, height, ok := inlineGenerateImageSize(req.Images[0])
	if !ok {
		return nil
	}
	if width != bounds.Dx() || height != bounds.Dy() {
		return fmt.Errorf("mask must be the same size as the base image: mask is %dx%d, base image is %dx%d",
			bounds.Dx(), bounds.Dy(), width, height)
	}
	if width*height < 512*512 || width*height > 2048*2048 || max(width, height) > 8*min(width, height) {
		return fmt.Errorf("the base image of a mask edit must be between 512x512 and 2048x2048 pixels with an aspect ratio of at most 8:1; it is %dx%d", width, height)
	}
	return nil
}

// ValidateGenerateImageRequest validates the unified /async/v1/generateImage request.
func ValidateGenerateImageRequest(req *dto.GenerateImageRequest) error {
	if strings.TrimSpace(req.Model) == "" {
		return fmt.Errorf("model is required")
	}
	if err := validateGenerateImageTask(req); err != nil {
		return err
	}
	for _, searchType := range req.SearchTypes {
		if searchType != "web_search" && searchType != "image_search" {
			return fmt.Errorf("search_types must contain only web_search and image_search")
		}
		if !isGeminiImageModelName(req.Model) {
			return fmt.Errorf("search_types is only supported by Gemini image models")
		}
	}
	if req.Mask != nil && IsNanoBanana3ModelName(req.Model) {
		if err := validateGenerateImageGeminiMask(req); err != nil {
			return err
		}
	}
	upscale := req.Task != nil && *req.Task == ImageTaskUpscale
	if strings.TrimSpace(req.Prompt) == "" && !upscale && !(isSeedream5ProModelName(req.Model) && req.LayerDecomposition != nil && *req.LayerDecomposition) {
		return fmt.Errorf("prompt is required")
	}
	if req.N != nil && (*req.N == 0 || *req.N > dto.MaxImageN) {
		return fmt.Errorf("n must be an integer between 1 and %d", dto.MaxImageN)
	}

	req.Size = strings.TrimSpace(req.Size)
	if strings.EqualFold(req.Size, "auto") {
		req.Size = "auto"
	}
	if strings.Contains(req.Size, "×") {
		return fmt.Errorf("size an unexpected error occurred in the parameter, please use 'x' instead of the multiplication sign '×'")
	}

	req.Quality = strings.ToLower(strings.TrimSpace(req.Quality))
	if req.Quality != "" {
		if _, ok := generateImageQualityValues[req.Quality]; !ok {
			return fmt.Errorf("quality must be one of low, medium, high, xhigh, max, auto, standard, hd")
		}
		if req.Quality == "xhigh" || req.Quality == "max" {
			if !kitdto.SupportsExtendedImageQuality(req.Model) {
				return fmt.Errorf("quality %s is only supported by GPT Image 2.5 and later", req.Quality)
			}
		}
	}

	if req.OutputFormat != nil {
		outputFormat := strings.ToLower(strings.TrimSpace(*req.OutputFormat))
		if _, ok := generateImageOutputFormatValues[outputFormat]; !ok {
			return fmt.Errorf("output_format must be one of png, jpeg, webp, svg, gif")
		}
		*req.OutputFormat = outputFormat
	}

	if req.OutputFormat != nil && IsNanoBanana3ModelName(req.Model) && *req.OutputFormat != "png" && *req.OutputFormat != "jpeg" {
		return fmt.Errorf("output_format must be png or jpeg for Nano Banana 3")
	}

	if req.Background != nil {
		background := strings.ToLower(strings.TrimSpace(*req.Background))
		if _, ok := generateImageBackgroundValues[background]; !ok {
			return fmt.Errorf("background must be one of auto, transparent, opaque")
		}
		switch {
		case strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.Model)), "gpt-image"):
		case IsNanoBanana3ModelName(req.Model):
			// Gemini renders transparency into PNG only and rejects JPEG output.
			if background == "transparent" && req.OutputFormat != nil && *req.OutputFormat != "png" {
				return fmt.Errorf("output_format must be png when background is transparent for Nano Banana 3")
			}
		case isGeminiImageModelName(req.Model):
			return fmt.Errorf("background is not supported by Banana/Gemini image models other than Nano Banana 3; it is supported by gpt-image and Nano Banana 3 models")
		default:
			return fmt.Errorf("background is only supported by models with the gpt-image prefix and by Nano Banana 3")
		}
		if background == "transparent" && req.OutputFormat != nil && *req.OutputFormat == "jpeg" {
			return fmt.Errorf("output_format must be png or webp when background is transparent")
		}
		*req.Background = background
	}

	if req.Moderation != nil {
		moderation := strings.ToLower(strings.TrimSpace(*req.Moderation))
		if _, ok := generateImageModerationValues[moderation]; !ok {
			return fmt.Errorf("moderation must be one of auto, low")
		}
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.Model)), "gpt-image") {
			if isGeminiImageModelName(req.Model) {
				return fmt.Errorf("moderation is not supported by Banana/Gemini image models; it is only supported by gpt-image models")
			}
			return fmt.Errorf("moderation is only supported by models with the gpt-image prefix")
		}
		*req.Moderation = moderation
	}

	req.MediaResolution = strings.TrimSpace(req.MediaResolution)

	if req.ThinkingLevel != nil {
		thinkingLevel := strings.TrimSpace(*req.ThinkingLevel)
		if thinkingLevel == "" {
			return fmt.Errorf("thinking_level must not be empty")
		}
		*req.ThinkingLevel = thinkingLevel
	}

	if isTencentVodMJModelName(req.Model) {
		return validateGenerateImageVodMJ(req)
	}
	if IsMiniMaxH3ImageModelName(req.Model) {
		return validateGenerateImageMiniMaxH3(req)
	}
	if req.DisablePromptEnhanced != nil {
		return fmt.Errorf("disable_prompt_enhanced is only supported by MiniMax H3 image models")
	}

	// Seedream names its resolution presets 1K, 1.5K and 2K; a lowercase k
	// is accepted from clients and sent upstream in the documented spelling.
	if isSeedreamModelName(req.Model) && strings.HasSuffix(req.Size, "k") {
		req.Size = strings.ToUpper(req.Size)
	}

	if isSeedream5ProModelName(req.Model) {
		if req.N != nil && *req.N != 1 {
			return fmt.Errorf("n must be 1 for Seedream 5.0 Pro")
		}
		if len(req.Images) > 10 {
			return fmt.Errorf("images must contain at most 10 items for Seedream 5.0 Pro")
		}
		if req.LayerDecomposition != nil && *req.LayerDecomposition && len(req.Images) != 1 {
			return fmt.Errorf("images must contain exactly 1 item when layer_decomposition is true")
		}
		if req.OutputFormat != nil && *req.OutputFormat == "webp" {
			return fmt.Errorf("output_format must be png or jpeg for Seedream 5.0 Pro")
		}
		if req.LayerDecomposition != nil && *req.LayerDecomposition {
			if req.Size != "" && req.Size != "auto" && req.Size != "1K" && req.Size != "1.5K" && req.Size != "2K" {
				return fmt.Errorf("size must be auto, 1K, 1.5K, or 2K when layer_decomposition is true")
			}
		} else {
			if err := validateSeedream5ProSize(req.Size); err != nil {
				return err
			}
		}
		if req.Quality != "" || req.AspectRatio != "" || req.Mask != nil || len(req.ResponseModalities) > 0 ||
			req.MediaResolution != "" || req.GoogleSearch != nil || req.ThinkingLevel != nil || req.IncludeThoughts != nil ||
			req.Markup != nil || req.Complexity != nil || req.FrameCount != nil || req.FrameDurationMs != nil ||
			req.PartialImages != nil || req.OutputCompression != nil || req.InputFidelity != nil {
			return fmt.Errorf("Seedream 5.0 Pro only supports prompt, images, n, size, output_format, watermark, and layer_decomposition on the unified endpoint")
		}
	} else if req.LayerDecomposition != nil {
		return fmt.Errorf("layer_decomposition is only supported by Seedream 5.0 Pro")
	}

	if err := validateGenerateImageMask(req.Mask); err != nil {
		return err
	}
	if err := validateGenerateImageMarkup(req.Markup); err != nil {
		return err
	}
	for i := range req.Images {
		if err := validateGenerateImageInput(&req.Images[i]); err != nil {
			return fmt.Errorf("images[%d]: %w", i, err)
		}
	}

	// The documented GPT Image contract covers model-specific tiers, output
	// formats, stream/preview limits and resolution bounds. Non-GPT models are
	// exempt from the gpt-image-specific rules inside Validate.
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
	options := kitdto.ImageGenerationOptions{
		Model:             req.Model,
		Target:            kitdto.ImageTargetGenerations,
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
	if len(req.Images) > 0 {
		options.Target = kitdto.ImageTargetEdits
	}
	if err := options.Validate(); err != nil {
		return err
	}
	return nil
}

// validateGenerateImageMarkup applies the same reference contract as mask: an
// annotation layer arrives as exactly one of file_id or image_url.
func validateGenerateImageMarkup(markup *dto.ImageReference) error {
	if markup == nil {
		return nil
	}
	if err := validateGenerateImageMask(markup); err != nil {
		return fmt.Errorf("markup: %w", err)
	}
	return nil
}

func validateSeedream5ProSize(size string) error {
	if size == "" || size == "1K" || size == "1.5K" || size == "2K" {
		return nil
	}
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return fmt.Errorf("size must be 1K, 1.5K, 2K, or WIDTHxHEIGHT for Seedream 5.0 Pro")
	}
	width, widthErr := strconv.Atoi(parts[0])
	height, heightErr := strconv.Atoi(parts[1])
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return fmt.Errorf("size must be 1K, 1.5K, 2K, or WIDTHxHEIGHT for Seedream 5.0 Pro")
	}
	pixels := int64(width) * int64(height)
	if pixels < 921600 || pixels > 4624220 {
		return fmt.Errorf("Seedream 5.0 Pro size must contain between 921600 and 4624220 pixels")
	}
	ratio := float64(width) / float64(height)
	if ratio < 1.0/16.0 || ratio > 16.0 {
		return fmt.Errorf("Seedream 5.0 Pro size aspect ratio must be between 1:16 and 16:1")
	}
	return nil
}

func validateGenerateImageInput(input *dto.GenerateImageInput) error {
	if input == nil {
		return fmt.Errorf("image input is required")
	}
	if input.Value != nil {
		value := strings.TrimSpace(*input.Value)
		if value == "" {
			return fmt.Errorf("image string must not be empty")
		}
		if isHTTPImageURL(value) {
			if err := ValidateSSRFProtectedFetchURL(value); err != nil {
				return fmt.Errorf("image URL is not allowed: %w", err)
			}
		}
		*input.Value = value
		return nil
	}
	if input.InlineData != nil {
		mimeType := normalizeGenerateImageMIMEType(input.InlineData.MimeType)
		data := strings.TrimSpace(input.InlineData.Data)
		if !strings.HasPrefix(mimeType, "image/") {
			return fmt.Errorf("inlineData.mimeType must start with image/")
		}
		if data == "" {
			return fmt.Errorf("inlineData.data must not be empty")
		}
		if strings.HasPrefix(data, "data:") {
			return fmt.Errorf("inlineData.data must contain raw base64 without a data URL prefix")
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return fmt.Errorf("inlineData.data is not valid base64: %w", err)
		}
		if !mimetype.Detect(raw).Is(mimeType) {
			return fmt.Errorf("inlineData content does not match declared MIME type %s", mimeType)
		}
		input.InlineData.MimeType = mimeType
		input.InlineData.Data = data
		return nil
	}
	if input.FileData != nil {
		mimeType := normalizeGenerateImageMIMEType(input.FileData.MimeType)
		fileURI := strings.TrimSpace(input.FileData.FileURI)
		if !strings.HasPrefix(mimeType, "image/") {
			return fmt.Errorf("fileData.mimeType must start with image/")
		}
		if fileURI == "" {
			return fmt.Errorf("fileData.fileUri must not be empty")
		}
		if len(fileURI) > generateImageMaskImageURLMaxLength {
			return fmt.Errorf("fileData.fileUri length must be <= %d", generateImageMaskImageURLMaxLength)
		}
		if !isHTTPImageURL(fileURI) {
			return fmt.Errorf("fileData.fileUri must be a fully qualified http(s) URL")
		}
		if err := ValidateSSRFProtectedFetchURL(fileURI); err != nil {
			return fmt.Errorf("fileData.fileUri is not allowed: %w", err)
		}
		input.FileData.MimeType = mimeType
		input.FileData.FileURI = fileURI
		return nil
	}
	return fmt.Errorf("image input must provide a string, inlineData, or fileData")
}

func validateGenerateImageMask(mask *dto.ImageReference) error {
	if mask == nil {
		return nil
	}

	if (mask.FileID != nil) == (mask.ImageURL != nil) {
		return fmt.Errorf("mask must provide exactly one of file_id or image_url")
	}

	if mask.FileID != nil {
		fileID := strings.TrimSpace(*mask.FileID)
		if fileID == "" {
			return fmt.Errorf("mask.file_id is required")
		}
		*mask.FileID = fileID
		return nil
	}

	imageURL := strings.TrimSpace(*mask.ImageURL)
	if imageURL == "" {
		return fmt.Errorf("mask.image_url is required")
	}
	if len(imageURL) > generateImageMaskImageURLMaxLength {
		return fmt.Errorf("mask.image_url length must be <= %d", generateImageMaskImageURLMaxLength)
	}
	if !isGenerateImageURLReference(imageURL) {
		return fmt.Errorf("mask.image_url must be a fully qualified http(s) URL or base64 data URL")
	}
	*mask.ImageURL = imageURL
	return nil
}

func isGenerateImageURLReference(value string) bool {
	lowerValue := strings.ToLower(value)
	if strings.HasPrefix(lowerValue, "data:") {
		return strings.Contains(lowerValue, ";base64,")
	}
	parsedURL, err := url.Parse(value)
	if err != nil {
		return false
	}
	return (strings.EqualFold(parsedURL.Scheme, "http") || strings.EqualFold(parsedURL.Scheme, "https")) && parsedURL.Host != ""
}

func isHTTPImageURL(value string) bool {
	parsedURL, err := url.Parse(value)
	if err != nil {
		return false
	}
	return (strings.EqualFold(parsedURL.Scheme, "http") || strings.EqualFold(parsedURL.Scheme, "https")) && parsedURL.Host != ""
}

// SetGenerateContentRequestOmittedData stores a small placeholder instead of
// persisting generateContent request bodies, which can contain multi-MB inline
// image base64 payloads.
func SetGenerateContentRequestOmittedData(task *model.Task, stage string) {
	if task == nil {
		return
	}
	task.SetData(map[string]interface{}{
		"object":  "generate_content_request",
		"omitted": true,
		"stage":   stage,
		"reason":  "request payload omitted to avoid storing inline image data",
	})
}

type geminiInlineImageRef struct {
	inline   map[string]interface{}
	dataKey  string
	mimeKey  string
	mimeType string
	data     string
}

// fitNanoBananaGenerateContentBody 按上游体积上限对内联图做缩放。
// 注意：自「性能优先，超限直接打回」策略上线后，生产路径不再调用此函数
// （见 ProcessGenerateImageTask），保留它仅供潜在的可配置回退与单测使用。
func fitNanoBananaGenerateContentBody(ctx context.Context, requestBody map[string]interface{}, maxBytes int) ([]byte, bool, error) {
	jsonData, err := common.Marshal(requestBody)
	if err != nil {
		return nil, false, fmt.Errorf("serialize request: %w", err)
	}
	if len(jsonData) <= maxBytes {
		return jsonData, false, nil
	}

	resized := false
	targetBytes := nanoBananaTargetBodyBytes(maxBytes)
	for attempt := 0; attempt < nanoBananaResizeMaxAttempts; attempt++ {
		refs := collectGeminiInlineImageRefs(requestBody)
		if len(refs) == 0 {
			return nil, resized, fmt.Errorf("request body %d bytes exceeds %d bytes and has no inline images to resize", len(jsonData), maxBytes)
		}

		scale := nanoBananaScaleForBodySize(len(jsonData), targetBytes)
		changed := false
		for _, ref := range refs {
			refChanged, err := resizeGeminiInlineImage(ref, scale)
			if err != nil {
				return nil, resized, err
			}
			changed = changed || refChanged
		}
		if !changed {
			return nil, resized, fmt.Errorf("request body %d bytes exceeds %d bytes and inline images cannot be resized further", len(jsonData), maxBytes)
		}
		resized = true

		jsonData, err = common.Marshal(requestBody)
		if err != nil {
			return nil, resized, fmt.Errorf("serialize resized request: %w", err)
		}
		logger.LogInfo(ctx, fmt.Sprintf("generate_image(gemini): nano-banana resize attempt=%d scale=%.4f bodyLen=%d max=%d", attempt+1, scale, len(jsonData), maxBytes))
		if len(jsonData) <= maxBytes {
			return jsonData, true, nil
		}
	}

	return nil, resized, fmt.Errorf("request body remains %d bytes after resizing, max is %d bytes", len(jsonData), maxBytes)
}

func nanoBananaTargetBodyBytes(maxBytes int) int {
	if maxBytes <= 0 {
		return 0
	}
	margin := maxBytes / 50 // 2% safety margin for re-encoding variance.
	if margin < 1024 {
		margin = 1024
	}
	if margin > 128*1024 {
		margin = 128 * 1024
	}
	target := maxBytes - margin
	if target <= 0 {
		return maxBytes
	}
	return target
}

func nanoBananaScaleForBodySize(currentBytes, targetBytes int) float64 {
	if currentBytes <= 0 || targetBytes <= 0 || currentBytes <= targetBytes {
		return 1
	}
	// Body size scales roughly with image pixel area, so sqrt(target/current)
	// estimates the linear scale needed to hit the target in a single pass.
	scale := math.Sqrt(float64(targetBytes) / float64(currentBytes))
	// Enforce a minimum effective step: even when the body only slightly
	// exceeds the limit, shrink by at least 5% per attempt so we converge in
	// 1-2 rounds instead of crawling at 2%/round (each round re-decodes and
	// re-encodes every inline image, which is the dominant CPU cost).
	if scale >= 0.95 {
		return 0.95
	}
	if scale < 0.01 {
		return 0.01
	}
	return scale
}

func collectGeminiInlineImageRefs(value interface{}) []geminiInlineImageRef {
	var refs []geminiInlineImageRef
	var walk func(interface{})
	walk = func(v interface{}) {
		switch typed := v.(type) {
		case map[string]interface{}:
			for _, key := range []string{"inlineData", "inline_data"} {
				inline, ok := typed[key].(map[string]interface{})
				if !ok {
					continue
				}
				if ref, ok := geminiInlineImageRefFromMap(inline); ok {
					refs = append(refs, ref)
				}
			}
			for _, child := range typed {
				walk(child)
			}
		case []interface{}:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(value)
	return refs
}

func geminiInlineImageRefFromMap(inline map[string]interface{}) (geminiInlineImageRef, bool) {
	dataKey, data, ok := stringValueForKeys(inline, "data")
	if !ok || strings.TrimSpace(data) == "" {
		return geminiInlineImageRef{}, false
	}
	mimeKey, mimeType, _ := stringValueForKeys(inline, "mimeType", "mime_type")
	if strings.TrimSpace(mimeType) == "" && strings.HasPrefix(strings.TrimSpace(data), "data:") {
		mimeType, _ = parseDataURI(strings.TrimSpace(data))
	}
	if strings.TrimSpace(mimeType) != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(mimeType)), "image/") {
		return geminiInlineImageRef{}, false
	}
	if mimeKey == "" {
		mimeKey = "mimeType"
	}
	return geminiInlineImageRef{
		inline:   inline,
		dataKey:  dataKey,
		mimeKey:  mimeKey,
		mimeType: strings.TrimSpace(mimeType),
		data:     strings.TrimSpace(data),
	}, true
}

func stringValueForKeys(values map[string]interface{}, keys ...string) (string, string, bool) {
	for _, key := range keys {
		value, ok := values[key]
		if !ok {
			continue
		}
		str, ok := value.(string)
		if !ok {
			continue
		}
		return key, str, true
	}
	return "", "", false
}

func resizeGeminiInlineImage(ref geminiInlineImageRef, scale float64) (bool, error) {
	img, mimeType, err := decodeGeminiInlineImage(ref.mimeType, ref.data)
	if err != nil {
		return false, fmt.Errorf("decode inline image failed: %w", err)
	}
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	if width <= 0 || height <= 0 {
		return false, fmt.Errorf("inline image has invalid dimensions %dx%d", width, height)
	}

	newWidth := int(math.Floor(float64(width) * scale))
	newHeight := int(math.Floor(float64(height) * scale))
	if newWidth < 1 {
		newWidth = 1
	}
	if newHeight < 1 {
		newHeight = 1
	}
	if newWidth >= width && width > 1 {
		newWidth = width - 1
	}
	if newHeight >= height && height > 1 {
		newHeight = height - 1
	}
	if newWidth == width && newHeight == height {
		return false, nil
	}

	outMimeType, b64Data, err := encodeScaledGeminiInlineImage(img, mimeType, newWidth, newHeight)
	if err != nil {
		return false, err
	}
	ref.inline[ref.dataKey] = b64Data
	ref.inline[ref.mimeKey] = outMimeType
	return true, nil
}

func decodeGeminiInlineImage(mimeType, data string) (image.Image, string, error) {
	if strings.HasPrefix(data, "data:") {
		parsedMimeType, parsedData := parseDataURI(data)
		if parsedMimeType == "" || parsedData == "" {
			return nil, "", fmt.Errorf("invalid data URI")
		}
		mimeType = parsedMimeType
		data = parsedData
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, "", fmt.Errorf("base64 decode failed: %w", err)
	}

	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		if webpImg, webpErr := webp.Decode(bytes.NewReader(raw)); webpErr == nil {
			if strings.TrimSpace(mimeType) == "" {
				mimeType = "image/webp"
			}
			return webpImg, mimeType, nil
		}
		return nil, "", err
	}
	if strings.TrimSpace(mimeType) == "" && format != "" {
		if format == "jpeg" {
			format = "jpg"
		}
		mimeType = "image/" + format
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "image/png"
	}
	return img, mimeType, nil
}

func encodeScaledGeminiInlineImage(src image.Image, mimeType string, width, height int) (string, string, error) {
	outMimeType := nanoBananaScaledImageMimeType(mimeType)
	dstRect := image.Rect(0, 0, width, height)
	var buf bytes.Buffer

	if outMimeType == "image/png" {
		dst := image.NewNRGBA(dstRect)
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
		encoder := png.Encoder{CompressionLevel: png.BestCompression}
		if err := encoder.Encode(&buf, dst); err != nil {
			return "", "", fmt.Errorf("png encode failed: %w", err)
		}
	} else {
		dst := image.NewRGBA(dstRect)
		xdraw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, xdraw.Src)
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 90}); err != nil {
			return "", "", fmt.Errorf("jpeg encode failed: %w", err)
		}
	}

	return outMimeType, base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func nanoBananaScaledImageMimeType(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return "image/png"
	default:
		return "image/jpeg"
	}
}

// failGenerateImageTask 把任务标记为失败并落库。退款由 ProcessGenerateImageTask 的 defer 统一处理。
func failGenerateImageTask(task *model.Task, reason string) {
	task.Status = model.TaskStatusFailure
	task.FailReason = reason
	task.Progress = "100%"
	task.FinishTime = time.Now().Unix()
	clearImageTaskReplayRequest(task)
	if task.Action == "generateContent" {
		SetGenerateContentRequestOmittedData(task, "failure")
	}
	_ = task.Update()
}

func failGenerateImageTaskWithDetail(task *model.Task, reason string, detail *model.TaskErrorDetail) {
	if detail != nil {
		task.PrivateData.ErrorDetail = detail
	}
	failGenerateImageTask(task, reason)
}

func failGenerateImageTaskWithRelayError(task *model.Task, relayErr *types.NewAPIError, headers http.Header) {
	reason := "上游返回错误"
	if relayErr != nil {
		reason = fmt.Sprintf("上游返回错误: %s", relayErr.MaskSensitiveErrorWithStatusCode())
	}
	failGenerateImageTaskWithDetail(task, reason, buildGenerateImageTaskErrorDetail(relayErr, headers))
}

// imageUpstreamUsageDetail 记录"上游返回 200 却没给图"这一事实及上游回显的 token 用量，仅供核对。
// 计费按实际交付的图片张数：没有交付图片即视为 0 张，失败退款逻辑照常全额退还预扣。
func imageUpstreamUsageDetail(promptTokens, completionTokens int) *model.TaskErrorDetail {
	return &model.TaskErrorDetail{
		UpstreamStatus:           http.StatusOK,
		UpstreamPromptTokens:     promptTokens,
		UpstreamCompletionTokens: completionTokens,
	}
}

func buildGenerateImageTaskErrorDetail(relayErr *types.NewAPIError, headers http.Header) *model.TaskErrorDetail {
	detail := &model.TaskErrorDetail{}
	if relayErr != nil {
		detail.UpstreamStatus = relayErr.StatusCode
		openAIError := relayErr.ToOpenAIError()
		detail.UpstreamCode = stringifyImageUpstreamCode(openAIError.Code)
		detail.UpstreamType = openAIError.Type
	}
	if headers != nil {
		detail.RetryAfterSeconds = parseRetryAfterSeconds(headers.Get("Retry-After"))
	}
	if isRetryableImageUpstreamStatus(detail.UpstreamStatus) {
		detail.RetryAction = imageRetryActionResubmit
		if detail.RetryAfterSeconds == 0 {
			detail.RetryAfterSeconds = defaultImageRetryAfterSeconds(detail.UpstreamStatus)
		}
	}
	if detail.UpstreamStatus == 0 && detail.UpstreamCode == "" && detail.UpstreamType == "" &&
		detail.RetryAfterSeconds == 0 && detail.RetryAction == "" {
		return nil
	}
	return detail
}

func stringifyImageUpstreamCode(code any) string {
	if code == nil {
		return ""
	}
	if value, ok := code.(string); ok {
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(fmt.Sprintf("%v", code))
}

func parseRetryAfterSeconds(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds > 0 {
			return seconds
		}
		return 0
	}
	retryAt, err := time.Parse(http.TimeFormat, value)
	if err != nil {
		return 0
	}
	seconds := int(time.Until(retryAt).Seconds())
	if seconds > 0 {
		return seconds
	}
	return 0
}

func isRetryableImageUpstreamStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout, http.StatusRequestTimeout:
		return true
	default:
		return false
	}
}

func defaultImageRetryAfterSeconds(status int) int {
	switch status {
	case http.StatusTooManyRequests:
		return 30
	case http.StatusServiceUnavailable:
		return 60
	case http.StatusBadGateway, http.StatusGatewayTimeout, http.StatusRequestTimeout:
		return 15
	default:
		return 0
	}
}

type generateImageUpstreamTrace struct {
	mu sync.Mutex

	startedAt          time.Time
	dnsStartedAt       time.Time
	dnsDoneAt          time.Time
	connectStartedAt   time.Time
	connectDoneAt      time.Time
	tlsStartedAt       time.Time
	tlsDoneAt          time.Time
	gotConnAt          time.Time
	wroteRequestAt     time.Time
	firstResponseAt    time.Time
	connectionReused   bool
	connectionWasIdle  bool
	connectionIdleTime time.Duration
	wroteRequestError  bool
	requestWrites      int
}

func newGenerateImageUpstreamTrace(startedAt time.Time) (*generateImageUpstreamTrace, *httptrace.ClientTrace) {
	timing := &generateImageUpstreamTrace{startedAt: startedAt}
	trace := &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) {
			timing.mu.Lock()
			if timing.dnsStartedAt.IsZero() {
				timing.dnsStartedAt = time.Now()
			}
			timing.mu.Unlock()
		},
		DNSDone: func(httptrace.DNSDoneInfo) {
			timing.mu.Lock()
			timing.dnsDoneAt = time.Now()
			timing.mu.Unlock()
		},
		ConnectStart: func(_, _ string) {
			timing.mu.Lock()
			if timing.connectStartedAt.IsZero() {
				timing.connectStartedAt = time.Now()
			}
			timing.mu.Unlock()
		},
		ConnectDone: func(_, _ string, err error) {
			if err != nil {
				return
			}
			timing.mu.Lock()
			timing.connectDoneAt = time.Now()
			timing.mu.Unlock()
		},
		TLSHandshakeStart: func() {
			timing.mu.Lock()
			timing.tlsStartedAt = time.Now()
			timing.mu.Unlock()
		},
		TLSHandshakeDone: func(tls.ConnectionState, error) {
			timing.mu.Lock()
			timing.tlsDoneAt = time.Now()
			timing.mu.Unlock()
		},
		GotConn: func(info httptrace.GotConnInfo) {
			timing.mu.Lock()
			timing.gotConnAt = time.Now()
			timing.connectionReused = info.Reused
			timing.connectionWasIdle = info.WasIdle
			timing.connectionIdleTime = info.IdleTime
			timing.mu.Unlock()
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			timing.mu.Lock()
			timing.wroteRequestAt = time.Now()
			timing.wroteRequestError = info.Err != nil
			timing.requestWrites++
			timing.mu.Unlock()
		},
		GotFirstResponseByte: func() {
			timing.mu.Lock()
			timing.firstResponseAt = time.Now()
			timing.mu.Unlock()
		},
	}
	return timing, trace
}

func generateImageDurationMilliseconds(start, end time.Time) float64 {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return -1
	}
	return end.Sub(start).Seconds() * 1000
}

func traceGenerateImageUpstreamRequest(
	ctx context.Context,
	c *gin.Context,
	task *model.Task,
	relayInfo *relaycommon.RelayInfo,
	provider string,
	requestBytes int64,
	request func() (any, error),
) (any, error) {
	startedAt := time.Now()
	timing, trace := newGenerateImageUpstreamTrace(startedAt)
	previousTrace, hadPreviousTrace := c.Get(common.UpstreamHTTPTraceKey)
	c.Set(common.UpstreamHTTPTraceKey, trace)
	response, err := request()
	if hadPreviousTrace {
		c.Set(common.UpstreamHTTPTraceKey, previousTrace)
	} else {
		c.Set(common.UpstreamHTTPTraceKey, nil)
	}
	finishedAt := time.Now()

	timing.mu.Lock()
	dnsMilliseconds := generateImageDurationMilliseconds(timing.dnsStartedAt, timing.dnsDoneAt)
	connectMilliseconds := generateImageDurationMilliseconds(timing.connectStartedAt, timing.connectDoneAt)
	tlsMilliseconds := generateImageDurationMilliseconds(timing.tlsStartedAt, timing.tlsDoneAt)
	connectionWaitMilliseconds := generateImageDurationMilliseconds(timing.startedAt, timing.gotConnAt)
	requestWriteMilliseconds := generateImageDurationMilliseconds(timing.gotConnAt, timing.wroteRequestAt)
	upstreamWaitMilliseconds := generateImageDurationMilliseconds(timing.wroteRequestAt, timing.firstResponseAt)
	responseHeaderMilliseconds := generateImageDurationMilliseconds(timing.firstResponseAt, finishedAt)
	connectionReused := timing.connectionReused
	connectionWasIdle := timing.connectionWasIdle
	connectionIdleMilliseconds := timing.connectionIdleTime.Seconds() * 1000
	wroteRequestError := timing.wroteRequestError
	transportAttempts := timing.requestWrites
	timing.mu.Unlock()
	requestMegabitsPerSecond := -1.0
	if requestWriteMilliseconds > 0 && requestBytes >= 0 {
		requestMegabitsPerSecond = float64(requestBytes) * 8 / 1000 / requestWriteMilliseconds
	}

	status := 0
	protocol := "unknown"
	if httpResponse, ok := response.(*http.Response); ok && httpResponse != nil {
		status = httpResponse.StatusCode
		protocol = httpResponse.Proto
	}
	audit := task.PrivateData.GenerateImageTiming
	if audit == nil {
		audit = &model.GenerateImageTimingAudit{}
		task.PrivateData.GenerateImageTiming = audit
	}
	audit.UpstreamAttempts++
	if requestBytes > 0 {
		audit.UpstreamRequestBytes += requestBytes
	}
	audit.UpstreamTotalMs += finishedAt.Sub(startedAt).Seconds() * 1000
	if connectionWaitMilliseconds >= 0 {
		audit.UpstreamConnectionMs += connectionWaitMilliseconds
	}
	if requestWriteMilliseconds >= 0 {
		audit.UpstreamRequestWriteMs += requestWriteMilliseconds
	}
	if upstreamWaitMilliseconds >= 0 {
		audit.UpstreamWaitMs += upstreamWaitMilliseconds
	}
	if responseHeaderMilliseconds >= 0 {
		audit.UpstreamResponseHeaderMs += responseHeaderMilliseconds
	}
	if status > 0 {
		audit.UpstreamStatus = status
	}
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=upstream_headers task=%s request_id=%s provider=%s model=%s channel=%d attempt=%d transport_attempts=%d status=%d protocol=%s request_bytes=%d total_ms=%.3f dns_ms=%.3f connect_ms=%.3f tls_ms=%.3f connection_wait_ms=%.3f request_write_ms=%.3f request_mbps=%.3f upstream_wait_ms=%.3f response_header_ms=%.3f conn_reused=%t conn_was_idle=%t conn_idle_ms=%.3f write_error=%t request_error=%t",
		task.TaskID,
		task.PrivateData.RequestID,
		provider,
		relayInfo.UpstreamModelName,
		task.ChannelId,
		len(task.PrivateData.UsedChannels),
		transportAttempts,
		status,
		protocol,
		requestBytes,
		finishedAt.Sub(startedAt).Seconds()*1000,
		dnsMilliseconds,
		connectMilliseconds,
		tlsMilliseconds,
		connectionWaitMilliseconds,
		requestWriteMilliseconds,
		requestMegabitsPerSecond,
		upstreamWaitMilliseconds,
		responseHeaderMilliseconds,
		connectionReused,
		connectionWasIdle,
		connectionIdleMilliseconds,
		wroteRequestError,
		err != nil,
	))
	return response, err
}

// doGenerateImageRequestWithStatusRetry applies the global relay retry policy
// (retry count and retry status codes) to unified asynchronous image requests.
// Before each retry it calls switchChannel, when given, which may move the
// task to another channel serving the same model, as synchronous relay
// retries do; billing stays on the snapshot frozen at submission.
func doGenerateImageRequestWithStatusRetry(ctx context.Context, task *model.Task, request func() (any, error), switchChannel func(retry int)) (*http.Response, *types.NewAPIError, error) {
	for retry := 0; ; retry++ {
		if retry > 0 && switchChannel != nil {
			switchChannel(retry)
		}
		task.PrivateData.UsedChannels = append(task.PrivateData.UsedChannels, strconv.Itoa(task.ChannelId))
		resp, err := request()
		if err != nil {
			// A connection failure is retried like a retryable status, on the
			// next channel when one is available.
			if retry < common.RetryTimes {
				logger.LogInfo(ctx, fmt.Sprintf(
					"generate_image: task=%s channel=%d retrying upstream after request error, retry=%d/%d: %v",
					task.TaskID, task.ChannelId, retry+1, common.RetryTimes, err,
				))
				continue
			}
			return nil, nil, err
		}
		httpResp, ok := resp.(*http.Response)
		if !ok || httpResp == nil {
			return nil, nil, fmt.Errorf("上游返回了无效的 HTTP 响应")
		}
		if httpResp.StatusCode == http.StatusOK {
			return httpResp, nil, nil
		}

		relayErr := RelayErrorHandler(ctx, httpResp, false)
		if retry >= common.RetryTimes || !operation_setting.ShouldRetryByStatusCode(httpResp.StatusCode) {
			return httpResp, relayErr, nil
		}

		_ = httpResp.Body.Close()
		logger.LogInfo(ctx, fmt.Sprintf(
			"generate_image: task=%s channel=%d retrying upstream after status=%d, retry=%d/%d",
			task.TaskID, task.ChannelId, httpResp.StatusCode, retry+1, common.RetryTimes,
		))
	}
}

func imageTaskAdminInfo(task *model.Task) map[string]interface{} {
	adminInfo := map[string]interface{}{"use_channel": task.PrivateData.UsedChannels}
	if task.PrivateData.GenerateImageTiming != nil {
		adminInfo["generate_image_timing"] = task.PrivateData.GenerateImageTiming
	}
	return adminInfo
}

// newAsyncGinContext 构造一个用于异步执行的最小 gin.Context，并写入用户名供日志使用。
func newAsyncGinContext(task *model.Task) *gin.Context {
	requestContext := context.Background()
	if task.PrivateData.RequestID != "" {
		requestContext = context.WithValue(requestContext, common.RequestIdKey, task.PrivateData.RequestID)
	}
	c := &gin.Context{
		Request: &http.Request{
			Method: "POST",
			Header: http.Header{"Content-Type": []string{"application/json"}},
			Body:   http.NoBody,
		},
	}
	c.Request = c.Request.WithContext(requestContext)
	c.Set(common.RequestIdKey, task.PrivateData.RequestID)
	if user, err := model.GetUserById(task.UserId, false); err == nil {
		c.Set("username", user.Username)
	}
	return c
}

// ProcessGenerateImageTask 是统一生图端点的异步处理入口，按 task.Action 分发到具体 provider。
func ProcessGenerateImageTask(ctx context.Context, task *model.Task, requestData ...any) {
	// Midjourney resumes through its upstream task id and keeps its own claim.
	tracksRuns := task.Action != "vodMJGenerate"
	if tracksRuns {
		if !beginImageTaskRun(task) {
			return
		}
		defer endImageTaskRun(task)
	}
	defer func() {
		if r := recover(); r != nil {
			logger.LogError(ctx, fmt.Sprintf("generate_image: panic recovered: %v", r))
			failGenerateImageTask(task, fmt.Sprintf("内部错误 (panic): %v", r))
		}
		if task.Status == model.TaskStatusFailure {
			if task.Action == "generateContent" {
				SetGenerateContentRequestOmittedData(task, "failure")
				_ = task.Update()
			}
			RefundFailedTaskQuotaByUpstreamUsage(ctx, task)
		}
	}()

	c := newAsyncGinContext(task)

	taskStartUpdateStartedAt := time.Now()
	if !tracksRuns {
		task.Status = model.TaskStatusInProgress
		task.StartTime = time.Now().Unix()
		task.Progress = "50%"
		_ = task.Update()
	}
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=task_start task=%s request_id=%s model=%s channel=%d task_start_update_ms=%.3f coarse_queue_ms=%d",
		task.TaskID, task.PrivateData.RequestID, task.Properties.OriginModelName, task.ChannelId, time.Since(taskStartUpdateStartedAt).Seconds()*1000, (task.StartTime-task.SubmitTime)*1000,
	))

	switch task.Action {
	case "generateContent":
		var nativeReq map[string]interface{}
		if len(requestData) > 0 {
			nativeReq, _ = requestData[0].(map[string]interface{})
		}
		processGenerateImageGemini(ctx, c, task, nativeReq)
	case "vodMJGenerate":
		var asyncReq *dto.AsyncImageRequest
		if len(requestData) > 0 {
			asyncReq, _ = requestData[0].(*dto.AsyncImageRequest)
		}
		processGenerateImageVodMJ(ctx, c, task, asyncReq)
	default:
		var asyncReq *dto.AsyncImageRequest
		if len(requestData) > 0 {
			asyncReq, _ = requestData[0].(*dto.AsyncImageRequest)
		}
		processGenerateImageOpenAI(ctx, c, task, asyncReq)
	}
}

// buildGenerateImageRelayInfo 构造处理阶段所需的 RelayInfo（含渠道密钥、模型映射、价格）。
func buildGenerateImageRelayInfo(c *gin.Context, task *model.Task, relayMode int) (*relaycommon.RelayInfo, error) {
	channel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil {
		return nil, fmt.Errorf("获取渠道信息失败: %v", err)
	}
	apiType, _ := common.ChannelType2APIType(channel.Type)
	key, keyIndex, keyErr := channel.GetNextEnabledKey()
	if keyErr != nil {
		return nil, fmt.Errorf("获取渠道密钥失败: %v", keyErr.Error())
	}
	upstreamModelName := ApplyModelMapping(task.Properties.OriginModelName, channel.ModelMapping)
	relayInfo := &relaycommon.RelayInfo{
		UserId:          task.UserId,
		UserGroup:       common.GetContextKeyString(c, constant.ContextKeyUserGroup),
		UsingGroup:      task.Group,
		RelayMode:       relayMode,
		OriginModelName: task.Properties.OriginModelName,
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{PublicTaskID: task.TaskID},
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
			IsModelMapped:        upstreamModelName != task.Properties.OriginModelName,
			ChannelOtherSettings: channel.GetOtherSettings(),
		},
	}
	// 提交时冻结的令牌「结果存储」选择优先于渠道输出策略。
	relayInfo.ChannelOtherSettings.ImageOutputStrategy = kitdto.EffectiveImageOutputStrategy(
		task.PrivateData.OutputStorage, relayInfo.ChannelOtherSettings.ImageOutputStrategy)
	// 异步 goroutine 没有真实 HTTP 请求,必须显式设置 RequestURLPath 供适配器拼 URL
	relayInfo.RequestURLPath = asyncImageRequestURLPath(relayMode, upstreamModelName)
	if CalculatePriceFunc != nil {
		if priceData, err := CalculatePriceFunc(c, relayInfo); err == nil {
			relayInfo.PriceData = priceData
		}
	}
	return relayInfo, nil
}

// processGenerateImageGemini 处理 Gemini 原生 generateContent 路径。
// 上游图片可由 inlineData(base64) 或 fileData(URL) 返回，再按渠道图片输出策略处理。
func processGenerateImageGemini(ctx context.Context, c *gin.Context, task *model.Task, requestBody map[string]interface{}) {
	if requestBody == nil && task.PrivateData.ImageReplay != nil && len(task.PrivateData.ImageReplay.Request) > 0 {
		rebuilt, err := rebuildGenerateImageGeminiRequest(ctx, task)
		if err != nil {
			failGenerateImageTask(task, fmt.Sprintf("重建请求失败: %v", err))
			return
		}
		requestBody = rebuilt
	}
	if requestBody == nil {
		if err := task.GetData(&requestBody); err != nil {
			failGenerateImageTask(task, fmt.Sprintf("解析请求数据失败: %v", err))
			return
		}
	}
	if omitted, _ := requestBody["omitted"].(bool); omitted {
		failGenerateImageTask(task, "任务请求数据已省略，无法重新处理")
		return
	}
	normalizeGenerateImageGeminiRequest(requestBody)

	relayInfo, err := buildGenerateImageRelayInfo(c, task, relayconstant.RelayModeGemini)
	if err != nil {
		failGenerateImageTask(task, err.Error())
		return
	}

	var jsonData []byte
	jsonData, err = marshalGeminiGenerateContentRequest(requestBody)
	if err != nil {
		failGenerateImageTask(task, err.Error())
		return
	}

	if GetGeminiAdaptorFunc == nil {
		failGenerateImageTask(task, "内部错误：Gemini 适配器未初始化")
		return
	}
	adaptor := GetGeminiAdaptorFunc(relayInfo.ApiType)
	if adaptor == nil {
		failGenerateImageTask(task, fmt.Sprintf("不支持的 API 类型: %d", relayInfo.ApiType))
		return
	}
	adaptor.Init(relayInfo)

	logger.LogInfo(ctx, fmt.Sprintf("generate_image(gemini): model=%s, baseUrl=%s, bodyLen=%d",
		relayInfo.UpstreamModelName, relayInfo.ChannelBaseUrl, len(jsonData)))

	switchChannel := func(retry int) {
		next := nextGenerateImageChannel(task, retry)
		if next == nil {
			return
		}
		previous := task.ChannelId
		task.ChannelId = next.Id
		nextRelayInfo, buildErr := buildGenerateImageRelayInfo(c, task, relayconstant.RelayModeGemini)
		var nextAdaptor GeminiAdaptor
		if buildErr == nil {
			nextAdaptor = GetGeminiAdaptorFunc(nextRelayInfo.ApiType)
		}
		nextBody := jsonData
		switch {
		case buildErr != nil || nextAdaptor == nil:
			buildErr = fmt.Errorf("channel %d cannot serve the request", next.Id)
		case task.PrivateData.ImageReplay != nil && len(task.PrivateData.ImageReplay.Request) > 0:
			// The reference images follow the new channel's fileData capability.
			var rebuilt map[string]interface{}
			if rebuilt, buildErr = rebuildGenerateImageGeminiRequest(ctx, task); buildErr == nil {
				normalizeGenerateImageGeminiRequest(rebuilt)
				nextBody, buildErr = marshalGeminiGenerateContentRequest(rebuilt)
			}
		case nextRelayInfo.ChannelOtherSettings.GeminiFileDataEnabled != relayInfo.ChannelOtherSettings.GeminiFileDataEnabled:
			buildErr = fmt.Errorf("channel %d needs a rebuilt request", next.Id)
		}
		if buildErr != nil {
			logger.LogWarn(ctx, fmt.Sprintf("generate_image: task=%s stays on channel %d: %v", task.TaskID, previous, buildErr))
			task.ChannelId = previous
			return
		}
		nextAdaptor.Init(nextRelayInfo)
		relayInfo, adaptor, jsonData = nextRelayInfo, nextAdaptor, nextBody
		logger.LogInfo(ctx, fmt.Sprintf("generate_image: task=%s retry=%d switched channel %d -> %d", task.TaskID, retry, previous, next.Id))
	}
	httpResp, relayErr, err := doGenerateImageRequestWithStatusRetry(ctx, task, func() (any, error) {
		return traceGenerateImageUpstreamRequest(ctx, c, task, relayInfo, "gemini", int64(len(jsonData)), func() (any, error) {
			return adaptor.DoRequest(c, relayInfo, bytes.NewReader(jsonData))
		})
	}, switchChannel)
	if err != nil {
		failGenerateImageTask(task, fmt.Sprintf("请求上游失败: %v", err))
		return
	}
	defer httpResp.Body.Close()
	if relayErr != nil {
		logger.LogError(ctx, fmt.Sprintf("generate_image(gemini): upstream error status=%d: %s", httpResp.StatusCode, relayErr.Error()))
		failGenerateImageTaskWithRelayError(task, relayErr, httpResp.Header)
		return
	}
	bodyReadStartedAt := time.Now()
	bodyBytes, err := io.ReadAll(httpResp.Body)
	bodyReadDuration := time.Since(bodyReadStartedAt)
	audit := task.PrivateData.GenerateImageTiming
	if audit == nil {
		audit = &model.GenerateImageTimingAudit{}
		task.PrivateData.GenerateImageTiming = audit
	}
	audit.UpstreamResponseBytes += int64(len(bodyBytes))
	audit.UpstreamResponseReadMs += bodyReadDuration.Seconds() * 1000
	audit.UpstreamTotalMs += bodyReadDuration.Seconds() * 1000
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=upstream_body task=%s request_id=%s provider=gemini channel=%d body_bytes=%d body_read_ms=%.3f read_error=%t",
		task.TaskID, task.PrivateData.RequestID, task.ChannelId, len(bodyBytes), bodyReadDuration.Seconds()*1000, err != nil,
	))
	if err != nil {
		failGenerateImageTask(task, fmt.Sprintf("读取响应失败: %v", err))
		return
	}

	parseStartedAt := time.Now()
	var geminiResp map[string]interface{}
	if err := common.Unmarshal(bodyBytes, &geminiResp); err != nil {
		failGenerateImageTask(task, fmt.Sprintf("解析响应失败: %v; 上游响应: %s", err, imageUpstreamResponseExcerpt(bodyBytes)))
		return
	}

	promptTokens, completionTokens, tokenDetails := extractGeminiUsage(geminiResp)
	images := extractGeminiImages(geminiResp)
	if len(images) == 0 {
		failGenerateImageTaskWithoutImage(task, bodyBytes, promptTokens, completionTokens)
		return
	}
	parseDuration := time.Since(parseStartedAt)
	audit.ResponseParseMs += parseDuration.Seconds() * 1000
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=response_parse task=%s request_id=%s provider=gemini channel=%d images=%d parse_ms=%.3f",
		task.TaskID, task.PrivateData.RequestID, task.ChannelId, len(images), parseDuration.Seconds()*1000,
	))
	imageOutputStrategy := relayInfo.ChannelOtherSettings.ImageOutputStrategy
	images, outputTiming, err := prepareGenerateImageResultsWithStrategyTiming(ctx, images, task.Properties.RequestHost, imageOutputStrategy)
	outputTiming.applyToAudit(audit)
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=output_storage task=%s request_id=%s provider=gemini channel=%d strategy=%s images=%d source_base64=%d source_url=%d download_ms=%.3f download_attempts=%d download_chunks=%d upload_ms=%.3f upload_mbps=%.3f upload_transport_attempts=%d upload_connection_wait_ms=%.3f upload_request_write_ms=%.3f upload_server_wait_ms=%.3f upload_conn_reused=%t total_ms=%.3f output_bytes=%d storage_error=%t",
		task.TaskID, task.PrivateData.RequestID, task.ChannelId, imageOutputStrategy, len(images), outputTiming.SourceBase64, outputTiming.SourceURL, outputTiming.Download.Seconds()*1000, outputTiming.DownloadAttempts, outputTiming.DownloadChunks, outputTiming.Upload.Seconds()*1000, outputTiming.UploadMegabitsPerSecond(), outputTiming.UploadTransportAttempts, outputTiming.UploadConnectionWaitMilliseconds, outputTiming.UploadRequestWriteMilliseconds, outputTiming.UploadServerWaitMilliseconds, outputTiming.UploadConnectionReused, outputTiming.Total.Seconds()*1000, outputTiming.OutputBytes, err != nil,
	))
	if err != nil {
		failGenerateImageTask(task, fmt.Sprintf("上传图片到对象存储失败: %v", err))
		return
	}

	finalizeGenerateImageTask(ctx, task, images, promptTokens, completionTokens, tokenDetails,
		relayInfo.UpstreamModelName, relayInfo.IsModelMapped, asString(geminiResp["modelVersion"]))
}

// extractGeminiUsage 从 Gemini 响应的 usageMetadata 提取 token 用量。
func extractGeminiUsage(geminiResp map[string]interface{}) (promptTokens, completionTokens int, details map[string]interface{}) {
	details = map[string]interface{}{}
	usage, ok := geminiResp["usageMetadata"].(map[string]interface{})
	if !ok {
		return 0, 0, details
	}
	counts := make(map[string]int)
	for _, key := range []string{"promptTokenCount", "candidatesTokenCount", "totalTokenCount", "thoughtsTokenCount", "cachedContentTokenCount"} {
		if count, ok := usage[key].(float64); ok {
			counts[key] = max(0, common.QuotaFromFloat(count))
		}
	}
	promptTokens = counts["promptTokenCount"]
	completionTokens = common.QuotaFromFloat(float64(counts["candidatesTokenCount"]) + float64(counts["thoughtsTokenCount"]))
	details["total_tokens"] = counts["totalTokenCount"]
	details["thought_tokens"] = counts["thoughtsTokenCount"]
	input := kitdto.InputTokenDetails{CachedTokens: counts["cachedContentTokenCount"]}
	for _, key := range []string{"promptTokensDetails", "cacheTokensDetails", "candidatesTokensDetails"} {
		modalities := make(map[string]float64)
		if entries, ok := usage[key].([]interface{}); ok {
			for _, entry := range entries {
				if entry, ok := entry.(map[string]interface{}); ok {
					modality, _ := entry["modality"].(string)
					if count, ok := entry["tokenCount"].(float64); ok {
						modalities[modality] += float64(max(0, common.QuotaFromFloat(count)))
					}
				}
			}
		}
		for modality, count := range modalities {
			tokens := common.QuotaFromFloat(count)
			switch key {
			case "promptTokensDetails":
				switch modality {
				case "TEXT":
					input.TextTokens = tokens
				case "IMAGE":
					input.ImageTokens = tokens
				case "AUDIO":
					input.AudioTokens = tokens
				}
			case "cacheTokensDetails":
				if input.CachedTokensDetails == nil {
					input.CachedTokensDetails = &kitdto.CachedTokenDetails{}
				}
				switch modality {
				case "TEXT":
					input.CachedTokensDetails.TextTokens = &tokens
				case "IMAGE":
					input.CachedTokensDetails.ImageTokens = &tokens
				case "AUDIO":
					input.CachedTokensDetails.AudioTokens = &tokens
				}
			case "candidatesTokensDetails":
				switch modality {
				case "IMAGE":
					details["image_output_tokens"] = tokens
				case "AUDIO":
					details["audio_output_tokens"] = tokens
				}
			}
		}
	}
	details["input_token_details"] = input
	return promptTokens, completionTokens, details
}

// extractGeminiImages 从 Gemini 响应的 candidates.parts 提取图片，跳过 thought 部分。
// 图片既可能以内联 base64（inlineData）返回，也可能以文件 URL（fileData）返回。
func extractGeminiImages(geminiResp map[string]interface{}) []dto.GenerateImageData {
	var images []dto.GenerateImageData
	candidates, ok := geminiResp["candidates"].([]interface{})
	if !ok {
		return images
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
			partMap, ok := part.(map[string]interface{})
			if !ok {
				continue
			}
			if isThought, _ := partMap["thought"].(bool); isThought {
				continue
			}
			if inlineData, ok := partMap["inlineData"].(map[string]interface{}); ok {
				b64, _ := inlineData["data"].(string)
				if b64 != "" {
					mimeType := "image/png"
					if mt, ok := inlineData["mimeType"].(string); ok && mt != "" {
						mimeType = mt
					}
					images = append(images, dto.GenerateImageData{B64Json: b64, MimeType: mimeType})
					continue
				}
			}

			fileData, ok := partMap["fileData"].(map[string]interface{})
			if !ok {
				continue
			}
			fileURI, _ := fileData["fileUri"].(string)
			fileURI = strings.TrimSpace(fileURI)
			if fileURI == "" {
				continue
			}
			mimeType := "image/png"
			if mt, ok := fileData["mimeType"].(string); ok && strings.TrimSpace(mt) != "" {
				mimeType = strings.TrimSpace(mt)
			}
			images = append(images, dto.GenerateImageData{Url: fileURI, MimeType: mimeType})
		}
	}
	return images
}

// asString 安全地把 interface{} 转为 string。
func asString(v interface{}) string {
	s, _ := v.(string)
	return s
}

// processGenerateImageOpenAI 处理通用 OpenAI image 适配器路径（兜底 provider）。
// 任务数据存的是 dto.AsyncImageRequest。上游 url 原样保留，b64_json 上传到对象存储后返回 URL。
func processGenerateImageOpenAI(ctx context.Context, c *gin.Context, task *model.Task, asyncReqInput *dto.AsyncImageRequest) {
	var asyncReq dto.AsyncImageRequest
	if asyncReqInput != nil {
		asyncReq = *asyncReqInput
	} else if replay := task.PrivateData.ImageReplay; replay != nil && len(replay.Request) > 0 {
		var req dto.GenerateImageRequest
		if err := common.Unmarshal(replay.Request, &req); err != nil {
			failGenerateImageTask(task, fmt.Sprintf("解析任务数据失败: %v", err))
			return
		}
		asyncReq = *GenerateImageToAsyncRequest(&req)
	} else if err := task.GetData(&asyncReq); err != nil {
		failGenerateImageTask(task, fmt.Sprintf("解析任务数据失败: %v", err))
		return
	}

	var imageReq *dto.ImageRequest
	var err error
	seedreamRequest := task.Action == "seedreamGenerate" || isSeedreamModelName(task.Properties.OriginModelName)
	miniMaxRequest := IsMiniMaxH3ImageModelName(task.Properties.OriginModelName)
	if miniMaxRequest {
		// MiniMax H3 takes references as image_url values on its JSON edits
		// endpoint; the body is built from asyncReq for each attempt.
		imageReq = newAsyncOpenAIImageRequest(&asyncReq, nil, nil)
	} else if seedreamRequest {
		// Seedream accepts text-to-image and image-to-image on the same JSON
		// generations endpoint. Keep public URLs intact and map images -> image.
		imageReq, err = newAsyncSeedreamImageRequest(&asyncReq)
	} else {
		// OpenAI edits requires uploaded image bytes, so URL references are
		// resolved to data URIs before the multipart body is built.
		var resolvedImage, resolvedImages json.RawMessage
		resolvedImage, resolvedImages, err = resolveReferenceImagesForUpstream(asyncReq.Image, asyncReq.Images)
		if err == nil {
			imageReq = newAsyncOpenAIImageRequest(&asyncReq, resolvedImage, resolvedImages)
		}
	}
	if err != nil {
		failGenerateImageTask(task, fmt.Sprintf("准备参考图片失败: %v", err))
		return
	}

	relayMode := asyncOpenAIImageRelayMode(imageReq)
	if seedreamRequest {
		relayMode = relayconstant.RelayModeImagesGenerations
	}
	if miniMaxRequest {
		relayMode = relayconstant.RelayModeImagesGenerations
		if len(asyncReq.Images) > 0 {
			relayMode = relayconstant.RelayModeImagesEdits
		}
	}
	relayInfo, err := buildGenerateImageRelayInfo(c, task, relayMode)
	if err != nil {
		failGenerateImageTask(task, err.Error())
		return
	}
	relayInfo.Request = imageReq

	if GetImageAdaptorFunc == nil {
		failGenerateImageTask(task, "内部错误：适配器未初始化")
		return
	}
	adaptor := GetImageAdaptorFunc(relayInfo.ApiType)
	if adaptor == nil {
		failGenerateImageTask(task, fmt.Sprintf("不支持的 API 类型: %d", relayInfo.ApiType))
		return
	}
	adaptor.Init(relayInfo)

	upstreamImageReq := prepareAsyncOpenAIImageRequest(imageReq, relayInfo)
	relayInfo.Request = upstreamImageReq

	buildRequestBody := func() (io.Reader, int, error) {
		if miniMaxRequest {
			body, err := buildMiniMaxH3ImageBody(&asyncReq, relayInfo.UpstreamModelName)
			return bytes.NewReader(body), len(body), err
		}
		return buildAsyncOpenAIImageRequestBody(c, adaptor, relayInfo, upstreamImageReq)
	}
	requestBody, requestBodyLen, err := buildRequestBody()
	if err != nil {
		failGenerateImageTask(task, fmt.Sprintf("转换请求失败: %v", err))
		return
	}

	logger.LogInfo(ctx, fmt.Sprintf("generate_image(openai): model=%s, baseUrl=%s, bodyLen=%d",
		relayInfo.UpstreamModelName, relayInfo.ChannelBaseUrl, requestBodyLen))

	firstRequestBody := requestBody
	switchChannel := func(retry int) {
		next := nextGenerateImageChannel(task, retry)
		if next == nil {
			return
		}
		previous := task.ChannelId
		task.ChannelId = next.Id
		nextRelayInfo, buildErr := buildGenerateImageRelayInfo(c, task, relayMode)
		var nextAdaptor ImageAdaptor
		if buildErr == nil {
			nextAdaptor = GetImageAdaptorFunc(nextRelayInfo.ApiType)
		}
		if buildErr != nil || nextAdaptor == nil {
			logger.LogWarn(ctx, fmt.Sprintf("generate_image: task=%s stays on channel %d: channel %d cannot serve the request", task.TaskID, previous, next.Id))
			task.ChannelId = previous
			return
		}
		nextRelayInfo.Request = imageReq
		nextAdaptor.Init(nextRelayInfo)
		nextUpstreamImageReq := prepareAsyncOpenAIImageRequest(imageReq, nextRelayInfo)
		nextRelayInfo.Request = nextUpstreamImageReq
		relayInfo, adaptor, upstreamImageReq = nextRelayInfo, nextAdaptor, nextUpstreamImageReq
		firstRequestBody = nil
		logger.LogInfo(ctx, fmt.Sprintf("generate_image: task=%s retry=%d switched channel %d -> %d", task.TaskID, retry, previous, next.Id))
	}
	httpResp, relayErr, err := doGenerateImageRequestWithStatusRetry(ctx, task, func() (any, error) {
		if firstRequestBody != nil {
			body := firstRequestBody
			firstRequestBody = nil
			return traceGenerateImageUpstreamRequest(ctx, c, task, relayInfo, "openai", int64(requestBodyLen), func() (any, error) {
				return adaptor.DoRequest(c, relayInfo, body)
			})
		}
		requestBody, rebuiltRequestBodyLen, buildErr := buildRequestBody()
		if buildErr != nil {
			return nil, buildErr
		}
		return traceGenerateImageUpstreamRequest(ctx, c, task, relayInfo, "openai", int64(rebuiltRequestBodyLen), func() (any, error) {
			return adaptor.DoRequest(c, relayInfo, requestBody)
		})
	}, switchChannel)
	if err != nil {
		failGenerateImageTask(task, fmt.Sprintf("请求上游失败: %v", err))
		return
	}
	defer httpResp.Body.Close()
	if relayErr != nil {
		logger.LogError(ctx, fmt.Sprintf("generate_image(openai): upstream error status=%d: %s", httpResp.StatusCode, relayErr.Error()))
		failGenerateImageTaskWithRelayError(task, relayErr, httpResp.Header)
		return
	}
	bodyReadStartedAt := time.Now()
	bodyBytes, err := io.ReadAll(httpResp.Body)
	bodyReadDuration := time.Since(bodyReadStartedAt)
	audit := task.PrivateData.GenerateImageTiming
	if audit == nil {
		audit = &model.GenerateImageTimingAudit{}
		task.PrivateData.GenerateImageTiming = audit
	}
	audit.UpstreamResponseBytes += int64(len(bodyBytes))
	audit.UpstreamResponseReadMs += bodyReadDuration.Seconds() * 1000
	audit.UpstreamTotalMs += bodyReadDuration.Seconds() * 1000
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=upstream_body task=%s request_id=%s provider=openai channel=%d body_bytes=%d body_read_ms=%.3f read_error=%t",
		task.TaskID, task.PrivateData.RequestID, task.ChannelId, len(bodyBytes), bodyReadDuration.Seconds()*1000, err != nil,
	))
	if err != nil {
		failGenerateImageTask(task, fmt.Sprintf("读取响应失败: %v", err))
		return
	}

	parseStartedAt := time.Now()
	var imageResp dto.ImageResponse
	if err := common.Unmarshal(bodyBytes, &imageResp); err != nil {
		failGenerateImageTask(task, fmt.Sprintf("解析响应失败: %v; 上游响应: %s", err, imageUpstreamResponseExcerpt(bodyBytes)))
		return
	}

	promptTokens, completionTokens, tokenDetails, modelVersion := extractOpenAIImageUsage(bodyBytes)
	if len(imageResp.Data) == 0 {
		failGenerateImageTaskWithoutImage(task, bodyBytes, promptTokens, completionTokens)
		return
	}
	if len(imageResp.Data) > dto.MaxImageN || (asyncReq.LayerDecomposition != nil && *asyncReq.LayerDecomposition && len(imageResp.Data) > dto.MaxSeedreamLayerOutputs) {
		failGenerateImageTaskWithoutImage(task, bodyBytes, promptTokens, completionTokens)
		return
	}

	images := make([]dto.GenerateImageData, 0, len(imageResp.Data))
	for _, d := range imageResp.Data {
		if asyncReq.LayerDecomposition != nil && *asyncReq.LayerDecomposition && len(bytes.TrimSpace(d.Error)) > 0 && string(bytes.TrimSpace(d.Error)) != "null" {
			failGenerateImageTaskWithoutImage(task, bodyBytes, promptTokens, completionTokens)
			return
		}
		image := dto.GenerateImageData{
			Size:         d.Size,
			OutputFormat: d.OutputFormat,
			ZIndex:       d.ZIndex,
			BoundingBox:  d.BoundingBox,
			Name:         d.Name,
			Description:  d.Description,
		}
		if d.B64Json != "" {
			image.B64Json = d.B64Json
			image.MimeType = detectImageMimeType(d.B64Json)
			images = append(images, image)
		} else if d.Url != "" {
			image.Url = d.Url
			images = append(images, image)
		} else if asyncReq.LayerDecomposition != nil && *asyncReq.LayerDecomposition {
			failGenerateImageTaskWithoutImage(task, bodyBytes, promptTokens, completionTokens)
			return
		}
	}
	if len(images) == 0 {
		failGenerateImageTaskWithoutImage(task, bodyBytes, promptTokens, completionTokens)
		return
	}
	parseDuration := time.Since(parseStartedAt)
	audit.ResponseParseMs += parseDuration.Seconds() * 1000
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=response_parse task=%s request_id=%s provider=openai channel=%d images=%d parse_ms=%.3f",
		task.TaskID, task.PrivateData.RequestID, task.ChannelId, len(images), parseDuration.Seconds()*1000,
	))
	imageOutputStrategy := relayInfo.ChannelOtherSettings.ImageOutputStrategy
	images, outputTiming, err := prepareGenerateImageResultsWithStrategyTiming(ctx, images, task.Properties.RequestHost, imageOutputStrategy)
	outputTiming.applyToAudit(audit)
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=output_storage task=%s request_id=%s provider=openai channel=%d strategy=%s images=%d source_base64=%d source_url=%d download_ms=%.3f download_attempts=%d download_chunks=%d upload_ms=%.3f upload_mbps=%.3f upload_transport_attempts=%d upload_connection_wait_ms=%.3f upload_request_write_ms=%.3f upload_server_wait_ms=%.3f upload_conn_reused=%t total_ms=%.3f output_bytes=%d storage_error=%t",
		task.TaskID, task.PrivateData.RequestID, task.ChannelId, imageOutputStrategy, len(images), outputTiming.SourceBase64, outputTiming.SourceURL, outputTiming.Download.Seconds()*1000, outputTiming.DownloadAttempts, outputTiming.DownloadChunks, outputTiming.Upload.Seconds()*1000, outputTiming.UploadMegabitsPerSecond(), outputTiming.UploadTransportAttempts, outputTiming.UploadConnectionWaitMilliseconds, outputTiming.UploadRequestWriteMilliseconds, outputTiming.UploadServerWaitMilliseconds, outputTiming.UploadConnectionReused, outputTiming.Total.Seconds()*1000, outputTiming.OutputBytes, err != nil,
	))
	if err != nil {
		failGenerateImageTask(task, fmt.Sprintf("上传图片到对象存储失败: %v", err))
		return
	}

	finalizeGenerateImageTask(ctx, task, images, promptTokens, completionTokens, tokenDetails,
		relayInfo.UpstreamModelName, relayInfo.IsModelMapped, modelVersion)
}

type generateImageOutputTiming struct {
	Strategy                         string
	SourceBase64                     int
	SourceURL                        int
	OutputBytes                      int64
	Download                         time.Duration
	DownloadAttempts                 int
	DownloadChunks                   int
	Upload                           time.Duration
	Total                            time.Duration
	UploadTransportAttempts          int
	UploadConnectionWaitMilliseconds float64
	UploadRequestWriteMilliseconds   float64
	UploadServerWaitMilliseconds     float64
	UploadConnectionReused           bool
}

func (timing generateImageOutputTiming) applyToAudit(audit *model.GenerateImageTimingAudit) {
	if audit == nil {
		return
	}
	if timing.Strategy != "" {
		audit.OutputStorage = timing.Strategy
	}
	audit.OutputBytes += timing.OutputBytes
	audit.OutputDownloadMs += timing.Download.Seconds() * 1000
	audit.OutputDownloadAttempts += timing.DownloadAttempts
	audit.OutputDownloadChunks += timing.DownloadChunks
	audit.OutputUploadMs += timing.Upload.Seconds() * 1000
	audit.OutputTotalMs += timing.Total.Seconds() * 1000
}

func (timing generateImageOutputTiming) UploadMegabitsPerSecond() float64 {
	if timing.Upload <= 0 {
		return -1
	}
	return float64(timing.OutputBytes) * 8 / 1_000_000 / timing.Upload.Seconds()
}

func generateImageBase64DecodedSize(data string) int64 {
	if comma := strings.IndexByte(data, ','); comma >= 0 {
		data = data[comma+1:]
	}
	data = strings.TrimSpace(data)
	if data == "" {
		return 0
	}
	decodedSize := int64(base64.StdEncoding.DecodedLen(len(data)))
	if strings.HasSuffix(data, "==") {
		return decodedSize - 2
	}
	if strings.HasSuffix(data, "=") {
		return decodedSize - 1
	}
	return decodedSize
}

func (timing *generateImageOutputTiming) upload(ctx context.Context, mimeType, base64Data, strategy, requestHost string) (string, error) {
	startedAt := time.Now()
	timing.Strategy = strategy
	if strategy != dto.ImageOutputStrategyOSS {
		url, err := UploadBase64ImageWithOutputStrategy(mimeType, base64Data, strategy, requestHost)
		timing.Upload += time.Since(startedAt)
		return url, err
	}

	httpTiming, trace := newGenerateImageUpstreamTrace(startedAt)
	uploadContext := httptrace.WithClientTrace(ctx, trace)
	url, err := UploadBase64ImageToOSSContext(uploadContext, mimeType, base64Data)
	finishedAt := time.Now()
	timing.Upload += finishedAt.Sub(startedAt)

	httpTiming.mu.Lock()
	timing.UploadTransportAttempts += httpTiming.requestWrites
	timing.UploadConnectionWaitMilliseconds += generateImageDurationMilliseconds(httpTiming.startedAt, httpTiming.gotConnAt)
	timing.UploadRequestWriteMilliseconds += generateImageDurationMilliseconds(httpTiming.gotConnAt, httpTiming.wroteRequestAt)
	timing.UploadServerWaitMilliseconds += generateImageDurationMilliseconds(httpTiming.wroteRequestAt, httpTiming.firstResponseAt)
	timing.UploadConnectionReused = httpTiming.connectionReused
	httpTiming.mu.Unlock()
	return url, err
}

func (timing *generateImageOutputTiming) uploadBytes(ctx context.Context, mimeType string, imageBytes []byte, strategy, requestHost string) (string, error) {
	startedAt := time.Now()
	timing.Strategy = strategy
	if strategy != dto.ImageOutputStrategyOSS {
		url, err := UploadImageBytesWithOutputStrategy(ctx, mimeType, imageBytes, strategy, requestHost)
		timing.Upload += time.Since(startedAt)
		return url, err
	}

	httpTiming, trace := newGenerateImageUpstreamTrace(startedAt)
	uploadContext := httptrace.WithClientTrace(ctx, trace)
	url, err := UploadImageBytesToOSSContext(uploadContext, imageBytes)
	finishedAt := time.Now()
	timing.Upload += finishedAt.Sub(startedAt)

	httpTiming.mu.Lock()
	timing.UploadTransportAttempts += httpTiming.requestWrites
	timing.UploadConnectionWaitMilliseconds += generateImageDurationMilliseconds(httpTiming.startedAt, httpTiming.gotConnAt)
	timing.UploadRequestWriteMilliseconds += generateImageDurationMilliseconds(httpTiming.gotConnAt, httpTiming.wroteRequestAt)
	timing.UploadServerWaitMilliseconds += generateImageDurationMilliseconds(httpTiming.wroteRequestAt, httpTiming.firstResponseAt)
	timing.UploadConnectionReused = httpTiming.connectionReused
	httpTiming.mu.Unlock()
	return url, err
}

func prepareGenerateImageResultsWithStrategy(images []dto.GenerateImageData, requestHost, strategy string) ([]dto.GenerateImageData, error) {
	out, _, err := prepareGenerateImageResultsWithStrategyTiming(context.Background(), images, requestHost, strategy)
	return out, err
}

func prepareGenerateImageResultsWithStrategyTiming(ctx context.Context, images []dto.GenerateImageData, requestHost, strategy string) ([]dto.GenerateImageData, generateImageOutputTiming, error) {
	startedAt := time.Now()
	timing := generateImageOutputTiming{}
	out := make([]dto.GenerateImageData, 0, len(images))
	for _, image := range images {
		if image.Url != "" {
			timing.SourceURL++
			if dto.IsImageOutputStorageStrategy(strategy) {
				downloadStartedAt := time.Now()
				mimeType, imageBytes, downloadStats, err := GetImageBytesFromUrl(image.Url)
				timing.Download += time.Since(downloadStartedAt)
				timing.DownloadAttempts += downloadStats.Attempts()
				timing.DownloadChunks += downloadStats.Chunks()
				if err != nil {
					timing.Total = time.Since(startedAt)
					return nil, timing, err
				}
				timing.OutputBytes += int64(len(imageBytes))
				url, err := timing.uploadBytes(ctx, mimeType, imageBytes, strategy, requestHost)
				if err != nil {
					timing.Total = time.Since(startedAt)
					return nil, timing, err
				}
				image.Url = url
				image.B64Json = ""
				image.MimeType = mimeType
				out = append(out, image)
				continue
			}
			image.B64Json = ""
			out = append(out, image)
			continue
		}
		if image.B64Json == "" {
			continue
		}
		timing.SourceBase64++
		timing.OutputBytes += generateImageBase64DecodedSize(image.B64Json)
		mimeType := image.MimeType
		if mimeType == "" {
			mimeType = detectImageMimeType(image.B64Json)
		}
		if strategy == "" || strategy == dto.ImageOutputStrategyPassthrough {
			image.MimeType = mimeType
			out = append(out, image)
			continue
		}
		url, err := timing.upload(ctx, mimeType, image.B64Json, strategy, requestHost)
		if err != nil {
			timing.Total = time.Since(startedAt)
			return nil, timing, err
		}
		image.Url = url
		image.B64Json = ""
		image.MimeType = mimeType
		out = append(out, image)
	}
	if len(out) == 0 {
		timing.Total = time.Since(startedAt)
		return nil, timing, fmt.Errorf("上游未返回图片数据")
	}
	timing.Total = time.Since(startedAt)
	return out, timing, nil
}

// extractOpenAIImageUsage 从 OpenAI-格式 image 响应原始体提取 token 用量与 modelVersion。
// gpt-image 系列上游返回 input_tokens/output_tokens（含 input_tokens_details.image_tokens），
// 而非 prompt_tokens/completion_tokens。这里复用 dto.SimpleResponse 同时兼容两套字段名，
// 归一逻辑与同步图像路径 OpenaiHandlerWithUsage 保持一致，避免按量计费取到 0 token。
func extractOpenAIImageUsage(bodyBytes []byte) (promptTokens, completionTokens int, details map[string]interface{}, modelVersion string) {
	details = map[string]interface{}{}

	var resp dto.SimpleResponse
	if err := common.Unmarshal(bodyBytes, &resp); err != nil {
		return 0, 0, details, ""
	}

	// 归一：把 input_tokens/output_tokens 累加进 prompt/completion（与同步路径一致）。
	if resp.InputTokens > 0 {
		resp.PromptTokens += resp.InputTokens
	}
	if resp.OutputTokens > 0 {
		resp.CompletionTokens += resp.OutputTokens
	}
	promptTokens = resp.PromptTokens
	completionTokens = resp.CompletionTokens

	if resp.TotalTokens > 0 {
		details["total_tokens"] = resp.TotalTokens
	}
	if resp.GeneratedImages > 0 {
		details["generated_image_count"] = resp.GeneratedImages
	}
	if resp.InputImages > 0 {
		details["input_image_count"] = resp.InputImages
	}
	inputDetails := resp.PromptTokensDetails.Clone()
	if resp.InputTokensDetails != nil {
		inputDetails = resp.InputTokensDetails.Clone()
	}
	// The shared settlement reads relaykit DTOs, so preserve the token details
	// and the distinction between missing and explicitly zero cache fields.
	kitInputDetails := kitdto.InputTokenDetails{
		CachedTokens:         inputDetails.CachedTokens,
		CachedCreationTokens: inputDetails.CachedCreationTokens,
		CacheWriteTokens:     inputDetails.CacheWriteTokens,
		TextTokens:           inputDetails.TextTokens,
		AudioTokens:          inputDetails.AudioTokens,
		ImageTokens:          inputDetails.ImageTokens,
	}
	if cached := inputDetails.CachedTokensDetails; cached != nil {
		kitInputDetails.CachedTokensDetails = &kitdto.CachedTokenDetails{
			TextTokens:  cached.TextTokens,
			ImageTokens: cached.ImageTokens,
			AudioTokens: cached.AudioTokens,
		}
	}
	details["input_token_details"] = kitInputDetails
	if resp.InputTokensDetails != nil && resp.InputTokensDetails.ImageTokens > 0 {
		details["image_tokens"] = resp.InputTokensDetails.ImageTokens
	}
	if resp.OutputTokensDetails != nil && resp.OutputTokensDetails.ImageTokens > 0 {
		details["image_output_tokens"] = resp.OutputTokensDetails.ImageTokens
	} else if resp.CompletionTokenDetails.ImageTokens > 0 {
		details["image_output_tokens"] = resp.CompletionTokenDetails.ImageTokens
	} else if resp.CompletionTokens > 0 {
		// gpt-image 图像端点输出全部是图像 token（无明细时兜底）
		details["image_output_tokens"] = resp.CompletionTokens
	}

	// modelVersion 在响应顶层，SimpleResponse 不含，单独提取。
	var raw map[string]interface{}
	if err := common.Unmarshal(bodyBytes, &raw); err == nil {
		modelVersion = asString(raw["modelVersion"])
	}

	return promptTokens, completionTokens, details, modelVersion
}

func stringPtrToRawMessage(value *string) json.RawMessage {
	if value == nil {
		return nil
	}
	raw, err := common.Marshal(*value)
	if err != nil {
		return nil
	}
	return raw
}

func imageReferenceToRawMessage(value *dto.ImageReference) json.RawMessage {
	if value == nil {
		return nil
	}
	raw, err := common.Marshal(value)
	if err != nil {
		return nil
	}
	return raw
}

// resolveReferenceImagesForUpstream 把参考图的 http(s) URL 下载并转成 base64 data-uri，
// 非 URL（已是 base64 / data-uri）原样保留。供 OpenAI image 适配器使用。
func resolveReferenceImagesForUpstream(image json.RawMessage, images []string) (json.RawMessage, json.RawMessage, error) {
	var resolvedImage json.RawMessage
	if len(image) > 0 {
		var imageStr string
		if err := common.Unmarshal(image, &imageStr); err == nil {
			if strings.HasPrefix(imageStr, "http://") || strings.HasPrefix(imageStr, "https://") {
				mimeType, b64, err := GetImageFromUrlWithLimit(imageStr, AsyncImageMaxURLSizeMB)
				if err != nil {
					return nil, nil, err
				}
				resolved := fmt.Sprintf("data:%s;base64,%s", mimeType, b64)
				resolvedImage, _ = common.Marshal(resolved)
			} else {
				resolvedImage = image
			}
		} else {
			resolvedImage = image
		}
	}

	var resolvedImages json.RawMessage
	if len(images) > 0 {
		out := make([]string, len(images))
		var g errgroup.Group
		for i, imgURL := range images {
			i, imgURL := i, imgURL // 捕获循环变量
			if strings.HasPrefix(imgURL, "http://") || strings.HasPrefix(imgURL, "https://") {
				g.Go(func() error {
					mimeType, b64, err := GetImageFromUrlWithLimit(imgURL, AsyncImageMaxURLSizeMB)
					if err != nil {
						return err
					}
					out[i] = fmt.Sprintf("data:%s;base64,%s", mimeType, b64)
					return nil
				})
			} else {
				out[i] = imgURL
			}
		}
		if err := g.Wait(); err != nil {
			return nil, nil, err
		}
		resolvedImages, _ = common.Marshal(out)
	}
	return resolvedImage, resolvedImages, nil
}

// finalizeGenerateImageTask 把生成结果写入任务、结算计费、更新提交日志，是两条 provider 路径的统一收尾。
func finalizeGenerateImageTask(ctx context.Context, task *model.Task, images []dto.GenerateImageData,
	promptTokens, completionTokens int, tokenDetails map[string]interface{},
	upstreamModelName string, isModelMapped bool, upstreamModelVersion string) {
	finalizeStartedAt := time.Now()

	result := dto.GenerateImageResult{
		Model:   task.Properties.OriginModelName,
		Created: time.Now().Unix(),
		Images:  images,
	}
	task.SetData(result)
	if len(images) > 0 && images[0].Url != "" {
		task.PrivateData.ResultURL = images[0].Url
	}
	task.Status = model.TaskStatusSuccess
	task.Progress = "100%"
	task.FinishTime = time.Now().Unix()
	clearImageTaskReplayRequest(task)
	imageOutputTokens, _ := tokenDetails["image_output_tokens"].(int)
	task.PrivateData.ImageUsage = &model.ImageTaskUsage{
		InputTokens: promptTokens, OutputTokens: completionTokens, ImageOutputTokens: imageOutputTokens,
	}
	// The result, SUCCESS and the settled charge are stored together by the
	// settlement and the final update below, so a reader never sees SUCCESS
	// with the pre-consumed amount.
	var resultUpdateDuration time.Duration

	// 完成后用真实用量重新结算差额（tiered_expr 或按 token 模型）
	if tokenDetails == nil {
		tokenDetails = make(map[string]interface{})
	}
	tokenDetails["generated_image_count"] = len(images)
	standardCount := 0
	highResolutionCount := 0
	for _, image := range images {
		parts := strings.Split(image.Size, "x")
		if len(parts) != 2 {
			continue
		}
		width, widthErr := strconv.Atoi(parts[0])
		height, heightErr := strconv.Atoi(parts[1])
		if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
			continue
		}
		if int64(width)*int64(height) <= 2_610_000 {
			standardCount++
		} else {
			highResolutionCount++
		}
	}
	if standardCount+highResolutionCount == len(images) {
		tokenDetails["generated_image_standard_count"] = standardCount
		tokenDetails["generated_image_high_resolution_count"] = highResolutionCount
	}
	billingStartedAt := time.Now()
	SettleAsyncImageTaskBilling(ctx, task, promptTokens, completionTokens, tokenDetails)
	billingDuration := time.Since(billingStartedAt)

	// 零用量退款检查：仅在既无 token 用量又无返图时退款；正常返图但不回显 usage 的上游照常扣费
	refundCheckStartedAt := time.Now()
	RefundZeroUsageTaskQuota(ctx, task, promptTokens, completionTokens, len(images), "generate_image")
	refundCheckDuration := time.Since(refundCheckStartedAt)

	// 更新提交时的消费日志为完成态
	useTime := int(task.FinishTime - task.StartTime)
	updateContent := fmt.Sprintf("统一生图，生成 %d 张图片，异步任务 %s（已完成）", len(images), task.TaskID)
	otherUpdates := map[string]interface{}{
		"task_status":           "SUCCESS",
		"generated_image_count": len(images),
		"admin_info":            imageTaskAdminInfo(task),
	}
	for k, v := range tokenDetails {
		otherUpdates[k] = v
	}
	if isModelMapped {
		otherUpdates["is_model_mapped"] = true
		otherUpdates["upstream_model_name"] = upstreamModelName
	}
	if upstreamModelVersion != "" {
		otherUpdates["upstream_model_version"] = upstreamModelVersion
	}
	logUpdateStartedAt := time.Now()
	model.UpdateConsumeLogOnComplete(task.PrivateData.SubmitLogID, useTime, promptTokens, completionTokens, updateContent, otherUpdates)
	logUpdateDuration := time.Since(logUpdateStartedAt)

	task.Properties.UpstreamModelName = upstreamModelName
	metadataUpdateStartedAt := time.Now()
	_ = task.Update()
	metadataUpdateDuration := time.Since(metadataUpdateStartedAt)
	logger.LogInfo(ctx, fmt.Sprintf(
		"generate_image_timing: phase=finalize task=%s request_id=%s channel=%d result_update_ms=%.3f billing_ms=%.3f refund_check_ms=%.3f log_update_ms=%.3f metadata_update_ms=%.3f total_ms=%.3f",
		task.TaskID,
		task.PrivateData.RequestID,
		task.ChannelId,
		resultUpdateDuration.Seconds()*1000,
		billingDuration.Seconds()*1000,
		refundCheckDuration.Seconds()*1000,
		logUpdateDuration.Seconds()*1000,
		metadataUpdateDuration.Seconds()*1000,
		time.Since(finalizeStartedAt).Seconds()*1000,
	))

	logger.LogInfo(ctx, fmt.Sprintf("generate_image: task %s 完成，生成 %d 张图片", task.TaskID, len(images)))
}

// normalizeGenerateImageGeminiRequest drops deprecated client fields and gives
// the first content the user role the Gemini API expects.
func normalizeGenerateImageGeminiRequest(requestBody map[string]interface{}) {
	delete(requestBody, "image_compression") // 丢弃已废弃的客户端参数，避免透传上游
	if contents, ok := requestBody["contents"].([]interface{}); ok && len(contents) > 0 {
		if first, ok := contents[0].(map[string]interface{}); ok {
			if _, has := first["role"]; !has {
				first["role"] = "user"
			}
		}
	}
}

// nextGenerateImageChannel picks the channel for a retry the way synchronous
// relay retries do: the retry index walks down the priority tiers of the
// group selected at submission (the resolved group of an auto token). It
// returns nil when the pick is the current channel or a
// channel type that would need a different upstream protocol.
func nextGenerateImageChannel(task *model.Task, retry int) *model.Channel {
	group := task.Group
	if replay := task.PrivateData.ImageReplay; replay != nil {
		if replay.Group != "" {
			group = replay.Group
		}
		// An upscale or a layer decomposition is an operation only some
		// channels implement; another channel serving the same model may
		// answer it as a plain generation, so its retries stay put.
		var request struct {
			Task *string `json:"task"`
		}
		if len(replay.Request) > 0 && common.Unmarshal(replay.Request, &request) == nil && request.Task != nil {
			return nil
		}
	}
	if group == "" || group == "auto" {
		return nil
	}
	channel, err := model.GetRandomSatisfiedChannel(group, task.Properties.OriginModelName, retry, nil)
	if err != nil || channel == nil || channel.Id == task.ChannelId {
		return nil
	}
	if action, _ := ResolveImageRoute(task.Properties.OriginModelName, channel.Type); action != task.Action {
		return nil
	}
	return channel
}

// imageUpstreamResponseExcerpt returns the upstream response as the client
// should see it in a failure reason: unchanged, except that long strings
// (base64 images, thought signatures) are replaced by their length, and the
// result is capped at 4 KB.
func imageUpstreamResponseExcerpt(body []byte) string {
	const maxStringBytes, maxExcerptBytes = 256, 4096
	var decoded any
	if err := common.Unmarshal(body, &decoded); err == nil {
		var shorten func(value any) any
		shorten = func(value any) any {
			switch typed := value.(type) {
			case map[string]any:
				for key, item := range typed {
					typed[key] = shorten(item)
				}
			case []any:
				for i, item := range typed {
					typed[i] = shorten(item)
				}
			case string:
				if len(typed) > maxStringBytes {
					return fmt.Sprintf("[omitted %d bytes]", len(typed))
				}
			}
			return value
		}
		if encoded, err := common.Marshal(shorten(decoded)); err == nil {
			body = encoded
		}
	}
	excerpt := strings.TrimSpace(string(body))
	if len(excerpt) > maxExcerptBytes {
		excerpt = excerpt[:maxExcerptBytes] + "…"
	}
	return excerpt
}

// imageUpstreamErrorMessage extracts the error information an upstream put in
// a 200 response without a usable image: the error object of OpenAI-style
// bodies and failed data items, and Gemini's block reason, finish reason,
// finish message and reply text. It falls back to the shortened response when
// the body carries none of them.
func imageUpstreamErrorMessage(body []byte) string {
	var resp struct {
		Error *struct {
			Message string `json:"message"`
			Code    any    `json:"code"`
			Type    string `json:"type"`
		} `json:"error"`
		Data []struct {
			Error *struct {
				Message string `json:"message"`
				Code    any    `json:"code"`
			} `json:"error"`
		} `json:"data"`
		PromptFeedback *struct {
			BlockReason        string `json:"blockReason"`
			BlockReasonMessage string `json:"blockReasonMessage"`
		} `json:"promptFeedback"`
		Candidates []struct {
			FinishReason  string `json:"finishReason"`
			FinishMessage string `json:"finishMessage"`
			Content       struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := common.Unmarshal(body, &resp); err != nil {
		return imageUpstreamResponseExcerpt(body)
	}
	fields := make([]string, 0, 6)
	add := func(name string, value any) {
		text := strings.TrimSpace(fmt.Sprint(value))
		if value == nil || text == "" {
			return
		}
		if len([]rune(text)) > 500 {
			text = string([]rune(text)[:500]) + "…"
		}
		fields = append(fields, name+"="+text)
	}
	if resp.Error != nil {
		add("error.code", resp.Error.Code)
		add("error.type", resp.Error.Type)
		add("error.message", resp.Error.Message)
	}
	for i, item := range resp.Data {
		if item.Error != nil {
			add(fmt.Sprintf("data[%d].error.code", i), item.Error.Code)
			add(fmt.Sprintf("data[%d].error.message", i), item.Error.Message)
		}
	}
	if feedback := resp.PromptFeedback; feedback != nil {
		add("promptFeedback.blockReason", feedback.BlockReason)
		add("promptFeedback.blockReasonMessage", feedback.BlockReasonMessage)
	}
	for _, candidate := range resp.Candidates {
		add("finishReason", candidate.FinishReason)
		add("finishMessage", candidate.FinishMessage)
		texts := make([]string, 0)
		for _, part := range candidate.Content.Parts {
			if !part.Thought && strings.TrimSpace(part.Text) != "" {
				texts = append(texts, strings.TrimSpace(part.Text))
			}
		}
		add("text", strings.Join(texts, " "))
	}
	if len(fields) == 0 {
		return imageUpstreamResponseExcerpt(body)
	}
	return strings.Join(fields, "; ")
}

// failGenerateImageTaskWithoutImage fails a task whose upstream answered 200
// without a usable image, with the error information from that response.
func failGenerateImageTaskWithoutImage(task *model.Task, body []byte, promptTokens, completionTokens int) {
	failGenerateImageTaskWithDetail(task, imageUpstreamErrorMessage(body), imageUpstreamUsageDetail(promptTokens, completionTokens))
}
