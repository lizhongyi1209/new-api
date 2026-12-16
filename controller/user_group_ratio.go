package controller

import (
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

type userGroupRatioSaveRequest struct {
	Users []model.UserGroupRatioUserInput `json:"users"`
}

// GetUserGroupRatios lists every user with per-user group ratios.
func GetUserGroupRatios(c *gin.Context) {
	users, err := model.ListUserGroupRatios()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, users)
}

// SaveUserGroupRatios replaces the rules of each user in the request.
func SaveUserGroupRatios(c *gin.Context) {
	var req userGroupRatioSaveRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiError(c, err)
		return
	}
	users, err := model.NormalizeUserGroupRatioInput(req.Users)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.SaveUserGroupRatios(users, c.GetInt("id")); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// userGroupRatioPreviewRow is one changed rule with its estimated effect.
type userGroupRatioPreviewRow struct {
	UserId     int            `json:"user_id"`
	Username   string         `json:"username"`
	Group      string         `json:"group"`
	Model      string         `json:"model"`
	Kind       string         `json:"kind"`
	OldRatio   float64        `json:"old_ratio"`
	NewRatio   float64        `json:"new_ratio"`
	Quota7d    int64          `json:"quota_7d"`
	EstQuota7d int64          `json:"estimated_quota_7d"`
	HasUsage   bool           `json:"has_usage"`
	Pricing    *model.Pricing `json:"pricing,omitempty"`
}

// userRatioRuleSet is one user's proposed rules, keyed for lookups.
type userRatioRuleSet struct {
	groups map[string]float64
	models map[string]map[string]float64
}

func newUserRatioRuleSet(rules []model.UserGroupRatioRuleInput) userRatioRuleSet {
	set := userRatioRuleSet{groups: map[string]float64{}, models: map[string]map[string]float64{}}
	for _, rule := range rules {
		if rule.Model == "" {
			set.groups[rule.Group] = rule.Ratio
			continue
		}
		if set.models[rule.Group] == nil {
			set.models[rule.Group] = map[string]float64{}
		}
		set.models[rule.Group][rule.Model] = rule.Ratio
	}
	return set
}

// ratio is the billed ratio under the proposed rules, using the same order
// as ratio_setting.ResolveUserGroupRatio.
func (s userRatioRuleSet) ratio(userGroup, group, modelName string) float64 {
	if ratio, ok := s.models[group][modelName]; ok && modelName != "" {
		return ratio
	}
	if ratio, ok := s.groups[group]; ok {
		return ratio
	}
	return ratio_setting.ResolveGroupRatio(userGroup, group, modelName).Ratio
}

// PreviewUserGroupRatios estimates what saving the proposed rules changes:
// for every added, changed or removed rule the old and new ratio and, from
// the user's last 7 days of usage, the charge before and after.
func PreviewUserGroupRatios(c *gin.Context) {
	var req userGroupRatioSaveRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiError(c, err)
		return
	}
	users, err := model.NormalizeUserGroupRatioInput(req.Users)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	ids := make([]int, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.UserId)
	}
	current, err := model.ListUserGroupRatios()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	currentRules := map[int][]model.UserGroupRatioRuleInput{}
	for _, view := range current {
		currentRules[view.UserId] = view.Rules
	}
	since := time.Now().Add(-7 * 24 * time.Hour).Unix()
	usage, err := model.SumUserModelQuotaSince(ids, since)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	usageByUser := map[int]map[string]map[string]int64{}
	for _, row := range usage {
		if usageByUser[row.UserId] == nil {
			usageByUser[row.UserId] = map[string]map[string]int64{}
		}
		if usageByUser[row.UserId][row.Group] == nil {
			usageByUser[row.UserId][row.Group] = map[string]int64{}
		}
		usageByUser[row.UserId][row.Group][row.ModelName] += row.Quota
	}
	pricingByModel := map[string]model.Pricing{}
	for _, item := range model.GetPricing() {
		pricingByModel[item.ModelName] = item
	}

	rows := make([]userGroupRatioPreviewRow, 0)
	var totalOld, totalNew int64
	for _, input := range users {
		user, err := model.GetUserById(input.UserId, false)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		oldSet := newUserRatioRuleSet(currentRules[input.UserId])
		newSet := newUserRatioRuleSet(input.Rules)
		keys := map[[2]string]bool{}
		for _, rules := range [][]model.UserGroupRatioRuleInput{currentRules[input.UserId], input.Rules} {
			for _, rule := range rules {
				keys[[2]string{rule.Group, rule.Model}] = true
			}
		}
		for key := range keys {
			group, modelName := key[0], key[1]
			oldRule, oldOk := lookupRule(oldSet, group, modelName)
			newRule, newOk := lookupRule(newSet, group, modelName)
			if oldOk == newOk && oldRule == newRule {
				continue
			}
			row := userGroupRatioPreviewRow{
				UserId: input.UserId, Username: user.Username, Group: group, Model: modelName,
				Kind: previewKind(oldOk, newOk),
			}
			affected := []string{modelName}
			if modelName == "" {
				affected = nil
				for usedModel := range usageByUser[input.UserId][group] {
					if _, own := newSet.models[group][usedModel]; own {
						continue
					}
					affected = append(affected, usedModel)
				}
				row.OldRatio = oldSet.ratio(user.Group, group, "")
				row.NewRatio = newSet.ratio(user.Group, group, "")
			} else {
				row.OldRatio = oldSet.ratio(user.Group, group, modelName)
				row.NewRatio = newSet.ratio(user.Group, group, modelName)
				if item, ok := pricingByModel[modelName]; ok {
					row.Pricing = &item
				}
			}
			for _, usedModel := range affected {
				quota, ok := usageByUser[input.UserId][group][usedModel]
				if !ok || quota <= 0 {
					continue
				}
				oldRatio := oldSet.ratio(user.Group, group, usedModel)
				newRatio := newSet.ratio(user.Group, group, usedModel)
				row.HasUsage = true
				row.Quota7d += quota
				if oldRatio > 0 {
					row.EstQuota7d += int64(common.QuotaRound(float64(quota) * newRatio / oldRatio))
				} else {
					row.EstQuota7d += quota
				}
			}
			totalOld += row.Quota7d
			totalNew += row.EstQuota7d
			rows = append(rows, row)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"rows":               rows,
			"quota_7d":           totalOld,
			"estimated_quota_7d": totalNew,
		},
	})
}

func lookupRule(set userRatioRuleSet, group, modelName string) (float64, bool) {
	if modelName == "" {
		ratio, ok := set.groups[group]
		return ratio, ok
	}
	ratio, ok := set.models[group][modelName]
	return ratio, ok
}

func previewKind(before, after bool) string {
	switch {
	case !before && after:
		return "added"
	case before && !after:
		return "removed"
	default:
		return "changed"
	}
}
