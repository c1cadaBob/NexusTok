// 请求开始时固定实例与插件版本。渠道重试只重新计算与本次渠道相关的部分。
package requestplugin

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const planKey = "request_plugin_plan"
const (
	rejected       types.ErrorCode = "request_rejected"
	failed         types.ErrorCode = "request_plugin_failed"
	responseFailed types.ErrorCode = "response_plugin_failed"
)

type binding struct {
	jsplugin.Instance
	plugin *jsplugin.LoadedPlugin
}

type plan struct {
	entries []binding
	model   string
	format  types.RelayFormat
	early   map[string]bool
}

func IsLocal(err *types.NewAPIError) bool {
	return err != nil && (err.GetErrorCode() == failed || err.GetErrorCode() == responseFailed || err.GetErrorCode() == rejected)
}

func ResponseFailure() *types.NewAPIError {
	return types.NewErrorWithStatusCode(errors.New("提供商插件响应转换失败"), responseFailed, http.StatusInternalServerError, types.ErrOptionWithSkipRetry())
}

func failure() *types.NewAPIError {
	return types.NewErrorWithStatusCode(errors.New("请求插件处理失败"), failed, http.StatusInternalServerError, types.ErrOptionWithSkipRetry())
}

func Begin(c *gin.Context, format types.RelayFormat) *types.NewAPIError {
	instances := jsplugin.Instances()
	if len(instances) == 0 || format == types.RelayFormatOpenAIRealtime || strings.HasPrefix(c.ContentType(), "multipart/") || c.ContentType() == "application/x-www-form-urlencoded" {
		return nil
	}
	generation := jsplugin.DefaultRegistry.Generation()
	p := &plan{model: common.GetContextKeyString(c, constant.ContextKeyOriginalModel), format: format, early: make(map[string]bool)}
	for _, i := range instances {
		if !i.Enabled {
			continue
		}
		plugin, ok := generation.Get(i.Plugin)
		if !ok || len(plugin.Meta.RequestHooks) == 0 {
			continue
		}
		p.entries = append(p.entries, binding{i, plugin})
	}
	if len(p.entries) == 0 {
		return nil
	}
	c.Set(planKey, p)
	group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	if common.GetContextKeyString(c, constant.ContextKeyTokenGroup) == "auto" {
		group = ""
	}
	hooks := p.selectHooks("ingress", group, nil)
	if len(hooks) == 0 {
		return nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		if common.IsRequestBodyTooLargeError(err) {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, 413, types.ErrOptionWithSkipRetry())
		}
		return failure()
	}
	body, err := storage.Bytes()
	if err != nil {
		return failure()
	}
	if !gjson.ValidBytes(body) {
		return types.NewErrorWithStatusCode(errors.New("请求 JSON 格式无效"), types.ErrorCodeInvalidRequest, 400, types.ErrOptionWithSkipRetry())
	}
	state := callState{body: body, model: p.model, format: format, group: group}
	for _, hook := range hooks {
		p.early[hook.ID] = true
		if e := state.run(c, "ingress", hook); e != nil {
			return e
		}
	}
	if bytes.Equal(body, state.body) {
		return nil
	}
	next, err := common.CreateBodyStorage(state.body)
	if err != nil {
		return failure()
	}
	common.CleanupBodyStorage(c)
	c.Set(common.KeyBodyStorage, next)
	c.Set(common.KeyRequestBody, state.body)
	c.Request.ContentLength = next.Size()
	c.Request.Body = io.NopCloser(next)
	return nil
}

func (p *plan) selectHooks(stage, group string, info *relaycommon.RelayInfo) []binding {
	channelType := 0
	var ids []string
	if info != nil {
		channelType = info.ChannelType
		ids = info.ChannelSetting.RequestPlugins
	}
	var global, groups, local []binding
	for _, b := range p.entries {
		if !slices.Contains(b.plugin.Meta.RequestHooks, stage) || (stage == "ingress" && p.early[b.ID]) || !b.Matches(b.plugin, p.model, channelType) {
			continue
		}
		switch {
		case b.Global || b.PluginScope != nil:
			global = append(global, b)
		case group != "" && slices.Contains(b.Groups, group):
			groups = append(groups, b)
		case slices.Contains(ids, b.ID):
			local = append(local, b)
		}
	}
	result := append(global, groups...)
	for n, id := range ids {
		if slices.Contains(ids[:n], id) {
			continue
		}
		for _, b := range local {
			if b.ID == id {
				result = append(result, b)
				break
			}
		}
	}
	return result
}

func (s *callState) stage(c *gin.Context, name string) *types.NewAPIError {
	raw, _ := c.Get(planKey)
	p, _ := raw.(*plan)
	if p == nil {
		return nil
	}
	for _, hook := range p.selectHooks(name, s.info.UsingGroup, s.info) {
		if name == "request" && s.body == nil {
			storage, err := common.GetBodyStorage(c)
			if err != nil {
				return failure()
			}
			s.body, err = storage.Bytes()
			if err != nil {
				return failure()
			}
		}
		if e := s.run(c, name, hook); e != nil {
			return e
		}
	}
	return nil
}

// 透传仅开放只读的出口检查，按需读取存储，不改变发送字节。
func CheckPassThrough(c *gin.Context, info *relaycommon.RelayInfo, storage common.BodyStorage) *types.NewAPIError {
	raw, _ := c.Get(planKey)
	p, _ := raw.(*plan)
	if p == nil || len(p.selectHooks("egress", info.UsingGroup, info)) == 0 {
		return nil
	}
	body, err := storage.Bytes()
	if err != nil {
		return failure()
	}
	s := callState{info: info, body: body, format: info.RelayFormat, model: info.OriginModelName, group: info.UsingGroup}
	return s.stage(c, "egress")
}
