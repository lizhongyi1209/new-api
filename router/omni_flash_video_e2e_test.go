package router

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The omni-flash-video plugin replaces the built-in OpenAI video adaptor for
// the omni_flash models. Through the public /v1/videos routes it must submit,
// settle and answer exactly as that adaptor did.
func TestOmniFlashPluginKeepsTheVideoContract(t *testing.T) {
	harness := newRelayHarness(t)
	source, err := os.ReadFile("../deploy/task-plugins/omni-flash-video/plugin.js")
	require.NoError(t, err)
	registerRelayPlugin(t, string(source))

	settings := config.GlobalConfig.Get("billing_setting")
	saved, err := config.ConfigToMap(settings)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, config.UpdateConfigFromMap(settings, saved)) })
	expression := `u("operation") == "generate" && u("resolution") == "1080p" ? tier("generate·1080p", 2 + u("seconds") * 0) : tier("other", 1 + u("seconds") * 0)`
	raw, err := common.Marshal(map[string]string{"omni_flash_10s": expression})
	require.NoError(t, err)
	require.NoError(t, config.UpdateConfigFromMap(settings, map[string]string{"billing_mode": `{"omni_flash_10s":"tiered_expr"}`, "billing_expr": string(raw)}))

	harness.upstream.respond = func(w http.ResponseWriter, _ int, request capturedRequest) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case request.Method == http.MethodPost && request.URL == "/v1/videos":
			assert.Contains(t, request.Body, `"model":"omni_flash_10s"`)
			_, _ = io.WriteString(w, `{"id":"vid_upstream_1","object":"video","model":"omni_flash_10s","status":"queued","progress":0,"created_at":1795685833}`)
		case request.Method == http.MethodGet && request.URL == "/v1/videos/vid_upstream_1":
			_, _ = io.WriteString(w, `{"id":"vid_upstream_1","object":"video","model":"omni_flash_10s","status":"completed","progress":100,"created_at":1795685833,"completed_at":1795685867,"duration":8,"metadata":{"resolution":"1080p","url":"https://cdn.example/v.mp4","video_url":"https://cdn.example/v.mp4"},"output_url":"https://cdn.example/v.mp4","url":"https://cdn.example/v.mp4","video_url":"https://cdn.example/v.mp4"}`)
		default:
			http.NotFound(w, nil)
		}
	}
	channel := harness.newChannel(constant.ChannelTypeOpenAI, "sk-omni")
	channel.Models = "omni_flash_10s"
	harness.install(t, channel)

	submitted := harness.post(t, "/v1/videos", `{"model":"omni_flash_10s","prompt":"a cat","seconds":"8","resolution":"1080p"}`)
	require.Equal(t, http.StatusOK, submitted.status, submitted.body)
	var created map[string]any
	require.NoError(t, common.UnmarshalJsonStr(submitted.body, &created))
	publicID, _ := created["id"].(string)
	require.True(t, strings.HasPrefix(publicID, "task_"), submitted.body)
	assert.Equal(t, publicID, created["task_id"], "the create response keeps task_id")
	assert.Equal(t, "queued", created["status"])
	assert.NotContains(t, submitted.body, "vid_upstream_1")
	price := int(2 * common.QuotaPerUnit)
	assert.Equal(t, price, submitted.quota, "reserved at the request's facts")

	var task model.Task
	require.NoError(t, model.DB.Where("task_id = ?", publicID).First(&task).Error)
	assert.Equal(t, constant.TaskPlatform(constant.OmniFlashVideoPlugin), task.Platform)
	assert.Equal(t, "vid_upstream_1", task.PrivateData.UpstreamTaskID)

	// The OpenAI channel is not a task-plugin channel: polling must still run
	// the task with the plugin version that accepted it.
	previousAdaptor := service.GetPersistedVideoAdaptorFunc
	service.GetPersistedVideoAdaptorFunc = func(platform constant.TaskPlatform, version string) (service.TaskPollingAdaptor, error) {
		return relay.GetPersistedOfficialVideoAdaptor(platform, version)
	}
	t.Cleanup(func() { service.GetPersistedVideoAdaptorFunc = previousAdaptor })
	require.NotNil(t, task.PrivateData.Execution)
	require.NotNil(t, task.PrivateData.Execution.TaskPlugin)
	require.NoError(t, service.UpdateTaskPluginTasks(context.Background(), task.Platform, []*model.Task{&task}))
	harness.waitIdle(t)
	require.NoError(t, model.DB.Where("task_id = ?", publicID).First(&task).Error)
	assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
	assert.Equal(t, price, task.Quota, "settled at the delivered facts")

	request, err := http.NewRequest(http.MethodGet, harness.gateway.URL+"/v1/videos/"+publicID, nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+relayTestToken)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode, string(body))
	var video map[string]any
	require.NoError(t, common.Unmarshal(body, &video))
	assert.Equal(t, publicID, video["id"])
	assert.Equal(t, publicID, video["task_id"])
	assert.Equal(t, "video", video["object"])
	assert.Equal(t, "omni_flash_10s", video["model"])
	assert.Equal(t, "completed", video["status"])
	assert.EqualValues(t, 100, video["progress"])
	assert.Equal(t, "https://cdn.example/v.mp4", video["video_url"])
	assert.Equal(t, "https://cdn.example/v.mp4", video["output_url"])
	assert.NotZero(t, video["completed_at"])
	assert.NotContains(t, string(body), "vid_upstream_1")
}
