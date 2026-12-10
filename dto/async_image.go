package dto

import "encoding/json"

type AsyncImageRequest struct {
	Model              string          `json:"model" binding:"required"`
	Prompt             string          `json:"prompt" binding:"required"`
	N                  *uint           `json:"n,omitempty"`
	Size               string          `json:"size,omitempty"`
	Quality            string          `json:"quality,omitempty"`
	Background         *string         `json:"background,omitempty"`
	Moderation         *string         `json:"moderation,omitempty"`
	ResponseFormat     string          `json:"response_format,omitempty"`
	OutputFormat       *string         `json:"output_format,omitempty"`
	OutputCompression  *int            `json:"output_compression,omitempty"`
	PartialImages      *int            `json:"partial_images,omitempty"`
	Complexity         *string         `json:"complexity,omitempty"`
	FrameCount         *int            `json:"frame_count,omitempty"`
	FrameDurationMs    *int            `json:"frame_duration_ms,omitempty"`
	Watermark          *bool           `json:"watermark,omitempty"`
	LayerDecomposition *bool           `json:"layer_decomposition,omitempty"`
	Task               *string         `json:"task,omitempty"`
	Style              json.RawMessage `json:"style,omitempty"`
	User               json.RawMessage `json:"user,omitempty"`
	AspectRatio        string          `json:"aspect_ratio,omitempty"`
	ResponseModalities []string        `json:"response_modalities,omitempty"`
	MediaResolution    string          `json:"media_resolution,omitempty"`
	// 仅 Gemini 3.1 系列可用；支持小写 "minimal" / "high"。
	ThinkingLevel   *string         `json:"thinking_level,omitempty"`
	IncludeThoughts *bool           `json:"include_thoughts,omitempty"`
	Image           json.RawMessage `json:"image,omitempty"`
	Images          []string        `json:"images,omitempty"`
	Mask            *ImageReference `json:"mask,omitempty"`
	Markup          *ImageReference `json:"markup,omitempty"`
	InputFidelity   *string         `json:"input_fidelity,omitempty"`
	// MiniMax H3 only.
	DisablePromptEnhanced *bool `json:"disable_prompt_enhanced,omitempty"`
}

type AsyncTaskResponse struct {
	TaskID string `json:"task_id"`
	Status string `json:"status"`
}

type AsyncTaskFetchResponse struct {
	TaskID        string          `json:"task_id"`
	Status        string          `json:"status"`
	Progress      string          `json:"progress,omitempty"`
	Prompt        string          `json:"prompt,omitempty"`
	Options       any             `json:"options,omitempty"`
	References    []string        `json:"references,omitempty"`
	CanRegenerate *bool           `json:"can_regenerate,omitempty"`
	Data          json.RawMessage `json:"data,omitempty"`
	Error         string          `json:"error,omitempty"`
}

type AsyncImageResponseData struct {
	URL string `json:"url"`
}

// Deprecated: use AsyncTaskResponse
type AsyncImageResponse = AsyncTaskResponse

// Deprecated: use AsyncTaskFetchResponse
type AsyncImageFetchResponse = AsyncTaskFetchResponse
