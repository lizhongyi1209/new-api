package service

import (
	"bufio"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// MaxModelProbeHTMLBytes caps the HTML kept from one run.
const MaxModelProbeHTMLBytes = 1 << 20

// ModelProbeStreamResult is what one Responses stream produced.
type ModelProbeStreamResult struct {
	Text             string
	Completed        bool
	PromptTokens     int
	CompletionTokens int
	ReasoningTokens  int
	// FailureMessage is set when the stream reported an error event.
	FailureMessage string
}

type probeStreamEvent struct {
	Type     string `json:"type"`
	Delta    string `json:"delta"`
	Response *struct {
		Usage *struct {
			InputTokens         int `json:"input_tokens"`
			OutputTokens        int `json:"output_tokens"`
			OutputTokensDetails *struct {
				ReasoningTokens int `json:"reasoning_tokens"`
			} `json:"output_tokens_details"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"response"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Message string `json:"message"`
}

// ReadModelProbeStream collects output text and usage from a Responses API
// event stream. A stream that ends without response.completed is reported
// through Completed=false so the caller can retry it.
func ReadModelProbeStream(body io.Reader) (ModelProbeStreamResult, error) {
	result := ModelProbeStreamResult{}
	var text strings.Builder
	reader := bufio.NewReaderSize(body, 64*1024)
	for {
		line, readErr := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if data, ok := strings.CutPrefix(line, "data:"); ok {
			data = strings.TrimSpace(data)
			if data != "" && data != "[DONE]" {
				applyProbeStreamEvent(data, &text, &result)
			}
		}
		if readErr == nil {
			continue
		}
		result.Text = text.String()
		if errors.Is(readErr, io.EOF) {
			return result, nil
		}
		return result, readErr
	}
}

func applyProbeStreamEvent(data string, text *strings.Builder, result *ModelProbeStreamResult) {
	var event probeStreamEvent
	if err := common.UnmarshalJsonStr(data, &event); err != nil {
		return
	}
	switch event.Type {
	case "response.output_text.delta":
		text.WriteString(event.Delta)
	case "response.completed":
		result.Completed = true
		if event.Response != nil && event.Response.Usage != nil {
			usage := event.Response.Usage
			result.PromptTokens = usage.InputTokens
			result.CompletionTokens = usage.OutputTokens
			if usage.OutputTokensDetails != nil {
				result.ReasoningTokens = usage.OutputTokensDetails.ReasoningTokens
			}
		}
	case "response.failed", "response.incomplete", "error":
		result.FailureMessage = probeEventMessage(event)
	}
}

func probeEventMessage(event probeStreamEvent) string {
	if event.Response != nil && event.Response.Error != nil && event.Response.Error.Message != "" {
		return event.Response.Error.Message
	}
	if event.Error != nil && event.Error.Message != "" {
		return event.Error.Message
	}
	if event.Message != "" {
		return event.Message
	}
	return event.Type
}

var probeHTMLFence = regexp.MustCompile("(?is)```html[^\\n]*\\n(.*?)```")

// ExtractModelProbeHTML returns the HTML document in a model's answer: the
// first ```html block, or else the text from <!DOCTYPE or <html onward.
func ExtractModelProbeHTML(text string) (string, bool) {
	html := ""
	if match := probeHTMLFence.FindStringSubmatch(text); match != nil {
		html = match[1]
	} else {
		lower := strings.ToLower(text)
		start := strings.Index(lower, "<!doctype html")
		if start < 0 {
			start = strings.Index(lower, "<html")
		}
		if start >= 0 {
			html = text[start:]
			if end := strings.LastIndex(strings.ToLower(html), "</html>"); end >= 0 {
				html = html[:end+len("</html>")]
			}
		}
	}
	html = strings.TrimSpace(html)
	if html == "" || !strings.Contains(strings.ToLower(html), "<") {
		return "", false
	}
	return html, true
}

type probeGeminiChunk struct {
	Candidates []struct {
		FinishReason string `json:"finishReason"`
		Content      struct {
			Parts []struct {
				Text    string `json:"text"`
				Thought bool   `json:"thought"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	UsageMetadata *struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ReadModelProbeGeminiStream collects answer text (thoughts excluded) and
// usage from a Gemini streamGenerateContent SSE stream. The answer is complete
// once a candidate reports STOP; any other finish reason is a failure.
func ReadModelProbeGeminiStream(body io.Reader) (ModelProbeStreamResult, error) {
	result := ModelProbeStreamResult{}
	var text strings.Builder
	reader := bufio.NewReaderSize(body, 64*1024)
	for {
		line, readErr := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if data, ok := strings.CutPrefix(line, "data:"); ok {
			applyProbeGeminiChunk(strings.TrimSpace(data), &text, &result)
		}
		if readErr == nil {
			continue
		}
		result.Text = text.String()
		if errors.Is(readErr, io.EOF) {
			return result, nil
		}
		return result, readErr
	}
}

func applyProbeGeminiChunk(data string, text *strings.Builder, result *ModelProbeStreamResult) {
	var chunk probeGeminiChunk
	if data == "" || common.UnmarshalJsonStr(data, &chunk) != nil {
		return
	}
	if chunk.Error != nil && chunk.Error.Message != "" {
		result.FailureMessage = chunk.Error.Message
	}
	for _, candidate := range chunk.Candidates {
		for _, part := range candidate.Content.Parts {
			if !part.Thought {
				text.WriteString(part.Text)
			}
		}
		switch candidate.FinishReason {
		case "":
		case "STOP":
			result.Completed = true
		default:
			result.FailureMessage = "the model stopped early: " + candidate.FinishReason
		}
	}
	if usage := chunk.UsageMetadata; usage != nil {
		result.PromptTokens = usage.PromptTokenCount
		result.CompletionTokens = usage.CandidatesTokenCount
		result.ReasoningTokens = usage.ThoughtsTokenCount
	}
}
