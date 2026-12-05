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
	relaychannel "github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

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
	// Production keeps the factory video plugins off; the factory hailuo
	// plugin spells the MiniMax models differently.
	jsplugin.DefaultRegistry.SetDisabledFactoryKeys([]string{"alibaba", "doubao", "google", "hailuo", "jimeng", "kling", "sora", "sunoapi", "vertex-ai", "vidu", "xai"})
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
	if requests := h.upstream.captured(); len(requests) > 0 {
		run.submit = requests[0]
	}
	if created.status != http.StatusOK {
		return run
	}
	require.NotEmpty(t, run.submit.Method, "the vendor received the submission")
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
	// A result served through the gateway's proxy names the task.
	run.task.PrivateData.ResultURL = strings.ReplaceAll(run.task.PrivateData.ResultURL, publicID, "TASK")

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
	require.NoError(t, common.Unmarshal([]byte(strings.ReplaceAll(string(body), publicID, "TASK")), &run.fetchBody))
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
	if legacy.submit.Body != "" || plugin.submit.Body != "" {
		assert.JSONEq(t, legacy.submit.Body, plugin.submit.Body, "vendor request")
	}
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

// tokenMartPrices are the prices deployed with the plugins: plugin prices by
// plugin model, and model expressions for Seedance models a ratio prices.
type tokenMartPrices struct {
	TaskPluginPricing map[string]map[string]string `json:"task_plugin_pricing"`
	ModelBillingExpr  map[string]string            `json:"model_billing_expr"`
}

func loadTokenMartPrices(t *testing.T) tokenMartPrices {
	t.Helper()
	raw, err := os.ReadFile("../deploy/task-plugins/tokenmart-prices.json")
	require.NoError(t, err)
	var prices tokenMartPrices
	require.NoError(t, common.Unmarshal(raw, &prices))
	return prices
}

func useTokenMartPrices(t *testing.T) {
	t.Helper()
	encoded, err := common.Marshal(loadTokenMartPrices(t).TaskPluginPricing)
	require.NoError(t, err)
	require.NoError(t, billing_setting.SetTaskPluginPricingFromJsonString(string(encoded)))
	t.Cleanup(func() { require.NoError(t, billing_setting.SetTaskPluginPricingFromJsonString("{}")) })
}

func useLegacyRatios(t *testing.T, ratios, prices string) {
	t.Helper()
	savedRatios, savedPrices, savedRate := ratio_setting.ModelRatio2JSONString(), ratio_setting.ModelPrice2JSONString(), operation_setting.USDExchangeRate
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatios))
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(savedPrices))
		operation_setting.USDExchangeRate = savedRate
	})
	if ratios != "" {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(ratios))
	}
	if prices != "" {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices))
	}
	// Production quotes these legacy provider prices in yuan at 1 yuan per unit.
	operation_setting.USDExchangeRate = 1
}

const miniMaxSubmitReply = `{"task":{"id":"mvt-9","status":"queued","model":"minimax-h3"}}`

// The tokenmart-minimax-h3 plugin with its own prices charges what the
// built-in adaptor's MiniMax price list charged.
func TestTokenMartMiniMaxPluginMatchesTheBuiltInAdaptor(t *testing.T) {
	harness := newTokenMartHarness(t)
	registerDeployedPlugin(t, constant.TokenMartMiniMaxH3Plugin)
	useTokenMartPrices(t)
	useLegacyRatios(t, `{"MiniMax-H3":1,"MiniMax-H3-MAX":1,"MiniMax-H3-Lite":1,"MiniMax-H3-Highspeed":1}`, "")
	mapping := `{"MiniMax-H3":"minimax-h3","MiniMax-H3-MAX":"minimax-h3-max","MiniMax-H3-Highspeed":"minimax-h3-highspeed","MiniMax-H3-Lite":"minimax-h3-lite"}`
	models := "MiniMax-H3,MiniMax-H3-MAX,MiniMax-H3-Highspeed,MiniMax-H3-Lite"
	completed := func(usage string) string {
		return `{"task":{"id":"mvt-9","status":"completed","model":"minimax-h3","duration_seconds":6,"resolution":"768P","outputs":["https://cdn.example/m.mp4"],"usage":` + usage + `}}`
	}
	images := func(n int) string {
		out := ""
		for i := 0; i < n; i++ {
			out += `,{"type":"image_url","image_url":{"url":"https://example.com/` + string(rune('a'+i)) + `.png"},"role":"reference_image"}`
		}
		return out
	}
	for _, tc := range []struct {
		name, body, poll string
	}{
		{"text to video", `{"model":"MiniMax-H3","content":[{"type":"text","text":"a cat"}],"duration":6,"resolution":"768P","ratio":"16:9"}`, completed(`{"output_seconds":6,"total_seconds":6}`)},
		{"reference video and seven images", `{"model":"MiniMax-H3","content":[{"type":"text","text":"a cat"},{"type":"video_url","video_url":{"url":"https://example.com/a.mp4"},"role":"reference_video"}` + images(7) + `],"duration":10,"resolution":"2K","ratio":"16:9"}`,
			`{"task":{"id":"mvt-9","status":"completed","model":"minimax-h3","duration_seconds":10,"metadata":{"resolution":"2K","usage":{"output_seconds":10,"total_seconds":17,"input_image_count":7}},"outputs":["https://cdn.example/m.mp4"]}}`},
		{"completion without usage", `{"model":"MiniMax-H3-Lite","content":[{"type":"text","text":"a cat"}` + images(6) + `],"duration":8,"resolution":"480P","ratio":"16:9"}`,
			`{"task":{"id":"mvt-9","status":"completed","model":"minimax-h3-lite","outputs":["https://cdn.example/m.mp4"]}}`},
		{"highspeed first frame", `{"model":"MiniMax-H3-Highspeed","content":[{"type":"text","text":"a cat"},{"type":"image_url","image_url":{"url":"https://example.com/a.png"},"role":"first_frame"}],"duration":5,"resolution":"768P"}`,
			`{"task":{"id":"mvt-9","status":"completed","model":"minimax-h3-highspeed","duration_seconds":5,"resolution":"768P","usage":{"output_seconds":5,"input_image_count":1},"outputs":["https://cdn.example/m.mp4"]}}`},
		{"max", `{"model":"MiniMax-H3-MAX","content":[{"type":"text","text":"a cat"}],"duration":15,"resolution":"480P","ratio":"9:16"}`,
			`{"task":{"id":"mvt-9","status":"completed","model":"minimax-h3-max","duration_seconds":15,"usage":{"output_seconds":15}}}`},
		{"error on a running task", `{"model":"MiniMax-H3","content":[{"type":"text","text":"a cat"}],"duration":6,"resolution":"768P","ratio":"16:9"}`,
			`{"task":{"id":"mvt-9","status":"processing","model":"minimax-h3","error":{"message":"content moderation"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, plugin := compareTokenMart(t, harness, models, mapping, constant.TokenMartMiniMaxH3Plugin, tokenMartCase{
				path: "/v1/video/generations", body: tc.body, submitReply: jsonReply(miniMaxSubmitReply), pollReply: tc.poll,
			})
			assert.Equal(t, constant.TaskPlatform(constant.TokenMartMiniMaxH3Plugin), plugin.task.Platform)
		})
	}
	t.Run("validation stays with the channel", func(t *testing.T) {
		legacy, _ := compareTokenMart(t, harness, models, mapping, constant.TokenMartMiniMaxH3Plugin, tokenMartCase{
			path: "/v1/video/generations", body: `{"model":"MiniMax-H3","content":[{"type":"text","text":"a cat"}],"duration":30,"resolution":"768P","ratio":"16:9"}`,
			submitReply: jsonReply(miniMaxSubmitReply),
		})
		assert.Equal(t, http.StatusBadRequest, legacy.createStatus)
	})
}

const grokSubmitReply = `{"task":{"id":"mvt-g","status":"queued","model":"grok-imagine-video-1.5"}}`
const grokCompleted = `{"task":{"id":"mvt-g","status":"completed","model":"grok-imagine-video-1.5","duration_seconds":8,"outputs":["https://cdn.example/g.mp4"]}}`

// The tokenmart-grok-video plugin with its own price charges what the
// built-in adaptor's per-call price and ratios charged.
func TestTokenMartGrokPluginMatchesTheBuiltInAdaptor(t *testing.T) {
	harness := newTokenMartHarness(t)
	registerDeployedPlugin(t, constant.TokenMartGrokVideoPlugin)
	useTokenMartPrices(t)
	useLegacyRatios(t, "", `{"grok-imagine-video-1.5":0.08}`)
	const name = "grok-imagine-video-1.5"
	for _, tc := range []struct{ name, path, body string }{
		{"text to video", "/v1/video/generations", `{"model":"grok-imagine-video-1.5","prompt":"a cat","duration":6,"resolution":"720p","aspect_ratio":"16:9"}`},
		{"default duration and resolution", "/v1/video/generations", `{"model":"grok-imagine-video-1.5","prompt":"a cat"}`},
		{"image to video 1080p", "/v1/video/generations", `{"model":"grok-imagine-video-1.5","prompt":"a cat","image":{"url":"https://example.com/a.png"},"duration":"10","resolution":"1080p"}`},
		{"reference images", "/grok/v1/videos/generations", `{"model":"grok-imagine-video-1.5","prompt":"a cat","reference_images":[{"url":"https://example.com/a.png"},{"url":"https://example.com/b.png"}],"seconds":5}`},
		{"edit", "/grok/v1/videos/edits", `{"model":"grok-imagine-video-1.5","prompt":"make it night","video":{"url":"https://example.com/a.mp4"}}`},
		{"extension", "/grok/v1/videos/extensions", `{"model":"grok-imagine-video-1.5","prompt":"continue","video":{"url":"https://example.com/a.mp4"}}`},
		{"extension with duration", "/grok/v1/videos/extensions", `{"model":"grok-imagine-video-1.5","prompt":"continue","video":{"url":"https://example.com/a.mp4"},"duration":4}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, plugin := compareTokenMart(t, harness, name, "", constant.TokenMartGrokVideoPlugin, tokenMartCase{
				path: tc.path, body: tc.body, submitReply: jsonReply(grokSubmitReply), pollReply: grokCompleted,
			})
			assert.Equal(t, constant.TaskPlatform(constant.TokenMartGrokVideoPlugin), plugin.task.Platform)
			assert.Positive(t, plugin.charged)
		})
	}
}

// Seedance models still priced by a token ratio get plugin prices that
// settle at the same amount: the ratio's yuan price per million tokens times
// the built-in adaptor's resolution and reference-video ratios.
func TestTokenMartSeedancePluginPricesMatchTheLegacyRatios(t *testing.T) {
	harness := newTokenMartHarness(t)
	registerDeployedPlugin(t, constant.TokenMartSeedancePlugin)
	useLegacyRatios(t, `{"dreamina-seedance-2-0":23,"dreamina-seedance-2-0-fast":18.5,"dreamina-seedance-2-0-mini":11.5,"dreamina-seedance-2-5":35}`, "")
	for _, tc := range []struct{ model, upstream, resolution, video string }{
		{"dreamina-seedance-2-0", "dreamina-seedance-2-0-260128-max", "720p", ""},
		{"dreamina-seedance-2-0", "dreamina-seedance-2-0-260128-max", "1080p", "video"},
		{"dreamina-seedance-2-0", "dreamina-seedance-2-0-260128-max", "4k", ""},
		{"dreamina-seedance-2-0-fast", "dreamina-seedance-2-0-fast-260128-max", "480p", "video"},
		{"dreamina-seedance-2-0-mini", "dreamina-seedance-2-0-mini-260615-max", "720p", ""},
		{"dreamina-seedance-2-0-mini", "dreamina-seedance-2-0-mini-260615-max", "720p", "video"},
		{"dreamina-seedance-2-5", "dreamina-seedance-2-5-260628-max", "1080p", ""},
		{"dreamina-seedance-2-5", "dreamina-seedance-2-5-260628-max", "720p", "video"},
	} {
		t.Run(tc.model+" "+tc.resolution+" "+tc.video, func(t *testing.T) {
			content := `[{"type":"text","text":"a cat"}`
			if tc.video != "" {
				content += `,{"type":"video_url","video_url":{"url":"https://example.com/a.mp4"},"role":"reference_video"}`
			}
			content += `]`
			mapping := `{"` + tc.model + `":"` + tc.upstream + `"}`
			run := tokenMartCase{
				path:        "/v1/video/generations",
				body:        `{"model":"` + tc.model + `","content":` + content + `,"duration":5,"resolution":"` + tc.resolution + `"}`,
				submitReply: jsonReply(`{"task":{"id":"mvt-1","status":"queued","model":"` + tc.upstream + `"}}`),
				pollReply:   `{"task":{"id":"mvt-1","status":"succeeded","model":"` + tc.upstream + `","outputs":["https://cdn.example/v.mp4"],"metadata":{"resolution":"` + tc.resolution + `","usage":{"completion_tokens":250000,"total_tokens":250000}}}}`,
			}
			legacy := runTokenMart(t, harness, tokenMartChannel(harness, tc.model, mapping, ""), run)
			// The plugin is priced by the model expression deployed with it.
			setModelExpressions(t, map[string]string{tc.model: loadTokenMartPrices(t).ModelBillingExpr[tc.model]})
			plugin := runTokenMart(t, harness, tokenMartChannel(harness, tc.model, mapping, constant.TokenMartSeedancePlugin), run)
			require.Equal(t, constant.TaskPlatform(constant.TokenMartSeedancePlugin), plugin.task.Platform)
			// The ratio reservation is a placeholder; the plugin reserves the
			// estimated tokens instead. Settlement must agree.
			plugin.reserved = legacy.reserved
			// The legacy ratio multiplies floats and truncates: 250000 tokens at
			// 26/46 of 46 yuan gives 3249999 instead of 3250000 quota.
			assert.InDelta(t, legacy.task.Quota, plugin.task.Quota, 1, "settled quota")
			assert.InDelta(t, legacy.charged, plugin.charged, 1, "charged quota")
			plugin.task.Quota, plugin.charged = legacy.task.Quota, legacy.charged
			assertSameTokenMartRun(t, legacy, plugin)
		})
	}
}

// The task log's artifact viewer lists what a plugin's listArtifacts names
// and proxies what its buildContentRequest points at. The ServiceInference
// plugins expose the stored poll response's video, fetched without the
// channel key, and nothing before the task succeeds.
func TestTokenMartPluginsExposeTheVideoArtifact(t *testing.T) {
	harness := newTokenMartHarness(t)
	useTokenMartPrices(t)
	useLegacyRatios(t, `{"MiniMax-H3":1}`, `{"grok-imagine-video-1.5":0.08}`)
	setModelExpressions(t, map[string]string{
		"doubao-seedance-2-0-mini": `tier("standard", u("tokens") * 23 / 1000000)`,
	})
	signedSeedance := "https://ark.example/v.mp4?X-Tos-Expires=86400&X-Tos-Signature=abc"
	for _, tc := range []struct {
		plugin, models, mapping, body, submit, poll, video string
	}{
		{constant.TokenMartSeedancePlugin, "doubao-seedance-2-0-mini", `{"doubao-seedance-2-0-mini":"doubao-seedance-2-0-mini-260615-max"}`,
			`{"model":"doubao-seedance-2-0-mini","content":[{"type":"text","text":"a cat"}],"duration":5}`, seedanceSubmitReply,
			seedancePollReply("succeeded", `,"outputs":["`+signedSeedance+`"],"metadata":{"content":{"video_url":"`+signedSeedance+`"},"usage":{"completion_tokens":303300}}`), signedSeedance},
		{constant.TokenMartMiniMaxH3Plugin, "MiniMax-H3", `{"MiniMax-H3":"minimax-h3"}`,
			`{"model":"MiniMax-H3","content":[{"type":"text","text":"a cat"}],"duration":6,"resolution":"768P","ratio":"16:9"}`, miniMaxSubmitReply,
			`{"task":{"id":"mvt-9","status":"completed","model":"minimax-h3","metadata":{"content":{"url":"https://cdn.example/m.mp4"}},"usage":{"output_seconds":6}}}`, "https://cdn.example/m.mp4"},
		{constant.TokenMartGrokVideoPlugin, "grok-imagine-video-1.5", "",
			`{"model":"grok-imagine-video-1.5","prompt":"a cat","duration":6}`, grokSubmitReply, grokCompleted, "https://cdn.example/g.mp4"},
	} {
		t.Run(tc.plugin, func(t *testing.T) {
			registerDeployedPlugin(t, tc.plugin)
			channel := tokenMartChannel(harness, tc.models, tc.mapping, tc.plugin)
			run := runTokenMart(t, harness, channel, tokenMartCase{
				path: "/v1/video/generations", body: tc.body, submitReply: jsonReply(tc.submit), pollReply: tc.poll,
			})
			require.Equal(t, model.TaskStatus(model.TaskStatusSuccess), run.task.Status)
			adaptor := relay.GetTaskAdaptor(run.task.Platform)
			require.NotNil(t, adaptor)
			provider, ok := adaptor.(interface {
				ListArtifacts(*model.Task) ([]relaychannel.TaskArtifact, error)
				BuildContentRequest(context.Context, *model.Task, string, relaychannel.TaskArtifactClientRequest) (*relaychannel.TaskContentRequest, error)
			})
			require.True(t, ok)

			artifacts, err := provider.ListArtifacts(&run.task)
			require.NoError(t, err)
			assert.Equal(t, []relaychannel.TaskArtifact{{Key: "video", Type: "video", MimeType: "video/mp4"}}, artifacts)

			adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
				ChannelType: channel.Type, ChannelId: channel.Id, ChannelBaseUrl: channel.GetBaseURL(), ApiKey: channel.Key,
			}})
			content, err := provider.BuildContentRequest(context.Background(), &run.task, "video", relaychannel.TaskArtifactClientRequest{Method: http.MethodGet})
			require.NoError(t, err)
			assert.Equal(t, &relaychannel.TaskContentRequest{URL: tc.video, Method: http.MethodGet, Credentialless: true}, content)
			_, err = provider.BuildContentRequest(context.Background(), &run.task, "image-1", relaychannel.TaskArtifactClientRequest{Method: http.MethodGet})
			assert.Error(t, err)

			running := run.task
			running.Status = model.TaskStatusInProgress
			artifacts, err = provider.ListArtifacts(&running)
			require.NoError(t, err)
			assert.Empty(t, artifacts)
		})
	}
}
