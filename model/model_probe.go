package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// ModelProbe is an admin-defined prompt that is sent to a set of models on a
// schedule so their output can be compared over time.
type ModelProbe struct {
	Id              int    `json:"id"`
	Name            string `json:"name" gorm:"size:128;not null"`
	Prompt          string `json:"prompt" gorm:"type:text"`
	Targets         string `json:"-" gorm:"type:text"`
	IntervalMinutes int    `json:"interval_minutes"`
	// WindowStart and WindowEnd are server-local "HH:MM". An end at or before
	// the start crosses midnight; equal values mean the whole day.
	WindowStart    string `json:"window_start" gorm:"size:5"`
	WindowEnd      string `json:"window_end" gorm:"size:5"`
	Concurrency    int    `json:"concurrency"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	MaxRetries     int    `json:"max_retries"`
	RetentionDays  int    `json:"retention_days"`
	Enabled        bool   `json:"enabled"`
	// LastRoundAt is the scheduled slot (unix seconds) of the latest round;
	// instances claim a round by advancing it with a compare-and-set.
	LastRoundAt int64 `json:"last_round_at" gorm:"bigint"`
	CreatedAt   int64 `json:"created_at" gorm:"bigint"`
	UpdatedAt   int64 `json:"updated_at" gorm:"bigint"`
}

// ModelProbeTarget is one model to probe, optionally pinned to a channel.
type ModelProbeTarget struct {
	Id              string `json:"id"`
	Model           string `json:"model"`
	ChannelId       *int   `json:"channel_id"`
	ReasoningEffort string `json:"reasoning_effort"`
	// ApiFormat is "responses", "gemini", or empty to pick by model name.
	ApiFormat string `json:"api_format"`
}

const (
	ModelProbeRunRunning        = "running"
	ModelProbeRunSuccess        = "success"
	ModelProbeRunRetriedSuccess = "retried_success"
	ModelProbeRunFailed         = "failed"
)

// ModelProbeRun is the result of one target in one round.
type ModelProbeRun struct {
	Id               int64    `json:"id"`
	ProbeId          int      `json:"probe_id" gorm:"index:idx_model_probe_runs_probe_round,priority:1"`
	RoundAt          int64    `json:"round_at" gorm:"bigint;index:idx_model_probe_runs_probe_round,priority:2"`
	TargetId         string   `json:"target_id" gorm:"size:64"`
	Model            string   `json:"model" gorm:"size:128"`
	ChannelId        int      `json:"channel_id"`
	ChannelName      string   `json:"channel_name" gorm:"size:255"`
	ReasoningEffort  string   `json:"reasoning_effort" gorm:"size:16"`
	ApiFormat        string   `json:"api_format" gorm:"size:16"`
	Status           string   `json:"status" gorm:"size:32"`
	Attempts         int      `json:"attempts"`
	LatencyMs        int64    `json:"latency_ms" gorm:"bigint"`
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	ReasoningTokens  int      `json:"reasoning_tokens"`
	Quota            int      `json:"quota"`
	Error            string   `json:"error" gorm:"type:text"`
	HasHtml          bool     `json:"has_html"`
	Html             LongText `json:"-"`
	RawText          LongText `json:"-"`
	CreatedAt        int64    `json:"created_at" gorm:"bigint"`
	UpdatedAt        int64    `json:"updated_at" gorm:"bigint"`
}

// modelProbeRunListColumns leaves the large HTML and raw output out of lists.
var modelProbeRunListColumns = []string{
	"id", "probe_id", "round_at", "target_id", "model", "channel_id", "channel_name",
	"reasoning_effort", "api_format", "status", "attempts", "latency_ms", "prompt_tokens",
	"completion_tokens", "reasoning_tokens", "quota", "error", "has_html",
	"created_at", "updated_at",
}

func (probe *ModelProbe) GetTargets() ([]ModelProbeTarget, error) {
	targets := make([]ModelProbeTarget, 0)
	if probe.Targets == "" {
		return targets, nil
	}
	err := common.UnmarshalJsonStr(probe.Targets, &targets)
	return targets, err
}

func (probe *ModelProbe) SetTargets(targets []ModelProbeTarget) error {
	data, err := common.Marshal(targets)
	if err != nil {
		return err
	}
	probe.Targets = string(data)
	return nil
}

func GetModelProbes() ([]*ModelProbe, error) {
	var probes []*ModelProbe
	err := DB.Order("id asc").Find(&probes).Error
	return probes, err
}

func GetModelProbeById(id int) (*ModelProbe, error) {
	var probe ModelProbe
	err := DB.First(&probe, "id = ?", id).Error
	return &probe, err
}

func CreateModelProbe(probe *ModelProbe) error {
	now := common.GetTimestamp()
	probe.CreatedAt = now
	probe.UpdatedAt = now
	return DB.Create(probe).Error
}

// UpdateModelProbe saves the editable fields; the schedule bookkeeping
// (LastRoundAt) is left to ClaimModelProbeRound.
func UpdateModelProbe(probe *ModelProbe) error {
	probe.UpdatedAt = common.GetTimestamp()
	return DB.Model(&ModelProbe{}).Where("id = ?", probe.Id).Updates(map[string]any{
		"name":             probe.Name,
		"prompt":           probe.Prompt,
		"targets":          probe.Targets,
		"interval_minutes": probe.IntervalMinutes,
		"window_start":     probe.WindowStart,
		"window_end":       probe.WindowEnd,
		"concurrency":      probe.Concurrency,
		"timeout_seconds":  probe.TimeoutSeconds,
		"max_retries":      probe.MaxRetries,
		"retention_days":   probe.RetentionDays,
		"enabled":          probe.Enabled,
		"updated_at":       probe.UpdatedAt,
	}).Error
}

// ClaimModelProbeRound advances LastRoundAt from previous to roundAt and
// reports whether this caller won, so only one instance runs each round.
func ClaimModelProbeRound(probeId int, previous int64, roundAt int64) (bool, error) {
	result := DB.Model(&ModelProbe{}).
		Where("id = ? AND last_round_at = ?", probeId, previous).
		Update("last_round_at", roundAt)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func CreateModelProbeRun(run *ModelProbeRun) error {
	now := common.GetTimestamp()
	run.CreatedAt = now
	run.UpdatedAt = now
	return DB.Create(run).Error
}

func SaveModelProbeRun(run *ModelProbeRun) error {
	run.UpdatedAt = common.GetTimestamp()
	return DB.Save(run).Error
}

// GetModelProbeRuns lists a probe's results since the given time, newest
// first, without their HTML.
func GetModelProbeRuns(probeId int, since int64) ([]*ModelProbeRun, error) {
	var runs []*ModelProbeRun
	err := DB.Select(modelProbeRunListColumns).
		Where("probe_id = ? AND round_at >= ?", probeId, since).
		Order("round_at desc, id desc").
		Find(&runs).Error
	return runs, err
}

func GetModelProbeRunById(id int64) (*ModelProbeRun, error) {
	var run ModelProbeRun
	err := DB.First(&run, "id = ?", id).Error
	return &run, err
}

// DeleteModelProbeRunsBefore removes a probe's results older than the cutoff.
func DeleteModelProbeRunsBefore(probeId int, cutoff int64) error {
	return DB.Where("probe_id = ? AND round_at < ?", probeId, cutoff).
		Delete(&ModelProbeRun{}).Error
}

// FailStaleModelProbeRuns marks runs left "running" by a crashed instance.
func FailStaleModelProbeRuns(before int64) error {
	return DB.Model(&ModelProbeRun{}).
		Where("status = ? AND updated_at < ?", ModelProbeRunRunning, before).
		Updates(map[string]any{
			"status":     ModelProbeRunFailed,
			"error":      "interrupted: the server restarted while this run was in progress",
			"updated_at": common.GetTimestamp(),
		}).Error
}

// GetModelProbeGroups lists the groups in which the model is enabled, limited
// to one channel when channelId is set.
func GetModelProbeGroups(modelName string, channelId *int) ([]string, error) {
	var groups []string
	query := DB.Model(&Ability{}).Where("model = ? AND enabled = ?", modelName, true)
	if channelId != nil {
		query = query.Where("channel_id = ?", *channelId)
	}
	err := query.Distinct(commonGroupCol).Pluck(commonGroupCol, &groups).Error
	return groups, err
}

// ModelProbeLogSummary totals the consume logs written for a run's requests.
type ModelProbeLogSummary struct {
	Found     bool
	Quota     int
	ChannelId int
}

// SummarizeModelProbeLogs sums quota over the given request ids and reports
// the channel of the most recent log, which is the channel that answered.
func SummarizeModelProbeLogs(requestIds []string) (ModelProbeLogSummary, error) {
	summary := ModelProbeLogSummary{}
	if len(requestIds) == 0 {
		return summary, nil
	}
	var logs []Log
	err := LOG_DB.Select("id", "quota", "channel_id", "request_id").
		Where("request_id IN ? AND type IN ?", requestIds, []int{LogTypeConsume, LogTypeError}).
		Order("id asc").
		Find(&logs).Error
	if err != nil {
		return summary, err
	}
	for _, log := range logs {
		summary.Found = true
		summary.Quota += log.Quota
		summary.ChannelId = log.ChannelId
	}
	return summary, nil
}

// ModelProbeTokenName names the internal token a probe uses for one group, so
// its requests are easy to find in the usage logs.
func ModelProbeTokenName(group string) string {
	return "模型巡检-" + group
}

// GetOrCreateModelProbeToken returns the admin's internal probe token for a
// group, creating an unlimited one on first use.
func GetOrCreateModelProbeToken(userId int, group string) (*Token, error) {
	name := ModelProbeTokenName(group)
	var token Token
	err := DB.Where("user_id = ? AND name = ? AND "+commonGroupCol+" = ?", userId, name, group).
		First(&token).Error
	if err == nil {
		return &token, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	key, err := common.GenerateKey()
	if err != nil {
		return nil, err
	}
	now := common.GetTimestamp()
	emptyIps := ""
	token = Token{
		UserId:         userId,
		Key:            key,
		Status:         common.TokenStatusEnabled,
		Name:           name,
		CreatedTime:    now,
		AccessedTime:   now,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
		AllowIps:       &emptyIps,
		Group:          group,
	}
	if err := token.Insert(); err != nil {
		return nil, err
	}
	return &token, nil
}

// GetRootUserId returns the root user's id; probes run on the root account.
func GetRootUserId() (int, error) {
	var user User
	err := DB.Select("id").Where("role = ?", common.RoleRootUser).First(&user).Error
	return user.Id, err
}
