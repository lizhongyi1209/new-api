package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateGenerateImageMiniMaxH3(t *testing.T) {
	n := func(v uint) *uint { return &v }
	enabled := true
	format := func(v string) *string { return &v }
	compression := 101
	url := "https://example.com/a.png"
	tests := []struct {
		name    string
		req     dto.GenerateImageRequest
		wantErr string
	}{
		{name: "defaults", req: dto.GenerateImageRequest{}},
		{name: "resolution preset with ratio", req: dto.GenerateImageRequest{Size: "4k", AspectRatio: "21:9"}},
		{name: "pixel size", req: dto.GenerateImageRequest{Size: "2720x1536", N: n(10)}},
		{name: "too many images", req: dto.GenerateImageRequest{N: n(11)}, wantErr: "n must be an integer between 1 and 10"},
		{name: "ratio beyond 3:1", req: dto.GenerateImageRequest{Size: "4096x1024"}, wantErr: "aspect ratio must be within 1:3 and 3:1"},
		{name: "pixel size too large", req: dto.GenerateImageRequest{Size: "8192x4096"}, wantErr: "must cover between"},
		{name: "unknown size", req: dto.GenerateImageRequest{Size: "8K"}, wantErr: "size must be 1K, 2K, 4K"},
		{name: "ratio with pixel size", req: dto.GenerateImageRequest{Size: "2048x2048", AspectRatio: "1:1"}, wantErr: "aspect_ratio cannot be combined"},
		{name: "bad ratio", req: dto.GenerateImageRequest{AspectRatio: "4:1"}, wantErr: "aspect_ratio must be X:Y"},
		{name: "gif output", req: dto.GenerateImageRequest{OutputFormat: format("gif")}, wantErr: "output_format must be png, jpeg, or webp"},
		{name: "compression out of range", req: dto.GenerateImageRequest{OutputCompression: &compression}, wantErr: "output_compression must be between 0 and 100"},
		{name: "quality is not a MiniMax parameter", req: dto.GenerateImageRequest{Quality: "high"}, wantErr: "only support"},
		{name: "unenhanced prompt needs a ratio", req: dto.GenerateImageRequest{Size: "1K", DisablePromptEnhanced: &enabled}, wantErr: "aspect_ratio or a WIDTHxHEIGHT size is required"},
		{name: "unenhanced prompt with a ratio", req: dto.GenerateImageRequest{Size: "1K", AspectRatio: "16:9", DisablePromptEnhanced: &enabled}},
		{name: "edits always enhance the prompt", req: dto.GenerateImageRequest{DisablePromptEnhanced: &enabled, Images: []dto.GenerateImageInput{{Value: &url}}}, wantErr: "disable_prompt_enhanced is not supported with reference images"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := test.req
			req.Model, req.Prompt = "MiniMax-H3-Image", "a cat"
			err := ValidateGenerateImageRequest(&req)
			if test.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.wantErr)
		})
	}

	other := dto.GenerateImageRequest{Model: "gpt-image-2", Prompt: "a cat", DisablePromptEnhanced: &enabled}
	require.ErrorContains(t, ValidateGenerateImageRequest(&other), "only supported by MiniMax H3")
}

// The upstream body follows MiniMax's H3 contract: resolution presets become
// area, pixel sizes stay size, references become images[].image_url, and the
// watermark option is renamed to aigc_watermark.
func TestBuildMiniMaxH3ImageBody(t *testing.T) {
	two := uint(2)
	watermark := false
	compression := 0
	body, err := buildMiniMaxH3ImageBody(&dto.AsyncImageRequest{
		Model: "MiniMax-H3-Image", Prompt: "a cat", N: &two, Size: "2K", AspectRatio: "16:9",
		Watermark: &watermark, OutputCompression: &compression,
		Images: []string{"https://example.com/a.png", "data:image/png;base64,aGk="},
	}, "MiniMax-H3-Image-Highspeed")
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, common.Unmarshal(body, &got))
	assert.Equal(t, map[string]any{
		"model": "MiniMax-H3-Image-Highspeed", "prompt": "a cat", "response_format": "url", "n": float64(2),
		"area": "2K", "aspect_ratio": "16:9", "aigc_watermark": false, "output_compression": float64(0),
		"images": []any{
			map[string]any{"image_url": "https://example.com/a.png"},
			map[string]any{"image_url": "data:image/png;base64,aGk="},
		},
	}, got)

	body, err = buildMiniMaxH3ImageBody(&dto.AsyncImageRequest{Prompt: "a cat", Size: "2720x1536"}, "MiniMax-H3-Image")
	require.NoError(t, err)
	got = nil
	require.NoError(t, common.Unmarshal(body, &got))
	assert.Equal(t, map[string]any{"model": "MiniMax-H3-Image", "prompt": "a cat", "response_format": "url", "size": "2720x1536"}, got)

	// Without a size the upstream would render 4K; the gateway asks for 1K.
	body, err = buildMiniMaxH3ImageBody(&dto.AsyncImageRequest{Prompt: "a cat", AspectRatio: "16:9"}, "MiniMax-H3-Image")
	require.NoError(t, err)
	got = nil
	require.NoError(t, common.Unmarshal(body, &got))
	assert.Equal(t, "1K", got["area"])
	assert.Equal(t, "16:9", got["aspect_ratio"])
}

func TestApplyMiniMaxH3ImageDefaultArea(t *testing.T) {
	tests := []struct {
		name  string
		model string
		body  string
		want  string
	}{
		{name: "no size", model: "MiniMax-H3-Image", body: `{"prompt":"a"}`, want: `{"prompt":"a","area":"1K"}`},
		{name: "auto size", model: "MiniMax-H3-Image-Highspeed", body: `{"size":"auto"}`, want: `{"size":"auto","area":"1K"}`},
		{name: "explicit area", model: "MiniMax-H3-Image", body: `{"area":"4K"}`, want: `{"area":"4K"}`},
		{name: "pixel size", model: "MiniMax-H3-Image", body: `{"size":"2048x2048"}`, want: `{"size":"2048x2048"}`},
		{name: "other model", model: "gpt-image-2", body: `{"prompt":"a"}`, want: `{"prompt":"a"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ApplyMiniMaxH3ImageDefaultArea(test.model, []byte(test.body))
			require.NoError(t, err)
			assert.JSONEq(t, test.want, string(got))
		})
	}
}
