# 渠道能力矩阵

> 文档状态：代码事实基线
> 事实基线日期：2027-01-01
> 主要代码来源：`constant/channel.go`、`constant/api_type.go`、`common/api_type.go`、`relay/relay_adaptor.go`、`relay/common/relay_info.go`、`relay/channel/*/adaptor.go`、`router/relay-router.go`、`router/task-plugin-protocol-router.go`
> 关联详细文档：[`README.md`](./README.md)、[`relay-routing-and-conversion.md`](./relay-routing-and-conversion.md)、[`implementation-deviations.md`](./implementation-deviations.md)、[`../key-routing-strategy.md`](../key-routing-strategy.md)

## 1. 阅读规则

本矩阵覆盖 `constant.ChannelTypeNames` 当前登记的全部渠道类型（包括 `Unknown`，不包括仅用于计数的 `ChannelTypeDummy`）。表中的“API 映射”来自 `common.ChannelType2APIType`，“Adaptor”来自 `relay.GetAdaptor`；“任务映射”来自 `taskPluginKeys`。没有专门 API 映射的渠道，代码通常返回 OpenAI API 类型并把 `success` 设为 `false`，但 Task Plugin 类型明确返回无映射，不能误当成 OpenAI。

“支持”只表示存在当前代码入口或具体转换方法；它不表示供应商全部模型或所有参数都可用。某个 Adaptor 方法显式返回 `not implemented` 时，仅记录该方法能力，不扩大为整个渠道不可用。

经过统一密钥选择的请求遵循同一套[密钥调度规则](../key-routing-strategy.md)。
普通密钥和 New API、Sub2API 子密钥在优先级为 `0` 时忽略渠道优先级，跨渠道同档加权选择。
优先级为 `1..99` 时仍按渠道优先级和密钥优先级排序。该规则只对满足模型和分组等条件的候选生效。

## 2. 矩阵

| 类型 | 渠道名称 | API 类型 / Adaptor | Relay Format 或端点 | 流式选项 | 模型获取 | 异步任务/插件 | 明确限制或核查状态 |
| ---: | --- | --- | --- | --- | --- | --- | --- |
| 0 | Unknown | 回退 OpenAI / `openai.Adaptor` | 未作为正常渠道入口 | 否 | 待核查 | 否 | 仅常量占位，不能视为可用渠道 |
| 1 | OpenAI | OpenAI / `openai.Adaptor` | OpenAI Chat、Image、Audio、Embedding、Realtime、Responses compact 等 | 是 | Adaptor/模型管理 | `sora` 任务映射 | Responses 创建主要由插件协议提供；具体方法以 Adaptor 为准 |
| 2 | Midjourney | 回退 OpenAI / 通用 Adaptor；任务平台由专用路由处理 | `/mj/*` Midjourney 专用入口 | 否 | 任务/渠道模型 | `mj` 历史任务平台 | 非普通 OpenAI Chat 能力，不能由回退映射推断 |
| 3 | Azure | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 是 | Adaptor/配置 | 否 | 无独立 API 映射，Azure 特殊配置需单独核查 |
| 4 | Ollama | Ollama / `ollama.Adaptor` | OpenAI 兼容 Chat 等 | 是 | Adaptor | 否 | 非 Ollama 所有原生接口均已覆盖 |
| 5 | MidjourneyPlus | 回退 OpenAI / `openai.Adaptor` | 依赖渠道配置，具体任务入口待核查 | 否 | 待核查 | 待核查 | 仅类型注册不足以证明完整能力 |
| 6 | OpenAIMax | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 专用渠道差异待核查 |
| 7 | OhMyGPT | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 专用渠道差异待核查 |
| 8 | Custom | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容自定义入口 | 否 | Adaptor/配置 | 否 | 具体上游契约由管理员配置，不能从类型推出 |
| 9 | AILS | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 待核查 |
| 10 | AIProxy | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 待核查 |
| 11 | PaLM | PaLM / `palm.Adaptor` | PaLM/Gemini 旧入口 | 否 | Adaptor | 否 | `ConvertGeminiRequest`、Audio、Image、Embedding、Responses 显式未实现 |
| 12 | API2GPT | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 待核查 |
| 13 | AIGC2D | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 待核查 |
| 14 | Anthropic | Anthropic / `claude.Adaptor` | Claude Messages | 是 | Adaptor | 否 | Audio、Image、Embedding 显式未实现；Responses 需核对具体转换 |
| 15 | Baidu | Baidu / `baidu.Adaptor` | OpenAI/百度转换入口 | 否 | Adaptor | 否 | Gemini、Audio、Image、Responses 等方法存在未实现 |
| 16 | Zhipu | Zhipu / `zhipu.Adaptor` | OpenAI/智谱转换入口 | 否 | Adaptor | 否 | 具体 Format 覆盖需按方法核查 |
| 17 | Ali | Ali / `ali.Adaptor` | OpenAI/Claude/图像等具体 Adaptor 入口 | 是 | Adaptor | `alibaba` 任务映射 | Gemini、Audio 等单个方法未实现；任务插件实际绑定类型为 17 |
| 18 | Xunfei | Xunfei / `xunfei.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor | 否 | Gemini、Audio、Image、Embedding、Responses 显式未实现 |
| 19 | 360 | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 待核查 |
| 20 | OpenRouter | OpenRouter / `openai.Adaptor` | OpenAI 兼容 Chat | 否 | Adaptor | 否 | API 类型专用映射但复用 OpenAI Adaptor |
| 21 | AIProxyLibrary | AIProxyLibrary / 无 `GetAdaptor` 分支 | 仅类型/API 映射存在 | 否 | 待核查 | 否 | API 类型已注册但当前 Adaptor 工厂无对应分支，属于待核查/缺口 |
| 22 | FastGPT | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 待核查 |
| 23 | Tencent | Tencent / `tencent.DispatchAdaptor` | 腾讯模型转换入口 | 是 | Adaptor | 否 | 由 DispatchAdaptor 再按模型/请求分发 |
| 24 | Gemini | Gemini / `gemini.Adaptor` | Gemini 原生和兼容入口 | 是 | Adaptor | `google` 任务映射 | 具体原生动作需按 Adaptor 方法核查 |
| 25 | Moonshot | Moonshot / `moonshot.Adaptor` | Claude/Chat 兼容转换 | 是 | Adaptor | 否 | Responses 显式未实现；注释说明使用 Claude API |
| 26 | ZhipuV4 | ZhipuV4 / `zhipu_4v.Adaptor` | 智谱 V4 入口 | 是 | Adaptor | 否 | 具体模型能力需按 Adaptor 核查 |
| 27 | Perplexity | Perplexity / `perplexity.Adaptor` | OpenAI/Claude 转换入口 | 否 | Adaptor | 否 | Gemini、Audio、Image、Embedding 等单个方法未实现 |
| 31 | LingYiWanWu | 回退 OpenAI / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor/配置 | 否 | 待核查 |
| 33 | AWS | AWS / `aws.Adaptor` | Bedrock/AWS 适配入口 | 是 | Adaptor | 否 | 具体区域、模型和流式行为需按 Adaptor 核查 |
| 34 | Cohere | Cohere / `cohere.Adaptor` | Cohere/Chat/Rerank 入口 | 否 | Adaptor | 否 | Gemini、Audio、Image、Responses、Embedding 等单个方法未实现 |
| 35 | MiniMax | MiniMax / `minimax.Adaptor` | Chat/Audio/任务关联入口 | 否 | Adaptor | `hailuo` 任务映射 | Gemini/部分其他 Format 需按方法核查 |
| 36 | SunoAPI | 回退 OpenAI / `openai.Adaptor`；任务由插件 key | 任务路由而非普通 Chat | 否 | 任务插件 | `sunoapi` | 普通 API 映射不足以证明 Suno 任务完整 |
| 37 | Dify | Dify / `dify.Adaptor` | OpenAI/Dify Chat | 否 | Adaptor | 否 | Gemini、Audio、Image、Embedding、Responses 等未实现 |
| 38 | Jina | Jina / `jina.Adaptor` | Embedding/Rerank/Chat 相关 | 否 | Adaptor | 否 | Gemini、Audio、Image、Responses 等未实现 |
| 39 | Cloudflare | Cloudflare / `cloudflare.Adaptor` | OpenAI/Claude 等具体入口 | 是 | Adaptor | 否 | Image 显式未实现，其他 Format 需按方法核查 |
| 40 | SiliconFlow | SiliconFlow / `siliconflow.Adaptor` | Chat、Image、Embedding 等 | 否 | Adaptor | 否 | Responses 显式未实现 |
| 41 | VertexAI | VertexAI / `vertex.Adaptor` | Gemini/Claude/Vertex 入口 | 否 | Adaptor | `vertex-ai` 任务映射 | Audio、Embedding、Responses 显式未实现 |
| 42 | Mistral | Mistral / `mistral.Adaptor` | OpenAI/Claude 兼容入口 | 否 | Adaptor | 否 | Gemini、Audio、Image、Embedding、Responses 未实现 |
| 43 | DeepSeek | DeepSeek / `deepseek.Adaptor` | OpenAI 兼容 Chat | 是 | Adaptor | 否 | 具体 Format 需按 Adaptor 核查 |
| 44 | MokaAI | MokaAI / `mokaai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor | 否 | 具体 Format 需按 Adaptor 核查 |
| 45 | VolcEngine | VolcEngine / `volcengine.Adaptor` | 豆包/火山入口 | 是 | Adaptor | `doubao` 任务映射 | 任务映射与普通 API 类型是两条能力路径 |
| 46 | BaiduV2 | BaiduV2 / `baidu_v2.Adaptor` | 百度 V2 入口 | 是 | Adaptor | 否 | 具体 Format 需按 Adaptor 核查 |
| 47 | Xinference | Xinference / `openai.Adaptor` | OpenAI 兼容入口 | 否 | Adaptor | 否 | API 类型复用 OpenAI Adaptor |
| 48 | xAI | xAI / `xai.Adaptor` | OpenAI 兼容入口 | 是 | Adaptor | 否 | 具体模型和 Responses 支持需按方法核查 |
| 49 | Coze | Coze / `coze.Adaptor` | OpenAI 兼容 Chat | 否 | Adaptor | 否 | Image、Responses、Rerank 等单个方法未实现 |
| 50 | Kling | 回退 OpenAI / 任务插件映射 | 视频任务入口 | 否 | 任务插件/平台 | `kling` | 插件 `channelTypes` 声明类型 50；不应根据 OpenAI 回退映射判断同步 Chat |
| 51 | Jimeng | Jimeng / `jimeng.Adaptor` | 图像/任务相关入口 | 否 | Adaptor | `jimeng` 任务映射 | 插件 `channelTypes` 声明类型 51；Chat、Claude、Rerank、Embedding、Audio、Responses 等方法有未实现 |
| 52 | Vidu | 回退 OpenAI / 任务插件映射 | 视频任务入口 | 否 | 任务插件/平台 | `vidu` | 任务能力由插件和渠道绑定决定 |
| 53 | Submodel | Submodel / `submodel.Adaptor` | OpenAI/Claude/Gemini 等转换 | 是 | Adaptor | 否 | 具体上游模型能力需按配置和方法核查 |
| 54 | DoubaoVideo | 回退 OpenAI / 任务插件映射 | 视频任务入口 | 否 | 任务插件/平台 | `doubao` | 与 VolcEngine 共用任务插件 key，不等于相同普通 API |
| 55 | Sora | 回退 OpenAI / 任务插件映射 | OpenAI Video/Responses 插件协议 | 否 | 任务插件 | `sora` | 普通 API 回退仅为兼容路径，任务协议决定实际能力 |
| 56 | Replicate | Replicate / `replicate.Adaptor` | Image/异步预测相关 | 否 | Adaptor | 待核查 | OpenAI、Rerank、Embedding、Audio、Responses、Claude、Gemini 显式未实现；异步预测端到端任务绑定待核查 |
| 57 | ChatGPT Subscription (Codex) | Codex / `codex.Adaptor` | Codex Responses/兼容入口 | 是 | Adaptor | 无 `taskPluginKeys` 直接映射 | 凭据刷新、模型限制和专用 Header 依赖 Codex 逻辑；`sora` 插件声明的 channel type 是 55 和 1，不是 57 |
| 58 | Advanced Custom | AdvancedCustom / `advancedcustom.Adaptor` | OpenAI、Claude、Gemini、Responses、Image 等 | 是 | Adaptor/缓存推断 | 否 | 路由设置和端点推断依赖配置缓存 |
| 59 | Sub2API | Sub2API / `sub2api.Adaptor` | OpenAI 兼容/Responses 等 | 是 | Adaptor | 否 | 平台站点同步和子密钥能力需结合专项文档 |
| 60 | New API | NewAPI / `newapi.Adaptor` | OpenAI、Claude、Gemini、Image、Embedding 等 | 否 | Adaptor | 否 | 平台站点同步和子密钥能力需结合专项文档 |
| 61 | Task Plugin | 任务按插件键，普通转发命中 `relay` 后动态选择 `advancedcustom.Adaptor` | 任务协议及原生路由，普通端点按渠道启用路径和模型 | 普通转发开启流式用量选项，任务按协议 | 静态模型或显式模型列表 | 有任务入口时支持 | 不默认回退 OpenAI。纯请求实例不提供渠道 |

### 2.1 平台站点能力补充（2026-09-26）

| 平台 | 认证与刷新 | 资源来源 | 端点与模型能力 | 失败回退 |
| --- | --- | --- | --- | --- |
| New API 平台站点 | 账号密码、自动配置；Access Token、Admin Key、Cookie 仅作为历史渠道兼容能力读取和同步，新版不提供手动录入；支持 `/api/user/login/2fa`、`/api/user/login/verify`；传统刷新与 Dashboard Auth Bundle 均需按结构校验；邮箱输入仅在明确 401 凭据错误后兼容 email/混合主体 | 管理面读取 `/api/status`、当前用户、分组/倍率、价格、Token 分页和完整 Key；Token 资源最多 1000 页；Admin 资源按权限读取 | Relay `/v1/models` 按单个完整 Key 确认；`supported_endpoint`/pricing 只进入端点诊断，账号级模型不能复制给所有 Key | 2FA、安全验证、Bundle 不完整、Admin 资源拒绝、部分分页或单 Key 模型失败只影响对应资源状态，保留最近成功快照 |
| Sub2API 平台站点 | 账号密码、自动配置；Access Token、Admin Key、Cookie 仅作为历史渠道兼容能力读取和同步，新版不提供手动录入；支持 `/api/v1/auth/login/2fa`；邮箱/用户名主体受限兼容；Refresh Token 必须完整轮换 | 管理面按 auth/me、Profile、Groups、Group Rates、Dashboard Usage、Usage Stats、Keys 读取；普通/Admin Key 资源均最多 1000 页；Admin Key 额外读取 accounts/data；参考平台还有 `/api/v1/user/platform-quotas`，当前适配器未调用 | Relay `/v1/models` 或兼容 `/models` 按单个完整 Key 确认；页面 `api_base_url` 分离管理和 Relay 地址；当前无独立账号级模型实现 | Refresh 轮换不确定、step-up、权限不足、WAF、分页失败或单 Key 模型失败不当作密钥不存在，保留最近成功快照 |

这里的“模型获取”列只描述当前实际进入路由的能力来源：New API 的账号模型、价格或
Admin channel 模型用于诊断和展示，不能替代单 Key 能力；Sub2API 当前
`fetchSub2APIModels` 直接返回 `nil`，主要依赖每条完整 Key 请求 Relay `/v1/models`
或 `/models` 探测。参考平台的 Sub2API `/api/v1/user/platform-quotas` 目前不在
NexusTok 适配器请求清单中，因此平台窗口额度仍属于未完整覆盖能力。

### 2.2 2026-10-01 Sub2API 登录服务条款能力

**变更前**

- Sub2API 账号密码能力只登记 `/api/v1/auth/login` 和 `/api/v1/auth/login/2fa`，
  没有公开条款设置读取、revision 可选字段和专用失败状态；
- 条款拒绝可能沿凭据错误或安全验证路径处理，主体候选回退和最近成功快照边界不够明确；
- New API 与 Sub2API 的条款字段隔离没有在能力矩阵中记录。

**变更后**

- Sub2API 密码登录默认不读取公开设置，首请求严格按参考 DTO 发送邮箱/密码或用户名/
  密码。只有初次登录响应明确包含条款要求 marker 时，才读取
  `GET /api/v1/settings/public`；
- `login_agreement_enabled=true` 且 `login_agreement_revision` 非空时，使用相同登录
  路由和相同主体携带 `agreed_revision` 重试一次。设置失败、404、网络错误、响应格式
  异常、条款关闭或 revision 缺失时直接返回条款错误，不扩展主体或路由组合；
- 2FA 阶段重新读取公开设置，并将当时最新 revision 发送到
  `/api/v1/auth/login/2fa`。条款 marker 独立归类为 `login_agreement_required`，
  优先于凭据错误和安全验证错误，不触发主体回退；
- 后台同步写入 `sync_status=failed`、`auth_status=login_agreement_required`、
  脱敏原因和递增失败次数，保留最近成功余额、模型、密钥和能力快照。前端状态复用
  资源面板危险状态样式；
- 本能力只属于 Sub2API。New API 不读取 `/api/v1/settings/public`，不发送
  `agreed_revision` 或 `not_in_cn_confirmed`；NexusTok 不接受客户端条款版本、不持久化
  “已同意”记录，也不会猜测参考源未确认的额外字段。

### 2.3 2026-10-03 Sub2API Relay 地址与登录回退能力

**变更前**

- 页面重定向后的 HTML 可能仍按原始管理地址解析相对 `api_base_url`，独立 Relay
  域名可能被丢弃；
- 登录请求可能带有混合主体或无条件条款字段，严格 DTO 部署会返回
  `400 INVALID_REQUEST`，路由回退和主体回退边界不够明确。

**变更后**

- 页面请求使用最终响应 URL；相对 `api_base_url` 按最终页面地址解析。页面明确声明的
  Relay 只有在与最终页面来源或原始管理地址同协议、同主机、同有效端口，或与原始
  管理地址满足严格直接 `api.` 父子域关系时才接受，并继续执行 SSRF、端口和重定向
  安全校验；
- 管理地址继续负责登录、用户、分组、用量和 Key；Relay 只负责单 Key
  `/v1/models`/`/models` 探测和最终转发。`hhw1231.com -> hengwenapi.com` 属于允许的
  “最终页面明确声明”场景，未经页面声明的第三方地址仍拒绝；
- 对 `hhw1231.com -> hengwenapi.com`，本轮管理请求使用最终可信页面来源，持久化管理
  地址仍保持原始地址；Relay 探测清空 Cookie Jar，只发送当前 Key 的 Bearer 和
  `x-api-key`，不复制管理 Cookie、Origin、Referer、`X-Requested-With` 或
  `X-Auth-Session`。分组/账号模型目录不能替代单 Key 能力确认，未确认模型的 Key
  不进入路由；
- 邮箱首请求只包含 `email/password`；`/api/v1/auth/login` 只在 404/405 时回退
  `/auth/login`，只有 401 凭据错误才允许邮箱到用户名的一次回退。400
  `INVALID_REQUEST`、403、429、WAF、安全验证、权限、网络和 5xx 不触发额外尝试；
- 资源、分页或单 Key 模型失败继续使用最近成功快照，不把认证成功后的资源错误
  写成凭据失效或错误执行 Key 缺失判定。

### 2.4 2026-10-04 浏览器 Capture Helper 兼容能力

**变更前**：自动配置在页面尚未登录时可能立即结束，NewAPI 只有 Cookie 和
`localStorage.uid` 的旧版页面缺少稳定的 `New-Api-User` 兼容，Sub2API 旧版
Session Restore 所需的 IndexedDB 客户端 ID 也可能无法读取。

**变更后**：Capture Helper `1.7.0` 在 `DOMContentLoaded` 后启动，并以固定间隔和手动
按钮等待登录态形成。NewAPI 候选依次检查 Dashboard Refresh、Access Token、Admin Key
和 Cookie；Cookie 验证使用数字 `New-Api-User`，用户 ID 来源包括 `localStorage.uid`、
用户状态对象、页面状态和 JWT，同源脚本 API 路径发现只用于兼容部署前缀。Sub2API
继续支持 localStorage、hash、页面状态、Refresh 和 Session Restore，并从
`sub2api-auth-coordination/values/sub2api_auth_client_id` 读取客户端 ID，发送
`X-Sub2API-Auth-Client`，恢复 Token 后必须通过 `/api/v1/auth/me`。

候选必须通过当前用户或 Admin 权限验证才可完成采集；暂时未登录保持 `pending`，不向
完成接口提交失败。浏览器 Capture 登录态不执行后台注销，诊断只保留脱敏阶段、路径、
存在性、版本和错误类别。Helper 合并可见与 `GM_cookie` 的同站 Cookie，并只提交扁平
身份字段；管理地址路径从 handoff 保持。Cloudflare/Turnstile、WAF、验证码和 Passkey 仍属于上游
浏览器人工验证能力，不在矩阵中宣称由 NexusTok 自动绕过。

无扩展时，`capture_bridge_url` 返回与 UserScript 相同的采集核心。桥接脚本优先读取
当前页面 handoff；登录重定向丢失查询参数时，通过 `window.opener.postMessage` 向活动
管理页请求一次性 handoff。跨源 `javascript:` 导航被浏览器安全策略拒绝时，管理页复制
不含敏感值的短启动片段；片段在上游页面上下文请求桥接脚本后再执行。该降级不会绕过
上游 Turnstile/WAF，也不会放宽 Origin、窗口、Capture ID 或版本校验。

### 2.5 2026-10-05 旧版浏览器采集路径兼容能力

**变更前**：能力矩阵已记录 Capture Helper 的候选顺序和 IndexedDB Client ID，但
Dashboard Refresh、Refresh Token、Session Restore 与反向代理子路径的同源路由发现没有
覆盖到全部分支。

**变更后**：

- NewAPI 的 Dashboard Refresh 同时尝试固定 `/api/user/auth/refresh`、同源 JavaScript
  发现路径和部署前缀候选；请求保留页面 Origin、Cookie 和可用数字 `New-Api-User`，
  Bundle 必须包含成功标志、Bearer、当前 Session、用户身份、Access Token 和有效期；
- Sub2API 的 Refresh Token 支持 `/api/v1/auth/refresh`、`/api/auth/refresh`、
  `/auth/refresh` 及同源发现路径；Session Restore 继续携带
  `X-Sub2API-Auth-Client`，恢复后通过三条兼容 `auth/me` 路径验证；
- handoff、`api_base_url`、页面配置、当前页面和存储状态中的 `/api`/`/api/v1` 后缀
  会被剥离，只保留反向代理部署前缀，避免重复拼接 API 根；
- 这只是浏览器登录态采集能力的兼容扩展，不恢复旧版账号池、Preview 或
  ChannelAccount 同步体系，不改变 Relay Adaptor、单 Key 模型能力、最近成功快照或
  后台密码同步 Cleanup。站点关联仍限制为同 Host 或严格 `api.` 对等 Host。

### 2.6 2026-10-05 Sub2API `custom_endpoints` Relay 能力

**变更前**：Sub2API 能力矩阵默认把 `api_base_url` 作为管理和模型地址；对
`api_base_url` 为空、页面公开 `custom_endpoints` 指向独立 Relay 的定制部署，没有
区分管理认证地址、Relay 模型地址和服务端信任复核。

**变更后**：

| 能力 | 当前实现 |
| --- | --- |
| 页面发现 | Helper 与服务端读取 `custom_endpoints`、`customEndpoints`，支持最终页面解析的相对地址；`api_base_url` 优先，首个合法自定义端点回退 |
| 管理认证 | Sub2API 管理地址继续访问 `/api/v1/auth/me`、分组、用量、Key 和兼容路径；管理地址仍受同 Host 或严格 `api.` 关系限制 |
| Relay 模型 | 页面声明的 Relay 用于每条完整 Key 的 `/v1/models` 或 `/models`；请求隔离管理 Cookie、Bearer、Origin、Referer、`X-Requested-With` 和 `X-Auth-Session` |
| 安全复核 | 外部 Relay 必须通过 URL/SSRF 检查、匿名页面重读和规范化完全匹配；客户端单独回传、同注册域名或未声明地址均拒绝 |
| 真实验收 | 指定站点管理地址与 `api-image.shour.bond` Relay 已拆分；渠道启用，7 条 Key 中 7 条 `ModelsSynced=true`，资源部分失败继续使用最近成功快照 |

该能力不改变“单 Key 模型能力确认后才进入路由”的规则，也不恢复旧版账号池、Preview、
`ChannelAccount` 同步链路；浏览器采集态不参与后台密码同步 Cleanup。

## 3. 维护解释

- “流式选项”只对应 `streamSupportedChannels`，不表示所有流式 Endpoint 或所有上游事件都可用。
- “模型获取”记录的是代码入口的存在；动态渠道、插件和管理员覆盖模型可能仍受认证、配置、渠道状态和模型限制影响。
- “异步任务/插件”记录 `taskPluginKeys` 或 Task Plugin 路由映射，不表示该渠道的普通同步 Adaptor 具备任务能力。
- 对表中的“未实现”应优先查看具体 `relay/channel/*/adaptor.go` 方法和对应测试；新增能力时关闭具体偏差，不要删除整个渠道的记录。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-26 | 公共密钥调度规则 | 零优先级密钥继承渠道优先级 | 有效优先级统一为 0，供应商能力和端点不变 | 普通密钥及平台子密钥 | `effectiveRoutingKeyPriority`、`TestRoutingKeyPriority` |
| 2026-12-24 | 平台站点恢复测试 | 自动测试忽略子密钥之间的模型差异 | New API 和 Sub2API 复用子密钥模型快照、允许列表和分组能力，缺少匹配模型时跳过。未新增上游协议或端点 | 平台密钥恢复 | `RoutingKeyRecoveryCandidate.TestModels`、`GetRoutingKeyForRecoveryTest` |
| 2026-09-25 | 初次建立 | 仓库中没有统一功能原理基线 | 覆盖 `ChannelTypeNames` 当前全部渠道类型，并区分 API 映射、Adaptor、可路由能力和任务插件 | `constant/channel.go`、`common/api_type.go`、`relay/relay_adaptor.go`、`relay/channel/`、路由 | 渠道常量、API 映射、Adaptor 工厂、任务映射和流式列表静态核对 |
| 2026-09-26 | 平台站点资源能力补充 | NewAPI/Sub2API 仅以渠道类型和适配器入口描述，未区分登录、刷新、资源和失败回退 | 以参考源真实路由登记 2FA、Bundle/轮换、身份/额度/分组/端点/密钥/模型资源及快照回退 | 平台站点管理与路由前置资源同步 | 参考项目路由、DTO、权限和失败语义静态核对 |
| 2026-09-27 | NewAPI 类平台认证与资源能力校准 | Dashboard Refresh Cookie、Session ID 和管理/Relay 地址边界未列入矩阵；资源权限失败可能被误判为凭据失败 | 列明真实 Refresh 请求契约、CookieJar 轮换优先级、现代 Bundle 拒绝降级、资源级状态和最近成功快照保留规则 | NewAPI 派生平台管理面、子密钥路由模型能力和同步诊断 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go`、本机参考源 |
| 2026-09-27 | 平台站点渠道代理接入 | 管理面请求、密码登录和 2FA 未使用渠道代理，客户端合并可能改变会话安全策略 | 按渠道配置复用代理 Transport，保留 CookieJar、超时和重定向策略，并在矩阵中区分代理配置错误、认证错误、网络错误、安全验证和资源权限失败 | NewAPI/Sub2API 管理面、渠道同步和 Auth Flow | `service/upstream_site.go`、`service/platform_site_auth_flow.go`、`service/upstream_site_test.go` |
| 2026-09-29 | 校准平台站点管理面、Relay 面和模型边界 | 矩阵只按渠道类型描述平台能力，Sub2API 平台窗口额度、账号级模型和单 Key 模型来源边界不够明确 | 明确管理接口与 Relay 接口分层；Sub2API `/api/v1/user/platform-quotas` 为参考平台存在但当前未调用；New API 账号级模型不得复制给所有 Key；当前主要以单 Key Relay 模型探测作为路由能力依据；权限/分页失败保留快照 | New API/Sub2API 资源同步、模型能力、Admin 资源和失败回退 | `service/upstream_site_adapters.go`、`controller/upstream_channel.go`、`model/platform_site_resources.go`、本机参考源和[`平台站点资源获取比较`](../platform-site-resource-acquisition-comparison.md) |
| 2026-09-30 | 旧版资源同步迁移与脱敏 fixture 验收 | Key 资源分页、登录主体兼容、Sub2API 资源顺序和完整 Key 读取优先级与旧版不完全一致；脱敏路由和地址验收未集中记录 | New API Token、Sub2API 普通 Key/Admin Key 分页恢复独立 1000 页；主体兼容、列表完整 Key 优先、详情补齐、单 Key 模型探测、RoutingKey 关系修复、模型映射和 Relay 地址规范化与旧版对齐 | 平台站点管理面、路由前置资源、Key 能力、请求地址和容量验证 | `service/upstream_site_adapters.go`、`service/upstream_site_test.go`、`model/upstream_channel_test.go`、脱敏 HTTP fixture 和 SQLite；未使用真实账号或站点 |
| 2026-10-01 | Sub2API 登录服务条款兼容能力 | 矩阵只登记 Sub2API 的一般密码/2FA 入口，未记录公开条款设置、可选 revision、错误分类和 New API 隔离 | 增加 `GET /api/v1/settings/public` 的条件读取、`agreed_revision` 发送和 2FA 最新 revision；设置故障回退旧协议，条款拒绝独立分类并保留快照；不发送 `not_in_cn_confirmed`，New API 不读取或发送同名字段 | Sub2API 认证、Auth Flow、同步状态、资源面板和平台能力边界 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/platform_site_auth_flow.go`、`service/upstream_site_test.go`；Sub2API 参考源 DTO/路由；SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 矩阵 |
| 2026-10-02 | 平台站点密码会话清理与自动配置能力 | 密码同步复用历史登录态的边界、NewAPI/Sub2API 精确注销路径、浏览器采集所有权和表单隐藏旧凭据入口未在矩阵中统一登记 | 密码同步每次重新登录；NewAPI 登出后精确删除 SID，Sub2API 仅 Refresh Token 登出；资源失败保留快照；自动配置完成验证后加密保存并一次性消费，平台从渠道类型派生 | 平台站点认证、资源同步、Capture Helper、渠道表单和跨节点缓存 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/platform_site_capture.go`、`web/src/features/channels/components/drawers/platform-site-fields.tsx`、本机参考源和定向测试 |
| 2026-10-03 | 认证流程保存兼容与 NewAPI 加密登录 | 完成认证流程后残留用户名可能被当作手动凭据；NewAPI 加密登录密钥、RSA-OAEP/v2 信封和明文回退边界未在矩阵中登记 | 有流程 ID 时只提交流程材料，后端兼容用户名残留并使用流程真实身份；NewAPI 按新版协议读取密钥并仅在 404/405 回退明文；Sub2API 保持邮箱优先和本轮 Refresh Token 精确登出 | 平台站点创建/编辑、账号密码认证、错误回退和会话清理 | `web/src/features/channels/lib/channel-form.ts`、`controller/upstream_channel.go`、`service/newapi_password_encryption.go`、`service/upstream_site_adapters.go`、定向测试和本机 New API/Sub2API/all-api-hub 参考源 |
| 2026-10-05 | 旧版浏览器自动采集路径迁移 | Capture 刷新/恢复分支仍部分固定 API 路径，反向代理子路径和同源脚本路由发现没有覆盖所有浏览器采集分支 | NewAPI Dashboard Refresh、Sub2API Refresh/Session Restore 与 `auth/me` 统一使用 `expandedAPIPaths`，合并固定候选、页面配置、当前页面和同源资源发现；不改变加密凭据、一次性 claim、严格 Host 关系、最近成功快照或后台 Cleanup | Capture Helper、Capture Bridge、NewAPI/Sub2API 浏览器登录态和反向代理部署 | `service/platform_site_capture.go`、`service/upstream_site_test.go`、旧版 `service/upstreamaccount/capture.go`、本机参考源 |
| 2026-10-03 | Sub2API Relay 发现与严格登录请求 | 重定向页面的相对 Relay 地址和独立 Relay 域名无法稳定进入 Key 模型探测；无条件条款/混合主体字段可能导致 `400 INVALID_REQUEST`；管理态可能被带到 Relay | 使用最终 HTML URL 解析相对地址，接受最终页面或原始管理地址明确声明的同协议/主机/有效端口 Relay，以及严格 `api.` 父子域；可信最终页面来源作为本轮管理请求根地址但不覆盖持久化地址；Relay 请求隔离管理 Header/Cookie Jar；邮箱首请求严格 `email/password`，400 不回退，只有 404/405 回退路由、401 凭据错误回退主体；未确认单 Key 模型不进入路由，资源失败保留快照 | Sub2API 管理/Relay 地址、认证、Key 能力和路由可用性 | `service/upstream_site_adapters.go`、`service/upstream_site_test.go`、Sub2API `auth_handler.go`、all-api-hub 真实站点辅助实现和脱敏 fixture |

### 3.2 2026-09-26 实现校准

**变更前**：矩阵只表达 New API/Sub2API 的 Relay Adaptor 能力，无法区分平台站点管理面
认证、资源接口、端点发现和资源失败回退。

**变更后**：平台站点能力以管理面和 Relay 面分开记录。New API 管理面覆盖 status、
self、groups、user models、pricing、Token 分页/Key 详情以及可选 Admin channel
接口；Sub2API 管理面覆盖 auth/me、profile、usage、groups、keys 以及可选 Admin
accounts/data。两者均以实际密钥访问 `/v1/models` 确认子密钥模型能力，New API
`supported_endpoint` 只进入端点能力诊断。

认证矩阵现在区分 New API 传统刷新与 Dashboard Auth Bundle、受限登录主体兼容、Sub2API Refresh Token
轮换和不确定结果；资源矩阵区分身份、余额/用量、分组倍率、端点、密钥和模型资源。
管理员资源被拒绝、安全验证未完成或分页部分失败时使用最近成功快照，不将权限错误标记为
密钥缺失。该矩阵描述当前代码事实，不代表上游 Passkey/WebAuthn、安全证明、Turnstile
或站点风控已由 NexusTok 自动实现。

### 3.3 2026-09-26 渠道 2、4、5 诊断与回退校准

**变更前**：平台站点适配器对 HTML/WAF、HTTP 200 业务失败、网络超时和凭据失败的
可观测类别不完整，兼容请求可能在非 404/405 错误后继续发送；站点同步失败的管理员
状态容易混淆为普通响应格式错误。

**变更后**：New API 使用 `/api/user/login` 的 `username/password`，Sub2API 使用
`/api/v1/auth/login` 的 `email/password`。适配器按 authentication、
interactive_verification、waf_blocked、route_missing 和 transport 分类上游结果，
仅在 404/405 时尝试兼容路径。渠道同步失败保留最近成功密钥、模型、额度、倍率、权重
和能力，并以 `credentials_invalid`、`secure_verification_required`、失败计数和脱敏
响应诊断向管理员展示；渠道 4 网络不可达时保持快照可路由并等待后续重试。

浏览器 Capture/Auth Flow 只承接人工验证，不绕过上游 Turnstile、验证码、Passkey 或
WAF；当前容器缺少浏览器时不把该环境错误显示为响应格式错误。

### 3.4 2026-09-27 NewAPI 类平台管理面契约校准

**变更前**：能力矩阵只登记了 NewAPI 管理资源和一般刷新方式，没有明确
Dashboard Refresh 的 Cookie、Session ID、Bearer Token 组合，也没有明确管理地址与
Relay 地址的边界。资源接口返回 401/403 或分页失败时，容易与站点账号认证失败混淆。

**变更后**：NewAPI 及派生平台的 `BaseURL` 只表示管理 API 根地址并保留路径前缀；
`/api/user/auth/refresh` 使用 `new_api_refresh` Cookie、`X-Auth-Session` 和当前
Bearer Token，CookieJar 的同名轮换值优先持久化。现代 Bundle 结构不完整时不再降级为
旧 Token 协议。身份、余额/用量、分组、价格、Token、明文 Key、模型和 Admin 渠道资源
独立记录状态；权限不足、安全验证或部分分页失败只影响对应资源并使用最近成功快照，
只有明确 404/405 才执行兼容路径回退。该能力矩阵仍不宣称自动完成上游 Passkey、
Security Proof、Turnstile 或 WAF。

### 3.5 2026-09-27 平台站点渠道代理与认证客户端

**变更前**：NewAPI/Sub2API 平台站点管理请求按 `BaseURL` 使用直连客户端，渠道
`setting.proxy` 没有覆盖认证、Refresh、资源和 Auth Flow；注入通用客户端还可能覆盖
平台会话的 CookieJar、30 秒超时和管理站点重定向校验。

**变更后**：后台同步、账号密码登录、2FA 和资源请求按 `channel_id` 读取渠道的
`proxy`、HTTP 协议和连接分片配置，并只替换平台会话底层 Transport。平台会话自己的
CookieJar、显式 Cookie 合并、30 秒超时和允许内网管理地址的重定向校验继续生效。空代理
仍使用平台站点直连客户端，渠道 4 的局域网代理由配置提供，不写入代码。代理配置错误、
网络失败、认证失败、安全验证、权限不足和资源失败分别记录，不能互相降级。

兼容地址规则保持不变：`BaseURL` 是管理 API 根地址并保留路径前缀，Relay 地址不参与
管理路由猜测；只有 HTTP 404/405 才允许继续兼容路径。认证成功但资源失败时保留最近成功
密钥、模型、倍率、权重和能力快照。

### 3.6 2026-09-27 NewAPI 旧版协议与能力边界校准

**变更前**：NewAPI 平台站点矩阵只描述资源类型和一般回退，未明确旧版一基 Token
分页、`/api/status` 的尽力读取、`/api/ratio_config` 的可选状态以及批量 Key 的
部分结果语义；账号级模型与子密钥真实模型能力的边界也不够明确。

**变更后**：

- NewAPI 用户态同步使用旧版主契约：`/api/status` 尽力读取并在失败时使用默认换算，
  `/api/user/login?turnstile=` 只发送 `username/password`，随后读取 `self`、主分组、
  `ratio_config`、Token 分页和 Key；
- Token 主请求为 `/api/token/?p=1&page_size=100`，后续页按一基页码递增，不再以
  `p=0&size=100` 作为主路径；`/api/token`、`/api/tokens`、分组和单条 Key 的兼容
  路径只在 404/405 回退；
- 批量 Key 缺少部分 ID 时仅补偿缺失项，掩码 Key 不能进入路由；Token 自带的
  `model_limits`/`models` 优先作为单个 Key 能力，账号级模型目录只作为诊断和展示；
- 认证成功但可选资源失败时，资源矩阵分别记录 identity、usage、groups、endpoints、
  keys、models 和 admin 状态，保留最近成功快照。没有历史成功快照时，父渠道成功
  要求至少一个完整 Key 和已确认模型能力；已有 `last_sync_at` 的 Sub2API 渠道如果
  管理面和 Key 列表成功、但所有单 Key `/v1/models` 因 `INSUFFICIENT_BALANCE`、
  `GROUP_DISABLED` 等资源条件失败，则父渠道仍可成功更新管理资源，`keys` 为
  `partial`、`models` 为 `stale`，继续使用旧 Key 能力和路由候选；模型广场或分组
  模型目录不能替代单 Key 能力。其它没有历史快照的情况保持 failed，但不删除身份、
  余额和旧快照；
- Dashboard Refresh 仍要求 `new_api_refresh`、`X-Auth-Session` 和旧 Bearer Token，
  渠道代理只从 `setting.proxy` 读取，管理 `BaseURL` 与 Relay 地址继续分离。当前
  前端资源模型不变。

### 3.7 2026-10-02 平台站点密码会话与 Capture 所有权

**变更前**：能力矩阵没有明确后台密码同步是否复用已保存 Token、Cookie、Refresh
Token 和 Session ID，也没有记录资源读取之后的注销路径；自动配置和历史登录态的
清理范围容易与用户浏览器会话混淆。

**变更后**：密码模式每轮只使用账号密码，NewAPI 以 `POST /api/user/auth/logout`
和精确 `DELETE /api/user/sessions/{sid}` 清理本轮会话，Sub2API 以只含本轮
Refresh Token 的 `POST /api/v1/auth/logout` 清理；两者均不撤销其他设备会话。浏览器
Capture 属于用户已有会话，不进入后台 Cleanup。自动配置候选在提交前验证当前用户或
Admin 权限，诊断脱敏，Capture 记录用 Redis/内存 claim 防止并发重复消费；无数据库
字段变更。

### 3.8 2026-10-03 认证流程与密码协议能力

**变更前**：平台能力矩阵只描述了账号密码认证和会话清理，没有标出认证流程保存请求
与旧客户端残留用户名的兼容边界，也没有区分 NewAPI 新版加密登录和旧版明文协议的
降级条件。

**变更后**：

- 认证流程完成后，前端仅提交平台、管理地址、认证方式、一次性流程 ID 和金额配置；
  后端允许仅有用户名残留的旧请求继续解析流程，但拒绝任何密码、Token、Cookie、
  Session ID、Admin Key 或其它真实登录材料；
- Sub2API 账号密码请求首选严格的 `email/password`，只有明确凭据错误或 HTTP 401
  才最多一次尝试 `username/password`；首路由只有 404/405 才回退
  `/auth/login`，400 `INVALID_REQUEST`、条款、安全验证、WAF、限流、权限和网络错误
  不触发主体或路由重试。资源完成后只以本轮 Refresh Token 调用
  `/api/v1/auth/logout`；
- NewAPI 先读取 `/api/user/login/encryption-key`。加密开启时使用 RSA-OAEP-SHA256，
  长密码使用 AES-GCM v2 信封；只有 404/405 的缺路由才发送旧版明文字段，403、5xx、
  网络错误和无效加密配置不降级；
- 上述协议不改变历史 Access Token、Admin Key、Cookie 和浏览器采集渠道的读取兼容性，
  这些登录态不属于密码同步创建的临时会话，也不执行后台注销。

### 3.9 2026-10-05 Sub2API Access Token 优先与资源同步能力

**变更前**：能力矩阵未明确浏览器采集同时包含 Access Token、Refresh Token 时的优先级；
旧 Refresh Token 失效可能导致有效 Access Token 被提前判定为无效，资源能力无法刷新。

**变更后**：

- Sub2API 自动配置优先验证 Access Token；只有 `auth/me` 明确 HTTP 401 且存在
  Refresh Token 才调用刷新，只有 Refresh Token 时直接刷新，轮换后重新验证当前用户；
- 管理接口继续使用管理地址和已验证登录态，页面公开声明的 Relay 仅用于完整 Key 的
  `/v1/models` 能力确认。Relay 请求不带管理 Cookie、Bearer、Origin、Referer、
  `X-Requested-With` 或 `X-Auth-Session`；
- 真实站点复核已确认 Capture Session、身份、管理地址、Relay 地址和至少一条本轮
  `ModelsSynced=true` 的 Key 能力均可用；其余部分失败保持 `partial/stale` 最近成功
  快照，不把未确认模型加入路由；
- 当前实现仍保留 Capture Session、加密 `PlatformSiteCredential`、一次性 claim、
  Helper/Bridge 来源校验，不恢复旧版账号池、Preview 或 `ChannelAccount` 同步，浏览器
  采集登录态不参与后台密码 Cleanup。

### 3.10 2026-10-05 Sub2API 标量过期时间与 Session Restore 能力

**变更前**：能力矩阵只记录了 Sub2API 的 Token、Refresh 和 IndexedDB 恢复来源，
没有记录 `token_expires_at` 的数字标量兼容，也没有限定恢复请求必须具备 Client ID
和真实同源路由。

**变更后**：Capture Helper 可读取对象或标量形式的 `token_expires_at`，并归一化毫秒
时间；Sub2API 只有在存在 `sub2api_auth_client_id` 且同源脚本发现
`session/restore` 时才执行 Browser Restore。真实站点没有 Client ID 时直接沿
`auth_token + auth_user + auth/me` 主路径完成，缺少恢复材料只标记
`not_attempted`，不影响管理资源、Relay 模型探测或最近成功快照。

### 3.11 2026-10-05 Sub2API Cookie Client ID 与配置包裹能力

**变更前**：能力矩阵只登记 localStorage/sessionStorage 和 IndexedDB 的恢复材料；
`custom_endpoints` 被 JSON.parse 或有限配置包裹时的发现边界未单独登记。

**变更后**：Sub2API Helper 按 localStorage、精确 `sub2api_auth_client_id` Cookie、
IndexedDB 顺序读取恢复 Client ID，仍要求同源 `session/restore` 路由；页面配置只递归
明确命名的包裹字段，服务端用 `common.Unmarshal` 解析转义 JSON。该能力不扩展
`@connect`、不传播管理会话、不改变管理/Relay 双地址、已验证 Key 模型能力和快照
保留规则。

### 3.12 2026-10-05 Sub2API CSP nonce 页面桥接能力

**变更前**：能力矩阵只记录桥接脚本的 `postMessage` 来源校验，没有记录动态 CSP
nonce 导致内联桥接脚本不执行的失败路径。

**变更后**：无扩展桥接片段从当前页面脚本读取 nonce；没有 nonce 时等待
`DOMContentLoaded`、`MutationObserver` 和有限重试，取得 nonce 后只执行一次带 nonce
的 `bridge.js`。超时以受校验的失败消息反馈，不能通过无 nonce、`unsafe-inline`、
`eval`、Blob Script 或通配符 `@connect` 绕过 CSP。该能力只影响 Capture 传输，不改变
Sub2API `auth_token`/`auth/me` 验证、管理地址
`https://tk.shour.bond`、页面声明 Relay `https://api-image.shour.bond`、管理/Relay
请求头隔离、完整 Key 模型确认、最近成功快照或浏览器 Cleanup；旧版账号池和完整
同步链路仍未恢复。

## 2026-12-26 公开目录与渠道能力边界

**变更前** 公开模型资料与价格预设用于手动同步。

**变更后** 增加两个默认关闭的主节点任务，分别读取 llm-metadata 模型及厂商目录和 models.dev 价格。两者仅维护本站资料与定价。公开目录命中不能证明渠道支持模型、端点或流式调用。所有渠道的 Adaptor、Relay Format、请求协议及逐密钥模型探测方式保持原状。

## 2026-12-26 模型广场与管理看板的分组范围

**变更前** 共享模型只检查是否存在可用分组，广场性能汇总与管理看板共用全站数据。公开分组接口访问用户表。

**变更后** GET `/api/pricing` 和 `/api/perf-metrics`（含 `/summary`）先禁止缓存，再按原导航权限取得登录分组，逐项筛选分组，保留价格中的 `all`。匿名 `/api/user/groups` 跳过用户查询。全站汇总单独使用 GET `/api/data/perf-metrics/summary?hours=24`，经 `DisableCache`、`AdminAuth` 后查询，管理看板使用独立缓存键。该接口不新增 Relay 能力。

## 2026-12-26 异步任务满进度与终态

**变更前** 进度先到 100% 会使任务脱离轮询和超时扫描。

**变更后** 宿主的任务存在性检查、轮询和超时查询统一按状态索引区间排除 SUCCESS 和 FAILURE。100% 的非终态任务仍需取得终态，超时条件仍为提交时间严格早于截止时间。插件接口、租约、CAS 与结算规则不变。

## 2026-12-26 渠道标签与缓存重建

**变更前** 批量改标签后从事务外回读，能力表可能保留旧标签。缓存预建和填充分组处理空格的方式不同，读取失败还可能发布空路由。

**变更后** 同事务回读并重建能力。新增、重建能力及内存路由统一去掉空白与重复分组。内存分组按已启用渠道建表，不再为分组读取全量能力表。加载渠道或有效平台列表返回错误时保留上一版缓存。平台可用性和密钥模型过滤、零优先级同档及权重保持原规则。

## 2026-12-26 按次音频与实时语音价格

**变更前** 音频和实时语音结算读取了单价，但构造计算参数时漏传，可能把已预扣的费用全部退回。

**变更后** 两条结算路径均将 ModelPrice 传给原有受限精度计算。非零用量下按单价乘每货币单位额度及分组倍率结算。原有零用量和阶梯表达式分支保持不变。

## 2026-12-26 Gemini 分块、引用与流式路由

**变更前** 相邻文本被插入换行，独立换行可能丢失，引用偏移和结构化文本受到影响。部分中间块带结束原因，Chat 转 Gemini 漏传缓存读取量，高级自定义原生流未转换地址。

**变更后** 连续文本按原文拼接并同步计算引用区间。中间块不报告结束，终止原因只发一次。保留输入内的缓存读取计数。高级自定义原生 Gemini 流使用 streamGenerateContent 和 alt=sse，保留原查询参数并关闭额外心跳。

## 2026-12-26 保留 Claude 推理用量并修正流式帧边界

**变更前** Claude 的思考令牌未映射到 OpenAI 推理明细，流事件多一个换行。

**变更后** 按 output_tokens 限制 thinking_tokens 后传入 reasoning_tokens，累计明细显式为零时覆盖，缺失时保留。总输出仍只计一次。Claude 数据帧使用统一的双换行分隔。

## 2026-12-26 修复 Responses 推理正文重复与结构化输出层级

**变更前** 只有推理内容时也可能写入 Chat 正文。Chat 与 Responses 的结构化格式往返时可能多一层 type 或打乱属性顺序。

**变更后** 正文提取排除推理，估算仍保留推理文本。统一解包 json_schema，外层显式值优先，原始 schema 和 strict=false 均保留。

## 2026-12-26 校准 DeepSeek 角色与端点及 GPT 和 Gemini 的模型参数

**变更前** DeepSeek 的端点清单缺少 Responses 和 Messages，Chat 直接透传 developer。GPT 新型号未按模型区分采样条件，Gemini 4 和 Helium 缺少思考等级映射。

**变更后** DeepSeek 声明 Chat、Responses 和 Messages，Chat 将 developer 改为 system。GPT-6 Sol、Luna 默认或 none 可采样，6.1 Terra 仅显式 none 可采样，6.1 Sol、6.2 Astra 与 Sol、6.3 Astra 禁用采样，渠道测试与转发统一使用 max_completion_tokens。Gemini 4 的 minimal 映为 low，Neon、Hydrogen 与 Helium 最高为 xhigh，Argon 最高为 high，Helium 保留 minimal。未修改渠道优先级、密钥限制和价格。

## 2026-12-26 修正 Veo 视频数量参数并统一 Vidu 结果和产物地址

**变更前** Google Veo 写入 numberOfVideos，可能与 metadata 中的数量冲突。Vidu 的结果和下载仅识别原视频地址。

**变更后** 内置 Google Veo 删除旧数量参数并固定 sampleCount 为 1。内置 Vidu 的结果和下载优先选取非空 watermarked_url，缺失或空白时回退到 url。两个内置插件版本均为 1.0.3，不覆盖自定义插件。

## 2026-12-26 恢复火山方舟渠道的上游模型获取及检查选项

**变更前** 后端已支持火山方舟获取模型，前端可获取类型缺少 45，管理页缺失对应入口和同步配置。

**变更后** 类型 45 开放原有模型获取、检查与同步选项。新建使用 ChannelSensitiveWrite 保护的 POST /api/channel/fetch_models，已保存渠道使用 ChannelOperate 保护的 GET /api/channel/fetch_models/:id，可按原规则选 key_id。常规方舟查询 /api/v3/models，特殊地址沿用 ChannelSpecialBases 的映射，不自动启用同步。

## 2026-12-26 统一游乐场与中继 API 的渠道匹配路径

**变更前** 游乐场在构建中继信息时才转换 /pg 前缀。候选过滤和高级自定义路由仍使用原路径，因而可能选不到支持 Chat 的渠道。

**变更后** 渠道过滤、重试和高级自定义路由均把 /pg/ 前缀映为 /v1/，仅在路径起始位置生效。游乐场权限、日志原始地址、分组与密钥优先级保持不变。

## 2026-12-26 按 OpenAI 有效流式输出记录首响时间

**变更前** Chat 和 Completions 将首个数据帧作为首响，角色、空内容或纯用量也会提前停止计时，无首响时日志可能写入负数。

**变更后** OpenAI Chat、Completions 和以 Chat 承载的 Responses 在首个有效输出时才记首响，包括空格正文、推理、工具、拒答等。原始帧仍正常处理，无首响时文本日志省略 frt，性能统计不记录首字延迟，密钥健康采样沿用请求耗时回退。未改变其他协议的首响规则及结算行为。

## 2026-12-26 统一 Chat 转 Claude 流式终帧处理并消除重复起始事件

**变更前** 正常帧和缓存终帧分别转换，只有前者计数，可能漏发或重复发送 message_start。

**变更后** 两条路径共用解码、计数与转换。已结束的流不再追加事件。已验证单帧、分离停止帧、工具及尾部用量、起始角色和畸形前导帧。未替换多跳状态机和结算策略。

## 2026-12-26 修复豆包视频草稿依赖与单图首帧丢失

**变更前** 豆包视频的 OpenAI 视频入口未声明草稿依赖，单图字段只影响任务类型，提交请求缺少首帧。

**变更后** 内置豆包插件 1.0.3 的 openai_video 在 JSON 与 multipart 两种入口均通过 originTaskIds 声明草稿，复用宿主校验与上游 ID 回填，未解析时拒绝提交。没有显式媒体或草稿时才将 input_reference 或 image 用作 first_frame。两种输入的 duration 均按 seconds 校验后传递。没有改插件协议及用户自定义副本。

## 2026-12-26 校准 Claude Opus 和 Sonnet 5.6 的自适应思考强度

**变更前** Claude 5.6 沿用通用 5 系配置，未指定强度时使用 high，关闭思考时传 disabled。

**变更后** Opus 和 Sonnet 5.6 未指定强度时采用 medium，关闭思考请求回退为 adaptive 与 low。保留显式支持的强度与既有采样限制。本站没有 block_binding 字段，未引入该扩展或新增价格。

## 2026-12-26 修复任务插件从 JSON 构造表单及上游请求边界

**变更前** 插件输出 multipart 时总是解析客户端表单，导致纯 JSON 输入失败。生成的边界写回了客户端请求，发往上游的请求头可能与正文不匹配。

**变更后** 仅文件引用需要解析原表单。纯文本字段可从 JSON 输入构造，允许重名和空值。使用本次编码器生成的 Content-Type 向上游提交，覆盖插件提供的旧边界，保留客户端原始请求头。

## 2026-12-26 流式响应中断与重试边界

**变更前** 控制器没有在重试前统一检查下游是否已经写入。Claude 和 Bedrock 的错误可能重试生成、追加 HTTP 错误正文或退回已输出内容的预扣。

**变更后** 普通 Relay 在写出响应后或客户端断开后不再重试。首帧前的上游错误按原有状态码、渠道约束和亲和策略重试。Claude 与 Bedrock 的 Claude 流共用结束检查。SSE 事件成功写入并刷新才算送达，只有起始帧且未报告实际用量、也未执行计费工具时中断退预扣，已有正文、思考或工具输出时按可得用量结算，缺失时估算已写出文本。中断不追加成功结束帧，已开启的流发送一次目标协议的通用错误，断开时停止写入。客户端取消或写失败不记密钥失败样本。上游中断计失败，部分输出只写一条消费记录，公开 stream_status.partial_output，管理员另见 admin_info.stream_interrupted，不重复写成本和成功样本。保留零优先级跨渠道同档、原权重及自动恢复策略。

## 2026-12-26 OpenAI 流式终止与部分交付

**变更前** Chat 和 Responses 的错误事件可能被透传、吞掉或补成正常结束，缓冲流缺少终态也可能返回成功。部分写入后失败缺少一致的计费依据。

**变更后** Chat 原生及转 Responses 检查错误帧、完成原因和 [DONE]，Responses 原生、转 Chat 及缓冲路径识别顶层错误、失败与取消状态，保留 response.incomplete 的长度限制语义。无终态或写出失败走统一异常处理。已写入后禁止换渠道，仅协议起始帧不触发部分结算。已交付内容优先沿用上游有效用量，缺失时以成功写出的文本等估算。缓冲未交付不计部分消费。入口、渠道优先级、密钥权重和管理员权限不变。

## 2026-12-26 实时语音累计预留和断开结算

**变更前** /v1/realtime 的两个读协程同时修改计数器，每轮先独立扣款，连接结束再按总量结算。分段失败或断开可能重复累计。

**变更后** 读协程只传递帧，单一处理循环按轮选择上游 response.done 用量或已转发消息的本地估算。每轮使用本连接的计价参数和阶梯规则，按累计目标补足预扣，仅对增加部分检查钱包、订阅和令牌，实时语音追加不沿用普通请求的信任旁路和钱包透支规则。按次价格不逐轮收费。连接结束一次结算全部实际用量与预扣的差额，包含已发生的输入和未完尾段。预留不足停止下一轮，已发生的消费仍按原结算规则处理。发生错误后不换渠道，已有使用量的会话只记一条中断消费日志；提交结果不明禁止扣退重放。没有新增端点或改变密钥优先级。

## 2026-12-26 Gemini 错误帧与空流

**变更前** 原生 Gemini 的解码器会忽略顶层 error。聊天转换可能继续发送结束帧，Responses 转换在失败时可能返回成功。

**变更后** Gemini 原生、转 Chat、经 Chat 转 Claude 及转 Responses 共用错误判定。空流、错误帧、损坏帧、读写异常交由控制器统一处理。仅用量帧后失败不算部分交付，最终失败已报用量的结算见第八阶段。已发正文、函数调用或内联数据后中断保留可用用量。保留有效 Gemini 帧后以正常 EOF 结束的兼容行为。沿用原重试条件、计价、密钥权重和中断日志字段。

## 2026-12-26 充值入账与渠道能力的边界

**变更前** 在线充值和管理员补单各自换算到账额度。

**变更后** 支付网关共用充值事务和额度快照，属于钱包业务。支付网关不是模型供应商，本次不新增模型渠道、端点或协议能力。

## 2026-12-27 插件产物下载

**变更前** 即使插件授权访问渠道自身，私有渠道结果也可能无法下载。

**变更后** 宿主允许符合[同源条件](./tasks-and-plugins.md#2026-12-27-私有渠道任务媒体下载)的插件下载复用渠道传输设置。验证使用内置 Google 插件与本地模拟服务，未增加供应商、路由或协议。

## 2026-12-27 供应商错误显示范围

**变更前** 上游失败消息可能随 OpenAI、Claude、任务和管理端响应返回连接细节，流式终态与日志处理不一致。

**变更后** 宿主和独立转换模块统一保护可识别的连接诊断。任务业务数据中的媒体字段仍可用于插件展示。涉及 Codex 用量失败、Ollama 进度、Midjourney 和插件任务的改动只调整诊断内容，未增加供应商、模型、端点或认证方式。详见[错误处理](relay-routing-and-conversion.md)与[任务字段](tasks-and-plugins.md)。

## 2026-12-27 模型配置与供应商可用性

**变更前** 普通能力缺失、平台别名无目标和密钥暂不可用均可能在首次分发时返回 503。

**变更后** 当前请求分组内，普通渠道以能力记录为准，平台站点以父渠道模型和可解析到已配置目标的别名为准。无配置返回 404，有配置但路径或密钥不可用返回 503。该判断不证明某个 Endpoint 已获上游支持，也未增加供应商、模型或适配器。详见[路由状态码](relay-routing-and-conversion.md#2026-12-27-首次选渠的模型状态码)。

## 2026-12-27 易支付签名和商户校验

**变更前** 易支付仅有 MD5 结账。

**变更后** 新增可选的 RSA 下单与三处回调商户校验。支付配置只影响钱包和订阅，不改变模型渠道、端点、协议或密钥调度。

## 2026-12-27 Responses 搜索次数与计价

**变更前** 原生 Responses 按输出项累计搜索，流式只看逐项事件，忽略上报次数和动作类型。

**变更后** OpenAI 与 Azure 共用 JSON 和 SSE 终帧的 tool_usage.web_search.num_requests。非负整数按十进制精确读取，零次覆盖逐项计数，小数、负数和字符串回退。OpenAI 回退仅接受已完成的搜索，兼容省略状态或动作。日期版本归入标准或预览键。Azure 有效上报按 bing_web_search 单独计价，默认每千次 14 美元，沿用工具单价和管理员零价覆盖。其他渠道不采信此字段。

## 2026-12-27 Gemini 内联音频用量

**变更前** 部分缺量响应把每个有 MIME 类型的分片算作一张图片，非流式和流式口径也不一致。

**变更后** JSON 和 SSE 优先采用上游输出用量，缺量时先估文本。没有文本令牌才按非空图片每张 1,400 枚，加上可测 16 位 PCM 每秒 25 枚，合并时长后向上取整。覆盖估算时替换旧 AUDIO 明细，保留提示和缓存用量。

## 2026-12-27 按成品图数量结算

**变更前** 本站没有 image_count 表达式变量，Imagen 和即梦按请求量保留费用，无法反映部分交付。

**变更后** Gemini 原生生成、Imagen 与即梦支持成品图数量结算。OpenAI Images 共用数量上限和结算入口。跨协议 Gemini 转换不按原生候选改价。其他图片渠道未接入交付数量的路径仍按原预估。

## 2026-12-27 内联媒体与错误归因

**变更前** 内联媒体仅支持带填充的标准 Base64，缓存只比对前缀与长度，错误可能被当作渠道失败。

**变更后** Gemini 非透传生成及嵌入接收标准或网址安全 Base64。Claude 本地令牌计数启用媒体解析时对非法图片返回 invalid_request_error。此规则不保证上游支持所有图片格式。

## 2026-12-27 自定义工具往返与 Claude 输入约束

**变更前** Chat 与 Responses 间的自定义工具会丢失类型、语法、选择或原始输入，Claude 不接受工具顶层组合约束。

**变更后** OpenAI Chat 和 Responses 的 custom 类型互转。Claude 只对可转换的函数输入合并顶层组合约束，不新增自定义语法工具的原生支持。

## 2026-12-27 流式工具结束与 Responses 缓冲输出恢复

**变更前** 跨协议时混合内容块、并行调用和多段思考可能丢失，Claude 只报用量也可能被当作结束，Responses 终帧缺输出时可能漏掉正文或工具。

**变更后** Chat 转 Messages 按块顺序发送并校验工具参数。Claude 转 Chat 合并多段思考，仅明确停止时补结束原因，未闭合、缺标识或参数损坏的工具不补成功调用。Responses 缓冲按事件索引、标识和终帧合并正文与完整工具，歧义、中断或取消时不恢复工具，自定义工具仅恢复给 Chat。原生 Claude 仍按原协议传递，未新增端点。

## 2026-12-27 插件批量查询、错误字段和 Sobek 资源限制

**变更前** 动态查询缺少任意任务即返回 404。插件无法区分部分上游拒绝原因。执行槽默认 8，排队数和空闲池没有独立上限，宿主无限制读取提交和轮询响应。

**变更后** 动态路由可选 missing=collect，按原顺序保留可见任务及重复项，ctx.missedTaskIds 按首次出现去重，未找到、其他用户和其他平台统一处理，全部未命中时传空任务数组。默认仍为 404。提交路由可选 upstreamError=structured，要求 native.error，当前尝试的 error.upstream 仅含 status、合法 retryAfter 及 400/422 的受限 code。仅影响任务插件路由，未扩展脚本网络权限。

## 2026-12-27 跨协议提示缓存边界与端点限制

**变更前** 协议转换可能丢失缓存位置、提前系统指令，或将预热请求改为生成。兼容地址和原生地址缺少区分。

**变更后** Messages 转 OpenRouter Chat 保留系统和消息文本的 cache_control，转 OpenRouter Responses 只标记输入文本。转原生 OpenAI 仅对映射命中 GPT-5.6 支持变体及已识别的 GPT-6 系列和日期快照生成显式标记。兼容地址不因模型同名而启用。Chat 转 Claude 支持原生 5m/1h 提示和显式边界。Responses 仅向原生 Anthropic 地址转换显式标记。无新增端点。

## 2026-12-27 生成失败与输入计费范围

**变更前** 主要流式路径按部分交付结算，未统一转换前原始用量和未完成状态，渠道无法选择无输出失败免扣费。

**变更后** 第八阶段复用已有路由和 `setting`，按实际转发格式判定是否适用 `no_charge_empty_failure`。下表列出本次覆盖范围，供应商是否回传完整用量仍取决于上游。

| 入口或适配路径 | 处理范围 |
| --- | --- |
| OpenAI Chat、Completions、Responses | 原生 JSON、SSE 及已有 Chat 与 Responses 双向转换、缓冲路径。识别失败和未完成，保留原始计数与工具调用。转换至 Responses 时使用其搜索次数，免于按 Chat 模型名重复计次 |
| Claude Messages、Bedrock 的 Claude 共用流 | 区分起始帧、正文、思考、工具、拒绝和终态，输入量可独立用于最终结算 |
| Gemini 生成与既有协议转换 | 区分安全拦截、输出、工具和原生用量。Responses 转 Gemini 的末帧按累计用量拆分正文与思考 |
| xAI、Cloudflare、Cohere、Dify、Ollama | 在本站已有文本或流式适配路径补充生成结果判定，不据此声明支持其他协议 |
| Gemini 向量 | 单条与批量均按输入计费，原生批量只向 Gemini、NewAPI、Sub2API、AdvancedCustom 类型转发，其他类型本地返回 400 且不重试 |
| 其他向量、重排、审核、独立图片及任务、Realtime | 不应用生成失败减免。本站无单独的 Responses WebSocket 路由 |

具体结算条件见[计费与额度](billing-and-quota.md#2026-12-27-生成失败结算与渠道免扣费)。

## 2026-12-27 图片出站数量检查

**变更前** 图片入口已限制张数，透传与渠道覆盖后的实际 JSON 未统一复核。

**变更后** 在 `ImageHelper` 调用上游前复核数量。保留现有渠道、端点、流式选项和计价来源。

| 入口或格式 | 实际检查范围 |
| --- | --- |
| 图片 JSON 透传 | 从原存储解码，复核顶层 `n`，合法请求保留原始字节 |
| 图片适配器生成的 JSON | 参数覆盖后复核顶层 `n`。OpenAI 缺失按一张，其他协议不推断未映射的专有数量字段 |
| 阿里图片 JSON | 同时检查 `parameters.n` 和顶层 `n`，两者均缺失按一张 |
| 图片编辑 multipart | 在入口拒绝重名或文件型 `n`，单值沿用张数上限。适配器返回的表单缓冲区不按 JSON 解码 |

复核拒绝重复数量、超限或有效张数与入口不一致的出站 JSON。该检查不覆盖异步任务插件的私有协议。验证使用本地模拟上游。

## 2026-12-27 站点运维能力边界

**变更前** 实例管理缺少配置版本视图，系统任务记录没有自动保留策略。

**变更后** 站点新增超级管理员接口 `GET /api/system-info/sync`，沿用 `PUT /api/option/` 保存 `system_task_setting.retention_days`，主节点调度 `system_task_cleanup`。这些能力适用于站点本身，各供应商的 Endpoint、Relay Format、流式能力、模型获取和计费协议均未变化。

## 2026-12-27 提供商插件和请求处理插件

**变更前** 类型 61 仅按任务插件登记，普通请求无可用适配器。

**变更后** 保留渠道编号和原静态映射。普通转发在运行时按 `meta.relay` 和渠道覆盖解析端点、转换和鉴权。`openai-provider` 内置 Chat、Responses、Embeddings 及模型列表。余额须单独声明 `/v1/dashboard/billing/credit_grants`。未命中路由的渠道不参与候选，密钥优先级与权重不变。

`request-effort` 是请求处理示例，不注册端点或任务模型。请求实例可在其他已接入的渠道使用。请求处理实例无法通过声明扩展宿主路由、接管流或输出 Usage。提供商的响应能力见下文。已验证本地 HTTP 发送和模型发现，未逐一联调外部供应商。详见[插件管理及作用范围](./tasks-and-plugins.md#2026-12-27-提供商插件和请求处理插件)。

## 2026-12-27 插件市场与版本管理

**变更前** 市场索引主要展示任务插件，不能按三类入口筛选或批量复核升级。

**变更后** [索引 v1](../plugin-api/v1.md#市场来源和索引)可展示任务、提供商、请求处理及组合声明。这些字段只供检索与复核。实际能力由宿主校验、当前注册的脚本、渠道绑定和实例配置决定。版本切换不会按索引的 `models`、`channelTypes` 或 `protocols` 创建渠道或开放路由，未新增渠道类型、Endpoint 或 Relay Format。

## 2026-12-27 插件响应与流式转换

**变更前** 类型 61 普通提供商的响应能力以宿主支持的原始协议为限。

**变更后** 仅在提供商明确声明转换时执行下表对应函数。实际可用入口仍取决于插件版本、渠道开关、请求路径和模型匹配。详见[声明与输出协议](../plugin-api/v1.md#2026-12-27-插件响应与流式转换)。

| 类型 61 已有入口 | 普通响应 | 流式响应 |
| --- | --- | --- |
| Chat、Completions、Messages、Responses、Gemini 内容生成 | `convertResponse` | `convertStreamEvent`，可组合该入口支持的宿主转换器 |
| Embeddings、Rerank、Responses compact | `convertResponse` | 不支持 |
| 显式 `/v1/models` | `convertResponse` 后检查 `data[].id` | 不支持 |
| 余额、图像、音频、实时 WebSocket、任务协议及其他未列入口 | 不接入本次转换 | 不接入本次转换 |

本轮不增加端点或改变原有供应商的默认行为。已在本地验证 Chat 与 Messages 组合、Messages、Responses 和 Gemini 的流式用量、流式中断和模型发现，未逐一接入外部供应商。

## 2026-12-27 长请求的上游成本关联

**变更前** New API 查询可能按起始时间、本地别名和下一跳 ID 排除目标日志，Sub2API 查询也使用起始时间。

**变更后** 仅调整这两类平台站点管理面的[成本查询与匹配](../upstream-channel-platform-sites.md#2026-12-27-长请求的上游成本关联)，无新增供应商、端点、流式协议或模型能力。

## 2026-12-27 平台站点成本延迟对账

**变更前** NewAPI/Sub2API 的平台日志只在请求结束时做有限次数关联，异步日志迟到或登录会话限流后没有持续补偿。

**变更后** 仍只对显式适配的 NewAPI `/api/log/self`、`/api/log/` 和 Sub2API `/api/v1/usage`、`/api/v1/admin/usage` 路径发起管理面查询。按登录权限分别读取普通用户资源，只有现有 `404/405` 路由缺失语义允许管理员路径回退。New API 家族分页接受官方 `type/p/page_size` 与 all-api-hub 已记录的 DoneHub `log_type/page/size` 组合，响应支持官方 `data.items` 和该变体的 `data[]/total_count`。其他变体和授权仍须单独按参考源码核查，不能因为同类名称自动推断为已支持。精确 ID 延迟查询和后台五分钟成本窗口复用现有适配器，不增加供应商、Relay Endpoint、模型能力或计费方式。详见[平台站点成本诊断与补偿](../upstream-channel-platform-sites.md#2026-12-27-上游成本延迟对账与会话节流)。

## 2026-12-27 使用日志上游成本权限

**变更前** 站点成本向全部日志的管理员展示。

**变更后** 站点成本只对 root 的全部和个人范围开放。此项只控制本站日志的展示和字段返回，不新增上游端点或改变平台权限。

## 2026-12-27 上游实付成本的渠道换算

**变更前** NewAPI、Sub2API 实扣直接按额度单位入账。

**变更后** NewAPI 消费 `quota` 和 Sub2API `actual_cost` 在归一到额度后均按平台站点转换倍率折算。已验证的携带成本沿用额度单位。未新增平台、端点或鉴权方式，其他协议中的通用 `usage.cost` 不作为实付依据。

## 2027-01-01 模型仓库上游别名

**变更前** 渠道映射使用统一目标，模型仓库无法逐把密钥复用不同原名。

**变更后** 新增[仓库别名规则](../upstream-model-alias-design.md)，无新增供应商、Relay Format 或上游协议。以下是已检查的入口和限制。

| 范围 | 改名与核对结果 |
| --- | --- |
| New API、Sub2API | 使用现有适配器。本地 HTTP 上游验证 Chat 非流式与流式收发、用量及换渠道重试。未验证真实供应商账号 |
| OpenAI 兼容入口 | JSON 出站名复核、旧式 Embeddings 路径与查询参数、图片编辑和音频转录表单、Realtime 双向帧已测试 |
| Gemini、Claude、Responses | 路径与批量向量字段、结构化事件中的模型标识有定向测试。正文、工具参数、签名和用量须保持原样 |
| 可核验的逐任务插件 | 测试 JSON 与表单目标、拒绝改写、查询上下文和原始密钥禁用。批量插件不纳入此支持范围 |
| 需原样发送或无法确认改名的类型 | `aliasRewriteAllowed` 排除全局或渠道透传，另排除独立任务插件、Advanced Custom、AWS、Vertex AI、腾讯、讯飞、Replicate、Dify、百度旧版、智谱旧版、Cloudflare、PaLM、Midjourney 系列、Suno、Kling、即梦、Vidu 和豆包视频。原有直连能力仍按其自身条件判断 |

此表不承诺任一渠道支持全部端点。未逐个验证的供应商仍以适配器、插件声明、真实能力和出站校验共同决定。
