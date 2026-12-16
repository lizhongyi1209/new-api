package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/bytedance/gopkg/util/gopool"
)

const (
	// imageTaskMaxRuns bounds how often one asynchronous image task executes.
	// A second interrupted run fails the task and refunds it: an interrupted
	// synchronous upstream call may already have been billed upstream, so
	// running it again costs the platform, never the user.
	imageTaskMaxRuns = 2
	// imageTaskDispatchGraceSeconds leaves a just-submitted task to the
	// dispatch its own submission started.
	imageTaskDispatchGraceSeconds = 30
	// imageTaskReplayMaxBytes bounds a request kept for replay when its inline
	// images could not be moved to object storage.
	imageTaskReplayMaxBytes   = 4 << 20
	imageTaskRecoveryInterval = 30 * time.Second
	imageTaskRecoveryBatch    = 100
)

var (
	// dispatchImageTaskRun starts a recovered task in the background; tests
	// replace it to observe dispatch without calling an upstream.
	dispatchImageTaskRun = dispatchRecoveredImageTask

	imageTaskActiveRuns        sync.Map
	imageTaskRecoveryOnce      sync.Once
	imageTaskRecoveryPlatforms = []constant.TaskPlatform{constant.TaskPlatformGenerateImage, constant.TaskPlatformAsyncImage}
)

// imageTaskRunner names this process the way the system instance registry
// does, so a recovery pass can tell whether a task's runner is still alive.
func imageTaskRunner() (string, int64) {
	name := strings.TrimSpace(common.NodeName)
	if name == "" {
		if hostname, err := os.Hostname(); err == nil {
			name = strings.TrimSpace(hostname)
		}
	}
	return name, common.StartTime
}

// beginImageTaskRun claims a queued image task for this process. It returns
// false when another run already owns the task, in which case the caller must
// leave the task untouched.
func beginImageTaskRun(task *model.Task) bool {
	if task == nil || task.TaskID == "" {
		return false
	}
	if _, loaded := imageTaskActiveRuns.LoadOrStore(task.TaskID, struct{}{}); loaded {
		return false
	}
	fromStatus := task.Status
	switch fromStatus {
	case model.TaskStatusSubmitted, model.TaskStatusQueued, model.TaskStatusNotStart:
	default:
		imageTaskActiveRuns.Delete(task.TaskID)
		return false
	}
	if task.PrivateData.ImageReplay == nil {
		task.PrivateData.ImageReplay = &model.ImageTaskReplay{}
	}
	replay := task.PrivateData.ImageReplay
	replay.Runs++
	replay.RunnerNode, replay.RunnerStartedAt = imageTaskRunner()
	task.Status = model.TaskStatusInProgress
	task.StartTime = time.Now().Unix()
	task.Progress = "50%"
	won, err := task.UpdateWithStatus(fromStatus)
	if err != nil || !won {
		imageTaskActiveRuns.Delete(task.TaskID)
		return false
	}
	return true
}

func endImageTaskRun(task *model.Task) {
	if task != nil {
		imageTaskActiveRuns.Delete(task.TaskID)
	}
}

// clearImageTaskReplayRequest drops the replay request once a task is
// terminal. The caller persists the task.
func clearImageTaskReplayRequest(task *model.Task) {
	if task != nil && task.PrivateData.ImageReplay != nil {
		task.PrivateData.ImageReplay.Request = nil
	}
}

// BuildGenerateImageReplayRequest returns the request kept for a rerun of a
// unified image task. Inline images are moved to R2 under tmp/input/ and
// referenced by URL; an image that cannot be moved stays inline, and the
// request is still kept when it fits imageTaskReplayMaxBytes. The second
// result is the request with the moved references, nil when nothing moved.
func BuildGenerateImageReplayRequest(ctx context.Context, req *dto.GenerateImageRequest) ([]byte, *dto.GenerateImageRequest) {
	if req == nil {
		return nil, nil
	}
	replay := *req
	replay.Images = append([]dto.GenerateImageInput(nil), req.Images...)
	moved := false
	for i, input := range replay.Images {
		mimeType, data := "", ""
		switch {
		case input.InlineData != nil:
			mimeType, data = input.InlineData.MimeType, input.InlineData.Data
		case input.Value != nil && strings.HasPrefix(strings.TrimSpace(*input.Value), "data:"):
			mimeType, data = parseDataURI(strings.TrimSpace(*input.Value))
		default:
			continue
		}
		storedURL := storeImageTaskReplayInput(ctx, data)
		if storedURL == "" {
			continue
		}
		if strings.TrimSpace(mimeType) == "" {
			mimeType = "image/png"
		}
		replay.Images[i] = dto.GenerateImageInput{FileData: &dto.GenerateImageFileData{MimeType: mimeType, FileURI: storedURL}}
		moved = true
	}
	for _, reference := range []**dto.ImageReference{&replay.Mask, &replay.Markup} {
		if *reference == nil || (*reference).ImageURL == nil {
			continue
		}
		value := strings.TrimSpace(*(*reference).ImageURL)
		if !strings.HasPrefix(value, "data:") {
			continue
		}
		_, data := parseDataURI(value)
		storedURL := storeImageTaskReplayInput(ctx, data)
		if storedURL == "" {
			continue
		}
		copied := **reference
		copied.ImageURL = &storedURL
		*reference = &copied
		moved = true
	}
	body, err := common.Marshal(replay)
	if err != nil {
		return nil, nil
	}
	if len(body) > imageTaskReplayMaxBytes {
		body = nil
	}
	if !moved {
		return body, nil
	}
	return body, &replay
}

func storeImageTaskReplayInput(ctx context.Context, data string) string {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data))
	if err != nil || len(decoded) == 0 {
		return ""
	}
	attachment, err := StoreTemporaryInputAttachmentToR2(ctx, bytes.NewReader(decoded), "")
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("generate_image: replay input stays inline: %v", err))
		return ""
	}
	return attachment.URL
}

// ImageTaskReplayBody returns a native request body to keep for replay, or nil
// when it is too large to keep.
func ImageTaskReplayBody(body map[string]interface{}) []byte {
	encoded, err := common.Marshal(body)
	if err != nil || len(encoded) > imageTaskReplayMaxBytes {
		return nil
	}
	return encoded
}

// StartImageTaskRecovery resumes asynchronous image tasks whose runner
// stopped, on the master node only.
func StartImageTaskRecovery() {
	imageTaskRecoveryOnce.Do(func() {
		if !common.IsMasterNode {
			return
		}
		gopool.Go(func() {
			ticker := time.NewTicker(imageTaskRecoveryInterval)
			defer ticker.Stop()
			for pass := 0; ; pass++ {
				RecoverInterruptedImageTasks(context.Background())
				// Expired /v2/images Idempotency-Keys are cleared every ten minutes.
				if pass%20 == 0 {
					if err := model.DeleteExpiredImageTaskIdempotencyKeys(time.Now().Unix()); err != nil {
						logger.LogWarn(context.Background(), fmt.Sprintf("image idempotency cleanup failed: %v", err))
					}
				}
				<-ticker.C
			}
		})
	})
}

// RecoverInterruptedImageTasks runs queued tasks that no process picked up and
// reruns tasks whose runner is gone, failing and refunding a task that already
// used imageTaskMaxRuns executions.
func RecoverInterruptedImageTasks(ctx context.Context) {
	tasks := model.GetUnfinishedImageTasks(imageTaskRecoveryPlatforms, imageTaskRecoveryBatch)
	if len(tasks) == 0 {
		return
	}
	instances, err := model.ListSystemInstances()
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("generate_image recovery: list system instances failed: %v", err))
		return
	}
	now := time.Now().Unix()
	for _, task := range tasks {
		if _, active := imageTaskActiveRuns.Load(task.TaskID); active {
			continue
		}
		switch task.Status {
		case model.TaskStatusSubmitted, model.TaskStatusQueued, model.TaskStatusNotStart:
			if now-task.SubmitTime < imageTaskDispatchGraceSeconds {
				continue
			}
		case model.TaskStatusInProgress:
			if imageTaskRunnerAlive(task, instances, now) {
				continue
			}
			replay := task.PrivateData.ImageReplay
			if replay == nil || len(replay.Request) == 0 || replay.Runs >= imageTaskMaxRuns {
				failInterruptedImageTask(ctx, task)
				continue
			}
			task.Status = model.TaskStatusSubmitted
			task.Progress = "0%"
			if won, err := task.UpdateWithStatus(model.TaskStatusInProgress); err != nil || !won {
				continue
			}
			logger.LogWarn(ctx, fmt.Sprintf("generate_image recovery: task %s requeued after its runner %s stopped (run %d)",
				task.TaskID, replay.RunnerNode, replay.Runs))
		default:
			continue
		}
		dispatchImageTaskRun(ctx, task)
	}
}

// imageTaskRunnerAlive reports whether the process that claimed the task's
// latest run still reports itself. A task claimed before runner tracking
// existed is left to the timeout sweep.
func imageTaskRunnerAlive(task *model.Task, instances []*model.SystemInstance, now int64) bool {
	replay := task.PrivateData.ImageReplay
	if replay == nil || replay.RunnerNode == "" {
		return true
	}
	node, startedAt := imageTaskRunner()
	if replay.RunnerNode == node && replay.RunnerStartedAt == startedAt {
		// This process claimed the run and no longer executes it.
		return false
	}
	for _, instance := range instances {
		if instance.NodeName != replay.RunnerNode {
			continue
		}
		return instance.StartedAt == replay.RunnerStartedAt &&
			now-instance.LastSeenAt <= model.SystemInstanceStaleAfterSeconds
	}
	return false
}

func failInterruptedImageTask(ctx context.Context, task *model.Task) {
	reason := "任务执行中断（服务重启），已自动退款，请重新提交"
	task.Status = model.TaskStatusFailure
	task.Progress = "100%"
	task.FinishTime = time.Now().Unix()
	task.FailReason = reason
	clearImageTaskReplayRequest(task)
	if task.Action == "generateContent" || task.Platform == constant.TaskPlatformAsyncImage {
		SetGenerateContentRequestOmittedData(task, "interrupted")
	}
	won, err := task.UpdateWithStatus(model.TaskStatusInProgress)
	if err != nil || !won {
		return
	}
	logger.LogWarn(ctx, fmt.Sprintf("generate_image recovery: task %s failed after an interrupted run", task.TaskID))
	perfmetrics.RecordTaskResult(task, nil)
	if task.Quota != 0 {
		RefundTaskQuota(ctx, task, reason)
	}
}

func dispatchRecoveredImageTask(ctx context.Context, task *model.Task) {
	taskContext := context.WithValue(context.WithoutCancel(ctx), "gin_context", newAsyncGinContext(task))
	gopool.Go(func() {
		switch task.Platform {
		case constant.TaskPlatformAsyncImage:
			var body map[string]interface{}
			if replay := task.PrivateData.ImageReplay; replay != nil && len(replay.Request) > 0 {
				_ = common.Unmarshal(replay.Request, &body)
			}
			ProcessAsyncGeminiTask(taskContext, task, body)
		default:
			ProcessGenerateImageTask(taskContext, task)
		}
	})
}

// GenerateImageToAsyncRequest 把统一生图入参映射为既有的 AsyncImageRequest，
// 以复用现成的图片校验、Gemini 转换、提交日志逻辑。
func GenerateImageToAsyncRequest(req *dto.GenerateImageRequest) *dto.AsyncImageRequest {
	images := make([]string, 0, len(req.Images))
	for _, input := range req.Images {
		images = append(images, input.LegacyString())
	}
	return &dto.AsyncImageRequest{
		Model:                 req.Model,
		Prompt:                req.Prompt,
		N:                     req.N,
		Size:                  req.Size,
		Quality:               req.Quality,
		Background:            req.Background,
		Moderation:            req.Moderation,
		AspectRatio:           req.AspectRatio,
		OutputFormat:          req.OutputFormat,
		OutputCompression:     req.OutputCompression,
		PartialImages:         req.PartialImages,
		Complexity:            req.Complexity,
		FrameCount:            req.FrameCount,
		FrameDurationMs:       req.FrameDurationMs,
		Watermark:             req.Watermark,
		LayerDecomposition:    req.LayerDecomposition,
		Task:                  req.Task,
		ResponseModalities:    req.ResponseModalities,
		MediaResolution:       req.MediaResolution,
		ThinkingLevel:         req.ThinkingLevel,
		IncludeThoughts:       req.IncludeThoughts,
		Images:                images,
		Mask:                  req.Mask,
		Markup:                req.Markup,
		InputFidelity:         req.InputFidelity,
		DisablePromptEnhanced: req.DisablePromptEnhanced,
	}
}

// ApplyGenerateImageGoogleSearchTool enables Google Search grounding on a
// native Gemini request when the client asked for it.
func ApplyGenerateImageGoogleSearchTool(nativeReq map[string]interface{}, googleSearch *bool, searchTypes []string) {
	if nativeReq == nil || (len(searchTypes) == 0 && (googleSearch == nil || !*googleSearch)) {
		return
	}
	search := map[string]interface{}{}
	if len(searchTypes) > 0 {
		types := map[string]interface{}{}
		for _, searchType := range searchTypes {
			switch searchType {
			case "web_search":
				types["webSearch"] = map[string]interface{}{}
			case "image_search":
				types["imageSearch"] = map[string]interface{}{}
			}
		}
		search["searchTypes"] = types
	}
	nativeReq["tools"] = []interface{}{map[string]interface{}{"googleSearch": search}}
}

// rebuildGenerateImageGeminiRequest rebuilds the native Gemini request of a
// rerun from the replay request, with the executing channel's fileData
// capability, exactly as the submission prepared it.
func rebuildGenerateImageGeminiRequest(ctx context.Context, task *model.Task) (map[string]interface{}, error) {
	var req dto.GenerateImageRequest
	if err := common.Unmarshal(task.PrivateData.ImageReplay.Request, &req); err != nil {
		return nil, err
	}
	channel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil {
		return nil, fmt.Errorf("获取渠道信息失败: %v", err)
	}
	nativeReq, _, err := PrepareGenerateImageGeminiNative(ctx, GenerateImageToAsyncRequest(&req), req.Images,
		GeminiFileDataOptions{Enabled: channel.GetOtherSettings().GeminiFileDataEnabled})
	if err != nil {
		return nil, err
	}
	ApplyGenerateImageGoogleSearchTool(nativeReq, req.GoogleSearch, req.SearchTypes)
	if err := ValidateGeminiGenerateContentRequestSize(nativeReq); err != nil {
		return nil, err
	}
	return nativeReq, nil
}

// recordImageTaskOutcome samples an image task's call performance once, when
// this run moved it from an open status to success or failure.
func recordImageTaskOutcome(task *model.Task, startStatus model.TaskStatus) {
	if startStatus == model.TaskStatusSuccess || startStatus == model.TaskStatusFailure {
		return
	}
	if task.Status != model.TaskStatusSuccess && task.Status != model.TaskStatusFailure {
		return
	}
	perfmetrics.RecordTaskResult(task, nil)
}
