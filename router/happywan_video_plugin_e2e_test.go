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
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// HappyWan is served at Alibaba Model Studio's own DashScope paths by the
// uploaded happywan-video plugin on a Task Plugin channel. A client sees the
// provider's envelopes and video links, invalid requests are refused before
// billing, and the task is charged at the delivered seconds times the group
// ratio.
func TestHappyWanPluginServesTheDashScopeContract(t *testing.T) {
	harness := newRelayHarnessWith(t, func(engine *gin.Engine) {
		require.NoError(t, jsplugin.DefaultRegistry.SetGenerationPreparer(newPluginGenerationBuilder(engine.Routes(), nil, productionPluginRouteHandlers).prepare))
		engine.NoRoute(defaultPluginDispatcher.dispatch)
	})
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.SetGenerationPreparer(nil)) })
	// Production keeps the factory alibaba plugin, which declares the same
	// paths, switched off.
	jsplugin.DefaultRegistry.SetDisabledFactoryKeys([]string{"alibaba"})
	t.Cleanup(func() { jsplugin.DefaultRegistry.SetDisabledFactoryKeys(nil) })
	previousAdaptor, previousPersisted := service.GetTaskAdaptorFunc, service.GetPersistedVideoAdaptorFunc
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor {
		if adaptor := relay.GetTaskAdaptor(platform); adaptor != nil {
			return adaptor
		}
		return nil
	}
	service.GetPersistedVideoAdaptorFunc = func(platform constant.TaskPlatform, version string) (service.TaskPollingAdaptor, error) {
		return relay.GetPersistedOfficialVideoAdaptor(platform, version)
	}
	t.Cleanup(func() {
		service.GetTaskAdaptorFunc, service.GetPersistedVideoAdaptorFunc = previousAdaptor, previousPersisted
	})

	source, err := os.ReadFile("../deploy/task-plugins/happywan-video/plugin.js")
	require.NoError(t, err)
	registerRelayPlugin(t, string(source))
	require.Empty(t, jsplugin.DefaultRegistry.RoutingErrors())
	setModelExpressions(t, map[string]string{
		"happywan": `u("resolution") == "480P" ? tier("480P", u("input_seconds") * 0.3 + u("output_seconds") * 0.3) : u("resolution") == "720P" ? tier("720P", u("input_seconds") * 0.6 + u("output_seconds") * 0.6) : tier("1080P", u("input_seconds") * 1.2 + u("output_seconds") * 1.2)`,
	})

	savedRatios, savedUsable := ratio_setting.GroupRatio2JSONString(), setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(savedRatios))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(savedUsable))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"happywan-og":0.8}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"default","happywan-og":"HappyWan"}`))
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", harness.tokenID).Update("group", "happywan-og").Error)
	channel := harness.pluginChannel("happywan-video", "sk-tokenmart")
	channel.Models = "happywan,happywan-prime"
	channel.Group = "happywan-og"
	harness.install(t, channel)

	const videoURL = "https://dashscope.oss-accelerate.aliyuncs.com/clip.mp4?Expires=1&Signature=s"
	const frameURL = "https://dashscope.oss-accelerate.aliyuncs.com/last.jpg?Expires=1&Signature=s"
	harness.upstream.respond = func(w http.ResponseWriter, _ int, request capturedRequest) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case request.Method == http.MethodPost && request.URL == "/api/v1/services/aigc/video-generation/video-synthesis":
			_, _ = io.WriteString(w, `{"output":{"task_status":"PENDING","task_id":"up-1"},"request_id":"req-submit"}`)
		case request.Method == http.MethodGet && request.URL == "/api/v1/tasks/up-1":
			_, _ = io.WriteString(w, `{"request_id":"req-poll","output":{"task_id":"up-1","task_status":"SUCCEEDED","output_format":"mp4","video_url":"`+videoURL+`","last_frame_url":"`+frameURL+`"},"usage":{"video_count":1,"duration":3,"input_video_duration":0,"output_video_duration":3,"fps":24,"SR":480,"ratio":"16:9"}}`)
		default:
			http.NotFound(w, nil)
		}
	}
	send := func(method, path, body string, headers map[string]string) (int, string) {
		request, err := http.NewRequest(method, harness.gateway.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer "+relayTestToken)
		for name, value := range headers {
			request.Header.Set(name, value)
		}
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		received, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		harness.waitIdle(t)
		return response.StatusCode, string(received)
	}
	quota := func() int {
		var token model.Token
		require.NoError(t, model.DB.First(&token, harness.tokenID).Error)
		return token.RemainQuota
	}
	submitHeaders := map[string]string{"Content-Type": "application/json", "X-DashScope-Async": "enable"}
	const submitPath = "/api/v1/services/aigc/video-generation/video-synthesis"

	t.Run("invalid parameters are refused before billing", func(t *testing.T) {
		before := quota()
		for _, body := range []string{
			`{"model":"happywan","input":{"prompt":"a cat"},"parameters":{"resolution":"480P","duration":46}}`,
			`{"model":"happywan","input":{"prompt":"a cat"},"parameters":{"resolution":"4K","duration":2}}`,
			`{"model":"happywan","input":{"prompt":"a cat","media":[{"type":"first_frame","url":"https://example.com/a.png"},{"type":"reference_image","url":"https://example.com/a.png"}]}}`,
		} {
			status, reply := send(http.MethodPost, submitPath, body, submitHeaders)
			assert.Equal(t, http.StatusBadRequest, status, reply)
			assert.Contains(t, reply, `"code":"InvalidParameter"`)
		}
		assert.Empty(t, harness.upstream.captured(), "nothing reached the provider")
		assert.Equal(t, before, quota(), "nothing was charged")
	})

	before := quota()
	status, reply := send(http.MethodPost, submitPath, `{"model":"happywan","input":{"prompt":"a cat"},"parameters":{"resolution":"480P","ratio":"16:9","duration":3,"return_last_frame":true}}`, submitHeaders)
	require.Equal(t, http.StatusOK, status, reply)
	var created map[string]any
	require.NoError(t, common.UnmarshalJsonStr(reply, &created))
	output, _ := created["output"].(map[string]any)
	publicID, _ := output["task_id"].(string)
	require.True(t, strings.HasPrefix(publicID, "task_"), reply)
	assert.Equal(t, "PENDING", output["task_status"])
	assert.NotContains(t, reply, "up-1")
	// 3 seconds at 480P: 3 × 0.3 × the 0.8 group ratio.
	price := int(3 * 0.3 * 0.8 * common.QuotaPerUnit)
	assert.Equal(t, price, before-quota(), "reserved at the requested seconds and the group ratio")
	submitted := harness.upstream.captured()[0]
	assert.Equal(t, "enable", submitted.Header.Get("X-DashScope-Async"))
	assert.Equal(t, "Bearer sk-tokenmart", submitted.Header.Get("Authorization"))
	assert.JSONEq(t, `{"model":"happywan","input":{"prompt":"a cat"},"parameters":{"reference_task_type":"auto","resolution":"480P","ratio":"16:9","duration":3,"return_last_frame":true}}`, submitted.Body)

	var task model.Task
	require.NoError(t, model.DB.Where("task_id = ?", publicID).First(&task).Error)
	assert.Equal(t, constant.TaskPlatform(constant.HappyWanVideoPlugin), task.Platform)
	require.NoError(t, service.UpdateTaskPluginTasks(context.Background(), task.Platform, []*model.Task{&task}))
	harness.waitIdle(t)
	require.NoError(t, model.DB.Where("task_id = ?", publicID).First(&task).Error)
	assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
	assert.Equal(t, price, task.Quota, "settled at the delivered seconds")
	assert.Equal(t, price, before-quota())

	// The query answers with the provider's latest task reply and its links.
	status, reply = send(http.MethodGet, "/api/v1/tasks/"+publicID, "", nil)
	require.Equal(t, http.StatusOK, status, reply)
	var fetched map[string]any
	require.NoError(t, common.UnmarshalJsonStr(reply, &fetched))
	output, _ = fetched["output"].(map[string]any)
	assert.Equal(t, publicID, output["task_id"])
	assert.Equal(t, "SUCCEEDED", output["task_status"])
	assert.Equal(t, videoURL, output["video_url"])
	assert.Equal(t, frameURL, output["last_frame_url"])
	usage, _ := fetched["usage"].(map[string]any)
	assert.EqualValues(t, 3, usage["output_video_duration"])
	assert.EqualValues(t, 480, usage["SR"])
	assert.NotContains(t, reply, "up-1")

	status, reply = send(http.MethodGet, "/api/v1/tasks/task_missing", "", nil)
	require.Equal(t, http.StatusOK, status, reply)
	assert.Contains(t, reply, `"task_status":"UNKNOWN"`)
}
