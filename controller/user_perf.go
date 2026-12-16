package controller

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

type perfStats struct {
	Requests     int64   `json:"requests"`
	Successes    int64   `json:"successes"`
	Failures     int64   `json:"failures"`
	SuccessRate  float64 `json:"success_rate"`
	AvgLatencyMs int64   `json:"avg_latency_ms"`
	P90LatencyMs int64   `json:"p90_latency_ms"`
	AvgTtftMs    int64   `json:"avg_ttft_ms"`
	P90TtftMs    int64   `json:"p90_ttft_ms"`
	TtftCount    int64   `json:"ttft_count"`
	// Throughput is output tokens per second of generation; 0 when unknown.
	Throughput float64 `json:"throughput"`
}

type perfModelStats struct {
	ModelName string `json:"model_name"`
	Kind      string `json:"kind"`
	perfStats
}

type perfChannelStats struct {
	ChannelId int    `json:"channel_id"`
	Name      string `json:"name"`
	perfStats
}

type perfFailureReason struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

type userPerfData struct {
	// Since is when per-user statistics started (0 before the first call).
	Since    int64                `json:"since"`
	Totals   perfStats            `json:"totals"`
	Models   []*perfModelStats    `json:"models"`
	Failures []*perfFailureReason `json:"failures"`
}

// perfAccumulator sums UserPerfMetric rows.
type perfAccumulator struct {
	model.UserPerfMetric
}

func (a *perfAccumulator) add(row *model.UserPerfMetric) {
	a.RequestCount += row.RequestCount
	a.SuccessCount += row.SuccessCount
	a.TotalLatencyMs += row.TotalLatencyMs
	a.TtftSumMs += row.TtftSumMs
	a.TtftCount += row.TtftCount
	a.OutputTokens += row.OutputTokens
	a.GenerationMs += row.GenerationMs
	for i, value := range row.LatencyHist() {
		*a.LatencyHist()[i] += *value
	}
	for i, value := range row.TtftHist() {
		*a.TtftHist()[i] += *value
	}
}

// histogramP90 estimates the 90th percentile from bucket counts, assuming
// samples are spread evenly inside a bucket. The open last bucket reports
// its lower bound.
func histogramP90(bounds []int64, hist []*int64) int64 {
	var total int64
	for _, count := range hist {
		total += *count
	}
	if total == 0 {
		return 0
	}
	target := float64(total) * 0.9
	var seen int64
	for i, count := range hist {
		if *count == 0 {
			continue
		}
		if float64(seen+*count) < target {
			seen += *count
			continue
		}
		if i >= len(bounds) {
			return bounds[len(bounds)-1]
		}
		lower := int64(0)
		if i > 0 {
			lower = bounds[i-1]
		}
		fraction := (target - float64(seen)) / float64(*count)
		return lower + int64(fraction*float64(bounds[i]-lower))
	}
	return bounds[len(bounds)-1]
}

func (a *perfAccumulator) stats() perfStats {
	stats := perfStats{
		Requests:  a.RequestCount,
		Successes: a.SuccessCount,
		Failures:  a.RequestCount - a.SuccessCount,
		TtftCount: a.TtftCount,
	}
	if a.RequestCount > 0 {
		stats.SuccessRate = float64(a.SuccessCount) / float64(a.RequestCount)
		stats.AvgLatencyMs = a.TotalLatencyMs / a.RequestCount
		stats.P90LatencyMs = histogramP90(model.UserPerfLatencyBoundsMs, a.LatencyHist())
	}
	if a.TtftCount > 0 {
		stats.AvgTtftMs = a.TtftSumMs / a.TtftCount
		stats.P90TtftMs = histogramP90(model.UserPerfTtftBoundsMs, a.TtftHist())
	}
	if a.GenerationMs > 0 {
		stats.Throughput = float64(a.OutputTokens) * 1000 / float64(a.GenerationMs)
	}
	return stats
}

// perfRange reads the time range; buckets are hourly, so the start is
// rounded down to its hour.
func perfRange(c *gin.Context) (int64, int64, string, bool) {
	start, end, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return 0, 0, "", false
	}
	if _, err := limitLogTimeRange(start, end); err != nil {
		common.ApiError(c, err)
		return 0, 0, "", false
	}
	category := c.Query("category")
	switch category {
	case "", "all", "text", "image", "video":
	default:
		common.ApiErrorMsg(c, "invalid category")
		return 0, 0, "", false
	}
	if category == "all" {
		category = ""
	}
	return start - start%3600, end, category, true
}

func respondUserPerf(c *gin.Context, userId int) {
	start, end, category, ok := perfRange(c)
	if !ok {
		return
	}
	rows, err := model.GetUserPerfMetrics(userId, start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	failureRows, err := model.GetUserPerfFailures(userId, start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	since, err := model.FirstUserPerfBucket()
	if err != nil {
		common.ApiError(c, err)
		return
	}

	kinds := modelKinds{}
	var total perfAccumulator
	models := map[string]*perfAccumulator{}
	for i := range rows {
		row := &rows[i]
		kind := kinds.of(row.ModelName)
		if category != "" && kind != category {
			continue
		}
		total.add(row)
		acc := models[row.ModelName]
		if acc == nil {
			acc = &perfAccumulator{}
			models[row.ModelName] = acc
		}
		acc.add(row)
	}
	reasons := map[string]int64{}
	for _, row := range failureRows {
		if category != "" && kinds.of(row.ModelName) != category {
			continue
		}
		reasons[row.Reason] += row.Count
	}

	data := &userPerfData{Since: since, Totals: total.stats(), Models: make([]*perfModelStats, 0, len(models)), Failures: make([]*perfFailureReason, 0, len(reasons))}
	for name, acc := range models {
		data.Models = append(data.Models, &perfModelStats{ModelName: name, Kind: kinds.of(name), perfStats: acc.stats()})
	}
	slices.SortFunc(data.Models, func(a, b *perfModelStats) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.ModelName, b.ModelName))
	})
	for reason, count := range reasons {
		data.Failures = append(data.Failures, &perfFailureReason{Reason: reason, Count: count})
	}
	slices.SortFunc(data.Failures, func(a, b *perfFailureReason) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Reason, b.Reason))
	})
	common.ApiSuccess(c, data)
}

// GetSelfPerf returns the signed-in user's call performance. It never names
// channels or upstreams.
func GetSelfPerf(c *gin.Context) {
	respondUserPerf(c, c.GetInt("id"))
}

// GetUserPerf returns one user's call performance (user_id), or the whole
// site's when user_id is empty (administrators).
func GetUserPerf(c *gin.Context) {
	userId, _ := strconv.Atoi(c.Query("user_id"))
	if userId < 0 {
		common.ApiErrorMsg(c, "invalid user_id")
		return
	}
	respondUserPerf(c, userId)
}

// GetChannelPerf returns call performance per channel, busiest first
// (administrators).
func GetChannelPerf(c *gin.Context) {
	start, end, category, ok := perfRange(c)
	if !ok {
		return
	}
	rows, err := model.GetUserPerfMetrics(0, start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	kinds := modelKinds{}
	channels := map[int]*perfAccumulator{}
	for i := range rows {
		row := &rows[i]
		if category != "" && kinds.of(row.ModelName) != category {
			continue
		}
		acc := channels[row.ChannelId]
		if acc == nil {
			acc = &perfAccumulator{}
			channels[row.ChannelId] = acc
		}
		acc.add(row)
	}
	ids := make([]int, 0, len(channels))
	for id := range channels {
		ids = append(ids, id)
	}
	names, err := model.GetChannelNames(ids)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	list := make([]*perfChannelStats, 0, len(channels))
	for id, acc := range channels {
		list = append(list, &perfChannelStats{ChannelId: id, Name: names[id], perfStats: acc.stats()})
	}
	slices.SortFunc(list, func(a, b *perfChannelStats) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.ChannelId, b.ChannelId))
	})
	common.ApiSuccess(c, list)
}
