package model

import (
	"slices"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/setting/ratio_setting"
)

func IsChannelEnabledForGroupModel(group string, modelName string, channelID int) bool {
	if group == "" || modelName == "" || channelID <= 0 {
		return false
	}
	if !common.MemoryCacheEnabled {
		return isChannelEnabledForGroupModelDB(group, modelName, channelID)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	if group2model2channels == nil {
		return false
	}

	if !isChannelIDInList(group2model2channels[group][modelName], channelID) {
		normalized := ratio_setting.RoutingMatchModelName(modelName)
		if normalized == "" || normalized == modelName || !isChannelIDInList(group2model2channels[group][normalized], channelID) {
			return false
		}
	}
	channel := channelsIDM[channelID]
	if channel != nil && channel.UpstreamKind == UpstreamKindPlatformSite {
		return len(loadRoutableUpstreamKeys(channel, group, modelName)) > 0
	}
	// 亲和渠道也必须存在能承接该标准名的密钥，失效时回到普通调度。
	return !IsAliasStandard(modelName) || len(loadRoutableChannelKeys(channel, group, modelName)) > 0
}

func IsChannelEnabledForAnyGroupModel(groups []string, modelName string, channelID int) bool {
	if len(groups) == 0 {
		return false
	}
	for _, g := range groups {
		if IsChannelEnabledForGroupModel(g, modelName, channelID) {
			return true
		}
	}
	return false
}

func isChannelEnabledForGroupModelDB(group string, modelName string, channelID int) bool {
	var channel Channel
	if err := DB.Where("id = ?", channelID).First(&channel).Error; err == nil &&
		channel.UpstreamKind == UpstreamKindPlatformSite {
		if channel.Status != common.ChannelStatusEnabled || !channelSupportsGroup(&channel, group) {
			return false
		}
		return len(loadRoutableUpstreamKeys(&channel, group, modelName)) > 0
	}

	if idx := currentModelAliases.Load(); idx != nil {
		var rows []Ability
		if err := DB.Where(commonGroupCol+" = ? AND channel_id = ? AND enabled = ?", group, channelID, true).Find(&rows).Error; err != nil {
			return false
		}
		for _, row := range rows {
			name := idx.standard(channelID, row.Model)
			if row.Group == group && (name == modelName || name == ratio_setting.RoutingMatchModelName(modelName)) {
				return !IsAliasStandard(modelName) || len(loadRoutableChannelKeys(&channel, group, modelName)) > 0
			}
		}
		return false
	}
	var count int64
	err := DB.Model(&Ability{}).
		Where(commonGroupCol+" = ? and model = ? and channel_id = ? and enabled = ?", group, modelName, channelID, true).
		Count(&count).Error
	if err == nil && count > 0 {
		return true
	}
	normalized := ratio_setting.RoutingMatchModelName(modelName)
	if normalized == "" || normalized == modelName {
		return false
	}
	count = 0
	err = DB.Model(&Ability{}).
		Where(commonGroupCol+" = ? and model = ? and channel_id = ? and enabled = ?", group, normalized, channelID, true).
		Count(&count).Error
	return err == nil && count > 0
}

func isChannelIDInList(list []int, channelID int) bool {
	return slices.Contains(list, channelID)
}
