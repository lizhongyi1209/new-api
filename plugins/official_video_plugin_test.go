package plugins_test

import (
	"encoding/json"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
)

func TestOfficialVideoPluginsExposePricesAndNormalizeProviderUsage(t *testing.T) {
	var prices map[string]struct {
		Key        string `json:"plugin_key"`
		Expression string `json:"billing_expr"`
	}
	raw, err := os.ReadFile("../deploy/task-plugins/official-video-prices.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &prices))
	require.Len(t, prices, 13)
	plugins := map[string]*jsplugin.LoadedPlugin{}
	for model, price := range prices {
		plugin := plugins[price.Key]
		if plugin == nil {
			source, err := os.ReadFile("../deploy/task-plugins/" + price.Key + "/plugin.js")
			require.NoError(t, err)
			plugin, err = jsplugin.CompilePlugin(string(source), jsplugin.Options{Key: price.Key})
			require.NoError(t, err)
			plugins[price.Key] = plugin
		}
		require.Contains(t, plugin.Meta.Models, model)
		schema, _ := plugin.Meta.UsageForModel(model)
		require.NoError(t, billing_setting.SmokeTestTaskExpr(price.Expression, schema))
	}
	tests := []struct{ name, model, state, body, want string }{
		// Credit models are priced from the rate card and the delivered length;
		// the deduction an upstream reports never sets the customer charge.
		{"upstream deductions are ignored", "kling-3.0", `{"creditRate":0.8}`, `{"data":[{"id":"t","outputs":[{"type":"video","duration":"5.041"}],"billing":[{"charge_type":"unit","amount":"1.5"},{"charge_type":"cash","amount":"1.8","list_price":"2.1","currency":"CNY"}]}]}`, `{"units":4,"units_source":"reported"}`},
		{"requested seconds when the length is missing", "kling-v3", `{"creditRate":0.6,"requestedSeconds":5}`, `{"data":{"final_unit_deduction":"0"}}`, `{"units":3,"units_source":"reported"}`},
		{"unknown rate retains reservation", "kling-3.0", "{}", `{"data":[{"id":"t","outputs":[{"type":"video","duration":"5.041"}]}]}`, "null"},
		{"official input and output durations", "kling-4.0", `{"video_input":"video"}`, `{"data":[{"id":"t","usage":{"input_duration":3,"output_duration":5},"outputs":[{"type":"video","duration":"5.041"}]}]}`, `{"video_input":"video","billed_seconds":10,"hdr_seconds":0}`},
		{"HDR output seconds", "kling-4.0", `{"hdr_seconds":5}`, `{"data":[{"id":"t","usage":{"output_duration":5}}]}`, `{"video_input":"none","billed_seconds":5,"hdr_seconds":5}`},
		{"unknown reference duration retains price", "kling-4.0-flash", `{"video_input":"video"}`, `{"data":[{"id":"t","usage":{"output_duration":5}}]}`, "null"},
		{"missing wan reference duration", "wan3.0-video", `{"reference":true}`, `{"usage":{"output_video_duration":5,"SR":720}}`, "null"},
		{"wan prime actual resolution and duration", "wan3.0-video-prime", `{"reference":true}`, `{"usage":{"output_video_duration":5,"input_video_duration":3,"SR":1080}}`, `{"billed_seconds":8,"resolution":"1080P"}`},
		{"happywan output without reference video", "happywan", "{}", `{"usage":{"output_video_duration":2,"input_video_duration":0,"SR":480}}`, `{"output_seconds":2,"input_seconds":0,"resolution":"480P"}`},
		{"happywan prime fractional edit durations", "happywan-prime", "{}", `{"usage":{"output_video_duration":4.8,"input_video_duration":5,"SR":720}}`, `{"output_seconds":4.8,"input_seconds":5,"resolution":"720P"}`},
		{"happywan missing output duration retains reservation", "happywan", "{}", `{"usage":{"SR":480}}`, "null"},
		{"seed audio settles on the billed duration", "dola-seed-audio-1-5-261128", "{}", `{"usage":{"duration_ms":3080,"final_duration_ms":2870}}`, `{"seconds":3.08}`},
		{"seed audio without usage retains reservation", "dola-seed-audio-1-5-261128", "{}", `{"content":{"audios":[]}}`, "null"},
	}
	for _, v := range tests {
		t.Run(v.name, func(t *testing.T) {
			var state, body map[string]any
			require.NoError(t, json.Unmarshal([]byte(v.state), &state))
			require.NoError(t, json.Unmarshal([]byte(v.body), &body))
			ctx := map[string]any{"taskId": "t", "model": v.model, "state": state}
			facts, err := plugins[prices[v.model].Key].Engine.Call(t.Context(), "extractUsageOnComplete", ctx, map[string]any{}, body)
			require.NoError(t, err)
			encoded, err := json.Marshal(facts)
			require.NoError(t, err)
			require.JSONEq(t, v.want, string(encoded))
		})
	}
}
