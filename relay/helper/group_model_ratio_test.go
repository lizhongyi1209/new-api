package helper

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useGroupModelRatioFixture loads group ratios, user-group special ratios and
// per-model group ratios for one test and restores the previous settings.
func useGroupModelRatioFixture(t *testing.T, groupModelRatio string) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	savedModelRatio := ratio_setting.GroupModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		require.NoError(t, ratio_setting.UpdateGroupModelRatioByJSONString(savedModelRatio))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":          `{"seedance-mini":"tiered_expr","seedance-pro":"tiered_expr"}`,
		"billing_setting.billing_expr":          `{"seedance-mini":"tier(\"base\", fixed(0.01))","seedance-pro":"tier(\"base\", fixed(0.01))"}`,
		"group_ratio_setting.group_ratio":       `{"default":1,"seedance":0.7}`,
		"group_ratio_setting.group_group_ratio": `{"vip":{"seedance":1.4}}`,
	}))
	require.NoError(t, ratio_setting.UpdateGroupModelRatioByJSONString(groupModelRatio))
}

func TestHandleGroupRatioAppliesGroupModelRatio(t *testing.T) {
	cases := []struct {
		name                       string
		rules                      string
		userGroup, group, auto     string
		model                      string
		wantRatio                  float64
		wantSpecial, wantModelRule bool
	}{
		// Without rules every request keeps today's ratio.
		{"no rules: group ratio", "{}", "default", "seedance", "", "seedance-mini", 0.7, false, false},
		{"no rules: vip special ratio", "{}", "vip", "seedance", "", "seedance-mini", 1.4, true, false},
		{"no rules: auto group", "{}", "default", "auto", "seedance", "seedance-mini", 0.7, false, false},
		{"rule replaces group ratio", `{"seedance":{"seedance-mini*":0.4}}`, "default", "seedance", "", "seedance-mini", 0.4, false, true},
		{"rule misses other model", `{"seedance":{"seedance-mini*":0.4}}`, "default", "seedance", "", "seedance-pro", 0.7, false, false},
		{"vip keeps its 2x proportion", `{"seedance":{"seedance-mini*":0.4}}`, "vip", "seedance", "", "seedance-mini", 0.8, true, true},
		{"auto group uses the selected group's rule", `{"seedance":{"seedance-mini*":0.4}}`, "default", "auto", "seedance", "seedance-mini", 0.4, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useGroupModelRatioFixture(t, tc.rules)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			if tc.auto != "" {
				ctx.Set("auto_group", tc.auto)
			}
			info := &relaycommon.RelayInfo{OriginModelName: tc.model, UserGroup: tc.userGroup, UsingGroup: tc.group}

			got := HandleGroupRatio(ctx, info)

			assert.InDelta(t, tc.wantRatio, got.GroupRatio, 1e-12)
			assert.Equal(t, tc.wantSpecial, got.HasSpecialRatio)
			if tc.wantSpecial {
				// The special ratio reported in logs stays the billed ratio.
				assert.InDelta(t, tc.wantRatio, got.GroupSpecialRatio, 1e-12)
			} else {
				assert.Equal(t, -1.0, got.GroupSpecialRatio)
			}
			assert.Equal(t, tc.wantModelRule, got.HasModelRatio)
			if tc.wantModelRule {
				assert.Equal(t, 0.7, got.GroupDefaultRatio)
				assert.Equal(t, 0.4, got.GroupModelRatio)
			}
			if tc.auto != "" {
				assert.Equal(t, tc.auto, info.UsingGroup)
			}
		})
	}
}

// A synchronous request reserves its quota with the per-model group ratio.
func TestModelPriceHelperPreConsumesWithGroupModelRatio(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rules     string
		userGroup string
		model     string
		want      int
	}{
		{"no rules", "{}", "default", "seedance-mini", 3500},
		{"matched rule", `{"seedance":{"seedance-mini":0.4}}`, "default", "seedance-mini", 2000},
		{"unmatched model", `{"seedance":{"seedance-mini":0.4}}`, "default", "seedance-pro", 3500},
		{"vip with rule", `{"seedance":{"seedance-mini":0.4}}`, "vip", "seedance-mini", 4000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useGroupModelRatioFixture(t, tc.rules)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{OriginModelName: tc.model, UserGroup: tc.userGroup, UsingGroup: "seedance", RelayFormat: types.RelayFormatOpenAI, BillingRequestInput: &billingexpr.RequestInput{}}

			price, err := ModelPriceHelper(ctx, info, 0, &types.TokenCountMeta{})

			require.NoError(t, err)
			assert.Equal(t, tc.want, price.QuotaToPreConsume)
		})
	}
}

// A per-user rule decides the ratio a request is billed with, and records
// which rule it was; users without rules keep the group rules.
func TestHandleGroupRatioAppliesUserGroupRatios(t *testing.T) {
	useGroupModelRatioFixture(t, `{"seedance":{"seedance-mini":0.4}}`)
	ratio_setting.ReplaceUserGroupRatios([]ratio_setting.UserGroupRatioRule{
		{UserId: 229, Group: "seedance", Ratio: 0.35},
		{UserId: 229, Group: "seedance", ModelName: "seedance-pro", Ratio: 0.5},
	})
	t.Cleanup(func() { ratio_setting.ReplaceUserGroupRatios(nil) })

	for _, tc := range []struct {
		name      string
		userId    int
		userGroup string
		model     string
		want      float64
		source    string
		preWant   int
	}{
		{"user model rule", 229, "vip", "seedance-pro", 0.5, ratio_setting.GroupRatioSourceUserModel, 2500},
		{"user group rule beats group model rule", 229, "vip", "seedance-mini", 0.35, ratio_setting.GroupRatioSourceUserGroup, 1750},
		{"other user keeps group model rule", 8, "default", "seedance-mini", 0.4, ratio_setting.GroupRatioSourceGroupModel, 2000},
		{"other user keeps group ratio", 8, "default", "seedance-pro", 0.7, "", 3500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{UserId: tc.userId, OriginModelName: tc.model, UserGroup: tc.userGroup, UsingGroup: "seedance", RelayFormat: types.RelayFormatOpenAI, BillingRequestInput: &billingexpr.RequestInput{}}

			price, err := ModelPriceHelper(ctx, info, 0, &types.TokenCountMeta{})

			require.NoError(t, err)
			assert.InDelta(t, tc.want, price.GroupRatioInfo.GroupRatio, 1e-12)
			assert.Equal(t, tc.source, price.GroupRatioInfo.GroupRatioSource)
			assert.Equal(t, tc.preWant, price.QuotaToPreConsume)
		})
	}
}
