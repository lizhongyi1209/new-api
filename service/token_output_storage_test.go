package service

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A video submitted with a passthrough token keeps the upstream URL even on a
// channel that stores outputs in R2: the choice frozen on the task wins.
func TestVideoOutputFollowsTheTokenChoiceFrozenOnTheTask(t *testing.T) {
	channel := &model.Channel{Id: 81, OtherSettings: `{"image_output_strategy":"r2"}`}
	task := &model.Task{TaskID: "task_video_passthrough"}
	task.PrivateData.OutputStorage = "passthrough"
	result := &relaycommon.TaskInfo{Status: model.TaskStatusSuccess, Url: "https://upstream.example/video.mp4"}

	require.NoError(t, ApplyVideoOutputStrategy(context.Background(), channel, task, result))
	assert.Equal(t, "https://upstream.example/video.mp4", result.Url)
}

// A Kling Image 4.0 task stored with an R2 token must still complete: the video
// cache cannot store a PNG, and failing here left the task polling until its
// 30-minute timeout.
func TestKlingImageTaskSkipsTheVideoOutputCache(t *testing.T) {
	channel := &model.Channel{Id: 574, OtherSettings: `{"image_output_strategy":"r2"}`}
	for _, action := range []string{constant.TaskActionKlingImage40, constant.TaskActionKlingLongImage40} {
		task := &model.Task{TaskID: "task_kling_image", Action: action}
		task.PrivateData.OutputStorage = "r2"
		result := &relaycommon.TaskInfo{Status: model.TaskStatusSuccess, Url: "https://cdn.example/image.png"}

		require.NoError(t, ApplyVideoOutputStrategy(context.Background(), channel, task, result), action)
		assert.Equal(t, "https://cdn.example/image.png", result.Url, action)
	}
}
