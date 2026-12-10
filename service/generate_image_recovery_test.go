package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// imageRecoveryFixture seeds a wallet-billed unified image task and replaces
// the dispatcher so a recovery pass records which tasks it would run.
func imageRecoveryFixture(t *testing.T) (dispatched *[]string) {
	t.Helper()
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.SystemInstance{}))
	t.Cleanup(func() { model.DB.Exec("DELETE FROM system_instances") })
	seedUser(t, 61, 10000)
	seedToken(t, 61, 61, "sk-image-recovery", 5000)
	seedChannel(t, 61)

	var runs []string
	original := dispatchImageTaskRun
	dispatchImageTaskRun = func(_ context.Context, task *model.Task) { runs = append(runs, task.TaskID) }
	t.Cleanup(func() { dispatchImageTaskRun = original })
	return &runs
}

func seedImageTask(t *testing.T, taskID string, status model.TaskStatus, replay *model.ImageTaskReplay) *model.Task {
	t.Helper()
	task := makeTask(61, 61, 3000, 61, BillingSourceWallet, 0)
	task.TaskID = taskID
	task.Platform = constant.TaskPlatformGenerateImage
	task.Action = "generateContent"
	task.Status = status
	task.SubmitTime = time.Now().Add(-5 * time.Minute).Unix()
	task.PrivateData.ImageReplay = replay
	require.NoError(t, model.DB.Create(task).Error)
	return task
}

func reloadImageTask(t *testing.T, taskID string) *model.Task {
	t.Helper()
	task, exists, err := model.GetByOnlyTaskId(taskID)
	require.NoError(t, err)
	require.True(t, exists)
	return task
}

func TestBeginImageTaskRunClaimsATaskOnce(t *testing.T) {
	imageRecoveryFixture(t)
	seedImageTask(t, "task_claim_once", model.TaskStatusSubmitted, nil)

	first := reloadImageTask(t, "task_claim_once")
	second := reloadImageTask(t, "task_claim_once")
	require.True(t, beginImageTaskRun(first))
	defer endImageTaskRun(first)
	assert.False(t, beginImageTaskRun(second), "the same process must not run a task twice")

	// A copy that lost the in-memory claim still loses the database claim.
	endImageTaskRun(first)
	stale := reloadImageTask(t, "task_claim_once")
	stale.Status = model.TaskStatusSubmitted
	assert.False(t, beginImageTaskRun(stale), "a task already in progress cannot be claimed again")

	stored := reloadImageTask(t, "task_claim_once")
	assert.Equal(t, model.TaskStatus(model.TaskStatusInProgress), stored.Status)
	require.NotNil(t, stored.PrivateData.ImageReplay)
	assert.Equal(t, 1, stored.PrivateData.ImageReplay.Runs)
	node, startedAt := imageTaskRunner()
	assert.Equal(t, node, stored.PrivateData.ImageReplay.RunnerNode)
	assert.Equal(t, startedAt, stored.PrivateData.ImageReplay.RunnerStartedAt)
}

func TestRecoverInterruptedImageTasks(t *testing.T) {
	dispatched := imageRecoveryFixture(t)
	now := time.Now().Unix()
	request := json.RawMessage(`{"model":"nano-banana-pro","prompt":"draw"}`)

	// The runner of this task restarted: same node name, a different start time.
	require.NoError(t, model.UpsertSystemInstance("node-a", map[string]any{}, now-10, now))
	restarted := seedImageTask(t, "task_restarted", model.TaskStatusInProgress,
		&model.ImageTaskReplay{Request: request, Runs: 1, RunnerNode: "node-a", RunnerStartedAt: now - 3600})
	// Its runner is alive and still executing it.
	require.NoError(t, model.UpsertSystemInstance("node-b", map[string]any{}, now-600, now))
	seedImageTask(t, "task_running", model.TaskStatusInProgress,
		&model.ImageTaskReplay{Request: request, Runs: 1, RunnerNode: "node-b", RunnerStartedAt: now - 600})
	// Interrupted on its second run: fails and is refunded.
	exhausted := seedImageTask(t, "task_exhausted", model.TaskStatusInProgress,
		&model.ImageTaskReplay{Request: request, Runs: imageTaskMaxRuns, RunnerNode: "node-gone", RunnerStartedAt: now - 60})
	// Interrupted without a replay request: fails and is refunded.
	seedImageTask(t, "task_no_request", model.TaskStatusInProgress,
		&model.ImageTaskReplay{Runs: 1, RunnerNode: "node-gone", RunnerStartedAt: now - 60})
	// Claimed before runner tracking existed: left to the timeout sweep.
	seedImageTask(t, "task_untracked", model.TaskStatusInProgress, nil)
	// Submitted but never dispatched.
	seedImageTask(t, "task_never_ran", model.TaskStatusSubmitted, &model.ImageTaskReplay{Request: request})
	// Just submitted: its own dispatch is still starting.
	fresh := seedImageTask(t, "task_fresh", model.TaskStatusSubmitted, &model.ImageTaskReplay{Request: request})
	require.NoError(t, model.DB.Model(fresh).Update("submit_time", now).Error)

	RecoverInterruptedImageTasks(context.Background())

	assert.ElementsMatch(t, []string{"task_restarted", "task_never_ran"}, *dispatched)
	assert.Equal(t, model.TaskStatus(model.TaskStatusSubmitted), reloadImageTask(t, restarted.TaskID).Status)
	assert.Equal(t, model.TaskStatus(model.TaskStatusInProgress), reloadImageTask(t, "task_running").Status)
	assert.Equal(t, model.TaskStatus(model.TaskStatusInProgress), reloadImageTask(t, "task_untracked").Status)

	for _, taskID := range []string{exhausted.TaskID, "task_no_request"} {
		failed := reloadImageTask(t, taskID)
		assert.Equal(t, model.TaskStatus(model.TaskStatusFailure), failed.Status, taskID)
		require.NotNil(t, failed.PrivateData.ImageReplay)
		assert.Empty(t, failed.PrivateData.ImageReplay.Request, taskID)
	}
	// Both interrupted tasks are refunded in full.
	assert.Equal(t, 10000+2*3000, getUserQuota(t, 61))
}

func TestNoImageFailureIsRefunded(t *testing.T) {
	imageRecoveryFixture(t)
	task := seedImageTask(t, "task_no_image", model.TaskStatusInProgress, nil)
	task.Status = model.TaskStatusFailure
	task.FailReason = "上游未返回图片数据"
	// Gemini answered 200 and reported tokens but delivered no image.
	task.PrivateData.ErrorDetail = imageUpstreamUsageDetail(120, 30)

	RefundFailedTaskQuotaByUpstreamUsage(context.Background(), task)

	assert.Equal(t, 10000+3000, getUserQuota(t, 61))
}

func TestImageTaskReplayBodySkipsOversizedRequests(t *testing.T) {
	assert.NotNil(t, ImageTaskReplayBody(map[string]interface{}{"contents": []interface{}{}}))
	huge := make([]byte, imageTaskReplayMaxBytes)
	for i := range huge {
		huge[i] = 'a'
	}
	assert.Nil(t, ImageTaskReplayBody(map[string]interface{}{"data": string(huge)}))
}

func TestGenerateImageReplayRequestRebuildsTheSameUpstreamRequest(t *testing.T) {
	inline := "iVBORw0KGgo="
	url := "https://example.com/ref.png"
	zero := 0
	disabled := false
	original := &dto.GenerateImageRequest{
		Model:             "gpt-image-2",
		Prompt:            "draw",
		Size:              "1024x1024",
		OutputCompression: &zero,
		Watermark:         &disabled,
		Images: []dto.GenerateImageInput{
			{Value: &url},
			{InlineData: &dto.GenerateImageInlineData{MimeType: "image/png", Data: inline}},
		},
	}

	// Without object storage the inline image stays inline and the request is kept.
	body, moved := BuildGenerateImageReplayRequest(context.Background(), original)
	require.NotNil(t, body)
	assert.Nil(t, moved)

	var replayed dto.GenerateImageRequest
	require.NoError(t, common.Unmarshal(body, &replayed))
	assert.Equal(t, GenerateImageToAsyncRequest(original), GenerateImageToAsyncRequest(&replayed))
	require.NotNil(t, replayed.OutputCompression, "explicit zero must survive the replay copy")
	require.NotNil(t, replayed.Watermark, "explicit false must survive the replay copy")
}

func TestNextGenerateImageChannelFollowsPriorityTiersOfTheSelectedGroup(t *testing.T) {
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Ability{}))
	originalMemoryCache := common.MemoryCacheEnabled
	t.Cleanup(func() {
		model.DB.Exec("DELETE FROM abilities")
		common.MemoryCacheEnabled = originalMemoryCache
	})

	seedImageChannel := func(id, channelType int, priority int64) {
		channel := &model.Channel{
			Id: id, Name: "image", Key: "sk-test", Type: channelType, Status: common.ChannelStatusEnabled,
			Group: "vip", Models: "gpt-image-2", Priority: &priority,
		}
		require.NoError(t, model.DB.Create(channel).Error)
		require.NoError(t, model.DB.Create(&model.Ability{
			Group: "vip", Model: "gpt-image-2", ChannelId: id, Enabled: true, Priority: &priority,
		}).Error)
	}
	seedImageChannel(71, constant.ChannelTypeOpenAI, 10)
	seedImageChannel(72, constant.ChannelTypeOpenAI, 0)
	common.MemoryCacheEnabled = true
	model.InitChannelCache()

	task := &model.Task{
		ChannelId:  71,
		Group:      "auto",
		Action:     "generate",
		Properties: model.Properties{OriginModelName: "gpt-image-2"},
	}
	// An auto token without the resolved group recorded keeps its channel.
	assert.Nil(t, nextGenerateImageChannel(task, 1))

	task.PrivateData.ImageReplay = &model.ImageTaskReplay{Group: "vip"}
	next := nextGenerateImageChannel(task, 1)
	require.NotNil(t, next)
	assert.Equal(t, 72, next.Id, "the first retry moves to the next priority tier")

	// An upscale or a layer decomposition stays on its channel: another
	// channel of the model may not implement the operation.
	task.PrivateData.ImageReplay.Request = []byte(`{"model":"gpt-image-2","task":"upscale"}`)
	assert.Nil(t, nextGenerateImageChannel(task, 1))
	task.PrivateData.ImageReplay.Request = []byte(`{"model":"gpt-image-2","prompt":"draw"}`)
	require.NotNil(t, nextGenerateImageChannel(task, 1))

	// A channel that would need another upstream protocol is never picked.
	task.Action = "generateContent"
	assert.Nil(t, nextGenerateImageChannel(task, 1))
}

func TestGenerateImageRetryRecordsEachChannelItUsed(t *testing.T) {
	originalRetryTimes := common.RetryTimes
	originalRanges := operation_setting.AutomaticRetryStatusCodeRanges
	t.Cleanup(func() {
		common.RetryTimes = originalRetryTimes
		operation_setting.AutomaticRetryStatusCodeRanges = originalRanges
	})
	common.RetryTimes = 2
	operation_setting.AutomaticRetryStatusCodeRanges = []operation_setting.StatusCodeRange{
		{Start: http.StatusBadGateway, End: http.StatusBadGateway},
	}
	statuses := []int{http.StatusBadGateway, http.StatusOK}
	attempts := 0
	task := &model.Task{ChannelId: 71, TaskID: "task-switch"}
	resp, relayErr, err := doGenerateImageRequestWithStatusRetry(context.Background(), task, func() (any, error) {
		status := statuses[attempts]
		attempts++
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	}, func(retry int) { task.ChannelId = 72 })

	require.NoError(t, err)
	require.Nil(t, relayErr)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, []string{"71", "72"}, task.PrivateData.UsedChannels)
}

func TestGenerateImageRetryMovesOnAfterAConnectionFailure(t *testing.T) {
	originalRetryTimes := common.RetryTimes
	t.Cleanup(func() { common.RetryTimes = originalRetryTimes })
	common.RetryTimes = 1

	attempts := 0
	task := &model.Task{ChannelId: 71, TaskID: "task-connection"}
	resp, relayErr, err := doGenerateImageRequestWithStatusRetry(context.Background(), task, func() (any, error) {
		attempts++
		if attempts == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	}, func(retry int) { task.ChannelId = 72 })

	require.NoError(t, err)
	require.Nil(t, relayErr)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, []string{"71", "72"}, task.PrivateData.UsedChannels)

	// Without retries left the connection failure ends the request.
	common.RetryTimes = 0
	task = &model.Task{ChannelId: 71, TaskID: "task-connection-final"}
	_, _, err = doGenerateImageRequestWithStatusRetry(context.Background(), task, func() (any, error) {
		return nil, io.ErrUnexpectedEOF
	}, nil)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

// An upstream image shorter than the 512-byte sniffing window must not panic
// the worker.
func TestDetectImageMimeTypeAcceptsTinyImages(t *testing.T) {
	tinyPNG := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgAAAAAgABSK+kcQAAAABJRU5ErkJggg=="
	assert.Equal(t, "image/png", detectImageMimeType(tinyPNG))
}

// A task that gets no image reports the error information from the upstream
// response itself.
func TestNoImageFailureReportsTheUpstreamErrorFields(t *testing.T) {
	longData := strings.Repeat("A", 5000)
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "gemini safety block with a reply",
			body: `{"candidates":[{"finishReason":"IMAGE_SAFETY","finishMessage":"Unable to show the generated image.","content":{"parts":[{"text":"thinking","thought":true},{"text":"I can't draw that."}]}}],"usageMetadata":{"promptTokenCount":12}}`,
			want: "finishReason=IMAGE_SAFETY; finishMessage=Unable to show the generated image.; text=I can't draw that.",
		},
		{
			name: "gemini blocked prompt",
			body: `{"promptFeedback":{"blockReason":"PROHIBITED_CONTENT"},"usageMetadata":{"promptTokenCount":12}}`,
			want: "promptFeedback.blockReason=PROHIBITED_CONTENT",
		},
		{
			name: "seedream failed item",
			body: `{"data":[{"error":{"code":"OutputImageSensitiveContentDetected","message":"The generated image may contain sensitive content."}}],"usage":{"generated_images":0}}`,
			want: "data[0].error.code=OutputImageSensitiveContentDetected; data[0].error.message=The generated image may contain sensitive content.",
		},
		{
			name: "error object",
			body: `{"error":{"message":"bad prompt","type":"invalid_request_error","code":"content_policy_violation"}}`,
			want: "error.code=content_policy_violation; error.type=invalid_request_error; error.message=bad prompt",
		},
		{
			name: "nothing to extract falls back to the shortened body",
			body: `{"data":[{"b64_json":"` + longData + `"}]}`,
			want: `{"data":[{"b64_json":"[omitted 5000 bytes]"}]}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, imageUpstreamErrorMessage([]byte(test.body)))
		})
	}
	// A body that is not JSON is quoted as text, capped at 4 KB.
	assert.Len(t, []rune(imageUpstreamErrorMessage([]byte(strings.Repeat("x", 9000)))), 4097)
}
