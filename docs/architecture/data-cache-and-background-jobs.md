# 数据库、缓存与后台任务

> 文档状态：代码事实基线
> 事实基线日期：2027-01-01
> 主要代码来源：`model/main.go`、`common/database.go`、`common/redis.go`、`model/channel_cache.go`、`model/sync.go`、`service/system_task.go`、`service/task_polling.go`、`main.go`
> 关联详细文档：[`system-overview.md`](./system-overview.md)、[`authentication-and-authorization.md`](./authentication-and-authorization.md)、[`tasks-and-plugins.md`](./tasks-and-plugins.md)、[`../rate-limiting.md`](../rate-limiting.md)

## 1. 功能目标和边界

NexusTok 将主业务数据库、日志数据库、Redis 和进程内缓存分开使用。数据库保存用户、渠道、Token、任务、插件、选项、订阅和日志等权威状态；缓存用于降低查询成本和提供限流/路由索引；后台任务负责周期性维护、同步和异步任务推进。

缓存命中不能被视为数据库事实。文档中的“回退”表示代码存在回源路径，不表示所有节点都能自动获得相同的内存状态。

### 7.5 2026-10-02 平台站点 Capture 会话与跨节点占用

**变更前**：平台站点自动配置的短期凭据缓存只有记录级删除语义；同一
`capture_id` 被两个并发渠道保存请求解析时，Redis 节点之间没有统一的占用者校验。

**变更后**：

- Capture 记录继续位于 `platform-site-capture` 命名空间，TTL 为 10 分钟，凭据使用现有
  `PlatformSiteCredential` 加密结构保存，不新增数据库列或持久化 claim 字段。
- `HybridCache` 增加 `TryClaim`、`ClaimMatches`、`ReleaseClaim` 和 `DeleteClaim`：
  Redis 使用命名空间下的 `<capture_id>:claim`、`SET NX`、TTL 和比较删除；无 Redis
  时由同一进程的互斥锁和过期时间提供互斥。过期记录清理会同时删除记录和 claim。
- `ResolvePlatformSiteCapture` 解密并校验成功后才申请内部 claim token；只有持有该 token
  的请求可以消费记录。新建或编辑渠道在后续校验、数据库保存和入队失败时释放 claim，
  成功保存后删除记录并释放 claim。claim token 使用 `json:"-"`，不发送给浏览器。
- 后台资源同步不依赖 Capture claim。它按渠道同步锁执行，密码会话清理失败只告警，
  不覆盖已成功资源快照或将凭据改为失效；资源失败、部分分页失败仍按最近成功快照
  回退规则处理。

### 7.6 2026-10-03 平台认证流程与临时密码材料

**变更前**：认证流程完成后的表单字段和后台密码同步的临时材料边界没有在缓存与后台
任务文档中分开描述，容易把流程输入、长期凭据和本轮会话材料混为同一份缓存数据。

**变更后**：

- 有 `platform_site_auth_flow_id` 时，前端只提交流程元数据；后端以流程解析结果生成
  最终账号和加密凭据。旧客户端残留用户名不改变流程身份，密码、Token、Cookie、
  Session ID、Admin Key 等真实材料不能与流程混用；
- 后台密码同步仍按渠道同步锁执行，每轮直接用账号密码建立临时会话；临时
  Access/Refresh Token、Cookie 和 Session ID 只保留在本轮内存会话，资源读取和快照
  写入路径结束后清理，不写入长期凭据或 Capture 缓存；
- NewAPI/Sub2API 的 Cleanup 告警不删除缓存中的最近成功资源快照，也不把账号直接
  改为凭据失效。Capture 登录态属于用户既有浏览器会话，仍由 Capture 缓存和一次性
  claim 管理，不进入后台密码会话清理；
- 本次没有新增数据库字段、缓存键或迁移；现有 Redis/内存回退语义不变。

### 7.7 2026-10-03 Sub2API Relay 地址与资源快照边界

**变更前**：后台同步只按原始管理地址解析页面配置，页面重定向到独立 Relay
域名时，相对 `api_base_url` 可能解析错误；严格站点的登录请求还可能因额外字段返回
`400 INVALID_REQUEST`，失败阶段与最近成功快照的关系不够明确。

**变更后**：

- 页面请求保留最终 URL，相对 `api_base_url` 以最终 HTML 页面地址解析。页面声明的
  Relay 只有在与最终页面来源或原始管理地址协议、主机和有效端口一致，或与原始管理
  地址满足严格直接 `api.` 父子域关系时才进入会话；未经页面明确声明的第三方地址
  继续拒绝，并保留 SSRF、端口和重定向校验；
- 管理地址用于登录、当前用户、分组、用量和 Key；若最终页面来源与明确 Relay 同源，
  本轮管理请求根地址使用该可信最终来源，但持久化管理地址不变。Relay 地址只用于
  单 Key `/v1/models` 或最终转发。Relay 模型探测成功后才更新 Key 能力、资源表和
  父渠道模型并集；Relay 请求清空 Cookie Jar，只发送当前 Key 的认证 Header；
- Sub2API 普通邮箱登录首请求只发送 `email/password`，首路由仅在 404/405 时回退
  `/auth/login`；400 `INVALID_REQUEST` 不触发路由或主体重试。公开设置只在上游明确
  要求条款时读取；
- 资源读取、分页、模型探测或同步写库失败时，清理本轮密码会话但不删除最近成功
  快照、不把资源错误改写为凭据失效，也不执行错误的密钥缺失判定。

### 7.8 2026-10-04 Capture Helper 等待与浏览器会话生命周期

**变更前**：Helper 在上游 DOM/SPA 登录态形成前立即执行，临时未登录可能调用完成接口
提交错误，短期 Capture Session 从 `pending` 变为 `failed`；页面脚本来源、Helper 重试
和 Sub2API IndexedDB 客户端 ID 的生命周期没有在缓存文档中分开记录。

**变更后**：Capture Session 仍使用现有短期加密缓存和一次性 claim，不增加数据库字段。
Helper 在 `DOMContentLoaded` 后启动并持续等待；候选为空、当前用户接口暂时失败、
Cookie 尚未形成或 Cloudflare/Turnstile 尚未结束时只显示脱敏状态并自动/手动重试，
不会改写缓存状态。会话过期、来源/版本不匹配和完成回传硬错误才进入失败路径。Capture
成功后凭据继续使用现有加密结构，渠道保存成功消费记录，校验或入队失败释放 claim。

NewAPI 的浏览器态候选允许从 `uid`、页面用户状态和 JWT 得到数字用户 ID，并使用
`New-Api-User + Cookie` 验证当前用户；Helper `1.7.0` 会合并当前页面可见 Cookie
与同站 `GM_cookie` 结果，回传只保留扁平身份字段。Sub2API 的 Session Restore 允许读取
`sub2api-auth-coordination/values/sub2api_auth_client_id` 并发送
`X-Sub2API-Auth-Client`。浏览器 Capture 的 Cookie、Session 和 Token 属于用户已有会话，
不进入后台账号密码同步清理，也不写入长期诊断。

无扩展页面桥接的脚本不把 Capture Secret 放入脚本地址。若上游登录重定向导致 handoff
查询参数丢失，桥接脚本会通过 `window.opener.postMessage` 向活动管理页请求一次性
handoff；管理页仅在窗口、Origin 和 Capture ID 匹配时回复。跨源 `javascript:` 导航
被浏览器拒绝时，前端复制不含敏感值的短启动片段；片段在上游页面上下文请求一次性桥接
脚本后再执行。该复制降级不会改变 Capture 缓存的 TTL、claim 或一次性消费语义。

### 7.9 2026-10-05 旧版浏览器采集路径与缓存边界

**变更前**：Capture Session 的缓存和 claim 生命周期已经独立于后台同步，但
Dashboard Refresh、Sub2API Refresh Token 与 Session Restore 仍有固定路径假设，反向
代理子路径未在所有浏览器认证分支共享。

**变更后**：所有浏览器认证分支继续读写同一个短期加密 Capture Session，不新增缓存键、
数据库字段或持久化明文凭据。NewAPI Refresh、Sub2API Refresh 和 Session Restore 统一
从 handoff、`api_base_url`、页面配置、当前页面和存储状态推导 API 前缀，并通过同源
JavaScript/性能资源发现兼容路径。候选调用只扩大路径兼容性，不改变一次性 claim、10
分钟 TTL、用户/渠道绑定、Origin/Helper 版本校验或桥接来源校验。

未登录、SPA 状态尚未形成、WAF/Turnstile 或临时上游错误仍保持 `pending`，不会写入
永久失败，也不会删除最近成功资源快照。成功保存后仍消费 Capture 记录；后续校验、数据库
保存或入队失败仍释放 claim。浏览器登录态不进入后台密码同步 Cleanup。

### 7.10 2026-10-05 Sub2API 页面声明 Relay 与资源快照

**变更前**：缓存和后台任务只描述了管理地址页面发现，没有明确
`custom_endpoints` Relay 声明的匿名复核，也没有把管理面成功、Relay 模型探测失败和
最近成功快照的关系写清楚。

**变更后**：Capture 完成时服务端不把客户端 `relay_base_url` 当作事实，而是匿名重读
`record.BaseURL` 页面并解析 `custom_endpoints`/`customEndpoints`；页面未声明、协议/端口
不匹配或页面不可读时拒绝外部 Relay。持久化仍只使用已有加密凭据、短期 Capture 缓存和
一次性 claim，不新增数据库字段或明文凭据缓存。

后台同步将管理地址用于 `/api/v1/...` 身份、分组、用量和 Key 请求，将页面声明 Relay
用于 `/v1/models`；Relay 请求不复用管理 Cookie、Bearer、Origin、Referer、
`X-Requested-With` 或 `X-Auth-Session`。Key/模型部分失败只写入资源级
`partial/stale`、`using_snapshot` 和脱敏原因，保留最近成功快照。指定站点验收读取到
7 条 Key 且 7 条 `ModelsSynced=true`，渠道仍启用并保留可用模型；本轮未在日志、
诊断或额外明文缓存中保存敏感值，认证凭据和完整 Key 仍遵循既有整体加密保存边界。

## 2. 数据库选择和迁移

### 主数据库

`model.chooseDB("SQL_DSN", false)`支持：

- SQLite：未设置 `SQL_DSN` 或使用本地配置时使用 `common.SQLitePath`；
- MySQL：使用 `SQL_DSN`，补充 `parseTime=true`；
- PostgreSQL：使用 `postgres://`/`postgresql://`，关闭不兼容连接代理的隐式预处理配置；
- ClickHouse：主数据库明确拒绝。

### 日志数据库

`model.InitLogDB`通过 `LOG_SQL_DSN` 选择日志存储，ClickHouse 只允许用于日志库。主库和日志库分别记录数据库类型和保留字引用，业务 SQL 必须通过数据库分支兼容 SQLite、MySQL 和 PostgreSQL。

### GORM 和迁移

GORM 模型位于 `model/`。Master 启动时执行 AutoMigrate 和兼容迁移；SQLite 使用 `ADD COLUMN` 等可用路径，PostgreSQL 使用双引号保留字，MySQL/SQLite 使用反引号。涉及模型、索引、约束、Scanner/Valuer、日志库或锁的变更必须验证三种主数据库和适用的日志库。

### 生产默认数据库拓扑（2026-09-30）

**变更前**：生产 Compose 使用未固定的数据库/缓存镜像标签和仓库内默认密码，
应用、PostgreSQL、Redis 的启动顺序没有以健康状态为条件，数据目录也不是固定的
生产持久化路径。

**变更后**：生产 Compose 默认使用 `postgres:15-alpine` 作为主库，固定通过
`SQL_DSN=postgresql://...@postgres:5432/nexustok` 连接；Master 启动时仍由现有
`model.InitDB` 执行 GORM 迁移。`scripts/deploy.sh` 首次生成 `.env` 中的
`POSTGRES_PASSWORD`，后续不覆盖，数据库和 Redis 不映射宿主机端口。Compose 只负责
全新 PostgreSQL 生产实例的初始化，不负责把现有 SQLite 文件自动转换为 PostgreSQL；
已有数据切换必须先备份并单独执行数据迁移。

## 3. Redis 与内存缓存

Redis 由 `common.InitRedisClient` 初始化，未配置 `REDIS_CONN_STRING` 时关闭。`SYNC_FREQUENCY` 控制多种缓存/同步周期，默认和非法值回退为 60 秒。Redis 可用于：

- 用户鉴权和 Session 快照、版本栅栏和撤销 tombstone；
- Token、订阅、选项或其它业务缓存；
- 渠道/模型和 Routing Key 辅助缓存；
- 全局/用户/关键操作限流；
- 通知和其它短期计数。

启用 Redis 时 `main.go` 同时启用内存缓存兼容路径；未启用 Redis 时部分路径只使用内存或数据库。限流、Session 和渠道缓存的回退语义不同，维护时必须分别查看对应模块。

### 生产默认缓存拓扑（2026-09-30）

生产 Compose 默认使用固定版本的 `redis:7-alpine`，以 `REDIS_PASSWORD` 配置
`requirepass`，并向应用注入 `REDIS_CONN_STRING=redis://:...@redis:6379/0`。
Redis 服务通过健康检查后才允许 NexusTok 启动。Redis 仍然是缓存和共享控制面，不能替代
主数据库；Redis 未配置时的关闭和内存/数据库回退逻辑保持不变。单容器 `docker run`
命令不创建 Redis，因此只表示无 Redis 兼容模式。

### v0.2.3 部署文档与依赖边界（2026-10-01）

**变更前**：多语言 README 的生产端口、镜像和单容器边界不一致，单机与多机的
PostgreSQL/Redis、Session、限流、备份和滚动升级说明不完整；发布工作流 Secret 名称
仍使用旧接口。

**变更后**：部署文档统一说明 Compose 的 PostgreSQL 15 + Redis 7 默认拓扑、内部网络
访问、`.env` 随机密码、`3030` 健康检查、named volume/逻辑备份、SQLite 不自动迁移、
多机共享外部数据库与 Redis、主节点迁移/系统任务和从节点 `NODE_TYPE=slave`。共享
Redis、独立 Redis 和关闭 Redis 的 Session/限流差异继续按现有代码事实描述。v0.2.3
依赖修复只涉及 web/Electron 依赖；未修改 GORM、数据库驱动、数据库连接、模型、迁移、
索引、约束或日志数据库边界，因此不新增数据库兼容性结论。

### v0.2.4 部署故障修复与数据清理边界（2026-10-01）

**变更前**：已有 PostgreSQL named volume 使用旧密码时，修改 `.env` 只会改变新容器
注入的连接密码，不会改变数据库角色密码；旧版部署脚本可能先启动 NexusTok 并进入
重启循环。Redis 使用容器匿名数据卷时，重建会丢失缓存和临时 Session/限流状态，容易
被误认为数据库数据仍然存在。

**变更后**：`docker-compose.yml` 的 PostgreSQL 健康检查使用当前环境变量执行 TCP
认证和 `SELECT 1`；`scripts/deploy.sh` 先启动 PostgreSQL/Redis，执行 Compose 网络
认证，认证失败时停止且不启动应用，再等待 PostgreSQL 健康后启动 NexusTok。`.env`、
`/opt/nexustok/data`、`/opt/nexustok/logs`、PostgreSQL named volume 与 Redis 缓存的
备份和生命周期边界在部署文档中明确。全新部署只能删除已核对的 NexusTok 容器、卷、
网络和目录，不得使用 `docker system prune -a`、`docker volume prune` 或误删其它监控
资源的清理方式。

本次新增的 PostgreSQL 兼容迁移只转换订阅预消费 `request_id` 的已知历史唯一对象，
不新增模型、字段或业务协议。真实 SQLite、MySQL 和 PostgreSQL 实例的版本、命令和
结果必须单独记录；未完成矩阵前不宣称三数据库兼容验证完成。

## 4. 主要缓存生命周期

| 状态 | 权威来源 | 缓存/索引 | 失效或刷新方式 |
| --- | --- | --- | --- |
| 渠道、模型和分组 | 主数据库 `Channel`、`Ability`、Routing Key | `model/channel_cache.go`、模型能力索引 | 启动预热、`SyncChannelCache`、渠道变更和模型更新 |
| 定价 | 配置、数据库价格、内置表达式 | `model.GetPricing`、价格快照 | 启动预热、价格/配置变更 |
| 用户鉴权 | `User`、Token、Session 数据库 | 用户/Token/Session Redis 快照 | auth version、Session 撤销、TTL 和回源 |
| Session | `user_sessions` | Redis Hash/快照和 tombstone | 撤销、版本变更、TTL、清理任务 |
| 限流状态 | Redis 或进程内计数器 | 固定窗口、令牌桶、并发计数 | 时间窗口、请求结束、进程重启 |
| 任务状态 | `Task`/`SystemTask` | 任务私有数据、插件生成和数据库租约 | CAS、终态写入、锁续租/过期 |
| 授权策略 | Casbin/数据库策略 | `service/authz` 内存模型 | 周期性策略同步和进程重载 |

## 5. 系统任务 Runner

`service.StartSystemTaskRunner`只在 Master 节点启动。Runner 每约 15 秒或收到唤醒信号执行：

1. 清理过期系统任务锁；
2. 到达调度间隔时汇总在线节点的同步确认，再创建到期的周期任务；
3. 为每种已注册执行器的任务 Claim 一个待执行记录，`sync_*` 记录由汇总流程单独处理；
4. 通过数据库租约和锁续租执行 Handler；
5. 写入进度、成功/失败结果和终态。

系统任务的 Type、Payload、State、Result 和 active key 由 `model.SystemTask` 持久化。单一类型已有 active 任务时通常不会重复创建；上游站点同步等任务可使用 `type:channel_id` 作为 active key。系统更新和回滚分别使用
`system_update`、`system_rollback` 类型，但共享 `system_binary_update` active key，
因此两者不能并发执行，且并发请求会复用同一条活动任务。

系统维护任务的更新、回滚和 Docker helper 都通过同一条数据库租约推进。主容器停止前，
更新 runner 创建唯一名称的 helper 容器并调用 `TransferSystemTaskLock` 转移租约；helper
启动失败时将租约转回原 runner，helper 结束时写入 `succeeded` 或 `failed` 终态。租约
丢失时旧 runner 不能继续覆盖进度或结果。

## 6. 当前已接入的后台任务

启动代码和 Controller 注册的任务包括：

- 渠道检测/定期渠道测试；
- 上游渠道模型更新和平台站点同步；
- 本站模型资料同步和价格同步，默认均关闭；
- Midjourney、Suno、视频等异步任务轮询；
- 日志清理和独立的历史系统任务清理；
- 订阅额度日/周/月/自定义周期重置；
- Session、鉴权 Artifact 和过期状态清理；
- Codex 凭据每 10 分钟检查，在临近过期时刷新；
- 渠道缓存、选项、插件、授权策略和系统节点状态同步；
- 可选的批量更新、性能监控和 pprof。
- 系统维护版本检查、二进制更新、可重复回滚、Docker 更新/回滚和 helper 接管。
- 密钥自动恢复测试：扫描统一 `routing_key_id` 的失效/自动禁用密钥，并按到期时间
  执行首次探测和确认阶段。

每个任务是否启用、运行间隔、Master 限制和失败重试由各自 Handler 的 `Enabled`、配置和系统任务实现决定，不能只根据任务名称判断正在运行。

## 2026-12-26 模型自动同步

**变更前** 上游渠道模型更新只维护渠道模型列表，缺少定期刷新本站资料和价格的任务。

**变更后** 超级管理员通过系统选项 `ModelAutoSync` 一次保存两个任务的配置。`value` 是序列化的 JSON 字符串，默认内容如下。

```json
{"metadata_enabled":false,"metadata_minutes":1440,"locale":"zh","pricing_enabled":false,"pricing_minutes":1440}
```

两个周期独立，均限 1 到 525600 整数分钟。资料语言支持 `zh`、`en`、`ja`。无效配置拒绝保存。主节点启动时及其后约每 15 秒检查一次。没有历史记录时首次启用即可排队，有记录时按上次任务的 `updated_at` 计算下一次到期时间。两类任务各有租约，任务开始时检查开关，拉取后在写入前再次检查。单项失败记录错误，等下一周期重试。

- `model_metadata_sync` 复用手动预览的候选和版本校验。资料源默认为 `https://basellm.github.io/llm-metadata/api/i18n/{locale}/newapi/` 下的 `models.json` 与 `vendors.json`，仓库根地址可由 `SYNC_UPSTREAM_BASE` 指定。只处理本站已管理模型和已启用但缺资料的模型。缺失时按上游资料新建，按需创建厂商。已有模型只更新有变化且非空的描述、图标、标签和厂商，保留端点、匹配规则和广场可见性。来源缺失或标为“保留本地”的模型跳过。版本冲突时整批回滚。
- `model_pricing_sync` 独立拉取 models.dev 公开价格，不依赖资料源命中。价格写入事务及覆盖限制见[计费与额度](./billing-and-quota.md)。两项任务沿用已有的系统任务、选项和业务表，无需迁移。

## 7. 日志存储与多节点一致性

业务日志可以单独落到日志数据库，管理员查询与普通用户视图还会依据字段清理管理员信息。计费饱和标记、密钥诊断和插件诊断等敏感信息应遵守可见性边界。

主数据库共享保证了用户、渠道、任务和系统任务租约的一致性；Redis 共享保证了依赖 Redis 的缓存/限流共享。没有共享 Redis 时，内存缓存、限流和部分 Session 观察会出现节点局部语义。

## 8. 当前限制和实际偏差

- 数据库迁移只有 Master 负责，Slave 启动成功不等于已完成迁移。
- Redis 缺失时不止一种回退：有的功能回数据库，有的只在进程内工作，有的功能会被关闭；必须按模块核查。
- 系统任务 Runner 的数据库锁和 Handler 的业务幂等是两层保护，锁丢失或重复唤醒不能被当作绝对的单次执行保证。
- 日志库支持 ClickHouse 不代表主业务库支持 ClickHouse。
- GitHub Release 检查结果仅在进程内缓存约 20 分钟，`force=true` 才会强制刷新；缓存不是
  发布事实，网络失败时只在存在最近检查结果时返回带警告的缓存。
- 系统维护不新增数据库字段或迁移。任务仍复用 `SystemTask` 的 Payload、State、Result、
  ActiveKey 和租约字段；本次涉及的 ActiveKey 幂等、租约转移和终态写入需要按现有
  SQLite/MySQL/PostgreSQL 兼容规则验证。

### 8.1 平台站点资源快照（2026-09-26）

平台站点同步按身份、分组、端点、密钥、模型和用量资源独立记录尝试时间、成功时间、
状态、来源接口、数量、脱敏失败原因、部分成功和安全验证要求。同步失败时不覆盖最近
成功值；只有完整分页和资源校验成功后才允许将未返回密钥标记为缺失。安全验证或
Admin Key step-up 拒绝读取密钥时保留旧密钥和模型快照，平台路由继续使用最近成功
快照。资源查询接口读取规范化资源表和现有 `UpstreamKey` 路由主数据，不把短期认证
流程或任何敏感凭据写入缓存响应。

旧版预览流程另有短期缓存边界：`upstream-account-preview` 默认 TTL 为 10 分钟，
预览创建的完整 Key 只在后端缓存和创建阶段使用，前端预览响应只返回脱敏 Key；前端
最终只提交 `preview_id`，一次性消费后不能重复创建。当前实现不复用该预览缓存，而是
将平台账号凭据和完整子 Key 分别加密保存，并用凭据指纹、Key HMAC 指纹和外部 ID/地址
进行刷新匹配。手动同步、排队同步和系统任务后台同步都经过同一站点锁和
`SyncUpstreamSite`，资源表记录本次尝试与最近成功时间。

平台站点资源表、`UpstreamKey`、`UpstreamKeyAbility` 和渠道模型索引构成当前路由快照；
`PlatformSiteResourceSync.UsingSnapshot=true` 或父站点 `failed/running` 但存在
`LastSyncAt` 时，表示当前读取失败而仍使用最近成功值。权限不足、step-up、安全验证、
WAF、分页中途失败或单 Key 模型探测失败不能清空旧 Key、额度、过期时间、模型和能力
快照；只有完整分页、权限有效和必要 Key 详情完成后，才允许把未返回 Key 标记为缺失。

2026-09-30 资源同步迁移后，New API Token、Sub2API 普通 Key 和 Sub2API Admin Key
分页均使用每页 100 条、最多 1000 页；其它管理资源继续使用自己的分页限制。New API
批量 Key 只补偿缺失 ID，Sub2API 列表已经返回完整 Key 时跳过详情，缺失或掩码时才
读取详情。分页或详情失败不触发 missing 判定，单 Key 模型失败只影响当前轮次该 Key
能力并保留最近成功值。该改动不新增数据库模型、字段或迁移，因此本次未新增三数据库
实例迁移矩阵；既有数据库兼容记录不能当作本次新运行结果。

### 8.2 系统维护更新缓存与租约（2026-10-13）

变更前维护页直接读取 GitHub Release，浏览器承担网络、CORS 和限流风险；系统任务没有
更新/回滚专用类型，裸机使用 `.backup` 文件，Docker 使用稳定备份容器作为回滚对象。

变更后版本检查由后端访问 `api.github.com`，默认仓库为 `c1cadaBob/NexusTok`，
支持 `SYSTEM_UPDATE_GITHUB_REPO` 覆盖，最多读取 3 页发布记录，过滤 draft 和非法 semver，
保留预发布版本。后端返回可用版本列表，更新默认选择最新的其它可用版本，回滚必须选择
列表中的其它版本；前端不能提交任意 URL、文件名或镜像地址。更新文件先写入临时目录，
校验大小、权限和 SHA256 后原子替换；裸机不创建或读取 `.backup`。

Docker 模式使用 Engine socket 和独立 helper，不启动第二个 HTTP/Redis runner。更新和回滚
先拉取目标镜像并完成可并行的无端口 preflight，再备份 `/data`、日志和 SQLite/逻辑数据库；
Redis 只作为缓存、Session 和限流控制面，
不覆盖恢复。PostgreSQL/MySQL 在裸机调用宿主工具，Docker 使用一次性数据库工具容器，
凭据只通过受控环境变量传递。备份目录默认 Docker 为 `/data/system-backups`、裸机为数据
目录下的 `system-backups`，默认保留最近 5 份，当前操作和恢复失败备份强制保留。

候选容器使用唯一 preflight/staging/failed 名称；备份失败时只清理 preflight，不停止正式
容器、不创建正式 staging、不修改 Compose 文件。Compose 模式使用 YAML AST 原子更新目标
服务镜像标签。bridge/Compose 网络先启动不发布宿主端口、无 Compose 服务标签和网络别名的
preflight 容器；通过后删除 preflight，再在旧容器停止并改名后启动正式 staging 容器，避免
自更新时与旧容器争用 `3030`。成功后删除 failed 和历史稳定 backup 容器，只保留正式目标容器。
存在 Healthcheck 时必须为 `healthy`，没有 Healthcheck 时只确认容器持续运行并标记降级；
切换前失败不恢复数据，已改变运行实例后失败才恢复旧容器和本次数据备份；恢复失败写入
`data_restore_failed` 并保留备份。helper、runner 和任务终态都只保存脱敏错误，不保存敏感
环境变量值。source/development build、Windows 正在运行的二进制和未挂载 Docker socket
的部署继续显示手动更新提示。

本次系统任务兼容性验证（2026-09-30）执行：
`TEST_MYSQL_DSN='<临时测试 DSN>' TEST_POSTGRES_DSN='<临时测试 DSN>' go test ./model -run '^TestSystemTaskDatabaseCompatibility$' -count=1 -v`。
SQLite、MySQL 8.2.0 和 PostgreSQL 15.19 均通过 AutoMigrate 二次执行、ActiveKey 并发租约、
租约转移、状态更新、终态写入和清理验证。MySQL 5.7.8、PostgreSQL 9.6 及独立日志库本次
未单独启动，不能将本次结果解释为这些最低版本或日志数据库的实测。

### 8.3 2026-10-13 Docker helper 异常清理与正式容器名边界

**变更前**：Docker 更新 helper 在数据库初始化失败后可能来不及进入业务清理函数；
数据库句柄未初始化时调用 `CloseDB()` 还可能触发空指针崩溃。更新器从异常命名的当前
容器继续派生备份名时，可能生成 `nexustok.backup.backup` 等嵌套生命周期容器。

**变更后**：`closeDB(nil)` 和 `CloseDB()` 对未初始化的主库/日志库安全返回；helper
在数据库初始化前注册基于 Docker socket 的自清理，正常终态、启动失败和初始化失败都
回收自身。更新与回滚将当前容器名规范化为正式服务基名，拒绝从 backup、staging、
preflight、failed 或 helper 容器继续切换。稳定 backup 容器不再是回滚对象；更新开始时
只清理历史遗留的 `<正式服务名>.backup`，成功后不创建、不保留新的 backup 容器。不删除
业务数据库卷、应用数据目录、日志目录或 Redis/PostgreSQL 数据。

本次只修改容器生命周期和数据库关闭防护，不新增数据库字段、缓存键或迁移。已通过
`go test ./model -run 'TestCloseDB' -count=1`、`go test ./service -run 'TestDocker(Update|Updated|Readiness|Helper|Rollback|Staging|Pull)' -count=1`
和 Docker 生命周期名称/自清理回归测试。

### 8.4 2026-10-13 密钥自动恢复任务

**变更前**：系统任务没有统一的密钥级恢复调度；失效或自动禁用密钥只有在真实流量、
渠道测试或人工操作中才可能重新产生健康样本。

**变更后**：新增 `routing_key_recovery` SystemTask，由 Master 节点通过现有
`SystemTask` 数据库租约每分钟扫描到期候选。候选同时覆盖普通多密钥和平台站点
子密钥，排除手动禁用密钥和手动禁用父渠道。任务的 Payload/State/Result 继续复用
现有 JSON 字段，不新增数据库表或 SystemTask 列。Result 记录 `tested`、
`succeeded`、`failed`、`skipped`、`next_due` 数量。

恢复测试前端和后端都使用统一的显式 `routing_key_id` 选择路径。健康样本仍写入
`routing_key_healths`，新增的恢复阶段、下次测试时间、最近测试时间和确认进度字段
由 GORM `AutoMigrate` 在 SQLite、MySQL、PostgreSQL 上复用现有表扩展能力。首次失败
下次测试为 30 分钟，首次成功后最多额外确认 5 次、每次间隔 5 分钟。确认失败不中断本轮。
Redis 不保存恢复状态，也不作为恢复判定来源。

自 2026-12-24 起，`recordRoutingKeySample` 在同一事务中更新窗口并结束已恢复正常的计划，
保留 `recovery_last_test_at`。扫描时对已启用且正常的旧计划按阶段和样本统计值做条件更新，
不等下次测试到期。平台站点手动测试结束时刷新渠道列表、详情、子密钥和站点状态查询，
无需等待子密钥的 30 秒缓存过期。数据库结构保持不变。

## 9. 维护时需要同步的关联模块

修改数据库 DSN、GORM 模型、迁移、锁、缓存键/TTL、Redis 回退、日志字段、后台任务 Type/interval/lease、任务调度或多节点职责时，必须同步本文档、系统总览、任务/插件文档、鉴权/限流专项文档和偏差登记。数据库变更还要按根目录规则完成三数据库验证并记录版本与结果。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-24 | 恢复状态持久化 | 窗口正常后恢复字段可能残留 | 同一事务结束计划，扫描清理旧状态，测试结束刷新子密钥 | `routing_key_healths` 及前端查询 | SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 和组件测试 |
| 2026-09-25 | 初次建立 | 仓库中没有统一功能原理基线 | 建立数据库选择、缓存生命周期、系统任务 Runner 和后台任务入口说明 | `model/`、`common/`、`service/system_task.go`、`main.go` | 数据库初始化、Redis、Runner 和启动注册代码静态核对 |
| 2026-09-26 | 平台资源同步补充 | 平台站点同步主要以单个总快照和站点状态表示 | 增加资源类型独立状态、最近成功快照保留、完整分页缺失判定和安全验证失败回退基线 | 平台站点缓存、同步任务、资源查询 | `service/upstream_site.go` 当前快照逻辑与新增资源模型设计核对 |
| 2026-09-27 | NewAPI 类平台资源失败持久化 | 认证成功后的 Token 分页失败可能阻断身份/余额保存，Cookie 轮换和资源失败状态无法稳定写入；失败轮次与最近成功时间边界不清晰 | 先保存认证轮换凭据，再按身份、用量、密钥和模型写入可用部分快照；分页/权限/安全验证失败保留旧密钥和能力，不执行缺失判定，不更新 `last_sync_at`，资源表保留最近成功时间和本次失败状态 | 平台站点数据库快照、后台同步、渠道缓存和路由模型索引 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`model/platform_site_resources.go`、SQLite 回归测试 |
| 2026-09-27 | 平台站点代理出站与快照边界 | 平台站点同步没有使用渠道代理，代理导致的网络失败无法与资源快照状态分开核对 | 同步、认证和 2FA 使用渠道 Transport；代理配置错误在同步阶段单独记录，认证成功后的资源失败仍按资源类型落库并保留最近成功快照；不修改资源表结构 | 渠道 4 代理同步、渠道 5 认证诊断、平台站点资源缓存和后台任务 | `service/upstream_site.go`、`service/platform_site_auth_flow.go`、`service/upstream_site_test.go` |
| 2026-09-29 | 补充旧版预览缓存与当前平台资源快照关系 | 文档只描述当前资源表和失败回退，未把旧版 `upstream-account-preview`、完整 Key 临时边界、加密存储、HMAC 指纹与后台同步方式放在同一条缓存链路中 | 明确旧版预览缓存 10 分钟 TTL 和一次性消费；当前凭据/完整 Key 加密保存并以指纹和外部 ID 匹配；手动、排队、后台同步共用站点锁；资源失败保留最近成功 Key、额度、过期时间、模型和能力快照 | 平台站点缓存、资源查询、路由候选和系统任务 | `service/upstream_site.go`、`model/upstream_channel.go`、`model/platform_site_resources.go`、旧版 `service/upstreamaccount/`、[`平台站点资源获取比较`](../platform-site-resource-acquisition-comparison.md) |
| 2026-09-30 | 旧版资源分页与脱敏 fixture 验收边界 | New API/Sub2API Key 资源最多 100 页，完整 Key 详情和分页失败边界未完全记录；脱敏资源失败和地址边界未纳入缓存快照说明 | 三类 Key 资源恢复独立 1000 页上限；完整列表优先、缺失详情补齐、资源失败保留最近成功快照；使用脱敏 fixture 验证资源状态和路由边界；不写入凭据或临时捕获文件 | 平台资源缓存、后台同步、路由快照和安全交付 | `service/upstream_site_adapters.go`、`service/upstream_site_test.go`、脱敏 HTTP fixture 和 SQLite；无数据库结构变更 |
| 2026-09-30 | 系统维护任务与缓存边界 | 维护页直连 GitHub，未有更新/回滚任务，旧版回滚会消耗 `.backup`；Docker helper 和租约接管未登记 | 后端缓存 Release 并经 Root 任务执行更新、回滚和重启；裸机稳定 `.backup` 可重复交换，Docker 使用 socket/helper、唯一候选容器和健康检查；不修改 SystemTask 表字段或新增迁移 | GitHub 缓存、SystemTask、任务租约、裸机文件交换、Docker 容器生命周期 | `service/system_update.go`、`service/system_update_docker.go`、`model/system_task.go`、`service/system_update_test.go`；未执行真实生产容器切换 |
| 2026-10-02 | Docker 自动更新端口预检 | Docker 更新在旧容器仍占用宿主端口时直接启动同端口 staging 容器，可能在任务 55% 处失败并保持旧版本 | bridge/Compose 网络增加无宿主端口 preflight 探活，正式容器只在旧容器停止并改名后启动；端口冲突错误脱敏并提示检查其它宿主进程或容器 | Docker Engine helper、系统任务终态、维护页失败原因 | `go test ./service -run 'Docker(Update\|Updated\|Readiness\|Helper\|Pull\|Staging)' -count=1`；不新增数据库表、字段或迁移 |
| 2026-10-03 | 平台认证流程与临时会话材料 | Auth Flow 表单残留字段、密码同步临时令牌和最近成功资源快照的生命周期边界未集中记录 | 流程保存只消费服务端流程身份；密码同步临时材料只在本轮会话内使用并清理；认证/清理失败不覆盖最近成功快照；Capture 登录态继续由独立 claim 管理 | 平台站点 Auth Flow、后台同步、Redis/内存缓存和资源快照 | `controller/upstream_channel.go`、`service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/newapi_password_encryption.go`、相关定向测试；无数据库结构变更 |
| 2026-10-05 | 旧版浏览器采集路径迁移 | Capture 缓存文档未记录 Dashboard Refresh、Sub2API Refresh/Session Restore 对同源脚本发现和反向代理前缀的共享边界 | 刷新与恢复分支复用 `expandedAPIPaths`、同源 JS/性能资源发现和 API 后缀剥离；保持短期加密缓存、一次性 claim、pending 重试、最近成功快照和后台 Cleanup 隔离 | Capture Session、Redis/内存 claim、浏览器桥接和平台站点资源同步 | `service/platform_site_capture.go`、`service/upstream_site_test.go`、架构/专项文档和定向测试 |
| 2026-10-12 | Docker helper 异常清理与正式容器名边界 | helper 数据库初始化失败可能留下更新辅助容器；未初始化数据库关闭路径可能空指针；异常当前容器名可能派生嵌套 `.backup` | helper 在数据库初始化前注册自清理；`CloseDB()` 对 nil 安全；更新/回滚只接受正式容器基名并固定使用单一 `<正式服务名>.backup` 槽位 | Docker 更新/回滚、helper 生命周期、数据库资源关闭 | `main.go`、`model/main.go`、`service/system_update_docker.go`、`model/main_test.go`、`service/system_update_test.go`；不新增数据库迁移 |
| 2026-09-30 | v0.2.2 生产数据库与缓存默认值 | Compose 使用浮动 Redis/PostgreSQL 标签、默认密码和未固定的应用数据路径；单容器与完整生产拓扑边界不清晰 | Compose 固定 PostgreSQL 15 + Redis 7，密码由 `.env`/部署脚本生成，服务健康后启动应用，端口为 `3030`，SQLite/无 Redis 回退和既有数据库兼容行为保持不变 | `docker-compose.yml`、`scripts/deploy.sh`、`model/main.go`、`common/redis.go`、中文部署文档 | `docker compose config`、脚本语法检查、隔离三服务栈和真实 SQLite 3.50.4/MySQL 8.2.0/PostgreSQL 15.19 矩阵已通过；生产 Dockerfile 完整构建因 `proxy.golang.org` 超时未完成，最低版本和独立日志库矩阵未覆盖 |
| 2026-10-01 | v0.2.3 部署文档与依赖边界 | 文档没有完整记录单机/多机的共享服务、健康检查、备份和故障边界；Secret 名称与项目执行环境不一致 | 文档明确 Compose 生产默认、外部多机 DSN/Redis、主从任务职责、Redis 拓扑差异和数据迁移限制；Docker 工作流改用 `DOCKER_USERNAME`/`DOCKER_PASSWORD`；web/Electron 依赖最小安全升级不改变缓存、任务和数据库代码 | `README*.md`、`docs/installation/BT.md`、`.github/workflows/docker-*.yml`、web/Electron lockfile | Bun/npm 审计、govulncheck 和隔离 Compose 三服务健康检查已通过；未修改 GORM、数据库驱动、迁移或缓存代码；推送反馈仍有 1 条中等级 Dependabot 警报，认证 API、发布镜像和多架构 manifest 待验证 |
| 2026-10-01 | v0.2.3 发布收尾 | 一次性 Dependabot 处理工作流仍在仓库，缓存与后台任务文档仍记录 #107 开放及正式发布待验证 | 删除一次性工作流；GitHub 远端安全页面确认 #107 已完成处理且没有开放警报；本次只保留发布后镜像、Release 和 Electron 工作流核验，不改变 Redis、Session、任务租约或数据库兼容行为 | `.github/release-notes/v0.2.3.md`、`.github/workflows/dependabot-v023-release.yml`、发布工作流 | 远端安全页面无开放 Dependabot 警报；正式标签推送后核验多架构 manifest、Cosign、Release 产物和镜像运行状态；未修改缓存代码、后台任务代码或数据库 Schema |
| 2026-10-01 | v0.2.4 部署故障修复 | `.env` 密码变化与已有数据库角色密码的差异可能在应用启动后才暴露；Redis 临时卷、应用数据、日志和数据库卷的清理边界不够明确 | 部署前通过 Compose 网络完成 PostgreSQL 密码认证；Redis 仍是缓存/控制面，重建时明确会丢失临时状态；文档区分 `/opt/nexustok/data`、`/opt/nexustok/logs`、PostgreSQL named volume 和 Redis 数据；全新清理不使用全局 prune 且保留非 NexusTok 资源 | `docker-compose.yml`、`scripts/deploy.sh`、`README*.md`、`docs/installation/BT.md` | SQLite、MySQL 8.2、PostgreSQL 15 的实际迁移测试、Compose 配置和脚本验证按 v0.2.4 发布报告记录；最低版本、发布工作流和远端清理未完成前不作完成声明 |

### 9.1 2026-09-26 实现校准

**变更前**：平台站点同步失败只有父渠道级错误，身份、分组、端点、用量、密钥和模型
无法分别判断是否成功；部分密钥读取失败也可能被误解为本次资源为空。

**变更后**：`PlatformSiteResourceSync` 按资源类型保存尝试时间、成功时间、来源接口、
记录数量、脱敏失败原因、部分成功、安全验证要求和是否使用旧快照。资源同步在单个数据库
事务中写入规范化资源表、`UpstreamKey`、`UpstreamKeyAbility`、渠道余额和路由模型索引；
事务失败不会产生半套新快照。

只有 Token/Key 分页和详情、模型能力全部满足当前校验时，才根据“本次未返回”更新密钥
缺失状态。New API 安全验证或 Sub2API Admin Key step-up 拒绝读取密钥时，只标记对应资源
为 `secure_verification_required` 或部分成功，保留最近成功密钥、额度和模型快照，路由
继续使用可用的旧快照。短期认证流程使用 Redis 加密缓存并以内存缓存作为既有回退，流程
TTL 为 5 分钟，取消、过期、失败和消费后均不能继续读取。

数据库验证已运行真实 SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19，覆盖新表建表、
资源快照事务、唯一键、删除清理、旧渠道升级和连续迁移。MySQL 5.7.8 和 PostgreSQL 9.6
最低版本本次未单独启动，不能将本次结果解释为最低版本实测。

### 9.2 2026-09-27 NewAPI 资源快照失败回退

**变更前**：平台站点认证和资源同步以单次总结果为主，`/api/user/self` 已成功而
`/api/token/` 分页失败时，身份、余额和已用额度可能随同资源错误丢失；CookieJar
轮换状态也可能只留在 HTTP 客户端内。权限不足、安全验证、部分分页失败和真正的账号
凭据失效没有足够明确的持久化边界。

**变更后**：认证成功后立即加密保存 `CredentialUpdate`。NewAPI FetchSnapshot 先保存
身份、余额/用量、分组和端点等已成功资源；Token 分页失败写入 `failed` 或
`secure_verification_required` 资源状态并使用最近成功快照，明文 Key 或单密钥模型
失败只标记对应资源为部分/安全验证状态。`UpstreamKey`、`UpstreamKeyAbility` 和
父渠道模型不会因空响应或非完整分页被删除或标记缺失，失败轮次不覆盖账号
`last_sync_at`。资源表中的 `AttemptedAt`、`SucceededAt`、`UsingSnapshot` 和安全验证
标记分别表达本次尝试和最近成功值。

本次没有新增数据库模型或迁移；验证以现有 SQLite 资源快照事务和服务回归为主。MySQL
和 PostgreSQL 既有资源模型兼容性验证仍按仓库数据库规则执行，未将本次服务逻辑测试
冒充最低版本数据库实测。

### 9.3 2026-09-27 平台站点代理失败与最近成功快照

**变更前**：后台平台站点同步未读取渠道 `setting.proxy`，渠道 4 的代理网络失败会在
直连阶段发生；认证和资源请求无法确认是否使用同一出站链路。

**变更后**：`syncPlatformSite` 按渠道读取代理、HTTP 协议和连接分片，并把同一 Transport
注入认证、Refresh、身份、余额、Token、Key、模型和 Admin 资源请求。代理配置无效单独
记录为渠道代理配置错误；认证失败、网络失败、安全验证、权限不足和资源失败不覆盖最近
成功 `last_sync_at`、密钥、模型、倍率、权重和能力快照。该改动未增加表、字段或迁移，
现有 SQLite/MySQL/PostgreSQL 数据结构保持不变。

### 9.4 2026-09-27 按旧版协议写入平台站点快照

**变更前**：NewAPI Token 分页从零起始参数开始时，部分站点会返回不完整或被归一化
的数据；分页、批量 Key、密钥模型和资源失败边界不清晰，可能造成旧密钥被误标缺失。

**变更后**：

- Token 列表从 `p=1&page_size=100` 开始，只有完整分页成功后才允许执行未返回 Key
  的缺失判定；分页中途失败、Key 批量读取失败或安全验证时保留旧记录；
- 批量 Key 只对缺失 ID 做单条补偿，掩码/空值不写入；旧快照中的 Secret、模型、
  倍率、权重和能力继续可用于路由；
- 认证成功后的身份、余额和用量可独立落库，分组、倍率、Endpoint、价格和 Admin
  资源失败写入 `platform_site_resource_syncs` 的独立状态；失败轮次不更新
  `last_sync_at`；
- 父渠道在没有历史成功快照时，只有本轮至少有一个完整 Secret 且模型能力已确认
  才标记成功；没有可用 Key/模型时保持 failed，但不清理身份、余额和最近成功快照。
  如果已有 `last_sync_at`，且管理面认证、身份、余额/用量和 Key 列表成功，但所有
  完整 Key 的 `/v1/models` 因 `INSUFFICIENT_BALANCE`、`GROUP_DISABLED` 等上游资源
  条件失败，则本轮仍可更新管理资源并标记父渠道同步成功；`keys` 标记为
  `partial`、`models` 标记为 `stale`，继续使用最近成功的 Key、模型能力和路由候选。
  该例外不等同于凭据失效，也不允许使用模型广场或分组目录冒充单 Key 能力。当前
  前端资源模型和数据库表结构不变，渠道代理仍复用已有 `setting.proxy` 配置。

### 9.10 2026-10-04 Sub2API 单 Key 模型探测失败与历史快照

**变更前**：Sub2API 管理面登录、Key 列表和额度读取成功，但所有单 Key
`/v1/models` 因余额不足或分组停用失败时，父渠道仍会被判定为资源同步失败，导致
已有可路由模型快照无法通过本轮“剩余额度刷新”继续使用。

**变更后**：`syncPlatformSite` 区分管理资源成功与单 Key 模型探测失败。已有
`last_sync_at` 的渠道在本轮取得完整 Secret、但模型探测全部返回
`INSUFFICIENT_BALANCE`、`GROUP_DISABLED` 等资源条件错误时，保留最近成功的
`UpstreamKey`、`UpstreamKeyAbility` 和父渠道模型并集，同时更新身份、余额、用量、
分组和 Key 资源状态。资源表记录 `keys=partial`、`models=stale`，父渠道同步状态
为成功；没有历史成功快照的新渠道仍必须等待至少一个真实单 Key 模型能力确认。
模型广场、分组模型目录和账号级模型不会被复制为单 Key 能力。

### 9.11 2026-10-14 平台站点请求级使用日志成本

**变更前**：平台站点请求按 UTC 五分钟已结束窗口主动查询上游使用日志，估算结果还会在
之后三个周期内重试；请求级处理不稳定时，Sub2API/NewAPI 的 `request_id` 也可能无法与
本地 `upstream_request_id` 对齐。

**变更后**：每条 Sub2API/NewAPI 平台站点请求在成功结算或失败记日志时只执行一次成本
处理。成功响应如果已经由平台类型解析阶段携带并确认 `actual_cost` 或 `quota`，直接
写入上游成本；没有携带成本时，复用认证会话访问 Sub2API 普通用户
`GET /api/v1/usage`，仅在路由返回 `404/405` 时回退 `GET /api/v1/admin/usage`，或访问
NewAPI `GET /api/log/self`，仅 404 或 405 时回退 `GET /api/log/`。
查询失败、空结果、权限/认证失败、日志尚未生成、非法成本或匹配歧义最终进入本地
估算路径，不创建后台重试任务。

上游请求 ID按以下顺序兼容解析：
`request_id`、`requestId`、`upstream_request_id`、`upstreamRequestId`。有可靠 ID 时优先
精确匹配；缺少 ID 时只按渠道、模型和结算时间唯一匹配，容差最多三秒。Sub2API 的
`actual_cost` 按 `common.QuotaPerUnit` 转换，NewAPI 的 `quota` 沿用本项目额度单位；
所有转换拒绝负数、NaN、无穷、溢出和非法值。

### 9.11.1 2026-10-16 Sub2API 普通用户成本接口兼容

**变更前**：请求级 Sub2API 成本查询固定访问 `GET /api/v1/admin/usage`。平台账号身份为
普通 `user` 时该接口返回 `403`，认证成功但成本查询失败，随后全部使用本地倍率估算。

**变更后**：请求级和历史窗口兼容查询都优先访问当前登录用户可访问的
`GET /api/v1/usage`；只有该路由返回 `404/405` 时才回退 `GET /api/v1/admin/usage`。
`403` 权限不足不触发管理员回退，避免把权限错误掩盖为路由兼容；成本查询失败日志只记录
脱敏后的阶段、HTTP 状态和错误码，不记录响应正文、凭据或会话信息。

请求错误不访问上游费用接口，直接写入 `upstream_cost=0` 和
`upstream_cost_source=estimated`；成功请求没有可靠密钥倍率快照时也写入
`0 estimated`，确保 root 日志成本字段不为空。有倍率快照时按“本地费用 × 上游密钥
倍率”估算。上游成本可以覆盖此前的估算值，估算值不能覆盖已保存的上游值；同一请求
上下文只启动一轮成本解析。错误日志中的估算 0 不阻止同一请求后续成功日志写入真实上游
成本。

成本映射仍保存在主数据库，`platform_site_usage_cost_window` 表记录后台对账进度；独立日志数据库、ClickHouse 和 Redis 不参与成本持久化。root 查询日志
时，服务端按请求 ID 与渠道 ID 将成本注入 `other.admin_info.upstream_cost` 和
`upstream_cost_source`；普通用户和令牌日志接口在格式化阶段移除整个 `admin_info`。
前端只用绿色背景表示上游成本、黄色背景表示估算成本，不显示来源文字。

### 9.11.2 2026-10-16 NewAPI 请求关联与成本会话复用

**变更前**：NewAPI 成本查询固定访问管理员日志 `GET /api/log/`，普通账号会因权限不足
失败；每条请求都重新执行密码登录并在查询后注销，容易触发上游
`AUTH_SESSION_ISSUANCE_LIMIT`。Relay 只捕获 `X-Oneapi-Request-Id`，Sub2API 的标准
`X-Request-ID` 无法与本地 `upstream_request_id` 精确关联。

**变更后**：NewAPI 普通账号优先读取 `GET /api/log/self`，只有真实 HTTP `404/405` 路由
缺失才回退 `GET /api/log/`；`401`、`403`、`429`、权限错误和会话限制不触发管理员回退。
响应请求 ID 保持 `X-Oneapi-Request-Id` 优先，并兼容标准 `X-Request-ID`/`X-Request-Id`。
成本查询会话按渠道在进程内缓存并串行保护，默认有效期有限且不超过已知 Token 过期时间；
认证失效才重新认证，`AUTH_SESSION_ISSUANCE_LIMIT` 进入短暂失败冷却，不重复登录。密码
登录产生的临时 Token、Cookie 和 Session ID 只保存在内存，不写回密码凭据。诊断区分认证、
权限、路由、空结果、解析失败和无匹配，日志不记录敏感材料；查询失败仍安全回退本地估算。

### 9.5 2026-09-30 系统维护任务与缓存边界

**变更前**：维护页直连 GitHub，未有更新/回滚任务，旧版回滚会消耗 `.backup`；Docker
helper 和租约接管未登记。

**变更后**：后端缓存 Release 并经 Root 任务执行更新、回滚和重启；裸机稳定 `.backup`
可重复交换，Docker 使用 socket/helper、唯一候选容器和健康检查；不修改 SystemTask 表
字段或新增迁移。

### 9.6 2026-10-02 Docker 自动更新端口预检

**变更前**：Docker 自更新在旧容器仍运行并发布宿主 `3030` 时，直接启动复用同一
`PortBindings` 的 staging 容器；Docker 会在网络编程阶段返回 `port is already allocated`，
任务停在重建容器阶段，旧容器虽然仍可运行但无法完成应用内更新。

**变更后**：bridge/Compose 网络先用移除宿主端口、Compose 服务标签和网络别名的 preflight
容器完成探活，通过后删除 preflight，再创建保留原始端口、网络别名、重启策略和 Compose
标签的正式容器。正式容器只在旧容器停止并改名后启动；启动或探活失败会移除候选容器、
恢复并重启旧容器，稳定 backup 不被覆盖。`host` 和 `container:<id>` 网络不执行并行
preflight，走停旧后启动正式容器的降级路径。错误原因继续脱敏，不写入数据库 DSN、Redis
密码、Cookie、Token、API Key 或完整环境变量值。

### 2026-10-05 Sub2API Access Token 优先与快照边界

**变更前**：平台站点缓存和后台同步没有区分“Access Token 尚可验证、Refresh Token
已失效”和“Access Token 也已失效”的场景；同步可能在刷新阶段提前失败。

**变更后**：Sub2API 先验证 Access Token，只有当前用户接口明确 HTTP 401 且存在
Refresh Token 才进入轮换；只有 Refresh Token 时直接轮换，轮换成功后再次调用
`auth/me`。因此旧 Refresh Token 不会覆盖有效的管理会话。管理面身份、分组、用量和
Key 成功时，Relay 单 Key 模型探测按独立资源状态记录；部分 Key/模型失败仍写入
`partial/stale`、`using_snapshot` 并保留最近成功 Key、能力和渠道模型。Capture
Session、加密凭据、一次性 claim 和浏览器 Cleanup 隔离不变，也不恢复旧版账号池同步。

### 2026-10-05 Sub2API 采集标量过期时间与恢复请求抑制

**变更前**：Capture 缓存记录只能稳定保留对象形式的浏览器认证字段；数字形式的
`token_expires_at` 可能丢失，且没有 Client ID 的页面可能产生无效 Session Restore
请求。

**变更后**：Helper 接受 JSON 标量认证字段并在写入加密 Capture Credential 前归一化
毫秒过期时间；只有明确存在 `sub2api_auth_client_id`、并由当前页面同源资源发现
`session/restore` 路由时才执行恢复，否则记录脱敏 `not_attempted`。该逻辑保持
Capture Session TTL、Redis/内存一次性 claim、失败 pending 语义和最近成功资源快照
不变，浏览器登录态不进入后台密码 Cleanup。

### 2026-10-05 Sub2API Capture 恢复材料与配置解析

**变更前**：缓存与后台任务说明没有区分 Cookie Client ID、IndexedDB Client ID 和
配置字符串解析失败，容易把缺少恢复材料误记为上游认证失败。

**变更后**：Capture Helper 只读取精确命名的 `sub2api_auth_client_id` Cookie、
localStorage/sessionStorage 和 IndexedDB，并在同源路由发现后才请求 Session Restore；
配置解析仅接受有限命名包裹和结构化 JSON。缺少材料仍保持 pending/not_attempted，资源
失败仍保留最近成功 Key、模型能力和渠道快照；浏览器登录态不参与后台密码 Cleanup，
不新增缓存明文凭据结构或数据库字段。

### 2026-10-05 Sub2API CSP nonce 页面桥接与缓存生命周期

**变更前**：页面桥接收到脚本后立即插入内联节点，动态 CSP nonce 尚未出现时脚本被
拦截；Capture Session 会继续保持 pending，但缺少明确的桥接失败反馈，用户容易重复
使用已无法完成的页面状态。

**变更后**：启动片段等待目标页面的 CSP nonce，监听 DOM ready、脚本节点变化并进行
有限重试；超时发送经过窗口、Origin、Capture ID 校验的失败消息，不执行无 nonce 脚本，
不调用完成接口，也不清理仍有效的 Capture Session。重新运行桥接仍复用同一短期加密
缓存和一次性 claim；成功后继续以 `https://tk.shour.bond` 管理地址读取登录态和 Key，
以页面声明的 `https://api-image.shour.bond` Relay 探测模型。管理/Relay 会话材料隔离，
浏览器采集不参加后台密码同步 Cleanup，资源或分页失败不删除最近成功 Key、模型和
可路由快照。

## 2026-12-26 管理员使用日志成本汇总

**变更前** 主库成本仅在分页读取时附加到日志。

**变更后** 管理员日志统计同库用请求 ID 和渠道 ID 的子查询聚合。分库时从日志库（含 ClickHouse）流式读取去重后的匹配对，每 400 对在主库汇总。失败不影响用量、RPM 和 TPM。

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

## 2026-12-26 避免本地请求错误触发渠道停用或影响密钥健康状态

**变更前** 请求值类型不符会被当作渠道覆盖配置错误。转换失败可能因错误码或关键词触发停用，且普通中继错误均进入密钥失败窗口。

**变更后** 中继请求值与有效规则的类型不符时返回 400 并跳过重试，错误规则仍属渠道配置问题。图像转换保留适配器分类。网关本地请求错误保留原错误日志策略，跳过渠道停用和普通中继失败采样。网络、上游及渠道故障仍按原策略处理。无变更的手动和自动恢复测试仍使用原采样逻辑。

## 2026-12-26 按 OpenAI 有效流式输出记录首响时间

**变更前** Chat 和 Completions 将首个数据帧作为首响，角色、空内容或纯用量也会提前停止计时，无首响时日志可能写入负数。

**变更后** OpenAI Chat、Completions 和以 Chat 承载的 Responses 在首个有效输出时才记首响，包括空格正文、推理、工具、拒答等。原始帧仍正常处理，无首响时文本日志省略 frt，性能统计不记录首字延迟，密钥健康采样沿用请求耗时回退。未改变其他协议的首响规则及结算行为。

## 2026-12-26 阻止渠道余额刷新间隔无效时连续轮询

**变更前** CHANNEL_UPDATE_FREQUENCY 以分钟执行但示例误写为秒。零、负数和部分超大数可导致持续轮询。

**变更后** 未设置及非正整数不启动余额刷新，正整数按分钟执行。非整数或超出 time.Duration 范围时启动校验失败。保持原有节点执行方式和手动查询接口，未启用自动清理和跨节点任务。

## 2026-12-26 为 Compose 应用容器预留三分钟停机时间

**变更前** 应用默认给在途 HTTP 请求 120 秒，但生产和开发模板未为应用显式设置停机宽限期。

**变更后** 生产、开发模板为 nexustok 设置三分钟停机宽限，部署脚本停止旧应用也指定 180 秒。数据库、Redis 与应用内部超时配置保持原样。此变更不含批量账务落库和看板关闭超时的改造。

## 2026-12-26 资金来源和令牌共同入账

**变更前** 钱包或订阅和令牌分步提交，失败时可能只有一侧变动。批量写入开启时 Redis 余额可能先于数据库变化，文本和音频用量在结算前已累计。

**变更后** `model.QuotaAccount` 为同步请求的预扣、追加、结算和退款提供共同事务。钱包按数据库余额判断首次预扣，令牌在同一事务中检查归属与可用额度。用量统计仍可批量处理，资金与令牌始终立即落库。缓存只在提交后或提交结果未知时失效。已交付的订阅超限仍扣至套餐上限，令牌按实际用量调整。原信任旁路和钱包追加预留欠费规则保持。未进入结算的失败请求同步退款，开始结算后禁止退回预扣，结果未知禁止自动重放。文本、音频和实时语音结算失败时按已确认预扣统计，管理员可查 `other.admin_info.settlement_failure` 中的应扣额、预扣额及 `commit_unknown`。旧版 Midjourney 首次结算的令牌写入失败也回滚钱包。未改变供应商能力或引入数据库迁移。

## 2026-12-26 低余额按提交后余额提醒

**变更前** 通知使用请求进入时的余额估算，正文也显示旧值。并发结算可能重复提醒。

**变更后** 结算后读取主库的余额和用户阈值，低于阈值时按用户领取一次提醒。Redis 使用 quota_reminded:<用户编号> 的 30 天标记，未启用 Redis 时使用进程内标记。Redis 故障跳过本次提醒，发送失败按本轮编号释放标记。充值、兑换、签到、人工增加额度和退款达到阈值后恢复提醒。无 Redis 时重启会清除标记，跨节点去重依赖共享 Redis。

## 2026-12-26 关闭前写回用量和看板

**变更前** 批量队列取出后丢弃写入失败的数据，定时写入与关闭不同步，看板写入失败后清空整个缓存。

**变更后** 批量只保留用户用量、次数及渠道用量。逐行提交，已回滚的行合并回队列，回执未知的行报告待核对，避免重放。看板按维度换出快照，失败行重新合并。收到退出信号即停领系统任务，HTTP 默认等待 120 秒，关闭升级连接后给处理器和在途任务额外 15 秒。随后取消周期写入，在独立 30 秒预算内优先刷新用量并重试回滚行，再写回看板，最后关闭数据库。超时记录告警，强制终止和长时间数据库故障可能丢失内存统计。钱包和令牌不依赖此队列。

## 2026-12-26 流式响应中断与重试边界

**变更前** 控制器没有在重试前统一检查下游是否已经写入。Claude 和 Bedrock 的错误可能重试生成、追加 HTTP 错误正文或退回已输出内容的预扣。

**变更后** 普通 Relay 在写出响应后或客户端断开后不再重试。首帧前的上游错误按原有状态码、渠道约束和亲和策略重试。Claude 与 Bedrock 的 Claude 流共用结束检查。SSE 事件成功写入并刷新才算送达，只有起始帧且未报告实际用量、也未执行计费工具时中断退预扣，已有正文、思考或工具输出时按可得用量结算，缺失时估算已写出文本。中断不追加成功结束帧，已开启的流发送一次目标协议的通用错误，断开时停止写入。客户端取消或写失败不记密钥失败样本。上游中断计失败，部分输出只写一条消费记录，公开 stream_status.partial_output，管理员另见 admin_info.stream_interrupted，不重复写成本和成功样本。保留零优先级跨渠道同档、原权重及自动恢复策略。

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

## 2026-12-26 充值订单快照迁移

**变更前** 充值记录只保存整数购买量与 Money，结算时依赖当时的配置。

**变更后** 主库 `top_ups` 经既有 AutoMigrate 增加可空的 `credit_quota`、`fractional_units`、`checkout_money`、`checkout_currency`、`checkout_product`，分别记录应到账额度、非整数购买量、结账金额、币种和商品。历史行保持空值，不回填或重算。只有第一次成功提交会刷新钱包缓存，独立日志库结构不变。先完成主库迁移，再统一升级支付节点，避免旧节点忽略快照。

## 2026-12-26 Stripe 币种预览缓存

**变更前** 支付预览没有按 Stripe 商品币种验证金额，订阅在事务中可能另占数据库连接。

**变更后** 仅在节点内保留当前 Stripe Price ID 的固定币种。查询失败等待 10 秒再尝试，调整价格的结账仍需从 Stripe 读取 Price 和核对返回小计。支付回调重试由支付方负责，没有增加后台任务。订阅开通复用当前事务读取套餐和数据库时间。

## 2026-12-26 订阅事务的读取顺序

**变更前** MySQL 的可重复读事务在套餐缓存未命中时，可能先读取套餐建立快照，再等待同一用户的其他购买事务提交，导致限购计数过旧。

**变更后** `CompleteSubscriptionOrder` 和 `PurchaseSubscriptionWithBalance` 都在用户加锁后才调用 `getSubscriptionPlanByIdTx`。MySQL 和 PostgreSQL 沿用 `lockForUpdate`，SQLite 仍依靠事务串行写入。保留原套餐缓存和限购条件，不增加索引、缓存键或后台对账任务。

## 2026-12-26 两步验证迁移

变更前，`two_fas.last_used_at` 同时记录动态码和备用码的使用时间，无法独立判断动态码是否已使用。

变更后，主节点 `model.InitDB` 经 AutoMigrate 为 `two_fas` 增加非空整数 `last_used_step`，历史行默认 0。首个新版本成功验证开始记录时间段，旧节点不执行这项检查。升级时先迁移主库并尽快切换全部鉴权节点。日志库无表结构变更。

## 2026-12-26 账号邮件生命周期

变更前，注册和找回密码同步发信，凭据只保存在单节点内存。变更后，`controller/misc.go` 每个进程最多并发 32 个后台任务，满载返回 503，服务关闭时在退出期限内等待。SMTP 读取同一份配置快照，从建连到完成投递限时 20 秒。任务不持久化，进程中断后需重新申请。

`model/account_email.go` 复用主库 `auth_flows`，按用途和规范化邮箱生成 HMAC 索引。短码存带盐哈希，随机重置令牌存摘要。投递完成按本次载荷和待发送状态更新，旧回调不能撤销新凭据。多节点需要共享主库及认证密钥。该路径不依赖 Redis 存储验证码。

## 2026-12-26 渠道模型保存与操作审计（已实现）

**变更前** 检测或应用上游模型变化时会重写整个 `settings`，能力索引在另一事务中刷新。ClickHouse 24.8 支持实验性 JSON，但审计读写依赖的二进制格式和查询选项在该版本不可用。

**变更后** `Channel.SaveModelUpdates` 按原始 JSON 保留未参与修改的字段。用 `lockForUpdate` 在事务中读取当前行并复核模型和配置，SQLite 依赖事务冲突处理。若快照过时，返回失败，不能用旧的检测结果覆盖新配置。模型和能力索引一起提交，成功后按原路径刷新运行缓存。没有增加任务、主库表或日志库列。

`RecordAuditLog` 仅在 ClickHouse 分支由服务端解析参数化 JSON。24.8 将结构化元数据按文本存入原 JSON 列的 `nexustok_audit_v1` 字段，避免布尔值和日期字符串被转换。该版本需要在测试或部署连接中启用 `allow_experimental_json_type=1`。25.8 使用原生字段结构。`GetAuditLogs` 兼容两种记录，保留大整数精度，读取后再按角色过滤。直接从 24.8 查询该列的外部工具需解码该字段。审计表仍无用量日志 TTL，日志写入失败不会回滚主库操作。

## 2026-12-27 使用日志、数据库和后台任务的错误信息

**变更前** 连接地址和驱动错误可能进入使用日志、任务记录和查询响应。仅在 SQL 日志处隐藏参数无法覆盖这些路径。

**变更后** `model/log.go` 的 `createLog` 在写入前处理错误与退款日志的 `content`，以及各类日志 `other` 中的诊断字段。读取时先执行原有角色裁剪，再对历史数据应用同样规则。个人和令牌查询看不到 `admin_info` 与 `root_info`，管理员保留前者，超级管理员保留两者。所有角色都使用过滤后的诊断。统计接口不返回明细，本站没有使用日志明细 CSV 导出入口。

- `model/database_error.go` 在主库与独立日志库的 GORM 方言翻译和行查询回调中保护错误。公开提示为 `Database error, please contact the administrator`。内部可沿错误链判断驱动原因，保留未找到记录、事务无效和上下文取消等既有分支。系统任务仍可识别活动键唯一冲突，ClickHouse 24.8 审计仍走原有兼容路径。
- `FinishSystemTask` 在结束任务时处理错误与结果。`ToResponse` 和实例信息读取时过滤已保存的诊断。JSON 中未涉及的业务地址和大整数保留原有编码。未新增列、索引或历史记录改写任务。
- 常规 GORM 日志可保留驱动错误码和排障提示。`DEBUG=true` 下 SQL 参数、驱动原文和上游调试正文仍可能进入进程日志。生产环境宜关闭调试并限制日志与数据库访问。此规则不能识别第三方任意自由文本中的所有敏感信息。

## 2026-12-27 路由未命中后的主库核对

**变更前** 内存索引只收录可用父渠道，普通能力查询也按启用状态过滤。无候选时无法据此判断模型是否配置。

**变更后** 缓存开启和关闭时均在首次普通选渠无结果且未报错后核对主库。先按分组和模型查询 `abilities`，包含禁用记录，并在应用层精确复核名称以消除数据库排序规则的影响。未命中再读取平台父渠道的类型、分组、模型与模型映射，按分组匹配。任一核对出错返回 503。成功选渠无额外配置查询，核对不写库、不触发同步，也不涉及日志库、表结构或后台任务。

## 2026-12-27 易支付签名和商户校验

**变更前** 易支付参数逐个写入，无法把商户与签名材料一起切换。

**变更后** Root 通过 `PUT /api/option/` 的 `payment_setting.epay` 对象提交变更项，限 PayAddress、EpayId、EpayKey 和 payment_setting 下的 epay_sign_type、epay_merchant_private_key、epay_platform_public_key。校验合并值后复用 UpdateOptionsBulk 事务，提交后一次发布到进程缓存。其他节点沿用定时刷新，存在刷新时间差。RSA 公私钥至少 2048 位，支持 PEM 和 Base64。公钥规范化为 PKCS#1 Base64，私钥用现有凭据加密函数保存，所有节点必须使用同一持久化 CRYPTO_SECRET，未单独设置时沿用会话密钥。更换加密密钥前应安排重新录入，解密失败将停用 RSA 支付。没有新增表或列。

## 2026-12-27 插件批量查询、错误字段和 Sobek 资源限制

**变更前** 动态查询缺少任意任务即返回 404。插件无法区分部分上游拒绝原因。执行槽默认 8，排队数和空闲池没有独立上限，宿主无限制读取提交和轮询响应。

**变更后** 每个引擎的 PLUGIN_CONCURRENCY 默认 8、最高 128，PLUGIN_MAX_PARKED 控制等待数量，默认取 64 与并发数四倍的较大值，最高 4096。PLUGIN_IDLE_POOL_SIZE 默认 2，负数禁用，上限为并发数。空闲实例使用弱引用，超时与取消中断的实例不复用。提交成功和轮询响应受 MAX_FILE_DOWNLOAD_MB 限制，默认 64 MiB，提交错误响应最多读取 64 KiB。单任务和批量轮询读取超限都进入既有传输失败处理，保留原租约及状态转换。

## 2026-12-27 无输出失败的结算记录和成本估算

**变更前** 消费金额为零时直接按零估算，缺少区分渠道减免与真实零用量的依据。

**变更后** 渠道开关沿用 `setting`，生成事实仅在本次尝试中保存。日志使用既有 `other` 字段。仅当消费额为零且 `empty_failure` 与 `empty_failure_waived` 同时为真，`estimatePlatformSiteUsageCost` 才从管理员字段读取合法的整数 `quota_before_waiver`，按密钥倍率快照估算。缺少必要快照或数值无效时，请求级记录仍写入估算值 0，历史重估跳过该条。即时记录与历史重估共用规则，已匹配的真实成本优先。

沿用主库资金事务和独立的日志写入流程，未增加表、迁移、缓存键、任务或历史回填。三库同库日志验证见[第八阶段](../new-api-updates-2026-11-08.md#第八阶段失败请求收费策略)，未单独验证 ClickHouse。

## 2026-12-27 请求体缓存与历史数据

**变更前** 未知长度请求先在内存读完再判定落盘。解压后的正文可能沿用压缩数据的长度，导致存储方式与实际大小不符。

**变更后** gzip、br、zstd 解压后清除压缩长度并将 `ContentLength` 置为 -1，继续限制解压后的请求大小。启用磁盘缓存并且缓存剩余额度可容纳单次请求上限时，未知长度请求先读到阈值，小于阈值保留在内存，达到阈值后按原顺序写入临时文件。其余情况沿用受限内存读取和按实际大小判定的路径。超限或写入失败清理临时文件，不重放已消费的输入。两种存储均支持 `ReadAt`，提取完整磁盘快照也不移动共享游标。请求结束时统一关闭存储。

宿主 JSON 编解码器替换覆盖模型字段和日志序列化，保留原列类型、空值与历史数据。未更改生产表、索引、迁移、Redis 键或后台任务调度。三种主库与独立日志库的实测版本和命令见[第九阶段验证记录](../new-api-updates-2026-11-08.md#第九阶段验证记录)。

## 2026-12-27 跨节点配置刷新和历史系统任务清理

**变更前** 节点依赖各自的周期加载或缓存过期，自定义 OAuth 的本地注册表没有跨节点通知。系统任务记录没有统一清理周期。

**变更后** `model/system_sync_task.go` 使用主库 `system_tasks` 中各类 `sync_*` 记录的最大 ID 作为版本。记录不占 `active_key`，允许连续写入。载荷只含来源节点名，配置仍从主库读取。写入方发布变更，重载本身不再发布。

| 同步类别 | 每个节点收到变更后的操作 |
| --- | --- |
| `options` | 串行读取选项，跳过未变更值，整组发布易支付设置。价格选项变化时失效定价和公开倍率缓存 |
| `channels` | 按内存缓存开关重载渠道，重建任务别名，清理代理客户端缓存，再刷新定价与端点 |
| `authz` | 重载 Casbin 策略，保留原权限定时刷新 |
| `plugins` | 复用任务插件编译与版本切换。部分失败时继续使用可用插件，暂不确认 |
| `oauth_providers` | 串行读取并更新自定义提供商注册表。读库失败保留上次结果，名称冲突单独处理 |
| `models` | 重新加载模型资料、厂商、定价和支持的端点 |
| `subscription_plans` | 内存模式清空计划及详情缓存。共享 Redis 模式由写入方失效，其他节点不重复扫描 |

1. `main.go` 在启动加载前读取版本。`service/node_sync.go` 每 3 秒查一次七个类别，按变化加载。启动查版本失败则首次检查补载全部。只确认加载前看到的版本，期间发生的更新下轮再处理。失败保留已确认版本，以 `reload_failed` 标记，下一轮重试，不回传原异常。
2. 节点在状态变化后主动上报，并每 30 秒写入 `system_instances.info.sync`。主节点在约 15 秒的调度周期内取在线节点各类别的最小已确认版本，完成不高于该值的待确认记录。连续更新可以合并加载。最近 90 秒内有心跳的节点参与汇总，在线旧节点未上报或信息损坏会阻止确认，无在线节点时保持待确认。失联节点恢复后按最新版本补载。
3. `GET /api/system-info/sync` 无请求参数，依次经过 `RootAuth`、`DisableCache`。`topics` 给出类别、版本、变更时间和来源节点，`nodes` 给出在线标志及各类别的已应用版本、时间、错误标记和是否追平。系统任务列表另展示进度。节点状态与主节点汇总时间可以不同。
4. 共享主库即可使用版本检查。普通写入提交后发布，若发布失败，已保存的配置仍有效，依靠各模块已有周期、缓存过期或重新加载恢复。直接改库、旧版写入不保证通知。自定义 OAuth 提供商与通知在同一事务内提交。该机制不保证瞬时撤权，也不复制进程环境变量和本地限流状态。

### 保留与删除范围

`controller.RegisterScheduledSystemTasks` 注册 `system_task_cleanup`。主节点首次调度若没有历史即入队，此后在上一条终态更新时间满 24 小时后入队。使用既有单类型活跃键和租约。超级管理员通过 `PUT /api/option/` 提交 `key=system_task_setting.retention_days` 和十进制整数 `value`，可取 1 至 2147483647，缺省 30 天。每次清理开始直接从主库取值，读取失败或值无效时停止，不回退到较短保留期。

`model.CleanupSystemTaskHistory` 只处理 `system_tasks`。要求状态为 `succeeded` 或 `failed`、`active_key IS NULL` 且 `updated_at` 严格早于当前时间减保留天数。每类保留最大 ID，供调度器计算间隔及节点获取版本。按 ID 每批至多 500 条，删除时复查状态、活跃键和时间，租约失效可取消，结果记录 `deleted_count`。用户异步任务、日志、账单及更新备份不在删除范围内。

## 2026-12-27 提供商插件和请求处理插件

**变更前** 插件同步只包含原插件源码及版本，未保存请求实例和提供商开关。

**变更后** 沿用主库插件版本、渠道设置和选项表。`request_plugin_setting.instances` 使用选项同步，默认空数组，校验通过后以原子指针整体替换。加载可早于插件注册，管理端保存时还会校验运行版本、配置及授权范围。版本同步仍走插件主题，渠道 `setting` 保存 `task_plugin_key`、`plugin_routes`、`plugin_config` 和 `request_plugins`。不同主题分别传播，升级期间应确认所有节点加载完成。无新表、后台任务或日志库变更。

`model/pricing.go` 在更新价格缓存时按启用的提供商路由汇总模型端点。候选过滤和缓存读取只读解析渠道设置，异常配置不回写。普通请求在入口固定实例与对应插件版本，渠道准备阶段取该次提供商版本。

## 2026-12-27 插件市场与版本管理

**变更前** 市场升级已有插件分两次请求保存和激活，不能在同一事务内确认管理员所见版本仍为活动版本。

**变更后** `model/task_plugin.go` 的 `InstallMarketplacePlugin` 与 `SaveTaskPlugin` 复用保存事务，指定 `sql.LevelSerializable`。活动记录与目标记录使用 `lockForUpdate`，SQLite 跳过行锁语法。市场写入还核对当前覆盖层的版本、源码摘要及启用状态，首装或由内置版本升级时要求没有活动覆盖记录。内置版本的源码和启用状态由控制器在进入事务前检查。

- 逐个插件保存并激活，保留之前的版本。同一自定义标识及版本只允许复用相同摘要的记录，冲突时该事务回滚。提交成功调用一次 `BumpSyncTopic(SyncTopicPlugins)`。来源配置沿用 `TaskPluginMarketplaceSources`，没有新表、结构迁移、独立日志库写入或后台任务。
- 市场安装及手动激活在提交后同步本节点，核对活动插件、版本、摘要及注册错误。注册失败会明确提示已保存，数据库不会自动回退。其他节点按插件主题异步加载，需分别查看运行状态。
- 管理页刷新插件列表、受影响的详情、图标、版本、渠道选项和请求处理实例等查询。浏览器负责[批量复核和重试](./tasks-and-plugins.md#批量更新和失败处理)，不在数据库持久化批次或安装来源。

## 2026-12-27 插件响应与流式转换

**变更前** 提供商没有跨事件状态。多个流并发写日志时，共享计数和日志切换标记可能发生数据竞争。

**变更后** 单次响应在内存中保存所选版本和显式返回的 `state`，不写入数据库、Redis 或其他请求。模型获取也固定本次版本。沿用原插件重载机制。`logger/logger.go` 改用原子计数和原子标记，只允许一个写入方发起本轮日志切换。日志格式、保留策略及后台清理计划不变。

## 2026-12-27 长请求的上游成本关联

**变更前** 首次查询早于上游日志落库时直接估算。

**变更后** `lookupPlatformSiteUsageCost` 在精确 ID 首次查空或不匹配时释放渠道会话锁，按 250 毫秒、750 毫秒和 1.5 秒间隔最多复查三次。四次查询共用原有 8 秒上下文，保留现有会话失效处理。后续迟到记录通过单独登记的成本对账 SystemTask 处理。真实上游值与估算仍共用原请求映射，只有管理员日志显示来源和脱敏原因。

## 2026-12-27 上游成本延迟对账和会话缓存

**变更前** 平台站点成功结算后最多等 250 毫秒补查一次精确 ID。New API 等平台的异步用量日志晚于该时限写入时会一直保留估算。NewAPI 密码成本查询会话最多缓存 10 分钟，生产上观察到 `AUTH_SESSION_ISSUANCE_LIMIT`。

**变更后** 即时查询对精确 ID 的空结果或无匹配结果，在最多 2.5 秒内按 250 毫秒、750 毫秒和 1.5 秒间隔补查。已知 Token 到期时间仍优先，平台会话仍只在单进程内按渠道序列化保护，不放入 Redis 或持久化凭据。未匹配窗口的后台重试恢复为主库 SystemTask，每 5 分钟读取一个已完成的 UTC 五分钟日志窗口并重试未命中项，最多重试三次。系统没有平台站点时不创建该任务。环境变量 `PLATFORM_SITE_USAGE_COST_SYNC_TASK_ENABLED` 控制开关，`PLATFORM_SITE_USAGE_COST_SYNC_TASK_INTERVAL_MINUTES` 控制间隔，默认开启、默认五分钟，间隔下限一分钟。成本仍只写主库，管理日志在查询时从该映射注入。

## 2026-12-27 使用日志上游成本权限

**变更前** 列表和统计仅按视图区分成本权限。

**变更后** `LogFilter.ForUser` 让本人用量和成本共用登录 ID，忽略外部用户名、用户 ID 和渠道条件。只有 root 执行成本查询，继续复用同库子查询及独立日志库分批汇总。前端列表和统计缓存区分账号、范围与成本权限，切换范围不沿用其他范围的金额。

## 2026-12-27 上游实付成本的渠道换算

**变更前** 成本窗口会重新查询已确认的请求，且没有渠道倍率快照。

**变更后** `ResolvePlatformSiteUsageCost` 将结算时的渠道倍率放入消费日志 `other.root_info.platform_site_conversion_ratio`。后台分批读取主库已确认的请求，整窗都已确认时跳过上游访问。存在待核对项时仍用完整邻近日志判断唯一性。补账优先使用快照，无快照的旧待核对记录用当前倍率。主库写入已折算的整数金额，事务内保护首次确认的实付，汇总和逐条查看不再乘倍率。无表结构变更。

## 2027-01-01 模型仓库上游别名

**变更前** 渠道缓存与任务插件维护各自视图，仓库没有关联上游原名的独立数据。

**变更后** 主库 `model/main.go` 迁移 `UpstreamModelAlias`。表 `upstream_model_aliases` 使用范围与精确原名的摘要作主键，按 `model_id`、`channel_id` 建索引。已有记录不会自动生成规则。删除渠道清理该范围关联，删除或改名标准模型先检查引用。官方资料同步按批检查关联，价格自动更新排除已登记原名。

`model.EditModelAliases` 在 `metadataTransaction` 内复核有序快照摘要。成功后 `PublishChannelChanges` 刷新本地，其他进程读取 `sync_channels`。无内存渠道缓存时仍加载规则。读取失败保留上一索引，节点不确认新版本并在约 3 秒后重试。规则摘要与预览快照摘要独立。已用两个进程连接同一隔离 PostgreSQL 数据库，在开关缓存两种模式下观察新增及移除。

隔离环境分别验证 SQLite 3.50.4 配独立 ClickHouse 24.8.14.39、MySQL 8.0.46 和 PostgreSQL 15.19 后两者配同引擎独立日志库。每组运行新库初始化与再次启动，以及 v0.2.13 建库写入样本、升级、再次启动。核对旧模型、渠道、日志、模型唯一索引、别名表和重复主键约束。ClickHouse 测试库启用实验 JSON 类型。未新增日志表或独立后台任务。
