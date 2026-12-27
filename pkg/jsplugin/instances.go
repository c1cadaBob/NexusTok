package jsplugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/MoeForge/moego/regexp"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/setting/reasoning"
)

const InstancesOption = "request_plugin_setting.instances"

type TransformScope struct {
	Models       []string `json:"models"`
	ChannelTypes []int    `json:"channelTypes"`
}

// 管理员确认的范围与插件当前声明分开保存，升级只能自动收窄范围。
type ApprovedScope struct {
	Models       []string `json:"models"`
	ChannelTypes []int    `json:"channel_types"`
}

type Instance struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Plugin      string          `json:"plugin"`
	Enabled     bool            `json:"enabled"`
	Global      bool            `json:"global"`
	Groups      []string        `json:"groups"`
	Models      []string        `json:"models"`
	Config      json.RawMessage `json:"config"`
	PluginScope *ApprovedScope  `json:"plugin_scope,omitempty"`
}

func validateRules(rules []string) error {
	if len(rules) > 100 {
		return errors.New("模型规则最多 100 条")
	}
	for i, r := range rules {
		if r == "" || len(r) > 128 || strings.TrimSpace(r) != r || slices.Contains(rules[:i], r) {
			return errors.New("模型规则为空、重复或超过长度限制")
		}
		if pattern, ok := strings.CutPrefix(r, "re:"); ok {
			if _, err := regexp.Compile(pattern); pattern == "" || err != nil {
				return errors.New("模型正则表达式无效")
			}
		}
	}
	return nil
}

func (s TransformScope) Validate() error {
	if (len(s.Models) == 0 && len(s.ChannelTypes) == 0) || len(s.ChannelTypes) > 64 {
		return errors.New("插件范围必须限定模型或渠道类型")
	}
	for i, v := range s.ChannelTypes {
		if v <= 0 || slices.Contains(s.ChannelTypes[:i], v) {
			return errors.New("渠道类型无效或重复")
		}
	}
	return validateRules(s.Models)
}

func (s TransformScope) Covers(model string, channelType int) bool {
	if len(s.ChannelTypes) > 0 && !slices.Contains(s.ChannelTypes, channelType) {
		return false
	}
	if len(s.Models) == 0 {
		return true
	}
	base := reasoning.BaseModelName(model)
	for _, r := range s.Models {
		if dto.MatchModelRule(r, model) || (base != model && dto.MatchModelRule(r, base)) {
			return true
		}
	}
	return false
}

func (i Instance) Matches(p *LoadedPlugin, model string, channelType int) bool {
	if !i.Enabled || p == nil || len(p.Meta.RequestHooks) == 0 {
		return false
	}
	if i.PluginScope != nil {
		confirmed := TransformScope(*i.PluginScope)
		return p.Meta.Scope != nil && confirmed.Covers(model, channelType) && p.Meta.Scope.Covers(model, channelType)
	}
	return TransformScope{Models: i.Models}.Covers(model, channelType)
}

var instances atomic.Pointer[[]Instance]
var instanceID = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)

// 已发布的切片及配置只读，更新时整体替换，执行中的请求保留原快照。
func Instances() []Instance {
	if current := instances.Load(); current != nil {
		return *current
	}
	return []Instance{}
}

func LoadInstances(raw string) error {
	list, err := ParseInstances(raw, false)
	if err == nil {
		instances.Store(&list)
	}
	return err
}

// 节点同步可能早于插件加载，只有管理员保存时才核对当前版本与已确认的范围。
func ParseInstances(raw string, saving bool) ([]Instance, error) {
	var list []Instance
	if len(raw) > 1<<20 || common.UnmarshalJsonStr(raw, &list) != nil || list == nil || len(list) > 128 {
		return nil, errors.New("实例必须是最多 128 项、1 MiB 以内的数组")
	}
	var fields []map[string]json.RawMessage
	if err := common.UnmarshalJsonStr(raw, &fields); err != nil {
		return nil, errors.New("实例必须为对象")
	}
	ids := map[string]bool{}
	for n := range list {
		i := &list[n]
		for key := range fields[n] {
			switch key {
			case "id", "name", "plugin", "enabled", "global", "groups", "models", "config":
			case "plugin_scope":
				var scope map[string]json.RawMessage
				if common.Unmarshal(fields[n][key], &scope) != nil || scope == nil {
					return nil, errors.New("插件范围必须是对象")
				}
				for field := range scope {
					if field != "channel_types" && field != "models" {
						return nil, fmt.Errorf("未知的插件范围字段 %q", field)
					}
				}
			default:
				return nil, fmt.Errorf("实例 %d 存在未知字段 %q", n+1, key)
			}
		}
		if !instanceID.MatchString(i.ID) || ids[i.ID] || strings.TrimSpace(i.Name) == "" || len(i.Name) > 256 || !pluginKeyPattern.MatchString(i.Plugin) {
			return nil, fmt.Errorf("实例 %d 名称、插件或唯一标识无效", n+1)
		}
		ids[i.ID] = true
		if err := validateRules(i.Models); err != nil {
			return nil, err
		}
		if i.Models == nil {
			i.Models = []string{}
		}
		if i.Groups == nil {
			i.Groups = []string{}
		}
		for _, g := range i.Groups {
			if g == "" || g != strings.TrimSpace(g) {
				return nil, errors.New("分组无效")
			}
		}
		if len(i.Config) == 0 {
			i.Config = json.RawMessage("{}")
		}
		if _, err := configObject(i.Config); err != nil || string(i.Config) == "null" {
			return nil, errors.New("实例配置必须是对象")
		}
		if i.PluginScope != nil {
			scope := TransformScope(*i.PluginScope)
			if i.Global || len(i.Groups) > 0 || len(i.Models) > 0 || scope.Validate() != nil {
				return nil, errors.New("跟随插件范围时不能另设全局、分组或模型")
			}
		}
		if !saving {
			continue
		}
		plugin, ok := DefaultRegistry.Get(i.Plugin)
		if !ok || len(plugin.Meta.RequestHooks) == 0 {
			// 停用或卸载后仍允许保留已关闭的实例，方便管理员分批清理。
			if !i.Enabled && slices.ContainsFunc(Instances(), func(old Instance) bool { return old.ID == i.ID && old.Plugin == i.Plugin }) {
				continue
			}
			return nil, fmt.Errorf("实例 %s 未找到可用请求处理插件", i.ID)
		}
		if i.PluginScope != nil {
			equal := func(s *TransformScope) bool {
				return s != nil && slices.Equal(i.PluginScope.Models, s.Models) && slices.Equal(i.PluginScope.ChannelTypes, s.ChannelTypes)
			}
			approved := equal(plugin.Meta.Scope)
			for _, old := range Instances() {
				if old.ID == i.ID && old.Plugin == i.Plugin && equal((*TransformScope)(old.PluginScope)) {
					approved = true
					break
				}
			}
			if !approved {
				return nil, errors.New("请确认插件当前声明的作用范围")
			}
		}
		if _, err := plugin.ValidateConfig(i.Config); err != nil {
			return nil, fmt.Errorf("实例 %s 配置与插件声明不符", i.ID)
		}
	}
	return list, nil
}
