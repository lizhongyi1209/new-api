package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
)

func TestGetEnabledChannelIdsForGroupFromMemoryCache(t *testing.T) {
	previousMemoryCache := common.MemoryCacheEnabled
	channelSyncLock.Lock()
	previousGroups, previousChannels := group2model2channels, channelsIDM
	high, low := int64(10), int64(1)
	group2model2channels = map[string]map[string][]int{
		"default": {"claude-x": {3, 1}, "gpt-x": {2, 1}},
	}
	channelsIDM = map[int]*Channel{1: {Id: 1, Priority: &low}, 2: {Id: 2, Priority: &low}, 3: {Id: 3, Priority: &high}}
	channelSyncLock.Unlock()
	common.MemoryCacheEnabled = true
	t.Cleanup(func() {
		common.MemoryCacheEnabled = previousMemoryCache
		channelSyncLock.Lock()
		group2model2channels, channelsIDM = previousGroups, previousChannels
		channelSyncLock.Unlock()
	})

	assert.Equal(t, []int{3, 1, 2}, GetEnabledChannelIdsForGroup("default", ""))
	assert.Equal(t, []int{2, 1}, GetEnabledChannelIdsForGroup("default", "gpt-x"))
	assert.Empty(t, GetEnabledChannelIdsForGroup("vip", ""))
	assert.Empty(t, GetEnabledChannelIdsForGroup("", ""))
}
