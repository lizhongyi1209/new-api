package perfmetrics

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
)

// Failure reasons shown to users. They never carry upstream or channel
// details.
const (
	FailureTimeout       = "timeout"
	FailureRateLimited   = "rate_limited"
	FailureUpstreamError = "upstream_error"
	FailureInterrupted   = "stream_interrupted"
	FailureUnavailable   = "unavailable"
	FailureTaskFailed    = "task_failed"
	FailureOther         = "other"
)

type userBucketKey struct {
	userId    int
	model     string
	channelId int
	bucketTs  int64
}

// userBucket accumulates one user's samples for a model, channel and hour
// until the next flush.
type userBucket struct {
	mu       sync.Mutex
	metric   model.UserPerfMetric
	failures map[string]int64
}

var userBuckets sync.Map

// histogramIndex returns the bucket of value for the given bounds.
func histogramIndex(bounds []int64, value int64) int {
	for i, bound := range bounds {
		if value <= bound {
			return i
		}
	}
	return len(bounds)
}

func recordUser(sample Sample) {
	if sample.UserId <= 0 || sample.Model == "" {
		return
	}
	key := userBucketKey{
		userId:    sample.UserId,
		model:     sample.Model,
		channelId: sample.ChannelId,
		bucketTs:  bucketStart(time.Now().Unix()),
	}
	value, _ := userBuckets.LoadOrStore(key, &userBucket{})
	bucket := value.(*userBucket)
	bucket.mu.Lock()
	defer bucket.mu.Unlock()
	m := &bucket.metric
	m.RequestCount++
	if sample.Success {
		m.SuccessCount++
	} else {
		if bucket.failures == nil {
			bucket.failures = map[string]int64{}
		}
		reason := sample.FailureReason
		if reason == "" {
			reason = FailureOther
		}
		bucket.failures[reason]++
	}
	if sample.LatencyMs > 0 {
		m.TotalLatencyMs += sample.LatencyMs
		*m.LatencyHist()[histogramIndex(model.UserPerfLatencyBoundsMs, sample.LatencyMs)]++
	}
	if sample.HasTtft && sample.TtftMs >= 0 {
		m.TtftSumMs += sample.TtftMs
		m.TtftCount++
		*m.TtftHist()[histogramIndex(model.UserPerfTtftBoundsMs, sample.TtftMs)]++
	}
	if sample.OutputTokens > 0 && sample.GenerationMs > 0 {
		m.OutputTokens += sample.OutputTokens
		m.GenerationMs += sample.GenerationMs
	}
}

// drain takes the bucket's counts and leaves it empty.
func (b *userBucket) drain() (model.UserPerfMetric, map[string]int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	metric, failures := b.metric, b.failures
	b.metric, b.failures = model.UserPerfMetric{}, nil
	return metric, failures
}

// restore puts counts back after a failed flush.
func (b *userBucket) restore(metric model.UserPerfMetric, failures map[string]int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := &b.metric
	m.RequestCount += metric.RequestCount
	m.SuccessCount += metric.SuccessCount
	m.TotalLatencyMs += metric.TotalLatencyMs
	m.TtftSumMs += metric.TtftSumMs
	m.TtftCount += metric.TtftCount
	m.OutputTokens += metric.OutputTokens
	m.GenerationMs += metric.GenerationMs
	for i, value := range metric.LatencyHist() {
		*m.LatencyHist()[i] += *value
	}
	for i, value := range metric.TtftHist() {
		*m.TtftHist()[i] += *value
	}
	for reason, count := range failures {
		if b.failures == nil {
			b.failures = map[string]int64{}
		}
		b.failures[reason] += count
	}
}

// flushUserBuckets writes every bucket, the current hour included, so the
// dashboard is at most one flush interval behind on every node.
func flushUserBuckets() {
	currentBucket := bucketStart(time.Now().Unix())
	userBuckets.Range(func(rawKey, value any) bool {
		key := rawKey.(userBucketKey)
		bucket := value.(*userBucket)
		metric, failures := bucket.drain()
		if metric.RequestCount == 0 {
			if key.bucketTs < currentBucket {
				userBuckets.Delete(rawKey)
			}
			return true
		}
		metric.UserId, metric.ModelName, metric.ChannelId, metric.BucketTs = key.userId, key.model, key.channelId, key.bucketTs
		if err := model.AddUserPerfMetric(&metric); err != nil {
			bucket.restore(metric, failures)
			common.SysError(common.LogText("failed to flush user perf metric user=%d model=%s: %s", key.userId, key.model, err.Error()))
			return true
		}
		for reason, count := range failures {
			err := model.AddUserPerfFailure(&model.UserPerfFailure{
				UserId: key.userId, ModelName: key.model, Reason: reason, BucketTs: key.bucketTs, Count: count,
			})
			if err != nil {
				common.SysError(common.LogText("failed to flush user perf failures user=%d model=%s: %s", key.userId, key.model, err.Error()))
			}
		}
		return true
	})
}

// relayFailureReason sorts a failed relay into one of the reasons above.
func relayFailureReason(ctx context.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) string {
	stream := info.StreamStatus.OutcomeSnapshot()
	if info.StreamStatus != nil && errors.Is(info.StreamStatus.EndError, context.DeadlineExceeded) {
		return FailureTimeout
	}
	if stream.EndReason == relaycommon.StreamEndReasonTimeout {
		return FailureTimeout
	}
	if apiErr == nil {
		if stream.Response == relaycommon.ResponseOutcomeFailed {
			return reasonFromCode(false, stream.ErrorCode, stream.ErrorType, stream.ErrorStatus)
		}
		return FailureInterrupted
	}
	if errors.Is(apiErr, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return FailureTimeout
	}
	root := rootAPIError(apiErr)
	local := root.GetErrorType() == types.ErrorTypeNewAPIError
	return reasonFromCode(local, string(root.GetErrorCode()), root.ToOpenAIError().Type, root.StatusCode)
}

func reasonFromCode(local bool, code, errorType string, status int) string {
	code, errorType = strings.ToLower(code), strings.ToLower(errorType)
	text := code + " " + errorType
	switch {
	case status == 408 || status == 504 || strings.Contains(text, "timeout"):
		return FailureTimeout
	case status == 429 || strings.Contains(text, "rate_limit") || strings.Contains(text, "quota_exceeded") ||
		strings.Contains(text, "resource_exhausted") || strings.Contains(text, "overloaded"):
		return FailureRateLimited
	case local:
		// The site itself could not serve the call, e.g. no channel available.
		return FailureUnavailable
	case status >= 500 || strings.Contains(text, "server_error") || strings.Contains(text, "unavailable") ||
		strings.Contains(text, "internal_error"):
		return FailureUpstreamError
	}
	return FailureOther
}
