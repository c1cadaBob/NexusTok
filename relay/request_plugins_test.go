package relay

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/middleware"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	relayconstant "github.com/c1cadaBob/NexusTok/relay/constant"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relay/requestplugin"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pluginFixture(t *testing.T, source, instances string) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	p, err := jsplugin.DefaultRegistry.Register(source, jsplugin.Options{})
	require.NoError(t, err)
	original, err := common.Marshal(jsplugin.Instances())
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, jsplugin.DefaultRegistry.Unregister(p.Meta.Key))
		require.NoError(t, jsplugin.LoadInstances(string(original)))
	})
	_, err = jsplugin.ParseInstances(instances, true)
	require.NoError(t, err)
	require.NoError(t, jsplugin.LoadInstances(instances))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"chat","stream":false,"steps":[],"n":1,"image":"data:image/png;base64,AAAA","large":9007199254740993}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Authorization", "private")
	c.Set("original_model", "chat")
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "team")
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	info := &relaycommon.RelayInfo{OriginModelName: "chat", UsingGroup: "team", RelayFormat: types.RelayFormatOpenAI, Request: &dto.GeneralOpenAIRequest{Model: "chat"}, ChannelMeta: &relaycommon.ChannelMeta{ChannelType: 61, ChannelId: 2, ApiKey: "private", UpstreamModelName: "chat-mapped", ChannelOtherSettings: dto.ChannelOtherSettings{AdvancedCustom: p.Meta.ProviderConfig(nil)}}}
	if len(p.Meta.Relay) > 0 {
		c.Set(jsplugin.ContextKeyProvider, p)
	}
	return c, info
}

func TestRequestPluginStages(t *testing.T) {
	c, info := pluginFixture(t, `export const meta={apiVersion:1,key:"stages",name:"组合插件",author:{name:"测试"},version:"1.0.0",
 configSchema:{type:"object",properties:{effort:{type:"string",title:"推理强度",default:"low"}}},
 relay:[{incoming_path:"/v1/chat/completions",upstream_path:"/chat"}]};
 export function ingress(ctx,req){
 if(req.headers.Authorization||ctx.apiKey||req.body.image!="[media:0]")throw Error("隔离失败");
 return {action:"continue",effects:[{type:"json.patch",ops:[{op:"add",path:"/steps/-",value:ctx.instance.id}]}]}}
 export function request(ctx,req){
 if(ctx.upstreamModel!="chat-mapped")throw Error("映射失败");
 return {action:"continue",effects:[{type:"reasoning.set",effort:ctx.config.effort}]}}
 export function outbound(ctx,req){return {action:"continue",effects:[{type:"header.patch",set:{"X-Demo":ctx.instance.id}},{type:"json.patch",ops:[{op:"add",path:"/flag",value:false},{op:"add",path:"/metadata",value:{trace:"enabled"}}]}]}}
 export function egress(ctx,req){return req.body.flag===true?{action:"continue"}:{action:"reject",code:"override_missing"}}
 export function prepareRequest(ctx,req){if(ctx.apiKey||req.headers.Authorization||req.upstreamPath!="/chat")throw Error("上下文异常");return {effects:[{type:"json.patch",ops:[{op:"add",path:"/provider",value:"ok"}]}]}}
 `, `[{"id":"g","name":"全局","plugin":"stages","global":true,"enabled":true},{"id":"team","name":"分组","plugin":"stages","groups":["team"],"enabled":true},{"id":"local","name":"渠道","plugin":"stages","enabled":true}]`)
	info.ChannelSetting.RequestPlugins = []string{"local", "g", "team"}
	info.ParamOverride = map[string]any{"flag": true}
	require.Nil(t, requestplugin.Begin(c, info.RelayFormat))
	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	body, err := storage.Bytes()
	require.NoError(t, err)
	assert.Contains(t, string(body), `"steps":["g","team"]`)
	require.NoError(t, jsplugin.LoadInstances("[]"))
	req := &dto.GeneralOpenAIRequest{}
	require.NoError(t, helper.ApplyReasoningModelSuffix(c, info, req))
	assert.Equal(t, "low", req.ReasoningEffort)
	for attempt := range 2 {
		info.RetryIndex = attempt
		next, apiErr := prepareJSONRequest(c, info, body)
		require.Nil(t, apiErr)
		assert.Contains(t, string(next), `"steps":["g","team","local"]`)
		assert.Contains(t, string(next), `"provider":"ok"`)
		assert.Contains(t, string(next), `"trace":"enabled"`)
		assert.Contains(t, string(next), "9007199254740993")
		assert.Contains(t, string(next), "data:image/png;base64,AAAA")
		assert.Equal(t, "local", info.PluginHeaders.Get("X-Demo"))
	}
}

func TestRequestPluginPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, result string
		optional     bool
		status       int
	}{
		{"保护费用", `return {action:"continue",effects:[{type:"json.patch",ops:[{op:"replace",path:"/n",value:2}]}]}`, false, 500},
		{"保护嵌套费用", `return {action:"continue",effects:[{type:"json.patch",ops:[{op:"add",path:"/generationConfig",value:{candidateCount:2}}]}]}`, false, 500},
		{"禁止认证头", `return {action:"continue",effects:[{type:"header.patch",set:{"X-API-Key":"bad"}}]}`, false, 500},
		{"可选插件仍可拒绝", `return {action:"reject",code:"rule",message:"private"}`, true, 400},
		{"异常脱敏", `throw Error("private")`, false, 500},
		{"原子回退", `return {action:"continue",effects:[{type:"header.patch",set:{"X-Partial":"bad"}},{type:"json.patch",ops:[{op:"test",path:"/n",value:9}]}]}`, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			optional := ""
			if tc.optional {
				optional = ",optional:true"
			}
			c, info := pluginFixture(t, `export const meta={apiVersion:1,key:"policy",name:"策略",author:{name:"测试"},version:"1.0.0"`+optional+`};export function outbound(){`+tc.result+`}`, `[{"id":"p","name":"策略","plugin":"policy","enabled":true,"global":true,"models":["re:^chat$"]}]`)
			require.Nil(t, requestplugin.Begin(c, info.RelayFormat))
			body := []byte(`{"n":1}`)
			next, e := prepareJSONRequest(c, info, body)
			if tc.status == 0 {
				require.Nil(t, e)
				assert.Equal(t, body, next)
				assert.Empty(t, info.PluginHeaders)
				return
			}
			require.NotNil(t, e)
			assert.Equal(t, tc.status, e.StatusCode)
			assert.True(t, requestplugin.IsLocal(e))
			assert.NotContains(t, e.Error(), "private")
		})
	}
}

func TestProviderPluginSendsPreparedRequest(t *testing.T) {
	c, info := pluginFixture(t, `export const meta={apiVersion:1,key:"send-provider",name:"提供商",version:"1.0.0",author:{name:"测试"},
	channelConfig:{type:"object",properties:{feature:{type:"string",title:"功能",default:"enabled"}}},
	relay:[{incoming_path:"/v1/chat/completions",upstream_path:"/chat",default_enabled:false}]};
	export function prepareRequest(ctx,req) {
		if(req.headers.Authorization||ctx.apiKey||ctx.config.feature!=="enabled") throw Error("配置或隔离错误")
		return {effects:[{type:"header.patch",set:{"X-Feature":ctx.config.feature,"X-Override":"before"}},{type:"json.patch",ops:[{op:"add",path:"/store",value:false}]}]}
	}`, "[]")
	assert.Nil(t, GetTaskAdaptor("send-provider"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/chat", r.URL.Path)
		assert.Equal(t, "Bearer test-only", r.Header.Get("Authorization"))
		assert.Equal(t, "enabled", r.Header.Get("X-Feature"))
		assert.Equal(t, "after", r.Header.Get("X-Override"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"model":"chat","store":false}`, string(body))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	header := `{"X-Override":"after"}`
	ch := &model.Channel{Type: constant.ChannelTypeTaskPlugin, BaseURL: &server.URL, HeaderOverride: &header, SelectedRoutingKey: &model.RoutingKeySelection{Secret: "test-only"}}
	settings := dto.ChannelSettings{TaskPluginKey: "send-provider"}
	ch.SetSetting(settings)
	require.NotNil(t, middleware.SetupContextForSelectedChannel(c, ch, "chat"))
	settings.PluginRoutes = map[string]bool{"/v1/chat/completions": true}
	ch.SetSetting(settings)
	require.Nil(t, middleware.SetupContextForSelectedChannel(c, ch, "chat"))
	info.RelayMode = relayconstant.RelayModeChatCompletions
	info.RequestURLPath = c.Request.URL.Path
	info.InitChannelMeta(c)
	require.Equal(t, constant.APITypeAdvancedCustom, info.ApiType)
	adaptor := GetAdaptor(info.ApiType)
	require.NotNil(t, adaptor)
	adaptor.Init(info)
	body, apiErr := prepareJSONRequest(c, info, []byte(`{"model":"chat"}`))
	require.Nil(t, apiErr)
	response, err := adaptor.DoRequest(c, info, bytes.NewReader(body))
	require.NoError(t, err)
	resp := response.(*http.Response)
	defer resp.Body.Close()
	assert.Equal(t, 200, resp.StatusCode)
	assert.Empty(t, info.ChannelSetting.PluginConfig)
}

func TestRequestPluginScopeIntersection(t *testing.T) {
	c, info := pluginFixture(t, `export const meta={apiVersion:1,key:"scope-test",name:"按范围处理",version:"1.0.0",author:{name:"测试"},scope:{models:["chat"],channelTypes:[1,61]}};
	export function ingress(ctx,req){return {action:"reject",code:"scope_hit"}}`, `[{"id":"scoped","name":"模型规则","plugin":"scope-test","enabled":true,"plugin_scope":{"models":["chat"],"channel_types":[1,61]}}]`)
	_, err := jsplugin.ParseInstances(`[{"id":"scoped","name":"模型规则","plugin":"scope-test","enabled":true,"plugin_scope":{"models":["chat"],"channelTypes":[1,61]}}]`, true)
	require.Error(t, err)
	require.NoError(t, jsplugin.LoadInstances(`[{"id":"scoped","name":"模型规则","plugin":"scope-test","enabled":true,"plugin_scope":{"models":["re:^ch"],"channel_types":[1,14]}}]`))
	require.Nil(t, requestplugin.Begin(c, info.RelayFormat))
	for _, channelType := range []int{14, 61} {
		info.ChannelType = channelType
		_, apiErr := prepareJSONRequest(c, info, []byte(`{"model":"chat"}`))
		require.Nil(t, apiErr)
	}
	info.ChannelType = 1
	_, apiErr := prepareJSONRequest(c, info, []byte(`{"model":"chat"}`))
	require.NotNil(t, apiErr)
	assert.Equal(t, 400, apiErr.StatusCode)
	assert.True(t, types.IsSkipRetryError(apiErr))
}
