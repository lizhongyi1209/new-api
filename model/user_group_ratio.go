package model

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"gorm.io/gorm"
)

// UserGroupRatio prices one user in one using group: ModelName "" is the
// user's ratio for the whole group, otherwise the ratio for that exact model.
// The ratio is final (see ratio_setting.ResolveUserGroupRatio).
type UserGroupRatio struct {
	Id         int     `json:"id"`
	UserId     int     `json:"user_id" gorm:"not null;uniqueIndex:idx_user_group_ratio_rule,priority:1"`
	UsingGroup string  `json:"group" gorm:"type:varchar(64);not null;uniqueIndex:idx_user_group_ratio_rule,priority:2"`
	ModelName  string  `json:"model" gorm:"type:varchar(191);not null;default:'';uniqueIndex:idx_user_group_ratio_rule,priority:3"`
	Ratio      float64 `json:"ratio" gorm:"not null"`
	UpdatedAt  int64   `json:"updated_at" gorm:"bigint"`
	UpdatedBy  int     `json:"updated_by"`
}

func (UserGroupRatio) TableName() string {
	return "user_group_ratios"
}

// LoadUserGroupRatios rebuilds the in-memory per-user rules from the table.
// Rules of deleted users are skipped: those users cannot send requests.
func LoadUserGroupRatios() error {
	if DB == nil {
		return nil
	}
	var rows []UserGroupRatio
	err := DB.Model(&UserGroupRatio{}).
		Joins("JOIN users ON users.id = user_group_ratios.user_id AND users.deleted_at IS NULL").
		Select("user_group_ratios.*").
		Find(&rows).Error
	if err != nil {
		return err
	}
	rules := make([]ratio_setting.UserGroupRatioRule, 0, len(rows))
	for _, row := range rows {
		rules = append(rules, ratio_setting.UserGroupRatioRule{
			UserId: row.UserId, Group: row.UsingGroup, ModelName: row.ModelName, Ratio: row.Ratio,
		})
	}
	ratio_setting.ReplaceUserGroupRatios(rules)
	return nil
}

// UserGroupRatioRuleInput is one rule of a user as the editor sends it.
type UserGroupRatioRuleInput struct {
	Group string  `json:"group"`
	Model string  `json:"model"`
	Ratio float64 `json:"ratio"`
}

// UserGroupRatioUserInput replaces every rule of one user.
type UserGroupRatioUserInput struct {
	UserId int                       `json:"user_id"`
	Rules  []UserGroupRatioRuleInput `json:"rules"`
}

// UserGroupRatioUserView is one user and their rules for the editor.
type UserGroupRatioUserView struct {
	UserId    int                       `json:"user_id"`
	Username  string                    `json:"username"`
	UserGroup string                    `json:"user_group"`
	Rules     []UserGroupRatioRuleInput `json:"rules"`
}

// NormalizeUserGroupRatioInput validates the rules and rejects duplicates.
func NormalizeUserGroupRatioInput(users []UserGroupRatioUserInput) ([]UserGroupRatioUserInput, error) {
	seenUsers := map[int]bool{}
	out := make([]UserGroupRatioUserInput, 0, len(users))
	for _, user := range users {
		if seenUsers[user.UserId] {
			return nil, fmt.Errorf("user %d appears more than once", user.UserId)
		}
		seenUsers[user.UserId] = true
		seenRules := map[string]bool{}
		normalized := UserGroupRatioUserInput{UserId: user.UserId, Rules: make([]UserGroupRatioRuleInput, 0, len(user.Rules))}
		for _, rule := range user.Rules {
			rule.Group = strings.TrimSpace(rule.Group)
			if err := ratio_setting.ValidateUserGroupRatioRule(ratio_setting.UserGroupRatioRule{
				UserId: user.UserId, Group: rule.Group, ModelName: rule.Model, Ratio: rule.Ratio,
			}); err != nil {
				return nil, err
			}
			if !ratio_setting.ContainsGroupRatio(rule.Group) {
				return nil, fmt.Errorf("group %s does not exist", rule.Group)
			}
			key := rule.Group + "\x00" + rule.Model
			if seenRules[key] {
				return nil, fmt.Errorf("user %d has two rules for %s %s", user.UserId, rule.Group, rule.Model)
			}
			seenRules[key] = true
			normalized.Rules = append(normalized.Rules, rule)
		}
		out = append(out, normalized)
	}
	return out, nil
}

// ListUserGroupRatios returns every active user that has rules, with them.
func ListUserGroupRatios() ([]UserGroupRatioUserView, error) {
	var rows []UserGroupRatio
	if err := DB.Order("user_id, using_group, model_name").Find(&rows).Error; err != nil {
		return nil, err
	}
	byUser := map[int]*UserGroupRatioUserView{}
	var ids []int
	for _, row := range rows {
		view := byUser[row.UserId]
		if view == nil {
			view = &UserGroupRatioUserView{UserId: row.UserId}
			byUser[row.UserId] = view
			ids = append(ids, row.UserId)
		}
		view.Rules = append(view.Rules, UserGroupRatioRuleInput{Group: row.UsingGroup, Model: row.ModelName, Ratio: row.Ratio})
	}
	if len(ids) == 0 {
		return []UserGroupRatioUserView{}, nil
	}
	var users []User
	if err := DB.Select("id", "username", commonGroupCol).Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	result := make([]UserGroupRatioUserView, 0, len(users))
	for _, user := range users {
		view := byUser[user.Id]
		view.Username, view.UserGroup = user.Username, user.Group
		result = append(result, *view)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UserId < result[j].UserId })
	return result, nil
}

// SaveUserGroupRatios replaces the rules of each listed user in one
// transaction, then reloads the in-memory rules and tells the other nodes.
func SaveUserGroupRatios(users []UserGroupRatioUserInput, actor int) error {
	ids := make([]int, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.UserId)
	}
	if len(ids) > 0 {
		var count int64
		if err := DB.Model(&User{}).Where("id IN ?", ids).Count(&count).Error; err != nil {
			return err
		}
		if int(count) != len(ids) {
			return errors.New("some users do not exist")
		}
	}
	now := common.GetTimestamp()
	err := DB.Transaction(func(tx *gorm.DB) error {
		for _, user := range users {
			if err := tx.Where("user_id = ?", user.UserId).Delete(&UserGroupRatio{}).Error; err != nil {
				return err
			}
			if len(user.Rules) == 0 {
				continue
			}
			rows := make([]UserGroupRatio, 0, len(user.Rules))
			for _, rule := range user.Rules {
				rows = append(rows, UserGroupRatio{
					UserId: user.UserId, UsingGroup: rule.Group, ModelName: rule.Model,
					Ratio: rule.Ratio, UpdatedAt: now, UpdatedBy: actor,
				})
			}
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		return bumpSyncTopic(tx, SyncTopicOptions)
	})
	if err != nil {
		return err
	}
	return LoadUserGroupRatios()
}

// UserModelQuota is a user's charged quota on one model in one group.
type UserModelQuota struct {
	UserId    int    `json:"user_id" gorm:"column:user_id"`
	Group     string `json:"group" gorm:"column:using_group"`
	ModelName string `json:"model" gorm:"column:model_name"`
	Quota     int64  `json:"quota" gorm:"column:quota"`
}

// SumUserModelQuotaSince totals consume-log quota per user, group and model
// since the given time, for the users listed.
func SumUserModelQuotaSince(userIds []int, since int64) ([]UserModelQuota, error) {
	if len(userIds) == 0 {
		return nil, nil
	}
	var rows []UserModelQuota
	err := LOG_DB.Table("logs").
		Select("user_id, "+logGroupCol+" AS using_group, model_name, SUM(quota) AS quota").
		Where("type = ? AND created_at >= ? AND user_id IN ?", LogTypeConsume, since, userIds).
		Group("user_id, " + logGroupCol + ", model_name").
		Scan(&rows).Error
	return rows, err
}
