package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUserPerfRowsAddUpAcrossFlushes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:user_perf?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&UserPerfMetric{}, &UserPerfFailure{}))
	originalDB := DB
	DB = db
	t.Cleanup(func() { DB = originalDB })

	// Two nodes flush the same user, model, channel and hour.
	require.NoError(t, AddUserPerfMetric(&UserPerfMetric{UserId: 5, ModelName: "m", ChannelId: 2, BucketTs: 3600, RequestCount: 2, SuccessCount: 2, TotalLatencyMs: 300, LatencyH0: 2}))
	require.NoError(t, AddUserPerfMetric(&UserPerfMetric{UserId: 5, ModelName: "m", ChannelId: 2, BucketTs: 3600, RequestCount: 1, SuccessCount: 0, TotalLatencyMs: 900, LatencyH9: 1}))
	require.NoError(t, AddUserPerfMetric(&UserPerfMetric{UserId: 6, ModelName: "m", ChannelId: 2, BucketTs: 3600, RequestCount: 4}))
	require.NoError(t, AddUserPerfFailure(&UserPerfFailure{UserId: 5, ModelName: "m", Reason: "timeout", BucketTs: 3600, Count: 1}))
	require.NoError(t, AddUserPerfFailure(&UserPerfFailure{UserId: 5, ModelName: "m", Reason: "timeout", BucketTs: 3600, Count: 2}))

	rows, err := GetUserPerfMetrics(5, 0, 7200)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(3), rows[0].RequestCount)
	assert.Equal(t, int64(2), rows[0].SuccessCount)
	assert.Equal(t, int64(1200), rows[0].TotalLatencyMs)
	assert.Equal(t, int64(2), rows[0].LatencyH0)
	assert.Equal(t, int64(1), rows[0].LatencyH9)

	all, err := GetUserPerfMetrics(0, 0, 7200)
	require.NoError(t, err)
	assert.Len(t, all, 2)

	failures, err := GetUserPerfFailures(5, 0, 7200)
	require.NoError(t, err)
	require.Len(t, failures, 1)
	assert.Equal(t, int64(3), failures[0].Count)

	first, err := FirstUserPerfBucket()
	require.NoError(t, err)
	assert.Equal(t, int64(3600), first)
}
