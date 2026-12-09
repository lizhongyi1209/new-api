package controller

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

type userBillModel struct {
	ModelName           string `json:"model_name"`
	Kind                string `json:"kind"`
	Count               int    `json:"count"`
	Quota               int    `json:"quota"`
	PromptTokens        int64  `json:"prompt_tokens"`
	CompletionTokens    int64  `json:"completion_tokens"`
	CacheReadTokens     int64  `json:"cache_read_tokens"`
	CacheCreationTokens int64  `json:"cache_creation_tokens"`
}

type userBillDay struct {
	Date   string           `json:"date"`
	Models []*userBillModel `json:"models"`
}

type userBillShare struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Quota int    `json:"quota"`
}

type userBill struct {
	Days   []*userBillDay   `json:"days"`
	Tokens []*userBillShare `json:"tokens"`
	Groups []*userBillShare `json:"groups"`
}

var (
	billImageModelPattern = regexp.MustCompile(`image|seedream|banana|imagen|flux|dall-e|midjourney|^mj[-_]`)
	billVideoModelPattern = regexp.MustCompile(`video|seedance|kling|veo|sora|hailuo|vidu|minimax-h3|omni_flash`)
)

// billModelKind tells text models from image and video ones, so token counts
// are only summed for text models. Endpoint types come first; many image and
// video models are served through chat or task routes, so names decide next.
func billModelKind(modelName string) string {
	endpoints := model.GetModelSupportEndpointTypes(modelName)
	if slices.Contains(endpoints, constant.EndpointTypeOpenAIVideo) {
		return "video"
	}
	name := strings.ToLower(modelName)
	if slices.Contains(endpoints, constant.EndpointTypeImageGeneration) ||
		common.IsImageGenerationModel(name) || billImageModelPattern.MatchString(name) {
		return "image"
	}
	if billVideoModelPattern.MatchString(name) {
		return "video"
	}
	return "text"
}

// GetUserBill returns the signed-in user's net spending (refunds deducted)
// per local day and model, plus totals per token and group, built from the
// hourly usage summary instead of the log table.
func GetUserBill(c *gin.Context) {
	userId := c.GetInt("id")
	startTimestamp, endTimestamp, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return
	}
	if _, err := limitLogTimeRange(startTimestamp, endTimestamp); err != nil {
		common.ApiError(c, err)
		return
	}
	tzOffsetMinutes, _ := strconv.Atoi(c.Query("tz_offset"))
	if tzOffsetMinutes < -14*60 || tzOffsetMinutes > 14*60 {
		common.ApiErrorMsg(c, "invalid tz_offset")
		return
	}
	tokenId, _ := strconv.Atoi(c.Query("token_id"))

	rows, err := model.GetUserBillQuotaData(userId, tokenId, startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	location := time.FixedZone("user", tzOffsetMinutes*60)
	days := map[string]map[string]*userBillModel{}
	tokens := map[int]*userBillShare{}
	groups := map[string]*userBillShare{}
	kinds := map[string]string{}
	for _, row := range rows {
		net := row.Quota - row.RefundQuota
		date := time.Unix(row.CreatedAt, 0).In(location).Format("2006-01-02")
		if days[date] == nil {
			days[date] = map[string]*userBillModel{}
		}
		usage := days[date][row.ModelName]
		if usage == nil {
			kind, known := kinds[row.ModelName]
			if !known {
				kind = billModelKind(row.ModelName)
				kinds[row.ModelName] = kind
			}
			usage = &userBillModel{ModelName: row.ModelName, Kind: kind}
			days[date][row.ModelName] = usage
		}
		usage.Count += row.Count
		usage.Quota += net
		if usage.Kind == "text" {
			usage.PromptTokens += row.PromptTokens
			usage.CompletionTokens += row.CompletionTokens
			usage.CacheReadTokens += row.CacheReadTokens
			usage.CacheCreationTokens += row.CacheCreationTokens
		}

		if tokens[row.TokenID] == nil {
			tokens[row.TokenID] = &userBillShare{}
		}
		tokens[row.TokenID].Count += row.Count
		tokens[row.TokenID].Quota += net
		if groups[row.UseGroup] == nil {
			groups[row.UseGroup] = &userBillShare{Name: row.UseGroup}
		}
		groups[row.UseGroup].Count += row.Count
		groups[row.UseGroup].Quota += net
	}

	tokenIds := make([]int, 0, len(tokens))
	for id := range tokens {
		tokenIds = append(tokenIds, id)
	}
	names, err := model.GetUserTokenNames(userId, tokenIds)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for id, share := range tokens {
		share.Name = names[id]
		if share.Name == "" {
			share.Name = "#" + strconv.Itoa(id)
		}
	}

	bill := &userBill{
		Days:   make([]*userBillDay, 0, len(days)),
		Tokens: make([]*userBillShare, 0, len(tokens)),
		Groups: make([]*userBillShare, 0, len(groups)),
	}
	for date, models := range days {
		day := &userBillDay{Date: date, Models: make([]*userBillModel, 0, len(models))}
		for _, usage := range models {
			day.Models = append(day.Models, usage)
		}
		slices.SortFunc(day.Models, func(a, b *userBillModel) int { return b.Quota - a.Quota })
		bill.Days = append(bill.Days, day)
	}
	slices.SortFunc(bill.Days, func(a, b *userBillDay) int {
		if a.Date < b.Date {
			return -1
		}
		if a.Date > b.Date {
			return 1
		}
		return 0
	})
	for _, share := range tokens {
		bill.Tokens = append(bill.Tokens, share)
	}
	for _, share := range groups {
		bill.Groups = append(bill.Groups, share)
	}
	byQuota := func(a, b *userBillShare) int { return b.Quota - a.Quota }
	slices.SortFunc(bill.Tokens, byQuota)
	slices.SortFunc(bill.Groups, byQuota)
	common.ApiSuccess(c, bill)
}
