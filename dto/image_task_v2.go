package dto

// ImageTaskV2Request is the body of POST /v2/images. Common parameters sit at
// the top level, output parameters under output, and provider-specific ones
// under provider_options keyed by model family. Optional scalars are pointers
// so explicit zero and false values reach the upstream.
type ImageTaskV2Request struct {
	Model           string                     `json:"model"`
	Prompt          string                     `json:"prompt"`
	Task            string                     `json:"task,omitempty"`
	N               *uint                      `json:"n,omitempty"`
	Images          []ImageTaskV2Input         `json:"images,omitempty"`
	Resolution      string                     `json:"resolution,omitempty"`
	AspectRatio     string                     `json:"aspect_ratio,omitempty"`
	Size            string                     `json:"size,omitempty"`
	Quality         string                     `json:"quality,omitempty"`
	Output          *ImageTaskV2Output         `json:"output,omitempty"`
	ProviderOptions *ImageTaskV2ProviderOption `json:"provider_options,omitempty"`
	Metadata        map[string]string          `json:"metadata,omitempty"`
}

// ImageTaskV2Input is one reference image: a URL, or base64 data with its MIME type.
type ImageTaskV2Input struct {
	URL      string `json:"url,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	// ReferenceType follows Gemini's image_metadata.reference_type:
	// "base_image" marks the image a mask edits, "mask" the mask itself.
	ReferenceType string `json:"reference_type,omitempty"`
}

type ImageTaskV2Output struct {
	Format      *string `json:"format,omitempty"`
	Compression *int    `json:"compression,omitempty"`
	Background  *string `json:"background,omitempty"`
}

type ImageTaskV2ProviderOption struct {
	Gemini   *ImageTaskV2GeminiOptions   `json:"gemini,omitempty"`
	OpenAI   *ImageTaskV2OpenAIOptions   `json:"openai,omitempty"`
	Seedream *ImageTaskV2SeedreamOptions `json:"seedream,omitempty"`
	MiniMax  *ImageTaskV2MiniMaxOptions  `json:"minimax,omitempty"`
}

type ImageTaskV2GeminiOptions struct {
	ResponseModalities []string `json:"response_modalities,omitempty"`
	MediaResolution    string   `json:"media_resolution,omitempty"`
	ThinkingLevel      *string  `json:"thinking_level,omitempty"`
	IncludeThoughts    *bool    `json:"include_thoughts,omitempty"`
	GoogleSearch       *bool    `json:"google_search,omitempty"`
	SearchTypes        []string `json:"search_types,omitempty"`
}

type ImageTaskV2OpenAIOptions struct {
	Moderation      *string         `json:"moderation,omitempty"`
	InputFidelity   *string         `json:"input_fidelity,omitempty"`
	Complexity      *string         `json:"complexity,omitempty"`
	Mask            *ImageReference `json:"mask,omitempty"`
	Markup          *ImageReference `json:"markup,omitempty"`
	FrameCount      *int            `json:"frame_count,omitempty"`
	FrameDurationMs *int            `json:"frame_duration_ms,omitempty"`
}

// ImageTaskV2MiniMaxOptions maps to MiniMax H3's aigc_watermark and
// disable_prompt_enhanced.
type ImageTaskV2MiniMaxOptions struct {
	Watermark             *bool `json:"watermark,omitempty"`
	DisablePromptEnhanced *bool `json:"disable_prompt_enhanced,omitempty"`
}

type ImageTaskV2SeedreamOptions struct {
	Watermark          *bool `json:"watermark,omitempty"`
	LayerDecomposition *bool `json:"layer_decomposition,omitempty"`
}

// ImageTaskV2 is the task object returned by every /v2/images endpoint.
type ImageTaskV2 struct {
	ID          string             `json:"id"`
	Object      string             `json:"object"`
	Status      string             `json:"status"`
	Model       string             `json:"model"`
	CreatedAt   int64              `json:"created_at"`
	StartedAt   *int64             `json:"started_at"`
	CompletedAt *int64             `json:"completed_at"`
	Images      []ImageTaskV2Image `json:"images"`
	Usage       *ImageTaskV2Usage  `json:"usage"`
	Billing     *ImageTaskV2Bill   `json:"billing"`
	Metadata    map[string]string  `json:"metadata,omitempty"`
	Error       *ImageTaskV2Error  `json:"error"`
}

type ImageTaskV2Image struct {
	URL          string            `json:"url,omitempty"`
	B64JSON      string            `json:"b64_json,omitempty"`
	MimeType     string            `json:"mime_type,omitempty"`
	Width        int               `json:"width,omitempty"`
	Height       int               `json:"height,omitempty"`
	OutputFormat string            `json:"output_format,omitempty"`
	ZIndex       *int              `json:"z_index,omitempty"`
	BoundingBox  *ImageBoundingBox `json:"bounding_box,omitempty"`
	Name         string            `json:"name,omitempty"`
	Description  string            `json:"description,omitempty"`
}

type ImageTaskV2Usage struct {
	Images            int  `json:"images"`
	Requested         int  `json:"requested,omitempty"`
	InputTokens       *int `json:"input_tokens,omitempty"`
	OutputTokens      *int `json:"output_tokens,omitempty"`
	ImageOutputTokens *int `json:"image_output_tokens,omitempty"`
}

// ImageTaskV2Bill is what the task finally cost the key: the settled charge
// after the group multiplier, 0 after a refund.
type ImageTaskV2Bill struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	Quota    int     `json:"quota"`
}

// ImageTaskV2Error describes a rejected request or a failed task. Retryable
// tells the client whether resubmitting the same request can succeed.
type ImageTaskV2Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Param     string `json:"param,omitempty"`
	Retryable bool   `json:"retryable"`
}

type ImageTaskV2List struct {
	Object string        `json:"object"`
	Data   []ImageTaskV2 `json:"data"`
}

// ImageModelV2 describes what one model accepts on /v2/images.
type ImageModelV2 struct {
	ID                string   `json:"id"`
	Object            string   `json:"object"`
	Family            string   `json:"family"`
	Tasks             []string `json:"tasks,omitempty"`
	MaxImages         int      `json:"max_images"`
	MaxReferences     int      `json:"max_references,omitempty"`
	Resolutions       []string `json:"resolutions,omitempty"`
	AspectRatios      []string `json:"aspect_ratios,omitempty"`
	AcceptsPixelSize  bool     `json:"accepts_pixel_size"`
	AcceptsMask       bool     `json:"accepts_mask,omitempty"`
	Qualities         []string `json:"qualities,omitempty"`
	OutputFormats     []string `json:"output_formats,omitempty"`
	Backgrounds       []string `json:"backgrounds,omitempty"`
	ProviderOptions   []string `json:"provider_options,omitempty"`
	ProviderOptionKey string   `json:"provider_option_key,omitempty"`
}
