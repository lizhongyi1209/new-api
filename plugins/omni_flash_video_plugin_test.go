package plugins_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/pkg/videoexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadOmniFlashPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := os.ReadFile("../deploy/task-plugins/omni-flash-video/plugin.js")
	require.NoError(t, err)
	plugin, err := jsplugin.CompilePlugin(string(source), jsplugin.Options{Key: constant.OmniFlashVideoPlugin})
	require.NoError(t, err)
	return plugin
}

// The plugin replaces the built-in OpenAI video adaptor for the omni_flash
// models, so its usage facts must equal the native meter's: the saved model
// prices read them unchanged.
func TestOmniFlashPluginMatchesTheNativeMeter(t *testing.T) {
	plugin := loadOmniFlashPlugin(t)
	expression := `u("operation") == "generate" && u("resolution") == "720p" ? tier("generate·720p", 1 + u("seconds") * 0) : u("operation") == "edit" && u("resolution") == "4k" ? tier("edit·4k", 2 + u("seconds") * 0) : tier("other", 1.5 + u("seconds") * 0)`
	for _, model := range plugin.Meta.Models {
		native := videoexpr.ForModel(constant.ChannelTypeOpenAI, model)
		require.Equal(t, videoexpr.OmniFlash, native.Meter, model)
		schema, _ := plugin.Meta.UsageForModel(model)
		require.NoError(t, billing_setting.SmokeTestTaskExpr(expression, schema), model)
		require.True(t, billing_setting.TaskExprCompatible(expression, schema), model)
	}

	meta := videoexpr.ForModel(constant.ChannelTypeOpenAI, "omni_flash_10s")
	for _, tc := range []struct {
		name, body, action string
	}{
		{"defaults", `{"model":"omni_flash_10s","prompt":"a cat"}`, "text_to_video"},
		{"seconds string and 1080p", `{"model":"omni_flash_10s","prompt":"a cat","seconds":"8","resolution":"1080P"}`, "text_to_video"},
		{"duration", `{"model":"omni_flash_10s","prompt":"a cat","duration":10}`, "image_to_video"},
		{"edit by video url", `{"model":"omni_flash_10s","prompt":"a cat","video_url":"https://example.com/a.mp4","resolution":"4k"}`, "text_to_video"},
		{"edit by source video", `{"model":"omni_flash_10s","prompt":"a cat","source_video_url":"https://example.com/a.mp4"}`, "text_to_video"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req relaycommon.TaskSubmitReq
			require.NoError(t, common.UnmarshalJsonStr(tc.body, &req))
			var resolution struct {
				Resolution string `json:"resolution"`
			}
			require.NoError(t, common.UnmarshalJsonStr(tc.body, &resolution))
			req.Resolution = resolution.Resolution
			want, err := videoexpr.Estimate(meta, req, tc.action)
			require.NoError(t, err)

			var body map[string]any
			require.NoError(t, json.Unmarshal([]byte(tc.body), &body))
			got, err := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{"requestBody": body, "action": tc.action})
			require.NoError(t, err)
			assertSameFacts(t, want, got)
		})
	}

	for _, tc := range []struct{ name, body string }{
		{"duration and resolution", `{"status":"completed","duration":8,"metadata":{"resolution":"1080p"}}`},
		{"video duration", `{"status":"completed","video":{"duration":6.5}}`},
		{"no usage keeps the request facts", `{"status":"completed","output_url":"https://example.com/v.mp4"}`},
	} {
		t.Run("complete/"+tc.name, func(t *testing.T) {
			want, err := videoexpr.Complete(videoexpr.OmniFlash, map[string]any{"operation": "generate"}, []byte(tc.body), nil)
			require.NoError(t, err)
			var body map[string]any
			require.NoError(t, json.Unmarshal([]byte(tc.body), &body))
			got, err := plugin.Engine.Call(t.Context(), "extractUsageOnComplete", map[string]any{}, map[string]any{}, body)
			require.NoError(t, err)
			assertSameFacts(t, want, got)
		})
	}
}

func assertSameFacts(t *testing.T, want map[string]any, got any) {
	t.Helper()
	encodedWant, err := common.Marshal(want)
	require.NoError(t, err)
	encodedGot, err := common.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, string(encodedWant), string(encodedGot))
}

func TestOmniFlashPluginParsesProviderStatus(t *testing.T) {
	plugin := loadOmniFlashPlugin(t)
	for _, tc := range []struct{ body, want string }{
		{`{"status":"queued"}`, `{"status":"QUEUED"}`},
		{`{"status":"in_progress","progress":40}`, `{"status":"IN_PROGRESS","progress":"40%"}`},
		{`{"status":"completed","output_url":"x","url":"https://cdn.example/v.mp4","video_url":"https://cdn.example/v.mp4"}`, `{"status":"SUCCESS","url":"https://cdn.example/v.mp4"}`},
		{`{"status":"failed","error":{"message":"bad prompt"}}`, `{"status":"FAILURE","reason":"bad prompt"}`},
		{`{"status":"weird"}`, `{"status":"UNKNOWN","reason":"unrecognized status: weird"}`},
	} {
		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(tc.body), &body))
		got, err := plugin.Engine.Call(t.Context(), "parseTaskResult", map[string]any{"taskId": "vid_1"}, body)
		require.NoError(t, err)
		encoded, err := common.Marshal(got)
		require.NoError(t, err)
		assert.JSONEq(t, tc.want, string(encoded), tc.body)
	}
}
