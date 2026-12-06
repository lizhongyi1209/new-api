package dto

import (
	"encoding/json"
	"testing"

	kitutil "github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Code execution tools pass through the native request DTOs unchanged, so the
// download relay has files to fetch.
func TestCodeExecutionToolsPassThroughNativeRequests(t *testing.T) {
	field := func(t *testing.T, data []byte, name string) string {
		t.Helper()
		var all map[string]json.RawMessage
		require.NoError(t, kitutil.Unmarshal(data, &all))
		return string(all[name])
	}

	t.Run("Claude messages", func(t *testing.T) {
		tools := `[{"type":"code_execution_20260521","name":"code_execution"},{"type":"web_search_20260209","name":"web_search","max_uses":3},{"type":"web_fetch_20260209","name":"web_fetch"}]`
		var request ClaudeRequest
		require.NoError(t, kitutil.Unmarshal([]byte(`{"model":"claude-x","max_tokens":10,"messages":[{"role":"user","content":"hi"}],"tools":`+tools+`}`), &request))
		out, err := kitutil.Marshal(&request)
		require.NoError(t, err)
		assert.JSONEq(t, tools, field(t, out, "tools"))
	})

	t.Run("OpenAI responses", func(t *testing.T) {
		tools := `[{"type":"code_interpreter","container":{"type":"auto"}}]`
		include := `["code_interpreter_call.outputs"]`
		var request OpenAIResponsesRequest
		require.NoError(t, kitutil.Unmarshal([]byte(`{"model":"gpt-x","input":"hi","tools":`+tools+`,"include":`+include+`}`), &request))
		out, err := kitutil.Marshal(&request)
		require.NoError(t, err)
		assert.JSONEq(t, tools, field(t, out, "tools"))
		assert.JSONEq(t, include, field(t, out, "include"))
	})

	t.Run("Gemini generateContent", func(t *testing.T) {
		tools := `[{"code_execution":{}}]`
		var request GeminiChatRequest
		require.NoError(t, kitutil.Unmarshal([]byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"tools":`+tools+`}`), &request))
		out, err := kitutil.Marshal(&request)
		require.NoError(t, err)
		assert.JSONEq(t, tools, field(t, out, "tools"))
	})
}
