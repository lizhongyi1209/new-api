package ratio_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func useUserGroupRatios(t *testing.T, rules []UserGroupRatioRule) {
	t.Helper()
	ReplaceUserGroupRatios(rules)
	t.Cleanup(func() { ReplaceUserGroupRatios(nil) })
}

// Production shape: deepseek-hs is 0.8, vip-qyjc-self pays 0.4 there.
const deepseekGroupRatios = `{"default":1,"deepseek-hs":0.8}`
const deepseekSpecial = `{"vip-qyjc-self":{"deepseek-hs":0.4},"vip-cai":{"deepseek-hs":0.7}}`

func TestResolveUserGroupRatioWithoutUserRulesMatchesGroupRules(t *testing.T) {
	useGroupRatioSettings(t, deepseekGroupRatios, deepseekSpecial, `{"deepseek-hs":{"deepseek-v4.1-flash-1214":0.9}}`)
	useUserGroupRatios(t, nil)
	for _, tc := range []struct {
		userId    int
		userGroup string
		model     string
	}{
		{229, "vip-qyjc-self", "DeepSeek-V4.1-Flash-1017"},
		{229, "vip-qyjc-self", "deepseek-v4.1-flash-1214"},
		{0, "default", "deepseek-v4.1-flash-1214"},
		{7, "default", "DeepSeek-V4.1-Flash-1017"},
	} {
		want := ResolveGroupRatio(tc.userGroup, "deepseek-hs", tc.model)
		got := ResolveUserGroupRatio(tc.userId, tc.userGroup, "deepseek-hs", tc.model)
		assert.Equal(t, want.Ratio, got.Ratio, tc)
		assert.False(t, got.HasUserRatio)
	}
}

func TestResolveUserGroupRatioPrecedence(t *testing.T) {
	useGroupRatioSettings(t, deepseekGroupRatios, deepseekSpecial, `{"deepseek-hs":{"deepseek-v4.1-flash-1214":0.9}}`)
	useUserGroupRatios(t, []UserGroupRatioRule{
		{UserId: 229, Group: "deepseek-hs", Ratio: 0.4},
		{UserId: 229, Group: "deepseek-hs", ModelName: "deepseek-v4.1-flash-1214", Ratio: 0.5},
		// User 640 only prices one model; the group keeps its old rules.
		{UserId: 640, Group: "deepseek-hs", ModelName: "DeepSeek-V4.1-Flash-1017", Ratio: 0.75},
		// User 7 has only a group ratio; group per-model rules no longer apply (rule A).
		{UserId: 7, Group: "deepseek-hs", Ratio: 0.6},
	})
	cases := []struct {
		name      string
		userId    int
		userGroup string
		model     string
		want      float64
		source    string
	}{
		{"user + group + model wins", 229, "vip-qyjc-self", "deepseek-v4.1-flash-1214", 0.5, GroupRatioSourceUserModel},
		{"user + group covers other models", 229, "vip-qyjc-self", "DeepSeek-V4.1-Flash-1017", 0.4, GroupRatioSourceUserGroup},
		{"model rule only, priced model", 640, "vip-cai", "DeepSeek-V4.1-Flash-1017", 0.75, GroupRatioSourceUserModel},
		{"model rule only, other model keeps special", 640, "vip-cai", "DeepSeek-V4.1-Flash-261017", 0.7, GroupRatioSourceUserSpecial},
		{"model rule only, other model keeps group model rule", 640, "vip-cai", "deepseek-v4.1-flash-1214", 0.7875, GroupRatioSourceGroupModel},
		{"user group ratio is final, no proportion", 7, "default", "deepseek-v4.1-flash-1214", 0.6, GroupRatioSourceUserGroup},
		{"other users unaffected", 8, "default", "deepseek-v4.1-flash-1214", 0.9, GroupRatioSourceGroupModel},
		{"other users unaffected, group ratio", 8, "default", "DeepSeek-V4.1-Flash-1017", 0.8, GroupRatioSourceGroup},
		{"rules are per group", 229, "vip-qyjc-self", "x", 1, GroupRatioSourceGroup},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			group := "deepseek-hs"
			if tc.name == "rules are per group" {
				group = "default"
			}
			got := ResolveUserGroupRatio(tc.userId, tc.userGroup, group, tc.model)
			assert.InDelta(t, tc.want, got.Ratio, 1e-9)
			assert.Equal(t, tc.source, got.Source)
		})
	}
}

func TestReplaceUserGroupRatiosRefreshesRules(t *testing.T) {
	useGroupRatioSettings(t, deepseekGroupRatios, deepseekSpecial, "{}")
	useUserGroupRatios(t, []UserGroupRatioRule{{UserId: 229, Group: "deepseek-hs", Ratio: 0.5}})
	assert.Equal(t, 0.5, ResolveUserGroupRatio(229, "vip-qyjc-self", "deepseek-hs", "m").Ratio)
	ReplaceUserGroupRatios(nil)
	assert.Equal(t, 0.4, ResolveUserGroupRatio(229, "vip-qyjc-self", "deepseek-hs", "m").Ratio)
	assert.Empty(t, UserGroupRatioGroups(229))
}

func TestValidateUserGroupRatioRule(t *testing.T) {
	valid := []UserGroupRatioRule{
		{UserId: 1, Group: "g", Ratio: 0.4},
		{UserId: 1, Group: "g", ModelName: "deepseek-v4.1-flash-1214", Ratio: 100},
	}
	for _, rule := range valid {
		require.NoError(t, ValidateUserGroupRatioRule(rule), rule)
	}
	invalid := []UserGroupRatioRule{
		{UserId: 0, Group: "g", Ratio: 0.4},
		{UserId: 1, Group: "", Ratio: 0.4},
		{UserId: 1, Group: "g", ModelName: "deepseek-*", Ratio: 0.4},
		{UserId: 1, Group: "g", ModelName: " m", Ratio: 0.4},
		{UserId: 1, Group: "g", Ratio: 0},
		{UserId: 1, Group: "g", Ratio: -1},
		{UserId: 1, Group: "g", Ratio: 100.01},
	}
	for _, rule := range invalid {
		assert.Error(t, ValidateUserGroupRatioRule(rule), rule)
	}
}
