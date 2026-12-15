package ratio_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useGroupRatioSettings replaces the three group ratio options for one test
// and restores the previous values afterwards.
func useGroupRatioSettings(t *testing.T, groupRatio, groupGroupRatio, groupModelRatio string) {
	t.Helper()
	prevGroup := GroupRatio2JSONString()
	prevGroupGroup := GroupGroupRatio2JSONString()
	prevGroupModel := GroupModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, UpdateGroupRatioByJSONString(prevGroup))
		require.NoError(t, UpdateGroupGroupRatioByJSONString(prevGroupGroup))
		require.NoError(t, UpdateGroupModelRatioByJSONString(prevGroupModel))
	})
	require.NoError(t, UpdateGroupRatioByJSONString(groupRatio))
	require.NoError(t, UpdateGroupGroupRatioByJSONString(groupGroupRatio))
	require.NoError(t, UpdateGroupModelRatioByJSONString(groupModelRatio))
}

const testGroupRatios = `{"default":1,"seedance-official":0.7,"free":0}`
const testGroupGroupRatios = `{"vip":{"seedance-official":1.4,"free":0.5}}`
const testGroupModelRatios = `{
	"seedance-official": {
		"doubao-seedance-2-5*": 0.7,
		"doubao-seedance-2-0-fast*": 0.5,
		"doubao-seedance-2-0-mini*": 0.4,
		"doubao-seedance-2-0-mini-special": 0.3
	},
	"free": {"doubao-seedance-2-5*": 0.2}
}`

func TestResolveGroupRatioWithoutModelRulesMatchesLegacyRule(t *testing.T) {
	for _, rules := range []string{"", "{}"} {
		useGroupRatioSettings(t, testGroupRatios, testGroupGroupRatios, rules)
		cases := []struct {
			userGroup, usingGroup string
			want                  float64
			special               bool
		}{
			{"default", "seedance-official", 0.7, false},
			{"vip", "seedance-official", 1.4, true},
			{"default", "missing-group", 1, false},
			{"vip", "free", 0.5, true},
			{"default", "free", 0, false},
		}
		for _, tc := range cases {
			got := ResolveGroupRatio(tc.userGroup, tc.usingGroup, "doubao-seedance-2-5")
			assert.Equal(t, tc.want, got.Ratio, "%s -> %s", tc.userGroup, tc.usingGroup)
			assert.Equal(t, tc.special, got.HasSpecialRatio)
			assert.False(t, got.HasModelRatio)
		}
	}
}

func TestResolveGroupRatioAppliesPerModelRules(t *testing.T) {
	useGroupRatioSettings(t, testGroupRatios, testGroupGroupRatios, testGroupModelRatios)
	cases := []struct {
		name                         string
		userGroup, usingGroup, model string
		want                         float64
		matched                      bool
	}{
		{"prefix replaces the group ratio", "default", "seedance-official", "doubao-seedance-2-5", 0.7, true},
		{"fast prefix", "default", "seedance-official", "doubao-seedance-2-0-fast-260128-max", 0.5, true},
		{"mini prefix", "default", "seedance-official", "doubao-seedance-2-0-mini", 0.4, true},
		{"exact name beats prefix", "default", "seedance-official", "doubao-seedance-2-0-mini-special", 0.3, true},
		{"unmatched model keeps group ratio", "default", "seedance-official", "doubao-seedance-2-0", 0.7, false},
		{"rules are per group", "default", "default", "doubao-seedance-2-5", 1, false},
		// vip pays 1.4 / 0.7 = 2x the group ratio; the model rule keeps that proportion.
		{"vip keeps its proportion", "vip", "seedance-official", "doubao-seedance-2-0-mini", 0.8, true},
		{"vip unmatched model keeps special ratio", "vip", "seedance-official", "doubao-seedance-2-0", 1.4, false},
		// A zero group ratio has no proportion: the special ratio is kept.
		{"zero group ratio keeps special ratio", "vip", "free", "doubao-seedance-2-5", 0.5, true},
		{"zero group ratio without special uses model ratio", "default", "free", "doubao-seedance-2-5", 0.2, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveGroupRatio(tc.userGroup, tc.usingGroup, tc.model)
			assert.InDelta(t, tc.want, got.Ratio, 1e-12)
			assert.Equal(t, tc.matched, got.HasModelRatio)
		})
	}
}

func TestMatchGroupModelRatioPrefersLongestPrefix(t *testing.T) {
	rules := map[string]float64{"doubao-seedance-*": 0.9, "doubao-seedance-2-0-*": 0.6, "doubao-seedance-2-0-mini*": 0.4}
	cases := map[string]float64{
		"doubao-seedance-2-0-mini-260615-max": 0.4,
		"doubao-seedance-2-0-fast":            0.6,
		"doubao-seedance-2-5":                 0.9,
	}
	for modelName, want := range cases {
		got, ok := MatchGroupModelRatio(rules, modelName)
		require.True(t, ok, modelName)
		assert.Equal(t, want, got, modelName)
	}
	_, ok := MatchGroupModelRatio(rules, "dreamina-seedance-2-5")
	assert.False(t, ok)
}

func TestCheckGroupModelRatioRejectsInvalidRules(t *testing.T) {
	valid := []string{"", "{}", `{"g":{"m":0.5,"p*":100}}`}
	for _, value := range valid {
		assert.NoError(t, CheckGroupModelRatio(value), value)
	}
	invalid := []string{
		`{"g":{"m":0}}`,
		`{"g":{"m":-1}}`,
		`{"g":{"m":100.5}}`,
		`{"g":{"*":0.5}}`,
		`{"g":{"a*b":0.5}}`,
		`{"g":{"":0.5}}`,
		`{"":{"m":0.5}}`,
		`{"g":{"m":"0.5"}}`,
		`not json`,
	}
	for _, value := range invalid {
		assert.Error(t, CheckGroupModelRatio(value), value)
	}
	// A rejected update keeps the previous rules.
	useGroupRatioSettings(t, testGroupRatios, testGroupGroupRatios, testGroupModelRatios)
	require.Error(t, UpdateGroupModelRatioByJSONString(`{"seedance-official":{"m":0}}`))
	assert.Equal(t, 0.7, ResolveGroupRatio("default", "seedance-official", "doubao-seedance-2-5").Ratio)
	_, ok := GetGroupModelRatio("seedance-official", "doubao-seedance-2-0-mini")
	assert.True(t, ok)
}
