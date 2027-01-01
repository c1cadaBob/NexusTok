# 异步任务与 Sobek 插件原理

> 文档状态：代码事实基线
> 事实基线日期：2027-01-01
> 主要代码来源：`relay/channel/advancedcustom/`、`pkg/jsplugin/engine.go`、`pkg/jsplugin/registry.go`、`pkg/jsplugin/routing.go`、`controller/task_plugin.go`、`controller/plugin_protocol.go`、`service/task_polling.go`、`service/task_plugin_audit.go`、`service/system_task.go`、`service/system_update.go`、`service/system_update_docker.go`、`model/task.go`、`model/system_task.go`、`model/task_plugin.go`、`relay/plugin_protocol.go`、`router/task-router.go`、`router/task-plugin-protocol-router.go`
> 关联详细文档：[`../plugin-api/README.md`](../plugin-api/README.md)、[`../plugin-api/v1.md`](../plugin-api/v1.md)、[`../plugin-api/v1.schema.json`](../plugin-api/v1.schema.json)、[`../plugin-api/v1.d.ts`](../plugin-api/v1.d.ts)、[`billing-and-quota.md`](./billing-and-quota.md)

## 1. 功能目标和边界

任务系统同时支持同步 Relay、异步视频/音乐/图像任务、历史平台任务和声明式 Task Plugin。Go Host 负责网络连接、持久化、轮询、重试、鉴权、计费、结算、状态 CAS 和产物访问；Sobek JavaScript 插件只负责同步数据转换和协议呈现。

插件不是一个拥有数据库和网络权限的脚本运行环境。插件返回的 URL、Header、任务数据和 Usage 都需要 Host 校验并在 Host 约束下使用。

## 2. 任务入口和生命周期

| 阶段 | 实际入口 | 主要职责 |
| --- | --- | --- |
| 提交 | `/v1/video/generations`、`/v1/tasks/:key`、插件协议 create、历史 `/mj/*` | 鉴权、渠道选择、插件 pinning、计费预扣、提交上游 |
| 创建响应 | 同步完成、pending Response 或 Task 对象 | Host 规范化 ID、状态、模型、时间和必要的私有字段 |
| 轮询 | `service/task_polling.go`、系统任务 `async_task_poll` | 批量或单任务查询、状态解析、失败分类、CAS 更新 |
| 终态 | `SUCCESS`、失败、取消、超时等 | 结算/退款、消费日志、任务结果和 Artifact 投影 |
| 读取 | `/v1/video/generations/:task_id`、`/v1/tasks/:key`、Responses retrieve | 读取最新持久化快照，不把读取当成再次上游请求 |
| 产物 | `/v1/tasks/:key/artifacts`、`.../content`、Video content | Capability 校验、所有者/插件/任务检查、代理下载 |

异步任务的状态更新使用条件更新/CAS 思路，避免过期轮询结果覆盖较新的终态。系统任务 Runner 通过数据库租约执行批量轮询，失败分类和重试阈值以 `service/task_polling.go` 为准。

系统维护另有 Root 专属的系统任务链路：`system_update` 和 `system_rollback` 共享
`system_binary_update` ActiveKey，更新/回滚只能存在一条活动任务。任务 Handler 负责将
版本检查、下载、checksum、文件交换或 Docker 候选容器状态写入 State，并在成功或失败
时写入 Result/Error 终态。Docker 更新在主容器停止前创建 helper 并转移租约，helper
只初始化数据库、租约和 Docker Engine 操作，不启动 HTTP 服务、Redis runner 或插件。
该链路与普通用户异步任务的计费、Artifact 和插件状态无关。

`routing_key_recovery` 是另一类按分钟调度的系统任务。它由 Master 节点通过现有
`SystemTask` 类型租约单实例执行，扫描统一 `routing_key_id` 的到期恢复候选，显式
选择普通多密钥或平台站点子密钥执行一次渠道测试。排队时已恢复正常、平台子密钥无
匹配模型或本地计价失败的候选计入 Result 的 `skipped`，不增加失败样本。确认间隔
5 分钟，最多额外确认 5 次，窗口恢复正常时提前结束。恢复阶段和下次到期时间保存在
`routing_key_healths`，不使用 Redis。手动禁用密钥和手动禁用父渠道不进入候选。

## 3. 插件编译、校验和注册

插件由 `pkg/jsplugin` 读取 ECMAScript 模块，经编译、Manifest Schema/类型校验、协议/路由冲突检查后进入 Registry。内置插件位于 `plugins/tasks/`；管理员上传插件是高信任操作，启用前需要通过校验和路由生成检查。

插件可声明：

- `meta.routes`：插件拥有的原生厂商路径；
- `meta.protocols`：声明使用 Host 拥有的 `openai_responses` 或 `openai_video` 协议；
- `models`、`channelTypes`、`allowedHosts`、`baseUrl` 和 Usage Schema；
- `listArtifacts`、`buildContentRequest` 等产物方法。

Registry 发布是 generation-atomic。任务请求在开始时 pin 一个插件生成/端点/路由；请求生命周期内不能因后台重载自动切换插件对象。后台轮询可以使用较新的 active 版本，但新版本必须能够继续解析在途任务。

## 4. Sobek 运行时权限边界

当前插件契约是同步 ECMAScript 模块。插件不能直接使用 `fetch`、文件系统、`require`、`import` 或 `async`；网络请求由 Go Host 发起，持久化、重试、轮询、计费和结算由 Go 代码拥有。

Host 对插件提交请求执行：

1. 依据固定生成选择插件和渠道。
2. 调用 `buildSubmitRequest`/协议 Hook。
3. 校验 URL 是否落在渠道 Base URL 或插件允许的 Host。
4. 由 Go HTTP 客户端发起请求并解析响应。
5. 调用插件解析 Hook，再由 Host 保存任务和账务状态。

插件协议 Hook 可转换请求、响应、错误、事件和 Usage，但不能降低 Host 的认证、SSRF、请求体、并发、计费或产物授权限制。

## 5. Responses、Video 和任务产物

`openai_responses.create` 可声明 `stream`、`sync`、`background` 模式；模式能力在渠道选择前校验，不支持的形式不会进入插件 Hook，也不会计费。`GET /v1/responses/:response_id` 是统一检索入口；任务成功后 Host 执行插件的 `listArtifacts`，通过长效签名 Capability URL 将 Artifact map 注入 `renderEvents`/`renderFinal`。

Capability URL 不是上游 URL。读取时 Host 仍要加载任务、用户和插件，并按 `access` 查询参数、请求方法、Range/条件 Header 子集和 SSRF 规则执行代理。轮换 `CRYPTO_SECRET` 会使已签发 URL 失效。非终态或失败任务不会获得 Artifact map。

插件可以通过 `task.data` 暴露上游快照，但 Host 会覆盖 `id`、`object`、`model`、`status`、进度和时间等公共字段，并移除私有/遗留字段。该过程是字段级投影，不是字节级透传。

## 6. 任务轮询、超时和结算

`service/task_polling.go` 将轮询响应分类为成功、其它客户端错误、Not Found、认证错误、临时错误、无法识别状态、Hook 错误和传输错误。非终态的临时/可重试错误会累积失败次数；超过规则后任务失败并进入退款或结算路径。

任务提交前 `RelayInfo.ForcePreConsume` 强制预扣，终态时根据插件 Usage、任务状态和计费快照执行结算。轮询任务应携带插件版本/生成相关信息，以确保在插件升级后仍使用能够解释已保存数据的版本。

## 7. 对外接口、配置和数据模型

- 通用任务：`router/task-router.go`、`controller/task_plugin.go`。
- OpenAI Video：`router/video-router.go`、`router/task-plugin-protocol-router.go`。
- Responses：`router/task-plugin-protocol-router.go`、`controller/plugin_protocol.go`、`relay/plugin_protocol.go`。
- 插件原生动态路由：`router/plugin-router.go`、`pkg/jsplugin/routing.go`。
- 插件状态：`model/task_plugin.go`、插件 Registry Generation。
- 任务状态：`model/task.go`、私有任务数据和 Artifact 投影。
- 插件契约：[`plugin-api/v1.md`](../plugin-api/v1.md)、Schema 和 TypeScript 声明。
- 并发和 Origin：`controller/plugin_protocol_limiter.go`、任务 Artifact 中间件及相关环境变量。
- 系统维护任务：`controller/system_update.go`、`service/system_update.go`、
  `service/system_update_docker.go`、`model/system_task.go`。

## 8. 当前限制和实际偏差

- 插件契约声明的是“可调用的 Host 能力”，不是供应商所有接口的清单；`meta.models`、`protocols.supports` 和实际绑定渠道共同决定可用范围。
- Generation number 是节点本地值；诊断跨节点时还要比较数据库 revision 和插件重建结果。
- 产物 Capability 没有普通 URL 的短期过期语义，但 `CRYPTO_SECRET` 轮换和任务/所有者/插件校验仍可使其不可用。
- 历史任务平台映射和新 Task Plugin 路径并存，不能根据某一个平台 key 推断所有任务操作都支持。
- 系统维护自动更新只支持具备可验证 Release/checksum 的裸机发布构建或挂载 Docker socket
  的容器；source/development build、Windows 正在运行的二进制和无 socket 容器只提供
  手动提示。Docker 容器更新在 bridge/Compose 网络下先用不发布宿主端口的 preflight
  容器探活，再停旧并启动正式容器；`host` 和 `container:<id>` 网络走停旧后探活的降级路径。
- Compose 更新 helper 依据 `com.docker.compose.project.working_dir` 和
  `com.docker.compose.project.config_files` 元数据，将各配置文件父目录去重后以同一宿主绝对
  路径读写挂载；相对配置路径仅在绝对 `working_dir` 存在时解析。Compose 配置目录使用
  Docker Engine `Mounts` 请求而不是 `Binds`，因此宿主源路径不存在时 Engine 会在 helper 创建
  阶段报错而不会自动创建空目录。应用容器本身不必能访问该宿主路径；普通文件类型及 YAML
  内容由 helper 在挂载后检查。目录挂载支持同目录临时文件、原子 `Rename` 和失败恢复；已有
  同目标挂载若源路径不一致或只读则拒绝创建 helper。数据、日志、Docker Socket 挂载保持原样，不额外挂载数据库或 Redis；
  Docker Run 模式不增加 Compose 配置挂载。更新错误显示本地 Compose 路径，但继续掩码凭据。

## 9. 维护时需要同步的关联模块

修改任务状态、轮询分类、超时、CAS、任务计费、产物访问、插件 Manifest、协议操作、路由、Generation Pinning、并发限制或版本激活时，必须同步本文档、[`plugin-api/README.md`](../plugin-api/README.md)、[`plugin-api/v1.md`](../plugin-api/v1.md)、计费文档、能力矩阵和偏差登记。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-24 | 密钥恢复任务 | 模型不匹配记为失败，正常后仍可能执行确认 | 结果增加 `skipped`，窗口正常时提前退出 | `routing_key_recovery` | 模拟上游与任务结果验证 |
| 2026-09-25 | 初次建立 | 仓库中没有统一功能原理基线 | 建立任务生命周期、插件边界、协议、轮询、Generation Pinning 和 Artifact 说明 | `pkg/jsplugin/`、`plugins/tasks/`、`service/task_polling.go`、`router/`、`model/task*` | 插件 API 详细文档、任务路由和轮询代码静态核对 |
| 2026-10-13 | 密钥自动恢复测试 | 没有统一的密钥级恢复系统任务，失效/自动禁用密钥只能依赖真实请求或人工操作产生健康样本 | 新增 `routing_key_recovery` 定时任务，复用 SystemTask 租约扫描普通多密钥和平台站点子密钥，恢复请求只写入健康样本并按首次失败 30 分钟、首次成功后 5 次/5 分钟确认推进 | `controller/system_task_handlers.go`、`model/routing_key_health.go`、`model/routing_key.go`、`service/upstream_key_usage.go` | SQLite 定向模型/控制器测试和前端 37 个受影响用例通过；MySQL/PostgreSQL DSN 未配置 |
| 2026-10-13 | 按发布版本选择系统维护目标 | 系统任务没有保存发布版本目标，更新/回滚依赖 `.backup` 文件或稳定备份容器 | `SystemTask` 的 JSON Payload/State/Result 保存目标版本、目标镜像、数据备份 ID、备份/恢复状态；更新默认选择最新可用 Release，回滚接收并校验 `target_version`；Docker 镜像拉取和 preflight 后才备份，备份失败不停止正式容器，切换已改变运行实例后失败才恢复数据；不新增数据库字段或迁移 | `service/system_update.go`、`service/system_update_backup.go`、`service/system_update_docker.go`、`model/system_task.go`、维护页 | 系统更新 Go 定向测试、Docker 备份/恢复边界测试、任务脱敏测试和前端定向测试；未执行生产切换和完整三数据库矩阵 |
| 2026-10-14 | 平台站点请求级使用日志成本 | 平台站点成本由独立 SystemTask 按 UTC 五分钟窗口查询，无法及时匹配时还会延迟重试 | 移除新的平台成本窗口任务注册；请求成功或失败记日志时只处理一次，响应携带成本优先，否则一次性读取 Sub2API `/api/v1/admin/usage` 或 NewAPI `/api/log/`，失败立即写估算值；保留历史窗口模型和表结构，日志数据库、ClickHouse、Redis 不参与成本持久化 | `controller/system_task_handlers.go`、`service/platform_site_usage_cost.go`、`model/platform_site_usage_cost.go`、`controller/log.go` | Go 定向服务/模型/控制器测试、前端成本展示测试；真实上游管理员接口及完整三数据库矩阵需按最终报告核对 |
| 2026-10-16 | 平台站点成本查询会话与请求关联修正 | 成本查询每次重新登录，NewAPI 普通账号固定访问管理员日志，标准 `X-Request-ID` 无法参与精确匹配，429 会话签发限制可能造成重复登录 | NewAPI 优先 `/api/log/self`，仅 `404/405` 回退 `/api/log/`；Sub2API 保持普通 usage 优先；按渠道缓存并串行复用成本查询会话，认证失效才重认证，429 使用失败冷却；兼容标准请求 ID并保持自定义头优先；不新增 SystemTask、数据库表或迁移 | `service/platform_site_usage_cost.go`、`service/http.go`、`relay/channel/api_request.go`、`service/upstream_site_test.go` | `go test ./service ./relay/channel`；无数据库 Schema 变更 |
| 2026-12-27 | 平台站点成本延迟对账 | 精确 ID 只延迟补查 250 毫秒；上游日志晚落库后估算不会自动修正；10 分钟密码会话缓存可能超过 NewAPI 的会话签发额度 | 精确 ID 补查上限改为 2.5 秒，平台会话缓存 15 分钟、已知过期提前 30 秒且会话签发限流冷却 30 分钟；注册按平台账号启用的五分钟对账 SystemTask，失败窗口至多追加三轮，实值经现有安全匹配后覆盖估算 | `controller/system_task_handlers.go`、`service/platform_site_usage_cost.go`、服务/控制器测试、平台成本与缓存文档 | SQLite、MySQL、PostgreSQL 平台成本映射/窗口测试；New API/Sub2API 本机路由和响应 DTO 静态核对；生产只读统计 |
| 2026-10-02 | Docker 更新任务端口预检 | 更新任务在旧容器仍绑定宿主端口时启动同端口 staging 容器，可能因端口占用失败 | 增加无端口 preflight 探活和正式容器停旧后启动流程；失败时恢复旧容器并保留稳定 backup | `service/system_update_docker.go`、系统更新任务状态和失败终态 | `go test ./service -run 'Docker(Update\|Updated\|Readiness\|Helper\|Pull\|Staging)' -count=1` |
| 2026-10-19 | Docker Compose 更新 helper 挂载 | helper 只继承数据/日志和 Docker Socket，宿主 Compose 配置不可见，故无法读取并更新 YAML；通用脱敏还会遮蔽文件名 | 创建 helper 前校验 Compose 路径元数据并挂载去重后的配置父目录为同路径 `rw`；应用容器无需预先可见宿主目录；helper 内继续验证文件并原子改写/恢复；非 Compose 无额外挂载，冲突或只读挂载提前拒绝 | `service/system_update_docker.go`、`service/system_update.go` | Compose/helper 定向测试与全量 Go 测试通过；v0.2.10 已仅替换生产 `nexustok` 服务，健康及 API 正常、数据服务未重启；隔离挂载读写/重命名通过，未创建实际系统更新任务 |

## 2026-12-26 模型自动同步

**变更前** 系统任务没有单独记录本站资料及价格的更新结果。

**变更后** `controller.RegisterScheduledSystemTasks` 为 `model_metadata_sync` 和 `model_pricing_sync` 分别注册处理器。每次完成在 `result` 中记录模型数 `created_count`、`updated_count`、`skipped_count`。跳过数包含未变化、未匹配和受保护的本站模型。开关已关闭或本次拉取的资料语言已变时，任务跳过写入并返回 `disabled=true`。失败信息经系统任务响应脱敏。

超级管理员可在系统信息的系统任务面板查看最近 20 条任务中的执行结果，也可通过 `GET /api/system-task/list`、`GET /api/system-task/:task_id` 查询。任务插件及其别名跳过自动定价，插件的用量字段与结算规则不变。

## 2026-12-26 异步任务满进度与终态

**变更前** 进度先到 100% 会使任务脱离轮询和超时扫描。

**变更后** 宿主的任务存在性检查、轮询和超时查询统一按状态索引区间排除 SUCCESS 和 FAILURE。100% 的非终态任务仍需取得终态，超时条件仍为提交时间严格早于截止时间。插件接口、租约、CAS 与结算规则不变。

## 2026-12-26 订阅退款原子性与超额结算

**变更前** 退款事务内另开连接返还额度可能与幂等标记分开提交。已交付请求补扣超过剩余额度时整笔补扣失败。

**变更后** 锁定预扣记录与订阅，额度退回和 refunded 标记同事务提交。预留仍严格拒绝超额，先按剩余额度做整数边界检查。BillingSession 和异步任务结算扣至订阅上限，系统日志记录未覆盖差额，不自动从钱包补收。订阅日志按实际差额，令牌和用量仍按完整消费。

## 2026-12-26 修正 Veo 视频数量参数并统一 Vidu 结果和产物地址

**变更前** Google Veo 写入 numberOfVideos，可能与 metadata 中的数量冲突。Vidu 的结果和下载仅识别原视频地址。

**变更后** 内置 Google Veo 删除旧数量参数并固定 sampleCount 为 1。内置 Vidu 的结果和下载优先选取非空 watermarked_url，缺失或空白时回退到 url。两个内置插件版本均为 1.0.3，不覆盖自定义插件。

## 2026-12-26 修复豆包视频草稿依赖与单图首帧丢失

**变更前** 豆包视频的 OpenAI 视频入口未声明草稿依赖，单图字段只影响任务类型，提交请求缺少首帧。

**变更后** 内置豆包插件 1.0.3 的 openai_video 在 JSON 与 multipart 两种入口均通过 originTaskIds 声明草稿，复用宿主校验与上游 ID 回填，未解析时拒绝提交。没有显式媒体或草稿时才将 input_reference 或 image 用作 first_frame。两种输入的 duration 均按 seconds 校验后传递。没有改插件协议及用户自定义副本。

## 2026-12-26 修复任务插件从 JSON 构造表单及上游请求边界

**变更前** 插件输出 multipart 时总是解析客户端表单，导致纯 JSON 输入失败。生成的边界写回了客户端请求，发往上游的请求头可能与正文不匹配。

**变更后** 仅文件引用需要解析原表单。纯文本字段可从 JSON 输入构造，允许重名和空值。使用本次编码器生成的 Content-Type 向上游提交，覆盖插件提供的旧边界，保留客户端原始请求头。

## 2026-12-26 资金来源和令牌共同入账

**变更前** 钱包或订阅和令牌分步提交，失败时可能只有一侧变动。批量写入开启时 Redis 余额可能先于数据库变化，文本和音频用量在结算前已累计。

**变更后** `model.QuotaAccount` 为同步请求的预扣、追加、结算和退款提供共同事务。钱包按数据库余额判断首次预扣，令牌在同一事务中检查归属与可用额度。用量统计仍可批量处理，资金与令牌始终立即落库。缓存只在提交后或提交结果未知时失效。已交付的订阅超限仍扣至套餐上限，令牌按实际用量调整。原信任旁路和钱包追加预留欠费规则保持。失败请求同步退款，开始结算后禁止退回预扣，结果未知禁止自动重放。文本、音频和实时语音结算失败时按已确认预扣统计，管理员可查 `other.admin_info.settlement_failure` 中的应扣额、预扣额及 `commit_unknown`。旧版 Midjourney 首次结算的令牌写入失败也回滚钱包。未改变供应商能力或引入数据库迁移。

## 2026-12-26 异步任务差额与退款防重

**变更前** 任务退款和重算先调资金、再调令牌、最后单独写任务额度。旧副本可能重复入账。

**变更后** 普通任务按主键、用户和原额度条件更新，旧版 Midjourney 退款也校验同一组条件。标记、资金和令牌在主库同事务提交。旧副本或任一写入失败不会再次更新用量或生成退款消费记录。已有预扣对应的软删除令牌仍按归属核销，初次预扣仍排除软删除令牌。消费日志与统计独立于主库事务，未引入跨库事务。

## 2026-12-26 关闭前写回用量和看板

**变更前** 批量队列取出后丢弃写入失败的数据，定时写入与关闭不同步，看板写入失败后清空整个缓存。

**变更后** 批量只保留用户用量、次数及渠道用量。逐行提交，已回滚的行合并回队列，回执未知的行报告待核对，避免重放。看板按维度换出快照，失败行重新合并。收到退出信号即停领系统任务，HTTP 默认等待 120 秒，关闭升级连接后给处理器和在途任务额外 15 秒。随后取消周期写入，在独立 30 秒预算内优先刷新用量并重试回滚行，再写回看板，最后关闭数据库。超时记录告警，强制终止和长时间数据库故障可能丢失内存统计。钱包和令牌不依赖此队列。

## 2026-12-26 插件渠道编辑授权

**变更前** 通用编辑入口只按请求带来的类型判断是否检查插件绑定权限，局部更新可能省略类型。

**变更后** `UpdateChannel` 在裁剪字段前同时检查原类型与请求类型，任一为任务插件渠道都需要 `task_plugin.bind`。路由视图仅保留插件标识与请求体透传开关。插件注册、宿主权限、协议和默认地址规则不变。

## 2026-12-27 私有渠道任务媒体下载

**变更前** 插件能在内网渠道提交和查询任务，下载时却对渠道自身地址执行公共抓取检查，可能返回 `artifact_request_rejected`。

**变更后** 视频和产物内容入口共用 `controller/video_proxy.go`。仅有插件执行快照、通过插件地址校验且未声明 `credentialless` 的请求，目标与渠道有效基础地址的协议、主机和有效端口都一致时，才使用渠道客户端。重定向逐跳对照原渠道，拒绝跨源、回环、用户信息和片段。旧结果 URL、无凭据 CDN 与额外允许的主机仍逐跳执行全局抓取策略。调用方仅透传 Range、If-Range、If-None-Match、If-Modified-Since。任务归属、Capability、终态校验、证书校验与头部超时保持原有规则。

## 2026-12-27 失败任务与媒体字段

**变更前** 任务失败原因和嵌套诊断可能带有内部连接信息。旧任务回退逻辑还可能把失败原因当作结果地址。

**变更后** `model.Task` 在失败插入、按原状态更新时清理失败原因和数据中的诊断字段，清空失败结果地址。状态更新用副本写入，保留当前轮次的插件结算输入。任务详情、列表和 `BuildTaskPluginView` 读取历史失败数据时也使用公开信息。失败任务的 `GetResultURL` 返回空，旧成功任务仍可识别保存在原失败原因字段中的 HTTP、HTTPS 或 data 地址。

单个和批量轮询先处理连接错误。任务错误响应对整个错误对象清理，保留 HTTP 状态及原有 429 提示。任务业务数据只过滤诊断字段，保留 Sora 等插件使用的正常媒体链接。未改变任务归属、产物访问校验、轮询次数上限、终态竞争与退款规则。

## 2026-12-27 插件提交与查询的错误码

**变更前** 插件原生路由把 404 统一转换为 `task_not_found`，无法表达创建任务前的模型配置缺失。

**变更后** `router/plugin-router.go` 中的提交请求通过 `PrepareTaskPluginRoute` 后进入 `Distribute`。未配置模型时，`RespondTaskPluginError` 向 `native.error` 或宿主回退响应传递 404 和 `model_not_found`。已配置但不可用时仍返回 503 和通用 `server_error`。原生任务查询在选渠前结束，任务不存在或不可见时继续返回 `task_not_found`。插件声明范围和参数校验沿用原有 400。

## 2026-12-27 内联媒体与错误归因

**变更前** 上游第 126 项是否有对应入口待核对。

**变更后** 本站 pkg/jsplugin/utils.go 的编码函数只处理脚本传入的字符串。没有 pluginkit 的附件宿主接口，不引入实例读取授权。任务原有请求内容及资源限制另按任务插件管理。

## 2026-12-27 插件批量查询、错误字段和 Sobek 资源限制

**变更前** 动态查询缺少任意任务即返回 404。插件无法区分部分上游拒绝原因。执行槽默认 8，排队数和空闲池没有独立上限，宿主无限制读取提交和轮询响应。

**变更后** 动态路由可选 missing=collect，按原顺序保留可见任务及重复项，ctx.missedTaskIds 按首次出现去重，未找到、其他用户和其他平台统一处理，全部未命中时传空任务数组。默认仍为 404。提交路由可选 upstreamError=structured，要求 native.error，当前尝试的 error.upstream 仅含 status、合法 retryAfter 及 400/422 的受限 code。每个引擎的 PLUGIN_CONCURRENCY 默认 8、最高 128，PLUGIN_MAX_PARKED 控制等待数量，默认取 64 与并发数四倍的较大值，最高 4096。PLUGIN_IDLE_POOL_SIZE 默认 2，负数禁用，上限为并发数。空闲实例使用弱引用，超时与取消中断的实例不复用。提交成功和轮询响应受 MAX_FILE_DOWNLOAD_MB 限制，默认 64 MiB，提交错误响应最多读取 64 KiB。超限的成功提交返回 502 且不重投。轮询读取超限按传输错误处理。等待满时沿用已有准入失败路径，协议观察者按过载处理。

## 2026-12-27 任务协议字段与表单读取

**变更前** 任务协议判断 `stream`、`background` 和读取 multipart 前均会将磁盘缓存还原成整份字节。

**变更后** 协议标志通过 `ReadBodyJSONFields` 读取，仅 JSON 布尔真值生效。multipart 从独立读取器分段解析，保留原有文件、字段、分段及大小限制。插件确实需要完整 JSON 时仍读取整包、校验 UTF-8 并允许借用只读字节。插件注册、路由和适配器的 Go 正则采用 `moego/regexp`，JavaScript 引擎继续使用 Sobek，插件协议、授权与资源上限未改。

## 2026-12-27 同步记录与历史清理

**变更前** 数据库任务插件定期重建，缺少跨节点确认。系统任务历史长期保留。

**变更后** 插件保存、启停、切换和删除提交后发布 `sync_plugins`。`controller.ReloadTaskPlugins` 复用插件编译和切换逻辑，部分失败时保留可用的旧插件，暂缓确认并重试。仍保留原有 30 秒定时检查。Sobek 执行环境和用户任务协议不变。

`sync_*` 按在线节点的版本汇总，不进入普通任务领取流程。`system_task_cleanup` 由主节点持租约每日执行，结果中的 `deleted_count` 表示实际删除的系统任务记录数。`log_cleanup`、异步任务轮询和系统更新备份各自独立。详见[保留与删除范围](./data-cache-and-background-jobs.md#保留与删除范围)。

## 2026-12-27 提供商插件和请求处理插件

**变更前** 类型 61 只承载任务插件，普通转发无法按渠道声明提供商路由，也没有可配置的请求处理实例。

**变更后** 在原 Sobek 注册表增加提供商和请求处理能力。模块可以组合三类能力。只有具备任务入口的模块才能按任务键提交或参与轮询。纯提供商声明的静态模型不占任务模型、协议及别名索引。原生任务和后台轮询仍使用原契约。详见[脚本示例和签名](../plugin-api/v1.md#2026-12-27-提供商插件和请求处理插件)。

### 管理与启用

1. 超级管理员打开「插件管理」(`/task-plugins`)。原 `TaskPluginEnabled` 是三类插件共用的总开关。内置与自定义插件仍按原启停和版本覆盖策略生效，插件源码使用现有 `/api/plugin/task` 系列接口。只上传源码不会给普通渠道增加请求实例。
2. 提供商可直接选择内置 `openai-provider`。在渠道抽屉选择类型 61，选择插件、填写上游地址、密钥、分组和模型，按需调整路由开关和 JSON 配置，再保存。内置示例仅声明 Chat、Responses、Embeddings 及模型列表，不指定真实上游。未覆盖的开关跟随插件默认值，重置清除本渠道的覆盖。新建渠道的预览与已保存渠道的获取规则见[密钥策略](../key-routing-strategy.md#2026-12-27-插件响应与流式转换)。
3. 在「请求处理插件」选择内置 `request-effort`，添加实例，指定支持推理参数的模型、分组或渠道，启用并保存。配置示例为 `{"effort":"low"}`，可选 `low`、`medium`、`high`，缺省 `medium`。已有显式推理意图时保留。新实例默认关闭，未选全局、分组或批准范围的实例还需在渠道抽屉按顺序选中并保存。
4. 普通转发会执行这些实例。管理端渠道测试验证提供商路径、凭据、非透传准备函数和已声明的响应转换，不模拟客户的实例范围。要核实策略，需以目标分组、入口和模型验证普通请求。先停用实例再移除渠道绑定，最后删除实例。旧绑定不再命中已删除的实例，管理页新建时生成独立随机标识。

### 匹配与优先顺序

- 每个阶段先执行全局及已确认插件范围的实例，再执行分组实例，均按实例列表顺序。最后执行渠道 `setting.request_plugins`，按绑定的 ID 顺序。多处命中同一 ID 只执行一次。未启用、未注册或没有对应入口的实例跳过。跨渠道重试保留请求实例和脚本版本，按新渠道重算后续阶段。可在入口执行的 `ingress` 不重复执行。
- 管理员手动指定时，`models` 为空表示不限模型，支持精确名和 `re:` 表达式。复用高级自定义模型规则，检查请求原名及去除宿主修饰符的基础名。全局、分组或渠道命中仍须符合实例模型条件。
- 跟随插件时，管理员确认声明的 `scope.models` 和 `scope.channelTypes`，实例保存 `plugin_scope.models` 和 `plugin_scope.channel_types`。模型和渠道类型同时有限制时要求同时命中，每一维内任一规则即可。当前声明与已确认范围取交集。扩大范围须重新确认，移除声明后该实例不执行。跟随范围不能叠加手动范围或直接绑定渠道。
- `GET /api/plugin/request/instances` 读取，`PUT` 以 `{"instances":[...]}` 整体保存。每项含 `id`、`name`、`plugin`、`enabled`、`global`、`groups`、`models`、`config` 和可选 `plugin_scope`。最多 128 项，数组不超过 1 MiB。无效配置拒绝保存。权限详见[管理接口](./authentication-and-authorization.md#2026-12-27-提供商插件和请求处理插件)。
- 普通转发每次调用单独初始化 Sobek 并关闭脚本日志。配置和正文以独立副本传入。插件仍可读取业务文本，应只启用可信代码。提供商使用静态认证模板及宿主协议解析，按路由选用[响应函数](#2026-12-27-插件响应与流式转换)，未开放动态凭据或附件读取。市场升级见下节。

## 2026-12-27 插件市场与版本管理

**变更前** 市场可浏览索引和选择版本，但升级已有插件要分开保存和激活。历史版本缺少删除入口，激活前也没有对照管理员查看的源码摘要。管理员只能逐个检查哪些插件可以更新。

**变更后** 超级管理员在「插件管理」(`/task-plugins`) 内操作三类插件。继续使用原有的 `RootAuth()` 路由、Sobek 注册表、版本记录和同步机制。安装和回退都会启用所选版本，不会打开 `TaskPluginEnabled` 总开关。详见[索引字段与管理接口](../plugin-api/v1.md#2026-12-27-插件市场与版本管理)。

### 选择来源并复核版本

1. 在「插件市场」选择来源。默认保留本站和 GitHub 两个发布地址。其他来源需手动添加，显示名不影响信任分类。插件有机会读取业务数据或影响携带凭据的请求，安装前应核实发布者和源码。
2. 可按任务、提供商、请求处理筛选，也可在当前索引内搜索名称、标识、作者、短码、模型或本地化介绍。索引列出的推荐和安装量仅决定展示顺序。已安装源码命中撤回摘要时显示警告和来源提供的原因，不自动停用。
3. 打开安装窗口可选历史发布版，按需查看说明、更新日志、完整源码和与当前源码的差异。单项安装会重新读取索引，核对所选版本、路径、摘要、撤回记录和 API 兼容性。允许人工选择更旧的版本。缺少摘要的发布版有风险提示，无法确定是否命中已有撤回清单时拒绝提交。

### 批量更新和失败处理

- 「批量更新」只列当前来源、当前筛选结果中已安装且版本与市场不同的条目。按钮数字是可选数量。不可选项列出原因。可全选、单选或打开只读复核窗口。未勾选的插件不提交。
- 本地插件须处于活动、启用且已注册状态。当前版和目标版都要在该索引内，明确声明的 `latest` 须按 SemVer 严格高于当前版本，目标 `minApiVersion` 为空或 1。当前、目标及本地摘要都须为有效 SHA-256，本地须与当前版一致。当前版或目标版被撤回、第三方标识受限、本地自行修改或版本不明确时跳过。
- 确认和重试时，浏览器重新读取选中来源及已安装列表。读取失败时本轮不写入。若本地层级、版本、摘要、资格或目标版本、路径、摘要已变化，跳过该项。通过的条目串行下载并逐项提交，可查看进度、成功、失败和跳过原因。单项失败后继续其余更新，重试只复核失败项。
- 批量由当前页面执行，关页可能中断剩余操作。每个插件独立提交，已提交的版本不会随其他项目的失败撤销。若提示已保存但本节点注册失败，先刷新列表，结合 `GET /api/plugin/task/runtime/status` 查看错误和数据库修订，再决定修复冲突或回退版本。其他节点异步刷新。

### 查看历史与回退

在插件详情的「版本历史」查看自定义版本的保存时间、备注和状态，可复制完整摘要、比较源码。激活或回退须再次确认，启用目标版本并保留其他版本。历史列表只能删除非当前版本，永久删除前须确认。操作时若目标摘要变化，或拟删除的历史版本已成为当前版本，服务端拒绝操作。

主列表可删除当前自定义版本。对没有内置版本且仍有关联渠道或在途任务的插件，沿用使用检查与强制删除确认。删除后按 `created_at DESC, id DESC` 选中剩余记录中最近保存的一版，保留该版启用状态。没有剩余记录时仅可回退到已启用的内置版本。内置版本可禁用、不可删除，按标识禁用插件也会禁用内置回退。升级前应确认新版本能解析在途任务，后台轮询可能使用更新后的版本。

## 2026-12-27 插件响应与流式转换

**变更前** 提供商可准备业务请求，只有宿主能处理上游响应。新建渠道获取模型时不传入插件专属配置。

**变更后** 提供商可按路由转换普通 JSON、逐条转换流式事件，或为非流式客户端聚合上游事件。示例及沙箱参数见[插件协议](../plugin-api/v1.md#2026-12-27-插件响应与流式转换)。

1. 超级管理员审核新版本的 `meta.relay`、`convertResponse` 和适用的 `convertStreamEvent`。加载器校验函数与声明的路径，即使路由默认关闭也需满足要求。保留静态凭据模板和 `prepareRequest`。内置 `openai-provider` 保持原样。
2. 在插件详情沙箱中分别传入普通、事件和结束参数。沙箱每次只运行一个函数，不自动串联状态。核对错误和用量后，在类型 61 渠道选择该提供商，按需启用目标路由。已有渠道的覆盖开关继续按路径与模型规则起效。
3. 新建预览与保存复用 `buildProviderSettings`。配置、默认值和路由开关在模型列表转换中可生效。通过渠道测试核对普通与流式响应，再用受控的普通请求确认完整的请求实例及结算。详见[模型与测试入口](../key-routing-strategy.md#2026-12-27-插件响应与流式转换)。
4. 如需恢复旧响应处理，可回退到不含脚本转换的兼容版本。关闭路由会使该路由退出匹配，可能命中下一条规则。它不会让同一路由绕开脚本继续转发。运行中的流持有选定的插件对象，后续事件继续使用同一版本。

## 2026-12-27 上游实付成本的渠道换算

**变更前** 窗口重复查询已取得实付的消费，补账没有采用请求时的渠道倍率。

**变更后** `platform_site_usage_cost` 只为仍待确认的请求补账，按结算倍率快照折算后替换估算。整窗均已确认时直接完成，未匹配项继续按原间隔重试。任务开关、执行节点及时间窗口不变。

## 2027-01-01 模型仓库上游别名

**变更前** 任务插件按公开属性读取提交时的模型，视频轮询可以从渠道重新选择凭据。

**变更后** 对命中仓库别名的任务，`relay/channel/task/jsplugin/adaptor.go` 检查逐任务查询模式、声明模型及最终 JSON 或表单的模型。无法证明目标一致就拒绝提交。`ctx.model` 保留标准名，`ctx.upstreamModel` 在提交和查询时使用任务实际目标。独立 TaskPlugin 渠道和批量任务不由本规则扩展能力。

`model.TaskPrivateData` 保存 `alias_model`、`alias_key_id`、`alias_source`、`alias_version`，不在公共属性中保存新别名。`service/task_polling.go` 对单任务初始化适配器，轮询和 `controller/task.go` 的插件媒体读取复用提交密钥。密钥不可用时不回退其他密钥。旧任务继续从原属性解析。插件协议、版本和声明权限不变。
