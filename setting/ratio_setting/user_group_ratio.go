package ratio_setting

import (
	"fmt"
	"math"
	"strings"
	"sync"
)

// Sources of the group ratio a request is billed with, most specific first.
const (
	GroupRatioSourceUserModel   = "user_group_model"
	GroupRatioSourceUserGroup   = "user_group"
	GroupRatioSourceGroupModel  = "group_model"
	GroupRatioSourceUserSpecial = "user_group_special"
	GroupRatioSourceGroup       = "group"
)

// UserGroupRatioRule prices one user in one using group. An empty ModelName
// is the user's ratio for the whole group; otherwise it is the ratio for that
// exact model. Ratios are final: they are not combined with other rules.
type UserGroupRatioRule struct {
	UserId    int
	Group     string
	ModelName string
	Ratio     float64
}

type userGroupRatios struct {
	groups map[string]float64
	models map[string]map[string]float64
}

var (
	userGroupRatioMu    sync.RWMutex
	userGroupRatioStore = map[int]*userGroupRatios{}
)

// ReplaceUserGroupRatios swaps the in-memory per-user rules for rules. The
// store is rebuilt from the database on start, on every option sync and
// right after rules are saved, so billing never reads the table.
func ReplaceUserGroupRatios(rules []UserGroupRatioRule) {
	next := make(map[int]*userGroupRatios)
	for _, rule := range rules {
		entry := next[rule.UserId]
		if entry == nil {
			entry = &userGroupRatios{groups: map[string]float64{}, models: map[string]map[string]float64{}}
			next[rule.UserId] = entry
		}
		if rule.ModelName == "" {
			entry.groups[rule.Group] = rule.Ratio
			continue
		}
		if entry.models[rule.Group] == nil {
			entry.models[rule.Group] = map[string]float64{}
		}
		entry.models[rule.Group][rule.ModelName] = rule.Ratio
	}
	userGroupRatioMu.Lock()
	userGroupRatioStore = next
	userGroupRatioMu.Unlock()
}

// GetUserGroupRatio returns the user's ratio for a whole using group.
func GetUserGroupRatio(userId int, group string) (float64, bool) {
	userGroupRatioMu.RLock()
	defer userGroupRatioMu.RUnlock()
	entry := userGroupRatioStore[userId]
	if entry == nil {
		return 0, false
	}
	ratio, ok := entry.groups[group]
	return ratio, ok
}

// GetUserGroupModelRatio returns the user's ratio for one exact model in a
// using group.
func GetUserGroupModelRatio(userId int, group, modelName string) (float64, bool) {
	userGroupRatioMu.RLock()
	defer userGroupRatioMu.RUnlock()
	entry := userGroupRatioStore[userId]
	if entry == nil || entry.models[group] == nil {
		return 0, false
	}
	ratio, ok := entry.models[group][modelName]
	return ratio, ok
}

// UserGroupRatioGroups lists the using groups in which the user has any rule.
func UserGroupRatioGroups(userId int) []string {
	userGroupRatioMu.RLock()
	defer userGroupRatioMu.RUnlock()
	entry := userGroupRatioStore[userId]
	if entry == nil {
		return nil
	}
	seen := map[string]bool{}
	var groups []string
	for group := range entry.groups {
		if !seen[group] {
			seen[group] = true
			groups = append(groups, group)
		}
	}
	for group := range entry.models {
		if !seen[group] {
			seen[group] = true
			groups = append(groups, group)
		}
	}
	return groups
}

// ValidateUserGroupRatioRule applies the same bounds as the per-model group
// ratios; model names must be exact (no * prefix rules).
func ValidateUserGroupRatioRule(rule UserGroupRatioRule) error {
	if rule.UserId <= 0 {
		return fmt.Errorf("user group ratio: invalid user id %d", rule.UserId)
	}
	if strings.TrimSpace(rule.Group) == "" {
		return fmt.Errorf("user group ratio: group must not be empty")
	}
	if strings.Contains(rule.ModelName, "*") {
		return fmt.Errorf("user group ratio: model %q must be an exact model name", rule.ModelName)
	}
	if strings.TrimSpace(rule.ModelName) != rule.ModelName {
		return fmt.Errorf("user group ratio: model %q has surrounding spaces", rule.ModelName)
	}
	if math.IsNaN(rule.Ratio) || math.IsInf(rule.Ratio, 0) || rule.Ratio <= 0 || rule.Ratio > MaxGroupModelRatio {
		return fmt.Errorf("user group ratio: ratio for %s must be greater than 0 and at most %g", rule.Group, MaxGroupModelRatio)
	}
	return nil
}

// ResolveUserGroupRatio extends ResolveGroupRatio with the per-user rules:
// user + group + model, then user + group, then the existing group rules.
// A matched user rule is the final ratio.
func ResolveUserGroupRatio(userId int, userGroup, usingGroup, modelName string) GroupRatioResolution {
	res := ResolveGroupRatio(userGroup, usingGroup, modelName)
	switch {
	case res.HasModelRatio:
		res.Source = GroupRatioSourceGroupModel
	case res.HasSpecialRatio:
		res.Source = GroupRatioSourceUserSpecial
	default:
		res.Source = GroupRatioSourceGroup
	}
	if userId <= 0 {
		return res
	}
	if ratio, ok := GetUserGroupModelRatio(userId, usingGroup, modelName); ok {
		res.Ratio, res.Source, res.HasUserRatio = ratio, GroupRatioSourceUserModel, true
		return res
	}
	if ratio, ok := GetUserGroupRatio(userId, usingGroup); ok {
		res.Ratio, res.Source, res.HasUserRatio = ratio, GroupRatioSourceUserGroup, true
	}
	return res
}
