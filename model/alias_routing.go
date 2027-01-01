package model

import (
	"slices"
	"strings"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/setting/model_setting"
	"github.com/c1cadaBob/NexusTok/setting/ratio_setting"
	"github.com/c1cadaBob/NexusTok/setting/reasoning"
)

// SelectedModelAlias 只属于本次尝试，不写入共享渠道或密钥快照。
type SelectedModelAlias struct {
	Upstream string
	Source   string
	Version  string
}

func StandardModelNames(channelID int, names []string) []string {
	return currentModelAliases.Load().names(channelID, names)
}

func (idx *modelAliasIndex) hasStandard(name string) bool {
	return idx != nil && len(idx.lookup[name]) > 0
}

func IsAliasStandard(name string) bool {
	return currentModelAliases.Load().hasStandard(reasoning.BaseModelName(name))
}

func IsPrivateModelName(channelID int, name string) bool {
	base := reasoning.BaseModelName(name)
	return currentModelAliases.Load().standard(channelID, base) != base
}

// 数据库候选先按标准名和原名一起查，再按具体渠道的范围精确复核。
func (idx *modelAliasIndex) lookupNames(names []string) []string {
	if idx == nil {
		return names
	}
	result := slices.Clone(names)
	for _, name := range names {
		result = append(result, idx.lookup[name]...)
	}
	return uniqueModelNames(result)
}

func aliasRewriteAllowed(channel *Channel) bool {
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled {
		return false
	}
	// 签名、任务插件及自定义脚本有独立的模型声明或最终请求构造流程。
	switch channel.Type {
	case constant.ChannelTypeTaskPlugin, constant.ChannelTypeAdvancedCustom, constant.ChannelTypeAws, constant.ChannelTypeVertexAi,
		constant.ChannelTypeTencent, constant.ChannelTypeXunfei, constant.ChannelTypeReplicate, constant.ChannelTypeDify,
		constant.ChannelTypeBaidu, constant.ChannelTypeZhipu, constant.ChannelCloudflare, constant.ChannelTypePaLM,
		constant.ChannelTypeMidjourney, constant.ChannelTypeMidjourneyPlus, constant.ChannelTypeSunoAPI,
		constant.ChannelTypeKling, constant.ChannelTypeJimeng, constant.ChannelTypeVidu, constant.ChannelTypeDoubaoVideo:
		return false
	}
	var settings dto.ChannelSettings
	if channel.Setting != nil && *channel.Setting != "" {
		if common.UnmarshalJsonStr(*channel.Setting, &settings) != nil || settings.PassThroughBodyEnabled {
			return false
		}
	}
	return true
}

// 仅在需要按仓库规则解析时切换到逐密钥匹配。已有显式映射也可能以私有名结尾。
func (idx *modelAliasIndex) applies(channel *Channel, request, mapped string) bool {
	if idx == nil {
		return false
	}
	base := reasoning.BaseModelName(request)
	return idx.hasStandard(base) || idx.standard(channel.Id, base) != base || idx.standard(channel.Id, mapped) != mapped
}

// 直接命中优先级只在一把密钥内生效，候选权重与别名数量无关。
func (idx *modelAliasIndex) resolve(channel *Channel, request string, available []string, platform bool) (SelectedModelAlias, bool) {
	var direct SelectedModelAlias
	if strings.TrimSpace(request) == "" {
		return direct, true
	}
	if idx == nil && !platform {
		return direct, channelSupportsModel(channel, request)
	}
	base := reasoning.BaseModelName(request)
	if idx.standard(channel.Id, base) != base {
		return direct, false
	}
	mapping := parseChannelModelMappingForRouting(channel)
	explicit := mapping[request] != "" || mapping[base] != ""
	target := request
	if explicit {
		end := resolveMappedModelName(mapping, request)
		if mapped := mapping[end]; mapped != "" && mapped != end {
			return direct, false
		}
		// 普通渠道按声明的入口模型匹配，平台密钥按真实终点匹配。
		if platform {
			target = end
		}
		if idx.standard(channel.Id, end) != end {
			if !aliasRewriteAllowed(channel) {
				return direct, false
			}
			// 显式映射命中已登记的私有名时也应保护响应和日志。
			direct = SelectedModelAlias{Upstream: end, Version: idx.version, Source: "mapping"}
		}
	}
	normalized := ratio_setting.RoutingMatchModelName(target)
	for _, item := range available {
		if item == target || idx.standard(channel.Id, item) == item && ratio_setting.RoutingMatchModelName(item) == normalized {
			return direct, true
		}
	}
	if !idx.hasStandard(base) || explicit || !aliasRewriteAllowed(channel) {
		return direct, false
	}
	for _, id := range []int{channel.Id, 0} {
		for _, name := range idx.byStandard[aliasScope{id, base}] {
			if slices.Contains(available, name) {
				source := "channel"
				if id == 0 {
					source = "global"
				}
				return SelectedModelAlias{Upstream: name, Version: idx.version, Source: source}, true
			}
		}
	}
	return direct, false
}

// 同一渠道批量读取能力，禁止一个别名一次查询。不存在能力记录时沿用已同步快照。
func keyGroupModels(keys []UpstreamKey, group string) (map[uint][]string, error) {
	ids := make([]uint, 0, len(keys))
	for i := range keys {
		ids = append(ids, keys[i].ID)
	}
	allowed := make(map[uint]map[string]bool)
	for part := range slices.Chunk(ids, 400) {
		var rows []UpstreamKeyAbility
		if err := DB.Where("upstream_key_id IN ?", part).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			if allowed[row.UpstreamKeyID] == nil {
				allowed[row.UpstreamKeyID] = make(map[string]bool)
			}
			if row.Enabled && (row.Group == "" || row.Group == group) {
				allowed[row.UpstreamKeyID][row.Model] = true
			}
		}
	}
	result := make(map[uint][]string, len(keys))
	for i := range keys {
		k := &keys[i]
		if _, _, err := k.GetAllowedModels(); err != nil {
			continue
		}
		for _, name := range k.GetEffectiveModels() {
			if names := allowed[k.ID]; names == nil || names[name] {
				result[k.ID] = append(result[k.ID], name)
			}
		}
	}
	return result, nil
}

func (key *UpstreamKey) resolveTestModel(channel *Channel, group, name string) bool {
	if strings.TrimSpace(name) == "" {
		return true
	}
	idx := currentModelAliases.Load()
	mapped := resolveChannelUpstreamModelName(channel, name)
	if !idx.applies(channel, name, mapped) {
		return upstreamKeySupportsModel(key, group, mapped)
	}
	if group != "" && !channelSupportsGroup(channel, group) {
		return false
	}
	models, err := keyGroupModels([]UpstreamKey{*key}, group)
	if err != nil {
		return false
	}
	var ok bool
	key.SelectedAlias, ok = idx.resolve(channel, name, models[key.ID], true)
	return ok
}

func (idx *modelAliasIndex) channelNames(channel *Channel) []string {
	names := channel.GetModels()
	if channel.UpstreamKind == UpstreamKindPlatformSite {
		names = platformSiteRoutingModels(channel)
	}
	return idx.names(channel.Id, names)
}

// 普通渠道共用父渠道声明的能力。仅加载改名所需的设置，避免为每个模型单独读取渠道。
func ordinaryAliasChannels() (map[int]*Channel, error) {
	var rows []Channel
	if err := DB.Select("id", "type", "setting", "models", "model_mapping").
		Where("status = ?", common.ChannelStatusEnabled).Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[int]*Channel, len(rows))
	for i := range rows {
		result[rows[i].Id] = &rows[i]
	}
	return result, nil
}

func (idx *modelAliasIndex) ordinaryCatalogName(channels map[int]*Channel, row Ability) string {
	name := idx.standard(row.ChannelId, row.Model)
	if name == row.Model {
		return name
	}
	channel := channels[row.ChannelId]
	if channel == nil {
		return ""
	}
	if _, ok := idx.resolve(channel, name, channel.GetModels(), false); !ok {
		return ""
	}
	return name
}

// platformModelsForGroup 仅批量读取别名涉及的能力字段。目录不读取密钥明文，不修复路由关系。
func (idx *modelAliasIndex) platformModelsForGroup(channel *Channel, group string) ([]string, error) {
	names := idx.channelNames(channel)
	if idx == nil || !slices.ContainsFunc(names, idx.hasStandard) {
		return names, nil
	}
	var keys []UpstreamKey
	if err := DB.Select("id", "channel_id", "status", "models", "models_synced", "allowed_models", "remain_quota", "expires_at", "missing_since").
		Where("channel_id = ? AND status = ? AND models_synced = ?", channel.Id, UpstreamKeyStatusEnabled, true).Find(&keys).Error; err != nil {
		return nil, err
	}
	now := time.Now()
	keys = slices.DeleteFunc(keys, func(k UpstreamKey) bool { return !k.IsRoutable(now) })
	available, err := keyGroupModels(keys, group)
	if err != nil {
		return nil, err
	}
	names = slices.DeleteFunc(names, func(name string) bool {
		if !idx.hasStandard(name) {
			return false
		}
		for _, models := range available {
			if _, ok := idx.resolve(channel, name, models, true); ok {
				return false
			}
		}
		return true
	})
	return names, nil
}

// StandardTestModels 返回标准名及其在当前密钥上的实际目标，不改变允许列表的原名。
func StandardTestModels(channel *Channel, available []string) ([]string, map[string]string) {
	idx := currentModelAliases.Load()
	names := idx.names(channel.Id, available)
	if idx == nil {
		return names, nil
	}
	models := make([]string, 0, len(names))
	targets := make(map[string]string)
	for _, name := range names {
		if !idx.hasStandard(name) {
			models = append(models, name)
			continue
		}
		alias, ok := idx.resolve(channel, name, available, channel.UpstreamKind == UpstreamKindPlatformSite)
		if !ok {
			continue
		}
		models = append(models, name)
		if alias.Upstream != "" {
			targets[name] = alias.Upstream
		}
	}
	return models, targets
}

func IsAliasTarget(name string) bool {
	idx := currentModelAliases.Load()
	return idx != nil && idx.targets[reasoning.BaseModelName(name)]
}
