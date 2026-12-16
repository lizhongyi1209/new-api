package controller

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// Failure categories of the dashboard's failure section. The user_* ones are
// problems with the request itself and are not counted as failures.
const (
	failureModeration   = "moderation"
	failureNoOutput     = "no_output"
	failureRateLimited  = "rate_limited"
	failureTimeout      = "timeout"
	failureUnavailable  = "unavailable"
	failureUpstream     = "upstream_error"
	failureRejected     = "upstream_rejected"
	failureUpstreamCash = "upstream_quota"
	failureTask         = "task_failed"
	failureUserModel    = "user_model"
	failureUserParams   = "user_params"
	failureRowsReturned = 50
	// failureVariantsReturned bounds the messages listed under one reason.
	failureVariantsReturned = 20
)

var (
	failureStatusPrefix  = regexp.MustCompile(`^\s*status_code=(\d{3}),?\s*`)
	failureRequestId     = regexp.MustCompile(`\s*\(request id:[^)]*\)`)
	failureLongHex       = regexp.MustCompile(`\b[0-9a-fA-F-]{16,}\b`)
	failureLongDigits    = regexp.MustCompile(`\d{6,}`)
	failureSpaces        = regexp.MustCompile(`\s+`)
	failurePoliteTail    = regexp.MustCompile(`(?i)[\s,.;:!-]*(please\s+)?(retry|try again)(\s+(later|shortly|soon))?[^,;]*$|[\s,.;:!-]*sorry about that!?$`)
	failureGateway       = regexp.MustCompile(`(?i)(channel\s+)?gw-[0-9a-z]+:?\s*`)
	failureChannelRef    = regexp.MustCompile(`(?i)\bchannel\s*#?\d+\b|#\d+`)
	failureURL           = regexp.MustCompile(`(?i)https?://\S+`)
	failureDomain        = regexp.MustCompile(`(?i)\b[\w-]+(\.[\w-]+)*\.(com|cn|net|io|ai|org|dev|app|cloud)\b`)
	failureAccountPool   = regexp.MustCompile(`(?i)no available (\w+\s+)?accounts?\b[^,.;]*`)
	failureMoney         = regexp.MustCompile(`[¥$￥]\s?[\d.,…]+`)
	failureParamMessages = regexp.MustCompile(`(?i)must be|not supported|unsupported|invalid|is required|too large|exceeds|expected|does not support`)
)

type failureRow struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
	Status   int    `json:"status,omitempty"`
	Sample   string `json:"sample,omitempty"`
	// Variants are the row's distinct messages, most frequent first (reason
	// rows only).
	Variants    []*failureCount `json:"variants,omitempty"`
	Count       int64           `json:"count"`
	RefundQuota int64           `json:"refund_quota"`
	TopModel    string          `json:"top_model,omitempty"`
	TopCategory string          `json:"top_category,omitempty"`
	TopStatus   int             `json:"top_status,omitempty"`
	Users       int             `json:"users,omitempty"`
	LastAt      int64           `json:"last_at"`
	// LogType is the log type most of the row's records have, for the logs link.
	LogType int `json:"log_type"`

	users      map[int]struct{}
	models     map[string]int64
	reasons    map[string]int64
	variants   map[string]int64
	errorCount int64
}

type failureCount struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

type failurePoint struct {
	Ts    int64 `json:"ts"`
	Count int64 `json:"count"`
}

type failureData struct {
	Failures            int64           `json:"failures"`
	RefundQuota         int64           `json:"refund_quota"`
	PreviousRefundQuota int64           `json:"previous_refund_quota"`
	AffectedUsers       int             `json:"affected_users,omitempty"`
	TopModel            *failureCount   `json:"top_model,omitempty"`
	Hourly              []*failurePoint `json:"hourly"`
	Rows                []*failureRow   `json:"rows"`
	TotalRows           int             `json:"total_rows"`
	UserProblems        []*failureCount `json:"user_problems"`
}

// failureRecord is one failed call: an error log, or every refund log of one
// task.
type failureRecord struct {
	userId    int
	username  string
	tokenName string
	modelName string
	channelId int
	createdAt int64
	logType   int
	status    int
	category  string
	message   string
	refund    int64
}

// classifyFailure sorts a failure by its status code, error code and message.
func classifyFailure(status int, code, message string) string {
	text := strings.ToLower(code + " " + message)
	switch {
	case code == "model_not_found" || code == "get_channel_failed" ||
		strings.Contains(text, "no available channel for model") || strings.Contains(text, "does not exist"):
		return failureUserModel
	case strings.Contains(text, "not enough quota") || strings.Contains(text, "insufficient quota") ||
		strings.Contains(text, "insufficient balance") || strings.Contains(text, "quota is not enough"):
		return failureUpstreamCash
	case strings.Contains(text, "no image") || strings.Contains(text, "returned no") || strings.Contains(text, "max_tokens"):
		return failureNoOutput
	case code == "moderation_blocked" || status == 451 || strings.Contains(text, "safety") || strings.Contains(text, "sensitive") ||
		strings.Contains(text, "policy") || strings.Contains(text, "risk control") || strings.Contains(text, "prohibited") || strings.Contains(text, "blocked"):
		return failureModeration
	case status == 429 || strings.Contains(text, "rate limit") || strings.Contains(text, "rate_limit") || strings.Contains(text, "resource exhausted"):
		return failureRateLimited
	case status == 408 || status == 504 || status == 524 || strings.Contains(text, "timeout") || strings.Contains(text, "deadline") || strings.Contains(text, "took too long"):
		return failureTimeout
	case (status == 400 || status == 413 || status == 422) && !strings.Contains(text, "image gen failed") &&
		(strings.HasPrefix(code, "invalid_request") || code == "unsupported_value" || strings.HasPrefix(code, "err_request") || failureParamMessages.MatchString(message)):
		return failureUserParams
	case status == 502 || status == 503 || status == 520 || status == 521 || status == 522 || strings.Contains(text, "unavailable"):
		return failureUnavailable
	case status >= 500:
		return failureUpstream
	case status >= 400:
		return failureRejected
	}
	return failureTask
}

// normalizeFailureMessage strips request ids and other per-call details so
// that the same error groups together. clean also removes upstream and channel
// identifiers, for users who are not administrators.
func normalizeFailureMessage(message string, clean bool) (int, string) {
	message = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(message), "上游返回错误:"))
	status := 0
	if match := failureStatusPrefix.FindStringSubmatch(message); match != nil {
		status, _ = strconv.Atoi(match[1])
		message = message[len(match[0]):]
	}
	message = failureRequestId.ReplaceAllString(message, "")
	if clean {
		message = failureURL.ReplaceAllString(message, "")
		message = failureGateway.ReplaceAllString(message, "")
		message = failureChannelRef.ReplaceAllString(message, "")
		message = failureAccountPool.ReplaceAllString(message, "no upstream capacity available")
		message = failureDomain.ReplaceAllString(message, "")
		message = failureMoney.ReplaceAllString(message, "")
	}
	message = failureLongHex.ReplaceAllString(message, "…")
	message = failureLongDigits.ReplaceAllString(message, "…")
	message = strings.Trim(failureSpaces.ReplaceAllString(message, " "), " ,:;")
	message = strings.TrimRight(failurePoliteTail.ReplaceAllString(message, ""), " ,.;:!")
	if utf8.RuneCountInString(message) > 140 {
		message = string([]rune(message)[:140]) + "…"
	}
	return status, message
}

// failureRecords turns error and refund logs into failed calls; the refund logs
// of one task count once.
func failureRecords(logs []*model.Log, clean bool) []*failureRecord {
	records := make([]*failureRecord, 0, len(logs))
	tasks := map[string]*failureRecord{}
	for _, log := range logs {
		other := map[string]any{}
		_ = common.UnmarshalJsonStr(log.Other, &other)
		record := &failureRecord{
			userId: log.UserId, username: log.Username, tokenName: log.TokenName, modelName: log.ModelName,
			channelId: log.ChannelId, createdAt: log.CreatedAt, logType: log.Type,
		}
		code := ""
		raw := log.Content
		if log.Type == model.LogTypeRefund {
			record.refund = int64(log.Quota)
			if reason, ok := other["reason"].(string); ok && reason != "" {
				raw = reason
			}
			taskId, _ := other["task_id"].(string)
			if taskId != "" {
				if existing := tasks[taskId]; existing != nil {
					existing.refund += record.refund
					continue
				}
				tasks[taskId] = record
			}
		} else {
			code, _ = other["error_code"].(string)
			if status, ok := other["status_code"].(float64); ok {
				record.status = int(status)
			}
		}
		status, message := normalizeFailureMessage(raw, clean)
		if record.status == 0 {
			record.status = status
		}
		record.category = classifyFailure(record.status, code, message)
		// Users are not told about the site's upstream accounts.
		if clean && record.category == failureUpstreamCash {
			record.category, message = failureUnavailable, ""
		}
		record.message = message
		records = append(records, record)
	}
	return records
}

func (r *failureRow) add(record *failureRecord, reasonKey string) {
	r.Count++
	r.RefundQuota += record.refund
	r.users[record.userId] = struct{}{}
	r.models[record.modelName]++
	r.reasons[reasonKey]++
	r.variants[record.message]++
	if record.logType == model.LogTypeError {
		r.errorCount++
	}
	r.LastAt = max(r.LastAt, record.createdAt)
}

func topKey(counts map[string]int64) string {
	best, bestCount := "", int64(-1)
	for key, count := range counts {
		if count > bestCount || (count == bestCount && key < best) {
			best, bestCount = key, count
		}
	}
	return best
}

// buildFailures groups failed calls by dimension: reason, model, token, user
// or channel.
func buildFailures(records []*failureRecord, dim string, siteWide bool) (*failureData, error) {
	data := &failureData{Hourly: []*failurePoint{}, Rows: []*failureRow{}, UserProblems: []*failureCount{}}
	rows := map[string]*failureRow{}
	hourly := map[int64]int64{}
	users := map[int]struct{}{}
	models := map[string]int64{}
	userProblems := map[string]int64{}
	for _, record := range records {
		if record.category == failureUserModel || record.category == failureUserParams {
			userProblems[record.category]++
			continue
		}
		reasonKey := record.category + "|" + strconv.Itoa(record.status)
		data.Failures++
		data.RefundQuota += record.refund
		users[record.userId] = struct{}{}
		models[record.modelName]++
		hourly[record.createdAt-record.createdAt%3600]++

		key, name := reasonKey, ""
		switch dim {
		case "model":
			key, name = record.modelName, record.modelName
		case "token":
			key, name = record.tokenName, record.tokenName
		case "user":
			key, name = strconv.Itoa(record.userId), record.username
		case "channel":
			key, name = strconv.Itoa(record.channelId), ""
		}
		row := rows[key]
		if row == nil {
			row = &failureRow{Key: key, Name: name, users: map[int]struct{}{}, models: map[string]int64{}, reasons: map[string]int64{}, variants: map[string]int64{}}
			if dim == "reason" {
				row.Category, row.Status = record.category, record.status
			}
			rows[key] = row
		}
		row.add(record, reasonKey)
	}

	if siteWide {
		data.AffectedUsers = len(users)
	}
	if name := topKey(models); name != "" {
		data.TopModel = &failureCount{Key: name, Count: models[name]}
	}
	for ts, count := range hourly {
		data.Hourly = append(data.Hourly, &failurePoint{Ts: ts, Count: count})
	}
	slices.SortFunc(data.Hourly, func(a, b *failurePoint) int { return cmp.Compare(a.Ts, b.Ts) })
	for category, count := range userProblems {
		data.UserProblems = append(data.UserProblems, &failureCount{Key: category, Count: count})
	}
	slices.SortFunc(data.UserProblems, func(a, b *failureCount) int { return cmp.Compare(b.Count, a.Count) })

	list := make([]*failureRow, 0, len(rows))
	channelIds := []int{}
	for _, row := range rows {
		row.TopModel = topKey(row.models)
		if dim == "reason" {
			row.Sample = topKey(row.variants)
			for message, count := range row.variants {
				if message != "" {
					row.Variants = append(row.Variants, &failureCount{Key: message, Count: count})
				}
			}
			slices.SortFunc(row.Variants, func(a, b *failureCount) int {
				return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Key, b.Key))
			})
			if len(row.Variants) > failureVariantsReturned {
				row.Variants = row.Variants[:failureVariantsReturned]
			}
		} else {
			parts := strings.SplitN(topKey(row.reasons), "|", 2)
			row.TopCategory = parts[0]
			row.TopStatus, _ = strconv.Atoi(parts[1])
		}
		if siteWide {
			row.Users = len(row.users)
		}
		row.LogType = model.LogTypeRefund
		if row.errorCount*2 >= row.Count {
			row.LogType = model.LogTypeError
		}
		if dim == "channel" {
			id, _ := strconv.Atoi(row.Key)
			channelIds = append(channelIds, id)
		}
		list = append(list, row)
	}
	slices.SortFunc(list, func(a, b *failureRow) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(b.RefundQuota, a.RefundQuota), cmp.Compare(a.Key, b.Key))
	})
	data.TotalRows = len(list)
	if len(list) > failureRowsReturned {
		list = list[:failureRowsReturned]
	}
	if dim == "channel" {
		names, err := model.GetChannelNames(channelIds)
		if err != nil {
			return nil, err
		}
		for _, row := range list {
			id, _ := strconv.Atoi(row.Key)
			row.Name = "#" + row.Key
			if names[id] != "" {
				row.Name += " " + names[id]
			}
		}
	}
	data.Rows = list
	return data, nil
}

func respondFailures(c *gin.Context, userId int, siteWide bool) {
	r, ok := parseDashboardRange(c)
	if !ok {
		return
	}
	dim := c.DefaultQuery("dim", "reason")
	allowed := []string{"reason", "model", "token"}
	if siteWide {
		allowed = []string{"reason", "model", "user", "channel"}
	}
	if !slices.Contains(allowed, dim) {
		common.ApiErrorMsg(c, "invalid dim")
		return
	}
	logs, err := model.GetFailureLogs(userId, r.start, r.end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	data, err := buildFailures(failureRecords(logs, !siteWide), dim, siteWide)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	length := r.end - r.start
	data.PreviousRefundQuota, err = model.SumRefundQuota(userId, r.start-length-1, r.start-1)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetSelfFailures returns the signed-in user's failed calls and refunds, with
// upstream identifiers removed from the error messages.
func GetSelfFailures(c *gin.Context) {
	respondFailures(c, c.GetInt("id"), false)
}

// GetSiteFailures returns failed calls and refunds of the whole site, or of
// one user (user_id), with the original messages (administrators).
func GetSiteFailures(c *gin.Context) {
	userId, _ := strconv.Atoi(c.Query("user_id"))
	if userId < 0 {
		common.ApiErrorMsg(c, "invalid user_id")
		return
	}
	respondFailures(c, userId, true)
}
