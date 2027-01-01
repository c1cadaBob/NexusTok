# NexusTok 功能原理与实现偏差文档

> 文档状态：代码事实基线
> 事实基线日期：2027-01-01
> 主要代码来源：`main.go`、`router/`、`middleware/`、`controller/`、`service/`、`model/`、`relay/`、`pkg/`、`constant/`
> 关联详细文档：[`docs/authentication.md`](../authentication.md)、[`docs/rate-limiting.md`](../rate-limiting.md)、[`docs/key-routing-strategy.md`](../key-routing-strategy.md)、[`docs/upstream-channel-platform-sites.md`](../upstream-channel-platform-sites.md)、[`docs/plugin-api/`](../plugin-api/)

## 文档目的

本目录以当前仓库代码为事实基线，记录 NexusTok 的主要功能原理、调用边界、数据流和已确认的实现偏差。它不是对未来设计的承诺，也不是将 README、外部文档或渠道名称推断为已实现能力的清单。

阅读本文档时，优先以“当前代码实际行为”为准，并在需要查看参数级契约、配置项和安全边界时进入对应的专项文档。若实现与设计目标不一致，应在同一次功能变更中更新专项文档和 [`implementation-deviations.md`](./implementation-deviations.md)。

## 推荐阅读顺序

1. [`system-overview.md`](./system-overview.md)：进程、模块和请求总链路。
2. [`authentication-and-authorization.md`](./authentication-and-authorization.md)：身份、会话、授权和敏感操作。
3. [`relay-routing-and-conversion.md`](./relay-routing-and-conversion.md)：渠道选择、协议入口和请求转换。
4. [`billing-and-quota.md`](./billing-and-quota.md)：预扣、结算、退款和额度安全。
5. [`tasks-and-plugins.md`](./tasks-and-plugins.md)：异步任务与 Sobek 插件边界。
6. [`data-cache-and-background-jobs.md`](./data-cache-and-background-jobs.md)：数据库、缓存和后台任务。
7. [`provider-capability-matrix.md`](./provider-capability-matrix.md)：渠道注册、Adaptor 和 Endpoint 能力矩阵。
8. [`../platform-site-resource-acquisition-comparison.md`](../platform-site-resource-acquisition-comparison.md)：旧版备份、Sub2API/New API 参考源和当前 NexusTok 的平台站点资源获取链路与差异。
9. [`implementation-deviations.md`](./implementation-deviations.md)：可由代码直接证明的缺口和偏差登记。

## 功能到文档的映射

2026-12-26 [New API 基线之后的变更清单](../new-api-updates-2026-11-08.md)按提交记录上游版本、本站差异和处理状态。变更前仅有分散的参考源说明，变更后可按版本复查每项适配结论。

| 维护主题 | 首要文档 | 必须一并核对 |
| --- | --- | --- |
| 进程启动、模块边界、主从节点 | [`system-overview.md`](./system-overview.md) | `main.go`、`router/`、`model/main.go` |
| 登录、Session、Token、OAuth、Passkey、TOTP | [`authentication-and-authorization.md`](./authentication-and-authorization.md) | [`authentication.md`](../authentication.md)、`middleware/`、`service/auth*`、`model/user_session.go` |
| IP/用户/模型限流和并发 | [`authentication-and-authorization.md`](./authentication-and-authorization.md) | [`rate-limiting.md`](../rate-limiting.md)、`middleware/*limit*` |
| 渠道、密钥、模型获取和路由 | [`relay-routing-and-conversion.md`](./relay-routing-and-conversion.md) | [`key-routing-strategy.md`](../key-routing-strategy.md)、[`upstream-channel-platform-sites.md`](../upstream-channel-platform-sites.md)、`middleware/distributor.go`、`model/upstream_routing.go` |
| 模型仓库与上游改名 | [上游别名与密钥调度](../upstream-model-alias-design.md) | [已关闭偏差与兼容边界](./implementation-deviations.md#2027-01-01-模型仓库与上游别名) |
| New API/Sub2API 平台站点资源链路 | [`../platform-site-resource-acquisition-comparison.md`](../platform-site-resource-acquisition-comparison.md) | [`upstream-channel-platform-sites.md`](../upstream-channel-platform-sites.md)、`service/upstream_site.go`、`service/upstream_site_adapters.go`、`controller/upstream_channel.go`、本机参考源和旧版备份 |
| 新 Relay Format、Endpoint、请求转换 | [`relay-routing-and-conversion.md`](./relay-routing-and-conversion.md) | `router/relay-router.go`、`relaykit/`、`relay/channel/` |
| 模型资料与价格自动同步 | [后台任务](./data-cache-and-background-jobs.md)、[计费与额度](./billing-and-quota.md) | `controller/model_auto_sync.go`、`model/model_auto_sync.go`、`web/src/features/system-settings/models/` |
| 价格、倍率、表达式、额度 | [`billing-and-quota.md`](./billing-and-quota.md) | `pkg/billingexpr/expr.md`、`service/billing*.go`、`common/quota_math.go` |
| 视频、音乐、异步任务和任务产物 | [`tasks-and-plugins.md`](./tasks-and-plugins.md) | `service/task_polling.go`、`model/task.go`、`router/task-router.go`、`router/video-router.go` |
| Sobek 插件、市场、协议和插件版本 | [`tasks-and-plugins.md`](./tasks-and-plugins.md) | [`plugin-api/README.md`](../plugin-api/README.md)、[`plugin-api/v1.md`](../plugin-api/v1.md)、`pkg/jsplugin/` |
| 数据库、缓存、迁移、后台任务 | [`data-cache-and-background-jobs.md`](./data-cache-and-background-jobs.md) | `model/main.go`、`common/redis.go`、`service/system_task.go` |
| 平台站点使用日志成本 | [`data-cache-and-background-jobs.md`](./data-cache-and-background-jobs.md)、[`../upstream-channel-platform-sites.md`](../upstream-channel-platform-sites.md) | `service/platform_site_usage_cost.go`、`model/platform_site_usage_cost.go`、`controller/log.go` |
| 跨节点配置刷新、历史系统任务保留 | [缓存与后台任务](./data-cache-and-background-jobs.md#2026-12-27-跨节点配置刷新和历史系统任务清理) | `service/node_sync.go`、`model/system_sync_task.go`、`model/system_task.go`、系统信息和日志维护页面 |
| 系统维护、版本更新与可重复回滚 | [`system-overview.md`](./system-overview.md)、[`tasks-and-plugins.md`](./tasks-and-plugins.md) | `controller/system_update.go`、`service/system_update.go`、`service/system_update_docker.go`、`model/system_task.go`、维护页面 |
| 新增或调整渠道能力 | [`provider-capability-matrix.md`](./provider-capability-matrix.md) | `constant/channel.go`、`common/api_type.go`、`relay/relay_adaptor.go` |
| 已确认的未实现或行为不一致 | [`implementation-deviations.md`](./implementation-deviations.md) | 具体路由、Adaptor 方法和测试证据 |

## 代码来源目录

- `main.go`：资源初始化、HTTP Server、路由安装和后台任务启动。
- `router/`：Gin 路由挂载、协议入口和中间件顺序。
- `middleware/`：Token、Session、分发、限流、插件 pinning 和请求保护。
- `controller/`：HTTP 参数解析、业务入口、响应和错误映射。
- `service/`：计费、鉴权会话、任务轮询、系统任务和跨模块业务流程。
- `model/`：GORM 模型、数据库访问、缓存索引、迁移和锁。
- `relay/`：Relay 运行时、Adaptor、协议转换、上游请求和 Usage。
- `relaykit/`：独立的协议 DTO、转换器和公共 Relay 类型。
- `pkg/jsplugin/`、`plugins/tasks/`：插件运行时、注册表、路由声明和三类内置插件。请求处理见 `relay/requestplugin/`，补丁校验见 `pkg/requestpatch/`，提供商响应见 `relay/channel/advancedcustom/`。
- `constant/`、`common/`、`setting/`、`types/`：类型、配置、倍率、公共安全和账务约束。
- `web/`、`electron/`：管理面板和桌面封装；它们调用 Go 网关，不拥有后端鉴权、计费或数据库权威。
- `controller/system_update.go`、`service/system_update*.go`：Root 维护接口、GitHub Release
  检查、裸机二进制交换、Docker Engine helper、重启探活和任务终态。

本次登录会话变更的代码事实入口为 `service/auth_session.go`、`service/login_verification.go`、
`model/user_session.go`、`model/login_verification.go`、`controller/user.go` 和
`controller/login_verification.go`；产品默认名称及旧配置兼容迁移入口为
`common/constants.go`、`model/frontend_option_migration.go` 和 `main.go`。

## 2026-10-04 Capture Helper 登录态兼容

本次变更将 Capture Helper 从“页面立即采集”调整为 DOM 就绪后等待登录、自动重试和手动
重试；只有当前用户或 Admin 权限验证成功才进入完成接口。Helper `1.7.0` 合并当前
站点可见 Cookie 与 `GM_cookie` 结果并去重，回传前删除完整 `auth_user`。NewAPI 兼容
`localStorage.uid + New-Api-User + Cookie`、页面状态和同源脚本 API 路径发现，Sub2API
兼容 localStorage、页面状态、IndexedDB 客户端 ID 和 Session Restore。暂时未登录不再
被写成 Capture Session 失败，浏览器 Capture 会话也不进入后台密码同步 Cleanup。

这部分只保留脱敏诊断。Cloudflare/Turnstile、WAF、验证码和 Passkey 仍由目标站浏览器
处理，不能用本地测试或未完成的人机验证冒充真实采集成功。

## 文档状态定义

| 状态 | 含义 | 写法要求 |
| --- | --- | --- |
| 已实现 | 当前代码中存在可追溯入口，并能由路由、服务、模型或测试直接证明 | 写明代码路径和关键方法 |
| 未实现 | 代码显式返回 `RelayNotImplemented`、`not implemented`，或没有对应运行入口且有直接证据 | 只描述具体 Endpoint 或方法，不扩大为整个供应商 |
| 设计目标 | 现有详细文档、协议或注释中表达的目标，但尚未由运行代码完全证明 | 与“已实现”分栏，不能作为实际能力结论 |
| 待核查 | 目前只有名称、局部代码或间接线索，证据不足以判断端到端行为 | 不得写成支持或不支持 |
| 已确认偏差 | 预期与当前代码可以同时被具体证据证明不一致 | 登记到偏差表，附最近核查日期 |

## 判断偏差的方法

1. 先定位实际路由，再定位中间件顺序和 Controller。
2. 沿 `RelayInfo`、Context key、服务调用和模型查询追踪到具体 Adaptor 或插件。
3. 检查成功路径、重试路径、失败回退、Usage 和日志路径，不能只看类型注册。
4. 将“渠道已注册”“Adaptor 存在”“模型可以被选中”“某个 Endpoint 已实现”分开判断。
5. 对“未实现”只引用显式代码证据；对没有证据的内容标记“待核查”。
6. 变更后在文档中记录实际日期，并用“变更前/变更后”描述行为差异。

## 后续维护入口

新增渠道时至少同步 `constant/channel.go`、`common/api_type.go`、`relay/relay_adaptor.go`、流式支持列表、模型获取入口、能力矩阵和偏差登记。新增 Endpoint 或 Relay Format 时同步路由、`relaykit` DTO/转换器、Usage/计费入口、能力矩阵和相关专项文档。调整密钥路由、模型限制、平台站点子密钥或日志可观测字段时，以 [`key-routing-strategy.md`](../key-routing-strategy.md) 为细节基准。

新增配置、数据库模型、缓存键、后台任务或插件协议时，同时更新对应功能文档、代码来源和变更记录。只修改文档时，也必须静态检查链接、路径、方法名、接口参数和偏差状态。

### 2026-10-04 自动配置页面桥接

平台站点自动配置当前有两条传输路径：安装扩展时使用 `capture_helper` UserScript，
无扩展时使用短期 `capture_bridge_url` 页面桥接。两者共享
`service/platform_site_capture.go` 的 NewAPI/Sub2API 登录态候选和验证逻辑；桥接通过
上游窗口的 `window.opener.postMessage` 回传，管理页面校验来源窗口、上游 Origin、Capture
ID 和版本后调用同源完成接口。没有登录态或尚未完成 Turnstile 时仍保持 pending，Capture
Session 过期则停止前端轮询并要求重新创建。该路径不改变后台密码会话 Cleanup、资源快照
回退或路由模型能力边界。

桥接脚本若发现登录重定向丢失 handoff 查询参数，会向活动 opener 请求一次性 handoff；
管理页只在活动窗口、Origin 和 Capture ID 匹配时响应。跨源 `javascript:` 导航不能由管理页
直接代替上游页面执行，因此管理页先获取一次性桥接脚本，再复制不含敏感凭据的短启动片段；
用户在上游页面上下文运行片段后，管理页才通过 `postMessage` 返回桥接脚本。该限制不能绕过
目标站 Turnstile、WAF 或验证码。

### 2026-10-05 旧版浏览器采集路径迁移

本次将旧版 `service/upstreamaccount/capture.go` 中与浏览器登录态有关的同源 JavaScript
路径发现和反向代理子路径补全迁移到当前 `service/platform_site_capture.go`。当前
Capture Session、`PlatformSiteCredential` 整体加密、用户/渠道绑定、Redis/内存一次性
claim、Capture Helper `1.7.0` 和页面桥接继续作为唯一保存链路；旧版完整
`upstreamaccount` 账号池、Preview 和 ChannelAccount 同步体系不在本次范围内。

NewAPI Dashboard Refresh 现在与固定 `/api/user/auth/refresh` 一起尝试同源脚本发现和
部署前缀候选，并继续携带页面 Origin、Cookie 和可用数字 `New-Api-User`。Sub2API
Refresh Token 支持 `/api/v1/auth/refresh`、兼容路径和同源脚本发现；Session Restore、
`auth/me` 验证也复用同一组代理子路径前缀。路径发现只扫描当前页面同源 JavaScript 和
性能资源，服务端站点关联仍限制为同 Host 或严格 `api.` 对等 Host。

采集失败时未登录、SPA 尚未写入状态、WAF/Turnstile 或部分资源权限问题仍不覆盖最近
成功资源快照；浏览器采集登录态也不进入后台密码同步 Cleanup。

### 2026-10-05 Sub2API 页面声明 Relay 与真实资源同步

**变更前**：架构索引只记录了 Capture 的刷新路径发现和加密保存，没有明确
Sub2API 页面 `custom_endpoints` 如何拆分管理地址与 Relay 地址；外部 Relay 的页面声明
复核、管理请求与模型探测隔离也未形成索引入口。

**变更后**：当前事实入口仍为 `service/platform_site_capture.go`、
`service/upstream_site_adapters.go`、`service/upstream_site.go` 和
`model/platform_site_resources.go`。Helper 与服务端读取 `custom_endpoints`/
`customEndpoints`，按最终页面解析相对端点；Capture 完成时服务端匿名重读
`record.BaseURL` 页面，只有明确声明且规范化完全匹配的外部 Relay 才能保存。管理面
继续使用同 Host/严格 `api.` 关系，Relay 只用于单 Key 模型探测和渠道转发。

该改动仍只迁移浏览器登录态采集，不恢复旧版账号池、Preview 或 `ChannelAccount` 同步
体系。Capture Session、整体加密 `PlatformSiteCredential`、一次性 claim、桥接来源校验、
后台密码 Cleanup 隔离和最近成功资源快照均保持不变。指定站点的脱敏验收已确认管理
地址与 Relay 地址拆分、渠道启用、7 条 Key 以及 7 条 `ModelsSynced=true`，并验证
`partial/stale + using_snapshot` 不会清空已有能力。

### 2026-10-05 Sub2API Access Token 优先与资源同步

**变更前**：平台站点架构只记录了 Sub2API Refresh Token 和页面 Relay 发现，未明确
Access Token 与 Refresh Token 同时存在时的验证顺序；失效的旧 Refresh Token 可能在
有效 Access Token 之前被调用。

**变更后**：Sub2API 先用 Access Token 调用当前用户接口，只有 HTTP 401 且存在
Refresh Token 才轮换令牌；只有 Refresh Token 时直接刷新，刷新后再次调用
`auth/me`。管理地址继续承载身份、分组、用量和 Key 读取，页面声明 Relay 继续承载
单 Key `/v1/models` 探测，管理会话头不传播到 Relay。该修复只调整现有平台站点认证
候选，不改变 Capture Session、整体加密凭据、一次性 claim、后台 Cleanup 隔离或
最近成功快照语义，也不恢复旧版账号池和完整同步链路。

### 2026-10-05 Sub2API 标量过期时间与 Session Restore 触发边界

**变更前**：架构索引没有记录 Sub2API 浏览器存储中标量
`token_expires_at` 的解析差异，也没有区分“没有 Browser Restore 材料”和“恢复接口
失败”。

**变更后**：Capture Helper 的命名字段读取支持 JSON 对象、数字、布尔值和字符串，
并把毫秒过期时间归一化后写入脱敏采集结果。Browser Session Restore 只有在存在
`sub2api_auth_client_id` 且同源 JavaScript 发现真实 `session/restore` 路由时才请求；
否则记录 `not_attempted`，不发送空恢复请求。指定站点继续以
`auth_token + auth_user + /api/v1/auth/me` 完成管理认证，Relay 与管理地址、加密
凭据、一次性 claim、最近成功快照和浏览器 Cleanup 隔离保持不变。

### 2026-10-05 Sub2API 配置包裹与 Cookie Client ID 兼容

**变更前**：架构索引未记录 Browser Restore 对精确 Cookie Client ID 的读取，也未
记录页面配置通过有限命名包裹或 `JSON.parse("...")` 传递时的解析边界。

**变更后**：当前事实入口的 Helper 先读取明确命名的 localStorage、可见/扩展可读的
`sub2api_auth_client_id` Cookie，再读取 IndexedDB；仅在同源脚本发现
`session/restore` 后携带 Client ID 请求。`custom_endpoints`/`customEndpoints` 的
配置只在有限命名包裹内递归，服务端使用 `common.Unmarshal` 解析 JSON.parse/转义对象，
并继续只保存脱敏存在性和规范化地址。该兼容不改变 Capture Session、加密凭据、严格
来源校验、后台 Cleanup 隔离或最近成功快照。

### 2026-10-05 Sub2API CSP nonce 页面桥接

**变更前**：架构索引只记录桥接的 `postMessage` 来源校验，没有记录目标页面动态
CSP nonce 尚未生成时直接注入内联脚本的失败表现；该失败会让 `tk.shour.bond` 保留
handoff 参数而无法进入 Capture 完成。

**变更后**：页面桥接先从目标页面已有脚本读取 nonce；没有 nonce 时等待
`DOMContentLoaded`、`MutationObserver` 和有限轮询，找到后只执行一次，超时通过已
校验窗口、Origin、Capture ID 的内部失败消息反馈。该改动只修复脚本传输，不改变
Sub2API `auth_token`/`auth/me` 管理认证、`custom_endpoints` 页面声明复核、
`https://tk.shour.bond` 管理地址与 `https://api-image.shour.bond` Relay 拆分、请求头
隔离、最近成功快照或浏览器 Cleanup；仍只保存当前加密 Capture 凭据，不恢复旧版账号池、
Preview 或 `ChannelAccount` 同步链路。

### 2026-10-16 Sub2API 普通用户成本接口修正

**变更前**：平台站点成本查询统一调用仅管理员可访问的 `/api/v1/admin/usage`，普通
`user` 身份返回 `403` 后，成功请求全部进入本地估算。

**变更后**：Sub2API 优先调用当前登录用户可访问的 `/api/v1/usage`，仅在路由返回
`404/405` 时回退 `/api/v1/admin/usage`；权限不足不视为路由缺失。查询失败日志只记录
脱敏原因，不记录响应正文、凭据或会话信息。

### 2026-10-16 平台站点成本关联与兜底原因

**变更前**：实现误以为 Sub2API 会采用 Relay 发送的 `X-Client-Request-ID`，但本机源码中
Sub2API 中间件会自行生成 ID 并通过响应头返回；Relay 保留预生成 ID，导致 usage 精确匹配
必然失败。Sub2API 普通使用日志查询也只读取第一页，繁忙时可能漏掉目标记录。

**变更后**：不向 Sub2API 发送伪造客户端 ID；读取响应 `X-Client-Request-ID` 作为权威值，
规范化为 `client:<id>`，通用上游响应 ID仍独立保存。普通 usage 接口没有 request_id 过滤器，
故按模型/日期排序分页直到精确命中、跨过三秒时间窗口或到达页数/超时上限；只有未收到
权威 ID时才允许唯一模型/时间匹配。估算原因明确区分未返回 ID与 ID 无匹配，仍只写入
管理员 `other.admin_info` 并由共享 Tooltip 展示。NewAPI `429 AUTH_SESSION_ISSUANCE_LIMIT`
仍由上游管理员处理，NexusTok 不绕过限流。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-26 | 密钥调度 | 零优先级密钥随渠道优先级分档 | 符合条件的零优先级密钥跨渠道同档加权选择，详见[密钥调度策略](../key-routing-strategy.md) | 普通密钥与平台子密钥 | `model/upstream_routing.go`、[偏差登记](./implementation-deviations.md)第 3.23 节 |
| 2026-12-24 | 密钥恢复入口 | 调度索引未区分恢复与生产路由 | 恢复任务在 `controller/system_task_handlers.go` 选模，健康窗口与退出条件见[密钥调度策略](../key-routing-strategy.md) | 密钥恢复与渠道测试 | `model/routing_key_health.go`、`controller/channel-test.go` |
| 2026-10-13 | 按发布版本选择回滚与数据备份恢复 | 更新/回滚依赖裸机 `.backup` 文件或 Docker 稳定备份容器，维护页不能从已发布版本中选择目标 | `/api/system-update/latest` 返回已发布 Release 列表，更新/回滚按目标版本校验资产或镜像标签；Docker 先拉取镜像并 preflight，再备份 `/data`、日志和主数据库，Redis 不作为恢复源；成功后只保留正式目标容器，preflight/staging/failed 仅用于切换与失败恢复；不新增数据库 Schema 或迁移 | Root 维护接口、SystemTask JSON、裸机二进制、Docker helper/Compose、维护页面和数据备份 | `controller/system_update.go`、`service/system_update.go`、`service/system_update_backup.go`、`service/system_update_docker.go`、维护页测试；SQLite/本地定向测试通过，未执行生产切换、Docker 真实工具容器和完整三数据库实测 |
| 2026-09-25 | 初次建立 | 仓库中没有统一功能原理基线 | 建立架构文档总索引、维护入口、状态定义和偏差判断方法 | `docs/architecture/`、后续功能文档维护流程 | `main.go`、`router/`、`middleware/`、`service/`、`model/`、`relay/`、`pkg/` 静态核对 |
| 2026-09-26 | 平台站点同步回归修复 | 渠道 2、4、5 的登录响应分类、兼容回退边界和失败快照语义未在总索引中记录 | 记录真实登录 DTO、交互验证/WAF/网络诊断、404/405 回退和旧快照保留规则，并链接专项文档与测试入口 | 平台站点认证、同步、资源快照、路由可用性和管理员诊断 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go`、`docs/upstream-channel-platform-sites.md` |
| 2026-09-27 | 面板 Session 复用与品牌默认值 | 登录 Session 和默认产品名的当前事实入口未在总索引中明确 | 登记浏览器 SID 定位、原行复用/凭据轮换、默认活跃上限 `50`、AuthFlow 回滚以及 `NexusTok` 默认名称和旧配置迁移 | 登录、会话限制、前端展示和配置初始化 | 认证专项文档、限流专项文档、`model/frontend_option_migration.go`、回归测试 |
| 2026-09-27 | NewAPI 类平台渠道同步修复 | Dashboard Refresh Cookie、Session ID、Bearer Token、管理地址边界和资源失败回退未在索引中统一登记，渠道 4、5 的失败难以区分认证与资源权限 | 登记 CookieJar 优先级、现代 Bundle 严格校验、仅 404/405 兼容回退、认证成功后保存身份/余额及最近成功资源快照，并链接实现偏差和路由文档 | NewAPI 派生平台认证、资源同步、快照、路由和管理员诊断 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`docs/upstream-channel-platform-sites.md`、`docs/architecture/implementation-deviations.md` |
| 2026-09-27 | 平台站点渠道代理接入 | 平台站点同步和 Auth Flow 未读取渠道代理，通用客户端注入可能覆盖平台会话 CookieJar、超时和重定向边界 | NewAPI/Sub2API 按渠道 `setting.proxy`、HTTP 协议和连接分片复用 Transport；平台会话策略保持不变，认证、网络、安全验证和资源失败继续分层 | 渠道 4 局域网代理同步、渠道 5 认证诊断、平台站点管理面请求 | `service/upstream_site.go`、`service/platform_site_auth_flow.go`、`service/upstream_site_test.go`、`docs/upstream-channel-platform-sites.md` |
| 2026-09-27 | 按旧版协议校准 NewAPI 同步 | 当前 NewAPI Token 主分页使用零起始参数，旧版主请求顺序、批量 Key 补偿和核心成功边界未在总索引中明确 | 固定 `p=1&page_size=100` 一基分页、旧版登录字段和 status/self/groups/ratio/token/key 顺序；只在 404/405 回退，部分资源失败保留最近成功快照，账号级模型不复制给子密钥 | NewAPI 及派生平台站点同步、渠道状态和路由模型能力 | `service/upstream_site_adapters.go`、`service/upstream_site.go`、`service/upstream_site_test.go`、`docs/upstream-channel-platform-sites.md` |
| 2026-09-29 | 增加平台站点资源获取链路索引 | 架构总索引只有平台站点专项设计和能力矩阵，无法直接定位旧版备份、参考平台真实路由与当前资源快照的逐项比较 | 增加平台站点资源获取比较文档，明确参考平台、旧版 NexusTok 和当前实现三类证据，并说明管理端额度、Key 模型和失败回退边界 | 平台站点认证、资源同步、Key 生命周期、模型能力和路由快照 | [`../platform-site-resource-acquisition-comparison.md`](../platform-site-resource-acquisition-comparison.md)、`service/upstream_site.go`、`controller/upstream_channel.go`、本机参考源静态核对 |
| 2026-09-30 | 恢复系统维护更新与可重复回滚 | 维护页面直接从浏览器请求 GitHub Release，只能查看说明；没有后端更新、回滚、重启任务边界，旧版回滚会消耗 `.backup` | 后端经 RootAuth 检查 Release 并通过 SystemTask 应用更新、回滚、重启；裸机使用稳定 `.backup` 交换，Docker 使用 socket/helper 和健康检查；未修改数据库结构 | Root 管理、版本检查、二进制/Docker 更新、任务租约、审计和前端维护面板 | `controller/system_update.go`、`service/system_update.go`、`service/system_update_docker.go`、`model/system_task.go`、维护页测试；未进行生产容器切换 |
| 2026-09-30 | v0.2.2 生产默认部署与发布入口 | 生产 Compose 的数据库/缓存版本、密码和对外端口不够明确，单容器示例没有说明不包含外部数据库/缓存 | 生产推荐入口固定为 Compose，默认 PostgreSQL 15 + Redis 7，应用端口 `3030`，密码由 `.env`/部署脚本生成，发布镜像为 `c1cadabob/nexustok:v0.2.2` 与 `latest`；SQLite/无 Redis 回退和旧前端路由兼容逻辑保持不变 | `docker-compose.yml`、`scripts/deploy.sh`、`Dockerfile`、`.github/workflows/docker-*.yml`、中文部署文档 | `docker compose config`、脚本语法检查、隔离三服务栈和真实 SQLite 3.50.4/MySQL 8.2.0/PostgreSQL 15.19 矩阵已通过；完整生产 Dockerfile 构建因 `proxy.golang.org` 超时未完成，最低版本、独立日志库和远端发布待标签工作流验证 |
| 2026-10-01 | v0.2.3 安全依赖、部署文档与发布入口 | README 多语言仍包含独立宣传栏目和过时的单容器部署说明；Docker Hub Secret 名称与当前项目环境变量不一致；安全依赖修复和发布验证边界未集中记录 | 六种 README 删除指定宣传栏目/图片并保留部署必需链接；补充单机、多机、宝塔、备份、回滚和故障排查边界；工作流统一使用 `DOCKER_USERNAME`/`DOCKER_PASSWORD`；前端和 Electron 直接依赖按本地审计结果做最小升级；发布目标为 `c1cadabob/nexustok:v0.2.3` 和 `latest`，未新增数据库模型、字段、迁移或业务 API | `README*.md`、`docs/installation/BT.md`、`.github/workflows/docker-*.yml`、`web/package.json`、`electron/package.json`、发布说明 | Bun/npm 审计、govulncheck（无可达漏洞）、前端全量 127/127 文件与 1228/1228 用例、Go 构建/测试、Compose 配置和隔离三服务健康检查已通过；推送反馈仍有 1 条中等级 Dependabot 警报，认证 API、v0.2.3 镜像拉取、多架构 manifest、Cosign 和 Docker Hub 发布尚未验证 |
| 2026-10-01 | v0.2.3 发布收尾 | v0.2.3 发布前仍保留一次性 Dependabot 处理工作流，架构记录还显示 #107 开放且标签、镜像和 Release 待验证 | 删除一次性处理工作流；根据 GitHub 远端安全页面确认 Dependabot #107 已完成处理且没有开放警报；保留 v0.2.3 正式标签工作流、Docker 多架构镜像、GitHub Release 和 Electron 产物的发布验证边界 | `.github/release-notes/v0.2.3.md`、`.github/workflows/dependabot-v023-release.yml`、Git 标签和发布工作流 | 远端安全页面显示无开放 Dependabot 警报；正式标签推送后继续核验 Docker amd64/arm64 manifest、Cosign、GitHub Release 和 Electron 工作流；本地 Dockerfile 完整构建仍受 `proxy.golang.org` 网络超时限制 |
| 2026-10-01 | v0.2.4 部署故障修复与全新部署准备 | PostgreSQL 历史唯一约束可能使启动迁移删除不存在的约束并失败；部署脚本可能在真实网络认证前启动应用；全新清理容易误删其它 Docker 资源 | 已知历史对象在 `AutoMigrate` 前安全转换为独立唯一索引；Compose 健康检查和部署脚本先执行 TCP 密码认证，失败时不启动应用；文档明确备份、named volume、Redis 临时状态和精确 NexusTok 清理边界；目标发布镜像为 `c1cadabob/nexustok:v0.2.4` 与 `latest` | `model/subscription_pre_consume_migration.go`、`model/subscription_pre_consume_migration_test.go`、`docker-compose.yml`、`scripts/deploy.sh`、部署文档 | SQLite、PostgreSQL 15、MySQL 8.x 的实际命令和结果纳入发布报告；最低版本和远端清理在未执行前不作完成声明 |
| 2026-10-02 | Docker 自动更新端口占用修复 | 应用内 Docker 更新在旧容器仍占用 `3030` 时直接启动同端口 staging 容器，可能失败于 `port is already allocated` | bridge/Compose 网络先启动无宿主端口、无 Compose 标签/别名的 preflight 容器探活，再停旧启动正式容器；失败恢复旧容器并保留 backup | Docker 自动更新、系统任务终态和维护页错误展示 | `service/system_update_docker.go`、`service/system_update_test.go`；定向 Docker 更新测试通过 |
| 2026-10-02 | 平台站点密码会话清理与自动配置优化 | NewAPI/Sub2API 密码同步可能复用历史登录态；同步结束没有统一注销本轮会话；自动配置、平台字段和历史一次性凭据的边界不完整 | 密码同步每次重新登录并只清理本轮会话；NewAPI 先登出再按 SID 精确删除，Sub2API 仅用本轮 Refresh Token 登出，资源或快照失败仍保留最近成功快照；表单由渠道类型派生平台，仅保留账号密码/自动配置；自动配置使用现有加密凭据结构、验证诊断和一次性跨节点 claim | 平台站点认证、资源同步、Capture Helper、渠道表单、缓存和路由快照 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/platform_site_capture.go`、`controller/upstream_channel.go`、本机 New API/Sub2API/all-api-hub 参考源、定向 Go/React 测试 |
| 2026-10-03 | Sub2API Relay 发现与登录兼容修复 | 页面重定向后的相对 Relay 地址解析和跨域来源边界未在架构索引中明确；严格 Sub2API 部署可能因无条件条款字段或混合登录主体返回 `400 INVALID_REQUEST`；Relay 探测可能携带管理态 | Relay 地址按最终 HTML 页面解析，允许最终页面/原始管理地址同协议、主机、有效端口的明确声明以及严格 `api.` 父子域；可信最终页面来源可作为本轮管理请求根地址但不覆盖持久化管理地址；Relay 探测隔离管理 Header/Cookie Jar；邮箱首请求严格使用 `email/password`，仅 404/405 回退路由、401 凭据错误回退主体；未确认单 Key 模型不进入路由，资源失败保留最近成功快照 | Sub2API 管理/Relay 地址、密码登录、Key 模型能力、资源同步和路由候选 | `service/upstream_site_adapters.go`、`service/upstream_site_test.go`、`docs/upstream-channel-platform-sites.md`、`docs/platform-site-resource-acquisition-comparison.md`、Sub2API/all-api-hub 本机参考源 |
| 2026-10-04 | Sub2API 历史模型快照与余额/分组失败兼容 | 管理面和 Key 列表成功但所有单 Key `/v1/models` 因余额不足或分组停用时，父渠道仍可能整体失败，无法通过剩余额度刷新更新管理资源 | 已有 `last_sync_at` 的渠道允许更新身份、余额、用量、分组和 Key 状态；`keys` 标记 `partial`、`models` 标记 `stale`，保留最近成功 Key 能力和路由候选；无历史快照时仍要求真实单 Key 模型能力，禁止用模型广场或分组目录冒充 | Sub2API 资源同步、渠道刷新、快照回退、Key 能力和路由 | `service/upstream_site.go`、`service/upstream_site_test.go`、本地脱敏诊断；未把上游完整响应或凭据写入仓库 |
| 2026-10-05 | 旧版浏览器采集路径迁移 | Capture Helper 的 Dashboard Refresh、Refresh Token 和代理子路径仍部分依赖固定 API 路径，架构索引未记录旧版同源脚本发现迁移边界 | NewAPI/Sub2API 刷新分支纳入同源 JS 路径发现和 `expandedAPIPaths`；API 根从 handoff、页面配置和存储状态推导并剥离 `/api`/`/api/v1` 后缀；保留 Capture Session、加密凭据、一次性 claim、严格 Host 关系、后台 Cleanup 和最近成功快照语义 | 平台站点 Capture、认证候选、反向代理子路径、资源快照和路由候选 | `service/platform_site_capture.go`、`service/upstream_site_test.go`、旧版 `service/upstreamaccount/capture.go`、本机 New API/Sub2API/all-api-hub 参考源、定向 Go/React 测试 |

## 2026-12-26 管理员使用日志成本汇总

**变更前** 管理员日志成本只在行内展示。

**变更后** 管理员用量后显示整个筛选范围的请求级上游成本，详见 [计费与额度](./billing-and-quota.md) 和 [数据与缓存](./data-cache-and-background-jobs.md)。

## 2026-12-26 模型自动同步

**变更前** 模型管理只能手动同步资料和价格。

**变更后** 超级管理员可以在“系统设置 → 模型与路由 → 模型自动同步”分别启用两项任务。详见[后台任务](./data-cache-and-background-jobs.md)和[定价保护规则](./billing-and-quota.md)。

## 2026-12-27 任务下载与错误诊断

**变更前** 私有渠道的插件媒体下载与公共抓取共用地址限制。网络错误在不同响应和日志中的处理各异。

**变更后** [任务与插件](tasks-and-plugins.md)说明原渠道下载条件、重定向和历史媒体兼容规则。[请求转换](relay-routing-and-conversion.md)说明客户端能看到的错误。[日志与后台任务](data-cache-and-background-jobs.md)说明角色分级、数据库错误和调试日志的适用范围。

## 2026-12-27 模型路由状态码

**变更前** 客户端无法从首次选渠的 503 判断模型是否已配置。

**变更后** [首次选渠](relay-routing-and-conversion.md#2026-12-27-首次选渠的模型状态码)说明 404 和 503 的判断条件。[密钥调度](../key-routing-strategy.md#2026-12-27-无候选时区分模型配置与密钥状态)和[平台映射](../upstream-channel-platform-sites.md#2026-12-27-平台模型与映射的配置核对)说明如何排查已配置但不可用的模型。

## 2026-12-27 New API 专项迁移

**变更前** 第六阶段后还有 27 条跨模块专项记录，支付依赖、计费入口和适配范围需要分别查阅上游清单与本站代码。

**变更后** [十组专项与验收结果](../new-api-updates-2026-11-08.md#2026-12-27-专项迁移顺序)列出依赖顺序、对应提交及上线注意事项。支付验签见[认证与授权](authentication-and-authorization.md#2026-12-27-易支付签名和商户校验)，搜索、音频、按张与缓存定价见[计费与额度](billing-and-quota.md)，工具事件、媒体和提示缓存见[转发与转换](relay-routing-and-conversion.md)及[能力矩阵](provider-capability-matrix.md)，批量查询和资源上限见[任务与插件](tasks-and-plugins.md)。[未覆盖范围](../new-api-updates-2026-11-08.md#尚未覆盖的范围)单列三条部分修复及可选功能的保留边界。

## 2026-12-27 第八阶段生成失败收费

**变更前** 流式中断的交付规则已记录，非流式失败和仅输入用量的收费边界分散在不同适配器。

**变更后** [第八阶段验收记录](../new-api-updates-2026-11-08.md#第八阶段失败请求收费策略)对照第 145、98 项。配置入口见[渠道额外设置](../channel/other_setting.md#2026-12-27-无输出失败不扣费)，资金与预留见[计费与额度](billing-and-quota.md#2026-12-27-生成失败结算与渠道免扣费)，协议范围见[能力矩阵](provider-capability-matrix.md#2026-12-27-生成失败与输入计费范围)，日志及健康记录见[密钥调度](../key-routing-strategy.md#2026-12-27-无输出失败的日志与健康样本)。

## 2026-12-27 第九阶段请求体存储与运行库

**变更前** 第 7 项仅隔离 HTTP 上传与重试游标，已落盘请求仍有多处整包读取。

**变更后** [第九阶段迁移清单](../new-api-updates-2026-11-08.md#第九阶段请求体存储与运行库)覆盖第 7、15、40、148 项。参见[请求体读取](relay-routing-and-conversion.md#2026-12-27-请求体按需读取)、[磁盘缓存](data-cache-and-background-jobs.md#2026-12-27-请求体缓存与历史数据)、[计费快照](billing-and-quota.md#2026-12-27-按需保留请求体与图片数量复核)和[兼容性验证](../new-api-updates-2026-11-08.md#第九阶段验证记录)。

## 2026-12-27 第十阶段跨节点配置刷新和历史任务清理

**变更前** 各节点独立刷新，系统任务历史没有统一保留期限。

**变更后** [后台任务](./data-cache-and-background-jobs.md#2026-12-27-跨节点配置刷新和历史系统任务清理)说明版本确认、重试和保留边界。[授权](./authentication-and-authorization.md#2026-12-27-跨节点权限和登录配置刷新)说明权限生效窗口和自定义提供商更新。[第十阶段验证记录](../new-api-updates-2026-11-08.md#第十阶段验证记录)列出三库和双进程验收结果。

## 2026-12-27 提供商插件和请求处理插件

**变更前** 插件文档以任务提交、轮询和产物为主。

**变更后** 普通转发增加提供商与请求处理入口。先查[插件管理及作用范围](./tasks-and-plugins.md#2026-12-27-提供商插件和请求处理插件)，再按需查看[接口与脚本示例](../plugin-api/v1.md#2026-12-27-提供商插件和请求处理插件)、[转发顺序](./relay-routing-and-conversion.md#2026-12-27-提供商插件和请求处理插件)及[第十一阶段验证](../new-api-updates-2026-11-08.md#第十一阶段验证记录)。

## 2026-12-27 插件市场与版本管理

**变更前** 插件文档主要说明脚本能力、渠道绑定和手动激活。

**变更后** 从[市场操作、批量条件和回退](./tasks-and-plugins.md#2026-12-27-插件市场与版本管理)进入，按需查看[索引与接口](../plugin-api/v1.md#2026-12-27-插件市场与版本管理)、[事务与节点刷新](./data-cache-and-background-jobs.md#2026-12-27-插件市场与版本管理)、[上游差异](./implementation-deviations.md#2026-12-27-插件市场与版本管理)和[第十二阶段验证](../new-api-updates-2026-11-08.md#第十二阶段验证记录)。

## 2026-12-27 插件响应与流式转换

**变更前** 提供商插件文档仅覆盖请求准备、路由、市场与版本操作。

**变更后** 参阅[启用与回退](./tasks-and-plugins.md#2026-12-27-插件响应与流式转换)、[函数签名与示例](../plugin-api/v1.md#2026-12-27-插件响应与流式转换)、[事件流处理顺序](./relay-routing-and-conversion.md#2026-12-27-插件响应与流式转换)、[部分结算](./billing-and-quota.md#2026-12-27-插件响应与流式转换)、[模型获取](../key-routing-strategy.md#2026-12-27-插件响应与流式转换)及[第十三阶段验证](../new-api-updates-2026-11-08.md#第十三阶段验证记录)。

## 2026-12-27 长请求的上游成本关联

**变更前** 管理员能查看来源和汇总，长请求仍可能因起始时间或 ID 层级查不到实值。

**变更后** [平台日志查询](../upstream-channel-platform-sites.md#2026-12-27-长请求的上游成本关联)说明匹配和补查条件。[密钥调度](../key-routing-strategy.md#2026-12-27-长请求的上游成本关联)说明重试隔离及管理员可见信息。

## 2026-12-27 平台站点成本迟到记录

**变更前** 请求内快速补查后立即固定估值，NewAPI 会话缓存和最近日志窗口没有针对签发限流及异步落库持续补偿。

**变更后** 见[平台站点接口、会话与成本匹配](../upstream-channel-platform-sites.md#2026-12-27-上游成本延迟对账与会话节流)、[成本窗口任务](data-cache-and-background-jobs.md#2026-12-27-上游成本延迟对账和会话缓存)、[结算来源边界](billing-and-quota.md#2026-12-27-上游成本迟到记录补偿)、[密钥日志字段](../key-routing-strategy.md#2026-12-27-上游成本延迟对账)及[无新增平台能力](provider-capability-matrix.md#2026-12-27-平台站点成本延迟对账)。管理员只能看到经可靠关联后的真实成本，不能凭倍率估算作真实上游账单。

## 2026-12-27 使用日志上游成本权限

**变更前** 管理员全部日志显示成本，root 切到个人范围后看不到成本。

**变更后** 仅 root 可在两个范围查看上游成本。详见[身份与字段权限](./authentication-and-authorization.md)和[成本汇总](./billing-and-quota.md)。

## 2026-12-27 上游实付成本的渠道换算

**变更前** 站点实扣只做额度单位转换。

**变更后** 上游实付按[渠道倍率折算](./billing-and-quota.md#2026-12-27-上游实付成本的渠道换算)，延迟对账复用请求结算时的倍率快照。

## 2027-01-01 模型仓库上游别名

**变更前** 渠道映射、子密钥能力和计费名称分散在不同专项文档中。

**变更后** [操作与验收文档](../upstream-model-alias-design.md)记录精确别名的管理、作用范围、逐密钥调度、出站验证、计价与对账。规则由管理员预览并提交，升级不自动配置。详见[调度策略](../key-routing-strategy.md)和[提供商能力矩阵](provider-capability-matrix.md)。
