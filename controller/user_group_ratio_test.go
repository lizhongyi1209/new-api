package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupUserGroupRatioControllerTest(t *testing.T) {
	t.Helper()
	originalRatios := ratio_setting.GroupRatio2JSONString()
	originalSpecial := ratio_setting.GroupGroupRatio2JSONString()
	originalUsable := setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(originalSpecial))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsable))
		ratio_setting.ReplaceUserGroupRatios(nil)
		model.InvalidatePricingCache()
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"deepseek-hs":0.8}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"vip-qyjc-self":{"deepseek-hs":0.4},"vip-cai":{"deepseek-hs":0.7}}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","deepseek-hs":"DeepSeek"}`))

	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.UserGroupRatio{}, &model.Log{}, &model.SystemTask{}))
	require.NoError(t, db.Create(&[]model.User{
		{Id: 229, Username: "qinxiaofeng", Group: "vip-qyjc-self", AffCode: "a229"},
		{Id: 640, Username: "19941263981", Group: "vip-cai", AffCode: "a640"},
	}).Error)
	now := time.Now().Unix()
	require.NoError(t, db.Create(&[]model.Log{
		{UserId: 640, Type: model.LogTypeConsume, ModelName: "DeepSeek-V4.1-Flash-1017", Group: "deepseek-hs", Quota: 700, CreatedAt: now - 3600},
		{UserId: 640, Type: model.LogTypeConsume, ModelName: "DeepSeek-V4.1-Flash-1017", Group: "deepseek-hs", Quota: 300, CreatedAt: now - 7200},
		{UserId: 640, Type: model.LogTypeConsume, ModelName: "DeepSeek-V4.1-Flash-1017", Group: "deepseek-hs", Quota: 5000, CreatedAt: now - 8*86400},
		{UserId: 229, Type: model.LogTypeConsume, ModelName: "DeepSeek-V4.1-Flash-1017", Group: "deepseek-hs", Quota: 400, CreatedAt: now - 60},
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "deepseek-hs", Model: "DeepSeek-V4.1-Flash-1017", ChannelId: 1, Enabled: true},
		{Group: "deepseek-hs", Model: "deepseek-v4.1-flash-1214", ChannelId: 1, Enabled: true},
	}).Error)
	model.InvalidatePricingCache()
}

func callUserGroupRatioAPI(t *testing.T, handler gin.HandlerFunc, body string) map[string]any {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/option/user_group_ratio", bytes.NewBufferString(body))
	ctx.Set("id", 1)
	handler(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var response map[string]any
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, true, response["success"], response["message"])
	return response
}

// The preview lists only changed rules and re-prices the user's last 7 days
// of usage at the new ratio; nothing is saved.
func TestPreviewUserGroupRatiosEstimatesSevenDayCharges(t *testing.T) {
	setupUserGroupRatioControllerTest(t)
	response := callUserGroupRatioAPI(t, PreviewUserGroupRatios, `{"users":[
		{"user_id":640,"rules":[{"group":"deepseek-hs","model":"DeepSeek-V4.1-Flash-1017","ratio":0.75},{"group":"deepseek-hs","model":"deepseek-v4.1-flash-1214","ratio":0.9}]},
		{"user_id":229,"rules":[{"group":"deepseek-hs","ratio":0.4},{"group":"deepseek-hs","model":"deepseek-v4.1-flash-1214","ratio":0.5}]}
	]}`)
	data := response["data"].(map[string]any)
	rows := map[string]map[string]any{}
	for _, raw := range data["rows"].([]any) {
		row := raw.(map[string]any)
		rows[row["username"].(string)+"|"+row["model"].(string)] = row
	}
	require.Len(t, rows, 4)

	r := rows["19941263981|DeepSeek-V4.1-Flash-1017"]
	assert.Equal(t, 0.7, r["old_ratio"])
	assert.Equal(t, 0.75, r["new_ratio"])
	assert.Equal(t, float64(1000), r["quota_7d"], "only the last 7 days count")
	assert.Equal(t, float64(1071), r["estimated_quota_7d"])

	r = rows["19941263981|deepseek-v4.1-flash-1214"]
	assert.Equal(t, false, r["has_usage"])
	assert.Equal(t, 0.9, r["new_ratio"])

	r = rows["qinxiaofeng|"]
	assert.Equal(t, 0.4, r["old_ratio"])
	assert.Equal(t, 0.4, r["new_ratio"])
	assert.Equal(t, float64(400), r["quota_7d"])
	assert.Equal(t, float64(400), r["estimated_quota_7d"])

	assert.Equal(t, float64(1400), data["quota_7d"])
	assert.Equal(t, float64(1471), data["estimated_quota_7d"])
	_, saved := ratio_setting.GetUserGroupRatio(229, "deepseek-hs")
	assert.False(t, saved, "preview does not save")
}

// After saving, the model square shows the signed-in user the price they are
// billed with; other users see the group prices as before.
func TestGetPricingShowsUserGroupRatios(t *testing.T) {
	setupUserGroupRatioControllerTest(t)
	callUserGroupRatioAPI(t, SaveUserGroupRatios, `{"users":[{"user_id":229,"rules":[{"group":"deepseek-hs","ratio":0.45},{"group":"deepseek-hs","model":"deepseek-v4.1-flash-1214","ratio":0.5}]}]}`)

	for _, tc := range []struct {
		userId    int
		userGroup string
		group     float64
		model1214 map[string]float64
	}{
		{229, "vip-qyjc-self", 0.45, map[string]float64{"deepseek-hs": 0.5}},
		{640, "vip-cai", 0.7, nil},
		{0, "default", 0.8, nil},
	} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
		ctx.Set("id", tc.userId)
		common.SetContextKey(ctx, constant.ContextKeyUserGroup, tc.userGroup)
		GetPricing(ctx)
		var response struct {
			Data       []model.Pricing    `json:"data"`
			GroupRatio map[string]float64 `json:"group_ratio"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		assert.Equal(t, tc.group, response.GroupRatio["deepseek-hs"], tc.userId)
		for _, item := range response.Data {
			if item.ModelName == "deepseek-v4.1-flash-1214" {
				assert.Equal(t, tc.model1214, item.GroupModelRatios, tc.userId)
			}
		}
	}
}
