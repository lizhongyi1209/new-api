package model

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Latency and first-token histograms of UserPerfMetric: a sample of d
// milliseconds counts in the first bucket whose bound is >= d, the last
// bucket holds everything slower. They let the dashboard estimate P90.
var (
	UserPerfLatencyBoundsMs = []int64{1000, 2000, 5000, 10000, 20000, 30000, 60000, 120000, 300000}
	UserPerfTtftBoundsMs    = []int64{300, 500, 1000, 2000, 3000, 5000, 10000, 20000, 30000}
)

// UserPerfMetric is one user's call performance for one model on one channel
// in one hour, counted like PerfMetric (business rejections and the user's own
// errors are not samples). Rows are added to, never rewritten, so every node
// can flush its own counts.
type UserPerfMetric struct {
	Id             int    `json:"id" gorm:"primaryKey"`
	UserId         int    `json:"user_id" gorm:"uniqueIndex:idx_user_perf_key,priority:1;index:idx_user_perf_user_bucket,priority:1"`
	ModelName      string `json:"model_name" gorm:"size:128;uniqueIndex:idx_user_perf_key,priority:2"`
	ChannelId      int    `json:"channel_id" gorm:"uniqueIndex:idx_user_perf_key,priority:3"`
	BucketTs       int64  `json:"bucket_ts" gorm:"uniqueIndex:idx_user_perf_key,priority:4;index:idx_user_perf_user_bucket,priority:2;index:idx_user_perf_bucket"`
	RequestCount   int64  `json:"request_count" gorm:"default:0"`
	SuccessCount   int64  `json:"success_count" gorm:"default:0"`
	TotalLatencyMs int64  `json:"total_latency_ms" gorm:"default:0"`
	TtftSumMs      int64  `json:"ttft_sum_ms" gorm:"default:0"`
	TtftCount      int64  `json:"ttft_count" gorm:"default:0"`
	OutputTokens   int64  `json:"output_tokens" gorm:"default:0"`
	GenerationMs   int64  `json:"generation_ms" gorm:"default:0"`
	LatencyH0      int64  `json:"-" gorm:"column:latency_h0;default:0"`
	LatencyH1      int64  `json:"-" gorm:"column:latency_h1;default:0"`
	LatencyH2      int64  `json:"-" gorm:"column:latency_h2;default:0"`
	LatencyH3      int64  `json:"-" gorm:"column:latency_h3;default:0"`
	LatencyH4      int64  `json:"-" gorm:"column:latency_h4;default:0"`
	LatencyH5      int64  `json:"-" gorm:"column:latency_h5;default:0"`
	LatencyH6      int64  `json:"-" gorm:"column:latency_h6;default:0"`
	LatencyH7      int64  `json:"-" gorm:"column:latency_h7;default:0"`
	LatencyH8      int64  `json:"-" gorm:"column:latency_h8;default:0"`
	LatencyH9      int64  `json:"-" gorm:"column:latency_h9;default:0"`
	TtftH0         int64  `json:"-" gorm:"column:ttft_h0;default:0"`
	TtftH1         int64  `json:"-" gorm:"column:ttft_h1;default:0"`
	TtftH2         int64  `json:"-" gorm:"column:ttft_h2;default:0"`
	TtftH3         int64  `json:"-" gorm:"column:ttft_h3;default:0"`
	TtftH4         int64  `json:"-" gorm:"column:ttft_h4;default:0"`
	TtftH5         int64  `json:"-" gorm:"column:ttft_h5;default:0"`
	TtftH6         int64  `json:"-" gorm:"column:ttft_h6;default:0"`
	TtftH7         int64  `json:"-" gorm:"column:ttft_h7;default:0"`
	TtftH8         int64  `json:"-" gorm:"column:ttft_h8;default:0"`
	TtftH9         int64  `json:"-" gorm:"column:ttft_h9;default:0"`
}

func (UserPerfMetric) TableName() string {
	return "user_perf_metrics"
}

// LatencyHist and TtftHist expose the histogram columns as slices.
func (m *UserPerfMetric) LatencyHist() []*int64 {
	return []*int64{&m.LatencyH0, &m.LatencyH1, &m.LatencyH2, &m.LatencyH3, &m.LatencyH4, &m.LatencyH5, &m.LatencyH6, &m.LatencyH7, &m.LatencyH8, &m.LatencyH9}
}

func (m *UserPerfMetric) TtftHist() []*int64 {
	return []*int64{&m.TtftH0, &m.TtftH1, &m.TtftH2, &m.TtftH3, &m.TtftH4, &m.TtftH5, &m.TtftH6, &m.TtftH7, &m.TtftH8, &m.TtftH9}
}

// UserPerfFailure counts one user's failed calls by reason, per model and
// hour. Reasons are coarse categories, never upstream messages.
type UserPerfFailure struct {
	Id        int    `json:"id" gorm:"primaryKey"`
	UserId    int    `json:"user_id" gorm:"uniqueIndex:idx_user_perf_failure_key,priority:1;index:idx_user_perf_failure_user_bucket,priority:1"`
	ModelName string `json:"model_name" gorm:"size:128;uniqueIndex:idx_user_perf_failure_key,priority:2"`
	Reason    string `json:"reason" gorm:"size:32;uniqueIndex:idx_user_perf_failure_key,priority:3"`
	BucketTs  int64  `json:"bucket_ts" gorm:"uniqueIndex:idx_user_perf_failure_key,priority:4;index:idx_user_perf_failure_user_bucket,priority:2;index:idx_user_perf_failure_bucket"`
	Count     int64  `json:"count" gorm:"default:0"`
}

func (UserPerfFailure) TableName() string {
	return "user_perf_failures"
}

func addColumn(table, column string, value int64) clause.Expr {
	return gorm.Expr(table+"."+column+" + ?", value)
}

// AddUserPerfMetric adds one flushed bucket to its row.
func AddUserPerfMetric(metric *UserPerfMetric) error {
	if metric == nil || metric.RequestCount == 0 {
		return nil
	}
	const table = "user_perf_metrics"
	updates := map[string]any{
		"request_count":    addColumn(table, "request_count", metric.RequestCount),
		"success_count":    addColumn(table, "success_count", metric.SuccessCount),
		"total_latency_ms": addColumn(table, "total_latency_ms", metric.TotalLatencyMs),
		"ttft_sum_ms":      addColumn(table, "ttft_sum_ms", metric.TtftSumMs),
		"ttft_count":       addColumn(table, "ttft_count", metric.TtftCount),
		"output_tokens":    addColumn(table, "output_tokens", metric.OutputTokens),
		"generation_ms":    addColumn(table, "generation_ms", metric.GenerationMs),
	}
	for i, value := range metric.LatencyHist() {
		column := "latency_h" + string(rune('0'+i))
		updates[column] = addColumn(table, column, *value)
	}
	for i, value := range metric.TtftHist() {
		column := "ttft_h" + string(rune('0'+i))
		updates[column] = addColumn(table, column, *value)
	}
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "model_name"}, {Name: "channel_id"}, {Name: "bucket_ts"}},
		DoUpdates: clause.Assignments(updates),
	}).Create(metric).Error
}

// AddUserPerfFailure adds failed calls of one reason to their row.
func AddUserPerfFailure(failure *UserPerfFailure) error {
	if failure == nil || failure.Count == 0 {
		return nil
	}
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "model_name"}, {Name: "reason"}, {Name: "bucket_ts"}},
		DoUpdates: clause.Assignments(map[string]any{"count": addColumn("user_perf_failures", "count", failure.Count)}),
	}).Create(failure).Error
}

// GetUserPerfMetrics lists the rows between two bucket starts, for one user
// or for every user when userId is 0.
func GetUserPerfMetrics(userId int, startTs, endTs int64) ([]UserPerfMetric, error) {
	var rows []UserPerfMetric
	query := DB.Where("bucket_ts >= ? AND bucket_ts <= ?", startTs, endTs)
	if userId > 0 {
		query = query.Where("user_id = ?", userId)
	}
	err := query.Find(&rows).Error
	return rows, err
}

// GetUserPerfFailures lists failure counts like GetUserPerfMetrics.
func GetUserPerfFailures(userId int, startTs, endTs int64) ([]UserPerfFailure, error) {
	var rows []UserPerfFailure
	query := DB.Where("bucket_ts >= ? AND bucket_ts <= ?", startTs, endTs)
	if userId > 0 {
		query = query.Where("user_id = ?", userId)
	}
	err := query.Find(&rows).Error
	return rows, err
}

// FirstUserPerfBucket returns when per-user statistics started (0 when none).
func FirstUserPerfBucket() (int64, error) {
	var first int64
	err := DB.Model(&UserPerfMetric{}).Select("COALESCE(MIN(bucket_ts), 0)").Scan(&first).Error
	return first, err
}

// DeleteUserPerfBefore drops rows older than the retention cutoff.
func DeleteUserPerfBefore(cutoff int64) error {
	if err := DB.Where("bucket_ts < ?", cutoff).Delete(&UserPerfMetric{}).Error; err != nil {
		return err
	}
	return DB.Where("bucket_ts < ?", cutoff).Delete(&UserPerfFailure{}).Error
}
