package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// BuildTaskRequestSnapshot builds the sanitized request snapshot shared by the
// task record and consume log. Media bodies and provider credentials are never
// copied into the snapshot.
func BuildTaskRequestSnapshot(c *gin.Context, info *relaycommon.RelayInfo) *model.TaskRequestSnapshot {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil
	}
	modelName := info.OriginModelName
	if modelName == "" {
		modelName = req.Model
	}
	duration := req.Duration
	if duration == 0 && req.Seconds != "" {
		duration, _ = strconv.Atoi(req.Seconds)
	}
	requestedResolution := req.Resolution
	effectiveResolution := req.EffectiveResolution
	if resolution, ok := req.Metadata["resolution"].(string); ok {
		resolution = strings.TrimSpace(resolution)
		if requestedResolution == "" {
			requestedResolution = resolution
		}
		if effectiveResolution == "" {
			effectiveResolution = resolution
		}
	}
	if settings, ok := req.Metadata["settings"].(map[string]interface{}); ok {
		if resolution, ok := settings["resolution"].(string); ok {
			if requestedResolution == "" {
				requestedResolution = resolution
			}
			if effectiveResolution == "" {
				effectiveResolution = resolution
			}
		}
	}
	imageCount := req.ImageCount
	if imageCount == 0 {
		imageCount = len(req.Images) + len(req.ImageList)
		for _, image := range []string{req.Image, req.ImageUrl, req.ImageTail} {
			if image != "" {
				imageCount++
			}
		}
	}
	return &model.TaskRequestSnapshot{
		SchemaVersion:       1,
		Model:               modelName,
		Action:              info.Action,
		Prompt:              req.Prompt,
		Mode:                req.Mode,
		Size:                req.Size,
		Duration:            duration,
		AspectRatio:         req.AspectRatio,
		ResolutionRequested: requestedResolution,
		ResolutionEffective: effectiveResolution,
		ResolutionDefaulted: req.ResolutionDefaulted,
		ImageCount:          imageCount,
		ReferenceImageCount: req.ReferenceImageCount,
		ReferenceAudioCount: req.ReferenceAudioCount,
		HasVideo:            req.HasVideo,
	}
}

func sanitizeTaskAuditValue(current any) any {
	switch typed := current.(type) {
	case map[string]any:
		cleaned := make(map[string]any, len(typed))
		for key, item := range typed {
			normalizedKey := strings.ToLower(key)
			if normalizedKey == "authorization" || normalizedKey == "api_key" ||
				normalizedKey == "access_token" || normalizedKey == "refresh_token" ||
				normalizedKey == "password" || normalizedKey == "secret" ||
				strings.HasSuffix(normalizedKey, "_api_key") {
				cleaned[key] = "[redacted]"
				continue
			}
			cleaned[key] = sanitizeTaskAuditValue(item)
		}
		return cleaned
	case []any:
		cleaned := make([]any, len(typed))
		for i := range typed {
			cleaned[i] = sanitizeTaskAuditValue(typed[i])
		}
		return cleaned
	case string:
		if strings.Contains(typed, ";base64,") || len(typed) > 16*1024 {
			return fmt.Sprintf("[omitted %d bytes]", len(typed))
		}
	}
	return current
}

// SanitizeTaskAuditResponse keeps an administrator-readable upstream response
// while removing credentials and oversized media payloads.
func SanitizeTaskAuditResponse(body []byte) json.RawMessage {
	if len(body) == 0 {
		return nil
	}
	var value any
	if err := common.Unmarshal(body, &value); err != nil {
		preview := string(body)
		if len(preview) > 16*1024 {
			preview = preview[:16*1024] + fmt.Sprintf("...[omitted %d bytes]", len(body)-16*1024)
		}
		result, _ := common.Marshal(map[string]any{"non_json_response": preview})
		return result
	}
	result, err := common.Marshal(sanitizeTaskAuditValue(value))
	if err != nil {
		return nil
	}
	if len(result) > 128*1024 {
		result, _ = common.Marshal(map[string]any{
			"response_omitted": true,
			"original_bytes":   len(body),
		})
	}
	return result
}

// LogTaskConsumption 记录任务消费日志和统计信息（仅记录，不涉及实际扣费）。
// 实际扣费已由 BillingSession（PreConsumeBilling + SettleBilling）完成。
func LogTaskConsumption(c *gin.Context, info *relaycommon.RelayInfo, taskID string, tasks ...*model.Task) int {
	tokenName := c.GetString("token_name")
	logContent := []*common.Message{common.NewMessage("Action {{action}}", map[string]any{"action": info.Action})}
	var task *model.Task
	if len(tasks) > 0 {
		task = tasks[0]
	}
	// 支持任务仅按次计费
	perCallBilling := common.StringsContains(constant.TaskPricePatches, info.OriginModelName) || info.PriceData.UsePrice
	if perCallBilling {
		logContent = append(logContent, common.NewMessage("Billed per request"))
	} else {
		var contents []string
		if len(info.PriceData.OtherRatios()) > 0 {
			keys := make([]string, 0, len(info.PriceData.OtherRatios()))
			for key := range info.PriceData.OtherRatios() {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				contents = append(contents, fmt.Sprintf("%s: %.2f", key, info.PriceData.OtherRatios()[key]))
			}
		}
		if snapshot := info.TieredBillingSnapshot; snapshot != nil && len(snapshot.UsageFacts) > 0 {
			keys := make([]string, 0, len(snapshot.UsageFacts))
			for key := range snapshot.UsageFacts {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				contents = append(contents, fmt.Sprintf("%s: %v", key, snapshot.UsageFacts[key]))
			}
		}
		if len(contents) > 0 {
			logContent = append(logContent, common.NewMessage("Billing parameters: {{params}}", map[string]any{"params": strings.Join(contents, ", ")}))
		}
	}
	requestSnapshot := BuildTaskRequestSnapshot(c, info)
	otherRatios := make(map[string]float64, len(info.PriceData.OtherRatios()))
	priceLabel := "model_price"
	priceValue := info.PriceData.ModelPrice
	if !perCallBilling && priceValue == 0 {
		priceLabel = "model_ratio"
		priceValue = info.PriceData.ModelRatio
	}
	formulaParts := []string{
		priceLabel + "(" + strconv.FormatFloat(priceValue, 'g', -1, 64) + ")",
		"group_ratio(" + strconv.FormatFloat(info.PriceData.GroupRatioInfo.GroupRatio, 'g', -1, 64) + ")",
	}
	ratioKeys := make([]string, 0, len(info.PriceData.OtherRatios()))
	for key, ratio := range info.PriceData.OtherRatios() {
		otherRatios[key] = ratio
		ratioKeys = append(ratioKeys, key)
	}
	sort.Strings(ratioKeys)
	for _, key := range ratioKeys {
		formulaParts = append(formulaParts, key+"("+strconv.FormatFloat(otherRatios[key], 'g', -1, 64)+")")
	}
	other := map[string]interface{}{
		"task_log_schema_version": 1,
		"is_task":                 true,
		"task_id":                 taskID,
		"task_status":             string(model.TaskStatusSubmitted),
		"request_path":            c.Request.URL.Path,
		"request_params":          requestSnapshot,
		"model_price":             info.PriceData.ModelPrice,
		"group_ratio":             info.PriceData.GroupRatioInfo.GroupRatio,
		"billing_source":          info.BillingSource,
		"user_group":              info.UserGroup,
		"using_group":             info.UsingGroup,
		"per_call_billing":        perCallBilling,
		"billing": map[string]interface{}{
			"model_price":      info.PriceData.ModelPrice,
			"model_ratio":      info.PriceData.ModelRatio,
			"group_ratio":      info.PriceData.GroupRatioInfo.GroupRatio,
			"other_ratios":     otherRatios,
			"formula":          strings.Join(formulaParts, " × "),
			"quota":            info.PriceData.Quota,
			"per_call_billing": perCallBilling,
		},
	}
	if reason := strings.TrimSpace(info.TaskBillingFallbackReason); reason != "" {
		if len(reason) > 512 {
			reason = reason[:512]
		}
		other["admin_info"] = map[string]interface{}{
			"billing_fallback": map[string]interface{}{
				"from":   billing_setting.BillingModeTieredExpr,
				"to":     "legacy_ratio",
				"phase":  "submission",
				"reason": reason,
			},
		}
	}
	if task != nil {
		other["task_status"] = string(task.Status)
		if taskDeliveredInline(c, task) {
			other["task_sync"] = true
		}
		if task.PrivateData.ResultDiscarded {
			other["result_discarded"] = true
		}
	} else if taskDeliveredInline(c, nil) {
		other["task_sync"] = true
	}
	if info.PriceData.ModelRatio > 0 {
		other["model_ratio"] = info.PriceData.ModelRatio
	}
	for key, value := range GroupModelRatioLogFields(info.PriceData.GroupRatioInfo) {
		other[key] = value
		other["billing"].(map[string]interface{})[key] = value
	}
	if info.PriceData.GroupRatioInfo.HasSpecialRatio {
		other["user_group_ratio"] = info.PriceData.GroupRatioInfo.GroupSpecialRatio
		billing := other["billing"].(map[string]interface{})
		billing["user_group_ratio"] = info.PriceData.GroupRatioInfo.GroupSpecialRatio
	}
	if info.IsModelMapped {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = info.UpstreamModelName
	}
	if info.TieredBillingSnapshot != nil {
		other["billing_mode"] = "tiered_expr"
		other["expr_b64"] = base64.StdEncoding.EncodeToString([]byte(info.TieredBillingSnapshot.ExprString))
		other["matched_tier"] = info.TieredBillingSnapshot.EstimatedTier
		if len(info.TieredBillingSnapshot.UsageFacts) > 0 {
			other["usage_facts"] = info.TieredBillingSnapshot.UsageFacts
		}
		if len(info.TieredBillingSnapshot.UsageSchema) > 0 {
			other["usage_schema"] = info.TieredBillingSnapshot.UsageSchema
		}
	}
	if info.VideoBilling != nil {
		videoBilling := *info.VideoBilling
		if info.PriceData.GroupRatioInfo.GroupRatio > 0 {
			videoBilling.GroupRatio = info.PriceData.GroupRatioInfo.GroupRatio
		}
		videoBilling.FinalCost = videoBilling.ProviderCost * videoBilling.GroupRatio
		videoBilling.PreConsumedQuota = info.PriceData.Quota
		videoBilling.FinalQuota = info.PriceData.Quota
		info.VideoBilling = &videoBilling
		other["billing_mode"] = videoBilling.BillingMode
		other["video_billing"] = &videoBilling
	}
	// Keep legacy top-level fields during the schema transition.
	if req, err := relaycommon.GetTaskRequest(c); err == nil {
		other["prompt"] = req.Prompt
		other["mode"] = req.Mode
		other["size"] = req.Size
		other["duration"] = req.Duration
		other["aspect_ratio"] = req.AspectRatio
		other["resolution"] = req.Resolution
		other["effective_resolution"] = req.EffectiveResolution
		other["resolution_defaulted"] = req.ResolutionDefaulted
		if settings, ok := req.Metadata["settings"].(map[string]interface{}); ok {
			for _, key := range []string{"character_orientation", "resolution"} {
				if value, exists := settings[key]; exists {
					other[key] = value
				}
			}
			if value, exists := settings["audio"]; exists {
				other["video_audio"] = value
			}
		}
	}
	attachQuotaSaturation(c, info, other)
	// What the request plugins did: the steps are admin-only, the record of
	// changes is shown to the user too.
	if len(info.RequestPluginSteps) > 0 {
		admin, _ := other["admin_info"].(map[string]interface{})
		if admin == nil {
			admin = map[string]interface{}{}
			other["admin_info"] = admin
		}
		admin["request_plugins"] = info.RequestPluginSteps
	}
	if len(info.RequestPluginRecord) > 0 {
		other["request_plugins"] = relaycommon.CapRequestPluginRecord(slices.Clone(info.RequestPluginRecord))
	}
	AppendTaskPluginAuditFields(c, other)
	logOther := model.NewLogOther()
	logOther.MergePublic(other)
	if admin, ok := other["admin_info"].(map[string]interface{}); ok {
		logOther.MergeAdmin(admin)
	}
	if root, ok := other["root_info"].(map[string]interface{}); ok {
		logOther.MergeRoot(root)
	}
	AppendClientRequestAuditInfo(c, logOther)
	appendTaskLogInfo(task, logOther)
	upstreamTaskID := ""
	if task != nil {
		upstreamTaskID = task.GetUpstreamTaskID()
	}
	submitLogID := model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		ChannelId:         info.ChannelId,
		UpstreamRequestID: upstreamTaskID,
		ModelName:         info.OriginModelName,
		TokenName:         tokenName,
		Quota:             info.PriceData.Quota,
		Content:           logContent,
		TokenId:           info.TokenId,
		Group:             info.UsingGroup,
		Other:             logOther,
	})
	model.UpdateUserUsedQuotaAndRequestCount(info.UserId, info.PriceData.Quota)
	model.UpdateChannelUsedQuota(info.ChannelId, info.PriceData.Quota)
	return submitLogID
}

// ---------------------------------------------------------------------------
// 异步任务计费辅助函数
// ---------------------------------------------------------------------------

// taskUseTimeSeconds 计算任务实际耗时（秒），用于结算时回填消费日志的 use_time。
// 优先用 finish-submit；缺 finish_time 时退回到 finish-start，均不可用则返回 0。
func taskUseTimeSeconds(task *model.Task) int {
	if task.FinishTime <= 0 {
		return 0
	}
	base := task.SubmitTime
	if base <= 0 {
		base = task.StartTime
	}
	if base <= 0 || task.FinishTime < base {
		return 0
	}
	return int(task.FinishTime - base)
}

// FinalizeTaskConsumptionLog closes the consume-log lifecycle for a terminal
// async task, including per-call tasks that do not have token-based settlement.
func FinalizeTaskConsumptionLog(task *model.Task, chargedQuota int, refundedQuota int, refundStatus string, taskResult *relaycommon.TaskInfo) {
	if task.PrivateData.SubmitLogID <= 0 {
		return
	}
	promptTokens := 0
	completionTokens := 0
	if taskResult != nil {
		promptTokens = taskResult.PromptTokens
		completionTokens = taskResult.CompletionTokens
		if promptTokens == 0 && taskResult.TotalTokens >= completionTokens {
			promptTokens = taskResult.TotalTokens - completionTokens
		}
	}
	netQuota := chargedQuota - refundedQuota
	if netQuota < 0 {
		netQuota = 0
	}
	lifecycle := map[string]interface{}{
		"status":                  string(task.Status),
		"finished_at":             task.FinishTime,
		"use_time_seconds":        taskUseTimeSeconds(task),
		"response_body_available": len(task.Data) > 0,
		"charged_quota":           chargedQuota,
		"refunded_quota":          refundedQuota,
		"net_quota":               netQuota,
		"refund_status":           refundStatus,
	}
	otherUpdates := map[string]interface{}{
		"task_id":                 task.TaskID,
		"task_status":             string(task.Status),
		"finished_at":             task.FinishTime,
		"use_time_seconds":        taskUseTimeSeconds(task),
		"response_body_available": len(task.Data) > 0,
		"charged_quota":           chargedQuota,
		"refunded_quota":          refundedQuota,
		"net_quota":               netQuota,
		"refund_status":           refundStatus,
		"prompt_tokens":           promptTokens,
		"completion_tokens":       completionTokens,
		"task_lifecycle":          lifecycle,
	}
	if taskResult != nil && taskResult.VideoBilling != nil {
		taskResult.VideoBilling.FinalQuota = chargedQuota
		taskResult.VideoBilling.SettlementDeltaQuota = chargedQuota - taskResult.VideoBilling.PreConsumedQuota
		otherUpdates["billing_mode"] = taskResult.VideoBilling.BillingMode
		otherUpdates["video_billing"] = taskResult.VideoBilling
	}
	if task.PrivateData.VideoTiming != nil {
		otherUpdates["admin_info"] = map[string]interface{}{"video_timing": task.PrivateData.VideoTiming}
	}
	model.UpdateConsumeLogQuotaAndOther(task.PrivateData.SubmitLogID, chargedQuota, otherUpdates)
}

// resolveTokenKey 通过 TokenId 运行时获取令牌 Key（用于 Redis 缓存操作）。
// 如果令牌已被删除或查询失败，返回空字符串。
func resolveTokenKey(ctx context.Context, tokenId int, taskID string) string {
	token, err := model.GetTokenById(tokenId)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("获取令牌 key 失败 (tokenId=%d, task=%s): %s", tokenId, taskID, err.Error()))
		return ""
	}
	return token.Key
}

// taskIsSubscription 判断任务是否通过订阅计费。
func taskIsSubscription(task *model.Task) bool {
	return task.PrivateData.BillingSource == BillingSourceSubscription && task.PrivateData.SubscriptionId > 0
}

// taskAdjustFunding 调整任务的资金来源（钱包或订阅），delta > 0 表示扣费，delta < 0 表示退还。
func taskAdjustFunding(task *model.Task, delta int) error {
	if taskIsSubscription(task) {
		return model.PostConsumeUserSubscriptionDelta(task.PrivateData.SubscriptionId, int64(delta))
	}
	if delta > 0 {
		return model.DecreaseUserQuota(task.UserId, delta, false)
	}
	return model.IncreaseUserQuota(task.UserId, -delta, false)
}

// taskAdjustTokenQuota 调整任务的令牌额度，delta > 0 表示扣费，delta < 0 表示退还。
// 需要通过 resolveTokenKey 运行时获取 key（不从 PrivateData 中读取）。
func taskAdjustTokenQuota(ctx context.Context, task *model.Task, delta int) {
	if task.PrivateData.TokenId <= 0 || delta == 0 {
		return
	}
	tokenKey := resolveTokenKey(ctx, task.PrivateData.TokenId, task.TaskID)
	if tokenKey == "" {
		return
	}
	var err error
	if delta > 0 {
		err = model.DecreaseTokenQuota(task.PrivateData.TokenId, tokenKey, delta)
	} else {
		err = model.IncreaseTokenQuota(task.PrivateData.TokenId, tokenKey, -delta)
	}
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("调整令牌额度失败 (delta=%d, task=%s): %s", delta, task.TaskID, err.Error()))
	}
}

// taskBillingOther 从 task 的 BillingContext 构建日志 Other 字段。
func taskBillingOther(task *model.Task) *model.LogOther {
	other := model.NewLogOther()
	if len(task.PrivateData.UsedChannels) > 0 {
		other.MergeAdmin(imageTaskAdminInfo(task))
	}
	if bc := task.PrivateData.BillingContext; bc != nil {
		if len(bc.TieredSnapshot) > 0 {
			var snapshot billingexpr.BillingSnapshot
			if err := common.Unmarshal(bc.TieredSnapshot, &snapshot); err == nil {
				InjectTieredBillingInfo(other, &relaycommon.RelayInfo{TieredBillingSnapshot: &snapshot}, nil)
				if snapshot.EstimatedTier != "" {
					other.SetPublic("matched_tier", snapshot.EstimatedTier)
				}
				if len(snapshot.UsageFacts) > 0 {
					other.SetPublic("usage_facts", snapshot.UsageFacts)
				}
			}
		}
		other.SetPublic("model_price", bc.ModelPrice)
		if bc.ModelRatio > 0 {
			other.SetPublic("model_ratio", bc.ModelRatio)
		}
		other.SetPublic("group_ratio", bc.GroupRatio)
		if bc.GroupModelRatio > 0 {
			other.SetPublic("group_model_ratio", bc.GroupModelRatio)
		}
		if bc.GroupModelRatio > 0 || bc.GroupRatioSource != "" {
			other.SetPublic("group_default_ratio", bc.GroupDefaultRatio)
		}
		if bc.GroupRatioSource != "" {
			other.SetPublic("group_ratio_source", bc.GroupRatioSource)
		}
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			for k, v := range priceData.OtherRatios() {
				if !other.SetPublic(k, v) {
					common.SysError("task billing other ratio key rejected: " + k)
				}
			}
		}
		if bc.VideoBilling != nil {
			other.SetPublic("billing_mode", bc.VideoBilling.BillingMode)
			other.SetPublic("video_billing", bc.VideoBilling)
		}
	}
	props := task.Properties
	if props.UpstreamModelName != "" && props.UpstreamModelName != props.OriginModelName {
		other.SetPublic("is_model_mapped", true)
		other.SetPublic("upstream_model_name", props.UpstreamModelName)
	}
	appendTaskLogInfo(task, other)
	return other
}

// setTaskImageCount publishes the billed image quantity of an image task as
// other.image_count, the same field the HTTP image relay writes, so the log
// detail shows one "billable image count" regardless of the serving path. The
// value is a host-validated count fact (at most dto.MaxImageN), never a quota.
func setTaskImageCount(other *model.LogOther, value any) {
	count, ok := value.(float64)
	if !ok || count < 0 || count > float64(dto.MaxImageN) {
		return
	}
	other.SetPublic("image_count", common.QuotaRound(count))
}

// taskDeliveredInline reports whether the submitting HTTP request itself
// returns the task deliverable: the upstream completed immediately, or the
// request came through the synchronous OpenAI Images protocol, where the host
// waits for an asynchronous upstream task before answering. The usage log
// presents such requests as synchronous instead of as asynchronous jobs.
func taskDeliveredInline(c *gin.Context, task *model.Task) bool {
	if task != nil && (task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure) {
		return true
	}
	pinnedValue, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint)
	if !exists {
		return false
	}
	pinned, ok := pinnedValue.(jsplugin.PinnedEndpoint)
	return ok && pinned.Protocol == jsplugin.ProtocolOpenAIImage
}

func appendTaskLogInfo(task *model.Task, other *model.LogOther) {
	if task == nil || other == nil {
		return
	}
	if task.TaskID != "" {
		other.SetPublic("task_id", task.TaskID)
	}
	if task.PrivateData.ResultDiscarded {
		// The result was delivered inline and the upstream snapshot was not
		// persisted, so no artifact can be retrieved for this task.
		other.SetPublic("result_discarded", true)
	}
	if task.PrivateData.Execution != nil {
		AppendTaskPluginAuditInfo(other, task.PrivateData.Execution.TaskPlugin)
	}
	if task.PrivateData.UpstreamTaskID == "" && task.PrivateData.NodeName == "" {
		return
	}
	if task.PrivateData.UpstreamTaskID != "" {
		other.SetRoot("upstream_task_id", task.PrivateData.UpstreamTaskID)
	}
	if task.PrivateData.NodeName != "" {
		other.SetRoot("node_name", task.PrivateData.NodeName)
	}
}

func taskBillingContextPriceData(bc *model.TaskBillingContext) *types.PriceData {
	if bc == nil || len(bc.OtherRatios) == 0 {
		return nil
	}
	priceData := &types.PriceData{}
	if !priceData.ReplaceOtherRatios(bc.OtherRatios) {
		return nil
	}
	return priceData
}

// taskModelName 从 BillingContext 或 Properties 中获取模型名称。
func taskModelName(task *model.Task) string {
	if bc := task.PrivateData.BillingContext; bc != nil && bc.OriginModelName != "" {
		return bc.OriginModelName
	}
	return task.Properties.OriginModelName
}

// RefundTaskQuota 统一的任务失败退款逻辑。
// 当异步任务失败时，退还资金与令牌额度，并回减用户和渠道用量。
// 返回资金来源是否已成功退还；失败时保留 quota 作为后续对账标记。
func RefundTaskQuota(ctx context.Context, task *model.Task, reason string) bool {
	quota := task.Quota
	if quota == 0 {
		return true
	}

	// 1. 退还资金来源（钱包或订阅）
	if err := taskAdjustFunding(task, -quota); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("退还资金来源失败 task %s: %s", task.TaskID, err.Error()))
		return false
	}

	// 2. 退还令牌额度
	taskAdjustTokenQuota(ctx, task, -quota)

	// 3. 回减预扣时累计的用户和渠道用量，请求次数保持不变
	model.UpdateUserUsedQuota(task.UserId, -quota)
	model.UpdateChannelUsedQuota(task.ChannelId, -quota)

	// 4. 记录日志
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("reason", reason)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   model.LogTypeRefund,
		Content:   nil,
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     quota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
	})

	// 5. 资金退款完成后再清除持久化标记；失败时保留非零 quota，
	// 由后续对账重试。回写失败必须显式告警，避免漏掉潜在的重复退款风险。
	task.Quota = 0
	if err := task.UpdateQuota(); err != nil {
		logger.LogError(ctx, fmt.Sprintf("退款成功但清除 task quota 失败 task %s: %s", task.TaskID, err.Error()))
	}
	return true
}

// 异步生图退款统一原则：只看上游是否报告了 token 消耗（即上游是否已对本站计费），
// 不看是否返回图片。上游有消耗 → 不退款；上游零消耗 → 全额退款。
// 以下两个函数分别是失败路径（用量存在 ErrorDetail）和成功路径（用量为入参）的出口。

// RefundFailedTaskQuotaByUpstreamUsage 失败任务的统一退款出口（方案A）。
// 以"上游是否已计费"为准，而非是否返图或是否回显 token：
// 上游返回 200 但没给图（UpstreamBilled=true）视为上游已在其侧计费，不退款、扣住预扣值；
// 非 200（真实上游错误、网络失败等）则全额退款。
func RefundFailedTaskQuotaByUpstreamUsage(ctx context.Context, task *model.Task) {
	if detail := task.PrivateData.ErrorDetail; detail != nil && detail.UpstreamBilled {
		logger.LogWarn(ctx, fmt.Sprintf(
			"任务 %s 失败但上游返回200已计费(prompt=%d, completion=%d tokens)，不退款，用户已扣费 %s",
			task.TaskID, detail.UpstreamPromptTokens, detail.UpstreamCompletionTokens,
			logger.LogQuota(task.Quota)))
		return
	}
	RefundTaskQuota(ctx, task, task.FailReason)
}

// RefundZeroUsageTaskQuota 成功任务的零用量退款检查：上游既未报告任何 token 用量、
// 也未返回图片（视为未提供服务，常见于风控拦截）时全额退款。
// 只要返了图（部分上游正常返图但不回显 token 用量）或报告了任何用量，都视为服务已提供，正常扣费不退款。
// scene 仅用于日志标注调用来源。
func RefundZeroUsageTaskQuota(ctx context.Context, task *model.Task, promptTokens, completionTokens, imageCount int, scene string) {
	if task.Quota <= 0 || promptTokens > 0 || completionTokens > 0 {
		return
	}
	if imageCount > 0 {
		logger.LogInfo(ctx, fmt.Sprintf(
			"%s: 上游未回显token用量但已正常返图（%d 张），视为服务已提供，正常扣费，任务 %s",
			scene, imageCount, task.TaskID))
		return
	}
	logger.LogWarn(ctx, fmt.Sprintf(
		"%s: 上游未返回任何token用量（未计费，疑似风控），退还扣费，任务 %s，模型 %s，额度 %s",
		scene, task.TaskID, taskModelName(task), logger.LogQuota(task.Quota)))
	RefundTaskQuota(ctx, task, "上游未返回任何token用量（未计费，疑似风控），退还全部扣费")
}

// RecalculateTaskQuota 通用的异步差额结算，更新原有的提交日志。
// actualQuota 是任务完成后的实际应扣额度，与预扣额度 (task.Quota) 做差额结算。
// reason 用于日志记录（例如 "token重算" 或 "adaptor调整"）。
// clamps 可选：若计算 actualQuota 时发生额度饱和，将其记入日志 admin_info（仅管理员可见）。
func RecalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason string, clamps ...*common.QuotaClamp) {
	if actualQuota < 0 {
		return
	}
	recalculateTaskQuota(ctx, task, actualQuota, reason, "", clamps...)
}

// RecalculateTaskQuotaWithTier records the tier matched with actual usage.
// The estimated tier remains in the immutable billing snapshot for auditing.
func RecalculateTaskQuotaWithTier(ctx context.Context, task *model.Task, actualQuota int, reason, matchedTier string, clamps ...*common.QuotaClamp) {
	recalculateTaskQuota(ctx, task, actualQuota, reason, matchedTier, clamps...)
}

func recalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason, matchedTier string, clamps ...*common.QuotaClamp) {
	if actualQuota < 0 {
		return
	}
	preConsumedQuota := task.Quota
	quotaDelta := actualQuota - preConsumedQuota

	// 任务实际耗时（提交时日志的 use_time 为 0，完成结算时才知道）。
	useTimeSeconds := taskUseTimeSeconds(task)

	if quotaDelta == 0 {
		logger.LogInfo(ctx, fmt.Sprintf("任务 %s 预扣费准确（%s，%s）",
			task.TaskID, logger.LogQuota(actualQuota), reason))
		// 即使没有差额，也要更新日志的 other 字段，添加 actual_quota 信息
		if task.PrivateData.SubmitLogID > 0 {
			otherUpdates := map[string]interface{}{
				"pre_consumed_quota": preConsumedQuota,
				"actual_quota":       actualQuota,
				"settlement_reason":  reason,
			}
			if matchedTier != "" {
				otherUpdates["matched_tier"] = matchedTier
			}
			if useTimeSeconds > 0 {
				otherUpdates["use_time_seconds"] = useTimeSeconds
			}
			for _, clamp := range clamps {
				attachTaskQuotaSaturation(ctx, task, otherUpdates, clamp)
			}
			model.UpdateConsumeLogQuotaAndOther(task.PrivateData.SubmitLogID, actualQuota, otherUpdates)
		}
		return
	}

	logger.LogInfo(ctx, fmt.Sprintf("任务 %s 差额结算：delta=%s（实际：%s，预扣：%s，%s）",
		task.TaskID,
		logger.LogQuota(quotaDelta),
		logger.LogQuota(actualQuota),
		logger.LogQuota(preConsumedQuota),
		reason,
	))

	// 调整资金来源
	if err := taskAdjustFunding(task, quotaDelta); err != nil {
		logger.LogError(ctx, fmt.Sprintf("差额结算资金调整失败 task %s: %s", task.TaskID, err.Error()))
		return
	}

	// 调整令牌额度
	taskAdjustTokenQuota(ctx, task, quotaDelta)

	task.Quota = actualQuota
	_ = task.Update()

	// 提交阶段已经累计过一次请求；结算阶段只调整最终用量。
	model.UpdateUserUsedQuota(task.UserId, quotaDelta)
	model.UpdateChannelUsedQuota(task.ChannelId, quotaDelta)

	// 更新原有的提交日志，而不是创建新日志
	if task.PrivateData.SubmitLogID > 0 {
		otherUpdates := map[string]interface{}{
			"pre_consumed_quota": preConsumedQuota,
			"actual_quota":       actualQuota,
			"settlement_reason":  reason,
		}

		if useTimeSeconds > 0 {
			otherUpdates["use_time_seconds"] = useTimeSeconds
		}
		for _, clamp := range clamps {
			attachTaskQuotaSaturation(ctx, task, otherUpdates, clamp)
		}

		// 添加 tiered_expr 计费信息（如果提交时没有的话）
		if bc := task.PrivateData.BillingContext; bc != nil && len(bc.TieredSnapshot) > 0 {
			var snap struct {
				ExprString    string `json:"expr_string"`
				EstimatedTier string `json:"estimated_tier"`
			}
			if err := common.Unmarshal(bc.TieredSnapshot, &snap); err == nil {
				otherUpdates["billing_mode"] = "tiered_expr"
				otherUpdates["expr_b64"] = base64.StdEncoding.EncodeToString([]byte(snap.ExprString))
				if matchedTier != "" {
					otherUpdates["matched_tier"] = matchedTier
				} else {
					otherUpdates["matched_tier"] = snap.EstimatedTier
				}
			}
		}

		model.UpdateConsumeLogQuotaAndOther(task.PrivateData.SubmitLogID, actualQuota, otherUpdates)
	}
}

// RecalculateTaskQuotaByTokens 根据实际 token 消耗重新计费（异步差额结算）。
// 当任务成功且返回了 totalTokens 时，根据模型倍率和分组倍率重新计算实际扣费额度，
// 与预扣费的差额进行补扣或退还。支持钱包和订阅计费来源。
func RecalculateTaskQuotaByTokens(ctx context.Context, task *model.Task, totalTokens int) bool {
	if totalTokens <= 0 {
		return false
	}

	modelName := taskModelName(task)

	// 获取模型价格和倍率
	modelRatio, hasRatioSetting, _ := ratio_setting.GetModelRatio(modelName)
	// 只有配置了倍率(非固定价格)时才按 token 重新计费
	if !hasRatioSetting || modelRatio <= 0 {
		return false
	}

	// 任务提交时已经根据「用户所在分组 × 实际使用分组」解析出最终倍率。
	// 完成侧必须使用该冻结值，避免重新查询动态配置，也不能把 task.Group
	// 同时当成用户分组和使用分组，否则专属倍率会在 token 重算时丢失。
	finalGroupRatio := 0.0
	if bc := task.PrivateData.BillingContext; bc != nil {
		finalGroupRatio = bc.GroupRatio
	} else {
		// 兼容没有 BillingContext 的历史任务；这类任务没有保存用户分组，
		// 只能继续按实际使用分组的普通倍率结算。
		group := task.Group
		if group == "" {
			user, err := model.GetUserById(task.UserId, false)
			if err == nil {
				group = user.Group
			}
		}
		if group == "" {
			return false
		}
		finalGroupRatio = ratio_setting.ResolveUserGroupRatio(task.UserId, "", group, taskModelName(task)).Ratio
	}

	// 计算 OtherRatios 乘积（视频折扣、时长等）
	otherMultiplier := 1.0
	if priceData := taskBillingContextPriceData(task.PrivateData.BillingContext); priceData != nil {
		otherMultiplier = priceData.OtherRatioMultiplier()
	}

	// 计算实际应扣费额度: totalTokens * modelRatio * groupRatio * otherMultiplier（饱和转换，防止溢出成负数）
	actualQuota, clamp := common.QuotaFromFloatChecked(float64(totalTokens) * modelRatio * finalGroupRatio * otherMultiplier)

	reason := fmt.Sprintf("token重算：tokens=%d, modelRatio=%.2f, groupRatio=%.2f, otherMultiplier=%.4f", totalTokens, modelRatio, finalGroupRatio, otherMultiplier)
	RecalculateTaskQuota(ctx, task, actualQuota, reason, clamp)
	return true
}

// settleLegacyTaskBillingFallback applies the frozen pre-expression Seedance
// price only when native usage expression settlement cannot be completed. It
// deliberately does not read mutable runtime prices: the fallback must match
// the legacy price that was available when the task was submitted.
func settleLegacyTaskBillingFallback(
	ctx context.Context,
	task *model.Task,
	taskResult *relaycommon.TaskInfo,
	usage map[string]any,
	fallback *billingexpr.LegacyTaskBillingSnapshot,
	cause error,
) bool {
	if fallback == nil || fallback.Quota < 0 || math.IsNaN(fallback.GroupRatio) || math.IsInf(fallback.GroupRatio, 0) || fallback.GroupRatio < 0 {
		return false
	}

	actualQuota := fallback.Quota
	var clamp *common.QuotaClamp
	if !fallback.UsePrice {
		if math.IsNaN(fallback.ModelRatio) || math.IsInf(fallback.ModelRatio, 0) || fallback.ModelRatio < 0 {
			return false
		}
		totalTokens := taskResult.TotalTokens
		if totalTokens == 0 && taskResult.CompletionTokens > 0 {
			totalTokens = taskResult.CompletionTokens
		}
		if rawTokens, exists := usage["tokens"]; exists {
			var value float64
			switch typed := rawTokens.(type) {
			case float64:
				value = typed
			case float32:
				value = float64(typed)
			case int:
				value = float64(typed)
			case int64:
				value = float64(typed)
			}
			if value >= 0 && value <= math.MaxInt32 && value == math.Trunc(value) {
				totalTokens = int(value)
			}
		}
		if totalTokens > 0 {
			priceData := types.PriceData{}
			if len(fallback.OtherRatios) > 0 {
				priceData.ReplaceOtherRatios(fallback.OtherRatios)
				if len(priceData.OtherRatios()) != len(fallback.OtherRatios) {
					return false
				}
			}
			actualQuota, clamp = common.QuotaFromFloatChecked(
				priceData.ApplyOtherRatiosToFloat(float64(totalTokens) * fallback.ModelRatio * fallback.GroupRatio),
			)
		}
	}

	RecalculateTaskQuota(ctx, task, actualQuota, "表达式结算失败，回退原按量计费", clamp)
	if task.PrivateData.SubmitLogID > 0 {
		reason := "native video expression settlement failed"
		if cause != nil {
			reason = cause.Error()
		}
		if len(reason) > 512 {
			reason = reason[:512]
		}
		model.UpdateConsumeLogQuotaAndOther(task.PrivateData.SubmitLogID, task.Quota, map[string]interface{}{
			"billing_mode": "ratio",
			"admin_info": map[string]interface{}{
				"billing_fallback": map[string]interface{}{
					"from":   billing_setting.BillingModeTieredExpr,
					"to":     "legacy_ratio",
					"phase":  "settlement",
					"reason": reason,
				},
			},
		})
	}
	logger.LogWarn(ctx, fmt.Sprintf("task %s native Seedance expression settlement failed; used frozen legacy billing: %v", task.TaskID, cause))
	return true
}

// SettleAsyncImageTaskBilling 异步生图任务完成后的统一差额结算入口。
// tiered_expr 模型用冻结的 BillingSnapshot + 真实 token 重算；
// 其余按 token 计费的模型走倍率重算；按次计费（PerCallBilling）不重算。
// tokenDetails 中的 image_tokens / image_output_tokens 分别映射到表达式的 img / img_o 变量。
//
// 契约：本函数不为 img/img_o 做兜底，各异步路径的 usage 提取函数必须自行填好
// tokenDetails（Gemini 取 candidatesTokensDetails 的 IMAGE modality；OpenAI 图像
// 端点无输出明细时输出 token 全记为 image_output_tokens）。漏填不会报错，
// 图像输出会静默按低价的 c 计费。另 TieredSnapshot 为空时静默退回倍率/按次
// 逻辑——新增提交入口漏存快照即触发（见 prepareAsyncBilling 的契约说明）。
func SettleAsyncImageTaskBilling(ctx context.Context, task *model.Task, promptTokens, completionTokens int, tokenDetails map[string]interface{}) {
	bc := task.PrivateData.BillingContext
	if bc == nil {
		return
	}

	if len(bc.TieredSnapshot) == 0 {
		if !bc.PerCallBilling {
			RecalculateTaskQuotaByTokens(ctx, task, promptTokens+completionTokens)
		}
		return
	}

	var snap billingexpr.BillingSnapshot
	if err := common.Unmarshal(bc.TieredSnapshot, &snap); err != nil {
		logger.LogError(ctx, fmt.Sprintf("任务 %s tiered 结算失败：快照解析错误 %v", task.TaskID, err))
		return
	}

	params := billingexpr.TokenParams{
		P:   float64(promptTokens),
		C:   float64(completionTokens),
		Len: float64(promptTokens + completionTokens),
	}
	if v, ok := tokenDetails["image_tokens"].(int); ok && v > 0 {
		params.Img = float64(v)
		params.P -= params.Img
		if params.P < 0 {
			params.P = 0
		}
	}
	if v, ok := tokenDetails["image_output_tokens"].(int); ok && v > 0 {
		params.ImgO = float64(v)
		params.C -= params.ImgO
		if params.C < 0 {
			params.C = 0
		}
	}

	// Historical snapshots keep the previous task normalization. Newly captured
	// snapshots use the same opt-in categories and input length as sync billing.
	if snap.EstimatedBillingUnit != "" {
		usage := &dto.Usage{PromptTokens: promptTokens, CompletionTokens: completionTokens}
		if details, ok := tokenDetails["input_token_details"].(dto.InputTokenDetails); ok {
			usage.PromptTokensDetails = details.Clone()
		} else if v, ok := tokenDetails["image_tokens"].(int); ok {
			usage.PromptTokensDetails.ImageTokens = v
		}
		if v, ok := tokenDetails["image_output_tokens"].(int); ok {
			usage.CompletionTokenDetails.ImageTokens = v
		}
		if v, ok := tokenDetails["audio_output_tokens"].(int); ok {
			usage.CompletionTokenDetails.AudioTokens = v
		}
		params = BuildTieredTokenParams(usage, false, billingexpr.UsedVarsByHash(snap.ExprString, snap.ExprHash))
	}

	requestInput := billingexpr.RequestInput{Body: bc.TieredRequestBody, Headers: snap.RequestHeaders, ImageCount: snap.EstimatedImageCount}
	if snap.EstimatedImageCount != nil {
		if count, ok := tokenDetails["generated_image_count"].(int); ok && count > 0 && count <= dto.MaxImageN {
			requestInput.ImageCount = &count
		}
	}
	requestBody := make(map[string]interface{})
	if err := common.Unmarshal(bc.TieredRequestBody, &requestBody); err == nil {
		for _, key := range []string{"generated_image_count", "generated_image_standard_count", "generated_image_high_resolution_count"} {
			value, ok := tokenDetails[key].(int)
			if !ok || value < 0 || value > dto.MaxImageN {
				continue
			}
			requestBody["_"+key] = value
		}
		// The resolution tier of a per-task provider is only known after the
		// upstream reports it, and it is the authoritative price input: for
		// Midjourney the tier comes from the prompt's "--hd" flag, so the
		// frozen request body carries no reliable value. Exposing it under a
		// reserved key lets the expression price by actual tier instead of
		// trusting the request.
		if tier, ok := tokenDetails["upstream_resolution_tier"].(string); ok && tier != "" {
			requestBody["_upstream_resolution_tier"] = tier
		}
		if enrichedBody, err := common.Marshal(requestBody); err == nil {
			requestInput.Body = enrichedBody
		}
	}
	tr, err := billingexpr.ComputeTieredQuotaWithRequest(&snap, params, requestInput)
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("任务 %s tiered 结算失败：表达式计算错误 %v", task.TaskID, err))
		return
	}

	if tr.ActualQuotaAfterGroup == 0 && snap.EstimatedBillingUnit == "" {
		return
	}

	var parts []string
	if params.P > 0 {
		parts = append(parts, fmt.Sprintf("文本输入%.0f tokens", params.P))
	}
	if params.C > 0 {
		parts = append(parts, fmt.Sprintf("文本输出%.0f tokens", params.C))
	}
	if params.Img > 0 {
		parts = append(parts, fmt.Sprintf("图像输入%.0f tokens", params.Img))
	}
	if params.ImgO > 0 {
		parts = append(parts, fmt.Sprintf("图像输出%.0f tokens", params.ImgO))
	}
	breakdown := strings.Join(parts, " + ")
	finalAmount := float64(tr.ActualQuotaAfterGroup) / snap.QuotaPerUnit
	RecalculateTaskQuotaWithTier(ctx, task, tr.ActualQuotaAfterGroup,
		fmt.Sprintf("tiered_expr重算 [%s档]：%s → %.3f计费单位 (%d额度)",
			tr.MatchedTier, breakdown, finalAmount, tr.ActualQuotaAfterGroup), tr.MatchedTier, tr.Clamp)
	if task.Quota == tr.ActualQuotaAfterGroup && task.PrivateData.SubmitLogID > 0 {
		other := model.NewLogOther()
		InjectTieredBillingInfo(other, &relaycommon.RelayInfo{TieredBillingSnapshot: &snap}, &tr)
		model.UpdateConsumeLogQuotaAndOther(task.PrivateData.SubmitLogID, tr.ActualQuotaAfterGroup, other.Snapshot())
	}
}

// EvaluateTaskCompletionUsage evaluates actual facts against the frozen task
// expression, with the request parameters the snapshot froze at submission.
// It neither mutates the snapshot nor moves funds.
func EvaluateTaskCompletionUsage(snap *billingexpr.BillingSnapshot, facts map[string]any) (billingexpr.TieredResult, map[string]any, error) {
	if snap == nil {
		return billingexpr.TieredResult{}, nil, fmt.Errorf("task billing snapshot is missing")
	}
	usage := make(map[string]any, len(snap.UsageFacts)+len(facts))
	maps.Copy(usage, snap.UsageFacts)
	maps.Copy(usage, facts)
	result, err := billingexpr.ComputeTieredQuotaWithRequest(snap, billingexpr.TokenParams{}, snap.TaskRequestInput(usage))
	if err == nil && (result.ActualQuotaBeforeGroup < 0 || math.IsNaN(result.ActualQuotaBeforeGroup)) {
		err = fmt.Errorf("task completion expression produced an invalid cost")
	}
	return result, usage, err
}
