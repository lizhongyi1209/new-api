package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type userBillResponse struct {
	Success bool     `json:"success"`
	Message string   `json:"message"`
	Data    userBill `json:"data"`
}

func TestGetUserBillReportsNetSpendPerLocalDay(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Token{}, &model.QuotaData{}))
	require.NoError(t, model.DB.Create(&model.Token{Id: 11, UserId: 1, Key: "sk-primary", Name: "primary"}).Error)
	require.NoError(t, model.DB.Create(&model.Token{Id: 22, UserId: 2, Key: "sk-other", Name: "other-user"}).Error)
	day := int64(1_765_000_800) // 2025-12-06 06:00 UTC = 14:00 UTC+8
	rows := []model.QuotaData{
		{UserID: 1, TokenID: 11, UseGroup: "vip", ModelName: "gpt-a", CreatedAt: day, Count: 2, Quota: 300, PromptTokens: 1000, CompletionTokens: 200, CacheReadTokens: 400},
		// 20:00 UTC is already the next day at UTC+8.
		{UserID: 1, TokenID: 11, UseGroup: "vip", ModelName: "gpt-a", CreatedAt: day + 14*3600, Count: 1, Quota: 100, PromptTokens: 10, CompletionTokens: 5},
		{UserID: 1, TokenID: 33, UseGroup: "default", ModelName: "video-a", CreatedAt: day, Count: 1, Quota: 900, RefundQuota: 900},
		{UserID: 2, TokenID: 22, UseGroup: "vip", ModelName: "gpt-a", CreatedAt: day, Count: 5, Quota: 5000},
	}
	require.NoError(t, model.DB.Create(&rows).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Set("id", 1)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/data/self/bill?start_timestamp=1764990000&end_timestamp=1765100000&tz_offset=480", nil)
	GetUserBill(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload userBillResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success, payload.Message)
	bill := payload.Data
	require.Len(t, bill.Days, 2)
	assert.Equal(t, "2025-12-06", bill.Days[0].Date)
	assert.Equal(t, "2025-12-07", bill.Days[1].Date)
	require.Len(t, bill.Days[0].Models, 2)
	assert.Equal(t, userBillModel{ModelName: "gpt-a", Kind: "text", Count: 2, Quota: 300, PromptTokens: 1000, CompletionTokens: 200, CacheReadTokens: 400}, *bill.Days[0].Models[0])
	assert.Equal(t, 0, bill.Days[0].Models[1].Quota, "a refunded task costs nothing")
	assert.Equal(t, []*userBillShare{{Name: "primary", Count: 3, Quota: 400}, {Name: "#33", Count: 1, Quota: 0}}, bill.Tokens)
	assert.Equal(t, []*userBillShare{{Name: "vip", Count: 3, Quota: 400}, {Name: "default", Count: 1, Quota: 0}}, bill.Groups)
}

func TestBillModelKindSeparatesMediaModels(t *testing.T) {
	cases := map[string]string{
		"gpt-6.1-sol":                 "text",
		"claude-opus-5-5":             "text",
		"gpt-image-2.6-flare":         "image",
		"dola-seedream-5-5-261028-ep": "image",
		"nano-banana-pro":             "image",
		"mj-v8.2":                     "image",
		"minimax-h3-image":            "image",
		"dreamina-seedance-2-5-hc":    "video",
		"kling-4.0":                   "video",
		"minimax-h3":                  "video",
	}
	for name, kind := range cases {
		assert.Equal(t, kind, billModelKind(name), name)
	}
}
