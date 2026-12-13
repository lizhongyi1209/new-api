package service

import (
	"strings"
	"testing"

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
