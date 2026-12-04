package service

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// MiniMax H3 image limits from the official API reference
// (platform.minimax.cn/docs/api-reference/image-generation-h3-generations).
const (
	miniMaxH3ImageMaxN          = 10
	miniMaxH3ImageMaxReferences = 16
	miniMaxH3ImageMinPixels     = 655360
	miniMaxH3ImageMaxPixels     = 20000000
)

// MiniMaxH3ImageAspectRatios are the ratios the public docs list. The upstream
// accepts any X:Y within 1:3 and 3:1, which validation enforces.
var MiniMaxH3ImageAspectRatios = []string{"1:1", "2:3", "3:2", "3:4", "4:3", "9:16", "16:9", "21:9", "1:3", "3:1"}

// MiniMaxH3ImageResolutions are the area presets: 1K, 2K and 4K target
// 1024², 2048² and 4096² pixels at the chosen ratio.
var MiniMaxH3ImageResolutions = []string{"1K", "2K", "4K"}

// IsMiniMaxH3ImageModelName reports whether a model is MiniMax-H3-Image or
// MiniMax-H3-Image-Highspeed.
func IsMiniMaxH3ImageModelName(modelName string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelName)), "minimax-h3-image")
}

// validateGenerateImageMiniMaxH3 checks a unified image request against the
// MiniMax H3 contract. size carries either a resolution preset (sent as area)
// or a WxH pixel size; aspect_ratio applies only with a preset or auto.
func validateGenerateImageMiniMaxH3(req *dto.GenerateImageRequest) error {
	if req.N != nil && *req.N > miniMaxH3ImageMaxN {
		return fmt.Errorf("n must be an integer between 1 and %d for MiniMax H3 image models", miniMaxH3ImageMaxN)
	}
	if len(req.Images) > miniMaxH3ImageMaxReferences {
		return fmt.Errorf("images must contain at most %d items for MiniMax H3 image models", miniMaxH3ImageMaxReferences)
	}
	if len(req.Images) > 0 && req.DisablePromptEnhanced != nil && *req.DisablePromptEnhanced {
		return fmt.Errorf("disable_prompt_enhanced is not supported with reference images; MiniMax always enhances edit prompts")
	}

	if strings.EqualFold(req.Size, "1k") || strings.EqualFold(req.Size, "2k") || strings.EqualFold(req.Size, "4k") {
		req.Size = strings.ToUpper(req.Size)
	}
	req.AspectRatio = strings.TrimSpace(req.AspectRatio)
	switch {
	case req.Size == "" || req.Size == "auto" || req.Size == "1K" || req.Size == "2K" || req.Size == "4K":
	default:
		width, height, ok := parseImagePixelSize(req.Size)
		if !ok {
			return fmt.Errorf("size must be 1K, 2K, 4K, auto, or WIDTHxHEIGHT for MiniMax H3 image models")
		}
		pixels := width * height
		if pixels < miniMaxH3ImageMinPixels || pixels > miniMaxH3ImageMaxPixels {
			return fmt.Errorf("size %s must cover between %d and %d pixels", req.Size, miniMaxH3ImageMinPixels, miniMaxH3ImageMaxPixels)
		}
		if width > 3*height || height > 3*width {
			return fmt.Errorf("size %s: aspect ratio must be within 1:3 and 3:1", req.Size)
		}
		if req.AspectRatio != "" {
			return fmt.Errorf("aspect_ratio cannot be combined with a WIDTHxHEIGHT size")
		}
	}
	if req.AspectRatio != "" && req.AspectRatio != "auto" {
		parts := strings.Split(req.AspectRatio, ":")
		x, errX := strconv.Atoi(strings.TrimSpace(parts[0]))
		y, errY := 0, fmt.Errorf("missing")
		if len(parts) == 2 {
			y, errY = strconv.Atoi(strings.TrimSpace(parts[1]))
		}
		if errX != nil || errY != nil || x < 1 || y < 1 || x > 300 || y > 300 || x > 3*y || y > 3*x {
			return fmt.Errorf("aspect_ratio must be X:Y within 1:3 and 3:1, for example 16:9")
		}
	}

	if req.DisablePromptEnhanced != nil && *req.DisablePromptEnhanced &&
		(req.Size == "" || req.Size == "auto" || req.Size == "1K" || req.Size == "2K" || req.Size == "4K") &&
		(req.AspectRatio == "" || req.AspectRatio == "auto") {
		return fmt.Errorf("aspect_ratio or a WIDTHxHEIGHT size is required when disable_prompt_enhanced is true")
	}

	if req.OutputFormat != nil {
		switch *req.OutputFormat {
		case "png", "jpeg", "webp":
		default:
			return fmt.Errorf("output_format must be png, jpeg, or webp for MiniMax H3 image models")
		}
	}
	if req.OutputCompression != nil && (*req.OutputCompression < 0 || *req.OutputCompression > 100) {
		return fmt.Errorf("output_compression must be between 0 and 100")
	}
	if req.Quality != "" || req.Background != nil || req.Moderation != nil || req.Mask != nil || req.Markup != nil ||
		len(req.ResponseModalities) > 0 || req.MediaResolution != "" || req.GoogleSearch != nil || req.ThinkingLevel != nil ||
		req.IncludeThoughts != nil || req.Complexity != nil || req.FrameCount != nil || req.FrameDurationMs != nil ||
		req.PartialImages != nil || req.InputFidelity != nil || req.LayerDecomposition != nil {
		return fmt.Errorf("MiniMax H3 image models only support prompt, n, images, size, aspect_ratio, output_format, output_compression, watermark, and disable_prompt_enhanced")
	}
	for i := range req.Images {
		if err := validateGenerateImageInput(&req.Images[i]); err != nil {
			return fmt.Errorf("images[%d]: %w", i, err)
		}
	}
	return nil
}

func parseImagePixelSize(size string) (width, height int, ok bool) {
	parts := strings.Split(strings.ToLower(size), "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || width <= 0 || height <= 0 {
		return 0, 0, false
	}
	return width, height, true
}

// buildMiniMaxH3ImageBody builds the upstream JSON body for MiniMax H3:
// /v1/images/generations without references, /v1/images/edits with them.
// References are sent as image_url values: public URLs or data URIs.
func buildMiniMaxH3ImageBody(req *dto.AsyncImageRequest, upstreamModel string) ([]byte, error) {
	body := map[string]any{
		"model":           upstreamModel,
		"prompt":          req.Prompt,
		"response_format": "url",
	}
	if req.N != nil && *req.N > 0 {
		body["n"] = *req.N
	}
	switch req.Size {
	case "", "auto":
		// The upstream defaults to 4K, about three times the 1K/2K price;
		// requests without a size get 1K.
		body["area"] = "1K"
	case "1K", "2K", "4K":
		body["area"] = req.Size
	default:
		body["size"] = req.Size
	}
	if req.AspectRatio != "" {
		body["aspect_ratio"] = req.AspectRatio
	}
	if req.OutputFormat != nil {
		body["output_format"] = *req.OutputFormat
	}
	if req.OutputCompression != nil {
		body["output_compression"] = *req.OutputCompression
	}
	if req.Watermark != nil {
		body["aigc_watermark"] = *req.Watermark
	}
	if req.DisablePromptEnhanced != nil {
		body["disable_prompt_enhanced"] = *req.DisablePromptEnhanced
	}
	if len(req.Images) > 0 {
		images := make([]map[string]string, 0, len(req.Images))
		for _, image := range req.Images {
			images = append(images, map[string]string{"image_url": image})
		}
		body["images"] = images
	}
	return common.Marshal(body)
}

// ApplyMiniMaxH3ImageDefaultArea sets area to 1K on a pass-through JSON
// request for a MiniMax H3 image model that names neither size nor area, so
// the synchronous endpoints share the async default instead of the
// upstream's 4K.
func ApplyMiniMaxH3ImageDefaultArea(modelName string, body []byte) ([]byte, error) {
	if !IsMiniMaxH3ImageModelName(modelName) || gjson.GetBytes(body, "area").Exists() {
		return body, nil
	}
	if size := strings.TrimSpace(gjson.GetBytes(body, "size").String()); size != "" && !strings.EqualFold(size, "auto") {
		return body, nil
	}
	return sjson.SetBytes(body, "area", "1K")
}
