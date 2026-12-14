package router

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// seedAudioPrice is the production expression: the official RMB price per
// minute of each billing scene, per second.
const seedAudioPrice = `u("task") == "t2a" ? tier("t2a", u("seconds") * 0.0166667) : u("task") == "reference" ? tier("reference", u("seconds") * 0.0166667) : u("task") == "reference_video" ? tier("reference_video", u("seconds") * 0.1) : u("task") == "dubbing" ? tier("dubbing", u("seconds") * 0.0666667) : tier("separate", u("seconds") * 0.0058333)`

// Seed Audio 1.5 is served at ModelArk's synchronous audio path by the
// uploaded tokenmart-seed-audio plugin on a Task Plugin channel. A client
// gets Ark's reply in one request, is charged the scene's price for the
// billed duration the upstream reports, and receives Ark's own error
// envelope without being charged when the upstream refuses the request.
func TestSeedAudioPluginServesTheArkAudioContract(t *testing.T) {
	harness := newRelayHarnessWith(t, func(engine *gin.Engine) {
		SetTaskRouter(engine)
		require.NoError(t, jsplugin.DefaultRegistry.SetGenerationPreparer(newPluginGenerationBuilder(engine.Routes(), nil, productionPluginRouteHandlers).prepare))
		engine.NoRoute(defaultPluginDispatcher.dispatch)
	})
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.SetGenerationPreparer(nil)) })

	source, err := os.ReadFile("../deploy/task-plugins/tokenmart-seed-audio/plugin.js")
	require.NoError(t, err)
	registerRelayPlugin(t, string(source))
	require.Empty(t, jsplugin.DefaultRegistry.RoutingErrors())
	const modelName = "dola-seed-audio-1-5-261128"
	setModelExpressions(t, map[string]string{modelName: seedAudioPrice})

	savedRatios, savedUsable := ratio_setting.GroupRatio2JSONString(), setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(savedRatios))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(savedUsable))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"seed-audio-og":1}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"default","seed-audio-og":"Seed Audio"}`))
	require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", harness.tokenID).Update("group", "seed-audio-og").Error)
	channel := harness.pluginChannel(constant.SeedAudioPlugin, "sk-tokenmart")
	channel.Models = modelName
	channel.Group = "seed-audio-og"
	harness.install(t, channel)

	const audioURL = "https://ark-acg.tos.example/out.mp3?X-Tos-Expires=86400"
	replies := map[string]string{
		"t2a":      `{"id":"0217a","model":"` + modelName + `","content":{"audios":[{"url":"` + audioURL + `"}],"subtitles":[{"format":"srt","url":"https://ark-acg.tos.example/out.srt"}]},"output_format":"mp3","created":1797089765,"usage":{"duration_ms":3080,"final_duration_ms":2870}}`,
		"separate": `{"id":"0217b","model":"` + modelName + `","content":{"audios":[{"url":"https://ark-acg.tos.example/v.mp3","description":"人声","type":"speaker"},{"url":"https://ark-acg.tos.example/b.mp3","description":"背景音","type":"sfx"}]},"output_format":"mp3","created":1797089801,"usage":{"duration_ms":5760,"final_duration_ms":5760}}`,
		"dubbing":  `{"error":{"message":"is required in dubbing scene","type":"invalid_request_error","code":"ERR_PROVIDER_005","param":"dubbing_config","upstream_code":"MissingParameter"},"request_id":"01a26ae6"}`,
	}
	harness.upstream.respond = func(w http.ResponseWriter, _ int, request capturedRequest) {
		w.Header().Set("Content-Type", "application/json")
		if request.Method != http.MethodPost || request.URL != "/api/v3/contents/generations" {
			http.NotFound(w, nil)
			return
		}
		switch {
		case strings.Contains(request.Body, "dubbing_video"):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, replies["dubbing"])
		case strings.Contains(request.Body, "separate_audio"):
			_, _ = io.WriteString(w, replies["separate"])
		default:
			_, _ = io.WriteString(w, replies["t2a"])
		}
	}
	send := func(body string) (int, string) {
		request, err := http.NewRequest(http.MethodPost, harness.gateway.URL+"/api/v3/contents/generations", strings.NewReader(body))
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer "+relayTestToken)
		request.Header.Set("Content-Type", "application/json")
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
	charge := func(perSecond, seconds float64) float64 { return perSecond * seconds * common.QuotaPerUnit }

	t.Run("a malformed body is refused before billing", func(t *testing.T) {
		before := quota()
		for _, body := range []string{
			`{"model":"` + modelName + `"}`,
			`{"model":"` + modelName + `","content":[{"type":"audio_url","audio_url":{"url":"https://example.com/a.wav"},"role":"speaker"}]}`,
		} {
			status, reply := send(body)
			assert.Equal(t, http.StatusBadRequest, status, reply)
			assert.Contains(t, reply, `"code":"InvalidParameter"`)
		}
		assert.Empty(t, harness.upstream.captured(), "nothing reached the provider")
		assert.Equal(t, before, quota(), "nothing was charged")
	})

	t.Run("text to audio settles on the billed duration", func(t *testing.T) {
		before := quota()
		body := `{"model":"` + modelName + `","content":[{"type":"text","text":"你好"}],"output_format":"mp3","include":["subtitles.srt"]}`
		status, reply := send(body)
		require.Equal(t, http.StatusOK, status, reply)
		id := gjson.Get(reply, "id").String()
		assert.True(t, strings.HasPrefix(id, "task_"), reply)
		assert.Equal(t, audioURL, gjson.Get(reply, "content.audios.0.url").String())
		assert.Equal(t, "srt", gjson.Get(reply, "content.subtitles.0.format").String())
		assert.EqualValues(t, 3080, gjson.Get(reply, "usage.duration_ms").Int())
		sent := harness.upstream.captured()
		require.NotEmpty(t, sent)
		assert.Equal(t, "Bearer sk-tokenmart", sent[len(sent)-1].Header.Get("Authorization"))
		assert.JSONEq(t, body, sent[len(sent)-1].Body)
		// 3.08 s at ¥1 per minute.
		assert.InDelta(t, charge(0.0166667, 3.08), before-quota(), 1)

		var task model.Task
		require.NoError(t, model.DB.Where("task_id = ?", id).First(&task).Error)
		assert.Equal(t, constant.TaskPlatform(constant.SeedAudioPlugin), task.Platform)
		assert.Equal(t, model.TaskStatus(model.TaskStatusSuccess), task.Status)
		assert.Equal(t, before-quota(), task.Quota)

		// The stored reply keeps the task's files downloadable after the
		// request: the task log and GET /v1/tasks/:id/artifacts list them.
		assert.False(t, task.PrivateData.ResultDiscarded)
		assert.Equal(t, audioURL, gjson.GetBytes(task.Data, "content.audios.0.url").String())
		request, err := http.NewRequest(http.MethodGet, harness.gateway.URL+"/v1/tasks/"+id+"/artifacts", nil)
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer "+relayTestToken)
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		listed, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode, string(listed))
		artifacts := gjson.GetBytes(listed, "artifacts").Array()
		require.Len(t, artifacts, 2, string(listed))
		assert.Equal(t, "audio-0", artifacts[0].Get("key").String())
		assert.Equal(t, "audio", artifacts[0].Get("type").String())
		assert.Equal(t, "audio/mpeg", artifacts[0].Get("mime_type").String())
		assert.Equal(t, "subtitle-0", artifacts[1].Get("key").String())
		assert.Equal(t, "application/x-subrip", artifacts[1].Get("mime_type").String())
		assert.Contains(t, artifacts[0].Get("content_url").String(), "/v1/tasks/"+id+"/artifacts/audio-0/content?access=")
	})

	t.Run("a reference video makes the request the video scene", func(t *testing.T) {
		for _, scene := range []struct {
			content   string
			perSecond float64
		}{
			{`{"type":"text","text":"配音"},{"type":"video_url","video_url":{"url":"https://example.com/a.mp4"},"role":"reference_video"},{"type":"audio_url","audio_url":{"url":"https://example.com/a.wav"},"role":"reference_audio"}`, 0.1},
			{`{"type":"text","text":"@Audio 1 说话"},{"type":"audio_url","audio_url":{"url":"https://example.com/a.wav"},"role":"reference_audio"}`, 0.0166667},
			{`{"type":"text","text":"图中场景的声音"},{"type":"image_url","image_url":{"url":"https://example.com/a.png"},"role":"reference_image"}`, 0.0166667},
		} {
			before := quota()
			status, reply := send(`{"model":"` + modelName + `","content":[` + scene.content + `]}`)
			require.Equal(t, http.StatusOK, status, reply)
			assert.InDelta(t, charge(scene.perSecond, 3.08), before-quota(), 1, scene.content)
		}
	})

	t.Run("track separation bills every returned track", func(t *testing.T) {
		before := quota()
		status, reply := send(`{"model":"` + modelName + `","content":[{"type":"text","text":"分离人声"},{"type":"audio_url","audio_url":{"url":"https://example.com/a.mp3"},"role":"separate_audio"}]}`)
		require.Equal(t, http.StatusOK, status, reply)
		assert.Equal(t, "speaker", gjson.Get(reply, "content.audios.0.type").String())
		assert.Equal(t, "sfx", gjson.Get(reply, "content.audios.1.type").String())
		// Two tracks of 2.88 s at ¥0.35 per minute.
		assert.InDelta(t, charge(0.0058333, 5.76), before-quota(), 1)
	})

	t.Run("an upstream refusal keeps Ark's error and charges nothing", func(t *testing.T) {
		before := quota()
		status, reply := send(`{"model":"` + modelName + `","content":[{"type":"video_url","video_url":{"url":"https://example.com/a.mp4"},"role":"dubbing_video"}]}`)
		require.Equal(t, http.StatusBadRequest, status, reply)
		assert.JSONEq(t, `{"error":{"code":"MissingParameter","message":"is required in dubbing scene","param":"dubbing_config"}}`, reply)
		assert.Equal(t, before, quota())
	})
}
