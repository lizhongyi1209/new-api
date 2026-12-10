package service

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Upscale and layer decomposition each run on one source image whose aspect
// ratio the output keeps; the operation decides the accepted resolutions and
// whether the prompt and background apply.
func TestValidateGenerateImageTask(t *testing.T) {
	tests := []struct {
		name       string
		model      string
		task       string
		prompt     string
		images     int
		size       string
		aspect     string
		background string
		search     bool
		wantErr    string
		wantTask   string
		wantSize   string
	}{
		{name: "upscale 4K without prompt", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, size: "4k", wantTask: "upscale", wantSize: "4K"},
		{name: "upscale 8K", model: "gemini-nano-banana-3-sd", task: "Upscale", prompt: "ignored", images: 1, size: "8K", wantTask: "upscale", wantSize: "8K"},
		{name: "upscale needs a resolution", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, wantErr: "resolution must be one of 2K, 4K, 8K"},
		{name: "upscale rejects 1K", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, size: "1K", wantErr: "resolution must be one of 2K, 4K, 8K"},
		{name: "upscale needs one image", model: "gemini-nano-banana-3-sp", task: "upscale", images: 0, size: "2K", wantErr: "images must contain exactly 1 item"},
		{name: "upscale rejects two images", model: "gemini-nano-banana-3-sp", task: "upscale", images: 2, size: "2K", wantErr: "images must contain exactly 1 item"},
		{name: "upscale rejects aspect ratio", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, size: "2K", aspect: "16:9", wantErr: "aspect_ratio is not accepted"},
		{name: "upscale rejects google search", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, size: "2K", search: true, wantErr: "google_search is not accepted"},
		{name: "upscale rejects transparent", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, size: "2K", background: "transparent", wantErr: "background is not accepted when task is upscale"},
		{name: "layers", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", prompt: "split the cat and the sofa", images: 1, wantTask: "layer_decomposition"},
		{name: "layers 1K opaque", model: "gemini-nano-banana-3", task: "layer_decomposition", prompt: "split", images: 1, size: "1K", background: "opaque", wantTask: "layer_decomposition", wantSize: "1K"},
		{name: "layers need a prompt", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", images: 1, wantErr: "prompt is required when task is layer_decomposition"},
		{name: "layers reject transparent", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", prompt: "split", images: 1, background: "transparent", wantErr: "background must be auto or opaque"},
		{name: "layers reject aspect ratio", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", prompt: "split", images: 1, aspect: "1:1", wantErr: "aspect_ratio is not accepted"},
		{name: "layers reject pixel size", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", prompt: "split", images: 1, size: "1024x1024", wantErr: "resolution must be one of 1K, 2K, 4K, 8K"},
		{name: "generate is the default", model: "gemini-nano-banana-3-sp", task: "generate", prompt: "a cat"},
		{name: "unknown task", model: "gemini-nano-banana-3-sp", task: "inpaint", prompt: "a cat", wantErr: "task must be one of generate, upscale, layer_decomposition"},
		{name: "other gemini model", model: "gemini-nano-banana-2.1-sp", task: "upscale", images: 1, size: "2K", wantErr: "task upscale is only supported by Nano Banana 3"},
		{name: "gpt image", model: "gpt-image-2", task: "layer_decomposition", prompt: "split", images: 1, wantErr: "only supported by Nano Banana 3 and Seedream 5.0 Pro"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task := tt.task
			req := &dto.GenerateImageRequest{Model: tt.model, Prompt: tt.prompt, Task: &task, Size: tt.size, AspectRatio: tt.aspect}
			for i := 0; i < tt.images; i++ {
				url := "https://example.com/source.png"
				req.Images = append(req.Images, dto.GenerateImageInput{Value: &url})
			}
			if tt.search {
				search := true
				req.GoogleSearch = &search
			}
			if tt.background != "" {
				background := tt.background
				req.Background = &background
			}
			err := ValidateGenerateImageRequest(req)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			if tt.wantTask == "" {
				assert.Nil(t, req.Task)
			} else {
				require.NotNil(t, req.Task)
				assert.Equal(t, tt.wantTask, *req.Task)
			}
			assert.Equal(t, tt.wantSize, req.Size)
		})
	}
}

// The standard layer_decomposition task reaches Seedream 5.0 Pro as its own
// layer_decomposition field, under the Seedream rules.
func TestValidateGenerateImageTaskMapsLayersOntoSeedream(t *testing.T) {
	task := "layer_decomposition"
	url := "https://example.com/source.png"
	req := &dto.GenerateImageRequest{Model: "dola-seedream-5-0-pro-260628-ep", Task: &task, Images: []dto.GenerateImageInput{{Value: &url}}}
	require.NoError(t, ValidateGenerateImageRequest(req))
	assert.Nil(t, req.Task)
	require.NotNil(t, req.LayerDecomposition)
	assert.True(t, *req.LayerDecomposition)

	req = &dto.GenerateImageRequest{Model: "dola-seedream-5-0-pro-260628-ep", Task: &task}
	require.ErrorContains(t, ValidateGenerateImageRequest(req), "images must contain exactly 1 item when layer_decomposition is true")
}

func TestGeminiNativeImageRequestSendsTheTask(t *testing.T) {
	tests := []struct {
		task     string
		prompt   string
		wantTask string
	}{
		{task: ImageTaskUpscale, wantTask: "UPSCALE"},
		{task: ImageTaskUpscale, prompt: "make it sharper", wantTask: "UPSCALE"},
		{task: ImageTaskLayerDecomposition, prompt: "split the cat from the sofa", wantTask: "LAYERS"},
	}
	for _, tt := range tests {
		t.Run(tt.task, func(t *testing.T) {
			task := tt.task
			asyncReq := &dto.AsyncImageRequest{Model: "gemini-nano-banana-3-sp", Prompt: tt.prompt, Size: "4K", Task: &task}
			input := dto.GenerateImageInput{InlineData: &dto.GenerateImageInlineData{MimeType: "image/png", Data: onePixelPNGBase64}}
			body, _, err := PrepareGenerateImageGeminiNative(context.Background(), asyncReq, []dto.GenerateImageInput{input}, GeminiFileDataOptions{})
			require.NoError(t, err)

			imageConfig := body["generationConfig"].(map[string]interface{})["imageConfig"].(map[string]interface{})
			assert.Equal(t, tt.wantTask, imageConfig["task"])
			assert.Equal(t, "4K", imageConfig["imageSize"])
			assert.NotContains(t, imageConfig, "aspectRatio")

			parts := body["contents"].([]interface{})[0].(map[string]interface{})["parts"].([]interface{})
			if tt.task == ImageTaskUpscale {
				require.Len(t, parts, 1, "an upscale sends the image alone, whatever the prompt")
				assert.Contains(t, parts[0], "inlineData")
				return
			}
			require.Len(t, parts, 2)
			assert.Equal(t, tt.prompt, parts[0].(map[string]interface{})["text"])
		})
	}

	upscale := ImageTaskUpscale
	body := buildGeminiNativeImageRequest(&dto.AsyncImageRequest{Model: "gemini-nano-banana-2.1-sp", Size: "2K", Task: &upscale}, nil)
	imageConfig := body["generationConfig"].(map[string]interface{})["imageConfig"].(map[string]interface{})
	assert.NotContains(t, imageConfig, "task")
}
