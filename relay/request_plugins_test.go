package relay

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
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

const responsePluginMeta = `export const meta={apiVersion:1,key:"response-provider",name:"响应转换",author:{name:"测试"},version:"1.0.0",
 channelConfig:{type:"object",properties:{lang:{type:"string",title:"语言",default:"zh"}}},
 relay:[{incoming_path:"/v1/chat/completions",upstream_path:"/vendor",models:["chat"],converter:"plugin"},{incoming_path:"/v1/chat/completions",upstream_path:"/native"}]};`

func providerResponseFixture(t *testing.T, source string, stream bool, handler http.HandlerFunc) (*gin.Context, *relaycommon.RelayInfo, *httptest.ResponseRecorder) {
	t.Helper()
	c, info := pluginFixture(t, source, "[]")
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = c.Request
	plugin, _ := c.Get(jsplugin.ContextKeyProvider)
	ctx.Set(jsplugin.ContextKeyProvider, plugin)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	info.ChannelBaseUrl = server.URL
	info.RelayMode = relayconstant.RelayModeChatCompletions
	info.RequestURLPath = c.Request.URL.Path
	info.IsStream = stream
	return ctx, info, recorder
}

func TestProviderPluginConvertsResponse(t *testing.T) {
	const hooks = `export function convertResponse(ctx,r) {
		if(ctx.path!=="/v1/chat/completions"||ctx.state!==null||ctx.config.lang!=="zh"||ctx.apiKey||ctx.token||r.headers["Authorization"]||r.headers["Set-Cookie"]||r.headers["X-Custom-Token"]||!r.headers["Content-Type"]) throw Error("private")
		if (r.status===429) return {error:{status:503,message:r.body}}
		if (r.status===403) return {body:{choices:[]}}
		if (r.status===201) return {body:{choices:[{message:{content:JSON.parse(r.body).text},finish_reason:"stop"}],usage:{prompt_tokens:5,completion_tokens:2,total_tokens:7}},contentType:"application/json"}
		if (r.body.startsWith('{"candidates"')) {
			const n=JSON.parse(r.body).usageMetadata.promptTokenCount
			return {body:{choices:[{message:{content:"你好"},finish_reason:"stop"}],usage:{prompt_tokens:n,completion_tokens:2,total_tokens:n+2}}}
		}
		if (r.body==="billing") return {body:{usage:{billing_usage:{estimated:true}}}}
		if (r.body.startsWith("{")) {
			const src=JSON.parse(r.body)
			if(src.drop)delete src.usage
			if(src.change)src.usage.completion_tokens=0
			return {body:src}
		}
		if (r.body==="bad") return {body:"{}",next:{}}
		if (r.body==="invalid") return {error:{status:200,message:"private"}}
		if (r.body==="binary") return {body:"{}",contentType:"text/html"}
		throw Error("private")
	}
	export function convertStreamEvent(){ throw Error("流式请求的失败响应应由普通转换处理") }`
	for _, tc := range []struct {
		name, body    string
		status, want  int
		stream, local bool
	}{
		{"转换成功", `{"text":"你好"}`, 201, 200, false, false},
		{"跨协议映射用量", `{"candidates":[],"usageMetadata":{"promptTokenCount":5}}`, 200, 200, false, false},
		{"沿用原生用量", `{"choices":[{"message":{"content":"你好"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`, 200, 200, false, false},
		{"阻止删除原生用量", `{"choices":[],"drop":true,"usage":{"prompt_tokens":5}}`, 200, 500, false, true},
		{"阻止改写原生用量", `{"choices":[],"change":true,"usage":{"completion_tokens":2}}`, 200, 500, false, true},
		{"禁止写入计费快照", "billing", 200, 500, false, true},
		{"流式上游报错", "private", 429, 503, true, false},
		{"不能吞掉失败", "private", 403, 403, false, false},
		{"异常保留上游状态", "private", 502, 502, false, false},
		{"脚本抛错", "private", 200, 500, false, true},
		{"未知字段", "bad", 200, 500, false, true},
		{"非法错误状态", "invalid", 200, 500, false, true},
		{"非法内容类型", "binary", 200, 500, false, true},
		{"未选中转换", "native", 200, 200, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, info, out := providerResponseFixture(t, responsePluginMeta+hooks, tc.stream, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				for _, k := range []string{"Authorization", "Set-Cookie", "X-Custom-Token"} {
					w.Header().Set(k, "private")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			if tc.body == "native" {
				info.OriginModelName = "native"
			}
			a := GetAdaptor(constant.APITypeAdvancedCustom)
			a.Init(info)
			raw, err := a.DoRequest(c, info, strings.NewReader("{}"))
			if tc.local {
				var e *types.NewAPIError
				require.ErrorAs(t, err, &e)
				assert.True(t, requestplugin.IsLocal(e))
				assert.True(t, types.IsSkipRetryError(e))
				assert.Equal(t, tc.want, e.StatusCode)
				assert.NotContains(t, e.Error(), "private")
				return
			}
			require.NoError(t, err)
			resp := raw.(*http.Response)
			defer resp.Body.Close()
			require.Equal(t, tc.want, resp.StatusCode)
			if tc.body == "native" || tc.want != 200 {
				body, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				if tc.body == "native" {
					assert.Equal(t, tc.body, string(body))
				} else {
					assert.NotContains(t, string(body), "private")
				}
				return
			}
			assert.Empty(t, resp.Header.Get("Set-Cookie"))
			assert.Empty(t, resp.Header.Get("Content-Length"))
			u, apiErr := a.DoResponse(c, resp, info)
			require.Nil(t, apiErr)
			assert.Equal(t, 7, u.(*dto.Usage).TotalTokens)
			assert.Contains(t, out.Body.String(), "你好")
		})
	}
}

func TestProviderPluginConvertsStream(t *testing.T) {
	const hooks = `export function convertResponse(){throw Error("不应调用")}
	export function convertStreamEvent(ctx,item){
		if(ctx.stream!==true || ctx.config.lang!=="zh") throw Error("流模式或配置不符")
		ctx.config.lang="dirty"
		if(item.done) {
			if(ctx.state!==null) throw Error("状态未清空")
			return {events:[{data:{choices:[{delta:{},finish_reason:"stop"}],usage:{prompt_tokens:4,completion_tokens:3,total_tokens:7}}},{data:"[DONE]"}]}
		}
		if(item.event==="start" && item.data==="first\nsecond" && ctx.state===null) return {state:{count:1}}
		if(item.data==="skip" && ctx.state.count===1){ctx.state.count=3;return {}}
		if(item.data==="last" && ctx.state.count===1) return {state:null,events:[
			{event:"delta",data:{choices:[{delta:{content:"甲"}}]}},
			{data:JSON.stringify({choices:[{delta:{content:"乙"}}]},null,2)}
		]}
		throw Error("异常事件")
	}`
	c, info, out := providerResponseFixture(t, responsePluginMeta+hooks, true, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, ": hello\r\n\r\nevent: start\r\ndata: first\r\n: keepalive\r\ndata: second\r\n\r\ndata: skip\n\ndata: last")
	})
	a := GetAdaptor(constant.APITypeAdvancedCustom)
	a.Init(info)
	raw, err := a.DoRequest(c, info, strings.NewReader("{}"))
	require.NoError(t, err)
	u, apiErr := a.DoResponse(c, raw.(*http.Response), info)
	require.Nil(t, apiErr)
	assert.Equal(t, 7, u.(*dto.Usage).TotalTokens)
	assert.True(t, info.StreamOutputDelivered)
	assert.Nil(t, info.PartialStreamUsage)
	text := out.Body.String()
	assert.Contains(t, text, "甲")
	assert.Contains(t, text, "乙")
	assert.Less(t, strings.Index(text, "甲"), strings.Index(text, "乙"))
	assert.Equal(t, 1, strings.Count(text, "[DONE]"))
}

func TestProviderPluginInterruptedStream(t *testing.T) {
	for _, tc := range []struct {
		name, fail string
		local      bool
	}{
		{"脚本异常", `throw Error("private")`, true},
		{"上游异常", `return {error:{status:429,message:"private"}}`, false},
		{"输出原子校验", `return {events:[{data:{choices:[{delta:{content:"private"}}]}},{event:"bad\ndata: x",data:{}}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hooks := `export function convertResponse(){}
			export function convertStreamEvent(ctx,item){
				if(item.data==="first")return {events:[{data:{choices:[{delta:{content:"已交付"}}],usage:{prompt_tokens:3,completion_tokens:1,total_tokens:4}}}]}
				if(item.done)return {events:[{data:"[DONE]"}]}
				` + tc.fail + `
			}`
			c, info, out := providerResponseFixture(t, responsePluginMeta+hooks, true, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				_, _ = io.WriteString(w, "\nfirst\nfail\n")
			})
			a := GetAdaptor(constant.APITypeAdvancedCustom)
			a.Init(info)
			raw, err := a.DoRequest(c, info, strings.NewReader("{}"))
			require.NoError(t, err)
			_, e := a.DoResponse(c, raw.(*http.Response), info)
			require.NotNil(t, e)
			assert.Equal(t, tc.local, requestplugin.IsLocal(e))
			assert.True(t, types.IsSkipRetryError(e))
			assert.NotContains(t, e.Error(), "private")
			assert.Contains(t, out.Body.String(), "已交付")
			assert.NotContains(t, out.Body.String(), "[DONE]")
			assert.NotContains(t, out.Body.String(), "private")
			require.NotNil(t, info.PartialStreamUsage)
			assert.Equal(t, 4, info.PartialStreamUsage.TotalTokens)
		})
	}
}

func TestProviderPluginStreamBeforeFirstOutput(t *testing.T) {
	previous := constant.StreamScannerMaxBufferMB
	constant.StreamScannerMaxBufferMB = 1
	t.Cleanup(func() { constant.StreamScannerMaxBufferMB = previous })
	var aws bytes.Buffer
	require.NoError(t, eventstream.NewEncoder().Encode(&aws, eventstream.Message{Headers: eventstream.Headers{{Name: ":event-type", Value: eventstream.StringValue("part")}}, Payload: []byte("hello")}))
	damaged := bytes.Clone(aws.Bytes())
	damaged[len(damaged)-1] ^= 1
	for _, tc := range []struct {
		name, kind, body, hook string
		stream                 bool
		status                 int
	}{
		{"过滤后显式报错", "text/event-stream", "data: filter\n\ndata: error\n\n", `if(item.data==="filter")return {};return {error:{message:"private",status:429}}`, true, 429},
		{"禁止嵌套用量来源", "application/x-ndjson", "test", `return {events:[{data:{response:{usage:{Usage_Source:"custom"}}}}]}`, true, 500},
		{"禁止过滤原生用量", "application/x-ndjson", `{"choices":[],"usage":{"prompt_tokens":5}}`, `return {}`, true, 500},
		{"禁止同批改写用量", "application/x-ndjson", `{"choices":[],"usage":{"prompt_tokens":2}}`, `return {events:[{data:item.data},{data:{usage:{prompt_tokens:0}}}]}`, true, 500},
		{"输入超限", "application/x-ndjson", strings.Repeat("a", 1<<20+1), `return {events:[{data:{}}]}`, true, 502},
		{"状态超限", "application/x-ndjson", "test", `return {state:"a".repeat(1048576)}`, true, 500},
		{"输出超限", "application/x-ndjson", "test", `return {events:[{data:{a:"a".repeat(1048576)}}]}`, true, 500},
		{"循环引用", "application/x-ndjson", "test", `const x={};x.x=x;return {state:x}`, true, 500},
		{"超出事件数", "application/x-ndjson", "test", `return {events:Array(1025).fill({data:{}})}`, true, 500},
		{"禁止拼接帧", "application/x-ndjson", "test", `return {events:[{data:"{}\ndata: [DONE]"}]}`, true, 500},
		{"过滤空流", "text/event-stream", ": keep\n\n", `return {}`, true, 502},
		{"聚合后遗漏用量", "text/event-stream", "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3}}\n\n", `if(item.done)return {body:{text:"ab"}};return {}`, false, 500},
		{"聚合为普通响应", "text/event-stream", "data: a\n\ndata: b\n\n", `if(ctx.stream!==false)throw Error("非流式客户端");if(item.done)return {body:{text:ctx.state}};return {state:(ctx.state||"")+item.data}`, false, 200},
		{"事件流校验", "application/vnd.amazon.eventstream", aws.String(), `if(item.event==="part"&&item.data==="hello")return {body:{text:"ab"}};throw Error("private")`, false, 200},
		{"损坏事件流", "application/vnd.amazon.eventstream", string(damaged), `return {body:{text:"ab"}}`, false, 502},
		{"截断事件流", "application/vnd.amazon.eventstream", aws.String()[:12], `return {body:{text:"ab"}}`, false, 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hooks := `export function convertResponse(){};export function convertStreamEvent(ctx,item){` + tc.hook + `}`
			c, info, out := providerResponseFixture(t, responsePluginMeta+hooks, tc.stream, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.kind)
				_, _ = io.WriteString(w, tc.body)
			})
			a := GetAdaptor(constant.APITypeAdvancedCustom)
			a.Init(info)
			raw, err := a.DoRequest(c, info, strings.NewReader("{}"))
			assert.Empty(t, out.Body.String())
			if err != nil {
				var apiErr *types.NewAPIError
				require.ErrorAs(t, err, &apiErr)
				assert.Equal(t, tc.status, apiErr.StatusCode)
				assert.Equal(t, tc.status == 500, requestplugin.IsLocal(apiErr))
				assert.NotContains(t, err.Error(), "private")
				return
			}
			resp := raw.(*http.Response)
			defer resp.Body.Close()
			assert.Equal(t, tc.status, resp.StatusCode)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.NotContains(t, string(body), "private")
			if tc.status == 200 {
				assert.JSONEq(t, `{"text":"ab"}`, string(body))
			}
		})
	}
}

func TestProviderPluginChainedResponse(t *testing.T) {
	source := strings.Replace(responsePluginMeta, `converter:"plugin"`, `converter:"openai_chat_completions_to_anthropic_messages+plugin"`, 1)
	c, info, _ := providerResponseFixture(t, source+`
	export function convertResponse(ctx,r){
		if (ctx.path!=="/v1/chat/completions") throw Error("请求入口错误")
		return {body:{id:"msg_up",type:"message",role:"assistant",content:[{type:"text",text:JSON.parse(r.body).answer}],stop_reason:"end_turn",usage:{input_tokens:4,output_tokens:2}}}
	}
	export function convertStreamEvent(){}`, false, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/vendor", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"answer":"转换成功"}`)
	})
	a := GetAdaptor(constant.APITypeAdvancedCustom)
	a.Init(info)
	request, err := a.ConvertOpenAIRequest(c, info, &dto.GeneralOpenAIRequest{
		Model: "chat", Messages: []dto.Message{{Role: "user", Content: "你好"}},
	})
	require.NoError(t, err)
	require.IsType(t, &dto.ClaudeRequest{}, request)
	data, err := common.Marshal(request)
	require.NoError(t, err)
	raw, err := a.DoRequest(c, info, bytes.NewReader(data))
	require.NoError(t, err)
	usage, apiErr := a.DoResponse(c, raw.(*http.Response), info)
	require.Nil(t, apiErr)
	assert.Equal(t, 6, usage.(*dto.Usage).TotalTokens)
	assert.Equal(t, types.RelayFormat(types.RelayFormatClaude), info.FinalRequestRelayFormat)
}

func TestProviderPluginNativeStreamUsage(t *testing.T) {
	const hook = `export function convertResponse(){}
	export function convertStreamEvent(ctx,item){
		if(item.done)return {}
		const data=JSON.parse(item.data)
		delete data.vendor
		return {events:[{data}]}
	}`
	for _, tc := range []struct {
		format types.RelayFormat
		route  string
		lines  string
	}{
		{types.RelayFormatClaude, "/v1/messages",
			`{"type":"message_start","message":{"id":"msg","model":"chat","usage":{"input_tokens":5,"output_tokens":0}}}
{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"你好"},"vendor":1}
{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}
{"type":"message_stop"}`},
		{types.RelayFormatOpenAIResponses, "/v1/responses",
			`{"type":"response.output_text.delta","delta":"你好","vendor":1}
{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}}`},
		{types.RelayFormatGemini, "/v1beta/models/{model}:generateContent",
			`{"candidates":[{"content":{"role":"model","parts":[{"text":"你好"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":2,"totalTokenCount":7},"vendor":1}`},
	} {
		t.Run(string(tc.format), func(t *testing.T) {
			source := strings.Replace(responsePluginMeta, "/v1/chat/completions", tc.route, 1)
			c, info, out := providerResponseFixture(t, source+hook, true, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				_, _ = io.WriteString(w, tc.lines)
			})
			path := strings.Replace(tc.route, "{model}:generateContent", "chat:streamGenerateContent", 1)
			c.Request.URL.Path = path
			info.RelayMode = relayconstant.Path2RelayMode(path)
			info.RelayFormat = tc.format
			info.RequestURLPath = path
			a := GetAdaptor(constant.APITypeAdvancedCustom)
			a.Init(info)
			raw, err := a.DoRequest(c, info, strings.NewReader("{}"))
			require.NoError(t, err)
			usage, apiErr := a.DoResponse(c, raw.(*http.Response), info)
			require.Nil(t, apiErr)
			require.IsType(t, &dto.Usage{}, usage)
			assert.Equal(t, 7, usage.(*dto.Usage).TotalTokens)
			assert.Contains(t, out.Body.String(), "你好")
			assert.NotContains(t, out.Body.String(), "vendor")
		})
	}
}
