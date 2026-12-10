package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImageTaskV2RequestValidation(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantCode  string
		wantParam string
	}{
		{name: "misspelled top-level parameter", body: `{"model":"gpt-image-2","prompt":"draw","qualty":"high"}`, wantCode: "unknown_parameter", wantParam: "qualty"},
		{name: "unknown output member", body: `{"model":"gpt-image-2","prompt":"draw","output":{"fromat":"png"}}`, wantCode: "unknown_parameter", wantParam: "output.fromat"},
		{name: "unknown provider family", body: `{"model":"gpt-image-2","prompt":"draw","provider_options":{"midjourney":{}}}`, wantCode: "unknown_parameter", wantParam: "provider_options.midjourney"},
		{name: "unknown provider member", body: `{"model":"gpt-image-2","prompt":"draw","provider_options":{"openai":{"seed":1}}}`, wantCode: "unknown_parameter", wantParam: "provider_options.openai.seed"},
		{name: "unknown image member", body: `{"model":"gpt-image-2","prompt":"draw","images":[{"url":"https://a/b.png"},{"uri":"x"}]}`, wantCode: "unknown_parameter", wantParam: "images[1].uri"},
		{name: "options of another family", body: `{"model":"nano-banana-pro","prompt":"draw","provider_options":{"openai":{"moderation":"low"}}}`, wantCode: "invalid_request", wantParam: "provider_options.openai"},
		{name: "resolution and size together", body: `{"model":"nano-banana-pro","prompt":"draw","resolution":"2K","size":"1024x1024"}`, wantCode: "invalid_request", wantParam: "size"},
		{name: "gemini asks for several images", body: `{"model":"nano-banana-pro","prompt":"draw","n":2}`, wantCode: "invalid_request", wantParam: "n"},
		{name: "image with url and data", body: `{"model":"gpt-image-2","prompt":"draw","images":[{"url":"https://a/b.png","data":"aGk=","mime_type":"image/png"}]}`, wantCode: "invalid_request", wantParam: "images[0]"},
		{name: "data without mime type", body: `{"model":"gpt-image-2","prompt":"draw","images":[{"data":"aGk="}]}`, wantCode: "invalid_request", wantParam: "images[0].mime_type"},
		{name: "8K on a model without the 8K tier", body: `{"model":"nano-banana-pro","prompt":"draw","resolution":"8K"}`, wantCode: "invalid_request", wantParam: "resolution"},
		{name: "unknown gemini resolution", body: `{"model":"gemini-nano-banana-3-sp","prompt":"draw","resolution":"512px"}`, wantCode: "invalid_request", wantParam: "resolution"},
		{name: "long ratio on a model without it", body: `{"model":"gemini-3-pro-image","prompt":"draw","aspect_ratio":"1:8"}`, wantCode: "invalid_request", wantParam: "aspect_ratio"},
		{name: "pixel size on a gemini model", body: `{"model":"gemini-nano-banana-3-sp","prompt":"draw","size":"1024x1024"}`, wantCode: "invalid_request", wantParam: "size"},
		{name: "model outside the image families", body: `{"model":"gpt-5","prompt":"draw"}`, wantCode: "unsupported_model", wantParam: "model"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			v2Req, apiErr := decodeImageTaskV2Request([]byte(test.body))
			if apiErr == nil {
				_, apiErr = imageTaskV2ToGenerateImageRequest(v2Req)
			}
			require.NotNil(t, apiErr)
			assert.Equal(t, test.wantCode, apiErr.Code)
			assert.Equal(t, test.wantParam, apiErr.Param)
		})
	}
}

func TestImageTaskV2RequestMapsOntoTheUnifiedRequest(t *testing.T) {
	body := `{
		"model": "gpt-image-2.6-flare",
		"prompt": "a glass badge",
		"n": 2,
		"size": "1024x1024",
		"quality": "high",
		"images": [{"url": "https://example.com/ref.png"}, {"data": "aGk=", "mime_type": "image/png"}],
		"output": {"format": "png", "compression": 0, "background": "transparent"},
		"provider_options": {"openai": {"moderation": "low"}},
		"metadata": {"order_id": "A1024"}
	}`
	v2Req, apiErr := decodeImageTaskV2Request([]byte(body))
	require.Nil(t, apiErr)
	req, apiErr := imageTaskV2ToGenerateImageRequest(v2Req)
	require.Nil(t, apiErr)

	assert.Equal(t, "gpt-image-2.6-flare", req.Model)
	assert.Equal(t, "1024x1024", req.Size)
	require.NotNil(t, req.N)
	assert.Equal(t, uint(2), *req.N)
	require.Len(t, req.Images, 2)
	require.NotNil(t, req.Images[0].Value)
	assert.Equal(t, "https://example.com/ref.png", *req.Images[0].Value)
	require.NotNil(t, req.Images[1].InlineData)
	assert.Equal(t, "image/png", req.Images[1].InlineData.MimeType)
	require.NotNil(t, req.OutputCompression, "explicit zero compression must reach the upstream")
	assert.Equal(t, 0, *req.OutputCompression)
	require.NotNil(t, req.Background)
	assert.Equal(t, "transparent", *req.Background)
	require.NotNil(t, req.Moderation)
	assert.Equal(t, "low", *req.Moderation)
	assert.Equal(t, map[string]string{"order_id": "A1024"}, v2Req.Metadata)

	geminiReq, apiErr := decodeImageTaskV2Request([]byte(`{"model":"nano-banana-pro","prompt":"p","resolution":"2K","aspect_ratio":"16:9"}`))
	require.Nil(t, apiErr)
	mapped, apiErr := imageTaskV2ToGenerateImageRequest(geminiReq)
	require.Nil(t, apiErr)
	assert.Equal(t, "2K", mapped.Size, "resolution becomes the unified size tier")
	assert.Equal(t, "16:9", mapped.AspectRatio)

	banana3Req, apiErr := decodeImageTaskV2Request([]byte(`{"model":"gemini-nano-banana-3-sp","prompt":"p","resolution":"8k","aspect_ratio":"8:1"}`))
	require.Nil(t, apiErr)
	mapped, apiErr = imageTaskV2ToGenerateImageRequest(banana3Req)
	require.Nil(t, apiErr)
	assert.Equal(t, "8K", mapped.Size, "Nano Banana 3 takes the 8K tier")
	assert.Equal(t, "8:1", mapped.AspectRatio)
}

// task is a standard field: the v2 request carries it unchanged into the
// unified request, whose validation names the offending parameter.
func TestImageTaskV2MapsTheTask(t *testing.T) {
	v2Req, apiErr := decodeImageTaskV2Request([]byte(`{"model":"gemini-nano-banana-3-sp","task":"upscale","resolution":"4k","images":[{"url":"https://example.com/a.png"}]}`))
	require.Nil(t, apiErr)
	req, apiErr := imageTaskV2ToGenerateImageRequest(v2Req)
	require.Nil(t, apiErr)
	require.NotNil(t, req.Task)
	assert.Equal(t, "upscale", *req.Task)
	assert.Equal(t, "4K", req.Size)
	require.NoError(t, service.ValidateGenerateImageRequest(req))

	tests := []struct {
		body      string
		wantParam string
	}{
		{body: `{"model":"gemini-nano-banana-3-sp","task":"upscale","resolution":"1K","images":[{"url":"https://example.com/a.png"}]}`, wantParam: "resolution"},
		{body: `{"model":"gemini-nano-banana-3-sp","task":"upscale","resolution":"2K","images":[{"url":"https://example.com/a.png"}],"output":{"background":"transparent"}}`, wantParam: "output.background"},
		{body: `{"model":"gemini-nano-banana-3-sp","task":"layer_decomposition","images":[{"url":"https://example.com/a.png"}]}`, wantParam: "prompt"},
		{body: `{"model":"gemini-nano-banana-3-sp","task":"upscale","prompt":"sharper","images":[{"url":"https://example.com/a.png"}]}`, wantParam: "prompt"},
		{body: `{"model":"gemini-nano-banana-3-sp","task":"upscale","aspect_ratio":"1:1","images":[{"url":"https://example.com/a.png"}]}`, wantParam: "aspect_ratio"},
		{body: `{"model":"gemini-nano-banana-3-sp","task":"layers","prompt":"split","images":[{"url":"https://example.com/a.png"}]}`, wantParam: "task"},
		{body: `{"model":"gpt-image-2","task":"upscale","resolution":"2K","images":[{"url":"https://example.com/a.png"}]}`, wantParam: "task"},
	}
	for _, test := range tests {
		v2Req, apiErr := decodeImageTaskV2Request([]byte(test.body))
		require.Nil(t, apiErr)
		req, apiErr := imageTaskV2ToGenerateImageRequest(v2Req)
		require.Nil(t, apiErr)
		err := service.ValidateGenerateImageRequest(req)
		require.Error(t, err, test.body)
		assert.Equal(t, test.wantParam, imageTaskV2ErrorParam(err.Error()), err.Error())
	}
}

// A mask is the images[] entry marked reference_type "mask", as in Gemini's
// image_metadata; the base_image moves to the front.
func TestImageTaskV2MapsTheMask(t *testing.T) {
	v2Req, apiErr := decodeImageTaskV2Request([]byte(`{"model":"gemini-nano-banana-3-sp","prompt":"p","images":[{"url":"https://example.com/ref.png"},{"data":"aGk=","mime_type":"image/png","reference_type":"mask"},{"url":"https://example.com/a.png","reference_type":"base_image"}]}`))
	require.Nil(t, apiErr)
	req, apiErr := imageTaskV2ToGenerateImageRequest(v2Req)
	require.Nil(t, apiErr)
	require.NotNil(t, req.Mask)
	assert.Equal(t, "data:image/png;base64,aGk=", *req.Mask.ImageURL)
	require.Len(t, req.Images, 2)
	assert.Equal(t, "https://example.com/a.png", *req.Images[0].Value, "the base image comes first")
	assert.Equal(t, "https://example.com/ref.png", *req.Images[1].Value)

	tests := []struct {
		body      string
		wantCode  string
		wantParam string
	}{
		{body: `{"model":"gemini-nano-banana-3-sp","prompt":"p","images":[{"url":"https://example.com/m.png","reference_type":"mask"}]}`, wantCode: "invalid_request", wantParam: "images"},
		{body: `{"model":"gemini-nano-banana-3-sp","prompt":"p","images":[{"url":"https://example.com/m.png","reference_type":"style"}]}`, wantCode: "invalid_request", wantParam: "images[0].reference_type"},
		{body: `{"model":"gemini-nano-banana-2.1-sp","prompt":"p","images":[{"url":"https://example.com/a.png","reference_type":"base_image"},{"url":"https://example.com/m.png","reference_type":"mask"}]}`, wantCode: "invalid_request", wantParam: "images[1].reference_type"},
		{body: `{"model":"gpt-image-2","prompt":"p","mask":{"url":"https://example.com/m.png"}}`, wantCode: "unknown_parameter", wantParam: "mask"},
	}
	for _, test := range tests {
		v2Req, apiErr := decodeImageTaskV2Request([]byte(test.body))
		if apiErr == nil {
			_, apiErr = imageTaskV2ToGenerateImageRequest(v2Req)
		}
		require.NotNil(t, apiErr, test.body)
		assert.Equal(t, test.wantCode, apiErr.Code)
		assert.Equal(t, test.wantParam, apiErr.Param)
	}
}

func TestImageTaskV2ValidationMessagesNameTheirParameter(t *testing.T) {
	assert.Equal(t, "n", imageTaskV2ErrorParam("n must be an integer between 1 and 128"))
	assert.Equal(t, "images[2]", imageTaskV2ErrorParam("images[2]: unsupported image"))
	assert.Equal(t, "output.format", imageTaskV2ErrorParam("output_format must be one of png, jpeg, webp, svg, gif"))
	assert.Equal(t, "provider_options.openai.moderation", imageTaskV2ErrorParam("moderation must be one of auto, low"))
	assert.Equal(t, "", imageTaskV2ErrorParam("Seedream 5.0 Pro only supports prompt"))
}

func TestBuildImageTaskV2(t *testing.T) {
	succeeded := &model.Task{
		TaskID: "task_ok", Status: model.TaskStatusSuccess, SubmitTime: 100, StartTime: 101, FinishTime: 130,
		Properties: model.Properties{OriginModelName: "nano-banana-pro"},
	}
	succeeded.PrivateData.ImageAPI = &model.ImageTaskAPI{Version: "v2", Metadata: map[string]string{"order_id": "A1"}, RequestedImages: 2}
	succeeded.PrivateData.UpstreamTaskID = "upstream-secret"
	succeeded.SetData(dto.GenerateImageResult{Model: "nano-banana-pro", Images: []dto.GenerateImageData{
		{Url: "https://cdn.example/a.png", MimeType: "image/png", Size: "2752x1536"},
	}})

	result := buildImageTaskV2(succeeded)
	assert.Equal(t, "succeeded", result.Status)
	assert.Equal(t, "image.task", result.Object)
	require.Len(t, result.Images, 1)
	assert.Equal(t, 2752, result.Images[0].Width)
	assert.Equal(t, 1536, result.Images[0].Height)
	zero := 0
	assert.Equal(t, &dto.ImageTaskV2Usage{Images: 1, Requested: 2, InputTokens: &zero, OutputTokens: &zero, ImageOutputTokens: &zero}, result.Usage,
		"token counts read 0 when the upstream reports none")
	assert.Equal(t, map[string]string{"order_id": "A1"}, result.Metadata)
	require.NotNil(t, result.CompletedAt)
	encoded, err := common.Marshal(result)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "upstream-secret")

	running := &model.Task{TaskID: "task_running", Status: model.TaskStatusInProgress, StartTime: 5}
	assert.Equal(t, "running", buildImageTaskV2(running).Status)
	assert.Equal(t, "queued", buildImageTaskV2(&model.Task{Status: model.TaskStatusSubmitted}).Status)
	assert.Nil(t, buildImageTaskV2(running).Usage)
}

func TestImageTaskV2FailureCodes(t *testing.T) {
	tests := []struct {
		reason        string
		detail        *model.TaskErrorDetail
		wantCode      string
		wantRetryable bool
	}{
		{reason: "任务执行中断（服务重启），已自动退款，请重新提交", wantCode: "interrupted", wantRetryable: true},
		{reason: "任务超时（30分钟）", wantCode: "timeout", wantRetryable: true},
		{reason: "上游未返回图片数据", wantCode: "no_image_generated", wantRetryable: true},
		{reason: "finishReason=IMAGE_SAFETY", detail: &model.TaskErrorDetail{UpstreamStatus: 200}, wantCode: "no_image_generated", wantRetryable: true},
		{reason: "上传图片到对象存储失败: boom", wantCode: "storage_failed", wantRetryable: true},
		{reason: "准备参考图片失败: 404", wantCode: "reference_unreadable"},
		{reason: "上游返回错误", detail: &model.TaskErrorDetail{UpstreamStatus: 429, RetryAction: "resubmit"}, wantCode: "upstream_unavailable", wantRetryable: true},
		{reason: "上游返回错误", detail: &model.TaskErrorDetail{UpstreamStatus: 400, UpstreamCode: "moderation_blocked"}, wantCode: "content_blocked"},
		{reason: "上游返回错误", detail: &model.TaskErrorDetail{UpstreamStatus: 400, UpstreamCode: "invalid_size"}, wantCode: "upstream_rejected"},
		{reason: "内部错误", wantCode: "generation_failed"},
	}
	for _, test := range tests {
		t.Run(test.wantCode+"/"+test.reason, func(t *testing.T) {
			task := &model.Task{Status: model.TaskStatusFailure, FailReason: test.reason}
			task.PrivateData.ErrorDetail = test.detail
			apiErr := buildImageTaskV2(task).Error
			require.NotNil(t, apiErr)
			assert.Equal(t, test.wantCode, apiErr.Code)
			assert.Equal(t, test.wantRetryable, apiErr.Retryable)
			assert.Equal(t, test.reason, apiErr.Message)
		})
	}
}

func TestImageTaskV2Idempotency(t *testing.T) {
	db := setupTokenControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ImageTaskIdempotency{}, &model.Task{}))

	first, created, err := model.ReserveImageTaskIdempotencyKey(7, "key-1", "hash-a")
	require.NoError(t, err)
	require.True(t, created)
	again, created, err := model.ReserveImageTaskIdempotencyKey(7, "key-1", "hash-a")
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, first.Id, again.Id)

	replay := func(record *model.ImageTaskIdempotency, hash string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v2/images", nil)
		replayImageTaskV2Idempotency(ctx, 7, record, hash)
		return recorder
	}
	// A different body under the same key is a conflict.
	recorder := replay(again, "hash-b")
	assert.Equal(t, http.StatusConflict, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "idempotency_conflict")
	// The first request has not created its task yet.
	recorder = replay(again, "hash-a")
	assert.Equal(t, http.StatusConflict, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "idempotency_in_progress")

	// Once bound, the same request returns the task it created.
	task := &model.Task{TaskID: "task_idem", UserId: 7, Platform: constant.TaskPlatformGenerateImage, Status: model.TaskStatusSubmitted, Data: json.RawMessage(`{}`)}
	require.NoError(t, db.Create(task).Error)
	require.NoError(t, model.BindImageTaskIdempotencyKey(first.Id, task.TaskID))
	bound, _, err := model.ReserveImageTaskIdempotencyKey(7, "key-1", "hash-a")
	require.NoError(t, err)
	recorder = replay(bound, "hash-a")
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"id":"task_idem"`)

	// Another user's key is independent.
	_, created, err = model.ReserveImageTaskIdempotencyKey(8, "key-1", "hash-b")
	require.NoError(t, err)
	assert.True(t, created)
	// A released key can be reserved again.
	require.NoError(t, model.ReleaseImageTaskIdempotencyKey(first.Id))
	_, created, err = model.ReserveImageTaskIdempotencyKey(7, "key-1", "hash-b")
	require.NoError(t, err)
	assert.True(t, created)
}

func TestSubmitImageTaskV2RejectsBeforeBilling(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v2/images", strings.NewReader(`{"model":"gpt-image-2","prompt":"draw","qualty":"high"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")

	SubmitImageTaskV2(ctx)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	var response struct {
		Error dto.ImageTaskV2Error `json:"error"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.Equal(t, "unknown_parameter", response.Error.Code)
	assert.Equal(t, "qualty", response.Error.Param)
}

func TestImageModelCapabilities(t *testing.T) {
	gemini, ok := imageModelCapability("nano-banana-pro")
	require.True(t, ok)
	assert.Equal(t, "gemini", gemini.Family)
	assert.Equal(t, 1, gemini.MaxImages)
	assert.Contains(t, gemini.AspectRatios, "21:9")
	assert.NotContains(t, gemini.AspectRatios, "1:8")
	flash, ok := imageModelCapability("gemini-3.1-flash-image")
	require.True(t, ok)
	assert.Contains(t, flash.AspectRatios, "1:8", "3.1 Flash also takes the long ratios")
	assert.NotContains(t, flash.Resolutions, "8K")
	banana3, ok := imageModelCapability("gemini-nano-banana-3-sd")
	require.True(t, ok)
	assert.Equal(t, []string{"1K", "2K", "4K", "8K"}, banana3.Resolutions)
	assert.Equal(t, []string{"auto", "transparent", "opaque"}, banana3.Backgrounds)
	assert.Empty(t, flash.Backgrounds, "only Nano Banana 3 renders a transparent background")
	assert.Contains(t, banana3.AspectRatios, "8:1")
	assert.Equal(t, []string{"generate", "upscale", "svg_layering", "layer_decomposition", "segmentation"}, banana3.Tasks)
	assert.True(t, banana3.AcceptsMask)
	assert.False(t, flash.AcceptsMask)
	assert.Empty(t, flash.Tasks)
	banana21, ok := imageModelCapability("gemini-nano-banana-2.1-sp")
	require.True(t, ok)
	assert.Contains(t, banana21.AspectRatios, "4:1")
	assert.Equal(t, []string{"1K", "2K", "4K"}, banana21.Resolutions)

	gpt, ok := imageModelCapability("gpt-image-2.6-flare-sd")
	require.True(t, ok)
	assert.Contains(t, gpt.Qualities, "max")
	assert.Contains(t, gpt.OutputFormats, "gif")

	seedream, ok := imageModelCapability("dola-seedream-5-5-261028-ep")
	require.True(t, ok)
	assert.Equal(t, []string{"watermark"}, seedream.ProviderOptions, "layer decomposition is 5.0 Pro only")
	assert.Equal(t, []string{"1K", "1.5K", "2K"}, seedream.Resolutions, "the upstream rejects a 4K preset")
	seedreamPro, ok := imageModelCapability("dola-seedream-5-0-pro-260628-ep")
	require.True(t, ok)
	assert.Equal(t, []string{"1K", "1.5K", "2K"}, seedreamPro.Resolutions)
	assert.Equal(t, []string{"generate", "layer_decomposition"}, seedreamPro.Tasks)
	assert.Empty(t, seedream.Tasks)

	for _, name := range []string{"gpt-5", "gemini-3.1-pro-preview", "gemini-omni-flash-preview"} {
		_, ok = imageModelCapability(name)
		assert.False(t, ok, name)
	}
	_, ok = imageModelCapability("gemini-nano-banana-2.1-sp")
	assert.True(t, ok)
}

func TestImageTaskV2ReportsTokensAndTheSettledCharge(t *testing.T) {
	general := operation_setting.GetGeneralSetting()
	originalDisplay, originalRate := general.QuotaDisplayType, operation_setting.USDExchangeRate
	t.Cleanup(func() {
		general.QuotaDisplayType = originalDisplay
		operation_setting.USDExchangeRate = originalRate
	})
	general.QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	operation_setting.USDExchangeRate = 1

	succeeded := &model.Task{TaskID: "task_billed", Status: model.TaskStatusSuccess, Quota: 410796}
	succeeded.PrivateData.ImageUsage = &model.ImageTaskUsage{InputTokens: 12, OutputTokens: 1329, ImageOutputTokens: 1120}
	succeeded.SetData(dto.GenerateImageResult{Images: []dto.GenerateImageData{{Url: "https://cdn.example/a.png"}}})
	result := buildImageTaskV2(succeeded)
	require.NotNil(t, result.Usage.InputTokens)
	assert.Equal(t, 12, *result.Usage.InputTokens)
	assert.Equal(t, 1329, *result.Usage.OutputTokens)
	assert.Equal(t, 1120, *result.Usage.ImageOutputTokens)
	assert.Equal(t, &dto.ImageTaskV2Bill{Amount: 0.821592, Currency: "CNY", Quota: 410796}, result.Billing)

	// A failed task is refunded, so it reports a zero charge.
	failed := &model.Task{Status: model.TaskStatusFailure, Quota: 0, FailReason: "上游未返回图片数据"}
	assert.Equal(t, &dto.ImageTaskV2Bill{Amount: 0, Currency: "CNY", Quota: 0}, buildImageTaskV2(failed).Billing)

	// Unfinished tasks carry no charge yet.
	assert.Nil(t, buildImageTaskV2(&model.Task{Status: model.TaskStatusInProgress, Quota: 6000}).Billing)

	general.QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	assert.Equal(t, "USD", buildImageTaskV2(succeeded).Billing.Currency)
}

func TestImageTaskV2MapsMiniMaxH3Options(t *testing.T) {
	v2Req, apiErr := decodeImageTaskV2Request([]byte(`{"model":"MiniMax-H3-Image","prompt":"p","resolution":"4K","aspect_ratio":"16:9","n":3,"provider_options":{"minimax":{"watermark":false,"disable_prompt_enhanced":true}}}`))
	require.Nil(t, apiErr)
	req, apiErr := imageTaskV2ToGenerateImageRequest(v2Req)
	require.Nil(t, apiErr)
	assert.Equal(t, "4K", req.Size)
	assert.Equal(t, "16:9", req.AspectRatio)
	require.NotNil(t, req.Watermark)
	assert.False(t, *req.Watermark, "explicit false must reach the upstream")
	require.NotNil(t, req.DisablePromptEnhanced)
	assert.True(t, *req.DisablePromptEnhanced)

	v2Req, apiErr = decodeImageTaskV2Request([]byte(`{"model":"MiniMax-H3-Image-Highspeed","prompt":"p","provider_options":{"seedream":{"watermark":true}}}`))
	require.Nil(t, apiErr)
	_, apiErr = imageTaskV2ToGenerateImageRequest(v2Req)
	require.NotNil(t, apiErr)
	assert.Equal(t, "provider_options.seedream", apiErr.Param)

	capability, ok := imageModelCapability("MiniMax-H3-Image-Highspeed")
	require.True(t, ok)
	assert.Equal(t, "minimax", capability.Family)
	assert.Equal(t, 10, capability.MaxImages)
	assert.Equal(t, 16, capability.MaxReferences)
	assert.Equal(t, []string{"1K", "2K", "4K"}, capability.Resolutions)
}
