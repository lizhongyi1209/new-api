package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassifyFailure(t *testing.T) {
	cases := []struct {
		status  int
		code    string
		message string
		want    string
	}{
		{429, "429", "Resource exhausted. Please try again later.", failureRateLimited},
		{451, "451", "The request was blocked by the content safety filter.", failureModeration},
		{451, "", "upstream returned no image for this request, please retry", failureNoOutput},
		{400, "moderation_blocked", "Your request was rejected as a result of our safety system.", failureModeration},
		{524, "bad_response_status_code", "bad response status code 524", failureTimeout},
		{503, "unknown_error", "Database switchover; retry shortly", failureUnavailable},
		{500, "do_request_failed", "upstream error: do request failed", failureUpstream},
		{403, "bad_response_status_code", "bad response status code 403", failureRejected},
		{404, "model_not_found", "Model Doubao-Seed-2.0-pro does not exist", failureUserModel},
		{400, "400", "imageConfig.imageSize must be one of ('1K', '2K', '4K'), got '8K'", failureUserParams},
		{400, "400", "image gen failed: unknown (HTTP 400)", failureRejected},
		{0, "", "Failure to pass the risk control system", failureModeration},
		{0, "", "task failed, please retry", failureTask},
		{403, "bad_response_status_code", "Not enough quota for this request: pre-consume ¥3.2 required", failureUpstreamCash},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, classifyFailure(tc.status, tc.code, tc.message), tc.message)
	}
}

func TestNormalizeFailureMessageHidesUpstreamForUsers(t *testing.T) {
	raw := "上游返回错误: status_code=400, image gen failed: channel gw-7fe434: unknown (HTTP 400) (request id: 2026121614100435984)"

	status, admin := normalizeFailureMessage(raw, false)
	assert.Equal(t, 400, status)
	assert.Equal(t, "image gen failed: channel gw-7fe434: unknown (HTTP 400)", admin)

	status, user := normalizeFailureMessage(raw, true)
	assert.Equal(t, 400, status)
	assert.Equal(t, "image gen failed: unknown (HTTP 400)", user)

	_, pool := normalizeFailureMessage("status_code=503, No available Gemini accounts: no available accounts", true)
	assert.NotContains(t, pool, "Gemini")
	_, money := normalizeFailureMessage("status_code=403, remaining ¥0.12, ¥3.40 required", true)
	assert.NotContains(t, money, "¥")
	_, link := normalizeFailureMessage("status_code=429, Please refer to https://cloud.google.com/vertex-ai/docs for quota", true)
	assert.NotContains(t, link, "google")
}

func TestBuildFailuresCountsATaskOnceAndKeepsUserProblemsApart(t *testing.T) {
	logs := []*model.Log{
		{UserId: 1, Username: "a", ModelName: "kling-4.0", CreatedAt: 7300, Type: model.LogTypeRefund, Quota: 300,
			Other: `{"task_id":"t1","reason":"上游返回错误: status_code=504, Deadline exceeded."}`},
		{UserId: 1, Username: "a", ModelName: "kling-4.0", CreatedAt: 7200, Type: model.LogTypeRefund, Quota: 200,
			Other: `{"task_id":"t1","reason":"上游返回错误: status_code=504, Deadline exceeded."}`},
		{UserId: 2, Username: "b", ModelName: "gpt-image-2", CreatedAt: 3700, Type: model.LogTypeError,
			Content: "status_code=429, Rate limited (request id: abc)", Other: `{"status_code":429,"error_code":"429"}`},
		{UserId: 2, Username: "b", ModelName: "x", CreatedAt: 3600, Type: model.LogTypeError,
			Content: "status_code=404, Model x does not exist", Other: `{"status_code":404,"error_code":"model_not_found"}`},
	}

	data, err := buildFailures(failureRecords(logs, true), "reason", true)
	require.NoError(t, err)

	assert.Equal(t, int64(2), data.Failures)
	assert.Equal(t, int64(500), data.RefundQuota)
	assert.Equal(t, 2, data.AffectedUsers)
	require.Len(t, data.Rows, 2)
	assert.Equal(t, []*failureCount{{Key: failureUserModel, Count: 1}}, data.UserProblems)

	var timeout *failureRow
	for _, row := range data.Rows {
		if row.Category == failureTimeout {
			timeout = row
		}
	}
	require.NotNil(t, timeout)
	assert.Equal(t, int64(1), timeout.Count)
	assert.Equal(t, int64(500), timeout.RefundQuota)
	assert.Equal(t, 504, timeout.Status)
	assert.Equal(t, "kling-4.0", timeout.TopModel)
	assert.Equal(t, model.LogTypeRefund, timeout.LogType)
	assert.Equal(t, []*failurePoint{{Ts: 3600, Count: 1}, {Ts: 7200, Count: 1}}, data.Hourly)
}

func TestFailureReasonsMergeMessagesOfOneStatus(t *testing.T) {
	logs := []*model.Log{
		{UserId: 1, ModelName: "m", CreatedAt: 3600, Type: model.LogTypeError,
			Content: "status_code=503, Service temporarily unavailable", Other: `{"status_code":503}`},
		{UserId: 1, ModelName: "m", CreatedAt: 3601, Type: model.LogTypeError,
			Content: "status_code=503, Service temporarily unavailable, please retry", Other: `{"status_code":503}`},
		{UserId: 2, ModelName: "m", CreatedAt: 3602, Type: model.LogTypeError,
			Content: "status_code=503, Database switchover; retry shortly (request id: x)", Other: `{"status_code":503}`},
	}

	data, err := buildFailures(failureRecords(logs, false), "reason", true)
	require.NoError(t, err)

	require.Len(t, data.Rows, 1)
	row := data.Rows[0]
	assert.Equal(t, int64(3), row.Count)
	assert.Equal(t, "Service temporarily unavailable", row.Sample)
	assert.Equal(t, []*failureCount{
		{Key: "Service temporarily unavailable", Count: 2},
		{Key: "Database switchover", Count: 1},
	}, row.Variants)
}
