package model

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The task log category filter splits every task into exactly one of image,
// video or audio, and the list and its total agree for each category.
func TestTaskCategoryFilterPartitionsTasks(t *testing.T) {
	truncateTables(t)
	tasks := []struct {
		taskID   string
		platform string
		action   string
	}{
		{"gen-image", constant.TaskPlatformGenerateImage, "generateContent"},
		{"async-image", constant.TaskPlatformAsyncImage, "generateContent"},
		{"kling-image", "kling-official-video", constant.TaskActionKlingImage40},
		{"kling-long-image", "50", constant.TaskActionKlingLongImage40},
		{"seed-audio", constant.SeedAudioPlugin, "t2a"},
		{"suno", string(constant.TaskPlatformSuno), "MUSIC"},
		{"kling-video", "50", constant.TaskActionOmniVideo},
		{"kling-i2v", "kling-official-video", constant.TaskActionKling40Image},
		{"seedance", "tokenmart-seedance", constant.TaskActionGenerate},
	}
	for i, task := range tasks {
		insertTask(t, &Task{TaskID: task.taskID, Platform: constant.TaskPlatform(task.platform), Action: task.action, UserId: 7, SubmitTime: int64(100 + i)})
	}

	want := map[string][]string{
		"":                {"seedance", "kling-i2v", "kling-video", "suno", "seed-audio", "kling-long-image", "kling-image", "async-image", "gen-image"},
		TaskCategoryImage: {"kling-long-image", "kling-image", "async-image", "gen-image"},
		TaskCategoryAudio: {"suno", "seed-audio"},
		TaskCategoryVideo: {"seedance", "kling-i2v", "kling-video"},
		"unknown":         {},
	}
	for category, expected := range want {
		params := SyncTaskQueryParams{Category: category}
		for _, scope := range []struct {
			name  string
			list  []*Task
			total int64
		}{
			{"admin", TaskGetAllTasks(0, 50, params), TaskCountAllTasks(params)},
			{"user", TaskGetAllUserTask(7, 0, 50, params), TaskCountAllUserTask(7, params)},
		} {
			got := make([]string, 0, len(scope.list))
			for _, task := range scope.list {
				got = append(got, task.TaskID)
			}
			assert.Equal(t, expected, got, "%s list for category %q", scope.name, category)
			require.EqualValues(t, len(expected), scope.total, "%s total for category %q", scope.name, category)
		}
	}
}
