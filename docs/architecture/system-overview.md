# 系统总览与请求生命周期

> 文档状态：代码事实基线
> 事实基线日期：2027-01-01
> 主要代码来源：`main.go`、`router/main.go`、`router/`、`middleware/`、`controller/`、`service/`、`model/main.go`、`common/`
> 关联详细文档：[`README.md`](./README.md)、[`authentication-and-authorization.md`](./authentication-and-authorization.md)、[`data-cache-and-background-jobs.md`](./data-cache-and-background-jobs.md)

## 1. 功能目标和边界

NexusTok 是一个 Go AI API Gateway。Go 进程对外提供管理 API、统一 Relay API、任务和插件协议，负责身份识别、权限、渠道选择、上游协议适配、计费、日志和后台任务。`web/` 是管理面板，`electron/` 是桌面封装，`relaykit/` 是独立 Go 模块，三者都不是主数据库或计费权威。

本文档描述模块边界和请求总链路，不替代鉴权、路由、计费、插件协议的参数级契约。

## 2. 进程启动与资源初始化

入口是 `main.main`。当命令行为 `plugin` 时进入 `pkg/jsplugin.RunCLI`；普通启动顺序如下：

1. 设置 `relaykit` 日志和系统错误回调。
2. `InitResources` 加载 `.env`，初始化环境变量、日志、倍率设置、HTTP 客户端、Token 编码器。
3. `model.InitDB` 选择主数据库并在 Master 节点执行迁移。先读取同步版本，再初始化 Casbin 授权、密码加密和 Setup 状态。
4. 初始化选项、日志数据库、Redis、性能指标、系统监控和 i18n。
5. 启动鉴权产物清理、渠道缓存、选项同步、插件同步、跨节点版本检查、授权策略同步和数据看板。
6. 按配置启动渠道自动更新、Codex 凭据刷新、订阅额度重置、节点状态上报。
7. 注册渠道检测、上游模型更新、模型资料与价格自动同步、密钥自动恢复测试、异步任务轮询、历史系统任务清理和系统维护更新/回滚
   等系统任务，启动
   `service.StartSystemTaskRunner`。
8. 创建 Gin Server，配置可信代理、Request ID、版本、i18n、日志和静态前端，再由
   `router.SetRouter` 安装路由。以 `system-update-helper` 子命令启动时走最小初始化路径，
   只为 Docker 更新 helper 准备数据库、任务租约和 Docker 操作，不启动 HTTP、Redis
   runner 或其它后台服务。

主节点和从节点的职责由 `common.IsMasterNode` 及各个任务实现共同控制。系统任务 Runner 只在 Master 节点启动；从节点可以提供请求服务，但不能被文档理解为拥有独立的迁移、调度或账务权威。

## 3. 模块职责边界

| 层 | 当前职责 | 不应假设拥有的权威 |
| --- | --- | --- |
| `router/` | 声明路径、HTTP 方法、中间件顺序和协议入口 | 不负责最终鉴权、渠道选择或结算 |
| `middleware/` | CORS、解压、请求体保护、Token/Session、限流、分发、插件 pinning | 不替代 Controller 的参数业务校验 |
| `controller/` | 解析请求、组装 DTO、调用 Relay/Service、写 HTTP 响应 | 不应被视为上游协议实现本身 |
| `service/` | 计费、鉴权会话、任务轮询、系统任务、系统更新和跨模型业务流程 | 不直接改变 Relay DTO 的协议语义 |
| `model/` | GORM 模型、数据库查询、迁移、锁、缓存索引和持久化状态 | 缓存不是数据库最终权威 |
| `relay/` | Relay 生命周期、Adaptor 调用、协议转换、流式处理、Usage 和错误映射 | 不拥有数据库连接或插件持久化权限 |
| `relaykit/` | DTO、Relay Format、转换器和独立公共类型 | 不依赖根模块的数据库、配置、鉴权或计费 |
| `pkg/jsplugin/` | Sobek 编译、校验、注册、路由和 Generation Pinning | 不拥有 fetch、文件系统、数据库、计费和结算 |
| `web/` | 管理页面、配置和用户操作展示 | 前端状态不能替代服务端校验 |
| `electron/` | 桌面壳和本地启动/访问体验 | 不改变 Go 网关的业务权威 |

## 4. 路由和请求总链路

普通管理/API 请求通常经过：

```text
HTTP
  -> router/main.go 挂载的具体路由
  -> 通用中间件（Request ID、版本、i18n、CORS、解压、请求体限制）
  -> TokenAuth / UserAuth / AdminAuth / Session 相关中间件
  -> 限流和性能检查
  -> Controller
  -> Service / Model
  -> JSON 或流式响应
```

模型 Relay 请求的核心链路是：

```text
客户端请求
  -> TokenAuth
  -> ModelRequestRateLimit
  -> Distribute
     -> 解析模型、Token 模型限制和渠道约束
     -> 选择用户组、Auto Group、亲和渠道和可用渠道
     -> 建立 RelayInfo / ChannelMeta
  -> Controller.Relay 或具体 Handler
  -> Relay Format DTO 解析和请求校验
  -> 渠道模型映射、参数/Header 覆盖和协议转换
  -> Adaptor.DoRequest / WebSocket / Task Plugin
  -> 上游响应转换、流式输出、Usage 统计和错误归一化
  -> BillingSession 结算或退款
  -> 消费日志、请求日志和管理员诊断字段
```

`middleware/distributor.go` 负责把选择结果放入 Context；`relay/common/relay_info.go` 的 `RelayInfo` 承载单次请求的模型、渠道、计费、转换链、Usage 和日志信息。重试时会重新初始化按尝试作用域的数据，但请求级计费、错误和诊断仍属于同一次请求。

## 5. 部署边界

### 主数据库

`model.chooseDB` 允许主数据库使用 SQLite、MySQL 或 PostgreSQL。`model.InitDB` 设置数据库类型、初始化列引用和 GORM 连接；Master 节点执行迁移，SQLite 使用本地文件，MySQL/PostgreSQL 使用 `SQL_DSN`。

### 日志数据库

日志库通过 `LOG_SQL_DSN` 单独选择；可使用 SQLite、MySQL、PostgreSQL 或 ClickHouse。主库不允许配置 ClickHouse。日志模型和日志查询必须根据日志数据库方言处理保留字和布尔值。

### Redis 与内存回退

`common.InitRedisClient` 根据 `REDIS_CONN_STRING` 决定是否启用 Redis；不少缓存和限流逻辑在 Redis 不可用时回退到进程内存或数据库。共享 Redis 才能让需要全局共享的缓存/计数在节点间共享，独立 Redis 会形成节点局部状态，具体 Session 语义见[`authentication-and-authorization.md`](./authentication-and-authorization.md)。

### 生产默认部署（2026-09-30）

**变更前**：生产 Compose 使用浮动的 PostgreSQL/Redis 镜像标签、仓库内默认密码和相对
数据目录；NexusTok 只等待服务启动，没有按数据库和缓存健康状态编排。单条 `docker run`
示例容易被误解为同时提供 PostgreSQL 和 Redis。

**变更后**：`docker-compose.yml` 是生产推荐入口，固定使用
`postgres:15-alpine`、`redis:7-alpine` 和 `c1cadabob/nexustok:latest`。部署脚本首次运行
生成权限为 `0600` 的 `.env`，保存 `POSTGRES_PASSWORD` 与 `REDIS_PASSWORD`，Compose
据此注入 `SQL_DSN` 和 `REDIS_CONN_STRING`；已有密码不会被覆盖。PostgreSQL 和 Redis
只加入 Compose 内部网络，NexusTok 依赖两个服务的 `service_healthy` 条件启动，生产
对外端口统一为 `3030`。

应用数据和由 `SESSION_SECRET_FILE=/data/session_secret` 自动生成的会话密钥持久化到
`/opt/nexustok/data`，日志持久化到 `/opt/nexustok/logs`。未设置 `SQL_DSN` 或
`REDIS_CONN_STRING` 时，代码仍分别回退到 SQLite 或关闭 Redis，以兼容裸机、测试和
既有外部数据库部署。单条 `docker run` 不会创建 PostgreSQL/Redis，只表示 SQLite/无
Redis 兼容模式。SQLite 文件不会自动迁移到 PostgreSQL；已有生产数据切换前必须备份，
并单独执行经过验证的数据迁移。

### v0.2.13 升级边界（2026-12-27）

**变更前** v0.2.12 按管理视图提供成本，平台实扣没有应用渠道充值换算倍率。

**变更后** 目标镜像为 `c1cadabob/nexustok:v0.2.13`。仅 root 可在全部和个人范围查看成本。实付按渠道倍率折算，已确认的历史实付保留原值。复用已有窗口表和日志 JSON，无需新增字段。多节点请统一升级，避免旧节点仍返回管理员成本或写入旧口径。后台补查开关与验证说明见[本版发布说明](../../.github/release-notes/v0.2.13.md)。从 v0.2.11 或更早版本升级时仍需先核对下一节的迁移事项。

### v0.2.12 升级边界（2026-12-27）

**变更前** v0.2.11 修复密钥恢复测试选模、恢复计划退出和管理端状态刷新，当时未新增数据库字段。

**变更后** 目标镜像为 `c1cadabob/nexustok:v0.2.12` 和 `c1cadabob/nexustok:latest`。
Dockerfile 通过当前 `web/` 的 Bun/Rsbuild 构建并嵌入前端。相对 v0.2.11，主库迁移涉及充值快照、两步验证、跨节点同步等。先备份并核对旧 Stripe 订单、系统任务保留期及无输出失败收费设置，再由主节点迁移并统一升级各节点。具体步骤见[发布说明](../../.github/release-notes/v0.2.12.md)。
GitHub Release、Docker 多架构镜像、Cosign 签名及 Electron 产物以标签触发后的远端工作流结果为准。发布不执行生产部署。

### v0.2.3 部署文档与发布边界（2026-10-01）

**变更前**：六种 README 的部署内容不一致，部分语言仍使用 `3000`、旧版镜像或
明文 MySQL 示例；独立文档没有完整说明 Compose 单机拓扑、多机共享服务、备份回滚、
反向代理和 Docker socket 风险。Docker Hub 工作流使用的 Secret 名称也与执行环境不一致。

**变更后**：README 和宝塔部署文档统一以 `3030`、Compose、PostgreSQL 15、Redis 7、
`.env` 中的随机密码和 `c1cadabob/nexustok:v0.2.4`/`latest` 为生产事实基线；单容器
命令明确为 SQLite/无 Redis 兼容模式。多机文档要求共享 `SQL_DSN`、`REDIS_CONN_STRING`、
`SESSION_SECRET`、`CRYPTO_SECRET`，使用唯一 `NODE_NAME`，主节点负责迁移和系统任务，
从节点使用 `NODE_TYPE=slave`。反向代理、SSE/WebSocket、可信代理、Cookie 安全、备份、
滚动升级和故障摘除边界均记录在部署文档中。Docker 工作流统一读取
`DOCKER_USERNAME`/`DOCKER_PASSWORD`。

本版本只修改 web/Electron 依赖、发布工作流和文档，没有修改数据库代码、GORM、数据库
驱动、Schema、迁移、路由、DTO 或 API 契约；因此不新增数据库兼容性结论。截至
2026-10-01，GitHub 远端安全页面已显示 Dependabot #107 完成处理且没有开放警报。
Docker 多架构发布和真实生产切换仍以 GitHub Actions 结果和实际部署验证为准。

### v0.2.3 发布收尾（2026-10-01）

**变更前**：仓库中保留一次性 Dependabot 处理与标签创建工作流，文档仍记录 #107
开放、v0.2.3 标签和发布镜像尚未验证。

**变更后**：删除一次性工作流；根据 GitHub 远端安全页面确认 #107 已完成处理且没有
开放警报。正式发布通过 `v0.2.3` 标签触发 Docker 多架构、GitHub Release 和 Electron
工作流，发布后继续核验镜像 manifest、Cosign、Release 产物和独立端口运行状态。

### v0.2.4 部署故障修复与全新部署边界（2026-10-01）

**变更前**：PostgreSQL 历史唯一约束可能以 `idx_subscription_pre_consume_records_request_id`、
`uni_subscription_pre_consume_records_request_id` 或 PostgreSQL 默认名称存在，GORM
启动迁移可能尝试删除不存在的约束并以 `SQLSTATE 42704` 失败。部署脚本会先启动应用，
已有 PostgreSQL named volume 与 `.env` 密码不一致时，应用可能反复重启。

**变更后**：主库 `AutoMigrate` 前只对 PostgreSQL 检查订阅预消费 `request_id` 的已知
历史唯一对象，在锁表事务中安全转换为独立唯一索引；未知、复合、部分、表达式、延迟或
未验证对象直接报错，不猜测删除。Compose PostgreSQL 健康检查和部署脚本都执行 TCP
密码认证，认证失败时应用不会启动，并提示恢复原密码、先同步数据库密码或执行全新
清理。全新清理只允许精确删除 NexusTok 容器、卷、网络和 `/opt/nexustok/data`、
`/opt/nexustok/logs`，不得使用无范围的 Docker prune，也不得影响 Komari 等其它资源。

本版本未新增数据库模型、字段、API 路由、DTO、Token 格式或前端路由契约。发布镜像为
`c1cadabob/nexustok:v0.2.4` 和 `c1cadabob/nexustok:latest`；用户需要在清理后自行
重新克隆仓库并执行 `bash scripts/deploy.sh`，本次不会自动部署。

### v0.2.5 Sub2API 登录服务条款兼容与发布基线（2026-10-02）

**变更前**：Sub2API 账号密码登录没有读取公开服务条款设置，二次验证阶段不会重新
读取条款版本；条款拒绝无法与凭据错误和安全验证错误稳定区分，后台同步也没有专用
状态。New API 是否读取或发送同名条款字段的边界没有在发布基线中明确。

**变更后**：仅 Sub2API 账号密码登录复用已规范化并通过安全校验的管理 Session，
读取 `GET /api/v1/settings/public`。只有 `login_agreement_enabled=true` 且
`login_agreement_revision` 非空时，才向初次登录和二次验证请求发送 `agreed_revision`；
设置接口不可用时回退旧协议。条款拒绝归类为 `login_agreement_required`，不触发主体
回退，后台同步保留最近成功资源快照。New API 不读取该接口、不发送条款字段；本版本
不发送 `not_in_cn_confirmed`，不新增数据库结构。发布镜像为
`c1cadabob/nexustok:v0.2.5` 和 `c1cadabob/nexustok:latest`。

### v0.2.6 Docker 自动更新端口预检（2026-10-02）

**变更前**：`v0.2.5` 的应用内 Docker 自动更新会复制当前容器的宿主端口映射，并在旧容器
仍运行时启动 staging 容器；Compose 默认部署中旧容器已经绑定 `3030`，因此 Docker 可能
返回 `port is already allocated`，更新任务停在重建容器阶段。

**变更后**：bridge/Compose 网络先使用不发布宿主端口、无 Compose 服务标签和网络别名的
preflight 容器完成健康检查；通过后删除 preflight，再创建保留原端口、网络别名、重启策略
和 Compose 标签的正式容器。正式容器只在旧容器停止并改名后启动，失败时恢复旧容器并保留
稳定 backup。`host` 和 `container:<id>` 网络走停旧后启动正式容器的降级路径。发布镜像为
`c1cadabob/nexustok:v0.2.6` 和 `c1cadabob/nexustok:latest`；本版本不新增数据库结构。

### v0.2.7 Sub2API 浏览器采集与页面桥接（2026-10-08）

**变更前**：Sub2API 浏览器采集主要依赖页面中的认证字段和管理 API 地址，页面公开
`custom_endpoints` Relay 配置未被统一发现和复核，管理地址与 Relay 地址可能无法明确
分离；目标站点使用动态 CSP nonce 时，页面桥接脚本在 nonce 尚未暴露时立即注入，可能
被浏览器拦截，导致 Capture Session 无法完成。

**变更后**：自动采集按 `auth_token`、`auth_user`、Refresh Token 和浏览器恢复信息的
顺序读取，并通过 `/api/v1/auth/me` 及兼容路径验证当前登录态；服务端只接受重新读取页面
后明确声明的 `custom_endpoints` Relay 地址。`tk.shour.bond` 的管理地址为
`https://tk.shour.bond`，Relay 地址为页面公开声明的
`https://api-image.shour.bond`。页面桥接等待目标页面提供 CSP nonce 后再执行，失败时
通过校验窗口来源、Origin 和 Capture ID 的消息反馈。Capture Session、加密
`PlatformSiteCredential`、一次性 claim、用户/渠道绑定和最近成功资源快照保护保持不变；
资源同步失败不会清空最近成功的 Key、模型和可路由能力，浏览器采集登录态不参与后台密码
同步 Cleanup。

本版本不恢复旧版完整 `upstreamaccount`、Preview 或 `ChannelAccount` 同步体系，不新增
数据库字段、迁移或明文凭据结构。发布验证只记录实际执行的本地命令和远端工作流结果，
不以标签推送前的静态检查代替 GitHub Release、Docker 多架构镜像、Cosign 或 Electron
产物的实际验收。

### Master/Slave

多节点必须共享主数据库。Master 负责迁移和系统任务调度，系统任务模型通过数据库租约、Claim 和状态更新避免多个 Master 重复执行。节点报告、授权策略同步和缓存同步仍有各自的刷新周期，不能把“请求可由多个节点处理”理解为所有内存状态自动一致。

## 6. 对外接口、配置和数据模型

- 管理和用户 API：`router/api-router.go`。
- Relay API：`router/relay-router.go`、`router/video-router.go`、`router/task-router.go`。
- 动态插件协议：`router/task-plugin-protocol-router.go`、`router/plugin-router.go`。
- Web 静态资源：`router/web-router.go` 和 `web/dist` 嵌入资源。
- 主数据模型：`model/*.go`，数据库类型和迁移入口在 `model/main.go`。
- 系统维护接口：`/api/system-update/latest`、`/api/system-update/apply`、
  `/api/system-update/rollback`、`/api/system-update/restart`；均由 `RootAuth()` 保护，
  使用现有 `SystemTask` 表，不新增数据库字段或迁移。
- 请求上下文和单次请求数据：`RelayInfo`、Gin Context keys、`model.Channel`、`model.Token`、`model.Task`、`model.SystemTask`。
- 运行配置：`common.InitEnv`、`setting/`、环境变量和管理端 Option。

## 7. 当前限制和实际偏差

- 路由注册不等于 Endpoint 完整实现；显式 `RelayNotImplemented` 的接口见[`implementation-deviations.md`](./implementation-deviations.md)。
- 统一请求入口中，内置 `/v1/responses` 创建入口不是普通静态 Relay 路由；Responses 插件协议由插件动态绑定，另有 `/v1/responses/compact` 和 Chat-to-Responses 内部转换，详见[`relay-routing-and-conversion.md`](./relay-routing-and-conversion.md)。
- 独立 Redis、内存缓存和多节点部署会影响限流、缓存传播和插件生成观察窗口，不能只根据单节点测试判断集群语义。
- `relaykit/` 必须独立构建，根模块的配置、数据库和计费不能下沉到该模块。

### 7.1 密钥自动恢复测试边界（2026-12-24）

失效健康状态或自动禁用状态的统一 `routing_key_id` 密钥，由 Master 节点的
`routing_key_recovery` 系统任务按到期时间测试。普通多密钥和平台站点子密钥共用
`routing_key_healths` 的最近 5 条样本窗口。首次失败间隔 30 分钟重试，首次成功后
每隔 5 分钟最多额外确认 5 次。确认失败继续本轮，窗口正常则立即结束计划。
任务结果只保存测试、成功、失败、跳过和下次到期数量，不记录密钥或上游响应正文。

恢复测试使用显式密钥选择路径，正常 Relay 路由仍过滤失效密钥。手动禁用密钥和手动
禁用父渠道始终排除。平台站点按子密钥能力和测试分组选模，没有适配模型或本地
计价失败时跳过。凭据不可解密、额度耗尽或过期等静态校验失败仍按原规则记录。
Redis 不参与恢复调度、样本保存或判定。

### 7.2 系统维护更新边界（2026-10-13）

**变更前**：维护页面在浏览器中直接请求 GitHub Release API，只能显示版本说明；
后端没有统一的版本选择和更新任务，裸机依赖 `.backup` 文件交换，Docker 依赖稳定
备份容器作为隐式回滚对象。

**变更后**：Root 管理员通过后端检查默认仓库 `c1cadaBob/NexusTok`，也可用
`SYSTEM_UPDATE_GITHUB_REPO` 覆盖。Release 检查最多读取 3 页、每页 100 条，过滤 draft
并保留规范 semver 预发布版本；维护页可直接选择目标版本。更新默认选择最新的其它可用
Release，回滚必须提交后端已查询到的目标版本。资产只接受 HTTPS 的 GitHub 官方域名，
下载和 checksum 有大小上限，二进制替换前必须完成 SHA256 校验；Docker 镜像由当前仓库
和目标 Release 标签推导，不能由前端提交任意地址或 `latest`。

更新和回滚在停止正式服务、替换二进制或切换容器前，统一创建带随机 ID 的数据备份，
覆盖 `/data`、日志目录、SQLite 主文件及 WAL/SHM，或 PostgreSQL/MySQL 逻辑导出；
备份目录默认是 Docker 的 `/data/system-backups`、裸机数据目录下的
`system-backups`，可由 `SYSTEM_UPDATE_BACKUP_DIR` 覆盖，默认保留最近 5 份。Redis
只作为缓存、Session 和限流控制面，不作为业务数据恢复源。裸机使用临时文件完成原子
可执行文件替换，失败时恢复原文件，不创建或读取 `<executable>.backup`。

Docker 部署通过 Docker Engine socket 和独立 helper 重建候选容器，先拉取目标镜像并完成
无端口 preflight 健康检查，再完成数据备份；备份失败不会停止正式容器、修改 Compose
配置或创建正式 staging。通过备份后才保存环境、挂载、
端口、网络、重启策略、入口参数和 Compose 标签。Compose 模式使用 YAML AST 原子更新
目标服务镜像标签，并在失败时恢复原始配置。普通 bridge/Compose
网络先创建不发布宿主端口、无 Compose 服务标签和网络别名的 preflight 容器完成健康
检查；通过后删除 preflight，再创建保留原始端口和 Compose 元数据的正式 staging
容器，停旧容器并改名为 failed 后才启动正式 staging 容器，避免旧容器仍占用 `3030`
时触发 Docker `port is already allocated`。成功后删除 failed 和所有遗留稳定 backup
容器，只保留正式目标容器。若已改变运行实例后失败，先恢复旧容器再恢复本次数据备份；
版本尚未切换时不恢复数据；数据恢复失败单独写入 `data_restore_failed` 并保留备份。
`host` 和 `container:<id>` 网络无法安全并行预检，按停旧后启动正式容器的降级路径执行。
helper 在主容器停止前接管系统任务租约，启动失败时把租约转回原 runner。管理响应、
任务错误、日志和手动命令不包含 `SESSION_SECRET`、`SQL_DSN`、`REDIS_CONN_STRING`、
Cookie、Token 或完整 Key。

**2026-10-19 Compose helper 挂载修复**：变更前 helper 仅复用应用容器的数据/日志挂载和
Docker Socket；即使 Compose 标签含宿主机配置路径，helper 也看不到 `/opt/NexusTok`，
任务在读取 `docker-compose.yml` 时失败。通用域名脱敏还会把文件名误显示为 `***.yml`。
变更后创建 helper 前校验 Compose `working_dir`、`config_files` 标签并解析相对路径，按
配置文件父目录去重，通过 Docker Engine `Mounts` 以相同宿主绝对路径和读写权限挂载目录；
不存在的宿主源路径由 Engine 在 helper 创建时拒绝，不会由传统 `Binds` 自动创建目录；不复制
数据库、Redis 或凭据，非 Compose 模式不增加该挂载。目录挂载支持同目录临时文件、原子
重命名和回滚；helper 在该挂载中再验证配置文件为普通文件。错误脱敏保留本地 YAML 文件路径，同时继续掩码
DSN、密码、Token、Cookie、API Key、Authorization 和上游 URL。定向与 service 全量测试通过；
生产部署时仅将 Compose 的 `nexustok` 镜像从 `v0.2.7` 改为 `v0.2.10`，先备份原 Compose
文件；PostgreSQL/Redis 未重启、容器 ID 与启动时间保持不变。部署后应用容器为 `v0.2.10`
且健康检查通过，`/api/status` 返回 HTTP 200，`docker compose config --quiet` 通过。使用
`v0.2.10` 镜像对相同宿主 Compose 目录执行隔离的读取、写入与同目录重命名测试通过，临时
文件已清理；同时验证缺失的 bind 源目录会被 Docker Engine 拒绝且不会自动创建。上述验证
覆盖 Docker Engine 目录挂载边界，但未从管理员维护 UI 创建真实更新任务，
因此生产 SystemTask/helper 的完整接管、更新和失败恢复链路仍待管理员验收。

### 7.3 平台站点管理入口与管理员钱包余额（2026-10-14）

**变更前**：平台站点渠道行的“更多”菜单没有直接进入上游管理页面的入口；钱包只
展示 NexusTok 用户自身的额度、使用量和请求数。

**变更后**：平台站点状态接口在既有管理员渠道读取权限下增加安全校验后的
`management_url`。Sub2API 进入 `/admin/dashboard`，NewAPI 进入 `/dashboard`；
服务端只接受 HTTP/HTTPS，并拒绝用户信息、查询参数、片段和未知平台地址，前端不
自行猜测路径，也不向地址附加 Cookie、Token、Admin Key 或密码。管理员可以从渠道
行“更多”菜单在新标签页打开该地址，普通用户看不到入口。

管理员的 `/api/user/self` 响应增加 `upstream_platform_balance`，按
`PlatformSiteAccount` 账号而不是 `UpstreamKey` 汇总 NewAPI/Sub2API 的本地余额快照。
手动禁用、自动禁用、同步失败但仍保留快照的账号仍计入，每个账号只计算一次，并将
美元余额通过 `common.QuotaPerUnit` 转换为系统 quota。钱包页面显示总余额、纳入统计
的账号数和最近同步时间；打开钱包不会触发上游网络同步。余额聚合失败只记录脱敏系统
错误，不影响普通钱包数据，也不会向普通用户、API Token 或非管理员上下文返回该字段。
本次不新增数据库字段、迁移、独立公开接口或认证数据暴露。

## 8. 维护时需要同步的关联模块

修改启动顺序、节点职责、路由安装或中间件顺序时，必须同步 `main.go`、`router/main.go`、对应路由和本文档。修改数据库/Redis/日志边界时同步 `model/main.go`、`common/redis.go`、缓存模型和[`data-cache-and-background-jobs.md`](./data-cache-and-background-jobs.md)。修改用户请求链路时同步鉴权、路由、计费和能力矩阵文档。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-24 | v0.2.11 补丁版本 | 版本文件和部署示例指向 v0.2.10 | 将版本文件、六份 README 和宝塔教程中的目标镜像更新至 v0.2.11，保留既有生产验收记录 | 版本说明和部署示例 | `VERSION`、`.github/release-notes/v0.2.11.md`、标签发布工作流 |
| 2026-12-24 | 密钥自动恢复 | 父渠道默认模型可能被子密钥拒绝，正常密钥仍显示计划 | 按子密钥选模，窗口正常时清除计划 | 恢复任务与管理端 | 模拟上游与组件测试 |
| 2026-09-25 | 初次建立 | 仓库中没有统一功能原理基线 | 建立启动、分层、请求链路、部署边界和限制说明 | `main.go`、`router/`、`middleware/`、`model/`、`service/`、`relay/` | `main.go`、`model/main.go`、`router/` 静态核对 |
| 2026-10-13 | 密钥自动恢复测试 | 失效或自动禁用密钥没有统一的密钥级周期测试，后台任务索引未记录恢复测试职责 | Master 注册并调度 `routing_key_recovery`，按 30 分钟探测和 5 次/5 分钟确认写入统一健康样本；手动禁用不自动恢复，Redis 不参与 | `main.go`、`controller/system_task_handlers.go`、`model/routing_key_health.go` | SQLite 定向模型/控制器测试、前端受影响组件测试；MySQL/PostgreSQL DSN 未配置 |
| 2026-09-30 | 系统维护更新与回滚 | 前端直连 GitHub 且没有后端运维任务；旧版回滚会消耗唯一备份 | 增加 RootAuth 维护接口、SystemTask 进度、GitHub 缓存/checksum、裸机稳定备份交换、Docker helper/健康检查和重启探活 | `router/api-router.go`、`controller/system_update.go`、`service/system_update*.go`、`main.go`、维护页 | `go test ./service ./model ./controller ./router`、前端定向测试；未进行生产容器切换 |
| 2026-10-13 | 按发布版本选择回滚与数据备份恢复 | 维护页不能选择任意已发布版本，裸机使用 `.backup` 文件、Docker 使用稳定备份容器；更新失败后的数据恢复边界未统一 | 后端分页读取 Release 并校验目标版本；镜像拉取和 preflight 后再备份数据、日志和主数据库，Redis 不恢复；裸机不再创建 `.backup`，Docker 只保留正式目标容器，切换失败按状态恢复旧实例和数据并记录 `data_restore_failed` | `controller/system_update.go`、`service/system_update.go`、`service/system_update_backup.go`、`service/system_update_docker.go`、维护页 | Go service 定向测试、Docker 备份/恢复边界测试和前端定向测试；未进行生产切换、Docker 真实工具容器和完整三数据库矩阵 |
| 2026-10-14 | 平台站点请求级使用日志成本 | 之前按 UTC 五分钟窗口查询上游成本并在之后三个周期重试，且请求 ID 字段兼容不完整，部分成功请求只能看到本地费用 | 每条平台站点请求完成时只处理一次成本；优先使用平台确认的响应成本，否则一次性读取 Sub2API `/api/v1/admin/usage` 或 NewAPI `/api/log/`，兼容四种请求 ID并在三秒内唯一匹配；查询失败直接使用一次性倍率估算，错误请求固定为 `0 estimated`，不再注册窗口同步任务 | `controller/system_task_handlers.go`、`service/platform_site_usage_cost.go`、`model/platform_site_usage_cost.go`、`controller/log.go`、使用日志前端 | Go 服务/模型/控制器定向测试、前端成本展示测试、真实站点管理员接口待部署环境核验；未修改日志库、ClickHouse、Redis 或数据库结构 |
| 2026-10-16 | 平台站点真实上游成本同步修正 | NewAPI 普通账号访问管理员日志接口并每次重新登录；Sub2API 标准 `X-Request-ID` 未被捕获，真实 usage 记录容易退回本地估算 | NewAPI 优先 `/api/log/self`，仅 `404/405` 回退 `/api/log/`；Sub2API 保持普通 usage 优先；按渠道串行复用内存会话，认证失效才重认证，429 使用失败冷却；保留自定义请求 ID优先并兼容标准请求 ID；查询失败安全估算且诊断脱敏 | `service/platform_site_usage_cost.go`、`service/http.go`、`relay/channel/api_request.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go` | `go test ./service ./relay/channel`；无数据库 Schema、迁移、日志库或 ClickHouse 变更 |
| 2026-12-27 | 平台站点成本延迟对账与会话节流 | 即时精确查账只补查 250 毫秒，异步落账未赶上时会留估算；10 分钟缓存可能超过 15 分钟 NewAPI Access Token 周期 | 精确 ID 补查最多等 2.5 秒，缓存期增至 15 分钟且尊重已知令牌过期；429 签发限流冷却 30 分钟；主库 SystemTask 每五分钟重试最近完成窗口、最多三轮；Sub2API、新 API 接口权限和计价单位不变 | `controller/system_task_handlers.go`、`service/platform_site_usage_cost.go`、`service/upstream_site_test.go` | New API/Sub2API 本机源码、只读生产数据库统计、SQLite/MySQL/PostgreSQL 实际实例回归 |
| 2026-10-19 | Docker Compose 更新 helper 配置挂载 | helper 没有宿主 Compose 目录挂载，无法读取/原子改写配置；错误脱敏将 `docker-compose.yml` 显示为 `***.yml` | 根据 Compose 标签校验并解析配置路径，把去重后的配置父目录按同一绝对路径 `rw` 挂载；非 Compose 不增加挂载，配置改写/失败恢复沿用原子写入；本地路径保留且敏感值继续脱敏 | `service/system_update_docker.go`、`service/system_update.go`、`service/system_update_test.go` | Go 定向/全量测试、前端 typecheck/lint/build；v0.2.10 生产容器健康、`/api/status`、Compose 校验通过，PostgreSQL/Redis 未重启；隔离 Compose 目录读写/重命名验证通过，完整维护任务未触发 |
| 2026-10-14 | 平台站点管理跳转与管理员余额 | 渠道行没有直接进入上游管理页面的入口，钱包不展示平台站点账号余额 | 平台站点状态返回经服务端校验的 `management_url`，管理员可在新标签页打开；`/api/user/self` 的管理员分支按平台账号汇总 NewAPI/Sub2API 本地余额快照，禁用账号仍计入且不触发上游同步 | `service/upstream_site.go`、`controller/upstream_channel.go`、`model/platform_site_balance.go`、`controller/user.go`、渠道和钱包前端 | Go 定向模型/控制器/服务测试、前端定向组件测试、`bun run typecheck`、`bun run lint`、i18n 同步；未新增数据库 Schema 或迁移 |
| 2026-10-02 | Docker 自动更新端口预检 | 更新流程在旧容器仍发布 `3030` 时直接启动同端口 staging 容器，Docker 会返回 `port is already allocated` | bridge/Compose 网络先用无宿主端口、无 Compose 标签/别名的 preflight 容器探活，再停旧并启动保留原端口的正式容器；`host`/`container:<id>` 网络走受控降级 | `service/system_update_docker.go`、系统任务 Docker helper、维护页错误展示 | `go test ./service -run 'Docker(Update\|Updated\|Readiness\|Helper\|Pull\|Staging)' -count=1` |
| 2026-09-30 | v0.2.2 生产默认部署 | Compose 使用浮动依赖、明文默认密码和相对目录，服务依赖未按健康状态编排；单容器示例未明确不包含外部数据库/缓存 | Compose 固定 PostgreSQL 15 + Redis 7，密码由 `.env`/部署脚本生成，应用端口为 `3030`，数据/日志使用 `/opt/nexustok` 持久化目录，单容器仅保留 SQLite/无 Redis 兼容模式 | `docker-compose.yml`、`scripts/deploy.sh`、`Dockerfile`、`VERSION`、Docker 发布工作流和中文部署文档 | `docker compose config`、`bash -n scripts/deploy.sh`、隔离三服务栈和真实 SQLite 3.50.4/MySQL 8.2.0/PostgreSQL 15.19 矩阵已通过；生产 Dockerfile 完整构建因 `proxy.golang.org` 超时未完成，远端发布以标签工作流为准 |
| 2026-10-01 | v0.2.3 安全依赖与部署发布 | README 多语言存在旧端口、旧镜像和宣传栏目；发布工作流 Secret 名称不匹配；部署文档未完整覆盖单机、多机、备份和故障边界 | 统一六种 README、宝塔文档和架构事实为 `3030`、Compose、PostgreSQL 15 + Redis 7；补充多机共享外部服务、主从职责、代理和回滚；工作流使用 `DOCKER_USERNAME`/`DOCKER_PASSWORD`；前端/Electron 依赖按本地审计结果最小升级，数据库代码和 Schema 未修改 | `README*.md`、`docs/installation/BT.md`、`.github/workflows/docker-*.yml`、web/Electron 依赖 | Bun/npm 审计、govulncheck、前端全量回归、Go vet/build/test、relaykit 构建、Compose 配置和隔离三服务健康检查已通过；推送反馈仍有 1 条中等级 Dependabot 警报，认证 API、v0.2.3 镜像、多架构 manifest、Cosign 和远端 Release 待验证 |
| 2026-10-01 | v0.2.4 部署故障修复与发布准备 | PostgreSQL 历史唯一约束可能导致启动迁移以 `SQLSTATE 42704` 失败；部署脚本可能先启动应用再暴露 `.env` 密码不一致；全新部署清理边界未集中记录 | 已知历史唯一对象在 `AutoMigrate` 前转换为独立唯一索引；Compose 健康检查和部署脚本先执行真实 TCP 密码认证，失败时不启动应用；补充 named volume、Redis 临时状态、数据/日志路径、备份、精确清理和 Komari 保护边界；发布目标为 `v0.2.4` 与 `latest` | `model/subscription_pre_consume_migration.go`、`docker-compose.yml`、`scripts/deploy.sh`、部署文档和发布说明 | SQLite 定向迁移测试、Compose 配置和脚本语法待本次完成；真实 PostgreSQL/MySQL 矩阵、发布工作流和远端全量清理结果按最终报告记录，未完成前不宣称三数据库兼容验证完成 |

## 2026-12-26 模型自动同步

**变更前** 渠道模型发现已有后台任务，模型管理的资料和价格更新需要手动发起。

**变更后** 超级管理员从模型管理的更多菜单或系统设置进入 `/system-settings/models/auto-sync`。读取和保存复用 `RootAuth()` 保护的 `GET /api/option/` 和 `PUT /api/option/`，主节点负责调度。原管理员资料预览及应用接口 `GET /api/models/sync_upstream/preview` 和 `POST /api/models/sync_upstream` 仍由 `AdminAuth()` 保护。手动取价和改价仍需超级管理员权限。

## 2026-12-26 同步两项上游压缩库更新并校正依赖清单

**变更前** 服务使用 Brotli 1.2.0 和 klauspost/compress 1.18.7，许可清单的版本和条目未跟上模块依赖。

**变更后** 服务依赖对齐 Brotli 1.2.7 和 klauspost/compress 1.20.2，更新校验和及许可清单。未变更提供商能力。

## 2026-12-26 修正风险确认框输入、价格同步分页和后台表格显示

**变更前** 风险确认框可能漏掉输入法最后一字，价格刷新会跳回首页，订阅表格在抽屉中受挤压，部分厂商名撞上翻译词条时显示错误。

**变更后** 单段和分段确认框均在组合结束及失焦时更新文本，保留逐段匹配与勾选。价格变化保留分页，越界回到末页。订阅表格禁止压缩，供应商名按原文显示。

## 2026-12-26 阻止渠道余额刷新间隔无效时连续轮询

**变更前** CHANNEL_UPDATE_FREQUENCY 以分钟执行但示例误写为秒。零、负数和部分超大数可导致持续轮询。

**变更后** 未设置及非正整数不启动余额刷新，正整数按分钟执行。非整数或超出 time.Duration 范围时启动校验失败。保持原有节点执行方式和手动查询接口，未启用自动清理和跨节点任务。

## 2026-12-26 为 Compose 应用容器预留三分钟停机时间

**变更前** 应用默认给在途 HTTP 请求 120 秒，但生产和开发模板未为应用显式设置停机宽限期。

**变更后** 生产、开发模板为 nexustok 设置三分钟停机宽限，部署脚本停止旧应用也指定 180 秒。数据库、Redis 与应用内部超时配置保持原样。此变更不含批量账务落库和看板关闭超时的改造。

## 2026-12-26 关闭前写回用量和看板

**变更前** 批量队列取出后丢弃写入失败的数据，定时写入与关闭不同步，看板写入失败后清空整个缓存。

**变更后** 批量只保留用户用量、次数及渠道用量。逐行提交，已回滚的行合并回队列，回执未知的行报告待核对，避免重放。看板按维度换出快照，失败行重新合并。收到退出信号即停领系统任务，HTTP 默认等待 120 秒，关闭升级连接后给处理器和在途任务额外 15 秒。随后取消周期写入，在独立 30 秒预算内优先刷新用量并重试回滚行，再写回看板，最后关闭数据库。超时记录告警，强制终止和长时间数据库故障可能丢失内存统计。钱包和令牌不依赖此队列。

## 2026-12-27 请求异常处理

**变更前** 主服务的异常恢复代码可能把异常值拼入响应，另有恢复中间件打印堆栈。

**变更后** `main.go` 在请求 ID 中间件外层统一挂载 `middleware.RelayPanicRecover`。请求处理发生异常时终止后续处理，内部记录可用的请求 ID、异常类型、源码文件名和行号。尚未写入响应时返回 HTTP 500，错误类型为 `new_api_panic`，提示为 `Internal server error`。已开始输出时不再追加 JSON。后台协程和进程启动不经过这个 HTTP 中间件。

## 2026-12-27 宿主编解码器与正则

**变更前** 宿主在 `common/json.go` 注入标准库 JSON，业务 Go 正则使用标准库，按路径取字段需要先准备完整字节。

**变更后** `common` 通过原 `kitutil.SetCodec` 注入 `moego/json`，按需读取请求字段使用 `moego/ojson`。原有独立路径查询与修改仍可用 gjson、sjson。两模块的 Go 业务正则使用 `moego/regexp`，依赖统一锁定 `v0.1.0-alpha.6`。独立 relaykit 的默认 JSON 编解码器仍为标准库。第三方声明见[许可证清单](../../THIRD-PARTY-LICENSES.md)，无 AVX 验证边界见[第九阶段记录](../new-api-updates-2026-11-08.md#第九阶段验证记录)。

## 2026-12-27 多实例配置生效与运维入口

**变更前** 实例心跳提供进程状态，管理员需要分别判断配置是否已传播。

**变更后** `main.go` 在主从节点启动版本检查，沿用系统实例心跳。主节点汇总在线节点的进度，并通过租约执行历史清理。所有节点应共享主库、保持时钟同步并配置唯一稳定的 `NODE_NAME`。只有从节点时仍会刷新配置，任务汇总与清理需等待主节点。

超级管理员在「系统信息」查看实例的同步状态。实例列表每 30 秒、同步状态每 5 秒刷新，手动刷新会同时查询。状态接口失败显示未知，实例仍可管理。保留天数在 `/system-settings/operations/logs` 修改。详见[后台任务](./data-cache-and-background-jobs.md#2026-12-27-跨节点配置刷新和历史系统任务清理)。

## 2026-12-27 提供商插件和请求处理插件

**变更前** 普通转发由 Go 适配器处理，Sobek 插件主要参与异步任务。

**变更后** 普通流量经分发校验后，`controller.Relay` 固定请求实例快照，`relay/requestplugin` 在解析、转换和发送前执行相应函数。类型 61 的普通提供商由高级自定义适配器发送请求，保留原渠道身份。任务、请求和提供商共用插件管理、数据库版本与节点刷新。未配置实例、未绑定提供商的流量保持原转发链路。详见[插件管理及作用范围](./tasks-and-plugins.md#2026-12-27-提供商插件和请求处理插件)。

## 2026-12-27 插件市场与版本管理

**变更前** 市场逐项上传插件，后续版本还需另行激活。

**变更后** 超级管理员选择来源后，浏览器读取索引、比较版本和复核更新。单项安装与批量更新共用 `web/src/features/task-plugins/lib/marketplace-install.ts`，经 `controller/task_plugin.go` 逐项校验并写入主库。更新由页面发起，没有定时安装、后台批次或额外外部服务。节点按原插件主题重载，详见[插件管理](./tasks-and-plugins.md#2026-12-27-插件市场与版本管理)。

## 2026-12-27 插件响应与流式转换

**变更前** 普通提供商的脚本只在请求发送前运行，收到上游数据后直接进入宿主响应处理。

**变更后** 类型 61 可按选中路由在宿主解析前调用响应函数。普通响应转换一次，流式响应按事件处理，同一尝试沿用选定版本。宿主掌握网络、输出和结算。模型预览也可使用该插件的普通转换。见[转发过程](./relay-routing-and-conversion.md#2026-12-27-插件响应与流式转换)和[模型获取](../key-routing-strategy.md#2026-12-27-插件响应与流式转换)。

## 2026-12-27 依赖修复与发布检查

**变更前** 默认分支仍使用旧版压缩、JOSE、OpenTelemetry 和桌面打包依赖。管理端锁文件亦保留旧版请求、富文本和测试工具依赖。

**变更后** 沿用 Dependabot 的 Go 模块及校验和更新，保留已迁移的 compress 1.20.2。Electron 固定 44.9.1，按主版本指定 undici 和 semver 的修复版。Web 使用 Bun 1.4.0 更新锁文件，升级 shadcn 以移除其旧版 Zod，保留原有样式入口。直接依赖变更见[许可清单](../../THIRD-PARTY-LICENSES.md)。分支审计与 GitHub 默认分支告警分别核验，不自动忽略告警。未调整供应商、路由与数据库驱动。

## 2026-12-27 多平台发布

**变更前** 各平台分别上传发布附件，任一任务失败时，用户可能已经看到缺少程序或校验文件的最新版本。

**变更后** 稳定标签由单个发布任务汇总 Linux AMD64/ARM64、macOS AMD64、Windows AMD64 后端以及 Windows 安装版和便携版，校验通过再创建 GitHub Release。Windows 校验文件包含三个程序。macOS 使用 Go 交叉编译，桌面端按 npm 锁文件安装。带连字符的版本不构建桌面端，只标记预发布，仍排除 alpha 标签推送。镜像发布独立运行。见[发布附件完整性](./implementation-deviations.md#2026-12-27-稳定版发布附件完整性)。

## 2027-01-01 模型仓库上游别名

**变更前** 管理端同步的上游模型名称、用户请求名和计费名之间主要由渠道映射建立联系。

**变更后** 模型仓库新增[上游别名](../upstream-model-alias-design.md)。主库中维护管理员确认的精确规则，内存索引与渠道同步刷新。用户按标准名授权、调度和计费，每次尝试绑定唯一出站名。管理员通过日志复核真实目标，普通用户按标准名查看请求结果。
