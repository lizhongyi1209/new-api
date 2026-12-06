package openai

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesHandlersRecordCodeInterpreterContainers(t *testing.T) {
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })

	const response = `{"id":"resp_1","output":[{"type":"code_interpreter_call","id":"ci_1","container_id":"cntr_%s","outputs":[{"type":"logs","logs":"ok"}]},{"type":"message","content":[{"type":"output_text","text":"done","annotations":[{"type":"container_file_citation","container_id":"cntr_%s","file_id":"cfile_1","filename":"a.png"}]}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`
	for _, stream := range []bool{false, true} {
		name := "nonstream"
		if stream {
			name = "stream"
		}
		t.Run(name, func(t *testing.T) {
			body := strings.ReplaceAll(response, "%s", name)
			if stream {
				body = "data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"code_interpreter_call\",\"container_id\":\"cntr_" + name + "\"}}\n\n" +
					"data: {\"type\":\"response.completed\",\"response\":" + body + "}\n\n"
			}
			c, _, resp, info := newImageTestContext(t, body, "application/json", stream)
			info.ChannelMeta.ChannelId = 77
			var err error
			if stream {
				_, apiErr := OaiResponsesStreamHandler(c, info, resp)
				if apiErr != nil {
					err = apiErr
				}
			} else {
				_, apiErr := OaiResponsesHandler(c, info, resp)
				if apiErr != nil {
					err = apiErr
				}
			}
			require.NoError(t, err)
			channelID, ok := service.FileRelayAffinityChannel(service.FileRelayKindOpenAIContainer, "cntr_"+name)
			require.True(t, ok)
			assert.Equal(t, 77, channelID)
		})
	}
}
