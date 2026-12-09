package service

import (
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Nano Banana 3 renders a transparent background; other Gemini image models
// do not, and Gemini returns transparency only as PNG.
func TestValidateGenerateImageBackgroundForGemini(t *testing.T) {
	tests := []struct {
		name       string
		model      string
		background string
		format     string
		wantErr    string
	}{
		{name: "nano banana 3 transparent", model: "gemini-nano-banana-3-sp", background: "transparent"},
		{name: "nano banana 3 transparent png", model: "gemini-nano-banana-3", background: "Transparent", format: "png"},
		{name: "nano banana 3 opaque jpeg", model: "gemini-nano-banana-3-sd", background: "opaque", format: "jpeg"},
		{name: "nano banana 3 transparent jpeg", model: "gemini-nano-banana-3-sp", background: "transparent", format: "jpeg", wantErr: "output_format must be png"},
		{name: "nano banana 3 transparent webp", model: "gemini-nano-banana-3-sp", background: "transparent", format: "webp", wantErr: "output_format must be png"},
		{name: "other gemini model", model: "gemini-3-pro-image-sp", background: "transparent", wantErr: "background is not supported by Banana/Gemini image models"},
		{name: "nano banana 2.1", model: "gemini-nano-banana-2.1-sp", background: "opaque", wantErr: "background is not supported by Banana/Gemini image models"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			background := tt.background
			req := &dto.GenerateImageRequest{Model: tt.model, Prompt: "a red apple sticker", Background: &background}
			if tt.format != "" {
				format := tt.format
				req.OutputFormat = &format
			}
			err := ValidateGenerateImageRequest(req)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestGeminiNativeImageRequestSendsBackgroundForNanoBanana3Only(t *testing.T) {
	transparent := "transparent"
	parts := []interface{}{map[string]interface{}{"text": "sticker"}}

	body := buildGeminiNativeImageRequest(&dto.AsyncImageRequest{Model: "gemini-nano-banana-3-sp", Size: "1K", Background: &transparent}, parts)
	imageConfig := body["generationConfig"].(map[string]interface{})["imageConfig"].(map[string]interface{})
	assert.Equal(t, "TRANSPARENT", imageConfig["background"])
	assert.Equal(t, "1K", imageConfig["imageSize"])

	body = buildGeminiNativeImageRequest(&dto.AsyncImageRequest{Model: "gemini-3-pro-image", Size: "1K", Background: &transparent}, parts)
	imageConfig = body["generationConfig"].(map[string]interface{})["imageConfig"].(map[string]interface{})
	assert.NotContains(t, imageConfig, "background")
}
