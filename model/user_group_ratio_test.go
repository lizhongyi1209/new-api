package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupUserGroupRatioDB(t *testing.T) {
	t.Helper()
	previous := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&User{}, &UserGroupRatio{}, &SystemTask{}))
	DB = db
	previousRatios := ratio_setting.GroupRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"deepseek-hs":0.8}`))
	t.Cleanup(func() {
		DB = previous
		ratio_setting.ReplaceUserGroupRatios(nil)
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousRatios))
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.Create(&[]User{
		{Id: 229, Username: "qinxiaofeng", Group: "vip-qyjc-self", AffCode: "a229"},
		{Id: 640, Username: "19941263981", Group: "vip-cai", AffCode: "a640"},
		{Id: 999, Username: "deleted-user", Group: "default", AffCode: "a999"},
	}).Error)
}

func TestSaveUserGroupRatiosReplacesRulesAndReloadsCache(t *testing.T) {
	setupUserGroupRatioDB(t)
	users, err := NormalizeUserGroupRatioInput([]UserGroupRatioUserInput{
		{UserId: 229, Rules: []UserGroupRatioRuleInput{
			{Group: "deepseek-hs", Ratio: 0.4},
			{Group: "deepseek-hs", Model: "deepseek-v4.1-flash-1214", Ratio: 0.5},
		}},
		{UserId: 640, Rules: []UserGroupRatioRuleInput{{Group: "deepseek-hs", Model: "DeepSeek-V4.1-Flash-1017", Ratio: 0.75}}},
	})
	require.NoError(t, err)
	require.NoError(t, SaveUserGroupRatios(users, 1))

	got, ok := ratio_setting.GetUserGroupModelRatio(229, "deepseek-hs", "deepseek-v4.1-flash-1214")
	require.True(t, ok)
	assert.Equal(t, 0.5, got)
	got, ok = ratio_setting.GetUserGroupRatio(229, "deepseek-hs")
	require.True(t, ok)
	assert.Equal(t, 0.4, got)

	listed, err := ListUserGroupRatios()
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, "qinxiaofeng", listed[0].Username)
	assert.Equal(t, "vip-qyjc-self", listed[0].UserGroup)
	assert.Len(t, listed[0].Rules, 2)

	// Saving a user with no rules removes theirs and leaves the others.
	require.NoError(t, SaveUserGroupRatios([]UserGroupRatioUserInput{{UserId: 229}}, 1))
	_, ok = ratio_setting.GetUserGroupRatio(229, "deepseek-hs")
	assert.False(t, ok)
	_, ok = ratio_setting.GetUserGroupModelRatio(640, "deepseek-hs", "DeepSeek-V4.1-Flash-1017")
	assert.True(t, ok)
	var tasks int64
	require.NoError(t, DB.Model(&SystemTask{}).Count(&tasks).Error)
	assert.Equal(t, int64(2), tasks, "each save tells the other nodes to reload")
}

func TestLoadUserGroupRatiosIgnoresDeletedUsers(t *testing.T) {
	setupUserGroupRatioDB(t)
	require.NoError(t, SaveUserGroupRatios([]UserGroupRatioUserInput{
		{UserId: 999, Rules: []UserGroupRatioRuleInput{{Group: "deepseek-hs", Ratio: 0.1}}},
	}, 1))
	_, ok := ratio_setting.GetUserGroupRatio(999, "deepseek-hs")
	require.True(t, ok)

	require.NoError(t, DB.Model(&User{}).Where("id = ?", 999).Update("deleted_at", time.Now()).Error)
	require.NoError(t, LoadUserGroupRatios())
	_, ok = ratio_setting.GetUserGroupRatio(999, "deepseek-hs")
	assert.False(t, ok)
}

func TestNormalizeUserGroupRatioInputRejectsInvalidRules(t *testing.T) {
	setupUserGroupRatioDB(t)
	invalid := [][]UserGroupRatioUserInput{
		{{UserId: 229, Rules: []UserGroupRatioRuleInput{{Group: "deepseek-hs", Model: "deepseek-*", Ratio: 0.5}}}},
		{{UserId: 229, Rules: []UserGroupRatioRuleInput{{Group: "deepseek-hs", Ratio: 0}}}},
		{{UserId: 229, Rules: []UserGroupRatioRuleInput{{Group: "deepseek-hs", Ratio: 101}}}},
		{{UserId: 229, Rules: []UserGroupRatioRuleInput{{Group: "missing-group", Ratio: 0.5}}}},
		{{UserId: 229, Rules: []UserGroupRatioRuleInput{{Group: "deepseek-hs", Ratio: 0.5}, {Group: "deepseek-hs", Ratio: 0.6}}}},
		{{UserId: 229}, {UserId: 229}},
	}
	for _, users := range invalid {
		_, err := NormalizeUserGroupRatioInput(users)
		assert.Error(t, err, users)
	}
	assert.Error(t, SaveUserGroupRatios([]UserGroupRatioUserInput{{UserId: 12345}}, 1), "unknown users are rejected")
}
