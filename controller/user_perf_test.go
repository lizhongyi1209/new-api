package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
)

func TestHistogramP90InterpolatesInsideTheBucket(t *testing.T) {
	var acc perfAccumulator
	// 10 calls: 8 at most 1s, 2 between 1s and 2s.
	acc.LatencyH0, acc.LatencyH1 = 8, 2
	acc.RequestCount, acc.SuccessCount, acc.TotalLatencyMs = 10, 9, 9000
	acc.OutputTokens, acc.GenerationMs = 500, 10000

	stats := acc.stats()
	assert.Equal(t, int64(1500), stats.P90LatencyMs, "the 9th call is halfway into (1s, 2s]")
	assert.Equal(t, int64(900), stats.AvgLatencyMs)
	assert.InDelta(t, 0.9, stats.SuccessRate, 1e-9)
	assert.Equal(t, int64(1), stats.Failures)
	assert.InDelta(t, 50, stats.Throughput, 1e-9)
	assert.Zero(t, stats.P90TtftMs, "no streamed calls")
}

func TestHistogramP90OfTheOpenBucketIsItsLowerBound(t *testing.T) {
	var acc perfAccumulator
	acc.LatencyH9 = 3
	assert.Equal(t, model.UserPerfLatencyBoundsMs[8], histogramP90(model.UserPerfLatencyBoundsMs, acc.LatencyHist()))
}

func TestDashboardTotalsSubtractRefundsAndSplitByKind(t *testing.T) {
	kinds := modelKinds{"claude-x": "text", "img-x": "image"}
	totals := dashboardTotalsOf([]*model.QuotaData{
		{ModelName: "claude-x", Count: 3, Quota: 1000, RefundQuota: 100, PromptTokens: 50, CompletionTokens: 20},
		{ModelName: "img-x", Count: 2, Quota: 600, RefundQuota: 0, PromptTokens: 999},
	}, kinds)
	assert.Equal(t, int64(1500), totals.Quota)
	assert.Equal(t, int64(100), totals.RefundQuota)
	assert.Equal(t, int64(5), totals.Count)
	assert.Equal(t, int64(900), totals.KindQuota["text"])
	assert.Equal(t, int64(600), totals.KindQuota["image"])
	assert.Equal(t, int64(50), totals.PromptTokens, "image tokens are not summed")
}

func TestTopSharesFoldsTheRestIntoOthers(t *testing.T) {
	shares := map[string]*dashboardShare{}
	for i := 0; i < 11; i++ {
		key := string(rune('a' + i))
		shares[key] = &dashboardShare{Key: key, Quota: int64(100 - i), Count: 1}
	}
	list := topShares(shares)
	assert.Len(t, list, dashboardTopShares+1)
	assert.Equal(t, "a", list[0].Key)
	others := list[dashboardTopShares]
	assert.Equal(t, 3, others.Others)
	assert.Equal(t, int64(92+91+90), others.Quota)
	assert.Equal(t, int64(3), others.Count)
}
