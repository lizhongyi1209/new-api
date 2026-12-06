package service

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fileRelayTestChannel(id int, channelType int, baseURL string, key string) *model.Channel {
	return &model.Channel{Id: id, Type: channelType, Key: key, Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
}

func useFileRelayTestChannels(t *testing.T, channels map[int]*model.Channel, groupChannels map[string][]int) {
	t.Helper()
	previousLookup, previousIds := fileRelayChannelLookup, fileRelayChannelIds
	fileRelayChannelLookup = func(id int) (*model.Channel, error) {
		if channel, ok := channels[id]; ok {
			return channel, nil
		}
		return nil, fmt.Errorf("channel #%d no longer exists", id)
	}
	fileRelayChannelIds = func(group string, modelName string) []int {
		if modelName != "" {
			return groupChannels[group+"/"+modelName]
		}
		return groupChannels[group]
	}
	t.Cleanup(func() { fileRelayChannelLookup, fileRelayChannelIds = previousLookup, previousIds })
}

func fileRelayTestContext(userID int, group string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/files/x/content", nil)
	c.Set("id", userID)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, group)
	return c, recorder
}

func TestObserveClaudeCodeExecutionFilesRecordsNestedFileIDs(t *testing.T) {
	info := &relaycommon.RelayInfo{UserId: 7, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 41, ChannelIsMultiKey: true, ChannelMultiKeyIndex: 2}}
	var content any
	require.NoError(t, common.UnmarshalJsonStr(`{"type":"bash_code_execution_result","stdout":"","content":[{"type":"bash_code_execution_output","file_id":"file_obs_a"},{"type":"bash_code_execution_output","file_id":"file_obs_b"}]}`, &content))

	ObserveClaudeCodeExecutionFiles(info, "bash_code_execution_tool_result", content)
	ObserveClaudeCodeExecutionFiles(info, "web_search_tool_result", map[string]any{"file_id": "file_obs_ignored"})

	for _, id := range []string{"file_obs_a", "file_obs_b"} {
		affinity, ok := lookupFileRelayAffinity(FileRelayKindAnthropicFile, id)
		require.True(t, ok, id)
		assert.Equal(t, fileRelayAffinity{ChannelID: 41, KeyIndex: 2, UserID: 7}, affinity)
	}
	_, ok := lookupFileRelayAffinity(FileRelayKindAnthropicFile, "file_obs_ignored")
	assert.False(t, ok)
}

func TestObserveOpenAIContainerIDsReadsItemsAndCitations(t *testing.T) {
	info := &relaycommon.RelayInfo{UserId: 3, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 9}}
	ObserveOpenAIContainerIDs(info, []byte(`{"type":"response.output_item.done","item":{"type":"code_interpreter_call","container_id":"cntr_obs_1"}}`))
	ObserveOpenAIContainerIDs(info, []byte(`{"annotations":[{"type":"container_file_citation","container_id": "cntr_obs_2","file_id":"cfile_1"}]}`))
	ObserveOpenAIContainerIDs(info, []byte(`{"type":"response.output_text.delta","delta":"no ids"}`))

	for _, id := range []string{"cntr_obs_1", "cntr_obs_2"} {
		affinity, ok := lookupFileRelayAffinity(FileRelayKindOpenAIContainer, id)
		require.True(t, ok, id)
		assert.Equal(t, 9, affinity.ChannelID)
		assert.Equal(t, 3, affinity.UserID)
	}
}

func TestValidFileRelayIDRejectsPathCharacters(t *testing.T) {
	assert.True(t, ValidFileRelayID("file_011CNha8iCJcU1wXNR6q4V8w"))
	assert.True(t, ValidFileRelayID("cntr_682e0e7318108198aa783fd921ff305e"))
	for _, id := range []string{"", "a/b", "..", "a.b", "a%2Fb", "a?b"} {
		assert.False(t, ValidFileRelayID(id), id)
	}
}

func TestRelayFileDownloadProbesUntilTheOwningChannel(t *testing.T) {
	var seenHeaders http.Header
	var calls atomic.Int32
	missing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer missing.Close()
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		seenHeaders = r.Header.Clone()
		assert.Equal(t, "/v1/files/file_probe/content", r.URL.Path)
		w.Header().Set("Content-Type", "text/csv")
		_, _ = io.WriteString(w, "a,b\n")
	}))
	defer owner.Close()

	useFileRelayTestChannels(t, map[int]*model.Channel{
		1: fileRelayTestChannel(1, constant.ChannelTypeAnthropic, missing.URL, "sk-ant-missing"),
		2: fileRelayTestChannel(2, constant.ChannelTypeOpenAI, owner.URL, "sk-openai"),
		3: fileRelayTestChannel(3, constant.ChannelTypeAnthropic, owner.URL+"/", "sk-ant-owner"),
	}, map[string][]int{"default": {1, 2, 3}})

	c, _ := fileRelayTestContext(11, "default")
	result, relayErr := RelayFileDownload(c, FileRelayRequest{Kind: FileRelayKindAnthropicFile, AffinityID: "file_probe", UpstreamPath: "/v1/files/file_probe/content"})
	require.Nil(t, relayErr)
	defer result.Close()
	body, _ := io.ReadAll(result.Response.Body)
	assert.Equal(t, "a,b\n", string(body))
	assert.Equal(t, int32(2), calls.Load(), "the OpenAI channel is not probed for an Anthropic file")
	assert.Equal(t, "sk-ant-owner", seenHeaders.Get("x-api-key"))
	assert.Equal(t, "2023-06-01", seenHeaders.Get("anthropic-version"))
	assert.Equal(t, "files-api-2025-04-14", seenHeaders.Get("anthropic-beta"))

	// The success is remembered: the next download goes straight to channel 3.
	affinity, ok := lookupFileRelayAffinity(FileRelayKindAnthropicFile, "file_probe")
	require.True(t, ok)
	assert.Equal(t, 3, affinity.ChannelID)
	calls.Store(0)
	result, relayErr = RelayFileDownload(c, FileRelayRequest{Kind: FileRelayKindAnthropicFile, AffinityID: "file_probe", UpstreamPath: "/v1/files/file_probe/content"})
	require.Nil(t, relayErr)
	result.Close()
	assert.Equal(t, int32(1), calls.Load())
}

func TestRelayFileDownloadUsesTheRecordedChannelOnly(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "Bearer key-b", r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, "png")
	}))
	defer upstream.Close()
	multi := fileRelayTestChannel(5, constant.ChannelTypeOpenAI, upstream.URL, "key-a\nkey-b")
	multi.ChannelInfo.IsMultiKey = true
	useFileRelayTestChannels(t, map[int]*model.Channel{5: multi}, map[string][]int{})

	RecordFileRelayAffinity(FileRelayKindOpenAIContainer, "cntr_recorded", 5, 1, 21)
	req := FileRelayRequest{Kind: FileRelayKindOpenAIContainer, AffinityID: "cntr_recorded", UpstreamPath: "/v1/containers/cntr_recorded/files/cfile_1/content"}

	c, _ := fileRelayTestContext(21, "default")
	result, relayErr := RelayFileDownload(c, req)
	require.Nil(t, relayErr)
	result.Close()
	assert.Equal(t, int32(1), calls.Load())

	// Another user cannot reach the recorded file, not even by probing.
	other, _ := fileRelayTestContext(22, "default")
	_, relayErr = RelayFileDownload(other, req)
	require.NotNil(t, relayErr)
	assert.Equal(t, http.StatusNotFound, relayErr.Status)
	assert.Equal(t, int32(1), calls.Load())
}

func TestRelayFileDownloadBoundsTheProbeAndReportsFailures(t *testing.T) {
	var calls atomic.Int32
	status := http.StatusNotFound
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"message":"secret upstream detail"}}`)
	}))
	defer upstream.Close()
	channels := map[int]*model.Channel{}
	ids := []int{}
	for id := 1; id <= 12; id++ {
		channels[id] = fileRelayTestChannel(id, constant.ChannelTypeAnthropic, upstream.URL, fmt.Sprintf("key-%d", id))
		ids = append(ids, id)
	}
	useFileRelayTestChannels(t, channels, map[string][]int{"default": ids, "default/claude-only-two": {4, 5}})

	c, _ := fileRelayTestContext(31, "default")
	req := FileRelayRequest{Kind: FileRelayKindAnthropicFile, AffinityID: "file_nowhere", UpstreamPath: "/v1/files/file_nowhere/content"}
	_, relayErr := RelayFileDownload(c, req)
	require.NotNil(t, relayErr)
	assert.Equal(t, http.StatusNotFound, relayErr.Status)
	assert.Equal(t, int32(FileRelayMaxProbe), calls.Load())

	calls.Store(0)
	req.Model = "claude-only-two"
	_, relayErr = RelayFileDownload(c, req)
	require.NotNil(t, relayErr)
	assert.Equal(t, int32(2), calls.Load(), "x-o1key-model narrows the probe")

	calls.Store(0)
	status = http.StatusInternalServerError
	_, relayErr = RelayFileDownload(c, req)
	require.NotNil(t, relayErr)
	assert.Equal(t, http.StatusBadGateway, relayErr.Status)
	assert.NotContains(t, relayErr.Message, "secret")
	assert.NotContains(t, relayErr.Message, upstream.URL)

	// A group without channels finds nothing.
	empty, _ := fileRelayTestContext(31, "vip")
	_, relayErr = RelayFileDownload(empty, FileRelayRequest{Kind: FileRelayKindAnthropicFile, AffinityID: "file_vip", UpstreamPath: "/v1/files/file_vip/content"})
	require.NotNil(t, relayErr)
	assert.Equal(t, http.StatusNotFound, relayErr.Status)
}
