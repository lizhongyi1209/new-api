package claude

import (
	"net/http/httptest"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaudeCodeExecutionFilesAreRecordedForTheDownloadRelay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newInfo := func(channelID int) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{
			OriginModelName: "claude-x",
			RelayFormat:     types.RelayFormatClaude,
			UserId:          5,
			ChannelMeta:     &relaycommon.ChannelMeta{ChannelId: channelID},
		}
	}

	// Stream: the tool result arrives whole in content_block_start.
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	streamInfo := newInfo(61)
	streamErr := HandleStreamResponseData(c, streamInfo, &ClaudeResponseInfo{Usage: &dto.Usage{}},
		`{"type":"content_block_start","index":2,"content_block":{"type":"bash_code_execution_tool_result","tool_use_id":"srvtoolu_1","content":{"type":"bash_code_execution_result","stdout":"","stderr":"","return_code":0,"content":[{"type":"bash_code_execution_output","file_id":"file_stream_obs"}]}}}`)
	require.Nil(t, streamErr)
	channelID, ok := service.FileRelayAffinityChannel(service.FileRelayKindAnthropicFile, "file_stream_obs")
	require.True(t, ok)
	assert.Equal(t, 61, channelID)

	// Non-stream.
	c, _ = gin.CreateTestContext(httptest.NewRecorder())
	err := HandleClaudeResponseData(c, newInfo(62), &ClaudeResponseInfo{Usage: &dto.Usage{}}, nil, []byte(`{
		"type":"message",
		"content":[
			{"type":"server_tool_use","id":"srvtoolu_2","name":"text_editor_code_execution","input":{"command":"create","path":"/tmp/a.txt"}},
			{"type":"text_editor_code_execution_tool_result","tool_use_id":"srvtoolu_2","content":{"type":"text_editor_code_execution_create_result","is_file_update":false,"file_id":"file_nonstream_obs"}}
		],
		"usage":{"input_tokens":1,"output_tokens":1}
	}`))
	require.Nil(t, err)
	channelID, ok = service.FileRelayAffinityChannel(service.FileRelayKindAnthropicFile, "file_nonstream_obs")
	require.True(t, ok)
	assert.Equal(t, 62, channelID)
}
