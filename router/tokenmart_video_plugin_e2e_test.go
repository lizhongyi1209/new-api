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
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokenMartRun is what a client and the gateway's books see of one task.
type tokenMartRun struct {
	createStatus int
	createBody   map[string]any
	reserved     int
	submit       capturedRequest
	polls        []string
	task         model.Task
	fetchBody    map[string]any
	charged      int
}

type tokenMartCase struct {
	path, body  string
	submitReply func(w http.ResponseWriter)
	pollReply   string
}

func newTokenMartHarness(t *testing.T) *relayHarness {
	harness := newRelayHarnessWith(t, SetVideoRouter)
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
	return harness
}

func setModelExpressions(t *testing.T, expressions map[string]string) {
	t.Helper()
	settings := config.GlobalConfig.Get("billing_setting")
	saved, err := config.ConfigToMap(settings)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, config.UpdateConfigFromMap(settings, saved)) })
	modes := map[string]string{}
	for name := range expressions {
		modes[name] = "tiered_expr"
	}
	rawModes, err := common.Marshal(modes)
	require.NoError(t, err)
	rawExpressions, err := common.Marshal(expressions)
	require.NoError(t, err)
	require.NoError(t, config.UpdateConfigFromMap(settings, map[string]string{"billing_mode": string(rawModes), "billing_expr": string(rawExpressions)}))
}

func tokenMartChannel(h *relayHarness, models, mapping, pluginKey string) *model.Channel {
	channel := h.newChannel(constant.ChannelTypeServiceInferenceVideo, "sk-tokenmart")
	channel.Models = models
	if mapping != "" {
		channel.ModelMapping = &mapping
	}
	if pluginKey != "" {
		channel.SetSetting(dto.ChannelSettings{TaskPluginKey: pluginKey})
	}
	return channel
}

func tokenMartQuota(t *testing.T, h *relayHarness) int {
	var token model.Token
	require.NoError(t, model.DB.First(&token, h.tokenID).Error)
	return token.RemainQuota
}

// runTokenMart submits one task, polls it once and reads it back.
func runTokenMart(t *testing.T, h *relayHarness, channel *model.Channel, tc tokenMartCase) tokenMartRun {
	t.Helper()
	h.upstream.reset()
	var polls []string
	h.upstream.respond = func(w http.ResponseWriter, _ int, request capturedRequest) {
		w.Header().Set("Content-Type", "application/json")
		if request.Method == http.MethodPost {
			tc.submitReply(w)
			return
		}
		polls = append(polls, request.Method+" "+request.URL)
		_, _ = io.WriteString(w, tc.pollReply)
	}
	h.install(t, channel)
	before := tokenMartQuota(t, h)
	created := h.post(t, tc.path, tc.body)
	run := tokenMartRun{createStatus: created.status, reserved: created.quota}
	require.NoError(t, common.UnmarshalJsonStr(created.body, &run.createBody), created.body)
	requests := h.upstream.captured()
	require.NotEmpty(t, requests)
	run.submit = requests[0]
	if created.status != http.StatusOK {
		return run
	}
	publicID, _ := run.createBody["id"].(string)
	if publicID == "" {
		publicID, _ = run.createBody["request_id"].(string)
	}
	require.NotEmpty(t, publicID, created.body)
	var task model.Task
	require.NoError(t, model.DB.Where("task_id = ?", publicID).First(&task).Error)
	if task.PrivateData.Execution != nil && task.PrivateData.Execution.TaskPlugin != nil {
		require.NoError(t, service.UpdateTaskPluginTasks(context.Background(), task.Platform, []*model.Task{&task}))
	} else {
		upstreamID := task.GetUpstreamTaskID()
		service.DispatchPlatformUpdate(context.Background(), task.Platform, map[int][]string{task.ChannelId: {upstreamID}}, map[string]*model.Task{upstreamID: &task})
	}
	h.waitIdle(t)
	run.polls = polls
	require.NoError(t, model.DB.Where("task_id = ?", publicID).First(&run.task).Error)
	run.charged = before - tokenMartQuota(t, h)

	fetchPath := "/v1/video/generations/" + publicID
	if strings.HasPrefix(tc.path, "/grok/") {
		fetchPath = "/grok/v1/videos/" + publicID
	}
	request, err := http.NewRequest(http.MethodGet, h.gateway.URL+fetchPath, nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+relayTestToken)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode, string(body))
	require.NoError(t, common.Unmarshal(body, &run.fetchBody))
	return run
}

// assertSameTokenMartRun compares what the client and the books see, apart
// from the generated task ID and clock readings.
func assertSameTokenMartRun(t *testing.T, legacy, plugin tokenMartRun) {
	t.Helper()
	volatile := func(body map[string]any) map[string]any {
		out := map[string]any{}
		for key, value := range body {
			switch key {
			case "id", "task_id", "request_id", "created_at", "completed_at":
				continue
			}
			out[key] = value
		}
		return out
	}
	assert.Equal(t, legacy.createStatus, plugin.createStatus)
	assert.Equal(t, volatile(legacy.createBody), volatile(plugin.createBody), "create response")
	assert.Equal(t, legacy.reserved, plugin.reserved, "reserved quota")
	assert.Equal(t, legacy.submit.Method, plugin.submit.Method)
	assert.Equal(t, legacy.submit.URL, plugin.submit.URL)
	assert.JSONEq(t, legacy.submit.Body, plugin.submit.Body, "vendor request")
	assert.Equal(t, legacy.submit.Header.Get("Authorization"), plugin.submit.Header.Get("Authorization"))
	if legacy.createStatus != http.StatusOK {
		return
	}
	assert.Equal(t, legacy.polls, plugin.polls, "poll requests")
	assert.Equal(t, legacy.task.Status, plugin.task.Status)
	assert.Equal(t, legacy.task.Progress, plugin.task.Progress)
	assert.Equal(t, legacy.task.FailReason, plugin.task.FailReason)
	assert.Equal(t, legacy.task.PrivateData.ResultURL, plugin.task.PrivateData.ResultURL)
	assert.Equal(t, legacy.task.Quota, plugin.task.Quota, "settled quota")
	assert.Equal(t, legacy.charged, plugin.charged, "charged quota")
	assert.JSONEq(t, string(legacy.task.Data), string(plugin.task.Data), "stored provider response")
	assert.Equal(t, volatile(legacy.fetchBody), volatile(plugin.fetchBody), "query response")
}

func compareTokenMart(t *testing.T, h *relayHarness, models, mapping, pluginKey string, tc tokenMartCase) (tokenMartRun, tokenMartRun) {
	t.Helper()
	legacy := runTokenMart(t, h, tokenMartChannel(h, models, mapping, ""), tc)
	plugin := runTokenMart(t, h, tokenMartChannel(h, models, mapping, pluginKey), tc)
	assertSameTokenMartRun(t, legacy, plugin)
	return legacy, plugin
}

func registerDeployedPlugin(t *testing.T, key string) {
	t.Helper()
	source, err := os.ReadFile("../deploy/task-plugins/" + key + "/plugin.js")
	require.NoError(t, err)
	registerRelayPlugin(t, string(source))
}

func jsonReply(body string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) { _, _ = io.WriteString(w, body) }
}

func errorReply(status int, body string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("x-request-id", "req-upstream-1")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

const seedanceSubmitReply = `{"task":{"id":"mvt-1","status":"queued","model":"doubao-seedance-2-0-mini-260615-max","created_at":"2026-11-30T05:08:48.083Z"}}`

func seedancePollReply(status, extra string) string {
	return `{"task":{"id":"mvt-1","status":"` + status + `","model":"doubao-seedance-2-0-mini-260615-max","duration_seconds":14,"error":null` + extra + `}}`
}

// The tokenmart-seedance plugin takes over the ServiceInference adaptor's
// submit, poll and usage for Seedance MAX. Through the public routes the
// client, the vendor and the books must not tell the two apart.
func TestTokenMartSeedancePluginMatchesTheBuiltInAdaptor(t *testing.T) {
	harness := newTokenMartHarness(t)
	registerDeployedPlugin(t, constant.TokenMartSeedancePlugin)
	setModelExpressions(t, map[string]string{
		"doubao-seedance-2-0-mini": `u("video_input") == "video" ? tier("reference_video", u("tokens") * 14 / 1000000) : tier("standard", u("tokens") * 23 / 1000000)`,
		"doubao-seedance-2-0":      `u("resolution") == "1080p" ? (u("video_input") == "video" ? tier("1080p_reference_video", u("tokens") * 31 / 1000000) : tier("1080p_standard", u("tokens") * 51 / 1000000)) : (u("video_input") == "video" ? tier("reference_video", u("tokens") * 28 / 1000000) : tier("standard", u("tokens") * 46 / 1000000))`,
	})
	mini := `{"doubao-seedance-2-0-mini":"doubao-seedance-2-0-mini-260615-max"}`
	standard := `{"doubao-seedance-2-0":"doubao-seedance-2-0-260128-max"}`
	completed := seedancePollReply("succeeded", `,"outputs":["https://cdn.example/v.mp4"],"metadata":{"resolution":"720p","usage":{"completion_tokens":303300,"total_tokens":303300}}`)

	t.Run("text to video", func(t *testing.T) {
		legacy, plugin := compareTokenMart(t, harness, "doubao-seedance-2-0-mini", mini, constant.TokenMartSeedancePlugin, tokenMartCase{
			path:        "/v1/video/generations",
			body:        `{"model":"doubao-seedance-2-0-mini","content":[{"type":"text","text":"a cat"}],"duration":5,"resolution":"720p","aspect_ratio":"16:9"}`,
			submitReply: jsonReply(seedanceSubmitReply),
			pollReply:   completed,
		})
		assert.Equal(t, constant.TaskPlatform("60"), legacy.task.Platform)
		assert.Equal(t, constant.TaskPlatform(constant.TokenMartSeedancePlugin), plugin.task.Platform)
		assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), plugin.task.Status)
		assert.Equal(t, int(303300*23/1000000.0*common.QuotaPerUnit), plugin.task.Quota)
	})
	t.Run("reference video, automatic duration, 1080p", func(t *testing.T) {
		compareTokenMart(t, harness, "doubao-seedance-2-0", standard, constant.TokenMartSeedancePlugin, tokenMartCase{
			path:        "/v1/video/generations",
			body:        `{"model":"doubao-seedance-2-0","content":[{"type":"text","text":"a cat"},{"type":"image_url","image_url":{"url":"https://example.com/a.png"},"role":"reference_image"},{"type":"video_url","video_url":{"url":"https://example.com/a.mp4"},"role":"reference_video"}],"duration":-1,"resolution":"1080P","ratio":"9:16","generate_audio":true,"seed":7}`,
			submitReply: jsonReply(seedanceSubmitReply),
			pollReply:   seedancePollReply("succeeded", `,"outputs":["https://cdn.example/v.mp4"],"metadata":{"resolution":"1080p","usage":{"completion_tokens":812000}}`),
		})
	})
	t.Run("preparing", func(t *testing.T) {
		compareTokenMart(t, harness, "doubao-seedance-2-0-mini", mini, constant.TokenMartSeedancePlugin, tokenMartCase{
			path:        "/v1/video/generations",
			body:        `{"model":"doubao-seedance-2-0-mini","content":[{"type":"text","text":"a cat"}],"duration":5}`,
			submitReply: jsonReply(`{"task":{"id":"mvt-1","status":"preparing","prep":{"stage":"assets","done":1,"total":2}}}`),
			pollReply:   seedancePollReply("preparing", `,"prep":{"stage":"assets","done":2,"total":2}`),
		})
	})
	t.Run("provider failure", func(t *testing.T) {
		_, plugin := compareTokenMart(t, harness, "doubao-seedance-2-0-mini", mini, constant.TokenMartSeedancePlugin, tokenMartCase{
			path:        "/v1/video/generations",
			body:        `{"model":"doubao-seedance-2-0-mini","content":[{"type":"text","text":"a cat"}],"duration":5}`,
			submitReply: jsonReply(seedanceSubmitReply),
			pollReply:   `{"task":{"id":"mvt-1","status":"failed","error":{"code":"InputImageSensitiveContentDetected","message":"The request failed because the input image may contain sensitive information."},"outputs":[]}}`,
		})
		assert.Equal(t, model.TaskStatus(model.TaskStatusFailure), plugin.task.Status)
		assert.Zero(t, plugin.charged, "a failed task is refunded")
	})
	t.Run("provider failure without a message", func(t *testing.T) {
		compareTokenMart(t, harness, "doubao-seedance-2-0-mini", mini, constant.TokenMartSeedancePlugin, tokenMartCase{
			path:        "/v1/video/generations",
			body:        `{"model":"doubao-seedance-2-0-mini","content":[{"type":"text","text":"a cat"}],"duration":5}`,
			submitReply: jsonReply(seedanceSubmitReply),
			pollReply:   `{"task":{"id":"mvt-1","status":"failed","error":{"code":"X<1>","detail":{"b":1,"a":"&"}}}}`,
		})
	})
	t.Run("completion without usage keeps the reservation", func(t *testing.T) {
		compareTokenMart(t, harness, "doubao-seedance-2-0-mini", mini, constant.TokenMartSeedancePlugin, tokenMartCase{
			path:        "/v1/video/generations",
			body:        `{"model":"doubao-seedance-2-0-mini","content":[{"type":"text","text":"a cat"}],"duration":8}`,
			submitReply: jsonReply(seedanceSubmitReply),
			pollReply:   seedancePollReply("succeeded", `,"outputs":["https://cdn.example/v.mp4"]`),
		})
	})
	t.Run("upstream rejects the request", func(t *testing.T) {
		legacy, _ := compareTokenMart(t, harness, "doubao-seedance-2-0-mini", mini, constant.TokenMartSeedancePlugin, tokenMartCase{
			path:        "/v1/video/generations",
			body:        `{"model":"doubao-seedance-2-0-mini","content":[{"type":"text","text":"a cat"}],"duration":5}`,
			submitReply: errorReply(http.StatusBadGateway, `{"error":{"code":"InvalidParameter","message":"the parameter duration specified in the request is not valid for model doubao-seedance-2-0-mini","param":"duration","type":"BadRequest"}}`),
		})
		assert.NotEqual(t, http.StatusOK, legacy.createStatus)
	})
	t.Run("model unavailable upstream", func(t *testing.T) {
		compareTokenMart(t, harness, "doubao-seedance-2-0-mini", mini, constant.TokenMartSeedancePlugin, tokenMartCase{
			path:        "/v1/video/generations",
			body:        `{"model":"doubao-seedance-2-0-mini","content":[{"type":"text","text":"a cat"}],"duration":5}`,
			submitReply: errorReply(http.StatusServiceUnavailable, `{"error":{"message":"model doubao-seedance-2-0-mini-260615-max is not available"},"request_id":"r-9"}`),
		})
	})
}
