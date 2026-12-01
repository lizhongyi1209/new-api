package service

import (
	"context"
	"testing"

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
