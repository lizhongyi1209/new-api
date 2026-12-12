package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/pkg/videoexpr"
	"github.com/QuantumNous/new-api/relay/channel"
	jspluginadaptor "github.com/QuantumNous/new-api/relay/channel/task/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

type TaskSubmitResult struct {
	UpstreamTaskID string
	TaskData       []byte
	ClientResponse any
	Platform       constant.TaskPlatform
	Quota          int
	Immediate      *relaycommon.TaskInfo
	PluginState    []byte
	PluginKey      string
	//PerCallPrice   types.PriceData
}

// ResolveOriginTask 处理基于已有任务的提交（remix / continuation）：
// 查找原始任务、从中提取模型名称、将渠道锁定到原始任务的渠道
// （通过 info.LockedChannel，重试时复用同一渠道并轮换 key），
// 以及提取 OtherRatios（时长、分辨率）。
// 该函数在控制器的重试循环之前调用一次，其结果通过 info 字段和上下文持久化。
func ResolveOriginTask(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	// 检测 remix action
	path := c.Request.URL.Path
	if strings.Contains(path, "/v1/videos/") && strings.HasSuffix(path, "/remix") {
		info.Action = constant.TaskActionRemix
	}

	// 提取 remix 任务的 video_id
	if info.Action == constant.TaskActionRemix {
		videoID := c.Param("video_id")
		if strings.TrimSpace(videoID) == "" {
			return service.TaskErrorWrapperLocal(fmt.Errorf("video_id is required"), "invalid_request", http.StatusBadRequest)
		}
		info.OriginTaskID = videoID
	}

	if info.OriginTaskID == "" {
		return nil
	}

	// 查找原始任务
	originTask, exist, err := model.GetByTaskId(info.UserId, info.OriginTaskID)
	if err != nil {
		return service.TaskErrorWrapper(err, "get_origin_task_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
	}
	if !exist {
		return service.TaskErrorWrapperLocal(errors.New("task_origin_not_exist"), "task_not_exist", http.StatusBadRequest)
	}

	// 从原始任务推导模型名称
	if info.OriginModelName == "" {
		if originTask.Properties.OriginModelName != "" {
			info.OriginModelName = originTask.Properties.OriginModelName
		} else if originTask.Properties.UpstreamModelName != "" {
			info.OriginModelName = originTask.Properties.UpstreamModelName
		} else {
			var taskData map[string]any
			_ = common.Unmarshal(originTask.Data, &taskData)
			if m, ok := taskData["model"].(string); ok && m != "" {
				info.OriginModelName = m
			}
		}
	}

	// 锁定到原始任务的渠道（重试时复用同一渠道，轮换 key）
	ch, err := model.GetChannelById(originTask.ChannelId, true)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "channel_not_found", http.StatusBadRequest)
	}
	if ch.Status != common.ChannelStatusEnabled {
		return service.TaskErrorWrapperLocal(errors.New("the channel of the origin task is disabled"), "task_channel_disable", http.StatusBadRequest)
	}
	info.LockedChannel = ch

	if originTask.ChannelId != info.ChannelId {
		key, _, newAPIError := ch.GetNextEnabledKey()
		if newAPIError != nil {
			return service.TaskErrorWrapper(newAPIError, "channel_no_available_key", newAPIError.StatusCode, common.UpstreamAddresses(c)...)
		}
		common.SetContextKey(c, constant.ContextKeyChannelKey, key)
		common.SetContextKey(c, constant.ContextKeyChannelType, ch.Type)
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, ch.GetBaseURL())
		common.SetContextKey(c, constant.ContextKeyChannelId, originTask.ChannelId)

		info.ChannelBaseUrl = ch.GetBaseURL()
		info.ChannelId = originTask.ChannelId
		info.ChannelType = ch.Type
		info.ApiKey = key
	}

	// 提取 remix 参数（时长、分辨率 → OtherRatios）
	if info.Action == constant.TaskActionRemix {
		if originTask.PrivateData.BillingContext != nil {
			// 新的 remix 逻辑：直接从原始任务的 BillingContext 中提取 OtherRatios（如果存在）
			for s, f := range originTask.PrivateData.BillingContext.OtherRatios {
				info.PriceData.AddOtherRatio(s, f)
			}
		} else {
			// 旧的 remix 逻辑：直接从 task data 解析 seconds 和 size（如果存在）
			var taskData map[string]any
			_ = common.Unmarshal(originTask.Data, &taskData)
			secondsStr, _ := taskData["seconds"].(string)
			seconds, _ := strconv.Atoi(secondsStr)
			if seconds <= 0 {
				seconds = 4
			}
			// 历史任务数据可能包含未经校验的时长，作为计费乘数前必须钳制
			if seconds > relaycommon.MaxTaskDurationSeconds {
				seconds = relaycommon.MaxTaskDurationSeconds
			}
			sizeStr, _ := taskData["size"].(string)
			info.PriceData.AddOtherRatio("seconds", float64(seconds))
			info.PriceData.AddOtherRatio("size", 1)
			if sizeStr == "1792x1024" || sizeStr == "1024x1792" {
				info.PriceData.AddOtherRatio("size", 1.666667)
			}
		}
	}

	return nil
}

// ApplyChannelPin copies plugin-declared origin-task facts from the prepare
// context onto RelayInfo and, when the resolved pin retries on the same
// channel, writes LockedChannel. ResolveOriginTask is unchanged.
func ApplyChannelPin(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if info == nil {
		return nil
	}
	if info.TaskRelayInfo == nil {
		info.TaskRelayInfo = &relaycommon.TaskRelayInfo{}
	}
	if tasks, ok := common.GetContextKeyType[[]*model.Task](c, constant.ContextKeyOriginTasks); ok {
		refs := make([]relaycommon.OriginTaskRef, 0, len(tasks))
		for _, task := range tasks {
			if task == nil {
				continue
			}
			refs = append(refs, relaycommon.OriginTaskRef{
				TaskID:         task.TaskID,
				UpstreamTaskID: task.GetUpstreamTaskID(),
				Action:         task.Action,
				Status:         string(task.Status),
				Data:           append([]byte(nil), task.Data...),
			})
		}
		info.OriginTasks = refs
	}
	pin, found, _ := service.GetChannelConstraints(c).ResolvedPin()
	if !found || pin.RetryMode != dto.PinRetrySameChannel {
		return nil
	}
	ch, err := model.CacheGetChannel(pin.ChannelId)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "origin_task_channel_disabled", http.StatusBadRequest)
	}
	if ch.Status != common.ChannelStatusEnabled {
		return service.TaskErrorWrapperLocal(errors.New("the channel of the origin task is disabled"), "origin_task_channel_disabled", http.StatusBadRequest)
	}
	info.LockedChannel = ch
	return nil
}

// ApplyOriginTaskAffinity is the compatibility name for ApplyChannelPin.
func ApplyOriginTaskAffinity(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	return ApplyChannelPin(c, info)
}

// RelayTaskSubmit 完成 task 提交的全部流程（每次尝试调用一次）：
// 刷新渠道元数据 → 确定 platform/adaptor → 验证请求 →
// 估算计费(EstimateBilling) → 计算价格 → 预扣费（重试时补足差额）→
// 构建/发送/解析上游请求 → 提交后计费调整(AdjustBillingOnSubmit)。
// 共享控制器编排负责未落库退款、最终额度预留、落库和结算。
func RelayTaskSubmit(c *gin.Context, info *relaycommon.RelayInfo) (*TaskSubmitResult, *dto.TaskError) {
	info.InitChannelMeta(c)

	// The attempt's late request plugins see the client body before it is
	// validated and priced; a changed body is decoded again.
	if changed, apiErr := requestplugin.TaskAttempt(c, info); apiErr != nil {
		return nil, requestplugin.TaskError(apiErr)
	} else if changed {
		if taskErr := middleware.RefreshTaskPluginRequest(c); taskErr != nil {
			return nil, taskErr
		}
	}

	// 1. 确定 platform → 创建适配器 → 验证请求
	platform := constant.TaskPlatform(c.GetString("platform"))
	if platform == "" {
		platform = GetTaskPlatform(c)
	}
	// Plugin validation builds and caches the outbound request. Map a model that
	// was already selected by the distributor before that request is built.
	mappedBeforeValidate := info.OriginModelName != ""
	if mappedBeforeValidate {
		info.UpstreamModelName = info.OriginModelName
		if err := helper.ModelMappedHelper(c, info, nil); err != nil {
			return nil, service.TaskErrorWrapperLocal(err, "model_mapping_failed", http.StatusBadRequest)
		}
	}
	var adaptor channel.TaskAdaptor
	var selectedPlugin *pluginruntime.LoadedPlugin
	// officialNormalizer is the channel's built-in adaptor that built the
	// vendor request for a bound official plugin.
	var officialNormalizer channel.TaskAdaptor
	pinnedValue, _ := c.Get(pluginruntime.ContextKeyPinnedPlugin)
	pinnedPlugin, hasPinnedPlugin := pinnedValue.(pluginruntime.PinnedPlugin)
	officialKey := info.ChannelSetting.TaskPluginKey
	boundOfficial := constant.OfficialVideoPluginAllowed(info.ChannelType, info.UpstreamModelName, officialKey) && pluginruntime.DefaultRegistry.Enabled()
	keepPin := false
	if boundOfficial {
		generation := pluginruntime.DefaultRegistry.Generation()
		plugin, ok := generation.Get(officialKey)
		if !ok || !slices.Contains(plugin.Meta.Models, info.UpstreamModelName) {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("bound official video plugin %s is unavailable", officialKey), "task_plugin_unavailable", http.StatusServiceUnavailable)
		}
		if hasPinnedPlugin && pinnedPlugin.Plugin != plugin {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("request selected a different video plugin"), "task_plugin_channel_mismatch", http.StatusBadRequest)
		}
		_, priced := billing_setting.GetTaskPluginBillingExpr(officialKey, info.OriginModelName)
		if !priced && constant.IsTokenMartVideoPlugin(constant.TaskPlatform(officialKey)) {
			// The TokenMart plugins report the built-in meter's usage facts, so
			// the model's own expression prices them on either path.
			_, _, priced = billing_setting.ResolveTaskBillingExpr(officialKey, info.OriginModelName, info.UpstreamModelName)
		}
		if !priced {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("bound official video plugin %s requires a model price", officialKey), "task_plugin_price_missing", http.StatusServiceUnavailable)
		}
		pinnedPlugin = pluginruntime.PinnedPlugin{Generation: generation, Plugin: plugin}
		c.Set(pluginruntime.ContextKeyPinnedPlugin, pinnedPlugin)
		// Only successful attempts supply provenance to the persisted task.
		defer func() {
			if !keepPin {
				c.Set(pluginruntime.ContextKeyPinnedPlugin, pinnedValue)
			}
		}()
	}
	if info.ChannelType == constant.ChannelTypeTaskPlugin {
		pluginKey := info.ChannelSetting.TaskPluginKey
		if pluginKey == "" && hasPinnedPlugin && pinnedPlugin.Plugin != nil {
			// A channel without its own binding runs the plugin the route pinned.
			pluginKey = pinnedPlugin.Plugin.Meta.Key
		}
		// A request routed to one plugin never runs another plugin's channel;
		// a request without a plugin of its own takes the channel's plugin.
		if expected := c.GetString("expected_task_plugin_key"); pluginKey == "" || (expected != "" && expected != pluginKey) {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("task plugin channel does not match the requested plugin"), "task_plugin_channel_mismatch", http.StatusBadRequest)
		}
		// The plugin the route pinned executes exactly, as upstream does; the
		// generation is consulted only when nothing was pinned.
		var plugin *pluginruntime.LoadedPlugin
		if hasPinnedPlugin && pinnedPlugin.Plugin != nil && pinnedPlugin.Plugin.Meta.Key == pluginKey {
			plugin = pinnedPlugin.Plugin
		} else {
			generation := pluginruntime.DefaultRegistry.Generation()
			if generation == nil {
				return nil, service.TaskErrorWrapperLocal(fmt.Errorf("task plugin is unavailable"), "task_plugin_unavailable", http.StatusServiceUnavailable)
			}
			var ok bool
			plugin, ok = generation.Get(pluginKey)
			if !ok {
				return nil, service.TaskErrorWrapperLocal(fmt.Errorf("task plugin is unavailable"), "task_plugin_unavailable", http.StatusServiceUnavailable)
			}
			if hasPinnedPlugin && pinnedPlugin.Plugin != nil {
				return nil, service.TaskErrorWrapperLocal(fmt.Errorf("task plugin generation changed during channel selection"), "task_plugin_unavailable", http.StatusServiceUnavailable)
			}
			c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Generation: generation, Plugin: plugin})
		}
		platform = constant.TaskPlatform(pluginKey)
		selectedPlugin = plugin
		adaptor = jspluginadaptor.New(plugin)
	} else if pinnedPlugin.Plugin != nil {
		selectedPlugin = pinnedPlugin.Plugin
		platform = constant.TaskPlatform(selectedPlugin.Meta.Key)
		if boundOfficial {
			// Keep the public input contract, including multipart, model mapping and
			// official-only parameters. No native submit, query or billing is executed.
			normalizer := getLegacyTaskAdaptor(constant.TaskPlatform(strconv.Itoa(info.ChannelType)))
			normalizer.Init(info)
			if err := normalizer.ValidateRequestAndSetAction(c, info); err != nil {
				return nil, err
			}
			body, err := normalizer.BuildRequestBody(c, info)
			if err != nil {
				return nil, service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
			}
			var payload map[string]any
			if err := common.DecodeJson(body, &payload); err != nil {
				return nil, service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
			}
			if action := c.GetString("action"); action != "" {
				info.Action = action
			}
			adaptor = jspluginadaptor.NewWithOfficialRequest(selectedPlugin, payload)
			officialNormalizer = normalizer
		} else {
			adaptor = jspluginadaptor.New(selectedPlugin)
		}
	} else {
		adaptor = GetTaskAdaptor(platform)
	}
	if adaptor == nil {
		code, message := TaskPlatformUnavailableError(platform)
		return nil, service.TaskErrorWrapperLocal(errors.New(message), code, http.StatusBadRequest)
	}
	// buildSubmitRequest runs during validation and the unreleased plugin
	// contract exposes this host-generated id to that hook.
	if info.PublicTaskID == "" {
		info.PublicTaskID = model.GenerateTaskID()
	}
	adaptor.Init(info)
	if taskErr := adaptor.ValidateRequestAndSetAction(c, info); taskErr != nil {
		return nil, taskErr
	}
	// The native Kling adaptor reads video results only; Image 4.0 runs through
	// the bound kling-official-video, which lists every output image.
	if (info.Action == constant.TaskActionKlingImage40 || info.Action == constant.TaskActionKlingLongImage40) && !boundOfficial {
		return nil, service.TaskErrorWrapperLocal(fmt.Errorf("%s requires a Kling channel bound to %s", constant.KlingImage40Model, constant.KlingOfficialVideoPlugin), "task_plugin_unavailable", http.StatusServiceUnavailable)
	}
	relaycommon.CaptureClientRequestSnapshot(c)

	// 2. 确定模型名称
	modelName := info.OriginModelName
	if modelName == "" {
		modelName = service.CoverTaskActionToModelName(platform, info.Action)
	}

	// 2.5 应用渠道的模型映射（与同步任务对齐）
	if !mappedBeforeValidate {
		info.OriginModelName = modelName
		info.UpstreamModelName = modelName
		if err := helper.ModelMappedHelper(c, info, nil); err != nil {
			return nil, service.TaskErrorWrapperLocal(err, "model_mapping_failed", http.StatusBadRequest)
		}
	}

	// 3. 预生成公开 task ID（仅首次）
	if info.PublicTaskID == "" {
		info.PublicTaskID = model.GenerateTaskID()
	}

	// 4. 价格计算：基础模型价格。重试可能换了插件或渠道，每次尝试都重新定价，
	//    不沿用上一次尝试的表达式快照。
	info.OriginModelName = modelName
	info.TieredBillingSnapshot = nil
	info.BillingRequestInput = nil
	info.TaskBillingFallbackReason = ""
	var priceData types.PriceData
	var err error
	pluginKey := c.GetString("task_plugin_key")
	if selectedPlugin != nil {
		pluginKey = selectedPlugin.Meta.Key
	} else if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedPlugin); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedPlugin); ok && pinned.Plugin != nil {
			selectedPlugin = pinned.Plugin
			pluginKey = pinned.Plugin.Meta.Key
		}
	}
	// A plugin that also relays the model charges its chat requests with the
	// model-level price. Its tasks share only a per-call price or a usage
	// expression; any other price would charge them a chat price.
	relaysModel := selectedPlugin != nil && selectedPlugin.Meta.RelaysModel(modelName)
	expression, overridden, configured := billing_setting.ResolveTaskBillingExpr(pluginKey, modelName, info.UpstreamModelName)
	if configured && !billing_setting.TaskPriceExpr(expression, overridden, relaysModel) {
		err = errors.New(i18n.T(c, i18n.MsgRelayTaskPriceNotConfigured, map[string]any{"Model": modelName, "Plugin": pluginKey}))
		return nil, service.TaskErrorWrapper(err, "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
	}
	legacyBillingPrepared := false
	if configured || billing_setting.GetBillingMode(modelName) == billing_setting.BillingModeTieredExpr {
		generation := pluginruntime.DefaultRegistry.Generation()
		if pinned, ok := pinnedValue.(pluginruntime.PinnedPlugin); ok && pinned.Generation != nil {
			generation = pinned.Generation
		}
		expressionResult, expressionErr := prepareTaskExpressionBilling(
			c, info, adaptor, selectedPlugin, generation, modelName, pluginKey, expression, configured,
		)
		if expressionErr != nil {
			nativeMeta := videoexpr.ForModel(info.ChannelType, info.UpstreamModelName)
			if selectedPlugin != nil || nativeMeta.Meter != videoexpr.Seedance || !expressionErr.legacyFallbackEligible {
				return nil, expressionErr.taskError
			}
			legacyPriceData, clamp, legacyErr := prepareLegacyTaskBilling(c, info, adaptor, modelName)
			if legacyErr != nil {
				return nil, service.TaskErrorWrapperLocal(
					fmt.Errorf("%s; legacy billing fallback is unavailable: %w", expressionErr.taskError.Message, legacyErr),
					"model_price_error", http.StatusBadRequest,
				)
			}
			priceData = legacyPriceData
			legacyBillingPrepared = true
			noteTaskQuotaClamp(info, clamp)
			info.TieredBillingSnapshot = nil
			info.BillingRequestInput = nil
			info.TaskBillingFallbackReason = expressionErr.taskError.Message
			logger.LogWarn(c, fmt.Sprintf("native Seedance billing expression failed; using legacy billing: model=%s reason=%s", modelName, expressionErr.taskError.Message))
		} else {
			priceData = expressionResult.priceData
			info.TieredBillingSnapshot = expressionResult.snapshot
			info.BillingRequestInput = &expressionResult.requestInput
			noteTaskQuotaClamp(info, expressionResult.clamp)
			if expressionResult.snapshot.NativeVideoMeter == videoexpr.Seedance {
				legacyPriceData, clamp, legacyErr := prepareLegacyTaskBilling(c, info, adaptor, modelName)
				if legacyErr == nil && clamp == nil {
					expressionResult.snapshot.LegacyTaskBilling = legacyTaskBillingSnapshot(legacyPriceData)
				} else if legacyErr != nil {
					logger.LogWarn(c, fmt.Sprintf("native Seedance legacy billing fallback could not be frozen: model=%s reason=%s", modelName, legacyErr.Error()))
				} else {
					logger.LogWarn(c, fmt.Sprintf("native Seedance legacy billing fallback saturated and was not frozen: model=%s", modelName))
				}
			}
		}
	} else {
		priceData, err = helper.ModelPriceHelperPerCall(c, info)
		if err == nil && relaysModel && !priceData.UsePrice {
			err = errors.New(i18n.T(c, i18n.MsgRelayTaskPriceNotConfigured, map[string]any{"Model": modelName, "Plugin": pluginKey}))
		}
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
		}
	}
	// Do not submit a newly supported specification at an older fallback price
	// during the separate gateway, plugin and price configuration updates.
	if info.ChannelType == constant.ChannelTypeKling && info.UpstreamModelName == "kling-4.0" {
		req, reqErr := relaycommon.GetTaskRequest(c)
		if reqErr == nil {
			settings, _ := req.Metadata["settings"].(map[string]any)
			wants4K, wantsHDR := settings["resolution"] == "4k", settings["dynamic_range"] == "hdr"
			if wants4K || wantsHDR {
				snap := info.TieredBillingSnapshot
				ready := snap != nil
				if ready && wants4K {
					ready = slices.Contains(snap.UsageSchema["resolution"].Enum, "4k") && snap.UsageFacts["resolution"] == "4k" && strings.Contains(snap.ExprString, `"4k"`)
				}
				if ready && wantsHDR {
					seconds, _ := snap.UsageFacts["hdr_seconds"].(float64)
					ready = seconds > 0 && billingexpr.UsedUsageKeys(snap.ExprString)["hdr_seconds"]
				}
				if !ready {
					return nil, service.TaskErrorWrapperLocal(errors.New("pricing is unavailable for this video specification"), "model_price_error", http.StatusServiceUnavailable)
				}
			}
		}
	}
	info.PriceData = priceData

	// 5. 计费估算：让适配器根据用户请求提供 OtherRatios（时长、分辨率等）
	//    必须在 ModelPriceHelperPerCall 之后调用（它会重建 PriceData）。
	//    ResolveOriginTask 可能已在 remix 路径中预设了 OtherRatios，此处合并。
	if info.TieredBillingSnapshot == nil && !legacyBillingPrepared {
		var estimatedRatios map[string]float64
		if validated, ok := adaptor.(channel.TaskValidatedBillingProvider); ok {
			var usageErr error
			estimatedRatios, usageErr = validated.EstimateBillingValidated(c, info)
			if usageErr != nil {
				return nil, service.TaskErrorWrapperLocal(usageErr, "plugin_usage_invalid", http.StatusBadRequest)
			}
		} else {
			estimatedRatios = adaptor.EstimateBilling(c, info)
		}
		if len(estimatedRatios) > 0 {
			for k, v := range estimatedRatios {
				info.PriceData.AddOtherRatio(k, v)
			}
		}
	}

	// 6. 将 OtherRatios 应用到基础额度（饱和转换，防止溢出成负数）
	if info.TieredBillingSnapshot == nil && !legacyBillingPrepared && !common.StringsContains(constant.TaskPricePatches, modelName) {
		quotaWithRatios := float64(info.PriceData.Quota)
		for _, ra := range info.PriceData.OtherRatios() {
			if ra != 1.0 {
				quotaWithRatios *= ra
			}
		}
		quota, clamp := common.QuotaFromFloatChecked(quotaWithRatios)
		info.PriceData.Quota = quota
		noteTaskQuotaClamp(info, clamp)
	}

	// 7. 预扣费：首次尝试创建计费会话；重试时会话已存在，换到更贵的渠道要在
	//    发起上游请求前补足预扣，余额不足就不发请求。
	if info.Billing != nil || !info.PriceData.FreeModel {
		info.ForcePreConsume = true
		if apiErr := service.PreConsumeBilling(c, info.PriceData.Quota, info); apiErr != nil {
			return nil, service.TaskErrorFromAPIError(apiErr)
		}
	}

	// 8. 构建请求体
	requestBody, err := adaptor.BuildRequestBody(c, info)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "build_request_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
	}
	// The egress request plugins check the body the attempt sends; the
	// reservation of a stopped attempt is refunded.
	requestBody, apiErr := requestplugin.TaskEgress(c, info, requestBody)
	if apiErr != nil {
		return nil, requestplugin.TaskError(apiErr)
	}

	// 9. 发送请求
	submitStartedAt := time.Now()
	resp, err := adaptor.DoRequest(c, info, requestBody)
	c.Set(TaskUpstreamSubmitMsKey, c.GetFloat64(TaskUpstreamSubmitMsKey)+time.Since(submitStartedAt).Seconds()*1000)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "do_request_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
	}
	// The TokenMart plugins keep the built-in adaptor's response contract: the
	// vendor request ID and retry hint, and its classified upstream errors.
	if resp != nil && constant.IsTokenMartVideoPlugin(platform) && officialNormalizer != nil {
		for _, header := range []string{"x-request-id", "Retry-After"} {
			if value := strings.TrimSpace(resp.Header.Get(header)); value != "" {
				c.Header(header, value)
			}
		}
		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			_, _, taskErr := officialNormalizer.DoResponse(c, resp, info)
			if taskErr == nil {
				taskErr = service.TaskErrorWrapper(fmt.Errorf("upstream status %d", resp.StatusCode), "fail_to_fetch_task", resp.StatusCode, common.UpstreamAddresses(c)...)
			}
			return nil, taskErr
		}
	}
	// 非 2xx 上游响应：默认统一包成 fail_to_fetch_task（保持既有各渠道行为）。
	// 但若适配器声明自己能分类上游错误响应（HandlesUpstreamErrorResponse），
	// 则交由其 DoResponse 处理，以便把上游代理层层包裹的真实错误（如客户端
	// duration 参数不合法被包成 502）还原成可读、状态码正确、可判定是否重试的错误。
	if resp != nil && (resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices) {
		handler, ok := adaptor.(channel.UpstreamErrorResponseHandler)
		if !ok || !handler.HandlesUpstreamErrorResponse() {
			responseBody, _ := io.ReadAll(resp.Body)
			return nil, service.TaskErrorWrapper(fmt.Errorf("%s", string(responseBody)), "fail_to_fetch_task", resp.StatusCode, common.UpstreamAddresses(c)...)
		}
	}

	// 10. 返回 OtherRatios 给下游（header 必须在 DoResponse 写 body 之前设置）
	otherRatios := info.PriceData.OtherRatios()
	if otherRatios == nil {
		otherRatios = map[string]float64{}
	}
	ratiosJSON, _ := common.Marshal(otherRatios)
	c.Header("X-New-Api-Other-Ratios", string(ratiosJSON))

	// 11. 解析响应
	var upstreamTaskID string
	var taskData []byte
	var taskErr *dto.TaskError
	var parsedResponse *channel.TaskSubmitResponse
	if parser, ok := adaptor.(channel.TaskSubmitResponseParser); ok {
		if resp == nil {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("task plugin returned no upstream response"), "plugin_submit_response_invalid", http.StatusBadGateway)
		}
		parsedResponse, taskErr = parser.ParseResponse(c, resp, info)
		if taskErr == nil && parsedResponse != nil {
			upstreamTaskID = parsedResponse.UpstreamTaskID
			taskData = parsedResponse.TaskData
		}
	} else {
		upstreamTaskID, taskData, taskErr = adaptor.DoResponse(c, resp, info)
	}
	if taskErr != nil {
		return nil, taskErr
	}
	if parsedResponse == nil && info.ChannelType == constant.ChannelTypeTaskPlugin {
		return nil, service.TaskErrorWrapperLocal(fmt.Errorf("task plugin returned no parsed response"), "plugin_submit_response_invalid", http.StatusBadGateway)
	}
	// Seed Audio links to the vendor's 24-hour storage; the client receives
	// links to the request's own result storage instead. A storage failure
	// keeps the vendor links, as image storage does.
	if platform == constant.SeedAudioPlugin && parsedResponse != nil && parsedResponse.Immediate != nil &&
		model.TaskStatus(parsedResponse.Immediate.Status) == model.TaskStatusSuccess {
		stored, storeErr := service.StoreSeedAudioOutputs(c.Request.Context(), taskData, info.ChannelOtherSettings.ImageOutputStrategy, info.ChannelSetting.Proxy)
		if storeErr != nil {
			logger.LogError(c, "seed audio output storage failed, keeping upstream links: "+storeErr.Error())
		} else {
			taskData = stored
			parsedResponse.TaskData = stored
			parsedResponse.Immediate.Url = gjson.GetBytes(stored, "content.audios.0.url").String()
		}
	}

	// 11. 提交后计费调整：让适配器根据上游实际返回调整 OtherRatios
	finalQuota := info.PriceData.Quota
	if info.TieredBillingSnapshot == nil {
		if adjustedRatios := adaptor.AdjustBillingOnSubmit(info, taskData); len(adjustedRatios) > 0 {
			previousRatios := info.PriceData.OtherRatios()
			info.PriceData.ReplaceOtherRatios(adjustedRatios)
			if len(info.PriceData.OtherRatios()) != len(adjustedRatios) {
				info.PriceData.ReplaceOtherRatios(previousRatios)
				return nil, service.TaskErrorWrapperLocal(fmt.Errorf("invalid upstream billing ratios"), "invalid_billing_ratio", http.StatusBadGateway)
			}
			// 基于调整后的 ratios 重新计算 quota
			info.PriceData.ReplaceOtherRatios(previousRatios)
			finalQuota = recalcQuotaFromRatios(info, adjustedRatios)
			info.PriceData.ReplaceOtherRatios(adjustedRatios)
			info.PriceData.Quota = finalQuota
		}
	}
	// A plugin may return a terminal failure directly from submit. In that case
	// there is no completed work to charge, even if pre-consume succeeded.
	if parsedResponse != nil && parsedResponse.Immediate != nil &&
		model.TaskStatus(parsedResponse.Immediate.Status) == model.TaskStatusFailure {
		finalQuota = 0
		info.PriceData.Quota = 0
	}
	if parsedResponse != nil && parsedResponse.Immediate != nil &&
		model.TaskStatus(parsedResponse.Immediate.Status) == model.TaskStatusSuccess &&
		info.TieredBillingSnapshot != nil && info.TieredBillingSnapshot.TaskUsageBilling {
		usage := make(map[string]any, len(info.TieredBillingSnapshot.UsageFacts)+len(parsedResponse.Immediate.UsageFacts))
		maps.Copy(usage, info.TieredBillingSnapshot.UsageFacts)
		maps.Copy(usage, parsedResponse.Immediate.UsageFacts)
		actual, settleErr := billingexpr.ComputeTieredQuotaWithRequest(info.TieredBillingSnapshot, billingexpr.TokenParams{}, info.TieredBillingSnapshot.TaskRequestInput(usage))
		if settleErr == nil {
			finalQuota = actual.ActualQuotaAfterGroup
			info.PriceData.Quota = finalQuota
			info.TieredBillingSnapshot.UsageFacts = usage
			noteTaskQuotaClamp(info, actual.Clamp)
		} else {
			common.SysError("task plugin immediate usage settlement error: " + settleErr.Error())
		}
	}

	result := &TaskSubmitResult{
		UpstreamTaskID: upstreamTaskID,
		TaskData:       taskData,
		Platform:       platform,
		Quota:          finalQuota,
	}
	if parsedResponse != nil {
		result.ClientResponse = parsedResponse.ClientResponse
		result.Immediate = parsedResponse.Immediate
		result.PluginState = parsedResponse.PluginState
		result.PluginKey = string(platform)
	}
	keepPin = true
	return result, nil
}

// recalcQuotaFromRatios 根据 adjustedRatios 重新计算 quota。
// 公式: baseQuota × ∏(ratio) — 其中 baseQuota 是不含 OtherRatios 的基础额度。
func recalcQuotaFromRatios(info *relaycommon.RelayInfo, ratios map[string]float64) int {
	// 从 PriceData 获取不含 OtherRatios 的基础价格
	baseQuota := float64(info.PriceData.Quota)
	// 先除掉原有的 OtherRatios 恢复基础额度
	for _, ra := range info.PriceData.OtherRatios() {
		if ra != 1.0 && ra > 0 {
			baseQuota /= ra
		}
	}
	// 应用新的 ratios
	result := baseQuota
	for _, ra := range ratios {
		if ra != 1.0 {
			result *= ra
		}
	}
	quota, clamp := common.QuotaFromFloatChecked(result)
	noteTaskQuotaClamp(info, clamp)
	return quota
}

// noteTaskQuotaClamp records the first quota saturation event onto the task's
// RelayInfo so LogTaskConsumption can surface it on the submit log's
// admin_info. First non-nil clamp wins.
func noteTaskQuotaClamp(info *relaycommon.RelayInfo, clamp *common.QuotaClamp) {
	if clamp == nil || info == nil {
		return
	}
	if info.QuotaClamp == nil {
		info.QuotaClamp = clamp
	}
}

var fetchRespBuilders = map[int]func(c *gin.Context) (respBody []byte, taskResp *dto.TaskError){
	relayconstant.RelayModeVideoFetchByID: videoFetchByIDRespBodyBuilder,
}

func RelayTaskFetch(c *gin.Context, relayMode int) (taskResp *dto.TaskError) {
	respBuilder, ok := fetchRespBuilders[relayMode]
	if !ok {
		return service.TaskErrorWrapperLocal(errors.New("invalid_relay_mode"), "invalid_relay_mode", http.StatusBadRequest)
	}

	respBody, taskErr := respBuilder(c)
	if taskErr != nil {
		return taskErr
	}
	if len(respBody) == 0 {
		respBody = []byte("{\"code\":\"success\",\"data\":null}")
	}

	c.Writer.Header().Set("Content-Type", "application/json")
	_, err := io.Copy(c.Writer, bytes.NewBuffer(respBody))
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "copy_response_body_failed", http.StatusInternalServerError)
		return
	}
	return
}

func sunoFetchRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	userId := c.GetInt("id")
	var condition = struct {
		IDs    []any  `json:"ids"`
		Action string `json:"action"`
	}{}
	err := c.BindJSON(&condition)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "invalid_request", http.StatusBadRequest)
		return
	}
	var tasks []any
	if len(condition.IDs) > 0 {
		ids := make([]string, 0, len(condition.IDs))
		for _, id := range condition.IDs {
			if value, ok := id.(string); ok {
				ids = append(ids, value)
			}
		}
		taskModels, err := model.GetByTaskIdsForPlatforms(userId, []constant.TaskPlatform{constant.TaskPlatformSuno}, ids)
		if err != nil {
			taskResp = service.TaskErrorWrapper(err, "get_tasks_failed", http.StatusInternalServerError)
			return
		}
		for _, task := range taskModels {
			tasks = append(tasks, TaskModel2Dto(task, false))
		}
	} else {
		tasks = make([]any, 0)
	}
	respBody, err = common.Marshal(dto.TaskResponse[[]any]{
		Code: "success",
		Data: tasks,
	})
	return
}

func sunoFetchByIDRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	taskId := c.Param("id")
	userId := c.GetInt("id")

	originTask, exist, err := model.GetByTaskId(userId, taskId)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "get_task_failed", http.StatusInternalServerError)
		return
	}
	if !exist {
		taskResp = service.TaskErrorWrapperLocal(errors.New("task_not_exist"), "task_not_exist", http.StatusBadRequest)
		return
	}

	respBody, err = common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: TaskModel2Dto(originTask, false),
	})
	return
}

func videoFetchByIDRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	taskId := c.Param("task_id")
	if taskId == "" {
		taskId = c.GetString("task_id")
	}
	userId := c.GetInt("id")

	originTask, exist, err := model.GetByTaskId(userId, taskId)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "get_task_failed", http.StatusInternalServerError)
		return
	}
	if !exist || !originTask.ResultRetrievable() {
		taskResp = service.TaskErrorWrapperLocal(errors.New("task_not_exist"), "task_not_exist", http.StatusBadRequest)
		return
	}

	isOpenAIVideoAPI := strings.HasPrefix(c.Request.RequestURI, "/v1/videos/")
	// ServiceInference, the Ark-protocol Doubao/VolcEngine channels and the
	// DashScope-protocol Ali channel back the documented downstream video API.
	// Keep both video query routes on the same public OpenAI-style contract and
	// never fall through to TaskDto, which exposes internal task, channel, and
	// billing data plus the raw upstream response.
	// Omni Flash answers with the built-in OpenAI video converter it replaced,
	// over the latest provider response polling stored.
	if originTask.Platform == constant.OmniFlashVideoPlugin {
		converter := getLegacyTaskAdaptor(constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeOpenAI))).(channel.OpenAIVideoConverter)
		body, err := converter.ConvertToOpenAIVideo(originTask)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "convert_to_openai_video_failed", http.StatusInternalServerError)
		}
		return body, nil
	}
	// The TokenMart plugins answer with the built-in ServiceInference converter.
	if constant.IsTokenMartVideoPlugin(originTask.Platform) {
		converter := getLegacyTaskAdaptor(constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeServiceInferenceVideo))).(channel.OpenAIVideoConverter)
		body, err := converter.ConvertToOpenAIVideo(originTask)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "convert_to_openai_video_failed", http.StatusInternalServerError)
		}
		return body, nil
	}
	if originTask.Platform == constant.WanOfficialVideoPlugin {
		converter := getLegacyTaskAdaptor(constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeAli))).(channel.OpenAIVideoConverter)
		body, err := converter.ConvertToOpenAIVideo(originTask)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "convert_to_openai_video_failed", http.StatusInternalServerError)
		}
		return body, nil
	}
	if constant.IsKlingOfficialVideoPlugin(originTask.Platform) && isOpenAIVideoAPI {
		video := dto.NewOpenAIVideo()
		video.ID, video.Model, video.Status = originTask.TaskID, originTask.Properties.OriginModelName, originTask.Status.ToVideoStatus()
		video.CreatedAt, video.CompletedAt = originTask.CreatedAt, originTask.FinishTime
		video.SetProgressStr(originTask.Progress)
		video.TaskID = originTask.TaskID
		if url := originTask.GetResultURL(); url != "" {
			video.ResultURL = url
			video.SetMetadata("url", url)
		}
		if originTask.Status == model.TaskStatusFailure {
			video.Error = &dto.OpenAIVideoError{Message: originTask.FailReason}
		}
		body, err := common.Marshal(video)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "marshal_response_failed", http.StatusInternalServerError)
		}
		return body, nil
	}
	switch originTask.Platform {
	case constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeServiceInferenceVideo)),
		constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeDoubaoVideo)),
		constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeVolcEngine)),
		constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeAli)):
		adaptor := GetTaskAdaptor(originTask.Platform)
		if adaptor == nil {
			taskResp = service.TaskErrorWrapperLocal(fmt.Errorf("invalid channel id: %d", originTask.ChannelId), "invalid_channel_id", http.StatusBadRequest)
			return
		}
		converter, ok := adaptor.(channel.OpenAIVideoConverter)
		if !ok {
			taskResp = service.TaskErrorWrapperLocal(fmt.Errorf("not_implemented:%s", originTask.Platform), "not_implemented", http.StatusNotImplemented)
			return
		}
		respBody, err = converter.ConvertToOpenAIVideo(originTask)
		if err != nil {
			taskResp = service.TaskErrorWrapper(err, "convert_to_openai_video_failed", http.StatusInternalServerError)
		}
		return
	}

	if strings.HasPrefix(originTask.Properties.OriginModelName, "seedance-2.0") {
		respBody, err = common.Marshal(BuildSeedance20VideoTaskResponse(originTask))
		if err != nil {
			taskResp = service.TaskErrorWrapper(err, "marshal_response_failed", http.StatusInternalServerError)
		}
		return
	}

	// Gemini/Vertex 支持实时查询：用户 fetch 时直接从上游拉取最新状态
	if realtimeResp := tryRealtimeFetch(c.Request.Context(), originTask, isOpenAIVideoAPI); len(realtimeResp) > 0 {
		respBody = realtimeResp
		return
	}

	// OpenAI Video API 格式: 走各 adaptor 的 ConvertToOpenAIVideo
	if isOpenAIVideoAPI {
		adaptor := GetTaskAdaptor(originTask.Platform)
		if adaptor == nil {
			taskResp = service.TaskErrorWrapperLocal(fmt.Errorf("invalid channel id: %d", originTask.ChannelId), "invalid_channel_id", http.StatusBadRequest)
			return
		}
		converter, ok := adaptor.(channel.OpenAIVideoConverter)
		if !ok {
			taskResp = service.TaskErrorWrapperLocal(fmt.Errorf("not_implemented:%s", originTask.Platform), "not_implemented", http.StatusNotImplemented)
			return
		}
		respBody, err = converter.ConvertToOpenAIVideo(originTask)
		if err != nil {
			taskResp = service.TaskErrorWrapper(err, "convert_to_openai_video_failed", http.StatusInternalServerError)
		}
		return
	}

	// 通用 TaskDto 格式
	respBody, err = common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: TaskModel2Dto(originTask, false),
	})
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "marshal_response_failed", http.StatusInternalServerError)
	}
	return
}

// TaskUpstreamSubmitMsKey accumulates, over every attempt, the time the
// upstream took to accept a task submission.
const TaskUpstreamSubmitMsKey = "task_upstream_submit_ms"

// tryRealtimeFetch 尝试从上游实时拉取 Gemini/Vertex 任务状态。
// 仅当渠道类型为 Gemini 或 Vertex 时触发；其他渠道或出错时返回 nil。
// 当非 OpenAI Video API 时，还会构建自定义格式的响应体。
func tryRealtimeFetch(ctx context.Context, task *model.Task, isOpenAIVideoAPI bool) []byte {
	channelModel, err := model.GetChannelById(task.ChannelId, true)
	if err != nil {
		return nil
	}
	if channelModel.Type != constant.ChannelTypeVertexAi && channelModel.Type != constant.ChannelTypeGemini {
		return nil
	}

	baseURL := constant.GetChannelBaseURL(channelModel.Type)
	if channelModel.GetBaseURL() != "" {
		baseURL = channelModel.GetBaseURL()
	}
	proxy := channelModel.GetSetting().Proxy
	key := task.PrivateData.Key
	if key == "" {
		key = channelModel.Key
	}
	adaptor := GetTaskAdaptor(constant.TaskPlatform(strconv.Itoa(channelModel.Type)))
	if adaptor == nil {
		return nil
	}
	adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelType:     channelModel.Type,
		ChannelId:       channelModel.Id,
		ChannelBaseUrl:  baseURL,
		ApiKey:          key,
		ChannelSetting:  channelModel.GetSetting(),
		HeadersOverride: channelModel.GetHeaderOverride(),
	}})

	resp, err := adaptor.FetchTask(baseURL, key, map[string]any{
		"task_id":        task.GetUpstreamTaskID(),
		"action":         task.Action,
		"model":          task.Properties.OriginModelName,
		"upstream_model": task.Properties.UpstreamModelName,
	}, proxy)
	if err != nil || resp == nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	ti, err := adaptor.ParseTaskResult(body)
	if err != nil || ti == nil {
		return nil
	}

	if err := service.ApplyVideoOutputStrategy(ctx, channelModel, task, ti); err != nil {
		return nil
	}
	if err := service.ApplyVideoTaskPollingResult(ctx, adaptor, task, ti, body); err != nil {
		return nil
	}

	// OpenAI Video API 由调用者的 ConvertToOpenAIVideo 分支处理
	if isOpenAIVideoAPI {
		return nil
	}

	// 非 OpenAI Video API: 构建自定义格式响应
	format := detectVideoFormat(body)
	out := map[string]any{
		"error":    nil,
		"format":   format,
		"metadata": nil,
		"status":   mapTaskStatusToSimple(task.Status),
		"task_id":  task.TaskID,
		"url":      task.GetResultURL(),
	}
	respBody, _ := common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: out,
	})
	return respBody
}

// detectVideoFormat 从 Gemini/Vertex 原始响应中探测视频格式
func detectVideoFormat(rawBody []byte) string {
	var raw map[string]any
	if err := common.Unmarshal(rawBody, &raw); err != nil {
		return "mp4"
	}
	respObj, ok := raw["response"].(map[string]any)
	if !ok {
		return "mp4"
	}
	vids, ok := respObj["videos"].([]any)
	if !ok || len(vids) == 0 {
		return "mp4"
	}
	v0, ok := vids[0].(map[string]any)
	if !ok {
		return "mp4"
	}
	mt, ok := v0["mimeType"].(string)
	if !ok || mt == "" || strings.Contains(mt, "mp4") {
		return "mp4"
	}
	return mt
}

// mapTaskStatusToSimple 将内部 TaskStatus 映射为简化状态字符串
func mapTaskStatusToSimple(status model.TaskStatus) string {
	switch status {
	case model.TaskStatusSuccess:
		return "succeeded"
	case model.TaskStatusFailure:
		return "failed"
	case model.TaskStatusQueued, model.TaskStatusSubmitted:
		return "queued"
	default:
		return "processing"
	}
}

func TaskModel2Dto(task *model.Task, includeUpstreamData bool) *dto.TaskDto {
	data := task.Data
	if !includeUpstreamData && strings.HasPrefix(task.Properties.OriginModelName, "grok-imagine-video") {
		if sanitized, err := common.Marshal(BuildGrokVideoTaskResponse(task)); err == nil {
			data = sanitized
		} else {
			data = nil
		}
	} else if !includeUpstreamData {
		data, _ = service.RedactUpstreamCharges(data)
	}
	return &dto.TaskDto{
		ID:         task.ID,
		CreatedAt:  task.CreatedAt,
		UpdatedAt:  task.UpdatedAt,
		TaskID:     task.TaskID,
		Platform:   string(task.Platform),
		UserId:     task.UserId,
		Group:      task.Group,
		ChannelId:  task.ChannelId,
		Quota:      task.Quota,
		Action:     constant.NormalizeTaskAction(task.Action),
		Status:     string(task.Status),
		FailReason: task.FailReason,
		ResultURL:  task.GetResultURL(),
		SubmitTime: task.SubmitTime,
		StartTime:  task.StartTime,
		FinishTime: task.FinishTime,
		Progress:   task.Progress,
		Properties: task.Properties,
		Username:   task.Username,
		Data:       data,
	}
}

// BuildGrokVideoTaskResponse exposes the stable Grok deferred-video contract
// across supported upstreams without leaking provider IDs or upstream cost.
func BuildGrokVideoTaskResponse(task *model.Task) map[string]any {
	var upstream map[string]any
	_ = common.Unmarshal(task.Data, &upstream)
	providerTask := upstream
	if wrappedTask, ok := upstream["task"].(map[string]any); ok {
		providerTask = wrappedTask
	}
	metadata, _ := providerTask["metadata"].(map[string]any)

	status := "pending"
	switch task.Status {
	case model.TaskStatusSuccess:
		status = "done"
	case model.TaskStatusFailure:
		status = "failed"
		if rawStatus, ok := providerTask["status"].(string); ok && rawStatus == "expired" {
			status = "expired"
		}
	}

	response := map[string]any{"status": status}
	if modelName := strings.TrimSpace(task.Properties.OriginModelName); modelName != "" {
		response["model"] = modelName
	}
	if status == "done" {
		video, _ := providerTask["video"].(map[string]any)
		if video == nil && metadata != nil {
			video, _ = metadata["video"].(map[string]any)
		}
		if video != nil {
			publicVideo := make(map[string]any, len(video))
			for key, value := range video {
				publicVideo[key] = value
			}
			if resultURL := strings.TrimSpace(task.GetResultURL()); resultURL != "" {
				publicVideo["url"] = resultURL
			}
			if _, ok := publicVideo["duration"]; !ok {
				if duration, ok := providerTask["duration_seconds"]; ok {
					publicVideo["duration"] = duration
				}
			}
			response["video"] = publicVideo
		} else if resultURL := task.GetResultURL(); resultURL != "" {
			publicVideo := map[string]any{"url": resultURL}
			if duration, ok := providerTask["duration_seconds"]; ok {
				publicVideo["duration"] = duration
			}
			response["video"] = publicVideo
		}
	}
	if progress, ok := providerTask["progress"]; ok {
		response["progress"] = progress
	} else if progress, ok := metadata["progress"]; ok {
		response["progress"] = progress
	} else if progress, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(task.Progress), "%")); err == nil {
		response["progress"] = progress
	}
	if status == "failed" || status == "expired" {
		if upstreamError, ok := providerTask["error"].(map[string]any); ok {
			response["error"] = upstreamError
		} else if upstreamError, ok := providerTask["error"].(string); ok && strings.TrimSpace(upstreamError) != "" {
			response["error"] = map[string]any{"message": upstreamError}
		} else if task.FailReason != "" {
			response["error"] = map[string]any{"message": task.FailReason}
		}
	}
	return response
}

// BuildSeedance20VideoTaskResponse exposes the compact client-facing contract
// for Seedance 2.0 task queries without leaking internal task or billing data.
func BuildSeedance20VideoTaskResponse(task *model.Task) map[string]any {
	status := "processing"
	switch task.Status {
	case model.TaskStatusSuccess:
		status = "success"
	case model.TaskStatusFailure:
		status = "failed"
	}

	progress, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(task.Progress), "%"))
	var upstream struct {
		ID string `json:"id"`
	}
	_ = common.Unmarshal(task.Data, &upstream)

	return map[string]any{
		"status":       status,
		"task_id":      task.TaskID,
		"video_id":     upstream.ID,
		"model":        task.Properties.OriginModelName,
		"progress":     progress,
		"video_url":    task.GetResultURL(),
		"created_at":   task.CreatedAt,
		"completed_at": task.FinishTime,
	}
}

// BuildDoubaoVideoTaskResponse converts a stored task into the response
// contract consumed by New API's built-in DoubaoVideo adaptor.
func BuildDoubaoVideoTaskResponse(task *model.Task) map[string]any {
	status := "processing"
	switch task.Status {
	case model.TaskStatusQueued, model.TaskStatusSubmitted:
		status = "queued"
	case model.TaskStatusSuccess:
		status = "succeeded"
	case model.TaskStatusFailure:
		status = "failed"
	}

	response := map[string]any{
		"id":         task.TaskID,
		"status":     status,
		"created_at": task.CreatedAt,
		"updated_at": task.UpdatedAt,
	}
	if task.Properties.OriginModelName != "" {
		response["model"] = task.Properties.OriginModelName
	}
	if resultURL := task.GetResultURL(); status == "succeeded" && resultURL != "" {
		response["content"] = map[string]any{"video_url": resultURL}
	}
	if status == "failed" {
		message := strings.TrimSpace(task.FailReason)
		if message == "" {
			message = "task failed"
		}
		response["error"] = map[string]any{"code": "generation_failed", "message": message}
	}

	var upstreamData struct {
		Usage struct {
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}
	if len(task.Data) > 0 && common.Unmarshal(task.Data, &upstreamData) == nil &&
		(upstreamData.Usage.CompletionTokens > 0 || upstreamData.Usage.TotalTokens > 0) {
		response["usage"] = upstreamData.Usage
	}
	return response
}

// BuildKlingVideo30TaskResponse exposes only the client-facing fields shared by
// Kling's official 3.0 and 4.0 APIs. Cost is the amount charged by this platform after
// settlement (including the task's frozen user-group ratio), not Kling's raw
// billing[].amount.
func BuildKlingVideo30TaskResponse(task *model.Task) map[string]any {
	modelName := task.Properties.OriginModelName
	if modelName == "" {
		modelName = task.Properties.UpstreamModelName
	}

	var upstream struct {
		RequestID string `json:"request_id"`
		Data      []struct {
			Usage *struct {
				InputDuration string `json:"input_duration"`
			} `json:"usage"`
			Outputs []struct {
				Type     string `json:"type"`
				Duration string `json:"duration"`
			} `json:"outputs"`
		} `json:"data"`
	}
	_ = common.Unmarshal(task.Data, &upstream)

	duration := 0.0
	if len(upstream.Data) > 0 {
		for _, output := range upstream.Data[0].Outputs {
			if output.Type != "video" {
				continue
			}
			duration, _ = strconv.ParseFloat(output.Duration, 64)
			break
		}
	}

	cost := decimal.Zero
	if common.QuotaPerUnit > 0 {
		exchangeRate := operation_setting.USDExchangeRate
		if exchangeRate <= 0 {
			exchangeRate = 1
		}
		cost = decimal.NewFromInt(int64(task.Quota)).
			Div(decimal.NewFromFloat(common.QuotaPerUnit)).
			Mul(decimal.NewFromFloat(exchangeRate))
	}

	response := map[string]any{
		"task_id":    task.TaskID,
		"status":     string(task.Status),
		"video_url":  task.GetResultURL(),
		"duration":   duration,
		"model":      modelName,
		"cost":       cost.String(),
		"request_id": upstream.RequestID,
	}
	if modelName == "kling-4.0" && len(upstream.Data) > 0 && upstream.Data[0].Usage != nil && upstream.Data[0].Usage.InputDuration != "" {
		response["usage"] = map[string]string{"input_duration": upstream.Data[0].Usage.InputDuration}
	}
	return response
}
