package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/dto"
	"github.com/c1cadaBob/NexusTok/setting/ratio_setting"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Ability struct {
	Group     string  `json:"group" gorm:"type:varchar(64);primaryKey;autoIncrement:false"`
	Model     string  `json:"model" gorm:"type:varchar(255);primaryKey;autoIncrement:false"`
	ChannelId int     `json:"channel_id" gorm:"primaryKey;autoIncrement:false;index"`
	Enabled   bool    `json:"enabled"`
	Priority  *int64  `json:"priority" gorm:"bigint;default:0;index"`
	Weight    uint    `json:"weight" gorm:"default:0;index"`
	Tag       *string `json:"tag" gorm:"index"`
}

type AbilityWithChannel struct {
	Ability
	ChannelType int `json:"channel_type"`
}

func GetAllEnableAbilityWithChannels() ([]AbilityWithChannel, error) {
	if currentModelAliases.Load() != nil {
		connections, err := GetModelConnections()
		if err != nil {
			return nil, err
		}
		abilities := make([]AbilityWithChannel, len(connections))
		for i := range connections {
			abilities[i] = connections[i].AbilityWithChannel
		}
		return abilities, nil
	}
	var abilities []AbilityWithChannel
	err := DB.Table("abilities").
		Select("abilities.*, channels.type as channel_type").
		Joins("left join channels on abilities.channel_id = channels.id").
		Where("abilities.enabled = ?", true).
		Scan(&abilities).Error
	return abilities, err
}

func GetGroupEnabledModels(group string) []string {
	// 只有 GetEnabledModels 可以读取所有分组。用户分组缺失时不展开目录。
	if strings.TrimSpace(group) == "" {
		return nil
	}
	return enabledModels(group)
}

// IsModelConfiguredForGroups 只核对本地配置，渠道禁用、快照不可用和密钥健康均不影响判断。
func IsModelConfiguredForGroups(groups []string, modelName string) (bool, error) {
	if len(groups) == 0 {
		return false, errors.New("没有可用于查询模型配置的分组")
	}
	names := []string{modelName}
	if normalized := ratio_setting.RoutingMatchModelName(modelName); normalized != "" && normalized != modelName {
		names = append(names, normalized)
	}

	// 数据库排序规则可能忽略大小写，按路由实际使用的分组名和模型名再次精确匹配。
	var abilities []Ability
	aliases := currentModelAliases.Load()
	if err := DB.Select("channel_id", "group", "model").Where(map[string]any{"group": groups, "model": aliases.lookupNames(names)}).Find(&abilities).Error; err != nil {
		return false, err
	}
	for _, ability := range abilities {
		if slices.Contains(groups, ability.Group) && slices.Contains(names, aliases.standard(ability.ChannelId, ability.Model)) {
			return true, nil
		}
	}

	// 平台站点不写普通能力表，只需父渠道的模型、映射和分组，无需读取密钥或访问上游。
	var sites []Channel
	if err := DB.Select("id", "upstream_kind", "group", "models", "model_mapping").
		Where("upstream_kind = ?", UpstreamKindPlatformSite).Find(&sites).Error; err != nil {
		return false, err
	}
	for i := range sites {
		site := &sites[i]
		if !slices.ContainsFunc(site.GetGroups(), func(group string) bool { return slices.Contains(groups, group) }) {
			continue
		}
		models := aliases.channelNames(site)
		for _, name := range names {
			if slices.Contains(models, name) {
				return true, nil
			}
		}
	}
	return false, nil
}

func GetEnabledModels() []string {
	return enabledModels("")
}

func enabledModels(group string) []string {
	idx := currentModelAliases.Load()
	models := idx.enabledAbilityModels(group)
	sites, err := getActivePlatformSiteChannels(group)
	if err != nil {
		return uniqueModelNames(models)
	}
	for _, site := range sites {
		if group != "" && !channelSupportsGroup(site, group) {
			continue
		}
		groups := []string{group}
		if group == "" && idx != nil {
			groups = site.GetGroups()
		}
		for _, g := range groups {
			names, err := idx.platformModelsForGroup(site, g)
			if err == nil {
				models = append(models, names...)
			}
		}
	}
	return uniqueModelNames(models)
}

func uniqueModelNames(models []string) []string {
	seen := make(map[string]struct{}, len(models))
	result := make([]string, 0, len(models))
	for _, modelName := range models {
		modelName = strings.TrimSpace(modelName)
		if modelName == "" {
			continue
		}
		if _, exists := seen[modelName]; exists {
			continue
		}
		seen[modelName] = struct{}{}
		result = append(result, modelName)
	}
	return result
}

func getActivePlatformSiteChannels(group string) ([]*Channel, error) {
	if !DB.Migrator().HasTable(&PlatformSiteAccount{}) {
		return nil, nil
	}

	query := ApplyChannelGroupFilter(DB.Where(
		"upstream_kind = ? AND status = ?",
		UpstreamKindPlatformSite,
		common.ChannelStatusEnabled,
	), group)
	var channels []*Channel
	if err := query.Find(&channels).Error; err != nil {
		return nil, err
	}
	if len(channels) == 0 {
		return channels, nil
	}

	channelIDs := make([]int, 0, len(channels))
	for _, channel := range channels {
		channelIDs = append(channelIDs, channel.Id)
	}
	var accounts []PlatformSiteAccount
	if err := DB.Where("channel_id IN ?", channelIDs).Find(&accounts).Error; err != nil {
		return nil, err
	}
	activeAccountIDs := make(map[int]struct{}, len(accounts))
	for _, account := range accounts {
		if !PlatformSiteSnapshotUsable(&account) {
			continue
		}
		activeAccountIDs[account.ChannelID] = struct{}{}
	}

	activeChannels := make([]*Channel, 0, len(accounts))
	for _, channel := range channels {
		if _, ok := activeAccountIDs[channel.Id]; ok {
			activeChannels = append(activeChannels, channel)
		}
	}
	return activeChannels, nil
}

func GetAllEnableAbilities() []Ability {
	var abilities []Ability
	DB.Find(&abilities, "enabled = ?", true)
	return abilities
}

func getPriority(group string, model string, retry int) (int, error) {

	var priorities []int
	err := DB.Model(&Ability{}).
		Select("DISTINCT(priority)").
		Where(commonGroupCol+" = ? and model = ? and enabled = ?", group, model, true).
		Order("priority DESC").              // 按优先级降序排序
		Pluck("priority", &priorities).Error // Pluck用于将查询的结果直接扫描到一个切片中

	if err != nil {
		// 处理错误
		return 0, err
	}

	if len(priorities) == 0 {
		// 如果没有查询到优先级，则返回错误
		return 0, errors.New("数据库一致性被破坏")
	}

	// 确定要使用的优先级
	var priorityToUse int
	if retry >= len(priorities) {
		// 如果重试次数大于优先级数，则使用最小的优先级
		priorityToUse = priorities[len(priorities)-1]
	} else {
		priorityToUse = priorities[retry]
	}
	return priorityToUse, nil
}

func getChannelQuery(group string, model string, retry int) (*gorm.DB, error) {
	maxPrioritySubQuery := DB.Model(&Ability{}).Select("MAX(priority)").Where(commonGroupCol+" = ? and model = ? and enabled = ?", group, model, true)
	channelQuery := DB.Where(commonGroupCol+" = ? and model = ? and enabled = ? and priority = (?)", group, model, true, maxPrioritySubQuery)
	if retry != 0 {
		priority, err := getPriority(group, model, retry)
		if err != nil {
			return nil, err
		} else {
			channelQuery = DB.Where(commonGroupCol+" = ? and model = ? and enabled = ? and priority = ?", group, model, true, priority)
		}
	}

	return channelQuery, nil
}

func GetChannel(
	group string,
	model string,
	retry int,
	filters []dto.ChannelFilter,
) (*Channel, error) {
	var abilities []Ability
	idx := currentModelAliases.Load()
	names := []string{model}
	if idx != nil {
		names = idx.lookupNames([]string{model, ratio_setting.RoutingMatchModelName(model)})
	}
	err := DB.Where(commonGroupCol+" = ? and model IN ? and enabled = ?", group, names, true).Order("priority DESC, weight DESC").Find(&abilities).Error
	if idx != nil {
		abilities = slices.DeleteFunc(abilities, func(a Ability) bool {
			standard := idx.standard(a.ChannelId, a.Model)
			return a.Group != group || standard != model && standard != ratio_setting.RoutingMatchModelName(model)
		})
	}
	if err != nil {
		return nil, err
	}
	abilities = filterAbilitiesByConstraints(abilities, model, filters)
	channelIDs := make([]int, 0, len(abilities))
	seenChannels := make(map[int]struct{}, len(abilities))
	for _, ability := range abilities {
		if _, exists := seenChannels[ability.ChannelId]; exists {
			continue
		}
		seenChannels[ability.ChannelId] = struct{}{}
		channelIDs = append(channelIDs, ability.ChannelId)
	}
	var channels []*Channel
	if len(channelIDs) > 0 {
		if err := DB.Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
			return nil, err
		}
	}

	platformChannels, err := getActivePlatformSiteChannels(group)
	if err != nil {
		return nil, err
	}
	for _, channel := range platformChannels {
		if ok, _ := ChannelSatisfiesFilters(channel, model, filters); !ok {
			continue
		}
		// 在统一候选阶段逐把核验，避免在无缓存路径重复取密钥和分组能力。
		channels = append(channels, channel)
	}

	if len(channels) == 0 {
		return nil, nil
	}
	return selectChannelByRoutingKey(channels, group, model, retry), nil
}

// filterAbilitiesByConstraints applies the same ChannelSatisfiesFilters
// predicate used by the memory-cache path. A failed channel lookup fails
// closed when a task-plugin identity is required and fails open otherwise.
func filterAbilitiesByConstraints(abilities []Ability, modelName string, filters []dto.ChannelFilter) []Ability {
	if len(abilities) == 0 {
		return nil
	}

	channelIds := make([]int, 0, len(abilities))
	seen := make(map[int]struct{}, len(abilities))
	for _, ability := range abilities {
		if _, ok := seen[ability.ChannelId]; ok {
			continue
		}
		seen[ability.ChannelId] = struct{}{}
		channelIds = append(channelIds, ability.ChannelId)
	}

	var channels []*Channel
	if err := DB.Where("id IN ?", channelIds).Find(&channels).Error; err != nil {
		if identityFilterRequiresKey(filters) {
			return nil
		}
		return abilities
	}

	channelsByID := make(map[int]*Channel, len(channels))
	for _, channel := range channels {
		channelsByID[channel.Id] = channel
	}

	filtered := make([]Ability, 0, len(abilities))
	for _, ability := range abilities {
		channel := channelsByID[ability.ChannelId]
		if channel != nil && channel.UpstreamKind == UpstreamKindPlatformSite {
			continue
		}
		if ok, _ := ChannelSatisfiesFilters(channel, modelName, filters); ok {
			filtered = append(filtered, ability)
		}
	}
	return filtered
}

func identityFilterRequiresKey(filters []dto.ChannelFilter) bool {
	for _, filter := range filters {
		if filter.Kind == dto.FilterTaskPluginIdentity && filter.TaskPluginKey != "" {
			return true
		}
	}
	return false
}

func (channel *Channel) AddAbilities(tx *gorm.DB) error {
	if channel.UpstreamKind == UpstreamKindPlatformSite {
		return nil
	}
	models_ := strings.Split(channel.Models, ",")
	groups_ := channel.GetGroups()
	abilitySet := make(map[string]struct{})
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		for _, group := range groups_ {
			key := group + "|" + model
			if _, exists := abilitySet[key]; exists {
				continue
			}
			abilitySet[key] = struct{}{}
			ability := Ability{
				Group:     group,
				Model:     model,
				ChannelId: channel.Id,
				Enabled:   channel.Status == common.ChannelStatusEnabled,
				Priority:  channel.Priority,
				Weight:    uint(channel.GetWeight()),
				Tag:       channel.Tag,
			}
			abilities = append(abilities, ability)
		}
	}
	if len(abilities) == 0 {
		return nil
	}
	// choose DB or provided tx
	useDB := DB
	if tx != nil {
		useDB = tx
	}
	for _, chunk := range lo.Chunk(abilities, 50) {
		err := useDB.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
		if err != nil {
			return err
		}
	}
	return nil
}

func (channel *Channel) DeleteAbilities() error {
	return DB.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
}

// UpdateAbilities updates abilities of this channel.
// Make sure the channel is completed before calling this function.
func (channel *Channel) UpdateAbilities(tx *gorm.DB) error {
	isNewTx := false
	// 如果没有传入事务，创建新的事务
	if tx == nil {
		tx = DB.Begin()
		if tx.Error != nil {
			return tx.Error
		}
		isNewTx = true
		defer func() {
			if r := recover(); r != nil {
				tx.Rollback()
			}
		}()
	}

	// First delete all abilities of this channel
	err := tx.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
	if err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}

	if channel.UpstreamKind == UpstreamKindPlatformSite {
		if isNewTx {
			return tx.Commit().Error
		}
		return nil
	}

	// Then add new abilities
	models_ := channel.GetModels()
	groups_ := channel.GetGroups()
	abilitySet := make(map[string]struct{})
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		for _, group := range groups_ {
			key := group + "|" + model
			if _, exists := abilitySet[key]; exists {
				continue
			}
			abilitySet[key] = struct{}{}
			ability := Ability{
				Group:     group,
				Model:     model,
				ChannelId: channel.Id,
				Enabled:   channel.Status == common.ChannelStatusEnabled,
				Priority:  channel.Priority,
				Weight:    uint(channel.GetWeight()),
				Tag:       channel.Tag,
			}
			abilities = append(abilities, ability)
		}
	}

	if len(abilities) > 0 {
		for _, chunk := range lo.Chunk(abilities, 50) {
			err = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
			if err != nil {
				if isNewTx {
					tx.Rollback()
				}
				return err
			}
		}
	}

	// 如果是新创建的事务，需要提交
	if isNewTx {
		return tx.Commit().Error
	}

	return nil
}

func UpdateAbilityStatus(channelId int, status bool) error {
	return DB.Model(&Ability{}).Where("channel_id = ?", channelId).Select("enabled").Update("enabled", status).Error
}

func UpdateAbilityStatusByTag(tag string, status bool) error {
	return DB.Model(&Ability{}).Where("tag = ?", tag).Select("enabled").Update("enabled", status).Error
}

func UpdateAbilityByTag(tag string, newTag *string, priority *int64, weight *uint) error {
	ability := Ability{}
	if newTag != nil {
		ability.Tag = newTag
	}
	if priority != nil {
		ability.Priority = priority
	}
	if weight != nil {
		ability.Weight = *weight
	}
	return DB.Model(&Ability{}).Where("tag = ?", tag).Updates(ability).Error
}

var fixLock = sync.Mutex{}

func FixAbility() (int, int, error) {
	lock := fixLock.TryLock()
	if !lock {
		return 0, 0, errors.New("已经有一个修复任务在运行中，请稍后再试")
	}
	defer fixLock.Unlock()

	// truncate abilities table
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		err := DB.Exec("DELETE FROM abilities").Error
		if err != nil {
			common.SysLog(fmt.Sprintf("Delete abilities failed: %s", err.Error()))
			return 0, 0, err
		}
	} else {
		err := DB.Exec("TRUNCATE TABLE abilities").Error
		if err != nil {
			common.SysLog(fmt.Sprintf("Truncate abilities failed: %s", err.Error()))
			return 0, 0, err
		}
	}
	var channels []*Channel
	// Find all channels
	err := DB.Model(&Channel{}).Find(&channels).Error
	if err != nil {
		return 0, 0, err
	}
	if len(channels) == 0 {
		return 0, 0, nil
	}
	successCount := 0
	failCount := 0
	for _, chunk := range lo.Chunk(channels, 50) {
		ids := lo.Map(chunk, func(c *Channel, _ int) int { return c.Id })
		// Delete all abilities of this channel
		err = DB.Where("channel_id IN ?", ids).Delete(&Ability{}).Error
		if err != nil {
			common.SysLog(fmt.Sprintf("Delete abilities failed: %s", err.Error()))
			failCount += len(chunk)
			continue
		}
		// Then add new abilities
		for _, channel := range chunk {
			err = channel.AddAbilities(nil)
			if err != nil {
				common.SysLog(fmt.Sprintf("Add abilities for channel %d failed: %s", channel.Id, err.Error()))
				failCount++
			} else {
				successCount++
			}
		}
	}
	PublishChannelChanges()
	return successCount, failCount, nil
}

func (idx *modelAliasIndex) enabledAbilityModels(group string) []string {
	query := DB.Table("abilities").Where("enabled = ?", true)
	if group != "" {
		query = query.Where(commonGroupCol+" = ?", group)
	}
	var names []string
	if idx == nil {
		query.Distinct("model").Pluck("model", &names)
		return names
	}
	var rows []Ability
	if err := query.Select("channel_id", "model", "group").Find(&rows).Error; err != nil || len(rows) == 0 {
		return nil
	}
	channels, err := ordinaryAliasChannels()
	if err != nil {
		return nil
	}
	for _, row := range rows {
		if group != "" && row.Group != group {
			continue
		}
		if name := idx.ordinaryCatalogName(channels, row); name != "" {
			names = append(names, name)
		}
	}
	return names
}
