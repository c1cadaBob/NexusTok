package model

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/setting/reasoning"
	"gorm.io/gorm"
)

// UpstreamModelAlias 的主键由范围和完整原名生成，避免数据库排序规则合并大小写不同的名称。
type UpstreamModelAlias struct {
	ScopeKey  string `gorm:"primaryKey;size:64" json:"-"`
	ModelID   int    `gorm:"index;not null" json:"model_id"`
	Standard  string `gorm:"size:128;not null" json:"standard"`
	ChannelID int    `gorm:"index;not null" json:"channel_id"`
	Upstream  string `gorm:"size:255;not null" json:"upstream"`
	Position  int    `json:"position"`
	Disabled  bool   `json:"disabled"`
}

type AliasChange struct {
	UpstreamModelAlias
	Remove     bool                `json:"remove"`
	Previous   *UpstreamModelAlias `json:"previous,omitempty"`
	Hits       int                 `json:"hits"`
	Restricted int                 `json:"restricted"`
	LostSource bool                `json:"lost_source"`
	Targets    []string            `json:"targets,omitempty"`
}

type AliasChannelSnapshot struct {
	channel    *Channel
	ID         int                `json:"id"`
	Name       string             `json:"name"`
	Models     []string           `json:"models"`
	Mapping    map[string]string  `json:"mapping,omitempty"`
	Keys       []AliasKeySnapshot `json:"keys,omitempty"`
	Stale      bool               `json:"stale,omitempty"`
	Platform   bool               `json:"platform,omitempty"`
	CanRewrite bool               `json:"can_rewrite"`
	Disabled   bool               `json:"disabled,omitempty"`
}

type AliasKeySnapshot struct {
	Unavailable bool     `json:"unavailable,omitempty"`
	KeyID       uint     `json:"key_id"`
	Models      []string `json:"models"`
	Effective   []string `json:"effective"`
	LastSyncAt  int64    `json:"last_sync_at"`
}

type AliasCatalog struct {
	Version  string                 `json:"version"`
	Models   map[string]int         `json:"models"`
	Channels []AliasChannelSnapshot `json:"channels"`
	Rules    []UpstreamModelAlias   `json:"rules"`
}

type aliasScope struct {
	channel int
	name    string
}

type modelAliasIndex struct {
	byTarget   map[aliasScope]string
	byStandard map[aliasScope][]string
	targets    map[string]bool
	lookup     map[string][]string
	version    string
}

var currentModelAliases atomic.Pointer[modelAliasIndex]

func buildModelAliasIndex(rules []UpstreamModelAlias) *modelAliasIndex {
	if len(rules) == 0 {
		return nil
	}
	idx := &modelAliasIndex{
		byTarget: make(map[aliasScope]string), byStandard: make(map[aliasScope][]string),
		targets: make(map[string]bool), lookup: make(map[string][]string),
	}
	encoded, _ := common.Marshal(rules)
	idx.version = fmt.Sprintf("%x", sha256.Sum256(encoded))
	for _, rule := range rules {
		if rule.Disabled {
			continue
		}
		idx.byTarget[aliasScope{rule.ChannelID, rule.Upstream}] = rule.Standard
		idx.targets[rule.Upstream] = true
		idx.lookup[rule.Standard] = append(idx.lookup[rule.Standard], rule.Upstream)
		key := aliasScope{rule.ChannelID, rule.Standard}
		idx.byStandard[key] = append(idx.byStandard[key], rule.Upstream)
	}
	if len(idx.byTarget) == 0 {
		return nil
	}
	return idx
}

func loadModelAliases(tx *gorm.DB) ([]UpstreamModelAlias, error) {
	var rules []UpstreamModelAlias
	err := tx.Order("position ASC, scope_key ASC").Find(&rules).Error
	return rules, err
}

func (idx *modelAliasIndex) standard(channelID int, name string) string {
	if idx != nil {
		if value := idx.byTarget[aliasScope{channelID, name}]; value != "" {
			return value
		}
		if value := idx.byTarget[aliasScope{0, name}]; value != "" {
			return value
		}
	}
	return name
}

func (idx *modelAliasIndex) names(channelID int, raw []string) []string {
	if idx == nil {
		return raw
	}
	names := make([]string, 0, len(raw))
	for _, name := range raw {
		names = append(names, idx.standard(channelID, strings.TrimSpace(name)))
	}
	return uniqueModelNames(names)
}

// 只读取用于比对的字段，管理端预览不触发上游访问和快照更新。
func LoadAliasCatalog(tx *gorm.DB) (*AliasCatalog, error) {
	catalog := &AliasCatalog{Models: make(map[string]int), Channels: []AliasChannelSnapshot{}}
	rules, err := loadModelAliases(tx)
	if err != nil {
		return nil, err
	}
	catalog.Rules = rules
	var models []Model
	if err := tx.Select("id", "model_name").Where("name_rule = ?", NameRuleExact).Order("id").Find(&models).Error; err != nil {
		return nil, err
	}
	for _, m := range models {
		catalog.Models[m.ModelName] = m.Id
	}
	var channels []Channel
	if err := tx.Select("id", "name", "models", "model_mapping", "upstream_kind", "setting", "type", "status").Order("id").Find(&channels).Error; err != nil {
		return nil, err
	}
	var accounts []PlatformSiteAccount
	if err := tx.Select("channel_id", "last_sync_at", "sync_status").Find(&accounts).Error; err != nil {
		return nil, err
	}
	stale := make(map[int]bool)
	usable := make(map[int]bool)
	for i := range accounts {
		usable[accounts[i].ChannelID] = PlatformSiteSnapshotUsable(&accounts[i])
		stale[accounts[i].ChannelID] = PlatformSiteUsingLastSnapshot(&accounts[i])
	}
	var keys []UpstreamKey
	if err := tx.Select("id", "channel_id", "routing_key_id", "models", "allowed_models", "models_synced", "last_sync_at", "status", "missing_since", "expires_at", "remain_quota").Order("routing_key_id, id").Find(&keys).Error; err != nil {
		return nil, err
	}
	byChannel := make(map[int][]AliasKeySnapshot)
	for _, k := range keys {
		item := AliasKeySnapshot{Unavailable: !usable[k.ChannelID] || !k.IsRoutable(time.Now()), KeyID: k.RoutingKeyID, Models: k.GetModels(), LastSyncAt: k.LastSyncAt}
		if _, _, err := k.GetAllowedModels(); k.ModelsSynced && err == nil {
			item.Effective = k.GetEffectiveModels()
		}
		byChannel[k.ChannelID] = append(byChannel[k.ChannelID], item)
	}
	for i := range channels {
		ch := &channels[i]
		catalog.Channels = append(catalog.Channels, AliasChannelSnapshot{
			channel: ch, ID: ch.Id, Name: ch.Name, Models: ch.GetModels(), Keys: byChannel[ch.Id],
			Stale: stale[ch.Id], Platform: ch.UpstreamKind == UpstreamKindPlatformSite,
			CanRewrite: aliasRewriteAllowed(ch), Disabled: ch.Status != common.ChannelStatusEnabled,
		})
	}
	// 版本仅使用有序切片，避免 JSON 编码器遍历映射的顺序影响跨节点预览。
	mapping := make([]string, len(channels))
	for i := range channels {
		mapping[i] = channels[i].GetModelMapping()
	}
	data, err := common.Marshal([]any{models, mapping, catalog.Channels, rules})
	if err != nil {
		return nil, err
	}
	catalog.Version = fmt.Sprintf("%x", sha256.Sum256(data))
	for i := range channels {
		catalog.Channels[i].Mapping = parseChannelModelMappingForRouting(&channels[i])
	}
	return catalog, nil
}

func validateAliasChanges(tx *gorm.DB, catalog *AliasCatalog, changes []AliasChange, priced func(string) bool) error {
	existing := make(map[aliasScope]UpstreamModelAlias)
	for _, r := range catalog.Rules {
		existing[aliasScope{r.ChannelID, r.Upstream}] = r
	}
	var limits []string
	if err := tx.Model(&Token{}).Where("model_limits_enabled = ?", true).Distinct("model_limits").Pluck("model_limits", &limits).Error; err != nil {
		return err
	}
	restricted := make(map[string]bool)
	for _, list := range limits {
		for name := range strings.SplitSeq(list, ",") {
			restricted[strings.TrimSpace(name)] = true
		}
	}
	seen := make(map[aliasScope]bool)
	for i := range changes {
		change := &changes[i]
		name := strings.TrimSpace(change.Upstream)
		change.Upstream = name
		change.Standard = strings.TrimSpace(change.Standard)
		scope := aliasScope{change.ChannelID, name}
		if seen[scope] {
			return fmt.Errorf("第 %d 行别名在同一范围内重复", i+1)
		}
		seen[scope] = true
		change.ScopeKey = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%s", change.ChannelID, name))))
		old, found := existing[scope]
		change.Previous = nil
		if found {
			change.Previous = &old
		}
		if change.Remove {
			if !found || old.Standard != change.Standard {
				return ErrMetadataSyncConflict
			}
			change.UpstreamModelAlias = old
			delete(existing, scope)
			continue
		}
		change.ModelID = catalog.Models[change.Standard]
		if change.ModelID == 0 || change.Standard == "" || name == "" || name == "." || name == ".." || len(name) > 255 || strings.ContainsAny(name, ",，*?") || strings.IndexFunc(name, unicode.IsControl) >= 0 || reasoning.BaseModelName(name) != name || change.Position < 0 || change.Position > 1000000 {
			return fmt.Errorf("第 %d 行需要精确的标准模型、上游原名和有效顺序", i+1)
		}
		if found && old.ModelID != change.ModelID {
			return fmt.Errorf("%s 已关联其他模型，请先解除关联", name)
		}
		if catalog.Models[name] != 0 || !change.Disabled && (restricted[name] || priced(name)) {
			return fmt.Errorf("%s 已有独立模型、价格或令牌限制，请先处理冲突", name)
		}
		validChannel := change.ChannelID == 0
		for _, ch := range catalog.Channels {
			if change.ChannelID != 0 && ch.ID != change.ChannelID {
				continue
			}
			validChannel = true
			if !change.Disabled && ch.Mapping[name] != "" {
				return fmt.Errorf("渠道 %d 已有显式映射，请先解决冲突", ch.ID)
			}
		}
		if !validChannel {
			return fmt.Errorf("渠道 %d 不存在", change.ChannelID)
		}
		existing[scope] = change.UpstreamModelAlias
	}
	for scope, rule := range existing {
		if scope.channel == 0 || rule.Disabled {
			continue
		}
		if global, ok := existing[aliasScope{0, scope.name}]; ok && !global.Disabled && global.ModelID != rule.ModelID {
			return fmt.Errorf("%s 与全局别名冲突", scope.name)
		}
	}
	rules := slices.Collect(maps.Values(existing))
	slices.SortFunc(rules, func(a, b UpstreamModelAlias) int {
		if n := cmp.Compare(a.Position, b.Position); n != 0 {
			return n
		}
		return strings.Compare(a.ScopeKey, b.ScopeKey)
	})
	before, after := buildModelAliasIndex(catalog.Rules), buildModelAliasIndex(rules)
	for i := range changes {
		changes[i].preview(catalog.Channels, before, after)
	}
	return nil
}

// 预览基于已同步快照和允许列表。实际请求还需按请求分组、健康和凭据逐一复核。
func (c *AliasChange) preview(channels []AliasChannelSnapshot, before, after *modelAliasIndex) {
	c.Hits, c.Restricted, c.Targets = 0, 0, nil
	hadSource, hasSource := false, false
	for _, ch := range channels {
		keys := ch.Keys
		if !ch.Platform {
			keys = []AliasKeySnapshot{{Models: ch.Models, Effective: ch.Models}}
		}
		for _, key := range keys {
			inScope := c.ChannelID == 0 || c.ChannelID == ch.ID
			found := inScope && slices.Contains(key.Models, c.Upstream)
			if ch.Disabled || key.Unavailable {
				if found {
					c.Restricted++
				}
				continue
			}
			if !hadSource {
				_, hadSource = before.resolve(ch.channel, c.Standard, key.Effective, ch.Platform)
			}
			target, ok := after.resolve(ch.channel, c.Standard, key.Effective, ch.Platform)
			hasSource = hasSource || ok
			if !found {
				continue
			}
			if !ok || !slices.Contains(key.Effective, c.Upstream) {
				c.Restricted++
				continue
			}
			name := target.Upstream
			if name == "" {
				name = resolveMappedModelName(ch.Mapping, c.Standard)
			}
			if name == c.Upstream {
				c.Hits++
			}
			if !slices.Contains(c.Targets, name) {
				c.Targets = append(c.Targets, name)
			}
		}
	}
	c.LostSource = hadSource && !hasSource
}

// EditModelAliases 对预览和应用执行相同校验，写入前在资料锁下复核快照。
func EditModelAliases(version string, changes []AliasChange, preview bool, priced func(string) bool) error {
	if len(changes) == 0 || len(changes) > 1000 {
		return errors.New("请选择 1 到 1000 条别名")
	}
	apply := func(tx *gorm.DB) error {
		catalog, err := LoadAliasCatalog(tx)
		if err != nil {
			return err
		}
		if catalog.Version != version {
			return ErrMetadataSyncConflict
		}
		if err := validateAliasChanges(tx, catalog, changes, priced); err != nil {
			return err
		}
		if preview {
			return nil
		}
		for _, change := range changes {
			if change.Remove {
				if err := tx.Delete(&UpstreamModelAlias{}, "scope_key = ?", change.ScopeKey).Error; err != nil {
					return err
				}
			} else if err := tx.Save(&change.UpstreamModelAlias).Error; err != nil {
				return err
			}
		}
		return nil
	}
	if preview {
		return apply(DB)
	}
	if err := metadataTransaction(apply); err != nil {
		return err
	}
	PublishChannelChanges()
	return nil
}

func guardAliasMetadata(tx *gorm.DB, ids []int, newName string, newRule int) error {
	if currentModelAliases.Load() == nil && !tx.Migrator().HasTable(&UpstreamModelAlias{}) {
		return nil
	}
	var rules []UpstreamModelAlias
	if err := tx.Where("model_id IN ? OR upstream = ?", ids, newName).Find(&rules).Error; err != nil {
		return err
	}
	for _, r := range rules {
		if r.Upstream == newName || (slices.Contains(ids, r.ModelID) && (r.Standard != newName || newRule != NameRuleExact)) {
			return fmt.Errorf("请先解除 %s 与 %s 的上游别名关联", r.Standard, r.Upstream)
		}
	}
	return nil
}
