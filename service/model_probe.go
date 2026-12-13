package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"

	"github.com/bytedance/gopkg/util/gopool"
)

const (
	modelProbeTickInterval    = 30 * time.Second
	modelProbeCleanupInterval = time.Hour
	// A run still "running" after this long was left behind by a restart.
	modelProbeStaleAfter = 3 * time.Hour
)

// ModelProbeReasoningEfforts are the accepted reasoning.effort values.
var ModelProbeReasoningEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh"}

const (
	ModelProbeFormatResponses = "responses"
	ModelProbeFormatGemini    = "gemini"
)

// ModelProbeFormats are the accepted api_format values; empty means automatic.
var ModelProbeFormats = []string{ModelProbeFormatResponses, ModelProbeFormatGemini}

// ResolveModelProbeFormat picks the request format: Gemini models use the
// native Gemini API unless the target names a format.
func ResolveModelProbeFormat(target model.ModelProbeTarget) string {
	if target.ApiFormat != "" {
		return target.ApiFormat
	}
	if strings.HasPrefix(strings.ToLower(target.Model), "gemini") {
		return ModelProbeFormatGemini
	}
	return ModelProbeFormatResponses
}

// geminiThinkingLevel maps a reasoning effort onto Gemini's thinkingLevel.
func geminiThinkingLevel(effort string) string {
	switch effort {
	case "none", "minimal":
		return "minimal"
	case "low", "medium":
		return effort
	case "high", "xhigh":
		return "high"
	}
	return ""
}

// activeModelProbes holds the probes with a round in progress on this instance.
var activeModelProbes sync.Map

var modelProbeHTTPClient = &http.Client{Transport: &http.Transport{Proxy: nil}}

// StartModelProbeScheduler runs due probe rounds and prunes old results.
func StartModelProbeScheduler() {
	gopool.Go(func() {
		var lastCleanup time.Time
		ticker := time.NewTicker(modelProbeTickInterval)
		defer ticker.Stop()
		for {
			runModelProbeSchedulerPass()
			if time.Since(lastCleanup) >= modelProbeCleanupInterval {
				cleanupModelProbeRuns()
				lastCleanup = time.Now()
			}
			<-ticker.C
		}
	})
}

func runModelProbeSchedulerPass() {
	probes, err := model.GetModelProbes()
	if err != nil {
		logger.LogWarn(context.Background(), common.LogText("model probe scheduler query failed: %v", err))
		return
	}
	now := time.Now()
	for _, probe := range probes {
		if !probe.Enabled {
			continue
		}
		slot, due := ProbeRoundDue(now, probe.IntervalMinutes, probe.WindowStart, probe.WindowEnd, probe.LastRoundAt)
		if !due {
			continue
		}
		won, err := model.ClaimModelProbeRound(probe.Id, probe.LastRoundAt, slot.Unix())
		if err != nil {
			logger.LogWarn(context.Background(), common.LogText("model probe %d claim failed: %v", probe.Id, err))
			continue
		}
		if won {
			StartModelProbeRound(probe, slot.Unix())
		}
	}
}

func cleanupModelProbeRuns() {
	probes, err := model.GetModelProbes()
	if err != nil {
		return
	}
	now := time.Now()
	for _, probe := range probes {
		cutoff := now.AddDate(0, 0, -max(1, probe.RetentionDays)).Unix()
		if err := model.DeleteModelProbeRunsBefore(probe.Id, cutoff); err != nil {
			logger.LogWarn(context.Background(), common.LogText("model probe %d cleanup failed: %v", probe.Id, err))
		}
	}
	if err := model.FailStaleModelProbeRuns(now.Add(-modelProbeStaleAfter).Unix()); err != nil {
		logger.LogWarn(context.Background(), common.LogText("model probe stale run cleanup failed: %v", err))
	}
}

// StartModelProbeRound records a "running" result per target and probes them
// in the background. It returns false when this probe already has a round in
// progress on this instance.
func StartModelProbeRound(probe *model.ModelProbe, roundAt int64) bool {
	if _, busy := activeModelProbes.LoadOrStore(probe.Id, struct{}{}); busy {
		return false
	}
	targets, err := probe.GetTargets()
	if err != nil || len(targets) == 0 {
		activeModelProbes.Delete(probe.Id)
		return false
	}
	type pendingRun struct {
		target model.ModelProbeTarget
		run    *model.ModelProbeRun
	}
	pending := make([]pendingRun, 0, len(targets))
	for _, target := range targets {
		run := &model.ModelProbeRun{
			ProbeId:         probe.Id,
			RoundAt:         roundAt,
			TargetId:        target.Id,
			Model:           target.Model,
			ReasoningEffort: target.ReasoningEffort,
			ApiFormat:       ResolveModelProbeFormat(target),
			Status:          model.ModelProbeRunRunning,
		}
		if target.ChannelId != nil {
			run.ChannelId = *target.ChannelId
		}
		if err := model.CreateModelProbeRun(run); err != nil {
			logger.LogWarn(context.Background(), common.LogText("model probe %d run create failed: %v", probe.Id, err))
			continue
		}
		pending = append(pending, pendingRun{target: target, run: run})
	}

	gopool.Go(func() {
		defer activeModelProbes.Delete(probe.Id)
		slots := make(chan struct{}, max(1, probe.Concurrency))
		var wg sync.WaitGroup
		for _, item := range pending {
			wg.Add(1)
			slots <- struct{}{}
			gopool.Go(func() {
				defer wg.Done()
				defer func() { <-slots }()
				runModelProbeTarget(probe, item.target, item.run)
			})
		}
		wg.Wait()
	})
	return true
}

// IsModelProbeRunning reports whether a round of the probe is in progress here.
func IsModelProbeRunning(probeId int) bool {
	_, busy := activeModelProbes.Load(probeId)
	return busy
}

type modelProbeAttempt struct {
	requestId string
	text      string
	result    ModelProbeStreamResult
	err       error
	retryable bool
	duration  time.Duration
}

func runModelProbeTarget(probe *model.ModelProbe, target model.ModelProbeTarget, run *model.ModelProbeRun) {
	defer func() {
		if recovered := recover(); recovered != nil {
			run.Status = model.ModelProbeRunFailed
			run.Error = fmt.Sprintf("internal error: %v", recovered)
			_ = model.SaveModelProbeRun(run)
		}
	}()

	token, err := modelProbeToken(target)
	if err != nil {
		finishModelProbeRun(run, err.Error(), nil, nil)
		return
	}
	if target.ChannelId != nil {
		if channel, err := model.CacheGetChannel(*target.ChannelId); err == nil {
			run.ChannelName = channel.Name
		}
	}

	attempts := make([]modelProbeAttempt, 0, probe.MaxRetries+1)
	for len(attempts) <= probe.MaxRetries {
		attempt := sendModelProbeRequest(probe, target, token)
		attempts = append(attempts, attempt)
		if attempt.err == nil || !attempt.retryable {
			break
		}
	}
	last := attempts[len(attempts)-1]
	run.Attempts = len(attempts)
	run.LatencyMs = last.duration.Milliseconds()
	run.PromptTokens = last.result.PromptTokens
	run.CompletionTokens = last.result.CompletionTokens
	run.ReasoningTokens = last.result.ReasoningTokens

	summary := waitForModelProbeLogs(attempts)
	run.Quota = summary.Quota
	if run.ChannelId == 0 && summary.ChannelId > 0 {
		run.ChannelId = summary.ChannelId
		if channel, err := model.CacheGetChannel(summary.ChannelId); err == nil {
			run.ChannelName = channel.Name
		}
	}

	if last.err != nil {
		finishModelProbeRun(run, last.err.Error(), &last, nil)
		return
	}
	html, ok := ExtractModelProbeHTML(last.text)
	if !ok {
		finishModelProbeRun(run, "the answer contains no HTML document", &last, nil)
		return
	}
	if len(html) > MaxModelProbeHTMLBytes {
		finishModelProbeRun(run, "the HTML document is larger than 1 MB", &last, nil)
		return
	}
	finishModelProbeRun(run, "", &last, &html)
}

func finishModelProbeRun(run *model.ModelProbeRun, failure string, last *modelProbeAttempt, html *string) {
	if html != nil {
		run.Html = model.LongText(*html)
		run.HasHtml = true
		run.Error = ""
		run.Status = model.ModelProbeRunSuccess
		if run.Attempts > 1 {
			run.Status = model.ModelProbeRunRetriedSuccess
		}
	} else {
		run.Status = model.ModelProbeRunFailed
		run.Error = failure
		if last != nil {
			raw := last.text
			if len(raw) > MaxModelProbeHTMLBytes {
				raw = raw[:MaxModelProbeHTMLBytes]
			}
			run.RawText = model.LongText(raw)
		}
	}
	if err := model.SaveModelProbeRun(run); err != nil {
		logger.LogWarn(context.Background(), common.LogText("model probe run %d save failed: %v", run.Id, err))
	}
}

// modelProbeToken picks the group the model is served in (preferring
// "default") and returns the admin's internal token for that group.
func modelProbeToken(target model.ModelProbeTarget) (*model.Token, error) {
	groups, err := model.GetModelProbeGroups(target.Model, target.ChannelId)
	if err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		if target.ChannelId != nil {
			if channel, err := model.GetChannelById(*target.ChannelId, false); err == nil && channel.Status != common.ChannelStatusEnabled {
				return nil, fmt.Errorf("channel #%d is disabled", *target.ChannelId)
			}
			return nil, fmt.Errorf("channel #%d does not serve %s", *target.ChannelId, target.Model)
		}
		return nil, fmt.Errorf("no enabled channel serves %s", target.Model)
	}
	slices.Sort(groups)
	group := groups[0]
	if slices.Contains(groups, "default") {
		group = "default"
	}
	rootId, err := model.GetRootUserId()
	if err != nil {
		return nil, err
	}
	return model.GetOrCreateModelProbeToken(rootId, group)
}

func modelProbeBaseURL() string {
	port := os.Getenv("PORT")
	if port == "" {
		port = strconv.Itoa(*common.Port)
	}
	return "http://127.0.0.1:" + port
}

func sendModelProbeRequest(probe *model.ModelProbe, target model.ModelProbeTarget, token *model.Token) (attempt modelProbeAttempt) {
	started := time.Now()
	defer func() { attempt.duration = time.Since(started) }()

	format := ResolveModelProbeFormat(target)
	path := "/v1/responses"
	var body map[string]any
	if format == ModelProbeFormatGemini {
		path = "/v1beta/models/" + url.PathEscape(target.Model) + ":streamGenerateContent?alt=sse"
		body = map[string]any{
			"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": probe.Prompt}}}},
		}
		if level := geminiThinkingLevel(target.ReasoningEffort); level != "" {
			body["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{"thinkingLevel": level}}
		}
	} else {
		body = map[string]any{"model": target.Model, "input": probe.Prompt, "stream": true}
		if target.ReasoningEffort != "" {
			body["reasoning"] = map[string]any{"effort": target.ReasoningEffort}
		}
	}
	payload, err := common.Marshal(body)
	if err != nil {
		attempt.err = err
		return attempt
	}

	timeout := time.Duration(max(60, probe.TimeoutSeconds)) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, modelProbeBaseURL()+path, bytes.NewReader(payload))
	if err != nil {
		attempt.err = err
		return attempt
	}
	key := "sk-" + token.Key
	if target.ChannelId != nil {
		key += "-" + strconv.Itoa(*target.ChannelId)
	}
	if format == ModelProbeFormatGemini {
		request.Header.Set("x-goog-api-key", key)
	} else {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := modelProbeHTTPClient.Do(request)
	if err != nil {
		attempt.err, attempt.retryable = modelProbeTransportError(ctx, err, timeout)
		return attempt
	}
	defer response.Body.Close()
	attempt.requestId = response.Header.Get(common.RequestIdKey)

	if response.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		attempt.err = fmt.Errorf("HTTP %d: %s", response.StatusCode, modelProbeErrorText(message))
		attempt.retryable = response.StatusCode >= 500 || response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusRequestTimeout
		return attempt
	}

	var result ModelProbeStreamResult
	var readErr error
	if format == ModelProbeFormatGemini {
		result, readErr = ReadModelProbeGeminiStream(response.Body)
	} else {
		result, readErr = ReadModelProbeStream(response.Body)
	}
	attempt.result = result
	attempt.text = result.Text
	switch {
	case readErr != nil:
		attempt.err, attempt.retryable = modelProbeTransportError(ctx, readErr, timeout)
	case result.Completed:
	case result.FailureMessage != "":
		attempt.err, attempt.retryable = errors.New(result.FailureMessage), true
	default:
		attempt.err, attempt.retryable = errors.New("the stream ended before the response completed"), true
	}
	return attempt
}

func modelProbeTransportError(ctx context.Context, err error, timeout time.Duration) (error, bool) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("timed out after %d seconds", int(timeout.Seconds())), true
	}
	return err, true
}

// modelProbeErrorText pulls the message out of an OpenAI-style error body.
func modelProbeErrorText(body []byte) string {
	var payload struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if common.Unmarshal(body, &payload) == nil {
		if payload.Error != nil && payload.Error.Message != "" {
			return payload.Error.Message
		}
		if payload.Message != "" {
			return payload.Message
		}
	}
	return string(body)
}

// waitForModelProbeLogs sums the logged cost of every attempt. Logs are
// written as the relay finishes, so it allows them a few seconds to land.
func waitForModelProbeLogs(attempts []modelProbeAttempt) model.ModelProbeLogSummary {
	requestIds := make([]string, 0, len(attempts))
	for _, attempt := range attempts {
		if attempt.requestId != "" {
			requestIds = append(requestIds, attempt.requestId)
		}
	}
	var summary model.ModelProbeLogSummary
	for wait := 0; wait < 5; wait++ {
		current, err := model.SummarizeModelProbeLogs(requestIds)
		if err == nil {
			summary = current
		}
		if summary.Found || len(requestIds) == 0 {
			return summary
		}
		time.Sleep(time.Second)
	}
	return summary
}
