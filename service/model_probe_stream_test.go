package service

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadModelProbeStreamCollectsTextAndUsage(t *testing.T) {
	stream := strings.Join([]string{
		`event: response.output_text.delta`,
		`data: {"type":"response.output_text.delta","delta":"Hello "}`,
		``,
		`data: {"type":"response.output_text.delta","delta":"world"}`,
		``,
		`data: {"type":"response.completed","response":{"usage":{"input_tokens":3538,"output_tokens":10614,"output_tokens_details":{"reasoning_tokens":158}}}}`,
		``,
	}, "\n")

	result, err := ReadModelProbeStream(strings.NewReader(stream))
	require.NoError(t, err)
	assert.True(t, result.Completed)
	assert.Equal(t, "Hello world", result.Text)
	assert.Equal(t, 3538, result.PromptTokens)
	assert.Equal(t, 10614, result.CompletionTokens)
	assert.Equal(t, 158, result.ReasoningTokens)
}

func TestReadModelProbeStreamReportsADroppedStream(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"type":"response.output_text.delta","delta":"<html>"}`,
		``,
		`data: {"type":"response.failed","response":{"error":{"message":"upstream stream disconnected"}}}`,
		``,
	}, "\n")

	result, err := ReadModelProbeStream(strings.NewReader(stream))
	require.NoError(t, err)
	assert.False(t, result.Completed)
	assert.Equal(t, "upstream stream disconnected", result.FailureMessage)
	assert.Equal(t, "<html>", result.Text)
}

func TestExtractModelProbeHTML(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		want   string
		wantOK bool
	}{
		{
			name:   "a fenced html block is taken",
			text:   "Save this:\n\n```html\n<!DOCTYPE html>\n<html><body>hi</body></html>\n```\n\nEnjoy.",
			want:   "<!DOCTYPE html>\n<html><body>hi</body></html>",
			wantOK: true,
		},
		{
			name:   "a bare document is cut at its closing tag",
			text:   "Here it is <!doctype html><html><body>x</body></html> done",
			want:   "<!doctype html><html><body>x</body></html>",
			wantOK: true,
		},
		{
			name: "an answer without html yields nothing",
			text: "I cannot do that.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			html, ok := ExtractModelProbeHTML(tc.text)
			require.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.want, html)
		})
	}
}

func TestReadModelProbeGeminiStreamSkipsThoughtsAndReadsUsage(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"candidates":[{"content":{"parts":[{"text":"planning","thought":true}]}}]}`,
		``,
		`data: {"candidates":[{"content":{"parts":[{"text":"<html>"}]}}]}`,
		``,
		`data: {"candidates":[{"content":{"parts":[{"text":"</html>"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":76,"candidatesTokenCount":12737,"thoughtsTokenCount":182}}`,
		``,
	}, "\n")

	result, err := ReadModelProbeGeminiStream(strings.NewReader(stream))
	require.NoError(t, err)
	assert.True(t, result.Completed)
	assert.Equal(t, "<html></html>", result.Text)
	assert.Equal(t, 76, result.PromptTokens)
	assert.Equal(t, 12737, result.CompletionTokens)
	assert.Equal(t, 182, result.ReasoningTokens)
}

func TestReadModelProbeGeminiStreamReportsAnEarlyStop(t *testing.T) {
	stream := `data: {"candidates":[{"content":{"parts":[{"text":"<html>"}]},"finishReason":"MAX_TOKENS"}]}` + "\n"

	result, err := ReadModelProbeGeminiStream(strings.NewReader(stream))
	require.NoError(t, err)
	assert.False(t, result.Completed)
	assert.Equal(t, "the model stopped early: MAX_TOKENS", result.FailureMessage)
}

func TestResolveModelProbeFormat(t *testing.T) {
	cases := []struct {
		name   string
		target model.ModelProbeTarget
		want   string
	}{
		{name: "a gemini model defaults to the native API", target: model.ModelProbeTarget{Model: "gemini-4-neon"}, want: ModelProbeFormatGemini},
		{name: "other models default to Responses", target: model.ModelProbeTarget{Model: "gpt-6.3-astra"}, want: ModelProbeFormatResponses},
		{name: "an explicit format wins", target: model.ModelProbeTarget{Model: "gemini-4-neon", ApiFormat: ModelProbeFormatResponses}, want: ModelProbeFormatResponses},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ResolveModelProbeFormat(tc.target))
		})
	}
}
