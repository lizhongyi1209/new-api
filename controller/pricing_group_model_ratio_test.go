package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The model square shows each model at the group ratio it is billed with:
// without per-model rules the response is unchanged, with rules the matched
// models carry the viewer's resolved ratio for that group.
func TestGetPricingShowsGroupModelRatios(t *testing.T) {
	originalUsableGroups := setting.UserUsableGroups2JSONString()
	originalRatios := ratio_setting.GroupRatio2JSONString()
	originalSpecial := ratio_setting.GroupGroupRatio2JSONString()
	originalModelRatios := ratio_setting.GroupModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(originalSpecial))
		require.NoError(t, ratio_setting.UpdateGroupModelRatioByJSONString(originalModelRatios))
		model.InvalidatePricingCache()
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","seedance":"Seedance"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"seedance":0.7}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"vip":{"seedance":1.4}}`))

	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "seedance", Model: "seedance-mini", ChannelId: 1, Enabled: true},
		{Group: "seedance", Model: "seedance-pro", ChannelId: 1, Enabled: true},
	}).Error)
	model.InvalidatePricingCache()

	for _, tc := range []struct {
		name      string
		rules     string
		userGroup string
		want      map[string]map[string]float64
	}{
		{"no rules", "{}", "default", map[string]map[string]float64{"seedance-mini": nil, "seedance-pro": nil}},
		{"rule for one model", `{"seedance":{"seedance-mini*":0.4}}`, "default",
			map[string]map[string]float64{"seedance-mini": {"seedance": 0.4}, "seedance-pro": nil}},
		{"vip keeps its proportion", `{"seedance":{"seedance-mini*":0.4}}`, "vip",
			map[string]map[string]float64{"seedance-mini": {"seedance": 0.8}, "seedance-pro": nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, ratio_setting.UpdateGroupModelRatioByJSONString(tc.rules))
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
			common.SetContextKey(ctx, constant.ContextKeyUserGroup, tc.userGroup)

			GetPricing(ctx)

			require.Equal(t, http.StatusOK, recorder.Code)
			var response struct {
				Data       []model.Pricing    `json:"data"`
				GroupRatio map[string]float64 `json:"group_ratio"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			got := map[string]map[string]float64{}
			for _, item := range response.Data {
				if _, ok := tc.want[item.ModelName]; ok {
					got[item.ModelName] = item.GroupModelRatios
				}
			}
			assert.Equal(t, tc.want, got)
			// The per-group ratio list itself never changes.
			wantSeedance := 0.7
			if tc.userGroup == "vip" {
				wantSeedance = 1.4
			}
			assert.Equal(t, wantSeedance, response.GroupRatio["seedance"])
		})
	}
}
