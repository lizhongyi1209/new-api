package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A task that is charged, settled lower, then refunded must leave the hourly
// summary with one request whose net amount matches the logs.
func TestTaskSettlementAndRefundKeepQuotaDataInStepWithLogs(t *testing.T) {
	truncateTables(t)
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()
	previousExport, previousConsume := common.DataExportEnabled, common.LogConsumeEnabled
	common.DataExportEnabled, common.LogConsumeEnabled = true, true
	t.Cleanup(func() { common.DataExportEnabled, common.LogConsumeEnabled = previousExport, previousConsume })
	require.NoError(t, DB.Create(&User{Id: 7, Username: "carol", Password: "password123", AffCode: "bill7"}).Error)

	RecordTaskBillingLog(RecordTaskBillingLogParams{UserId: 7, LogType: LogTypeConsume, ModelName: "video-a", Quota: 1000, TokenId: 3, Group: "vip"})
	var submitted Log
	require.NoError(t, LOG_DB.Where("user_id = ? and type = ?", 7, LogTypeConsume).First(&submitted).Error)
	UpdateConsumeLogQuotaAndOther(submitted.Id, 800, nil)
	RecordTaskBillingLog(RecordTaskBillingLogParams{UserId: 7, LogType: LogTypeRefund, ModelName: "video-a", Quota: 800, TokenId: 3, Group: "vip"})
	SaveQuotaDataCache()

	rows, err := GetUserBillQuotaData(7, 0, 0, common.GetTimestamp()+3600)
	require.NoError(t, err)
	var count, quota, refund int
	for _, row := range rows {
		count += row.Count
		quota += row.Quota
		refund += row.RefundQuota
	}
	assert.Equal(t, 1, count)
	assert.Equal(t, 800, quota)
	assert.Equal(t, 800, refund)
}

func TestLogQuotaDataKeepsInputAndOutputTokensApart(t *testing.T) {
	truncateTables(t)
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()

	for _, tokens := range [][2]int64{{100, 20}, {50, 5}} {
		LogQuotaData(QuotaDataLogParams{UserID: 1, ModelName: "gpt-a", CreatedAt: 7200, TokenID: 1, Quota: 10, PromptTokens: tokens[0], CompletionTokens: tokens[1]})
	}
	SaveQuotaDataCache()
	LogQuotaData(QuotaDataLogParams{UserID: 1, ModelName: "gpt-a", CreatedAt: 7300, TokenID: 1, Quota: 10, PromptTokens: 1, CompletionTokens: 1})
	SaveQuotaDataCache()

	rows, err := GetUserBillQuotaData(1, 1, 0, 10000)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, 3, rows[0].Count)
	assert.Equal(t, int64(151), rows[0].PromptTokens)
	assert.Equal(t, int64(26), rows[0].CompletionTokens)
}
