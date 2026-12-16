package perfmetrics

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFailureReasonsHideUpstreamDetails(t *testing.T) {
	for _, tc := range []struct {
		name      string
		local     bool
		code      string
		errorType string
		status    int
		want      string
	}{
		{"gateway timeout", false, "", "", 504, FailureTimeout},
		{"timeout code", false, "request_timeout", "", 500, FailureTimeout},
		{"rate limit status", false, "", "", 429, FailureRateLimited},
		{"overloaded", false, "", "overloaded_error", 529, FailureRateLimited},
		{"upstream 5xx", false, "", "", 502, FailureUpstreamError},
		{"no channel on this site", true, "get_channel_failed", "", 503, FailureUnavailable},
		{"anything else", false, "weird", "", 403, FailureOther},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, reasonFromCode(tc.local, tc.code, tc.errorType, tc.status))
		})
	}
}

func TestUserBucketCountsSamplesPerUserAndDrains(t *testing.T) {
	userBuckets.Clear()
	t.Cleanup(userBuckets.Clear)

	recordUser(Sample{Model: "m", UserId: 7, ChannelId: 3, Success: true, LatencyMs: 1500, HasTtft: true, TtftMs: 400, OutputTokens: 100, GenerationMs: 2000})
	recordUser(Sample{Model: "m", UserId: 7, ChannelId: 3, Success: false, LatencyMs: 70000, FailureReason: FailureTimeout})
	recordUser(Sample{Model: "m", UserId: 0, Success: true, LatencyMs: 10}) // no user: not counted

	count := 0
	userBuckets.Range(func(rawKey, value any) bool {
		count++
		key := rawKey.(userBucketKey)
		assert.Equal(t, 7, key.userId)
		assert.Equal(t, 3, key.channelId)
		metric, failures := value.(*userBucket).drain()
		assert.Equal(t, int64(2), metric.RequestCount)
		assert.Equal(t, int64(1), metric.SuccessCount)
		assert.Equal(t, int64(71500), metric.TotalLatencyMs)
		assert.Equal(t, int64(1), metric.LatencyH1, "1.5s lands in the (1s, 2s] bucket")
		assert.Equal(t, int64(1), metric.LatencyH7, "70s lands in the (60s, 120s] bucket")
		assert.Equal(t, int64(1), metric.TtftH1, "400ms lands in the (300ms, 500ms] bucket")
		assert.Equal(t, int64(100), metric.OutputTokens)
		assert.Equal(t, map[string]int64{FailureTimeout: 1}, failures)
		again, _ := value.(*userBucket).drain()
		assert.Zero(t, again.RequestCount)
		return true
	})
	require.Equal(t, 1, count)
	assert.Len(t, model.UserPerfLatencyBoundsMs, 9)
}
