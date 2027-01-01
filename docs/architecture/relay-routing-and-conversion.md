# Relay 路由、渠道选择与协议转换

> 文档状态：代码事实基线
> 事实基线日期：2027-01-01
> 主要代码来源：`relay/channel/advancedcustom/`、`router/relay-router.go`、`router/video-router.go`、`router/task-router.go`、`router/task-plugin-protocol-router.go`、`middleware/distributor.go`、`service/channel_select.go`、`model/channel_cache.go`、`model/upstream_routing.go`、`relay/relay_adaptor.go`、`relay/common/relay_info.go`、`relaykit/`
> 关联详细文档：[`../key-routing-strategy.md`](../key-routing-strategy.md)、[`../upstream-channel-platform-sites.md`](../upstream-channel-platform-sites.md)、[`provider-capability-matrix.md`](./provider-capability-matrix.md)

## 1. 功能目标和边界

Relay 层将多个上游供应商统一到 OpenAI、Claude、Gemini、Responses、Realtime、Embedding、Audio、Image、Rerank、Midjourney 和任务协议等入口。请求先由统一分发器选定可用渠道，再由 API 类型对应的 Adaptor 完成模型映射、参数转换、上游请求、响应转换和 Usage 归一化。

“渠道类型注册”“API 类型映射”“Adaptor 存在”“具体 Endpoint 支持”是四个独立事实。本文件和[`provider-capability-matrix.md`](./provider-capability-matrix.md)始终按这四层记录。

### 2026-12-24 密钥自动恢复测试边界

正常 Relay 路由仍只选择父渠道和密钥状态、模型能力、额度、凭据及
`RoutingKeyHealthAllowsRouting` 均满足条件的候选，不会因为恢复任务而把 `invalid`
或 `auto_disabled` 密钥放回生产流量。新增的恢复测试任务使用显式
`routing_key_id` 选择路径，仅允许启用或自动禁用密钥，始终拒绝手动禁用密钥、缺失
密钥、父渠道手动禁用和静态不可解密凭据。

平台站点在确定请求路径前，按子密钥有效模型、映射目标、测试用户分组和计价配置选模。
显式手动测试仍严格使用所选密钥和模型。恢复探测复核时禁止改用其他密钥。
恢复请求与真实请求共用 `routing_key_healths` 窗口，每隔 5 分钟最多额外确认 5 次。
任一来源的样本使窗口正常时立即清除计划。自动禁用密钥恢复可路由状态时，业务状态同步恢复并
重算父渠道可用性。恢复任务不使用 Redis，不改变业务请求协议和 Relay 转换接口。

### 2026-10-19 密钥健康失败样本诊断

普通请求失败由 `controller/relay.go` 传递 `RelayInfo` 和错误摘要给
`service.RecordSelectedRoutingKeyFailure`；成功或尚未收到首字响应时，样本延迟分别表示
首字/首包延迟或截至失败的实际耗时。管理员手动测试和恢复测试也将失败耗时与脱敏截断
错误概括保存到 `routing_key_healths.samples_json`。错误概括不存储原始上游响应正文、凭据、
Token 或 Cookie；历史样本缺少 `error_summary` 时保持兼容读取。

健康摘要在旧状态和统计字段外返回最多 5 条 `health_samples`，接口不新增数据库列。管理端
密钥状态 Tooltip 按样本时间倒序，以浏览器本地时间展示成功、失败或成功且首字延迟达到
10 秒的高延迟样本。状态判定仍按相同 `routing_key_id` 最近 5 条样本统计；单次成功仅追加
窗口，不清除先前失败。

## 2. 对外入口

| 入口类别 | 当前路由/入口 | Relay Format 或处理方式 |
| --- | --- | --- |
| OpenAI Chat/Completions | `/v1/chat/completions`、`/v1/completions`、`/v1/moderations` | `RelayFormatOpenAI` |
| Claude | `/v1/messages` | `RelayFormatClaude` |
| Gemini 原生/兼容 | `/v1beta/models/*path`、`/v1/engines/:model/embeddings`、`/v1beta/openai/models` | `RelayFormatGemini` 或模型列表 |
| OpenAI Responses | 普通内置入口 `/v1/responses/compact`；插件协议动态注册 `/v1/responses` 和检索 | 内置 compact、插件 `openai_responses`、内部 Chat-to-Responses 转换 |
| Realtime | `/v1/realtime` WebSocket | `RelayFormatOpenAIRealtime` |
| Image | `/v1/images/generations`、`/v1/images/edits`、`/v1/edits` | `RelayFormatOpenAIImage` |
| Embedding | `/v1/embeddings` | `RelayFormatEmbedding` |
| Audio | `/v1/audio/transcriptions`、`/v1/audio/translations`、`/v1/audio/speech` | `RelayFormatOpenAIAudio` |
| Rerank | `/v1/rerank` | `RelayFormatRerank` |
| Midjourney | `/mj/*`、`/:mode/mj/*` | Midjourney 专用 Controller 和任务流程 |
| 视频/通用任务 | `/v1/video/generations`、`/v1/video/generations/:task_id`、`/v1/tasks/:key` 等 | Task Plugin 或历史任务平台 |
| 模型列表 | `/v1/models`、`/v1beta/models` | 根据请求 Header/路径决定 OpenAI、Claude 或 Gemini 列表 |

Claude `/messages/count_tokens` 当前在路由中被注释；文件、Fine-tune、图片 variations 和删除模型等入口显式返回未实现，详见偏差登记。

## 3. 渠道分发顺序

以 `POST /v1/chat/completions` 和 `POST /v1/messages` 为例，`router/relay-router.go` 先挂载性能检查、令牌鉴权与模型请求限流，再进入 `middleware.Distribute`。

1. 记录请求路径和任务插件约束，解析模型。固定渠道先校验渠道状态、路径和插件身份，沿用专门的错误处理。
2. 普通选渠先检查令牌的模型限制。需要选渠时校验模型名，游乐场还会检查请求指定的分组权限。
3. 优先检查亲和渠道的状态、请求约束和分组模型能力。未命中时调用 `CacheGetRandomSatisfiedChannel`，按实际分组和可用密钥选渠。
4. 首次选渠无候选时执行[模型配置核对](#2026-12-27-首次选渠的模型状态码)。选中渠道后复核请求约束，再设置请求上下文。
5. 进入 Controller 和 Relay，按既有策略处理失败、亲和和跨分组重试。

Auto Group 的跨分组重试在 `service/channel_select.go`；渠道排序、模型/分组索引和缓存主要在 `model/channel_cache.go`；普通密钥和平台站点子密钥候选在 `model/upstream_routing.go`。

## 4. 渠道和密钥选择

数据库路径 `GetChannel` 与缓存路径 `GetRandomSatisfiedChannel` 都通过
`selectChannelByRoutingKey` 选择密钥。

```text
请求模型/用户组/约束
  -> 筛选可用渠道，展开普通密钥和平台子密钥
  -> 按来源校验模型、状态、健康、额度、有效期和凭据可用性
  -> 计算各密钥的 effective_priority，去重后降序排列
  -> 按当前分组的重试索引选档，档内按密钥权重随机选择
  -> 使用选中密钥准备上游 Header 和参数
```

密钥优先级为 `0` 时，有效优先级固定为 `0`，各渠道符合条件的零优先级密钥只占一个档位。
密钥优先级为 `1..99` 时，沿用 `渠道优先级 × 100 + 密钥优先级`。指定渠道和亲和命中
仍限定候选渠道，显式指定密钥的测试仍使用对应的 `key_id`。

统一 `routing_keys.id` 是稳定的 `key_id`；普通密钥和平台站点子密钥的详细规则、迁移兼容和管理员可见字段以[`key-routing-strategy.md`](../key-routing-strategy.md)和[`upstream-channel-platform-sites.md`](../upstream-channel-platform-sites.md)为准。没有证据时不能把渠道名称推断为可用模型集合。

渠道亲和会根据请求 Header、Body、模型或操作设置抽取 key，缓存到渠道亲和索引，并在候选过滤后尝试命中。Codex 等运行时 Header 覆盖和参数覆盖会记录到 `RelayInfo` 的诊断字段，普通用户日志不会自动获得管理员专用信息。

## 5. DTO、映射和转换

Relay 层通常按以下阶段处理请求：

1. Controller 将 JSON、multipart 或 WebSocket 数据解析为 `relaykit/dto` 类型。
2. 请求校验限制 Token、图片数量、任务时长等用户可控计费乘数。
3. `RelayInfo` 记录原始模型、计费模型、目标上游模型、Relay Format 和转换链。
4. Adaptor 根据 API 类型调用 `ConvertOpenAIRequest`、`ConvertClaudeRequest`、`ConvertGeminiRequest`、Image/Audio/Embedding/Rerank/Responses 等转换方法。
5. 应用渠道参数覆盖、运行时参数覆盖、Header 覆盖和渠道认证。
6. `DoRequest`、WebSocket 或插件 Host 发起上游请求。
7. 将上游状态、错误、流式事件、Usage 和模型信息转换为统一下游格式。

`relaykit/` 的转换器独立于根模块；根模块只负责 HTTP、鉴权、数据库、分发和计费。对于可选标量，Relay DTO 使用指针和 `omitempty` 区分“未提供”和显式零值。

## 6. 流式、Usage 和错误

流式选项不是所有渠道都支持，实际支持列表由`relay/common/relay_info.go`的 `streamSupportedChannels` 控制；能力矩阵只记录当前列表，不根据供应商宣传推断。Adaptor 可以返回普通 JSON、SSE、WebSocket 或任务事件，Usage 可能来自上游、转换器估算或任务插件 `usage`。

错误经过 `types.NewAPIError`、Adaptor 和 Controller 归一化；是否重试取决于错误类别、渠道亲和、请求是否已产生下游响应和计费状态。已开始流式输出后不能把所有上游错误都当成可透明重试。

## 7. 模型获取和接口

模型列表入口由 `controller.ListModels`、`controller.RetrieveModel` 和各个 Adaptor 的 `GetModelList`/模型获取逻辑共同实现。内存渠道缓存会把渠道、分组、模型能力和优先级建立索引；管理员触发模型获取、渠道检测或后台更新时还会经过同一套渠道认证和 Adaptor 能力。

模型映射通常由渠道 `model_mapping`、特殊渠道设置或插件协议声明决定。映射后的上游名称只参与上游调用；`RelayInfo.BillingModelName` 保持计费身份与上游名称分离，避免虚拟别名改变渠道选择或价格查找。

## 8. 当前限制和实际偏差

- `/v1/responses` 创建请求先检查 `openai_responses` 任务绑定，未匹配时进入普通 Responses 转发；不能把 `/v1/responses/compact`、Chat-to-Responses 内部转换和完整 Responses Endpoint 混为一谈。
- `ChannelType2APIType` 对没有专门映射的渠道通常回退 OpenAI API 类型，但 Task Plugin 明确不回退；这只说明默认 Adaptor 路径，不说明每个 Relay Format 都可用。
- 某些 Adaptor 的单个转换方法显式返回 `not implemented`，只能记录为具体方法能力缺口，不能推出整个供应商不可用。
- 传统 Midjourney、视频、音乐和新 Task Plugin 的任务能力由 Task Plugin/任务平台映射决定，和普通同步聊天 Adaptor 是不同入口。

### 8.1 2026-09-30 平台站点 NewAPI 路由与地址边界

平台站点渠道在进入 Relay Adaptor 前先完成父渠道、`RoutingKey` 和上游子密钥选择。
NewAPI 与 Sub2API 的管理地址和 Relay 地址分开保存：

- 账号 `BaseURL` 只用于管理面认证、资源读取和会话刷新；
- 账号 `RelayBaseURL` 保存页面或快照发现的 OpenAI 兼容地址；
- 渠道 `BaseURL` 使用统一规范化的 Relay 根地址，移除末尾 `/v1`，因此
  `/v1/models`、`/v1/chat/completions` 等请求不会形成重复 `/v1`；
- Relay 请求认证使用解密后的完整 `UpstreamKey.Secret`，以
  `Authorization: Bearer <上游子密钥>` 发送，禁止使用管理账号密码、Cookie、
  Dashboard Token 或掩码值；
- 平台站点规范 `key_id` 是 `RoutingKey.ID`。历史 `UpstreamKey.ID` 仅在同渠道、
  平台来源和来源记录关系均匹配时兼容，跨渠道 ID 直接拒绝；
- 渠道模型映射先把下游别名解析为真实上游模型，自动路由、显式 `key_id` 和显式
  历史子密钥 ID 使用同一能力判断。

本次验证使用脱敏 `httptest` 和 SQLite；只检查最终路径、Host、Authorization、
模型映射和快照边界，不使用真实平台账号或生产站点，也不调用计费模型接口。

## 9. 维护时需要同步的关联模块

修改路由、Relay Format、模型字段、渠道约束、亲和、优先级/权重、Routing Key、平台站点同步、参数/Header 覆盖、流式、Usage、错误重试或模型获取时，必须同步本文档、[`key-routing-strategy.md`](../key-routing-strategy.md)、[`upstream-channel-platform-sites.md`](../upstream-channel-platform-sites.md)、能力矩阵和偏差表。修改计费入口时还要同步[`billing-and-quota.md`](./billing-and-quota.md)。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-26 | 按有效优先级选档 | 渠道优先级影响全部密钥 | 零优先级密钥跨渠道同档，其他密钥沿用原公式 | 缓存与数据库路由、按档重试 | `TestPlatformSiteRoutingUsesModelMappingWithChildAbilities`、`TestUpstreamChannelDatabaseCompatibility` |
| 2026-12-24 | 恢复测试选模 | 选定密钥后仍沿用父渠道默认模型 | 按子密钥能力选模型再推断测试端点，保留原密钥复核 | 平台站点恢复 | `TestRoutingKeyRecoveryUsesSelectedKeyModels` |
| 2026-09-25 | 初次建立 | 仓库中没有统一功能原理基线 | 建立入口、分发、密钥选择、转换、流式和 Usage 的实现说明 | `router/`、`middleware/distributor.go`、`model/*routing*`、`relay/`、`relaykit/` | 路由、Adaptor 注册、流式列表和路由选择代码静态核对 |
| 2026-09-30 | 平台站点 NewAPI 路由与地址校准 | 平台站点 `key_id`、错误 RoutingKey 关系、管理/Relay 地址和别名模型判断边界不统一，存在错误 Key 或重复 `/v1` 的风险 | 以 `RoutingKey.ID` 为规范身份并按渠道/来源/来源记录修复关系；兼容同渠道历史 `UpstreamKey.ID`；管理/Relay 地址分离并规范化 Relay 根地址；模型映射后统一判断真实上游能力；使用完整子密钥 Bearer 认证 | `model/routing_key.go`、`model/upstream_channel.go`、`model/channel.go`、`service/upstream_site.go`、NewAPI/Sub2API 平台站点 | `go test ./model ./controller ./service ./relay/channel/newapi ./relay/common`、脱敏 HTTP fixture 和 SQLite |
| 2026-10-19 | 密钥健康样本与失败诊断 | 失败健康样本固定保存 `first_latency_ms=0` 且没有错误概括；健康接口只给出统计字段，前端无法核对导致状态的最近 5 条请求 | 按已选中的统一 `routing_key_id` 保存失败实际耗时/首字延迟和脱敏截断 `error_summary`；兼容旧 `samples_json`；健康接口返回 `health_samples`，状态 Tooltip 最新优先展示最多 5 条样本；五样本判定和单次测试不清空窗口规则不变 | `model/routing_key_health.go`、`service/upstream_key_usage.go`、`controller/relay.go`、`controller/channel-test.go`、`controller/channel.go`、`controller/upstream_channel.go`、`web/src/features/channels/` | `go test ./model ./service ./controller`；SQLite 3.49.1、MySQL 8.2.0、PostgreSQL 15.19 样本 JSON、旧 JSON 和重复 AutoMigrate 验证；密钥状态相关 Vitest 40 项、typecheck、lint、生产构建通过 |

## 2026-12-26 自动同步与 Relay 的边界

**变更前** 渠道模型更新任务和模型管理的手动同步分别维护可用模型与本站资料。

**变更后** 新增的资料、价格任务只维护本站目录和计费配置。渠道模型发现仍由 `model_update` 等原有入口处理。Relay 按原有候选过滤、优先级、权重和回退流程选取渠道和密钥，价格取自更新后的本站配置。

## 2026-12-26 渠道标签与缓存重建

**变更前** 批量改标签后从事务外回读，能力表可能保留旧标签。缓存预建和填充分组处理空格的方式不同，读取失败还可能发布空路由。

**变更后** 同事务回读并重建能力。新增、重建能力及内存路由统一去掉空白与重复分组。内存分组按已启用渠道建表，不再为分组读取全量能力表。加载渠道或有效平台列表返回错误时保留上一版缓存。平台可用性和密钥模型过滤、零优先级同档及权重保持原规则。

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

## 2026-12-26 隔离透传重试的读取位置并避免提前关闭上传请求体

**变更前** 可重放请求在首次发送时共用存储游标，另一次发送可能从中间开始。收到上游响应头就关闭请求体，可能中断仍在发送的数据。

**变更后** 普通请求、表单、任务与即梦在发送可重放内容时分别打开独立游标，传输层负责发送后关闭，发送前失败释放对应游标。共享存储由调用方管理，保留 HTTP/2 重放能力，未更改重试次数或候选排序。

## 2026-12-26 恢复火山方舟渠道的上游模型获取及检查选项

**变更前** 后端已支持火山方舟获取模型，前端可获取类型缺少 45，管理页缺失对应入口和同步配置。

**变更后** 类型 45 开放原有模型获取、检查与同步选项。新建使用 ChannelSensitiveWrite 保护的 POST /api/channel/fetch_models，已保存渠道使用 ChannelOperate 保护的 GET /api/channel/fetch_models/:id，可按原规则选 key_id。常规方舟查询 /api/v3/models，特殊地址沿用 ChannelSpecialBases 的映射，不自动启用同步。

## 2026-12-26 统一游乐场与中继 API 的渠道匹配路径

**变更前** 游乐场在构建中继信息时才转换 /pg 前缀。候选过滤和高级自定义路由仍使用原路径，因而可能选不到支持 Chat 的渠道。

**变更后** 渠道过滤、重试和高级自定义路由均把 /pg/ 前缀映为 /v1/，仅在路径起始位置生效。游乐场权限、日志原始地址、分组与密钥优先级保持不变。

## 2026-12-26 避免本地请求错误触发渠道停用或影响密钥健康状态

**变更前** 请求值类型不符会被当作渠道覆盖配置错误。转换失败可能因错误码或关键词触发停用，且普通中继错误均进入密钥失败窗口。

**变更后** 中继请求值与有效规则的类型不符时返回 400 并跳过重试，错误规则仍属渠道配置问题。图像转换保留适配器分类。网关本地请求错误保留原错误日志策略，跳过渠道停用和普通中继失败采样。网络、上游及渠道故障仍按原策略处理。无变更的手动和自动恢复测试仍使用原采样逻辑。

## 2026-12-26 按 OpenAI 有效流式输出记录首响时间

**变更前** Chat 和 Completions 将首个数据帧作为首响，角色、空内容或纯用量也会提前停止计时，无首响时日志可能写入负数。

**变更后** OpenAI Chat、Completions 和以 Chat 承载的 Responses 在首个有效输出时才记首响，包括空格正文、推理、工具、拒答等。原始帧仍正常处理，无首响时文本日志省略 frt，性能统计不记录首字延迟，密钥健康采样沿用请求耗时回退。未改变其他协议的首响规则及结算行为。

## 2026-12-26 统一 Chat 转 Claude 流式终帧处理并消除重复起始事件

**变更前** 正常帧和缓存终帧分别转换，只有前者计数，可能漏发或重复发送 message_start。

**变更后** 两条路径共用解码、计数与转换。已结束的流不再追加事件。已验证单帧、分离停止帧、工具及尾部用量、起始角色和畸形前导帧。未替换多跳状态机和结算策略。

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

## 2026-12-26 中断计费口径与日志核对

**变更前** 聊天中断只要有音频字段就选择音频计费，与正常请求的音频倍率条件不一致。先估算再取上游用量会误标为本地计数。

**变更后** 正常及中断的 Chat 与 Responses 共用计费选择。Chat 需要音频用量和已配置的音频倍率，Responses 沿用 gpt-4o-audio 前缀条件，Claude 和 Gemini 原生入口沿用文本计费。聊天中断依次使用错误帧和最近两帧的有效用量，仅在缺失时估算。重试清除上一轮本地计数标记。三种主库均通过本地 HTTP 上游到 Relay 控制器的验证，预扣 100 后仅起始事件时退回 100，已输出且上游报告 5 个输入和 3 个输出时按测试倍率扣 8。每次只请求一次，分别落一条错误日志或一条消费日志，密钥只记一次失败。没有新增端点或改变供应商能力。

## 2026-12-26 性能样本和请求结束顺序

**变更前** 采样协程可能在 Relay 返回后才读取请求状态和 Redis 开关，导致延迟包含调度等待。客户端断开仍会记成模型性能失败。

**变更后** 请求返回前完成本地性能采样，只有写入 Redis 的操作异步执行，并使用该次采样时的客户端和样本。上游流中断不产生成功样本，客户端取消及写入失败不记密钥或模型性能失败。原有调用入口、统计维度、密钥候选和权重不变。没有新增供应商能力。

## 2026-12-26 渠道管理与模型变更（已实现）

**变更前** 渠道展示可带出敏感设置，应用上游模型变更会把整份设置按当前版本重新编码，模型列表和能力索引分别提交。

**变更后** 管理响应按权限在副本上选取配置。模型检测和应用复用 `Channel.SaveModelUpdates`，复核原模型和设置，只更新模型与同步状态。模型变化时用事务中读到的渠道分组、状态和权重重建能力索引。平台站点继续使用平台映射。不改变密钥优先级为 0 时跨渠道同档调度的规则、重试和计费来源。详见[密钥调度策略](../key-routing-strategy.md)。

## 2026-12-27 中继错误和流式失败事件

**变更前** 连接异常可能携带地址、查询参数或上游元数据，错误消息与流式终态的过滤范围不同。

**变更后** `relaykit/types/error.go` 保留内部错误链，OpenAI、Claude 和实时接口在输出时将识别出的连接故障转为 `Network connection failed or server not responding`。处理范围包括 URL 请求、TCP、DNS、证书、Redis 重定向和已知凭据格式。OpenAI 错误的敏感元数据和参数一并清除。`controller/relay.go` 在转换后附加请求 ID。正常的业务错误仍可用于定位问题。

`ChatToResponsesStreamState.Fail` 对 `error` 与 `response.failed` 使用同一条安全消息。宿主此前已通过 `helper.StreamErrorEvent` 发送固定的中断提示，继续沿用已写出响应时的处理规则。`stream_status.end_error` 和 `errors` 写入前过滤，保留结束原因、状态及普通业务提示。第五阶段的错误过滤保留了原有重试、自动停用和部分输出计费规则。首次选渠无候选的状态码见下一节。

## 2026-12-27 首次选渠的模型状态码

**变更前** 普通选渠找不到候选时统一返回 HTTP 503。自动分组会忽略单组查询错误，无法判断所有分组是否真的都没有配置模型。

**变更后** 仅当首次普通选渠没有候选且查询未报错时，`abortChannelSelectionFailure` 调用 `model.IsModelConfiguredForGroups`。普通请求使用当前分组，游乐场使用已通过权限校验的分组。自动分组按 `GetRequestAutoGroups` 检查全部适用分组，显式令牌列表遵循当前权限与数量上限，不回退到全局列表。

| 首次分发结果 | HTTP | 客户端处理建议 |
| --- | ---: | --- |
| 当前请求可用的分组均未配置请求名或路由标准名 | 404 | 检查模型拼写、分组和平台映射，避免原样重复请求 |
| 有配置但没有合格候选，或没有可用的自动分组 | 503 | 检查分组、渠道状态、路径约束、插件、密钥健康和额度 |
| 选渠或配置核对报错，且没有其他分组成功 | 503 | 保留请求 ID，核查服务状态，必要时退避重试 |

普通错误响应沿用 `error.code=model_not_found` 和请求 ID。客户端应以 HTTP 状态区分上述两类失败。404 不列出其他分组或插件。错误提示不拼接底层查询异常。缺少模型、令牌模型限制、固定渠道、任务查询和上游实际返回的 HTTP 状态仍按各自入口处理。重试阶段不执行配置核对，选渠出错沿用 `get_channel_failed`。

## 2026-12-27 Responses 搜索次数与计价

**变更前** 原生 Responses 按输出项累计搜索，流式只看逐项事件，忽略上报次数和动作类型。

**变更后** 原生 Responses 入口复用 relay/channel/openai/web_search.go。第八阶段将计数扩展至使用 Responses 上游的转换入口。失败帧可以补充工具执行记录，不能据此推定输出已交付。OpenAI 与 Azure 的有效搜索次数上报优先，显式零次也生效。

## 2026-12-27 Gemini 内联音频用量

**变更前** 部分缺量响应把每个有 MIME 类型的分片算作一张图片，非流式和流式口径也不一致。

**变更后** relay/channel/gemini/relay-gemini.go 统一解析 MIME。仅接受 audio/l16 或 audio/pcm、8,000 到 192,000 Hz、1 到 8 声道，缺省单声道。流式解码 Base64 后要求完整采样帧，不可测量的媒体不增加令牌，不改变原响应字节。

## 2026-12-27 按成品图数量结算

**变更前** 本站没有 image_count 表达式变量，Imagen 和即梦按请求量保留费用，无法反映部分交付。

**变更后** Gemini 原生 JSON 和已成功转发的流式帧统计成品图，只有 [DONE] 或 STOP 后正常 EOF 且没有失败和下游关闭时允许下调预留。无有效成品数时保留原预估，完全没有交付的失败仍走退款。Imagen 过滤空值和审核拦截，保留每张 258 的令牌估算。即梦按非空网址数与 Base64 数取较大值，保留两种输出。两种图片接口有效数量为零或超过 128 时返回 502 并跳过自动重试。

## 2026-12-27 内联媒体与错误归因

**变更前** 内联媒体仅支持带填充的标准 Base64，缓存只比对前缀与长度，错误可能被当作渠道失败。

**变更后** 统一处理 RFC 4648 标准和网址安全字母表、带或不带填充、换行及 data 前缀，缓存按完整载荷与类型区分。解码和图片头校验发现的输入错误返回 400，跳过重试、渠道错误处理和失败采样。下载和存储故障保留原分类。Gemini 普通生成只修改当前请求副本，覆盖消息、系统指令、批量和函数结果，透传生成请求复用原字节。单条与批量嵌入走原有模型映射和序列化，启用透传时不改媒体值，批量空元素在解析阶段拒绝。

## 2026-12-27 自定义工具往返与 Claude 输入约束

**变更前** Chat 与 Responses 间的自定义工具会丢失类型、语法、选择或原始输入，Claude 不接受工具顶层组合约束。

**变更后** 复用工具编解码与流式状态，Chat 转 Responses 支持扁平和嵌套 custom、tool_choice、grammar，反向输出嵌套定义并关联 tool 结果。自定义工具用 input，普通函数用 arguments。Claude 工具仅展开顶层 oneOf、anyOf、allOf，前两者取分支必填交集，后者取并集，再合并顶层必填。同名差异保留为属性内 anyOf。扁平定义仅在转 Responses 时启用，嵌套定义显式存在时优先，空名称直接返回转换错误。

## 2026-12-27 流式工具结束与 Responses 缓冲输出恢复

**变更前** 跨协议时混合内容块、并行调用和多段思考可能丢失，Claude 只报用量也可能被当作结束，Responses 终帧缺输出时可能漏掉正文或工具。

**变更后** Chat 转 Messages 按块顺序发送并校验工具参数。Claude 转 Chat 合并多段思考，仅明确停止时补结束原因，未闭合、缺标识或参数损坏的工具不补成功调用。Responses 缓冲按事件索引、标识和终帧合并正文与完整工具，歧义、中断或取消时不恢复工具，自定义工具仅恢复给 Chat。流式工具参数校验缓冲上限为 8 MiB。切换渠道时重建转换状态。Responses 同时识别 canceled、cancelled 和 failed，失败后禁止再次补成功帧。

## 2026-12-27 跨协议提示缓存边界与端点限制

**变更前** 协议转换可能丢失缓存位置、提前系统指令，或将预热请求改为生成。兼容地址和原生地址缺少区分。

**变更后** Chat 与 Responses 保留可表达的显式位置、键和保留策略。请求级时长仅转换 30 分钟，内容块允许 30 分钟或 12 小时。转出 Responses 时拒绝预热、比较请求和无法表达的请求级时长。转入 Claude 后按工具、系统、消息、请求的顺序合计最多四个位置。跨供应商只映射边界，不扩大时长。带标记时不把后置系统消息挪入 instructions。转回 Chat 时遇到改变前缀的工具媒体、缺源文件或不支持的位置会拒绝。Claude 工具图片移到同批工具之后，无法保持边界时按损失策略处理。Responses 转 Claude 仅在官方端点提取显式块，纯文本工具结果的标记移到 tool_result，不增加媒体下载。

## 2026-12-27 生成结果与上游累计用量

**变更前** 部分路径只看到转换后的尾帧，输入量可能覆盖前序输出，空占位事件和实际生成难以区分。Gemini 按路径片段或模型名前缀判断向量请求。

**变更后** 第八阶段在 `relay/common/relay_info.go` 用 `GenerationFacts` 记录本次尝试的上游用量、输出、业务拦截和未完成状态。重试初始化渠道时清除上次事实、工具次数和拒绝原因。角色、空内容块和工具准备事件本身不算输出。隐藏推理仅判断是否存在，判定状态不存储推理正文。

- `service.GenerationUsage` 合并累计快照，不逐帧相加。优先使用有效原生计数，显式清零的缓存不沿用旧折扣。跨网关内外均无输出量时只为实际正文补估。Responses 转 Gemini 的结束帧区分正文、推理、输入及缓存命中。
- Responses 的完成事件和终帧可能重复、缺少标识或使用不同的输出位置。对搜索、文件检索及计价函数，按类型和函数名分别核对逐项数、终帧数与已识别的不同调用数，取三者最大值。关联 `id`、`item_id` 和 `call_id`，匿名重复事件按位置去重。仅新增工具项不计费。
- Gemini 单条和批量向量以请求 DTO 分流，OpenAI 向量转 Gemini 以转发模式分流。向量用量优先读取 `usageMetadata.promptTokenCount`，缺失时回退估算。
- `controller/relay.go` 保留写出后禁止重试、错误脱敏和原路由规则。最终失败有真实用量时可独立结算，开关不修改响应体或状态码。读到上游错误帧即停止，后续帧无法参与结算。

## 2026-12-27 请求体按需读取

**变更前** 分发、渠道亲和与表单解析依赖整份正文。磁盘解码读取首个 JSON 值后就可能成功，适配器直接读取重放对象时仍共用存储游标。

**变更后** 沿用现有中间件顺序和路由。模型分发在内存校验字节，在磁盘通过独立读取器完整校验 JSON，同时跨块统计顶层 `model`。大小写及转义等价的重复键会被拒绝，嵌套同名键不参与。仍按小写 `model`、`group` 取值并检查类型。

- `common.ReadBodyJSONFields` 在磁盘使用 `ojson.GetManyReaderAt`。简单成员名与数组下标按窗口取值，复杂路径或遇到异常输入可能回读整包。取字段不能代替完整校验。
- `relay/helper/valid_request.go` 用 `UnmarshalBodyReusableNoCopy` 允许借用只读内存。磁盘请求用独立文件读取器解码。两者只允许一个 JSON 值和尾随空白，常规流式 `DecodeJson` 保持单次读取一个值的语义。含自定义反序列化的 DTO 仍可能分配完整数据。
- multipart 用原始 boundary 和独立读取器。通用表单转对象入口在缺少 boundary 时保留 JSON 回退。重放对象直接读取使用独立区间，HTTP 传输层由 `ApplyUpstreamBodyMetadata` 为每次发送打开独立读取器，仍由传输层负责关闭。重试先复制再修改请求。
- 图片透传保留原文，发送前的数量检查见[能力矩阵](provider-capability-matrix.md#2026-12-27-图片出站数量检查)。

## 2026-12-27 渠道及端点跨节点刷新

**变更前** 一台实例更新渠道、可用模型或厂商后，其他实例主要等待周期重载或缓存过期。

**变更后** `sync_channels` 驱动渠道缓存、任务别名、代理客户端、定价和端点刷新。`sync_models` 驱动模型资料、厂商和端点重算。重载失败的节点不确认对应新版本，下一轮重试。别名查询失败时只复用同一插件代的已有视图。模型候选、分档权重、回退、Relay 转换和错误状态码不变。详见[密钥调度](../key-routing-strategy.md#2026-12-27-渠道与密钥配置跨节点刷新)。

## 2026-12-27 提供商插件和请求处理插件

**变更前** 通用任务插件与普通渠道按身份隔离，类型 61 无法参与普通转发。渠道参数覆盖直接作用于转换结果。

**变更后** `Distribute` 将标准化路径放入插件身份过滤器。普通请求仅允许存在启用路由且路径和模型匹配的类型 61 渠道。选定后再次校验，发生变更时停止发送。固定任务身份沿用原检查。`RelayInfo.InitChannelMeta` 对通过检查的普通插件渠道选用 `APITypeAdvancedCustom`，支持流式用量选项。入口及转换器仍受宿主能力限制。

- 普通 JSON 请求在分发后、DTO 校验与预扣前运行可提前匹配的 `ingress`，必要时替换可重放正文。模型映射后的 `request` 可检查请求并设置受支持的文本推理强度。自动分组和依赖渠道的入口处理推迟到本次转换完成后。
- 通常顺序为转换、延迟入口处理、`outbound`、渠道参数覆盖、只读 `egress`、提供商 `prepareRequest`、宿主发送。Chat 内部转 Responses 时在 Chat 结构上执行出站处理和参数覆盖，最终检查使用转换后的正文，不重复打补丁。通用 HTTP 发送先应用宿主请求头，再叠加插件业务头，最后应用渠道头覆盖。
- 覆盖 Chat、Claude、Gemini、普通 Responses、JSON 图像、嵌入、重排与 Alpha Search 的相应处理点。原文透传分支在早期入口后只做出口检查。音频 JSON 仅接入早期入口。表单、实时 WebSocket 和异步任务不执行请求处理实例。内联媒体只做常见字段遮罩。见[各阶段输入输出](../plugin-api/v1.md#2026-12-27-提供商插件和请求处理插件)。

## 2026-12-27 插件响应与流式转换

**变更前** `advancedcustom.Adaptor` 直接将 HTTP 响应交给原协议处理器。无法在判断上游状态前解包私有格式，也没有向脚本提供逐事件状态。

**变更后** 分发器为类型 61 固定本次尝试的插件。`ProviderConfig` 给宿主一份只含原生转换器的路由，`DeclaredRoute` 按命中的路径和模型规则找回对应声明。`DoRequest` 在原请求返回后检查该路由。没有启用脚本的响应原样交还。普通高级自定义渠道沿用原校验。

- `provider_response.go` 为普通响应和非 2xx 响应调用 `convertResponse`。输出 JSON 由原 `DoResponse` 解析。组合模式先将请求转成目标协议，脚本将上游数据整理成该协议，宿主再转换回客户端格式。脚本报告的上游错误经固定错误体交给原状态处理。
- `provider_stream.go` 读取 SSE、AWS EventStream 或流式请求中的非空文本行。非流式请求收到 SSE 或 AWS 流时可由脚本聚合。流式返回仅预读到首批输出，之后由原扫描器按需拉取。每次输出先整批验证，非法批次全部丢弃。首批前复用心跳与空闲超时，之后沿用扫描器的取消、超时、首个有效内容及终态判断。只在正常读完时发送一次 `{done:true}` 给脚本。
- 首批前读失败、无输出、上游报错与本地执行失败分别处理。首批后脚本失败经扫描器中断，由宿主保留部分用量，再归为本地错误。已开始的客户端响应不能重写 HTTP 状态。见[中断结算](./billing-and-quota.md#2026-12-27-插件响应与流式转换)与[输入输出限制](../plugin-api/v1.md#2026-12-27-插件响应与流式转换)。

## 2027-01-01 模型仓库上游别名

**变更前** 显式映射统一确定渠道目标，不能按同一渠道不同密钥的真实模型分别选择。

**变更后** `model/alias_routing.go` 按[密钥调度策略](../key-routing-strategy.md)选择显式映射、标准名直连、渠道别名、全局别名。`RoutingKeySelection.SelectedAlias` 只附着在选择副本上。`middleware.SetupContextForSelectedChannel` 在尝试之间重置上下文。`ModelMappedHelper` 使用已选终点，避免二次映射。

亲和渠道必须还有合格的模型密钥。自动分组使用已选定的具体组。指定渠道调用关联标准模型时，依次检查令牌允许的分组。私有名返回 404，令牌无权调用标准名返回 403，没有可用分组或密钥时返回 503，均在转发与预扣前终止。

`finalizeJSONRequest` 在插件与参数覆盖之后校验最终模型，覆盖 Chat 转 Responses。旧式 Embeddings 与 Gemini 的路径改写只影响当前 URL 的模型段。Realtime 查询和结构化双向帧保留各自名称。`service.RewriteProtocolModel` 仅改写协议模型字段，流式事件在组帧之前处理，正文、工具参数和用量不变。具体入口见[能力矩阵](provider-capability-matrix.md)。
