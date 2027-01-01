# 实现偏差登记

> 文档状态：代码事实基线
> 事实基线日期：2026-12-27
> 主要代码来源：`router/relay-router.go`、`common/api_type.go`、`relay/relay_adaptor.go`、`relay/channel/*/adaptor.go`、`router/task-plugin-protocol-router.go`、`docs/architecture/*.md`
> 关联详细文档：[`README.md`](./README.md)、[`relay-routing-and-conversion.md`](./relay-routing-and-conversion.md)、[`provider-capability-matrix.md`](./provider-capability-matrix.md)、[`../plugin-api/README.md`](../plugin-api/README.md)

## 1. 登记原则

本表只登记能够由当前代码直接证明的偏差。渠道名称、README 宣传、外部供应商能力或单个 Adaptor 的存在都不能作为整个供应商“已支持”的证明。

状态含义：

- **已确认偏差**：预期/外部说明与运行代码的不一致已有直接证据。
- **已实现**：原先登记的缺口已由代码和验证关闭。
- **待核查**：存在风险线索，但尚未完成端到端核查，不能下结论。

## 2. 已确认偏差

| 编号 | 功能模块 | 预期或外部说明 | 当前代码实际行为 | 影响范围 | 状态 | 证据代码路径 | 最近核查时间 | 后续处理建议 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| DEV-001 | OpenAI Images | OpenAI 风格图片接口通常包含 variations | `/v1/images/variations` 路由显式绑定 `controller.RelayNotImplemented` | 该 Endpoint 不可用；不影响 generations/edits 的已实现路径 | 已确认偏差 | `router/relay-router.go` | 2026-09-25 | 实现并补充 Image DTO、Adaptor、计费和测试，或在专项文档明确不支持 |
| DEV-002 | Files API | OpenAI 风格 API 通常支持 Files 上传/查询/内容读取 | `/v1/files`、`/v1/files/:id`、`content` 的 GET/POST/DELETE 都绑定 `RelayNotImplemented` | Files 相关接口不可用 | 已确认偏差 | `router/relay-router.go` | 2026-09-25 | 若实现，需同步存储、权限、上游转换和日志；否则保持明确未实现 |
| DEV-003 | Fine-tuning API | OpenAI 风格 API 通常包含 Fine-tunes 生命周期和事件 | `/v1/fine-tunes` 及其详情、取消、事件接口均显式未实现 | Fine-tune 相关接口不可用 | 已确认偏差 | `router/relay-router.go` | 2026-09-25 | 设计任务/计费/文件依赖后再实现，不要只添加路由 |
| DEV-004 | 删除模型 | OpenAI 风格 Models API 可能允许删除模型 | `DELETE /v1/models/:model` 显式返回 `RelayNotImplemented` | 删除模型接口不可用 | 已确认偏差 | `router/relay-router.go` | 2026-09-25 | 明确仅提供列表/详情，或补充管理语义和权限校验 |
| DEV-005 | Claude Token Count | Claude API 通常提供 `/messages/count_tokens` | 路由代码保留注释，`controller.CountClaudeTokens` 未挂载为公开路由 | 不能通过当前公开 Relay 路由调用 Token Count | 已确认偏差 | `router/relay-router.go` | 2026-09-25 | 若重新开放，补充限流、计费和请求校验 |
| DEV-006 | AIProxyLibrary Adaptor | `ChannelTypeAIProxyLibrary` 在 API 类型映射中有独立 API 类型，按注册直觉应有实现 | `common.ChannelType2APIType` 返回 `APITypeAIProxyLibrary`，但 `relay.GetAdaptor` 没有该 API 类型分支，返回 nil | 该渠道的通用 Relay 能力不能由当前 Adaptor 工厂提供；端到端行为待核查 | 已确认偏差 | `common/api_type.go`、`constant/api_type.go`、`relay/relay_adaptor.go` | 2026-09-25 | 确认是否应复用 OpenAI Adaptor；补充工厂分支、能力矩阵和测试 |
| DEV-007 | Task Plugin API | 普通 OpenAI Responses 入口可被理解为固定内置 Relay | 普通 Relay 路由只显式注册 `/v1/responses/compact`；`/v1/responses` create/retrieve 由插件协议动态挂载 | 未绑定支持协议的插件时，完整 Responses create 不可用；Chat-to-Responses 是内部转换，不是公开入口 | 已确认偏差 | `router/relay-router.go`、`router/task-plugin-protocol-router.go`、`relay/chat_completions_via_responses.go` | 2026-09-25 | 文档和客户端集成必须区分 compact、插件协议和内部转换 |
| DEV-008 | PaLM Adaptor | API 类型/渠道名称可能使调用方认为支持完整 Gemini/PaLM Relay | `palm.Adaptor` 的 Gemini、Audio、Image、Embedding、Responses 转换方法直接返回 `not implemented` | 具体这些 Relay Format 不可用，OpenAI 路径需按方法另行判断 | 已确认偏差 | `relay/channel/palm/adaptor.go` | 2026-09-25 | 按具体方法补实现或在渠道能力 UI 中细分显示 |
| DEV-009 | Replicate Adaptor | Replicate 渠道名称可能被理解为可接收通用 Chat/Embedding/Audio 请求 | `replicate.Adaptor` 明确只实现特定路径；OpenAI、Rerank、Embedding、Audio、Responses、Claude、Gemini 转换方法返回未实现 | 不能把 Replicate 渠道当作通用 OpenAI/Claude/Gemini 渠道 | 已确认偏差 | `relay/channel/replicate/adaptor.go` | 2026-09-25 | 能力矩阵按具体 Endpoint 展示，路由前增加必要能力判断 |
| DEV-010 | 多个 Adaptor 的局部方法 | Adaptor 接口完整不代表所有方法都支持 | 多个 `relay/channel/*/adaptor.go` 对不适用 Format 直接返回 `not implemented` | 某些渠道的 Image、Audio、Embedding、Responses、Rerank 或 Gemini 能力是局部缺失 | 已确认偏差 | 具体 Adaptor 文件；矩阵列出代表性证据 | 2026-09-25 | 新增/修改 Format 时同步矩阵和具体偏差，避免按渠道总称下结论 |

## 3. 待核查项目

| 编号 | 功能模块 | 待核查问题 | 当前证据 | 状态 | 最近核查时间 | 下一步 |
| --- | --- | --- | --- | --- | --- | --- |
| CHECK-001 | 渠道端到端能力 | 所有 `ChannelTypeNames` 是否都能在当前配置下成功完成其声明的模型获取、请求、Usage 和计费 | 常量和 Adaptor 注册已核对，但没有对每个上游执行真实端到端测试 | 待核查 | 2026-09-25 | 以测试渠道和最小请求逐类型验证，不以名称推断 |
| CHECK-002 | Task Plugin 历史平台映射 | `taskPluginKeys` 中的每个平台是否都有启用版本、模型绑定和轮询覆盖 | 代码有平台到插件 key 的映射 | 待核查 | 2026-09-25 | 检查运行时 Registry、数据库覆盖、协议支持和实际插件版本 |
| CHECK-003 | 流式选项 | `streamSupportedChannels` 中的支持是否覆盖每个具体 Relay Format 的上游语义 | 代码有渠道级 map，但不是每个 Endpoint 的完整能力矩阵 | 待核查 | 2026-09-25 | 按 Chat/Claude/Gemini/Responses/Realtime 分 Format 验证 |
| CHECK-004 | 模型获取 | 每个 Adaptor 的模型获取结果是否与渠道 `models`、映射和 Routing Key 能力一致 | 有 `GetModelList`/模型管理入口，但外部上游响应取决于配置和网络 | 待核查 | 2026-09-25 | 对模型发现、缓存刷新和失败回退分别做验证 |

## 3.1 平台站点新增偏差

| 编号 | 功能模块 | 变更前 | 变更后 | 状态 | 证据路径 | 最近核查时间 |
| --- | --- | --- | --- | --- | --- | --- |
| DEV-011 | New API 2FA | 账号密码遇到 `require_2fa` 或安全验证时仅返回普通认证失败 | 通过短期服务端认证流程识别 2FA；Passkey/安全证明仍回退浏览器流程 | 已实现/待上游验证 | `service/upstream_site_adapters.go`、`controller/upstream_channel.go`、New API `controller/twofa.go` | 2026-09-26 |
| DEV-012 | New API Dashboard Auth Bundle | 刷新逻辑只按 Access Token/Refresh Token 解析，可能错误降级现代响应 | 严格校验 `success`、Token、过期时间、当前 Session 和 user；结构不完整时重新认证 | 已实现/待上游验证 | all-api-hub `apiService/newApi/dashboardAuth.ts`、NexusTok 刷新适配器 | 2026-09-26 |
| DEV-013 | Sub2API Refresh Token 轮换 | 刷新响应缺少新 Refresh Token 时没有记录轮换不确定性 | 不重放旧 Refresh Token，标记重新认证并保留资源快照 | 已实现/待上游验证 | all-api-hub `apiService/sub2api/tokenRefresh.ts`、Sub2API `auth_handler.go` | 2026-09-26 |
| DEV-014 | 管理员安全验证与资源失败 | Admin/step-up 拒绝读取资源可能被当作普通空列表 | 资源类型独立记录安全验证要求，旧密钥、额度和模型快照不删除 | 已实现/待上游验证 | Sub2API step-up middleware、平台站点资源同步实现 | 2026-09-26 |
| DEV-015 | 渠道 2、4、5 上游响应诊断与登录回退 | HTML/Turnstile、HTTP 200 业务失败、401 凭据错误和网络不可达可能被合并为响应格式错误；兼容请求可能在非 404/405 后继续尝试 | 固定真实登录 DTO，按认证/交互验证/WAF/路由缺失/传输错误分类，只有 404/405 才回退；同步失败保留最近成功快照并区分 `credentials_invalid` 与 `secure_verification_required` | 已实现/待真实站点持续核验 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go`、参考项目真实 DTO | 2026-09-26 |
| DEV-016 | NewAPI Dashboard Session 与资源权限 | Refresh Cookie、Session ID、Bearer Token 和 CookieJar 轮换优先级未统一；资源 403/分页失败可能污染凭据状态或触发密钥缺失判定 | 统一 `new_api_refresh` Cookie、`X-Auth-Session` 和 Bearer Token 请求；Jar 同名 Cookie 优先持久化；现代 Bundle 不完整时不降级；认证成功后按资源保存快照，权限/安全验证/部分分页失败不标记账号凭据无效或密钥缺失 | 已实现/待真实站点持续核验 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/platform_site_auth_flow.go`、New API/all-api-hub 参考源 | 2026-09-27 |
| DEV-017 | 平台站点渠道代理 | 平台站点同步、密码登录和 2FA 使用直连客户端，客户端合并还可能覆盖平台会话 CookieJar、超时和重定向校验 | 按渠道 `setting.proxy`、HTTP 协议和连接分片复用 Transport；只替换底层 Transport，保留 CookieJar、30 秒超时和管理面重定向校验；代理配置、网络、认证、安全验证和资源失败分层 | 已实现/待真实站点持续核验 | `service/upstream_site.go`、`service/platform_site_auth_flow.go`、`service/upstream_site_test.go` | 2026-09-27 |
| DEV-018 | 旧版与当前平台站点数据模型 | 旧版以 `Channel`、`ChannelAccount` 和 `upstream-account-preview` 快照承载账号/Key 资源，资源状态和能力边界集中在临时快照中 | 当前拆分为 `PlatformSiteAccount`、Identity、Group、Endpoint、ResourceSync、`UpstreamKey`、`UpstreamKeyAbility` 和 `RoutingKey`，并把资源级状态与最近成功快照持久化 | 已确认偏差 | 旧版 `service/upstreamaccount/`、`model/upstream_channel.go`、`model/platform_site_resources.go`、`service/upstream_site.go` | 2026-09-29 |
| DEV-019 | 父渠道 `UsedQuota` 写入语义 | 旧版 `CreateFromPreview` 新建父 `Channel.UsedQuota` 为 `0`，上游 Key 已用额度主要保存在 `ChannelAccount` | 当前优先写入平台账号级已用额度；缺少账号级字段时安全求和子 Key 已用额度，并同步写入 `PlatformSiteAccount`、Identity 和父 `Channel`；该字段表示最近上游累计用量，不等于本地 Relay 消费累计 | 已确认偏差 | 旧版 `service/upstreamaccount/create.go`、当前 `service/upstream_site.go:persistPlatformSiteSnapshot`、`model/upstream_channel.go` | 2026-09-29 |
| DEV-020 | Sub2API 平台窗口额度 | 参考平台提供 `/api/v1/user/platform-quotas`，可返回时间窗口、上限、已用和剩余额度 | 旧版和当前适配器均未完整调用该接口；当前只读取账号/Key 余额与用量，5 小时、日、周、月等窗口额度未进入资源快照 | 已确认偏差 | Sub2API `router/`、`controller/`、`service/` 中 platform-quotas 路由；旧版/当前 `service/upstream_site_adapters.go` | 2026-09-29 |
| DEV-021 | Sub2API 账号级模型 | 平台可能提供账号级模型目录，名称上容易被当作所有 Key 的能力 | 当前 `fetchSub2APIModels` 直接返回 `nil`，没有独立账号级模型能力；主要通过每条完整 Key 请求 Relay `/v1/models` 或 `/models` 探测，不能把账号级目录复制给子 Key | 已确认偏差 | `service/upstream_site_adapters.go:2571`、`model/upstream_channel.go`、`service/upstream_site.go` | 2026-09-29 |
| DEV-022 | 平台 Key 分页上限 | 旧版 New API/Sub2API Key 分页最多尝试 1000 页，每页 100 条 | New API Token、Sub2API 普通 Key 和 Sub2API Admin Key 各自最多尝试 1000 页、每页 100 条；分页中途失败时保留最近成功快照且不执行缺失判定。New API Admin channel 等非本次迁移的管理资源继续使用原独立分页限制 | 已实现/待持续容量验证 | 旧版 `service/upstreamaccount/`、`service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go` | 2026-09-30 |
| DEV-023 | Sub2API 登录服务条款 | 开启登录条款的站点要求账号密码登录或 2FA 提交当前公开 revision；未确认的额外字段不得由客户端猜测或代填 | 初次登录默认不读取公开设置；只有响应明确包含条款 marker 时才读取 `GET /api/v1/settings/public`，在启用且 revision 非空时使用相同路由、相同主体发送一次 `agreed_revision` 重试；设置失败、revision 缺失或重试失败直接返回条款状态，不扩展主体/路由；2FA 重新读取；不发送 `not_in_cn_confirmed`，New API 不读取或发送同名字段 | 已实现/待真实站点持续核验 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/platform_site_auth_flow.go`、`model/upstream_channel.go`、`controller/upstream_channel.go`、`web/src/features/channels/types.ts`；Sub2API 参考源 `setting_handler.go`、`auth_handler.go` | 2026-10-03 |
| DEV-024 | 平台站点密码会话与自动配置 | 密码同步可能复用旧 Access/Refresh Token、Cookie、Session ID 或 Dashboard Refresh；同步结束没有统一的本轮会话清理；自动配置与浏览器既有会话的所有权、表单隐藏旧凭据入口和并发消费边界不完整 | NewAPI/Sub2API 密码模式每次直接登录；NewAPI `POST /api/user/auth/logout` 后按 SID `DELETE /api/user/sessions/{sid}`，Sub2API 仅提交本轮 Refresh Token 到 `POST /api/v1/auth/logout`；禁止撤销其他会话，清理失败只告警并保留快照；Capture Helper 通过验证、脱敏诊断、现有加密凭据和 Redis/内存 claim 一次性消费，浏览器登录态不由后台注销 | 已实现/待真实站点持续核验 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/platform_site_capture.go`、`pkg/cachex/hybrid_cache.go`、`controller/channel.go`、`controller/upstream_channel.go`；New API/Sub2API/all-api-hub 参考源 | 2026-10-02 |
| DEV-025 | 认证流程保存与 NewAPI 加密登录 | 认证流程 ID 与表单残留用户名、密码的兼容边界不清，用户名会在流程解析前触发手动凭据冲突；NewAPI 新版加密登录、旧版路由回退和 Sub2API 邮箱主体顺序未完整记录 | 有 `auth_flow_id` 时前端只提交流程材料，后端兼容用户名残留但以流程解析的真实身份为准，拒绝其它真实凭据；NewAPI 读取加密密钥并使用 RSA-OAEP/v2 信封，仅 404/405 回退明文；Sub2API 仅在凭据错误/401 后从邮箱回退用户名并以本轮 Refresh Token 登出 | 已实现/待真实站点持续核验 | `web/src/features/channels/lib/channel-form.ts`、`controller/upstream_channel.go`、`service/newapi_password_encryption.go`、`service/upstream_site_adapters.go`、`controller/channel_upstream_update_test.go`、`service/upstream_site_test.go`；本机参考源 | 2026-10-03 |
| DEV-026 | Sub2API Relay 地址与登录请求兼容 | 页面重定向到独立 Relay 域名或使用相对 `api_base_url` 时，旧规则可能错误拒绝或按原始地址解析；严格 DTO 部署可能因混合主体/无条件条款字段返回 `400 INVALID_REQUEST`；跨主机重定向可能丢失认证 Header，Relay 探测可能携带管理态 | 保留最终 HTML 响应 URL，按最终页面解析相对地址；页面明确声明且与最终页面或原始管理地址同协议/主机/有效端口，或与原始管理地址满足严格 `api.` 父子域关系的 Relay 才接受；同源可信最终页面来源作为本轮管理请求根地址但不覆盖持久化管理地址；Relay 探测隔离管理 Header、Cookie 和 Cookie Jar；邮箱首请求只发 `email/password`，400 不重试，只有 404/405 回退 `/auth/login`、401 凭据错误回退用户名；未确认单 Key 模型不进入路由，资源失败保留最近成功快照 | 已实现/待真实站点持续核验 | `service/upstream_site_adapters.go`、`service/upstream_site_test.go`、`service/upstream_site.go`；Sub2API `auth_handler.go`、all-api-hub `realSite/sub2api.ts` | 2026-10-03 |
| DEV-027 | Sub2API 页面声明外部 Relay | `api_base_url` 为空或页面使用独立 `custom_endpoints` Relay 时，Helper 只回传管理地址；服务端若仅依赖客户端 `relay_base_url`，可能无法区分未声明地址和真实页面配置 | Helper/服务端解析 `custom_endpoints` 与 `customEndpoints`，Capture 完成使用请求上下文匿名重读 `record.BaseURL` 页面并要求 Relay 规范化完全匹配页面声明；管理地址仍遵守同 Host/严格 `api.` 关系，Relay 请求隔离管理会话 | 已实现/指定站点已验收 | `service/platform_site_capture.go`、`service/upstream_site_adapters.go`、`service/upstream_site.go`、`service/upstream_site_test.go`；Sub2API 参考源与真实站点脱敏验收 | 2026-10-05 |
| DEV-028 | Sub2API 邮箱登录身份保存 | 认证流程完成后无条件把上游站点 `username` 覆盖到密码登录凭据，导致输入邮箱的渠道后续使用 `username` 登录严格邮箱接口并收到 `400 INVALID_REQUEST` | Sub2API 密码认证保留原始邮箱主体；上游 `username` 仅用于身份信息，非邮箱主体仍保存上游规范用户名；当前用户接口和登录响应回退路径统一处理；不新增数据库字段或迁移 | 已实现/待真实站点持续核查 | `service/platform_site_auth_flow.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go`、Sub2API `auth_handler.go` | 2026-10-13 |
| DEV-029 | 平台站点使用日志成本 | 平台站点上游用量日志和 NexusTok 消费日志没有请求级成本映射，管理员只能看到本地费用；将成本写入日志数据库会扩大 ClickHouse/独立日志库迁移范围 | 每条平台站点请求完成时只处理一次即时成本，响应阶段的已确认平台成本优先；Sub2API 读取普通用户 `/api/v1/usage`，仅 404/405 回退管理员接口；NewAPI 读取普通用户 `/api/log/self`，仅 404/405 回退 `/api/log/`。兼容 `X-Oneapi-Request-Id` 优先、标准 `X-Request-ID`/`X-Request-Id` 回退及 usage 记录 ID。精确 ID 空结果在 2.5 秒内最多补查三次，无 ID 时保持结算前后三秒唯一模型匹配；查询失败用倍率快照估算，缺少快照写 `0 estimated`。按渠道串行复用内存会话，15 分钟默认有效且不超过已知 Token 过期，认证失效才重认证，`AUTH_SESSION_ISSUANCE_LIMIT` 冷却 30 分钟。临时会话材料不写回密码凭据。每五分钟 SystemTask 重试最近未匹配窗口最多三轮，只有可靠匹配才允许真实成本覆盖估算；管理员查询将来源与安全诊断注入 `other.admin_info`，普通用户和 Token 接口不返回。仍不修改日志数据库、ClickHouse 或公开 API | 已实现，生产近期效果需持续观察 | `model/platform_site_usage_cost.go`、`service/platform_site_usage_cost.go`、`controller/system_task_handlers.go`、`service/http.go`、`relay/channel/api_request.go`、`service/upstream_site_adapters.go`、`controller/relay.go`、`controller/channel-test.go`、`controller/log.go`、`web/src/features/usage-logs/`、New API/Sub2API 本机参考源及生产只读统计 | 2026-12-27 |
| DEV-030 | 平台站点管理跳转与管理员余额 | 渠道行没有直接进入上游管理页面的入口，钱包只展示 NexusTok 用户自身额度和用量 | 平台站点状态返回经过服务端校验的 `management_url`，管理员从渠道行打开新标签页且不携带凭据；管理员 `/api/user/self` 按 NewAPI/Sub2API 平台账号汇总本地余额快照，禁用账号仍计入，不触发上游同步，普通用户不可见 | 已实现/待真实站点持续核查 | `service/upstream_site.go`、`controller/upstream_channel.go`、`model/platform_site_balance.go`、`controller/user.go`、`web/src/features/channels/`、`web/src/features/wallet/` | 2026-10-14 |
| DEV-031 | 平台站点请求成本关联与兜底原因 | Sub2API 忽略入站 `X-Client-Request-ID` 并自行生成 ID回传；NexusTok 曾发送无效关联 ID并保留本地值，同时普通 usage 查询仅读第一页，精确匹配漏失时持续估算 | 不发送伪客户端 ID；以响应 `X-Client-Request-ID` 为 Sub2API usage 权威 ID并规范化为 `client:<id>`；`/api/v1/usage` 按模型/日期分页到精确命中、越过三秒窗或查询上限；缺少响应 ID时才唯一模型/时间回退，有 ID未匹配时不模糊匹配；缺 ID与 ID未匹配分别显示安全原因，写入管理员 `other.admin_info`；NewAPI关联、会话与权限行为不变 | 已实现/待真实站点验收 | `service/http.go`、`service/platform_site_usage_cost.go`、`relay/channel/api_request.go`、`model/platform_site_usage_cost.go`、`web/src/features/usage-logs/components/log-cost-display.tsx`、Sub2API中间件与 usage handler 源码及回归测试 | 2026-10-16 |
| DEV-032 | 密钥健康状态的失败样本可观测性 | 失败样本的首字延迟固定为 0，且没有错误概括；管理接口只有成功数/延迟统计，无法从状态 Tooltip 核对导致失效的最近 5 条请求 | 失败请求按统一 `routing_key_id` 保存实际失败耗时/首字延迟和脱敏截断 `error_summary`；旧样本 JSON 缺少该字段时兼容读取；管理接口返回 `health_samples`，前端最多展示最新 5 条样本；不修改五样本判定、10 秒阈值或数据库结构 | 已实现 | `model/routing_key_health.go`、`service/upstream_key_usage.go`、`controller/relay.go`、`controller/channel-test.go`、`controller/channel.go`、`controller/upstream_channel.go`、`web/src/features/channels/`；SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 样本 TEXT JSON 写入/读取、旧格式读取和重复 AutoMigrate 均通过 | 2026-10-19 |
| DEV-033 | Docker Compose 自动更新 helper 配置可见性 | Compose 标签记录宿主 `working_dir`/`config_files`，但 helper 未挂载配置目录；helper 内 `lstat` 失败，任务无法进入 YAML 镜像替换；公共错误脱敏把 `docker-compose.yml` 误显示为 `***.yml` | Compose helper 创建前要求可解析的 Compose 元数据，将配置文件父目录去重后作为 Docker Engine `Mounts` 以相同绝对宿主路径 `rw` 挂载；不存在的源路径在创建 helper 时由 Engine 拒绝；应用容器可不直接看到宿主目录，helper 在挂载后验证文件类型并通过同目录临时文件原子替换/恢复；不增加数据库/Redis挂载，非 Compose 不增加挂载；错误显示本地 YAML 路径且敏感值仍脱敏 | 已实现；生产基本部署已验证，SystemTask 端到端待验收 | `service/system_update_docker.go`、`service/system_update.go`、`service/system_update_test.go` | 2026-10-19：全量 Go、service/模型/控制器/路由测试及前端 typecheck/lint/build 通过；生产 `v0.2.10` 健康、`/api/status` HTTP 200、Compose 校验通过，PostgreSQL/Redis 容器未重启；用隔离容器验证 Compose 目录读写和同目录重命名；未通过维护 UI 触发完整更新/回滚任务 |

### 3.2 2026-09-26 实现核对结果

本次对上述偏差进行代码与参考源复核：

- New API 2FA 通过短期认证流程承接，New API Passkey/WebAuthn 和安全证明仍为浏览器
  自动配置边界；
- New API Bundle 识别后严格校验结构，不完整响应不会回退为传统刷新；
- Sub2API 轮换响应缺少新 Refresh Token 或有效 `expires_in` 时不重放旧令牌，并把结果
  保存为需要重新认证/轮换不确定；
- 资源同步保存 `platform_site_*` 规范化资源表，按资源类型处理部分成功和安全验证，
  只有完整分页成功才标记缺失密钥；
- 资源查询和管理端资源面板只返回掩码/存在性、额度、模型和端点诊断，不返回完整密钥
  或认证 Token。

状态仍标记为“已实现/待上游验证”，因为本地自动化验证使用了脱敏的 HTTP fixture 和
本地数据库，未对所有上游部署版本逐一执行真实登录或安全证明流程。

### 3.3 2026-09-27 NewAPI 类平台偏差复核

**变更前**：现代 Dashboard Refresh 的真实请求契约与旧派生站点 Token 协议共用宽泛
解析；CookieJar 轮换值可能重复发送或没有持久化。资源接口的权限错误、安全验证和
分页失败也可能沿认证错误路径处理，影响旧密钥、模型能力和最近成功同步时间。

**变更后**：现代 Bundle 只要出现 Dashboard 结构标志就必须完整校验；刷新请求固定
携带 `new_api_refresh`、`X-Auth-Session` 和旧 Bearer Token，Set-Cookie 轮换值写回
加密凭据，只有确认旧凭据失效的 401 才可触发一次密码回退。`BaseURL` 保留管理路径
前缀，不盲目从 Relay 地址推断管理地址，兼容路径只在 404/405 回退。身份和余额成功
但 Token/Key/模型资源失败时，资源表记录状态并保留最近成功路由快照；管理员可见错误
只含脱敏 URL、状态、Content-Type、响应类别、阶段和回退标记。

本偏差仍标记“待真实站点持续核验”，因为当前测试使用脱敏 HTTP fixture，未复制或使用
参考项目的真实凭据、Cookie、Token、Refresh Token 或环境变量。

### 3.4 2026-09-27 平台站点代理出站复核

**变更前**：渠道代理只用于普通 Relay/其它出站路径，平台站点管理面认证和资源同步
没有读取渠道配置；渠道 4 即使保存了局域网代理，也会绕过代理直连上游。

**变更后**：后台同步以及密码 Auth Flow 的开始和二次验证都按 `channel_id` 获取渠道
代理。适配器只接收代理 Transport，平台站点会话继续拥有自己的 CookieJar、超时和
重定向安全策略。空代理保持原有直连行为；代理配置错误不会伪装成账号密码错误。真实
上游成功与否仍需在能访问渠道 4 局域网代理的运行网络中验收。

### 3.5 2026-09-27 NewAPI 旧版协议校准

**变更前**：当前适配器的 NewAPI Token 主路径曾使用 `p=0&size=100`，旧版
`service/upstreamaccount` 的 status、登录、self、groups、ratio、Token 和 Key 请求
顺序没有完整保留；批量 Key 的部分响应可能导致重复读取，账号级模型也可能被误解为
每个 Key 的能力。

**变更后**：NewAPI 主分页固定使用 `p=1&page_size=100`，密码登录只发送
`username/password`，`/api/status` 失败使用默认换算并单独记录 warning，
`/api/ratio_config` 为可选资源。批量 Key 只补偿缺失 ID，单条 POST 只有 404/405 才
GET 回退，掩码值视为不可用。Token 自身模型字段优先，账号级模型不复制给子密钥；
认证成功、完整分页和至少一个可用 Key/模型才构成父渠道成功条件。

该偏差标记为“已实现/待真实站点持续核验”：测试使用脱敏 HTTP fixture 和本地数据库，
没有读取或提交任何真实平台凭据；如果真实上游返回明确的凭据错误，仍保持
`credentials_invalid`，不能通过兼容路径绕过。

### 3.6 2026-09-30 脱敏 fixture 验收边界

本次没有使用真实平台账号、密码、Cookie、Token 或生产站点。验证范围限定为脱敏
`httptest`、SQLite、本机参考源码和现有单元测试，覆盖登录 envelope、账号/分组/用量/
Key 资源、必要的 Key 详情、无计费的 `/v1/models` 构造、路由关系和快照失败边界。
没有调用聊天、补全、图片、视频或其它产生费用的接口，也没有创建、删除或修改上游资源；
没有保存截图、网络捕获、响应文件或临时测试文件。

| 平台 | 脱敏资源结果 | 请求构造观察 | 失败语义核对 | 验收边界 |
| --- | --- | --- | --- | --- |
| New API | 脱敏分页、完整 Key 批量补偿、单条回退、模型字段优先和 `/v1/models` 构造通过 | 只允许单一 `/v1/models` 或 `/v1/chat/completions` 路径；Authorization 使用 fixture 完整 Key | 分页、权限和单 Key 模型失败保留旧快照，不触发错误 Key 缺失判定 | 未进行真实站点登录或生产请求 |
| Sub2API | 脱敏普通/Admin Key 分页、列表完整 Key 优先、详情补齐和 `/v1/models` 回退通过 | 管理地址与页面发现 Relay 地址分离，渠道根地址不重复 `/v1` | Refresh 不确定、step-up、权限和单 Key 模型失败保留旧快照 | 未进行真实站点登录或生产请求 |

上述结果仅作为本地自动化验证证据，不作为真实站点或 CI 外部网络验收结论。

### 3.7 2026-10-13 系统维护更新与数据备份恢复

**变更前**：维护页面由浏览器直接请求 GitHub Release，只能展示版本说明和客户端可见的
发布信息；后端没有统一的版本选择和更新任务。裸机使用 `.backup` 文件交换，Docker
使用稳定备份容器作为隐式回滚对象。

**变更后**：维护页面通过 Root 专属后端接口读取 GitHub Release，并由 `SystemTask`
执行更新、回滚和重启。后端使用约 20 分钟缓存，支持 `v` 前缀、预发布和构建元数据的
语义版本比较，按运行平台匹配发布资产，校验 HTTPS/GitHub 官方资产域名、文件大小和
SHA256 checksum；GitHub 404 转换为无已发布版本，不把原始响应体交给管理页面。源码或
开发构建、Windows 正在运行的二进制、缺少匹配资产或 checksum 的场景保持手动更新提示。

更新和回滚统一创建数据备份，覆盖 `/data`、日志、SQLite WAL/SHM 或 PostgreSQL/MySQL
逻辑导出；Docker 会在目标镜像拉取和 preflight 通过后创建备份，裸机在二进制替换前创建；
Redis 不作为恢复源。裸机从已发布 Release 下载目标版本二进制并校验 checksum，
使用临时文件完成原子替换，失败时恢复原可执行文件，不再创建或读取 `<executable>.backup`。

Docker 更新和回滚通过 Docker Engine socket 及独立 `system-update-helper` 执行，先拉取目标
镜像并完成无端口 preflight，再创建本次数据备份；备份失败不会停止正式容器、创建正式
staging 或修改 Compose。目标镜像由当前仓库和目标 Release 标签推导。Compose 模式原子
更新实际配置文件的目标服务 image。
候选容器使用唯一 preflight/staging/failed 名称；备份失败只清理 preflight，不停止正式
容器、不创建正式 staging、不修改 Compose。成功后删除 failed 和历史稳定 backup 容器，
只保留正式目标容器。只有运行实例已经改变且任务失败时才恢复本次数据备份；版本切换
前失败不恢复数据，恢复失败写入 `data_restore_failed` 并保留备份。
未挂载 Docker socket 时仅展示脱敏的手动命令提示。

本次不新增数据库字段或迁移；更新、回滚共用 `system_binary_update` ActiveKey，RootAuth、
管理审计、确认对话框和服务端校验仍然有效。管理响应、任务错误、日志、helper 参数和
手动 Docker 命令不得包含 `SESSION_SECRET`、数据库 DSN、Redis 连接串、Cookie、Token、
Admin Key 或完整上游 Key。2026-09-30 尚未执行真实生产 Docker 容器切换；2026-10-02
已通过手动 Compose 完成生产切换，应用内 Docker 自更新端口预检边界见 3.9。
source/development build 也不承诺从维护页面自动替换。

### 3.8 2026-10-01 Sub2API 登录服务条款兼容

**变更前**：Sub2API 账号密码登录没有读取公开条款设置，2FA 不重新读取条款版本；
条款拒绝可能被当作凭据错误或安全验证错误，且后台同步没有专用认证状态。New API
是否发送同名字段也没有在偏差记录中明确。

**变更后**：NexusTok 只对 Sub2API 密码登录使用当前已校验的管理地址、渠道代理、
CookieJar、超时和重定向策略读取 `GET /api/v1/settings/public`。只有
`login_agreement_enabled=true` 且 `login_agreement_revision` 非空时，才向每个登录
候选请求增加 `agreed_revision`；接口不可用或格式不符合预期时回退旧协议。2FA 前重新
读取最新 revision。条款 marker 优先归类为 `login_agreement_required`，不触发主体
回退，不归类为 `credentials_invalid` 或 `secure_verification_required`。同步失败写入
`sync_status=failed`、`auth_status=login_agreement_required`、脱敏原因和连续失败次数，
并保留最近成功快照。

本次不发送 `not_in_cn_confirmed`，不接受客户端条款版本，不在 NexusTok 持久化“已同意”
记录；New API 不读取 `/api/v1/settings/public`，不发送 `agreed_revision` 或
`not_in_cn_confirmed`。如果上游仍需要参考源未确认的其它字段，系统保持明确的条款错误，
提示检查上游配置或使用浏览器采集登录态。本次不新增数据库表、字段或迁移。

### 3.9 2026-10-02 Docker 自动更新端口占用修复

**变更前**：Docker 自更新流程把当前容器的 `PortBindings` 原样复制到 staging 容器，并在
旧容器仍运行时直接启动 staging。Compose 默认部署的旧容器已经发布宿主 `3030`，因此新
staging 在 Docker 网络编程阶段可能返回 `port is already allocated`，应用内更新无法完成。

**变更后**：bridge/Compose 网络先创建不发布宿主端口、移除 Compose 服务标签和网络别名的
preflight 容器完成探活，通过后删除 preflight，再创建保留原始端口、网络别名、重启策略和
Compose 标签的正式容器。正式容器只在旧容器停止并改名后启动；启动或探活失败会移除候选、
恢复并重启旧容器，稳定 backup 不被覆盖。`host` 和 `container:<id>` 网络无法安全并行
preflight，按停旧后启动正式容器的降级路径执行。错误文本继续脱敏，不写入数据库 DSN、
Redis 密码、Cookie、Token、API Key 或完整环境变量值。本次不新增数据库表、字段或迁移。

### 3.10 2026-10-02 平台站点认证与 Capture 会话边界

**变更前**：后台同步和自动配置共用“已有登录态可继续使用”的宽泛描述，无法从文档
直接判断密码同步是否会复用历史凭据，也无法判断资源失败时的会话清理、快照回退和
浏览器会话所有权。

**变更后**：代码事实已经区分三种边界：密码同步创建的临时会话由适配器 Cleanup
尽力清理；Access Token、Admin Key、Cookie 和浏览器 Capture 登录态不由后台注销；
资源、分页或快照写库失败不会因清理错误覆盖最近成功快照。Capture 记录在
`ResolvePlatformSiteCapture` 后由 Redis/内存 claim 独占，保存成功后删除并释放，
保存链路中途失败释放 claim。该记录仍不增加数据库字段；真实最低版本数据库和真实
上游注销结果保持“待持续核验”，不能由本地单元测试推断完成。

### 3.11 2026-10-03 认证流程保存与 NewAPI 密码加密

**变更前**：账号密码 Auth Flow 成功后，前端仍可能将用户名和密码一并提交；控制器
在解析一次性流程前将用户名判为手动凭据冲突。NewAPI 新版站点的密码加密路由也未被
同步客户端实现，容易在加密开启的真实站点上直接发送不兼容的明文登录请求。

**变更后**：有 `platform_site_auth_flow_id` 时，前端只提交流程 ID、平台、站点地址、
认证方式和金额配置；控制器允许旧客户端仅残留用户名，但拒绝密码、User ID、Access/
Refresh Token、Cookie、Session ID、Admin Key 和 Capture ID，并以流程解析结果覆盖
客户端身份。没有流程 ID 的新建账号密码渠道和编辑空密码合并逻辑保持不变。

NewAPI 登录先读取 `/api/user/login/encryption-key`，启用加密时短密码使用
RSA-OAEP-SHA256，长密码使用 `v2` AES-GCM 信封；明确 404/405 才允许明文回退，其它
网络、权限、5xx 或无效配置均直接失败。Sub2API 继续邮箱优先，仅在明确凭据错误或
401 后回退用户名。此偏差仍标记“待真实站点持续核验”，本次只使用脱敏 fixture 和
本机参考源，未使用真实账号、密码、Token、Cookie 或完整上游响应。

### 3.12 2026-10-04 Capture Helper 等待登录与旧版页面兼容

**变更前**：Helper 在 DOM/SPA 登录态形成前立即执行候选读取，暂时未登录会被转换成
完成接口错误；NewAPI `uid + Cookie` 页面没有稳定的 `New-Api-User` 头兼容，Sub2API
Session Restore 没有覆盖旧版 IndexedDB 客户端 ID。

**变更后**：Helper `1.7.0` 在 DOM 就绪后运行，候选失败只进入脱敏等待和自动/手动
重试；只有会话硬错误或已验证的登录态才调用完成接口。NewAPI 从 `uid`、页面状态、
用户对象和 JWT 解析数字用户 ID，并用 `New-Api-User + Cookie` 验证 `/api/user/self`，
验证成功后再通过 `/api/user/token` 获取可保存 Token。Sub2API 读取
`sub2api-auth-coordination/values/sub2api_auth_client_id`，发送
`X-Sub2API-Auth-Client` 进行 Session Restore，并在 `/api/v1/auth/me` 成功后提交。
同源脚本路径发现仅用于兼容部署前缀，不扩大跨站请求范围。
Helper 同时合并可见与 `GM_cookie` 的当前站点 Cookie，提交时删除完整 `auth_user`，
并保持 handoff 提供的管理地址路径。

无扩展页面桥接已作为同一采集核心的传输路径接入。桥接脚本不包含 Capture Secret，
优先读取当前页面 handoff；若登录重定向导致参数丢失，则向活动 opener 请求一次性
handoff。管理页只在窗口、Origin 和 Capture ID 匹配时响应并完成同源回调。由于浏览器
拒绝跨源 `javascript:` 导航，管理页先获取脚本并复制不含敏感值的短启动片段；片段在
上游页面上下文请求脚本后再注入执行。不绕过上游 Turnstile/WAF，也不伪造当前用户验证
成功。

该项记录在 2026-10-04 的代码状态为“已实现，真实站点验收待完成”：当时本地定向
Go/Node 语法测试和参考源静态核对已通过，但浏览器环境的 Cloudflare Turnstile 挑战
失败，尚未形成真实登录态。2026-10-05 的后续 `custom_endpoints` 修复已完成独立
隔离浏览器验收；系统仍不绕过人机验证，也不伪造完成结果。

### 3.13 2026-10-05 旧版浏览器采集路径迁移

**变更前**：旧版浏览器采集会从页面同源 JavaScript 和运行时页面配置中发现真实 API
路径，并结合反向代理前缀尝试登录态验证；当前 Capture Helper 的 Dashboard Refresh、
Sub2API Refresh 和 Session Restore 仍有部分固定路径，带 `/base` 等部署前缀的站点可能
在当前页面上无法找到实际路由。旧版的采集逻辑也没有迁移到当前的 Capture Session 和
加密凭据保存边界中。

**变更后**：当前 `PlatformSiteCapture` 将旧版浏览器采集顺序迁移到现有架构。NewAPI
Dashboard Refresh 继续发送页面 Origin、Cookie、Bearer 和数字 `New-Api-User`，并对
`/api/user/auth/refresh` 使用固定路径、同源脚本发现和反向代理前缀候选；Sub2API
Refresh 支持 `/api/v1/auth/refresh`、`/api/auth/refresh`、`/auth/refresh` 及同源发现，
只有明确存在 Refresh Token 且需要恢复时才调用，并在响应没有 Access Token 时继续尝试
下一候选路径。Session Restore 读取 localStorage/cookie 与 IndexedDB
`sub2api-auth-coordination/values/sub2api_auth_client_id`，携带
`X-Sub2API-Auth-Client`，完成后仍通过 `auth/me` 验证。

API 前缀从 Capture handoff、页面配置、当前页面和同源资源共同推导；`/api` 或 `/api/v1`
后缀会先剥离，保留反向代理子路径并避免重复拼接。上述兼容只扩大当前站点的同源候选
发现，不放宽严格 Host 关系、Origin、Capture Secret、Install Token、Helper Version、
用户/渠道绑定、一次性 claim、加密 `PlatformSiteCredential` 或桥接来源校验。该项只
关闭浏览器采集路径兼容缺口，不恢复旧版完整 `upstreamaccount` 账号池、Preview 或
`ChannelAccount` 同步链路；浏览器采集登录态仍不参与后台密码同步 Cleanup，资源失败仍
保留最近成功快照。

### 3.14 2026-10-05 Sub2API 页面声明外部 Relay 与真实验收

**变更前**：`DEV-026` 已覆盖最终页面和相对地址，但没有完整覆盖
`api_base_url` 为空、`custom_endpoints` 指向独立 Relay 的 Sub2API 定制站点。Helper
可能无法回传模型地址，完成接口也缺少“页面公开声明必须由服务端匿名复核”的独立边界。

**变更后**：Helper 和服务端都以结构化配置优先读取
`custom_endpoints`/`customEndpoints`，支持绝对/相对端点和最终页面解析；服务端完成
校验时重新匿名获取 `record.BaseURL`，只有页面声明与回传 Relay 完全规范化匹配才通过。
管理地址仍只接受同 Host 或严格 `api.` 父子 Host，不能以同注册域名、客户端自报来源、
协议/端口变化或管理 Cookie 绕过。平台账号管理地址、Relay 地址和渠道 Relay 根地址
分别保存；Relay 只用于单 Key 模型探测和转发，禁止传播管理会话头。

指定站点的脱敏验收结果为：Capture Session 完成，管理地址和独立 Relay 正确拆分；
渠道启用，读取到 7 条上游 Key，7 条 `ModelsSynced=true`。资源状态同时保留
`keys=partial`、`models=stale` 和 `using_snapshot=true`，证明部分资源失败不会清空
最近成功能力。浏览器采集凭据继续使用现有加密结构，不参与后台密码同步 Cleanup，
且未在代码、日志、文档或提交中写入账号、密码、Token、Cookie 或完整 Key。

### 3.15 2026-10-05 Sub2API Access Token 优先与旧 Refresh Token

**变更前**：浏览器 Capture 同时保存 Access Token 和 Refresh Token 时，适配器可能
无条件调用 Refresh。旧 Refresh Token 失效会遮蔽仍有效的 Access Token，造成真实
Sub2API 站点认证和资源同步失败。

**变更后**：Sub2API 有 Access Token 时先调用当前用户接口，只有明确 HTTP 401 且同时
存在 Refresh Token 才刷新；只有 Refresh Token 时直接刷新，刷新后重新调用兼容的
`auth/me` 接口，并保存轮换后的令牌和过期时间。非 401、网络、WAF 和权限错误不触发
Refresh。该偏差已通过适配器回归测试和指定站点脱敏验收关闭；管理/Relay 地址拆分、
  `custom_endpoints` 匿名复核、`partial/stale` 快照保护、Capture Session 加密保存、
  浏览器 Cleanup 隔离和旧版账号池不恢复的边界保持不变。

### 3.16 2026-10-05 Sub2API 标量过期时间与 Session Restore 误触发

**变更前**：`token_expires_at` 以 JSON 数字保存时，Capture Helper 的对象字段读取
会丢失过期时间；没有 `sub2api_auth_client_id` 或同源 `session/restore` 路由时，
恢复分支仍可能发出空请求，诊断无法区分“未具备恢复条件”和“恢复失败”。

**变更后**：`readNamed` 支持对象、数字、布尔值和字符串 JSON，过期时间统一归一化；
Browser Session Restore 需要同时满足 Client ID 存在和同源路由发现，缺少条件时只记
录脱敏 `not_attempted`。该偏差已由 `service/upstream_site_test.go` 和指定站点脱敏
浏览器验收覆盖；Access Token、Refresh Token、管理/Relay 拆分、加密凭据、一次性
claim、最近成功快照和浏览器 Cleanup 隔离保持不变。

### 3.17 2026-10-05 Sub2API Cookie Client ID 与页面配置包裹

**变更前**：`DEV-026` 的恢复材料描述未包含 Cookie Client ID；页面配置通过
`JSON.parse("...")` 或有限 `data`/`config` 包裹时，Helper 与服务端解析边界不一致。

**变更后**：Helper 只按精确名称读取 `sub2api_auth_client_id` Cookie，并在同源
`session/restore` 路由发现后携带它；服务端以 `common.Unmarshal` 解码受限的
JSON.parse/转义配置，Helper 只递归有限命名包裹字段。hash Token 仅回传脱敏存在性，
不保存 Cookie、Token、完整 `auth_user` 或页面响应。Capture Session、整体加密凭据、
一次性 claim、管理/Relay 分离、浏览器 Cleanup 隔离和最近成功快照保持不变。

### 3.18 2026-10-05 Sub2API CSP nonce 页面桥接

**变更前**：无扩展桥接收到 `bridge.js` 后立即插入内联脚本；在
`tk.shour.bond` 的动态 CSP nonce 尚未出现在页面脚本节点时，浏览器拦截脚本执行，
handoff 参数保留，Capture Session 无法完成。该问题与 Sub2API `auth_token`、
`auth/me`、`custom_endpoints` 或 Relay 资源逻辑无关。

**变更后**：桥接片段按脚本 nonce、`HTMLScriptElement.nonce` 和 nonce 属性查找页面
提供的授权值；缺失时等待 DOM ready、脚本节点变化和有限重试，超时通过活动窗口、
Origin、Capture ID 校验后的失败消息反馈，不执行无 nonce 内联脚本。管理页不调用
完成接口、不设置完成占用，也不清理有效会话。该偏差的代码和前端回归测试已完成；
真实浏览器需使用新 Capture Session 验证动态 nonce 暴露时序。管理地址仍为
`https://tk.shour.bond`，Relay 仍由页面声明的 `https://api-image.shour.bond`
提供；Capture Session、整体加密凭据、一次性 claim、资源失败最近成功快照、浏览器
Cleanup 隔离和不恢复旧版账号池同步的边界不变。

### 3.19 2026-10-12 Docker helper 异常清理与正式容器名边界

**变更前**：Docker helper 在 `model.InitDB()` 失败时尚未进入
`RunSystemUpdateDockerHelper`，异常退出可能留下 helper 容器；此时数据库句柄可能为
nil，退出 defer 调用 `CloseDB()` 会再次触发空指针。更新器从
`nexustok.backup` 等非正式容器继续派生生命周期名称时，还可能产生
`nexustok.backup.backup`。

**变更后**：helper 启动入口在数据库初始化前注册基于 Docker socket 的自清理；
`closeDB(nil)` 和 `CloseDB()` 对空主库/日志库安全返回。更新与回滚将当前名称归一为
正式服务基名，并拒绝从 backup、staging、preflight、failed 或 helper 容器继续执行；
临时容器只参与切换和失败恢复，成功后不保留稳定 backup 容器。数据备份放在宿主机映射的
数据目录或 `SYSTEM_UPDATE_BACKUP_DIR`，不修改数据库 Schema、业务数据、Docker 数据卷
或日志卷。

### 3.20 2026-10-13 密钥自动恢复测试

**变更前**：失效或自动禁用密钥没有统一的密钥级恢复任务，平台站点子密钥和普通多密钥
的健康样本恢复依赖真实请求、渠道级测试或人工启用；前端也无法看到恢复阶段。

**变更后**：新增 `routing_key_recovery` 系统任务，覆盖统一 `routing_key_id` 的普通
多密钥和平台站点子密钥。首次失败按 30 分钟重试，首次成功后额外执行 5 次确认，
每次间隔 5 分钟；确认失败不中断本轮。恢复测试只写入 `routing_key_healths`，不新增
独立恢复判定，手动禁用永远排除，Redis 不参与。后端响应和前端管理界面展示恢复阶段、
确认进度和下次测试时间；健康恢复为可路由后才清理 `auto_disabled` 并重算父渠道状态。
本次使用 SQLite 定向模型/控制器测试和前端组件测试验证；MySQL/PostgreSQL 真实迁移
矩阵尚未在本工作区执行，不能据此声明三数据库实测完成。

验证：`model/main_test.go` 覆盖 nil、共享数据库和独立数据库关闭；`service/system_update_test.go`
覆盖正式容器名归一、helper 自清理、数据备份和目标版本切换；现有 Docker 更新/回滚/helper
定向测试继续通过。

### 3.21 2026-10-14 平台站点管理跳转与钱包余额

**变更前**：管理员只能在渠道编辑或同步状态中查看平台站点，渠道行没有直接进入上游
管理页面的入口；钱包没有平台账号共享余额统计。

**变更后**：平台站点状态响应增加服务端生成的 `management_url`。只允许 HTTP/HTTPS，
拒绝用户信息、查询参数、片段、无效地址和未知平台；Sub2API 使用 `/admin/dashboard`，
NewAPI 使用 `/dashboard`，已存在管理路径时不重复拼接。前端仅向管理员和超级管理员
展示新标签页跳转，并使用 `noopener,noreferrer`，不发送凭据。

管理员钱包通过 `PlatformSiteAccount` 的本地快照汇总 NewAPI/Sub2API 账号，一账号一份，
包括手动禁用、自动禁用和保留旧快照的同步失败账号，不按子密钥重复累加。异常余额被
安全忽略，账号数量和最新同步时间仍按配置记录；普通用户、API Token 和非管理员上下文
不返回该字段。该功能不新增数据库 Schema、迁移或上游认证数据暴露。

### 3.22 2026-12-24 已修复密钥恢复标记残留及自动选模不匹配

**变更前** 健康窗口和恢复计划分别推进，手动测试达到正常后仍可能显示探测标记，
确认任务还会继续执行。自动任务沿用父渠道默认模型，子密钥不支持时本地校验即失败，
错误摘要中的 500 容易被误读为上游故障。

**变更后** 同一密钥的窗口正常时同步清除计划，扫描时清理已启用且正常的遗留计划。
平台站点按子密钥有效模型选模并复核原密钥。无匹配模型和本地计价失败计入跳过。
手动测试结束后刷新该站点的子密钥查询。此项已通过三库验证、模拟上游请求和组件交互测试。

### 3.23 2026-12-26 已修复零优先级密钥随渠道优先级分档

**变更前** 普通密钥与平台子密钥在优先级为 `0` 时仍参与渠道优先级计算。
例如，渠道优先级为 `9` 和 `-1` 时，零优先级密钥分属 `900` 和 `-100` 两档。

**变更后** `model/upstream_routing.go` 的两类候选共用 `effectiveRoutingKeyPriority`。
零优先级密钥统一进入 `0` 档，原有权重规则在该档内生效。三库回归验证了混合候选按
`903 → 0 → -1` 选档，缓存回归也验证了平台子密钥的有效优先级。

## 4. 维护规则

新发现偏差必须先确认“预期来源”与“代码实际行为”都能引用，再新增编号。代码修复时在同一功能提交中：

1. 更新对应架构文档和能力矩阵；
2. 在本表把原记录改为“已实现”或补充新的实际差异；
3. 写入实际日期和变更前/变更后；
4. 运行最小必要验证，并在变更记录或提交说明中留下依据。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-26 | 关闭 3.23 | 提升渠道优先级会同时提升零优先级密钥 | 仅优先级为 1～99 的密钥计入渠道优先级 | 自动调度和重试 | `model/upstream_channel_test.go` 三库与缓存回归 |
| 2026-12-24 | 关闭 3.22 | 恢复提示滞留，父渠道选模造成误报 | 正常即退出，恢复模型按子密钥筛选 | 恢复测试与管理端状态 | 三库回归、模拟上游及前端渠道测试 |
| 2026-09-25 | 初次建立 | 仓库中没有统一功能原理基线 | 登记路由显式未实现、Adaptor 局部未实现、AIProxyLibrary 工厂缺口和 Responses 入口差异，并区分待核查项 | Relay 路由、Adaptor 工厂、插件协议和后续维护流程 | `router/relay-router.go`、`common/api_type.go`、`relay/relay_adaptor.go`、`relay/channel/` 静态核对 |
| 2026-09-26 | 平台站点认证与资源偏差登记 | 平台站点 2FA、现代 Session Bundle、Refresh Token 轮换和安全验证失败回退没有单独记录 | 新增 New API 2FA/Bundle、Sub2API 轮换、管理员 step-up 和资源级失败偏差记录 | 平台站点认证、同步、资源面板 | 参考项目路由和本项目适配器静态核对 |
| 2026-09-26 | 渠道 2、4、5 同步回归核对 | 响应诊断、登录 DTO 和失败快照回退与当前参考源及真实站点表现不一致 | 完成脱敏响应分类、固定登录字段、404/405 回退边界和快照保留回归；安全验证仍需人工浏览器承接 | 平台站点登录、同步失败、管理员诊断 | `service/upstream_site_test.go`；Sub2API/New API/all-api-hub 本机源码；MCP 脱敏观察 |
| 2026-09-27 | NewAPI 类平台 Dashboard 会话与资源状态偏差 | Refresh Cookie/Session ID/Bundle、管理地址边界和资源权限失败语义未在偏差表中单独登记 | 新增 DEV-016，明确 CookieJar 优先级、现代 Bundle 严格校验、401 密码回退限制、资源快照保留和真实站点待核查范围 | NewAPI 派生平台认证、密钥/模型同步、管理员诊断和路由回退 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go`、本机参考源静态核对 |
| 2026-09-27 | 平台站点渠道代理偏差关闭 | 平台站点管理请求未应用渠道代理，导致代理网络和直连网络行为不一致 | 新增 DEV-017 并完成代码、代理/CookieJar/Auth Flow 回归；保留真实上游站点待核验状态，不把本地网络限制当作代码失败 | NewAPI/Sub2API 管理面、渠道 4/5 同步与管理员诊断 | `service/upstream_site.go`、`service/platform_site_auth_flow.go`、`service/upstream_site_test.go`、渠道代理 fixture |
| 2026-09-29 | 旧版与当前平台站点资源差异登记 | 偏差表已有认证、刷新、代理和失败回退记录，但没有单独登记数据模型、父渠道额度写入、Sub2API 平台窗口额度、账号级模型和分页上限差异 | 新增 DEV-018 至 DEV-022，明确当前实现与旧版/参考平台的事实差异；已修复的旧版协议偏差继续保持“已实现/待真实站点持续核验”，不把静态核对写成真实站点验证 | 平台站点资源模型、额度、Key 生命周期、模型能力和缺失判定 | `docs/platform-site-resource-acquisition-comparison.md`、`service/upstream_site.go`、`service/upstream_site_adapters.go`、`model/upstream_channel.go`、本机参考源静态核对 |
| 2026-09-30 | 旧版资源同步迁移与真实站点黑盒验收 | New API/Sub2API 三类 Key 资源仍受 100 页上限影响，偏差表未记录迁移后的容量边界和真实站点只读结果 | 三类 Key 资源独立恢复最多 1000 页；补充 New API 11 条 Key/32 个聚合模型、Sub2API 10 条 Key/18 个聚合模型的脱敏验收结果，并明确部分 `/v1/models` 的 HTTP 403 只进入安全验证、partial 或 stale 快照状态 | 平台站点分页、完整 Key 读取、模型能力、资源快照和安全交付 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go`、隔离浏览器 DevTools MCP；未调用计费接口 |
| 2026-09-30 | 系统维护更新与可重复回滚 | 维护页直连 GitHub，只能查看 Release；没有 Root 后端更新、回滚、重启任务，旧版回滚会消耗唯一 `.backup` | 增加 RootAuth 后端版本检查、SystemTask 更新、回滚、重启、GitHub 缓存与 checksum 校验；裸机和 Docker 均使用稳定备份交换并支持重复回滚；失败时恢复原状态并记录脱敏终态 | 维护页面、Root 管理、系统任务、裸机文件、Docker helper、管理审计和错误日志 | `controller/system_update.go`、`service/system_update.go`、`service/system_update_docker.go`、`model/system_task.go`、前端维护测试；SQLite、MySQL 8.2.0、PostgreSQL 15.19 系统任务兼容性用例通过；未单独验证最低版本和真实生产 Docker 切换 |
| 2026-10-01 | Sub2API 登录服务条款兼容 | 条款设置、revision、2FA 延迟检查、条款专用状态和 New API 字段隔离未在偏差表中记录 | 增加可选 `agreed_revision`、设置接口故障旧协议回退、2FA 最新 revision、独立条款错误分类、`login_agreement_required` 状态和最近成功快照保留；不发送 `not_in_cn_confirmed`，不新增数据库结构 | Sub2API 密码认证、Auth Flow、后台同步、前端资源状态和安全诊断 | `service/upstream_site*.go`、`service/platform_site_auth_flow.go`、`model/upstream_channel.go`、`controller/upstream_channel.go`、前端类型/面板、脱敏回归测试；OWASP ASVS 5.0.0 与 Authentication/Session Management/Logging/SSRF Cheat Sheet |
| 2026-10-02 | Docker 自动更新端口占用修复 | staging 容器带原始宿主端口并在旧容器运行时启动，Compose 默认 `3030` 端口会冲突 | bridge/Compose 网络先无端口 preflight 探活，再停旧启动保留原端口的正式容器；失败恢复旧容器并保留 backup，`host`/`container:<id>` 网络受控降级 | Docker 自动更新、系统任务失败终态和维护页错误展示 | `service/system_update_docker.go`、`service/system_update_test.go`；定向 Docker 更新测试通过，不新增数据库迁移 |
| 2026-10-02 | 平台站点密码会话与自动配置 | 密码同步历史登录态复用、精确注销、Capture 并发消费和浏览器会话所有权未集中记录 | 密码同步直接登录并清理本轮会话；NewAPI/Sup2API 仅执行各自精确注销；资源失败保留快照；自动配置完成验证、加密保存和一次性 claim 消费，旧手动凭据仍可读但不再有新版录入入口 | 平台站点认证、同步、Capture Helper、缓存和前端表单 | `service/upstream_site*.go`、`service/platform_site_capture.go`、`pkg/cachex/hybrid_cache.go`、`controller/channel.go`、前端平台站点组件、定向测试 |
| 2026-10-03 | Sub2API Relay 地址与登录请求兼容 | 重定向页面的相对 Relay 地址、独立 Relay 域名和严格登录 DTO 的失败边界未集中登记 | 使用最终 HTML URL 解析相对地址；页面明确声明且与最终页面或原始管理地址同协议/主机/有效端口的 Relay 才接受；邮箱首请求严格 `email/password`，400 不回退，只有 404/405 回退路由、401 凭据错误回退主体；资源失败保留最近成功快照 | Sub2API 管理/Relay 地址、认证、Key 能力、资源同步和路由候选 | `service/upstream_site_adapters.go`、`service/upstream_site_test.go`、Sub2API 参考源 `auth_handler.go`、all-api-hub 真实站点辅助实现和脱敏 fixture |
| 2026-10-04 | Sub2API 单 Key 模型探测受上游资源条件影响 | 管理面认证、Key 列表和额度读取成功，但所有单 Key `/v1/models` 因 `INSUFFICIENT_BALANCE`、`GROUP_DISABLED` 等条件失败时，父渠道会被整体判定为资源失败；历史模型快照无法通过刷新继续使用 | 已有历史成功快照时，允许管理资源更新并把 Key/模型资源分别记录为 `partial`/`stale`，保留旧 Key 能力和路由候选；没有历史快照时仍不允许未确认模型进入路由；不把模型广场或分组目录冒充单 Key 能力，也不标记凭据失效 | Sub2API 渠道刷新、资源快照、Key 能力和路由回退 | `service/upstream_site.go`、`service/upstream_site_test.go`、本地脱敏上游诊断；真实上游响应正文和凭据未写入仓库 |
| 2026-10-05 | 旧版浏览器自动采集路径迁移 | Capture Helper 的 NewAPI Dashboard Refresh、Sub2API Refresh/Session Restore 仍有固定 API 路径，反向代理子路径和同源脚本路由发现未覆盖全部采集分支；旧版账号池同步边界与当前 Capture 架构容易混淆 | 使用 `expandedAPIPaths` 统一合并固定候选、页面/配置 API 前缀、同源 JavaScript 和性能资源发现；NewAPI 保留 Origin、Cookie、数字 `New-Api-User` 与仅 Bearer 兼容，Sub2API 保留 `auth/me` 验证、IndexedDB Client ID、Session Restore 和 Refresh Token 轮换；只更新浏览器登录态采集，不恢复旧版账号池、Preview、`ChannelAccount` 或密码同步 Cleanup，继续保留加密凭据、一次性 claim、严格 Host 关系和最近成功快照 | Capture Helper、Capture Bridge、NewAPI/Sub2API 浏览器登录态、反向代理部署 | `service/platform_site_capture.go`、`service/upstream_site_test.go`、旧版 `service/upstreamaccount/capture.go`、本机 New API/Sub2API/all-api-hub 参考源 |

## 2026-12-26 管理员使用日志成本汇总

**变更前** DEV-029 只覆盖单行成本，统计也没有使用列表的请求 ID 筛选条件。

**变更后** 管理员 /api/log/stat 对全部筛选结果汇总请求级成本。列表与统计共用请求 ID、上游请求 ID 等过滤条件。仅本人 /api/log/self/stat 继续只返回用量、RPM、TPM。

## 2026-12-26 模型自动同步与资料覆盖范围

**变更前** 模型编辑提示没有自动同步，管理端也没有周期配置。表达式文档沿用旧名称 `ModelBillingMode` 和 `ModelBillingExpr`。

**变更后** 已实现两个可独立启用的主节点任务，模型编辑提示及系统设置已同步，表达式文档改用实际选项名。资料和价格的目录覆盖范围独立。缺少匹配时保留原值，任务成功可包含跳过项。自动价格按配置版本保护人工改价，相同值的人工输入无法从配置版本中识别。验证入口为 `TestModelAutoSyncDatabaseMatrix` 和 `model-auto-sync-section.test.tsx`。

## 2026-12-26 本人用量按账号归属统计

**变更前** 本人用量和速率按用户名过滤，改名会漏掉历史记录。

**变更后** GET `/api/log/self/stat` 经 `UserAuth` 后由 `LogFilter.ForUser` 使用登录账号 ID，忽略外部用户名和用户 ID，拒绝无效身份。用量统计所选时段内的消费，RPM、TPM 统计最近 60 秒。管理员 `/api/log/stat` 仍支持用户名检索，成本仅对 root 开放。

## 2026-12-26 模型广场与管理看板的分组范围

**变更前** 共享模型只检查是否存在可用分组，广场性能汇总与管理看板共用全站数据。公开分组接口访问用户表。

**变更后** GET `/api/pricing` 和 `/api/perf-metrics`（含 `/summary`）先禁止缓存，再按原导航权限取得登录分组，逐项筛选分组，保留价格中的 `all`。匿名 `/api/user/groups` 跳过用户查询。全站汇总单独使用 GET `/api/data/perf-metrics/summary?hours=24`，经 `DisableCache`、`AdminAuth` 后查询，管理看板使用独立缓存键。该接口不新增 Relay 能力。

## 2026-12-26 异步任务满进度与终态

**变更前** 进度先到 100% 会使任务脱离轮询和超时扫描。

**变更后** 宿主的任务存在性检查、轮询和超时查询统一按状态索引区间排除 SUCCESS 和 FAILURE。100% 的非终态任务仍需取得终态，超时条件仍为提交时间严格早于截止时间。插件接口、租约、CAS 与结算规则不变。

## 2026-12-26 渠道标签与缓存重建

**变更前** 批量改标签后从事务外回读，能力表可能保留旧标签。缓存预建和填充分组处理空格的方式不同，读取失败还可能发布空路由。

**变更后** 同事务回读并重建能力。新增、重建能力及内存路由统一去掉空白与重复分组。内存分组按已启用渠道建表，不再为分组读取全量能力表。加载渠道或有效平台列表返回错误时保留上一版缓存。平台可用性和密钥模型过滤、零优先级同档及权重保持原规则。

## 2026-12-26 订阅退款原子性与超额结算

**变更前** 退款事务内另开连接返还额度可能与幂等标记分开提交。已交付请求补扣超过剩余额度时整笔补扣失败。

**变更后** 锁定预扣记录与订阅，额度退回和 refunded 标记同事务提交。预留仍严格拒绝超额，先按剩余额度做整数边界检查。BillingSession 和异步任务结算扣至订阅上限，系统日志记录未覆盖差额，不自动从钱包补收。订阅日志按实际差额，令牌和用量仍按完整消费。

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

## 2026-12-26 同步两项上游压缩库更新并校正依赖清单

**变更前** 服务使用 Brotli 1.2.0 和 klauspost/compress 1.18.7，许可清单的版本和条目未跟上模块依赖。

**变更后** 服务依赖对齐 Brotli 1.2.7 和 klauspost/compress 1.20.2，更新校验和及许可清单。未变更提供商能力。

## 2026-12-26 隔离透传重试的读取位置并避免提前关闭上传请求体

**变更前** 可重放请求在首次发送时共用存储游标，另一次发送可能从中间开始。收到上游响应头就关闭请求体，可能中断仍在发送的数据。

**变更后** 普通请求、表单、任务与即梦在发送可重放内容时分别打开独立游标，传输层负责发送后关闭，发送前失败释放对应游标。共享存储由调用方管理，保留 HTTP/2 重放能力，未更改重试次数或候选排序。

## 2026-12-26 区分限流期间客户端主动断开与 Redis 故障

**变更前** Redis 限流过程中即使客户端已经断开也会记为 500，干扰服务错误统计。

**变更后** IP 与用户固定窗口仅在操作和请求上下文同时取消时终止并记录 499。超时与 Redis 故障仍记录错误并阻断请求，超限仍为 429。未修改限流阈值或管理员豁免。

## 2026-12-26 修正 Veo 视频数量参数并统一 Vidu 结果和产物地址

**变更前** Google Veo 写入 numberOfVideos，可能与 metadata 中的数量冲突。Vidu 的结果和下载仅识别原视频地址。

**变更后** 内置 Google Veo 删除旧数量参数并固定 sampleCount 为 1。内置 Vidu 的结果和下载优先选取非空 watermarked_url，缺失或空白时回退到 url。两个内置插件版本均为 1.0.3，不覆盖自定义插件。

## 2026-12-26 补齐协议提示翻译并区分日志的时间和耗时

**变更前** 登录注册页保留英文协议提示，部分合规提示混用外语，俄语和越南语使用日志的时间和耗时同名。

**变更后** 协议提示、链接及连接词均由 i18next 翻译，合规提示指明超级管理员，七种语言的日志时间和耗时各有独立标题。仅调整显示，不改变登录和授权流程。

## 2026-12-26 修正风险确认框输入、价格同步分页和后台表格显示

**变更前** 风险确认框可能漏掉输入法最后一字，价格刷新会跳回首页，订阅表格在抽屉中受挤压，部分厂商名撞上翻译词条时显示错误。

**变更后** 单段和分段确认框均在组合结束及失焦时更新文本，保留逐段匹配与勾选。价格变化保留分页，越界回到末页。订阅表格禁止压缩，供应商名按原文显示。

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

## 2026-12-26 修复豆包视频草稿依赖与单图首帧丢失

**变更前** 豆包视频的 OpenAI 视频入口未声明草稿依赖，单图字段只影响任务类型，提交请求缺少首帧。

**变更后** 内置豆包插件 1.0.3 的 openai_video 在 JSON 与 multipart 两种入口均通过 originTaskIds 声明草稿，复用宿主校验与上游 ID 回填，未解析时拒绝提交。没有显式媒体或草稿时才将 input_reference 或 image 用作 first_frame。两种输入的 duration 均按 seconds 校验后传递。没有改插件协议及用户自定义副本。

## 2026-12-26 允许令牌从指定分组切换回跟随用户分组

**变更前** 令牌可以存储空分组，指定具体分组后，编辑器中没有切换回跟随用户分组的选项。

**变更后** 创建或编辑令牌时，可在主分组列表选择跟随用户，保存空分组并清空自动分组列表和跨组重试。自动分组顺序候选不包含此项。保留服务端按当前用户分组解析和校验权限的逻辑。

## 2026-12-26 阻止渠道余额刷新间隔无效时连续轮询

**变更前** CHANNEL_UPDATE_FREQUENCY 以分钟执行但示例误写为秒。零、负数和部分超大数可导致持续轮询。

**变更后** 未设置及非正整数不启动余额刷新，正整数按分钟执行。非整数或超出 time.Duration 范围时启动校验失败。保持原有节点执行方式和手动查询接口，未启用自动清理和跨节点任务。

## 2026-12-26 校准 Claude Opus 和 Sonnet 5.6 的自适应思考强度

**变更前** Claude 5.6 沿用通用 5 系配置，未指定强度时使用 high，关闭思考时传 disabled。

**变更后** Opus 和 Sonnet 5.6 未指定强度时采用 medium，关闭思考请求回退为 adaptive 与 low。保留显式支持的强度与既有采样限制。本站没有 block_binding 字段，未引入该扩展或新增价格。

## 2026-12-26 修复任务插件从 JSON 构造表单及上游请求边界

**变更前** 插件输出 multipart 时总是解析客户端表单，导致纯 JSON 输入失败。生成的边界写回了客户端请求，发往上游的请求头可能与正文不匹配。

**变更后** 仅文件引用需要解析原表单。纯文本字段可从 JSON 输入构造，允许重名和空值。使用本次编码器生成的 Content-Type 向上游提交，覆盖插件提供的旧边界，保留客户端原始请求头。

## 2026-12-26 为 Compose 应用容器预留三分钟停机时间

**变更前** 应用默认给在途 HTTP 请求 120 秒，但生产和开发模板未为应用显式设置停机宽限期。

**变更后** 生产、开发模板为 nexustok 设置三分钟停机宽限，部署脚本停止旧应用也指定 180 秒。数据库、Redis 与应用内部超时配置保持原样。此变更不含批量账务落库和看板关闭超时的改造。

## 2026-12-26 修复价格同步预览的阶梯字段和长度阈值

**变更前** 同步预览依赖可视化编辑器认可的字段顺序，还会用整段表达式的价格项填充每个阶梯。

**变更后** 表格和确认对话框共用现有展示解析器。仅显示本档设置的单价，明确零价仍可见，完整输入长度随界面语言格式化。含按次档位、无效或无法完整报价的表达式显示原文，不改变存储及实际扣费。

## 2026-12-26 资金来源和令牌共同入账

**变更前** 钱包或订阅和令牌分步提交，失败时可能只有一侧变动。批量写入开启时 Redis 余额可能先于数据库变化，文本和音频用量在结算前已累计。

**变更后** `model.QuotaAccount` 为同步请求的预扣、追加、结算和退款提供共同事务。钱包按数据库余额判断首次预扣，令牌在同一事务中检查归属与可用额度。用量统计仍可批量处理，资金与令牌始终立即落库。缓存只在提交后或提交结果未知时失效。已交付的订阅超限仍扣至套餐上限，令牌按实际用量调整。原信任旁路和钱包追加预留欠费规则保持。未进入结算的失败请求同步退款，开始结算后禁止退回预扣，结果未知禁止自动重放。文本、音频和实时语音结算失败时按已确认预扣统计，管理员可查 `other.admin_info.settlement_failure` 中的应扣额、预扣额及 `commit_unknown`。旧版 Midjourney 首次结算的令牌写入失败也回滚钱包。未改变供应商能力或引入数据库迁移。

## 2026-12-26 异步任务差额与退款防重

**变更前** 任务退款和重算先调资金、再调令牌、最后单独写任务额度。旧副本可能重复入账。

**变更后** 普通任务按主键、用户和原额度条件更新，旧版 Midjourney 退款也校验同一组条件。标记、资金和令牌在主库同事务提交。旧副本或任一写入失败不会再次更新用量或生成退款消费记录。已有预扣对应的软删除令牌仍按归属核销，初次预扣仍排除软删除令牌。消费日志与统计独立于主库事务，未引入跨库事务。

## 2026-12-26 低余额按提交后余额提醒

**变更前** 通知使用请求进入时的余额估算，正文也显示旧值。并发结算可能重复提醒。

**变更后** 结算后读取主库的余额和用户阈值，低于阈值时按用户领取一次提醒。Redis 使用 quota_reminded:<用户编号> 的 30 天标记，未启用 Redis 时使用进程内标记。Redis 故障跳过本次提醒，发送失败按本轮编号释放标记。充值、兑换、签到、人工增加额度和退款达到阈值后恢复提醒。无 Redis 时重启会清除标记，跨节点去重依赖共享 Redis。

## 2026-12-26 关闭前写回用量和看板

**变更前** 批量队列取出后丢弃写入失败的数据，定时写入与关闭不同步，看板写入失败后清空整个缓存。

**变更后** 批量只保留用户用量、次数及渠道用量。逐行提交，已回滚的行合并回队列，回执未知的行报告待核对，避免重放。看板按维度换出快照，失败行重新合并。收到退出信号即停领系统任务，HTTP 默认等待 120 秒，关闭升级连接后给处理器和在途任务额外 15 秒。随后取消周期写入，在独立 30 秒预算内优先刷新用量并重试回滚行，再写回看板，最后关闭数据库。超时记录告警，强制终止和长时间数据库故障可能丢失内存统计。钱包和令牌不依赖此队列。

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

## 2026-12-26 到账后的余额缓存与旧令牌快照

**变更前** 充值、兑换等提交后直接在缓存余额上叠加，若另一个请求已用到账后的余额回填，会重复显示增量。旧版单独令牌预扣可按缓存中的无限额度状态跳过余额条件。

**变更后** 充值、兑换和事务签到提交后失效并用已有用户缓存入口回填，余额购订阅提交后清理缓存。人工调整保留原整数差额规则，当前余额等于提交后快照时跳过重复增量。令牌预扣统一使用数据库中的无限额度标记及余额条件，单独修正额度不包含软删除令牌，已有消费按用户和令牌归属核销。没有新增供应商能力、数据库字段或权限入口。

## 2026-12-26 签到奖励和钱包一致性

**变更前** SQLite 先落签到记录，再增加额度，失败后另行删除记录。MySQL 和 PostgreSQL 的奖励更新未检查钱包上限和用户是否存在。

**变更后** 三库在同一事务内写入签到记录并复用钱包余额上限校验，失败不占用当日签到名额。奖励为零时只保留签到记录。提交后沿用到账缓存刷新和提醒恢复逻辑。三库均验证超过钱包上限时回滚、释放额度后重试成功及重复签到不能重复到账。本项不涉及供应商能力。

## 2026-12-26 邀请奖励转入和余额提醒

**变更前** 邀请额度转入钱包时保存整行用户数据，未校验到账后钱包上限，也未恢复余额提醒。

**变更后** 转入前按数据库余额校验邀请额度和钱包上限，仅在原值匹配时一并更新两个余额。提交成功后复用到账缓存处理，余额重新达到阈值即可开启下一轮提醒。三种主库覆盖超限不扣、转入成功、余额不足不重复扣和再次跌破阈值。没有改变入口、最低转移额度和供应商能力。

## 2026-12-26 性能样本和请求结束顺序

**变更前** 采样协程可能在 Relay 返回后才读取请求状态和 Redis 开关，导致延迟包含调度等待。客户端断开仍会记成模型性能失败。

**变更后** 请求返回前完成本地性能采样，只有写入 Redis 的操作异步执行，并使用该次采样时的客户端和样本。上游流中断不产生成功样本，客户端取消及写入失败不记密钥或模型性能失败。原有调用入口、统计维度、密钥候选和权重不变。没有新增供应商能力。

## 2026-12-26 充值回调与人工补单

**变更前** Creem 产品的整数额度被管理员补单再次乘以每单位额度，Stripe 和 Creem 重复回调可能报错。已完成订单再次补单仍可能写入空用户日志。

**变更后** `model/topup.go` 的 `topUpFulfillment.complete` 统一处理五个支付网关和管理员 `POST /api/user/topup/complete`。先锁定订单并校验网关，只有待支付记录能在同一事务中更新状态和钱包，提交后刷新缓存并记一次充值日志。重复完成不再入账或写日志。优先使用下单时保存的整数额度，旧 Creem 按原始额度、旧 Stripe 按 Money、其余按购买单位换算。无网关的旧 ref_ 订单只能按明确的原生支付方式换算，不明确时保留待核对。旧易支付订单的自定义方式名称不决定换算规则。人工补单仍须由管理员先核对真实支付凭据。

## 2026-12-26 易支付、Waffo 与 Pancake 的报价和下单

**变更前** 预览和下单分别计算，Token 展示下的非整数购买量可能被截断或强制增加到一个单位。Pancake 预览和下单使用不同舍入方式。

**变更后** 三个网关的金额预览和下单共用 `controller/topup.go` 的 `quoteTopUp`，按原请求量查折扣，购买单位乘单价、分组倍率和折扣后按币种舍入。易支付和 Stripe 的最小值在 Token 展示下换成请求单位，Waffo 和 Pancake 保留配置的请求单位下限。Waffo 的 IDR、JPY、KRW、VND 按整数结账，其他及 Pancake 按两位小数。三个网关的折扣和分组价格不改变购买额度。新订单写入精确额度，小数购买量单独保存。回调时配置变化不影响到账。

## 2026-12-26 Stripe 报价与已付款订单重投

**变更前** 结账数量沿用原始输入，折扣、分组和 Token 展示可能使报价与实际小计不符。订阅查询失败可能走到钱包，已付款订单履约失败仍返回成功。

**变更后** `/api/user/stripe/amount` 与 `/api/user/stripe/pay` 共用下限、最高 10,000 个计价单位及分组倍率。到账额度先乘分组倍率再取整，预设折扣只影响价格。整数原价使用配置的 Price，调整过的价格需有 Price 读取权限，并保留商品、币种和税务行为。校验零位、两位及三位小数币种的最小单位，结账小计须与本地报价一致。小计不含用户在 Stripe 输入的优惠码及另计税费，不等同于最终实付。订单写入失败或小计不一致时不返回支付链接，并尝试关闭开放会话。

**变更后** 充值和 `/api/subscription/stripe/pay` 均从服务端 Checkout Session ID 生成摘要订单号。`POST /api/stripe/webhook` 验签后按该会话处理完成、异步成功、异步失败和过期。只对已完成且已付款的事件履约，充值回调再比对币种和小计。仅确认订阅不存在时才查充值。数据库查询、额度入账、订阅开通失败返回 503 等待重投。完成过的订单不再发放或写日志。套餐查询和数据库时间使用当前事务，避免占用第二个连接。

升级前应先核对并处理旧 Stripe 的 ref_、sub_ref_ 待支付订单。旧编号没有保存服务端会话绑定，新回调不会按 client_reference_id 自动匹配。确认付款后，旧充值可按原订单人工补单，旧订阅需独立核对后开通。没有自动补发历史订单。

## 2026-12-26 Pancake 充值与订阅重投

**变更前** 查单失败和订单不存在都会响应成功。付款完成后遇到数据库超时，网关可能停止投递。

**变更后** `POST /api/waffo-pancake/webhook/:env` 继续校验签名和环境。仅处理 order.completed，按 WAFFO_PANCAKE_SUB- 前缀区分订阅和钱包。临时查询异常返回 503，事务履约异常返回 500。核对支付网关、买家、美元币种、付款状态及税前小计，缺少小计时核对 amount。没有订单或资料不符时仅记待核对日志并返回 200，不发放。已完成的回调不会重复入账或开通。新建订阅要求当前回调可用。重复回调及数据库超时后的重投已经在三库验证，未连接真实支付网关。


## 2026-12-26 易支付、Creem 和 Waffo 的付款核对

**变更前** 易支付验签后未复核金额，Creem 充值和套餐未绑定下单商品，Waffo 把授权中等非成功通知也当作订单失败，后续付款无法正常入账。

**变更后** 易支付的 `/api/user/epay/notify`、`/api/subscription/epay/notify` 和 `/api/subscription/epay/return` 在交易成功时按订单两位小数金额核对，异常返回 fail 或跳转失败页。Creem 在回调可用时才创建订单，`POST /api/creem/webhook` 收到已付款的 checkout.completed 后，先查订阅，再查一次性充值。查询故障返回 503，履约错误返回 500。新套餐按下单商品 ID 核对，新充值还核对商品标价（分）和币种，优惠及税费不修改到账额度。旧订单没有商品快照时保留原规则。

`POST /api/waffo/webhook` 的 PAY_SUCCESS 要求付款金额符合网关精度，新订单另核对币种。旧单按通知币种确定精度。仅 ORDER_CLOSE 将待支付订单改为失败，授权中和支付中均不改状态。查单故障、金额不符、履约或写入关闭状态失败返回 SDK 的 failed 应答。三者仍依赖上游重投，未增加主动轮询或自动追补。


## 2026-12-26 钱包可选网关与报价字段

**变更前** `GET /api/user/topup/info` 可能将未配置的易支付列在可用网关之前，Creem 已有商品但无法接收回调时仍显示购买入口。报价接口只返回金额，页面无法区分购买量与预计到账额度。

**变更后** 钱包按实际开关筛选支付方式，Creem 同时要求回调可用。易支付、Stripe、Waffo 和 Pancake 的金额接口保留原 `message` 和字符串 `data`，另返回整数 `credit_quota`。币种已知时返回 `checkout_currency`。易支付和未读取价格的 Stripe 直接结账预览不推测币种。报价不冻结配置，下单时重新核算，履约按已创建订单执行。


## 2026-12-26 钱包询价和确认

**变更前** 首个网关的最低购买量可能屏蔽其他可用方式，迟到的响应会替换新报价。预设按钮按通用单价估算，确认框可能按货币展示 Token 数量或在询价失败后打开。

**变更后** `web/src/features/wallet/` 复用原充值卡、支付确认框与支付 Hook。输入下限取各可用方式最低值，每个按钮单独核对网关及该方式较高的下限。按可支付方式询价，选择时复核，仅当前请求的有效正数报价可以打开确认框。未选择的预设只展示购买量和折扣，选中后按服务端报价显示金额，确认时使用预计到账额度，已知币种一并显示。没有新增组件或支付网关。


## 2026-12-26 充值记录和人工补单

**变更前** 记录页直接展示 amount 和 money。小数购买量可能显示为零，Creem 的整数额度可能被当作美元换算，Stripe 结账小计与购买量混用，失败状态显示为待支付。

**变更后** 本人和管理员的充值记录共同使用 `formatBillingAmounts`。Token 展示优先使用 credit_quota，币种展示读取小数购买量或 Stripe 分组调整后的单位，Creem 按额度格式化。支付列优先使用 checkout_money 及已知币种，旧记录缺少小计时沿用原 money，不能据此还原优惠码和税费后的实付。套餐的关联流水不增加钱包到账。失败标记单独显示，只有管理员可对 pending 订单执行补单，确认框展示完整订单号。长订单号可用共享复制按钮完整复制。后端权限与历史查询时间范围不变。

## 2026-12-26 已修复限购套餐在不同订单间重复开通

**变更前** 在隔离的 MySQL 8.2.0 中，让第一笔付款在第二笔取得用户锁前提交。套餐缓存未命中时，第二笔在线回调和余额购买均可再次开通限购一次的套餐。

**变更后** 两条路径均先锁用户再读取套餐，限购统计可见首笔已提交订阅。回归用例 `TestPaymentSubscriptionPurchaseLimit` 核对只生成一份订阅和一笔关联流水，第二笔在线订单保持待处理，余额不发生额外扣减。外部已收款且无法开通的订单仍需人工对账。

## 2026-12-26 已删除账号的 API 令牌（已实现）

变更前，普通和只读 API 在令牌仍存在、所属用户已删除时都返回 500。

变更后，middleware/auth.go 的 TokenAuth 和 TokenAuthReadOnly 在用户缓存回源确认记录不存在时返回 401，响应与各自的无效令牌一致。禁用账号仍返回 403，存储故障仍返回 500。沿用删除后的鉴权版本发布、会话撤销和缓存失效机制。

## 2026-12-26 验证器动态码单次使用（已实现）

变更前，启用两步验证和登录分别校验动态码，允许相邻时间段，重复提交可再次成功。

变更后，model/twofa.go 的 consumeTOTP 用服务器当前 30 秒时间段条件更新 two_fas.last_used_step。启用、登录、敏感操作共享记录，同一时间段只允许一次成功。重复提交不增加失败次数，备用码不重置该记录。刚启用后请等验证器显示下一个码。

## 2026-12-26 密码提示、注册邮件与密码重置（已实现）

变更前，注册、初始化、用户管理与个人改密的提示不一致。公开接口同步判断邮箱归属和发信，注册与找回凭据只保存在发信节点的内存中。

变更后，四个表单按 Unicode 码点显示长度、易猜模式和确认状态，建议至少 15 个字符，服务端仍接受 8 至 128 个字符，不更改已有密码与二次验证。密码登录优先匹配用户名，再按去空格、转小写后的邮箱精确匹配唯一账号。注册和找回按各自开关受理，统一响应不表示已投递。仅最近签发且 SMTP 已接受的凭据可用，10 分钟有效。注册短码累计 5 次失败即失效；重置凭据绑定原账号与鉴权版本，事务内仅一次修改生效并提升版本，提交后刷新鉴权缓存、撤销会话。升级前内存中的旧码需要重新申请。

## 2026-12-26 渠道管理权限与操作审计（已实现）

**变更前** 渠道读写响应没有统一的敏感字段边界。旧密钥预览可能完整展示短值，局部更新可能漏掉任务插件权限判断，模型更新可能覆盖并发编辑。ClickHouse 24.8 上审计表可以创建，但审计事件的写入和读取未通过实际验证。

**变更后** 列表、搜索、详情、保存和应用模型更新按敏感写入权限返回字段，短密钥完全隐藏，原始禁用错误不对外返回。任务插件渠道按原类型和请求类型核对绑定权限。模型更新保留未知配置并检测冲突。审计查询在两种 ClickHouse 版本上可读取结构化元数据，按角色过滤。详见[渠道权限](authentication-and-authorization.md)和[数据存储](data-cache-and-background-jobs.md)。供应商协议及能力矩阵没有变化。

## 2026-12-27 私有渠道媒体下载（已修复）

**变更前** 同一插件的提交、轮询与媒体读取使用不同的私网访问规则。

**变更后** [任务媒体下载](./tasks-and-plugins.md#2026-12-27-私有渠道任务媒体下载)对绑定本渠道的插件请求复用渠道客户端。测试覆盖两类入口、同源跳转、跨源拒绝、代理与证书验证。未放开全局内网访问。

## 2026-12-27 错误与诊断的公开范围（已适配）

**变更前** 请求错误、流式失败、健康样本、任务和使用日志可能留下内部连接细节。上游还涉及 CSV 明细导出和不同的流式转换入口。

**变更后** 本站在响应、写入和历史读取时过滤相关诊断，保留业务 URL、请求关联信息及按角色可见的非敏感字段。沿用宿主的固定流式中断事件，独立转换模块同时处理两类失败事件。本站不存在使用日志明细 CSV 导出接口，本次未增加。未批量改写存量数据，调试输出与第三方自由文本的限制见[日志与数据存储](data-cache-and-background-jobs.md)。

## 2026-12-27 模型未配置与渠道不可用（已修复）

**变更前** 本站无候选时统一返回 503。上游第 62 项只查询普通能力表，直接沿用会遗漏本站平台站点的模型与别名。

**变更后** 普通能力和平台父渠道均未命中才返回 404。自动分组查询失败且无其他组成功时返回 503。任务插件保留模型与任务两种 404 的区别。`TestDistributeModelAvailability` 在三种主库、缓存开启和关闭时验证分组、映射、健康及查询故障。`TestTaskPluginModelRouteErrors` 验证插件错误响应。本站的成功选渠、密钥排序和计费流程保持原样。

## 2026-12-27 易支付签名和商户校验

**变更前** 上游第 41 项依赖第 4 项的 RSA 配置，本站只具备 MD5 和订单金额核对。

**变更后** 两项一起落地。签名模式、商户和密钥可在同一事务更新。所有入口在验签后核对 RSA 商户，异常不会向旧算法回退。保留原有 MD5 兼容及签名同步返回履约，暂未增加主动查单。

## 2026-12-27 Responses 搜索次数与计价

**变更前** 原生 Responses 按输出项累计搜索，流式只看逐项事件，忽略上报次数和动作类型。

**变更后** 已关闭第 139、141 项。复用本站原生响应处理器和工具价格索引，未引入上游的 WebSocket 或通用供应商回调层。

## 2026-12-27 Gemini 内联音频用量

**变更前** 部分缺量响应把每个有 MIME 类型的分片算作一张图片，非流式和流式口径也不一致。

**变更后** 已关闭第 53 项。复用标准库流式解码与本站统一用量快照，保留原有中断交付判断。

## 2026-12-27 按成品图数量结算

**变更前** 本站没有 image_count 表达式变量，Imagen 和即梦按请求量保留费用，无法反映部分交付。

**变更后** 第 119、121、140 项已处理。本站通过原始表达式启用按张计费，未增加可视化表单，未迁移已有价格。即梦按两类结果数量取较大值，未比较远程网址和二进制内容。

## 2026-12-27 内联媒体与错误归因

**变更前** 内联媒体仅支持带填充的标准 Base64，缓存只比对前缀与长度，错误可能被当作渠道失败。

**变更后** 第 110、124 项已修复。核对第 126 项，本站 Sobek 只有任务输入与字符串编解码能力，没有上游请求插件按附件索引读取媒体的 API，未引入额外读取通道。

## 2026-12-27 自定义工具往返与 Claude 输入约束

**变更前** Chat 与 Responses 间的自定义工具会丢失类型、语法、选择或原始输入，Claude 不接受工具顶层组合约束。

**变更后** 第 56、90、107 项已处理。合并不能保持分支间互斥或依赖语义，通过 claude_top_level_schema_union_flattened 报告位置。保留本站映射类型和协议转换损失策略。

## 2026-12-27 流式工具结束与 Responses 缓冲输出恢复

**变更前** 跨协议时混合内容块、并行调用和多段思考可能丢失，Claude 只报用量也可能被当作结束，Responses 终帧缺输出时可能漏掉正文或工具。

**变更后** 第 149、152、153、157 项已按 HTTP JSON 与 SSE 路径处理。保留本站统一的错误帧和部分用量处理。本站未实现上游的独立 Responses WebSocket 路径，实时语音 WebSocket 未变。

## 2026-12-27 插件批量查询、错误字段和 Sobek 资源限制

**变更前** 动态查询缺少任意任务即返回 404。插件无法区分部分上游拒绝原因。执行槽默认 8，排队数和空闲池没有独立上限，宿主无限制读取提交和轮询响应。

**变更后** 第 47、106、108 项按本站已有接口适配。未启用认证前执行插件错误钩子，未引入上游独有的脚本 fetch、通用 JSON 克隆或多插件共享原生路径。挂起上限对应等待执行的调用数。响应按读取字节限制，不等价于 Sobek 堆上限。

## 2026-12-27 并发注销的测试连接偏差（已关闭）

**变更前** 控制器隔离测试库使用裸 SQLite 路径，同一验证凭据的两次并发注销可能同时失败，重跑十次中两次出现 SQLITE_BUSY。

**变更后** 测试库沿用 common.SQLitePath 的 30 秒 busy_timeout、WAL、立即写事务。SQLite 连续十次、MySQL 和 PostgreSQL 各一次均只有一次注销成功，并验证删除标记和会话版本。生产连接配置、身份验证和注销逻辑未修改。

## 2026-12-27 跨协议提示缓存边界与端点限制

**变更前** 协议转换可能丢失缓存位置、提前系统指令，或将预热请求改为生成。兼容地址和原生地址缺少区分。

**变更后** 第 154 项以第 158 项的最终 OpenRouter 规则为准。第 159 至 162 项复用现有转换器和损失策略。本站的 Responses 工具结果仅处理文本边界，混合媒体保持原数据并去掉协议标记。未新增下载能力，也不推断上游是否实际命中缓存。

## 2026-12-27 缓存价格分类、编辑确认与用量日志

**变更前** 普通写入和 Claude 的 5 分钟写入共用模糊标签，旧表单切换时可直接清除一小时价格，明细也无法区分未配置与显式零价。

**变更后** 第 25 项按本站计费变量适配。模型名和表达式仅用于标签推断。未实现 GPT 按 30 分钟与 12 小时独立计价，无法从提示字段推断上游实际用量。保留管理员单价、旧表单的零值省略语义和文档表单的显式零价。

## 2026-12-27 第八阶段失败请求收费差异

**变更前** 第 145 项只覆盖部分流式路径。第 98 项缺少渠道开关，未交付但已报告用量的最终失败与正常空结束也缺少一致的区分。

**变更后** 第 145、98 项已按本站结算流程适配。渠道默认关闭减免，已报告有效用量的最终生成失败按定价结算，开启后仅符合条件的无输出失败减免。复用现有渠道表单、状态徽标和消费记录，无需新增日志类型。第 104 项对应上游快捷选项数量断言，本站改用开关默认值、保存及回显测试。

保留的差异包括无用量传输失败退款、错误帧后终止读取、无独立 Responses WebSocket 入口。开关只控制结算，保持本站错误脱敏、重试与正常响应透传。见[第八阶段验证边界](../new-api-updates-2026-11-08.md#第八阶段失败请求收费策略)。

## 2026-12-27 第九阶段请求体与运行库差异

**变更前** 第 7 项仅完成 HTTP 发送和重试游标隔离，运行库及多处请求体读取仍与上游有差异。

**变更后** 第 7 项在本站适用范围内已关闭，并纳入第 15、40、148 项的 moego 兼容更新。复用原存储、编解码入口及计费快照，按需读取字段，严格校验单个 JSON 值。本站在图片转换前预扣，因此拒绝改变张数的覆盖。独立 relaykit 保留标准库 JSON 默认值，插件使用 Sobek，不迁移 moejs 及对应发布流程。

保留边界包括复杂路径回退、完整插件 JSON、部分适配器和 `param()` 仍需完整请求。无 AVX 以 QEMU 模拟验证，未做真实处理器或生产性能测量。见[第九阶段](../new-api-updates-2026-11-08.md#第九阶段请求体存储与运行库)。

## 2026-12-27 第十阶段配置传播与任务保留

**变更前** 第 8 项仍将跨节点配置刷新和自动清理列为缺口，本机保存结果无法说明其他节点的加载进度。

**变更后** 两项缺口已关闭。复用主库版本、实例上报和系统任务租约。与上游逐项错误详情不同，本站只显示类别级失败标记。仅确认在线节点的已加载版本，停机、网络中断或新旧版本混用都可能延迟生效。历史清理保留每类最新一条以保护版本和调度时间。提供商及请求插件、市场和整套图片计费框架仍未迁移，详见[第十阶段](../new-api-updates-2026-11-08.md#第十阶段跨节点配置刷新和历史任务清理)。

## 2026-12-27 提供商插件和请求处理插件

**变更前** 类型 61 仅支持任务，缺少上游第 8 项的提供商路由与请求实例。

**变更后** 已按本站实现两类入口、渠道开关、作用范围、版本刷新和业务补丁。仍与上游存在差异。三类共用 `TaskPluginEnabled` 和 Sobek，提供商复用高级自定义转换，受限于已有协议。请求处理只接入普通 Relay 的对应阶段，第十一阶段未引入独立 pluginkit、脚本换钥与签名、脚本响应与流转换、`reply`、`report` 或附件读取授权。当时单列的插件市场升级见下节，整套图片计费迁移仍未引入。见[第十一阶段](../new-api-updates-2026-11-08.md#第十一阶段提供商插件和请求处理插件)。

## 2026-12-27 插件市场与版本管理

**变更前** 第 8 项中的市场升级和版本管理待迁移，第 43 项因缺少批量接口列为不适用。重新核查上游实际代码，批量更新由浏览器逐项发起。

**变更后** [第十二阶段](../new-api-updates-2026-11-08.md#第十二阶段插件市场升级和版本管理)已处理上述市场功能，第 43 项改为已适配。保留本站两处默认来源，社区索引由超级管理员自行添加。短码在本地筛选，说明与更新日志仅展示文本，不引入安装统计上报、发布者认证或外部短码查询。未持久化安装来源，摘要一致只说明源码匹配。撤回记录只影响市场提示和安装复核，不自动停服或删除本地版本。

本站按当前来源与筛选范围逐项更新，需明确的 SemVer 升级路径和当前及目标源码摘要。关闭页面可能中断批次，本节点注册失败后需人工检查已保存的版本。第 8 项仍保留部分修复。脚本响应与流转换见下节，动态凭据和整套图片计费仍有差异。

## 2026-12-27 插件响应与流式转换

**变更前** 第 8 项的普通响应及流式响应均缺少插件入口，提供商加载器拒绝相应导出。

**变更后** 参照上游 [7b857f5a](https://github.com/QuantumNous/new-api/commit/7b857f5a1e91a1109189d06f1fc1abca50d53f96)，本站为[指定类型 61 路由](./provider-capability-matrix.md#2026-12-27-插件响应与流式转换)适配 `plugin` 与 `+plugin`、普通 JSON、SSE、逐行文本、AWS 事件及非流式聚合。继续使用 Sobek、静态认证、宿主错误归类与结算。已关闭无法用脚本转换上述响应的偏差。

本站的 `ctx.stream` 标明客户端模式，`ctx.baseUrl` 只含源站，`state` 从 `null` 开始。成功输出限 JSON 对象及流结束标记。错误内容不照搬给客户端。私有格式的用量仍需审核插件。未引入 `convertRequest`、动态凭据与签名、`next` 连续请求、自定义工具计数、二进制输出、上游 WebSocket、`reply`、`report` 及整套图片计费。含这些能力的上游插件需要单独适配，不能假定原样加载。见[第十三阶段](../new-api-updates-2026-11-08.md#第十三阶段插件响应与流式转换)。

## 2026-12-27 长请求的上游成本关联

**变更前** DEV-029 和 DEV-031 未区分起始与结算时间，也未区分 New API 当前请求与下一跳的 ID。

**变更后** 已修正当前跳优先级、重选渠道残留、结算窗口、映射模型与短暂写入延迟。模拟上游和三库回归已验证。实际站点无权限、未返回 ID 且有多条候选、日志写入晚于补查时仍为估算。尚未逐条核实生产历史记录。

## 2026-12-27 稳定版发布附件完整性

**变更前** Linux、macOS、Windows 后端及桌面包由多个任务分别发布。v0.2.11 的 macOS 构建未完成，桌面任务已生成两个程序但发布页缺少对应附件，需另行补发。

**变更后** [发布工作流](../../.github/workflows/release.yml)在 Linux 构建四个后端程序，稳定标签同时调用 [Windows 桌面工作流](../../.github/workflows/electron-build.yml)。发布任务等待构建成功，检查文件名、格式和数量，生成并核对三个 SHA-256 文件，再以同一标签一次发布。手动运行分支只构建，桌面任务不再单独发布。Docker 镜像和签名仍由独立工作流处理。

## 2026-12-27 使用日志上游成本权限

**变更前** 管理视图和成本读取权限混用，普通管理员能看金额，root 的个人视图缺失金额。

**变更后** 已修复。按登录角色校验成本字段，按视图决定数据范围。个人列表先脱敏再关联成本，详细估算原因只在 root 全部日志中提供。

## 2026-12-27 上游实付成本的渠道换算

**变更前** 站点充值有折扣或溢价时，返回成功的成本与渠道实际支出不符。

**变更后** 已修复即时与延迟路径，实付只乘一次渠道倍率。旧版已确认的成本缺少可靠历史倍率，保留原值。跨升级日期查询时，汇总可能同时包含旧口径和新口径。

## 2027-01-01 模型仓库与上游别名

**变更前** 已记录渠道级模型映射，未区分「子密钥已取得上游原名」与「用户按仓库标准名可命中该密钥」。

**变更后** 已核实两者可以不同。`model/upstream_routing.go` 的 `loadRoutableUpstreamKeys` 在遍历子密钥前按渠道解析一次目标名，`relay/helper/model_mapped.go` 在转发时读取渠道映射。当前没有按仓库别名逐把确定出站名的规则。平台站点也不写普通 `abilities`，而 `model/model_meta.go` 的 `GetModelConnections` 与 `model/pricing.go` 的 `updatePricing` 依赖该表，须分别验证路由、列表与广场。详见[设计与验收](../upstream-model-alias-design.md)。状态为已确认差异、待实施。
