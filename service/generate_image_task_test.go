package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each Nano Banana 3 operation follows Google's rules for it.
func TestValidateGenerateImageTask(t *testing.T) {
	small := "data:image/png;base64," + onePixelPNGBase64
	tests := []struct {
		name       string
		model      string
		task       string
		prompt     string
		images     int
		image      string
		size       string
		aspect     string
		background string
		search     bool
		wantErr    string
		wantTask   string
		wantSize   string
		wantBg     string
	}{
		{name: "upscale defaults to 2K", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, wantTask: "upscale", wantSize: "2K"},
		{name: "upscale fourteen images 4K", model: "gemini-nano-banana-3-sd", task: "Upscale", images: 14, size: "4k", wantTask: "upscale", wantSize: "4K"},
		{name: "upscale fifteen images", model: "gemini-nano-banana-3-sp", task: "upscale", images: 15, wantErr: "images must contain 1 to 14 items"},
		{name: "upscale no image", model: "gemini-nano-banana-3-sp", task: "upscale", wantErr: "images must contain 1 to 14 items"},
		{name: "upscale rejects a prompt", model: "gemini-nano-banana-3-sp", task: "upscale", prompt: "sharper", images: 1, wantErr: "prompt is not accepted when task is upscale"},
		{name: "upscale rejects 1K", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, size: "1K", wantErr: "resolution must be one of 2K, 4K, 8K"},
		{name: "upscale rejects aspect ratio", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, aspect: "16:9", wantErr: "aspect_ratio is not accepted"},
		{name: "upscale rejects background", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, background: "transparent", wantErr: "background is not accepted when task is upscale"},
		{name: "upscale rejects google search", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, search: true, wantErr: "google_search is not accepted"},
		{name: "8K upscale of a small inline image", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, image: small, size: "8K", wantErr: "an 8K upscale needs a 2K-tier input"},
		{name: "8K upscale of a URL is left to the upstream", model: "gemini-nano-banana-3-sp", task: "upscale", images: 1, size: "8K", wantTask: "upscale", wantSize: "8K"},
		{name: "svg layering", model: "gemini-nano-banana-3-sp", task: "svg_layering", prompt: "a cafe poster", wantTask: "svg_layering"},
		{name: "svg layering needs a prompt", model: "gemini-nano-banana-3-sp", task: "svg_layering", wantErr: "prompt is required when task is svg_layering"},
		{name: "layers", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", prompt: "the table and the plant", images: 1, size: "2k", wantTask: "layer_decomposition", wantSize: "2K"},
		{name: "layers keep a transparent background", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", prompt: "table", images: 1, background: "transparent", wantTask: "layer_decomposition", wantBg: "transparent"},
		{name: "layers need a prompt", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", images: 1, wantErr: "prompt is required when task is layer_decomposition"},
		{name: "layers need an image", model: "gemini-nano-banana-3-sp", task: "layer_decomposition", prompt: "table", wantErr: "images must contain the image to decompose"},
		{name: "segmentation sets a transparent background", model: "gemini-nano-banana-3-sp", task: "segmentation", prompt: "the cat", images: 1, wantTask: "segmentation", wantBg: "transparent"},
		{name: "segmentation rejects opaque", model: "gemini-nano-banana-3-sp", task: "segmentation", prompt: "the cat", images: 1, background: "opaque", wantErr: "background must be transparent or omitted"},
		{name: "generate is the default", model: "gemini-nano-banana-3-sp", task: "generate", prompt: "a cat"},
		{name: "unknown task", model: "gemini-nano-banana-3-sp", task: "layers", prompt: "a cat", wantErr: "task must be one of generate, upscale, svg_layering, layer_decomposition, segmentation"},
		{name: "other gemini model", model: "gemini-nano-banana-2.1-sp", task: "upscale", images: 1, wantErr: "task upscale is only supported by Nano Banana 3"},
		{name: "gpt image", model: "gpt-image-2", task: "layer_decomposition", prompt: "split", images: 1, wantErr: "only supported by Nano Banana 3 and Seedream 5.0 Pro"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task := tt.task
			req := &dto.GenerateImageRequest{Model: tt.model, Prompt: tt.prompt, Task: &task, Size: tt.size, AspectRatio: tt.aspect}
			for i := 0; i < tt.images; i++ {
				value := "https://example.com/source.png"
				if tt.image != "" {
					value = tt.image
				}
				req.Images = append(req.Images, dto.GenerateImageInput{Value: &value})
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
			if tt.wantBg != "" {
				require.NotNil(t, req.Background)
				assert.Equal(t, tt.wantBg, *req.Background)
			}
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

func TestGeminiNativeImageRequestFollowsGoogleForEachTask(t *testing.T) {
	input := dto.GenerateImageInput{InlineData: &dto.GenerateImageInlineData{MimeType: "image/png", Data: onePixelPNGBase64}}
	tests := []struct {
		task         string
		prompt       string
		wantTask     string
		wantText     string
		wantThinking string
	}{
		{task: ImageTaskUpscale, wantTask: "UPSCALE"},
		{task: ImageTaskSVGLayering, prompt: "a cafe poster", wantTask: "SVG_LAYERING", wantText: "a cafe poster"},
		{task: ImageTaskLayerDecomposition, prompt: "table, plant", wantText: geminiLayerDecompositionPrompt + "table, plant", wantThinking: "high"},
		{task: ImageTaskSegmentation, prompt: "the cat", wantText: geminiSegmentationPrompt + "the cat"},
	}
	for _, tt := range tests {
		t.Run(tt.task, func(t *testing.T) {
			task := tt.task
			asyncReq := &dto.AsyncImageRequest{Model: "gemini-nano-banana-3-sp", Prompt: tt.prompt, Size: "4K", Task: &task}
			body, _, err := PrepareGenerateImageGeminiNative(context.Background(), asyncReq, []dto.GenerateImageInput{input}, GeminiFileDataOptions{})
			require.NoError(t, err)

			generationConfig := body["generationConfig"].(map[string]interface{})
			imageConfig := generationConfig["imageConfig"].(map[string]interface{})
			if tt.wantTask == "" {
				assert.NotContains(t, imageConfig, "task", "Google documents no task for this operation")
			} else {
				assert.Equal(t, tt.wantTask, imageConfig["task"])
			}
			assert.Equal(t, "4K", imageConfig["imageSize"])
			if tt.wantThinking != "" {
				assert.Equal(t, tt.wantThinking, generationConfig["thinkingConfig"].(map[string]interface{})["thinkingLevel"])
			}
			parts := body["contents"].([]interface{})[0].(map[string]interface{})["parts"].([]interface{})
			if tt.wantText == "" {
				require.Len(t, parts, 1, "an upscale sends the image alone")
				return
			}
			require.Len(t, parts, 2)
			assert.Equal(t, tt.wantText, parts[0].(map[string]interface{})["text"])
		})
	}

	upscale := ImageTaskUpscale
	body := buildGeminiNativeImageRequest(&dto.AsyncImageRequest{Model: "gemini-nano-banana-2.1-sp", Size: "2K", Task: &upscale}, nil)
	imageConfig := body["generationConfig"].(map[string]interface{})["imageConfig"].(map[string]interface{})
	assert.NotContains(t, imageConfig, "task")
}

func grayPNGDataURL(t *testing.T, width, height int, white bool) string {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, width, height))
	if white {
		img.SetGray(width/2, height/2, color.Gray{Y: 255})
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// A Nano Banana 3 mask is a PNG of the first image's size with at least one
// white pixel marking what may change.
func TestValidateGenerateImageGeminiMask(t *testing.T) {
	base := grayPNGDataURL(t, 1024, 512, false)
	tests := []struct {
		name    string
		model   string
		mask    string
		images  []string
		task    string
		wantErr string
	}{
		{name: "same size png", model: "gemini-nano-banana-3-sp", mask: grayPNGDataURL(t, 1024, 512, true), images: []string{base}},
		{name: "mask url checked when fetched", model: "gemini-nano-banana-3-sp", mask: "https://example.com/mask.png", images: []string{"https://example.com/a.png"}},
		{name: "jpeg mask", model: "gemini-nano-banana-3-sp", mask: "data:image/jpeg;base64,AAAA", images: []string{base}, wantErr: "mask must be a PNG image"},
		{name: "all black", model: "gemini-nano-banana-3-sp", mask: grayPNGDataURL(t, 1024, 512, false), images: []string{base}, wantErr: "at least one white pixel"},
		{name: "other size", model: "gemini-nano-banana-3-sp", mask: grayPNGDataURL(t, 512, 512, true), images: []string{base}, wantErr: "mask must be the same size as the base image: mask is 512x512, base image is 1024x512"},
		{name: "base image too small", model: "gemini-nano-banana-3-sp", mask: grayPNGDataURL(t, 256, 256, true), images: []string{grayPNGDataURL(t, 256, 256, false)}, wantErr: "between 512x512 and 2048x2048"},
		{name: "base image too long", model: "gemini-nano-banana-3-sp", mask: grayPNGDataURL(t, 4608, 512, true), images: []string{grayPNGDataURL(t, 4608, 512, false)}, wantErr: "aspect ratio of at most 8:1"},
		{name: "no image", model: "gemini-nano-banana-3-sp", mask: grayPNGDataURL(t, 1024, 512, true), wantErr: "mask needs the image it edits"},
		{name: "with a task", model: "gemini-nano-banana-3-sp", mask: grayPNGDataURL(t, 1024, 512, true), images: []string{base}, task: "svg_layering", wantErr: "mask is not accepted when task is svg_layering"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mask := tt.mask
			req := &dto.GenerateImageRequest{Model: tt.model, Prompt: "replace the table", Mask: &dto.ImageReference{ImageURL: &mask}, Size: "2K"}
			for _, value := range tt.images {
				value := value
				req.Images = append(req.Images, dto.GenerateImageInput{Value: &value})
			}
			if tt.task != "" {
				task := tt.task
				req.Task = &task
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

// A hard-mask edit tags the base image and the mask with Gemini's
// imageMetadata.referenceType, as Google documents it.
func TestGeminiNativeImageRequestTagsTheMask(t *testing.T) {
	maskURL := grayPNGDataURL(t, 1, 1, true)
	asyncReq := &dto.AsyncImageRequest{Model: "gemini-nano-banana-3-sp", Prompt: "replace the table", Mask: &dto.ImageReference{ImageURL: &maskURL}}
	base := dto.GenerateImageInput{InlineData: &dto.GenerateImageInlineData{MimeType: "image/png", Data: onePixelPNGBase64}}
	reference := dto.GenerateImageInput{InlineData: &dto.GenerateImageInlineData{MimeType: "image/png", Data: onePixelPNGBase64}}
	body, _, err := PrepareGenerateImageGeminiNative(context.Background(), asyncReq, []dto.GenerateImageInput{base, reference}, GeminiFileDataOptions{})
	require.NoError(t, err)

	parts := body["contents"].([]interface{})[0].(map[string]interface{})["parts"].([]interface{})
	require.Len(t, parts, 4)
	assert.Equal(t, "replace the table", parts[0].(map[string]interface{})["text"])
	assert.Equal(t, map[string]interface{}{"referenceType": "BASE_IMAGE"}, parts[1].(map[string]interface{})["imageMetadata"])
	assert.NotContains(t, parts[2].(map[string]interface{}), "imageMetadata")
	assert.Equal(t, map[string]interface{}{"referenceType": "MASK"}, parts[3].(map[string]interface{})["imageMetadata"])
	_, maskData := parseDataURI(maskURL)
	assert.Equal(t, maskData, parts[3].(map[string]interface{})["inlineData"].(map[string]interface{})["data"])
}

// A layer decomposition asks for PNG output by default, as Google's example
// does, so the background layer is lossless; an explicit output format wins.
func TestGeminiNativeImageRequestSetsTheOutputFormat(t *testing.T) {
	layers, png, jpeg := ImageTaskLayerDecomposition, "png", "jpeg"
	tests := []struct {
		name   string
		req    dto.AsyncImageRequest
		want   interface{}
		absent bool
	}{
		{name: "layers default to png", req: dto.AsyncImageRequest{Model: "gemini-nano-banana-3-sp", Task: &layers}, want: map[string]interface{}{"mimeType": "image/png"}},
		{name: "layers keep an explicit jpeg", req: dto.AsyncImageRequest{Model: "gemini-nano-banana-3-sp", Task: &layers, OutputFormat: &jpeg}, want: map[string]interface{}{"mimeType": "image/jpeg"}},
		{name: "generation with png", req: dto.AsyncImageRequest{Model: "gemini-nano-banana-3", OutputFormat: &png}, want: map[string]interface{}{"mimeType": "image/png"}},
		{name: "generation without a format", req: dto.AsyncImageRequest{Model: "gemini-nano-banana-3"}, absent: true},
		{name: "other gemini models", req: dto.AsyncImageRequest{Model: "gemini-nano-banana-2.1-sp", OutputFormat: &png}, absent: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := buildGeminiNativeImageRequest(&tt.req, nil)
			imageConfig, _ := body["generationConfig"].(map[string]interface{})["imageConfig"].(map[string]interface{})
			if tt.absent {
				assert.NotContains(t, imageConfig, "imageOutputOptions")
				return
			}
			assert.Equal(t, tt.want, imageConfig["imageOutputOptions"])
		})
	}

	webp := "webp"
	err := ValidateGenerateImageRequest(&dto.GenerateImageRequest{Model: "gemini-nano-banana-3-sp", Prompt: "p", OutputFormat: &webp})
	require.ErrorContains(t, err, "output_format must be png or jpeg for Nano Banana 3")
}
