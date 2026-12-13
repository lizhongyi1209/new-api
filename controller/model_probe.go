package controller

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

const (
	maxModelProbeTargets     = 20
	maxModelProbePromptRunes = 20000
)

type modelProbeRequest struct {
	Name            string                   `json:"name"`
	Prompt          string                   `json:"prompt"`
	Targets         []model.ModelProbeTarget `json:"targets"`
	IntervalMinutes int                      `json:"interval_minutes"`
	WindowStart     string                   `json:"window_start"`
	WindowEnd       string                   `json:"window_end"`
	Concurrency     int                      `json:"concurrency"`
	TimeoutSeconds  int                      `json:"timeout_seconds"`
	MaxRetries      int                      `json:"max_retries"`
	RetentionDays   int                      `json:"retention_days"`
	Enabled         *bool                    `json:"enabled"`
}

type modelProbeView struct {
	*model.ModelProbe
	Targets   []model.ModelProbeTarget `json:"targets"`
	NextRunAt int64                    `json:"next_run_at"`
	Running   bool                     `json:"running"`
}

func inRange(value int, low int, high int) bool {
	return value >= low && value <= high
}

// applyModelProbeRequest validates the request and copies it onto the probe.
func applyModelProbeRequest(probe *model.ModelProbe, request modelProbeRequest) error {
	name := strings.TrimSpace(request.Name)
	prompt := strings.TrimSpace(request.Prompt)
	switch {
	case name == "" || utf8.RuneCountInString(name) > 128:
		return errors.New("name must be 1 to 128 characters")
	case prompt == "" || utf8.RuneCountInString(prompt) > maxModelProbePromptRunes:
		return fmt.Errorf("prompt must be 1 to %d characters", maxModelProbePromptRunes)
	case len(request.Targets) == 0 || len(request.Targets) > maxModelProbeTargets:
		return fmt.Errorf("choose 1 to %d models", maxModelProbeTargets)
	case !inRange(request.IntervalMinutes, 10, 1440):
		return errors.New("interval must be 10 to 1440 minutes")
	case !inRange(request.Concurrency, 1, 16):
		return errors.New("concurrency must be 1 to 16")
	case !inRange(request.TimeoutSeconds, 60, 1800):
		return errors.New("timeout must be 60 to 1800 seconds")
	case !inRange(request.MaxRetries, 0, 3):
		return errors.New("retries must be 0 to 3")
	case !inRange(request.RetentionDays, 1, 90):
		return errors.New("retention must be 1 to 90 days")
	}
	if _, ok := service.ParseProbeClock(request.WindowStart); !ok {
		return errors.New("start time must be HH:MM")
	}
	if _, ok := service.ParseProbeClock(request.WindowEnd); !ok {
		return errors.New("end time must be HH:MM")
	}

	targets := make([]model.ModelProbeTarget, 0, len(request.Targets))
	for _, target := range request.Targets {
		target.Model = strings.TrimSpace(target.Model)
		if target.Model == "" || len(target.Model) > 128 {
			return errors.New("every target needs a model name")
		}
		if target.ReasoningEffort != "" && !slices.Contains(service.ModelProbeReasoningEfforts, target.ReasoningEffort) {
			return fmt.Errorf("unknown reasoning effort %q", target.ReasoningEffort)
		}
		if target.ApiFormat != "" && !slices.Contains(service.ModelProbeFormats, target.ApiFormat) {
			return fmt.Errorf("unknown interface format %q", target.ApiFormat)
		}
		if target.ChannelId != nil && *target.ChannelId <= 0 {
			target.ChannelId = nil
		}
		if target.Id == "" || len(target.Id) > 64 {
			target.Id = common.GetRandomString(12)
		}
		targets = append(targets, target)
	}
	if err := probe.SetTargets(targets); err != nil {
		return err
	}

	probe.Name = name
	probe.Prompt = prompt
	probe.IntervalMinutes = request.IntervalMinutes
	probe.WindowStart = request.WindowStart
	probe.WindowEnd = request.WindowEnd
	probe.Concurrency = request.Concurrency
	probe.TimeoutSeconds = request.TimeoutSeconds
	probe.MaxRetries = request.MaxRetries
	probe.RetentionDays = request.RetentionDays
	if request.Enabled != nil {
		probe.Enabled = *request.Enabled
	}
	return nil
}

func newModelProbeView(probe *model.ModelProbe, now time.Time) modelProbeView {
	targets, _ := probe.GetTargets()
	view := modelProbeView{
		ModelProbe: probe,
		Targets:    targets,
		Running:    service.IsModelProbeRunning(probe.Id),
	}
	if probe.Enabled {
		view.NextRunAt = service.NextProbeSlot(now, probe.IntervalMinutes, probe.WindowStart, probe.WindowEnd).Unix()
	}
	return view
}

func modelProbeIdParam(c *gin.Context, name string) (int, bool) {
	id, err := strconv.Atoi(c.Param(name))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid id")
		return 0, false
	}
	return id, true
}

// ListModelProbes returns every probe with its targets and next run time.
func ListModelProbes(c *gin.Context) {
	probes, err := model.GetModelProbes()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	now := time.Now()
	views := make([]modelProbeView, 0, len(probes))
	for _, probe := range probes {
		views = append(views, newModelProbeView(probe, now))
	}
	common.ApiSuccess(c, views)
}

func CreateModelProbe(c *gin.Context) {
	var request modelProbeRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	probe := &model.ModelProbe{Enabled: true}
	if err := applyModelProbeRequest(probe, request); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	// A new probe starts at its next slot rather than the one that just passed.
	if slot, ok := service.LatestProbeSlot(time.Now(), probe.IntervalMinutes, probe.WindowStart, probe.WindowEnd); ok {
		probe.LastRoundAt = slot.Unix()
	}
	if err := model.CreateModelProbe(probe); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, newModelProbeView(probe, time.Now()))
}

func UpdateModelProbe(c *gin.Context) {
	id, ok := modelProbeIdParam(c, "id")
	if !ok {
		return
	}
	probe, err := model.GetModelProbeById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var request modelProbeRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	if err := applyModelProbeRequest(probe, request); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	if err := model.UpdateModelProbe(probe); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, newModelProbeView(probe, time.Now()))
}

// RunModelProbe starts a round now, outside the schedule.
func RunModelProbe(c *gin.Context) {
	id, ok := modelProbeIdParam(c, "id")
	if !ok {
		return
	}
	probe, err := model.GetModelProbeById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !service.StartModelProbeRound(probe, time.Now().Unix()) {
		common.ApiErrorMsg(c, "this probe is already running")
		return
	}
	common.ApiSuccess(c, nil)
}

// ListModelProbeRuns returns a probe's results from the last hours (default
// 24, at most 168), newest first, without their HTML.
func ListModelProbeRuns(c *gin.Context) {
	id, ok := modelProbeIdParam(c, "id")
	if !ok {
		return
	}
	hours, err := strconv.Atoi(c.DefaultQuery("hours", "24"))
	if err != nil || !inRange(hours, 1, 168) {
		hours = 24
	}
	since := time.Now().Add(-time.Duration(hours) * time.Hour).Unix()
	runs, err := model.GetModelProbeRuns(id, since)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, runs)
}

// GetModelProbeRunOutput returns a run's HTML, or its raw answer when no HTML
// could be extracted. The HTML is returned as JSON text and must only be
// rendered inside a sandboxed frame.
func GetModelProbeRunOutput(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("run_id"), 10, 64)
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid id")
		return
	}
	run, err := model.GetModelProbeRunById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"html": string(run.Html), "raw_text": string(run.RawText)})
}
