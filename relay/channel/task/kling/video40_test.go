package kling

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKling40RequestValidation(t *testing.T) {
	require.NoError(t, validateVideo40Prompt(strings.Repeat("a", 26000)))
	require.ErrorContains(t, validateVideo40Prompt(strings.Repeat("中", 11001)), "character limit")

	tests := []struct {
		name    string
		body    string
		action  string
		wantErr string
	}{
		{"text valid", `{"prompt":"A lake at dawn","settings":{"duration":30,"resolution":"1080p","aspect_ratio":"21:9"}}`, "text", ""},
		{"text 4:3 ratio", `{"prompt":"A lake at dawn","settings":{"aspect_ratio":"4:3"}}`, "text", ""},
		{"Flash text 3:4 ratio", `{"prompt":"A lake at dawn","settings":{"aspect_ratio":"3:4"}}`, "flash-text", ""},
		{"omni 3:4 ratio", `{"contents":[{"type":"prompt","text":"dawn"}],"settings":{"aspect_ratio":"3:4"}}`, "omni", ""},
		{"unknown ratio", `{"prompt":"A lake at dawn","settings":{"aspect_ratio":"5:4"}}`, "text", "invalid settings.aspect_ratio"},
		{"text adaptive ratio", `{"prompt":"A lake at dawn","settings":{"aspect_ratio":"adaptive"}}`, "text", "settings.aspect_ratio adaptive requires omni-video"},
		{"text duration overflow", `{"prompt":"A lake at dawn","settings":{"duration":31}}`, "text", "settings.duration must be between 3 and 30 seconds"},
		{"image multiple keyframes", `{"contents":[{"type":"first_frame","url":"https://example.com/first.png"},{"type":"middle_frame","url":"https://example.com/middle.png","id":"middle"},{"type":"last_frame","url":"https://example.com/last.png"}]}`, "image", ""},
		{"image requires image", `{"contents":[{"type":"prompt","text":"A lake at dawn"}]}`, "image", "image-to-video requires at least one image"},
		{"image rejects video", `{"contents":[{"type":"feature_video","url":"https://example.com/a.mp4"}]}`, "image", "feature_video requires omni-video"},
		{"omni accepts voice and video", `{"contents":[{"type":"prompt","text":"Use @voice"},{"type":"feature_video","url":"https://example.com/a.mp4"},{"type":"voice","voice_id":"123","id":"voice"}],"settings":{"aspect_ratio":"adaptive"}}`, "omni", ""},
		{"omni duplicate ids", `{"contents":[{"type":"first_frame","url":"https://example.com/a.png","id":"same"},{"type":"voice","voice_id":"123","id":"same"}]}`, "omni", "duplicate content id \"same\""},
		{"omni requires ids for multiple references", `{"contents":[{"type":"refer_image","url":"https://example.com/a.png"},{"type":"refer_image","url":"https://example.com/b.png"}]}`, "omni", "id is required for multiple refer_image inputs"},
		{"omni rejects sixth video", `{"contents":[{"type":"feature_video","url":"1"},{"type":"feature_video","url":"2"},{"type":"feature_video","url":"3"},{"type":"feature_video","url":"4"},{"type":"feature_video","url":"5"},{"type":"feature_video","url":"6"}]}`, "omni", "contents exceeds Kling 4.0 material limits"},
		{"reject legacy audio setting", `{"prompt":"A lake at dawn","settings":{"audio":"native"}}`, "text", "unsupported settings field \"audio\""},
		{"omni native audio", `{"contents":[{"type":"prompt","text":"A lake"}],"settings":{"audio":"native"}}`, "omni", ""},
		{"omni original audio", `{"contents":[{"type":"feature_video","url":"https://example.com/a.mp4"}],"settings":{"audio":"original"}}`, "omni", ""},
		{"omni original audio rejects voice", `{"contents":[{"type":"feature_video","url":"https://example.com/a.mp4"},{"type":"voice","voice_id":"1","id":"v"}],"settings":{"audio":"original"}}`, "omni", "settings.audio original cannot be combined with voice"},
		{"omni original audio requires video", `{"contents":[{"type":"prompt","text":"A lake"}],"settings":{"audio":"original"}}`, "omni", "settings.audio original requires base_video or feature_video"},
		{"omni rejects unknown audio", `{"contents":[{"type":"prompt","text":"A lake"}],"settings":{"audio":"off"}}`, "omni", "settings.audio must be native or original"},
		{"4k text HDR", `{"prompt":"dawn","settings":{"resolution":"4k","dynamic_range":"hdr"}}`, "text", ""},
		{"1080p HDR image", `{"contents":[{"type":"first_frame","url":"https://example.com/f"}],"settings":{"resolution":"1080p","dynamic_range":"hdr"}}`, "image", ""},
		{"4k SDR omni", `{"contents":[{"type":"prompt","text":"dawn"}],"settings":{"resolution":"4k","dynamic_range":"sdr"}}`, "omni", ""},
		{"720p HDR rejected", `{"prompt":"dawn","settings":{"resolution":"720p","dynamic_range":"hdr"}}`, "text", "HDR requires 1080p or 4k resolution"},
		{"unknown dynamic range", `{"prompt":"dawn","settings":{"dynamic_range":"dolby"}}`, "text", "settings.dynamic_range must be sdr or hdr"},
		{"Flash rejects dynamic range", `{"prompt":"dawn","settings":{"dynamic_range":"hdr"}}`, "flash-text", "settings.dynamic_range is not supported by Kling 4.0 Flash"},
		{"Flash rejects 4k", `{"prompt":"dawn","settings":{"resolution":"4k"}}`, "flash-text", "settings.resolution must be 720p"},
		{"flash duration", `{"prompt":"A lake at dawn","settings":{"duration":20,"resolution":"720p"}}`, "flash-text", ""},
		{"flash rejects 1080p", `{"prompt":"A lake at dawn","settings":{"resolution":"1080p"}}`, "flash-text", "settings.resolution must be 720p"},
		{"flash rejects 21 seconds", `{"prompt":"A lake at dawn","settings":{"duration":21}}`, "flash-text", "settings.duration must be between 3 and 20 seconds"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var metadata map[string]any
			require.NoError(t, common.Unmarshal([]byte(test.body), &metadata))
			action := test.action
			profile := video40ProfileForModel("kling-4.0")
			if action == "flash-text" {
				action = "text"
				profile = video40ProfileForModel("kling-4.0-flash")
			}
			err := validateVideo40Shape(metadata, action)
			if err == nil {
				if action == "text" {
					var req video40TextRequest
					require.NoError(t, common.Unmarshal([]byte(test.body), &req))
					err = validateVideo40Prompt(req.Prompt)
					if err == nil {
						err = validateVideo40Settings(req.Settings, "text", profile)
					}
				} else {
					var req video40ContentsRequest
					require.NoError(t, common.Unmarshal([]byte(test.body), &req))
					err = validateVideo40Contents(req, action == "image", profile)
				}
			}
			if test.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, test.wantErr)
			}
		})
	}
}

func TestKling40PreservesExplicitFalseAndOfficialPath(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/kling/omni-video/kling-4.0", nil)
	c.Set("task_request", relaycommon.TaskSubmitReq{Metadata: map[string]any{
		"contents": []any{map[string]any{"type": "voice", "voice_id": "123", "id": "v"}},
		"settings": map[string]any{"duration": 30, "aspect_ratio": "adaptive", "audio": "original"},
		"options":  map[string]any{"external_task_id": "", "watermark_info": map[string]any{"enabled": false}},
	}})
	info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{Action: constant.TaskActionKling40Omni}, ChannelMeta: &relaycommon.ChannelMeta{}}
	adaptor := &TaskAdaptor{}
	requestURL, err := adaptor.BuildRequestURL(info)
	require.NoError(t, err)
	assert.Equal(t, "/omni-video/kling-4.0", requestURL)

	reader, err := adaptor.BuildRequestBody(c, info)
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, common.Unmarshal(data, &body))
	assert.NotContains(t, body, "model")
	assert.Equal(t, "", body["options"].(map[string]any)["external_task_id"])
	assert.Equal(t, false, body["options"].(map[string]any)["watermark_info"].(map[string]any)["enabled"])
	assert.Equal(t, "123", body["contents"].([]any)[0].(map[string]any)["voice_id"])
	assert.Equal(t, "original", body["settings"].(map[string]any)["audio"])

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/tasks", r.URL.Path)
		assert.Equal(t, "upstream-1", r.URL.Query().Get("task_ids"))
		_, _ = io.WriteString(w, `{"code":0,"data":[{"id":"upstream-1","status":"succeeded","outputs":[{"type":"video","url":"https://example.com/result.mp4"}],"usage":{"input_duration":"8.03"},"billing":[{"charge_type":"unit","amount":"1.5"}]}]}`)
	}))
	defer server.Close()
	resp, err := adaptor.FetchTask(server.URL, "direct-token", map[string]any{"task_id": "upstream-1", "action": constant.TaskActionKling40Omni}, "")
	require.NoError(t, err)
	defer resp.Body.Close()
	response, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	taskInfo, err := adaptor.ParseTaskResult(response)
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/result.mp4", taskInfo.Url)
	assert.InDelta(t, 1.5, taskInfo.ActualCost, 0.0001)
	assert.False(t, strings.Contains(string(response), "direct-token"))
}

func TestKling40UsesDistinctOfficialSubmissionPaths(t *testing.T) {
	for _, test := range []struct {
		action string
		path   string
	}{
		{constant.TaskActionKling40Text, "/text-to-video/kling-4.0"},
		{constant.TaskActionKling40Image, "/image-to-video/kling-4.0"},
		{constant.TaskActionKling40Omni, "/omni-video/kling-4.0"},
	} {
		info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{Action: test.action}, ChannelMeta: &relaycommon.ChannelMeta{}}
		path, err := (&TaskAdaptor{}).BuildRequestURL(info)
		require.NoError(t, err)
		assert.Equal(t, test.path, path)
	}
	info := &relaycommon.RelayInfo{OriginModelName: "kling-4.0-flash", TaskRelayInfo: &relaycommon.TaskRelayInfo{Action: constant.TaskActionKling40Text}, ChannelMeta: &relaycommon.ChannelMeta{}}
	path, err := (&TaskAdaptor{}).BuildRequestURL(info)
	require.NoError(t, err)
	assert.Equal(t, "/text-to-video/kling-4.0-flash", path)
}

func TestKling40CreateResponseUsesOfficialEnvelope(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("kling_external_task_id", "ext-1")
	info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public"}}
	body := Kling40CreateResponse(c, info, []byte(`{"code":0,"message":"","request_id":"req-1","data":{"id":"upstream","status":"submitted","create_time":11,"update_time":12}}`))
	assert.Equal(t, 0, body["code"])
	assert.Equal(t, "req-1", body["request_id"])
	data := body["data"].(map[string]any)
	assert.Equal(t, "task_public", data["id"])
	assert.Equal(t, "submitted", data["status"])
	assert.Equal(t, "ext-1", data["external_id"])
	assert.Equal(t, int64(11), data["create_time"])
	assert.NotContains(t, body, "task_id")
}

func TestKling40RejectsInvalidDurationBeforeSubmission(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/kling/omni-video/kling-4.0", strings.NewReader(`{"model":"kling-4.0","prompt":"A lake at dawn","metadata":{"contents":[{"type":"prompt","text":"A lake at dawn"}],"settings":{"duration":31}}}`))
	c.Request.Header.Set("Content-Type", "application/json")
	info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
	taskErr := (&TaskAdaptor{}).ValidateRequestAndSetAction(c, info)
	require.NotNil(t, taskErr)
	assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
	assert.Contains(t, taskErr.Message, "duration")
	assert.Equal(t, constant.TaskActionKling40Omni, info.Action)
}
