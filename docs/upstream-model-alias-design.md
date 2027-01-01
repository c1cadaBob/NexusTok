# 模型仓库上游别名与密钥调度

> 2027-01-01 · 已实现 · 升级基线 v0.2.13（`4e799ea3`）
>
> 管理员确认关联后生效。开发平台样本来自只读快照，联调使用本地模拟上游。没有自动向开发或生产平台写入任何规则。

## 1. 问题定位与解决方式

以 `deepseek-v4-flash` 为例，用户始终请求这个标准名。选中支持原名的密钥，平台发送 `deepseek-v4-flash`。在渠道 12 启用对应规则后，选中 #108 时平台发送 `dicksuck-v4-flash`。两次请求共用一个对外模型、一套用户权限和一套用户价格。

**在模型仓库集中维护别名，按渠道限定生效范围，逐把密钥确定实际调用名。** 管理员可从一把密钥的现有快照批量建立关联。调度器仍在密钥之间选择，每把密钥最多获得一次候选资格。

### 开发平台只读核查

2027-01-01 12:47 UTC 检查热更新开发库。该环境挂载源码的 `VERSION` 为 v0.2.10，工作区为 v0.2.13。以下数据来自开发库，代码分析以工作区为准。未提取密钥、发起上游请求、重拉模型或修改配置。

- 渠道 12 是 New API 平台站点，12 条子密钥中只有 #108 含下列 5 个名称。管理界面的 #108 是 `routing_keys.id`，对应 `upstream_keys.id=89`。
- #108 有 44 个已同步模型，44 个均在启用的子密钥能力记录和父渠道并集中。仅 1 个与本地未删除的精确模型记录同名。允许列表未设置，渠道未配置 `model_mapping`。
- 仅在预览时将开头的 `dicksuck-` 换成 `deepseek-`，保留完整后缀，再与本地精确模型逐字比对，得到下表。

| #108 已记录的上游名称 | 本地标准名候选 | 建议 |
| --- | --- | --- |
| `dicksuck-v4-flash` | `deepseek-v4-flash` | 可勾选确认 |
| `dicksuck-v4-pro` | `deepseek-v4-pro` | 可勾选确认 |
| `dicksuck-v4-flash-0731` | 无同后缀记录 | 保留日期，单独核对 |
| `dicksuck-v4.1-flash` | 无同后缀记录 | 不降级到 v4 |
| `dicksuck-v4.1-flash-1017` | 无同后缀记录 | 保留版本和日期 |

**结论**　这 5 个名称已拉到本地。两个标准名有模型资料和显式倍率配置，但渠道 12 没有对应名称或映射，按标准名选不到 #108。5 个原名均未在开发库的 `ModelPrice`、`ModelRatio` 和 `billing_setting.billing_expr` 中找到显式条目。用户侧列表还受分组、令牌和未定价模型设置影响，不能仅凭条目缺失断言每个人看到的列表相同。

现有渠道映射可表达 `deepseek-v4-flash → dicksuck-v4-flash`，方向是用户名称到上游名称。但它会把同一请求统一解析到一个目标，再逐把检查支持情况。如果同渠道另一把密钥只认标准名，就可能被排除。仓库别名把最终名称的选择放在每把密钥上，已有显式渠道映射仍然优先。

当时站点最近同步为 `failed / session_limit`，仍有历史成功快照。管理会话受限与名称不匹配须分开排查。上述结果只能证明已记录的能力。两个近似名称的模型身份仍需管理员确认，实时可用性须通过请求验证。

## 2. 管理员如何添加与维护

### 从一把密钥批量关联

1. 进入「渠道」并展开渠道 12，打开 #108 的操作菜单，选择「关联标准模型」。默认选中渠道 12，可查看取样密钥、最近同步时间和历史快照提示。打开与预览仅读取本地数据。
2. 在「从快照关联」填写上游名前缀 `dicksuck-` 和标准名前缀 `deepseek-`，点「生成建议」。只替换开头一次，保留厂商路径、大小写、日期和版本号。示例中勾选两个同后缀的精确匹配，另三项保持待确认。没有规律时，可留空前缀显示模型，搜索原名，逐行选择仓库模型。
3. 确认真实模型身份，再点「预览」。核对渠道、操作、排序、标准名、上游原名、定价状态、命中、受限和实际目标。需要改动时返回编辑。没有命中也可预先登记，规则本身不能产生可用能力。
4. 点「应用」后，使用当前快照重建调度索引。可切到「已保存规则」查看。通过密钥入口打开的「测试连接」跳到测试弹窗，仍需选模型并主动发起真实请求。测试可能产生费用。

**作用范围**　#108 仅作取样。同一渠道的每把密钥分别检查自身能力。可多选指定渠道，或显式勾选「对所有现有和未来渠道生效」。后者才会创建全局规则。不同渠道对同一个原名有不同理解时，分别设置渠道规则，不建冲突的全局规则。

### 其他入口与维护

| 入口 | 可执行的操作 |
| --- | --- |
| 模型管理 → 上游别名，或精确模型行的操作菜单 | 指定标准名，输入一个原名或每行一个。也可粘贴两列「标准名、上游名」，用制表符或逗号分隔 |
| 缺失模型、渠道获取模型、上游模型更新 | 从原名或发现结果进入同一关联弹窗。普通渠道仍需保留真实的渠道能力声明 |
| 已保存规则 | 按名称检索、调整顺序、停用、启用或删除。失去最后一个快照来源时显示警告 |
| 撤销上次变更 | 当前弹窗内根据上一批保存前的值生成反向变更，重新预览并确认。关闭后可从已保存规则手工恢复。其他人已修改目标或快照版本变化时不能直接覆盖 |

### 管理接口与并发

- `GET /api/models/aliases` 经过 `AdminAuth → ChannelRead`。返回 `data.catalog` 的 `version`、精确模型名称与 ID、渠道及脱敏密钥快照、现有规则，另有 `data.priced` 标记标准模型计价情况。不会读取密钥明文。
- `POST /api/models/aliases` 还需 `ChannelWrite`。请求上限 1 MiB，每批 1 至 1000 条。必须显式传 `preview`，先用 `true` 预览，确认后用同一 `version` 和 `changes` 提交 `false`。版本过期返回 HTTP 409，其他业务校验错误按管理端 `success=false` 处理。预览不会写入别名或调用上游。独立拉取、手测仍受 `ChannelOperate` 保护。

```json
{
  "version": "使用本次读取的版本",
  "preview": true,
  "changes": [
    {"standard":"deepseek-v4-flash","upstream":"dicksuck-v4-flash","channel_id":12,"position":0,"disabled":false},
    {"standard":"deepseek-v4-pro","upstream":"dicksuck-v4-pro","channel_id":12,"position":1,"disabled":false}
  ]
}
```

- 每条变更都要传 `channel_id`，只有显式传 0 才代表全局。数值较小的 `position` 优先，范围为 0 至 1000000，同序按稳定主键排序。`disabled=true` 停用，`remove=true` 删除。服务端重新推导关联模型 ID 与旧值，事务内重新读取版本并检查冲突。审计事件 `model_alias_change` 包含操作人、范围、预览版本和变更前后值。
- 禁止同批重复、空名称、控制字符、逗号、搜索通配符、推理修饰符和超过 255 字节的原名。不得占用已存在的精确模型、独立价格、已启用令牌限制或当前范围内的显式映射源。冲突会阻止整批提交。改名、删除或更改关联模型的精确匹配方式前，须先解除关联，停用规则也保留关联。
- `hits` 是出站名实际选中该原名的快照来源数，`restricted` 是原名存在但受限的来源数。平台按密钥计，普通渠道按父渠道声明计。`targets` 展示可能的实际目标，含优先直连的标准名。`lost_source` 使用全部渠道比较这次变更前后的快照来源。实时分组、健康、凭据和具体协议资格在请求时另行判断。

## 3. 一次请求如何选择密钥和上游名称

**核心顺序**　标准名校验 → 查分组与候选渠道 → 逐密钥验证真实能力并确定出站名 → 按原策略选密钥 → 携带所选名称转发 → 按原请求计费。

| 位置 | #108 的目标值 | 用途 |
| --- | --- | --- |
| 用户请求名 `OriginModelName` | `deepseek-v4-flash` | 用户模型目录、令牌限制、分组、限流、亲和性和请求记录 |
| 计费名 `GetBillingModelName()` | 本例为 `deepseek-v4-flash` | 沿用标准名、推理修饰符及虚拟价格规则进行预扣和结算 |
| 实际名 `UpstreamModelName` | `dicksuck-v4-flash` | 当前尝试的出站请求、管理员诊断、上游成本关联 |

### 3.1 先从真实能力建立标准名索引

平台站点保留 `upstream_keys.models`、`upstream_key_abilities` 和父渠道原名并集。按渠道范围将原名反查为标准名，供分组索引和用户目录使用。只有真实目标出现在对应范围内的配置能力中，才能增加标准名。没有任何目标的别名规则本身不构成渠道能力。

候选渠道取**直接支持标准名与通过别名支持该标准名的并集**。即使已有其他渠道直接命中，也要让 #108 参与。索引只用于缩小范围，父渠道并集和账号目录均不能证明某一把密钥支持该模型。

### 3.2 再为每把密钥确定唯一名称

先按原逻辑检查渠道、分组、协议、插件、快照、密钥状态、额度、有效期、凭据和健康。目标还须通过当前密钥的已同步能力、分组能力及 `allowed_models`。未配置限制表示允许全部已确认能力，空数组表示全部禁止。别名不能扩展允许范围。

| 顺序 | 如何决定本把密钥的出站名 |
| --- | --- |
| 1. 已有渠道显式映射 | 若标准名命中 `model_mapping`，按原链解析终点。平台密钥须支持终点。缺失、禁止或循环时排除，报告原因，不再用仓库别名兜底。 |
| 2. 标准名直连 | 无显式映射且该密钥允许标准原名时直接使用。该优先顺序只在当前密钥内生效。 |
| 3. 已确认别名 | 依次检查渠道专属、全局别名。同一范围按管理员保存的顺序选择首个有效原名。不同范围对同一原名的归属冲突须先消解，禁止隐式跨模型回退。 |
| 4. 无可用名称 | 跳过该密钥。禁止向上游碰运气试名，也不改用同系列、其他日期或其他规格。 |

继续使用现有 `RoutingMatchModelName` 和推理后缀规则处理请求修饰符。仓库别名自身按完整 ID 精确匹配，不能借搜索通配符新增能力。别名输出是终点，禁止二次套用渠道映射。

## 4. 调度、失败与重试

### 不改变原优先级与权重

- 对同一分组、同一标准模型，按 `(channel_id, key_id)` 去重。一把密钥同时命中标准名和多个别名也只占一份权重。别名数量、命中方式和别名排序均不提高密钥优先级。
- `key_priority = 0` 时有效优先级为 `0`，忽略渠道优先级，跨渠道同档竞争。`key_priority = 1..99` 时继续用 `channel_priority × 100 + key_priority`，降序选档。
- 同档沿用 `EffectiveWeight()`。平台自动权重为 `round(1000 + (1 - 综合倍率) / 0.001)`，限制在 0 至 2000，零倍率取 2000。保留手动覆盖和普通密钥已有权重逻辑。同档全零时等概率并告警。

### 示例推演

以下权重、其他密钥和渠道优先级均为示例。假定分组及健康检查通过，请求 `deepseek-v4-flash`，没有显式渠道映射。

| 密钥 | 允许的真实能力 | 渠道 / 密钥优先级 | 权重 | 结果 |
| --- | --- | --- | --- | --- |
| #108 | 仅 `dicksuck-v4-flash` | 0 / 0 | 600 | 有效优先级 0，发送别名 |
| 同渠道 B | 仅 `deepseek-v4-flash` | 0 / 0 | 200 | 有效优先级 0，发送标准名 |
| 其他渠道 C | 标准名与两个已确认别名 | 9 / 0 | 200 | 有效优先级 0，只计一次，发送标准名 |
| 其他渠道 D | 仅支持 Pro 或允许列表为空 | 10 / 9 | 2000 | 排除 |
| 其他渠道 E | 支持标准名 | 1 / 2 | 100 | 有效优先级 102，先选 E |

若 E 失败且满足原有重试条件，下一档中 #108、B、C 的理论概率分别为 **60%、20%、20%**。如果 E 不可用，直接在有效优先级为 0 的密钥中选择。直连密钥和使用别名的密钥可以同档竞争。

### 重试和异常边界

- 每次尝试都从原请求的标准名和可重放请求体重新开始。选择结果携带本次上游名称、来源及规则版本。换渠道、换组时清除上一把密钥的名称和上游请求标识，禁止改写共享渠道对象。
- 保留原有按不同有效优先级档位重试、次数预算及 `auto` 分组切换。不会因为有多个别名而逐个请求或增加重试次数。流式已输出后沿用原有停止重试和结算规则。
- 显式渠道、亲和命中、指定密钥测试均复用同一名称判定。自动分组使用本次命中的实际组。指定渠道仍检查关联标准模型的令牌权限，按允许的自动分组顺序选择。指定 #108 不支持时明确失败，不能换一把密钥制造成功。
- 普通首次选渠时，本组无对应配置返回 404，已配置但当前无可用密钥或查询异常返回 503。令牌无权仍按现有 403 处理。测试入口沿用自己的错误协议。无真实请求的配置错误不记为上游健康失败。

## 5. 影响范围和兼容边界

| 功能 | 当前实现 |
| --- | --- |
| 同步与能力 | 上游原名、密钥允许列表和父渠道原名并集继续按原始数据保存。成功的空列表撤销对应能力，原名恢复后重新计算。认证受限、分页失败不清空最近成功快照 |
| 模型目录、模型广场与令牌 | 按标准名去重，关联标准模型可以只由平台站点提供。列表和详情核对分组、令牌和价格。生效范围内不能直接请求私有名。其他渠道独立可用的同名入口仍保留原行为 |
| 渠道管理与测试 | 支持原名和标准名检索。指定精确标准名时按可承接密钥算最低倍率。测试使用 `standard_models` 和 `alias_targets` 展示标准名与目标。普通渠道的合并列表不提供批量删除失败模型，以免把标准名写回原始声明 |
| 价格与资料 | 自动价格排除登记的原名，资料同步受关联保护。改名或删除标准模型受阻时，先处理关联。删除渠道同时删除该渠道规则，全局规则保留 |
| 请求与响应 | 请求体、路径、Realtime 查询与会话使用当次目标。在支持的 JSON 请求最终处理后校验模型，Gemini 批量向量逐项验证。响应只改协议模型字段，保留正文、工具参数、用量、签名和结束事件。标准错误响应处理私有名回显 |
| 异步任务 | 对可核验的逐任务插件提交校验 JSON 或表单模型。任务私有数据持久化目标、来源、版本与原密钥 ID。轮询和插件媒体读取坚持使用原密钥，无法获取时停止该次读取 |
| 日志和上游对账 | 成功和失败请求的管理员字段包括 `admin_info.upstream_model_name`、`model_alias_source`、`model_alias_version` 和 `key_id`。来源为 `channel`、`global` 或 `mapping`。即时和延迟对账兼容旧日志的公共映射字段，优先可靠请求 ID，按实际名辅助筛选。成本金额仍仅 root 可见 |

普通渠道继续按父渠道声明判断全部密钥，不会把某一次单密钥获取的结果自动扩展给其他密钥。同渠道普通密钥需要不同能力时，需拆分渠道或另行实现独立快照。普通渠道既有显式映射按声明的入口模型校验，平台站点按终点校验。

已排除原文透传、独立插件渠道、部分签名渠道及不能安全改名的候选。详见[提供商能力矩阵](architecture/provider-capability-matrix.md)。配置别名不会新增协议支持。未知转换器仍需按其出站方式验证，不能把自动化覆盖范围外推到全部供应商。

## 6. 数据、刷新和回退

- 主库表 `upstream_model_aliases` 以范围和完整原名生成唯一主键，保存标准模型 ID、标准名、原名、范围、位置和停用标记。升级不回填任何业务规则。仓库别名与渠道原有 `model_mapping`、任务插件声明各自保存。
- 应用成功后通过 `PublishChannelChanges` 刷新本地索引和定价，其他节点沿用约 3 秒的版本轮询。内存缓存开关两种状态都加载别名。规则读取失败时保留上次加载的索引，节点下轮重试。目录预览版本含快照信息，日志版本是规则摘要，两者用途不同。
- 误关联时撤销本批或停用具体规则。核对实例同步状态、模型目录和目标密钥后再恢复流量。回退不修改上游快照、原渠道映射和历史账单。旧版应用不识别新表，混合版本期间应等所有节点升级后再启用规则。

## 7. 验收结果

| 编号 | 已完成的隔离验证 | 证据入口 |
| --- | --- | --- |
| A1 | #108 样本中的 5 条原名只生成 2 条精确建议，3 条待确认。预览与提交分离，重复保存未增加记录 | `web/src/features/models/__tests__/model-aliases.test.tsx`、`TestUpstreamModelAliasDatabaseMatrix` |
| A2 | 单独绑定厂商路径、指定渠道、跨渠道隔离、失去最后来源提示、删除恢复、撤销并发保护 | 同上，另见 `TestAliasSelectionPerKey` |
| A3 | 重复、独立价格、令牌占用、全局冲突、版本过期、匿名、普通用户和受限管理员的读写均有验证 | `controller/model_management_test.go`、`router/api_router_test.go` |
| B1 | 仅平台站点提供的标准模型出现在广场和允许的目录中。令牌只允许 Flash 时 Pro 详情被拒，私有名不提供对应详情，直接发起 Chat 得到 404 | `TestUpstreamModelAliasDatabaseMatrix`、`TestUpstreamAliasRelayAndRetry` |
| B2 | 在本地模拟渠道 12 和 #108，捕获 Flash、Pro 手测的流式及非流式请求，普通分组也已验证两种名称。New API 和 Sub2API 分别验证了 Chat 流式及非流式转发 | `controller/relay_error_log_test.go` |
| B3 | 同一渠道 3 把命中密钥只计 3 份权重，标准名优先。显式映射链、缺失终点和循环均有验证 | `model/upstream_channel_test.go` |
| B4 | 验证空允许列表、空分组、分组大小写、过期、无额度、禁用、严格透传与亲和过滤。指定渠道验证自动分组、令牌限制与失败不扣费，指定密钥与自动恢复选模也已覆盖 | `TestAliasSelectionPerKey`、`TestUpstreamModelAliasDatabaseMatrix`、`TestUpstreamAliasRelayAndRetry` 和既有健康测试 |
| B5 | 0 优先级合计权重 600 + 200 + 200。高档 502 后换直连，捕获两次请求分别使用私有名与标准名，只结算一次 | `TestAliasSelectionPerKey`、`TestUpstreamAliasRelayAndRetry` |
| B6 | Chat、Claude 和 Responses 事件、Gemini 路径及批量向量、旧式 Embeddings 查询参数、OpenAI 图片和音频表单、Realtime 双向帧、任务提交和轮询测试 | `relay/convert_request_error_test.go`、`relay/channel/openai/relay_realtime_test.go`、`relay/channel/task/jsplugin/adaptor_test.go` |
| B7 | 同一用量按标准名扣 8 单位。对账兼容新旧日志，测试 75 单位按 0.4 转换为 30。个人日志及上游失败响应不返回私有映射字段 | `TestPlatformSiteUsageCostAliasMatching`、`TestUpstreamAliasRelayAndRetry` |
| B8 | 同步目标消失和恢复、撤销、缓存开关均已验证。隔离 PostgreSQL 双进程实测缓存开关下的新增与撤销。三库新建、v0.2.13 升级、重复启动以及独立日志库通过 | [数据库与缓存](architecture/data-cache-and-background-jobs.md) |

**尚未做的现场验证**　真实上游的模型身份、当前账户权限、实时余额与实际扣费需要在开发平台单独确认。管理员确认模型后可在渠道 12 仅启用两条规则，通过 `GET /api/channel/test/12?key_id=108&model=deepseek-v4-flash&stream=false` 及对应 Pro、流式组合复核。再用普通分组的 `POST /v1/chat/completions` 核验实际选钥、响应与结算。真实上游请求可能产生费用。

## 8. 核查依据与现有能力

### 当前仓库

| 核查点 | 可复查的入口 |
| --- | --- |
| 别名和预览 | `controller/model_meta.go`、`model/upstream_model_alias.go`、`model/alias_routing.go`、`web/src/features/models/components/dialogs/model-alias-dialog.tsx` |
| 管理权限和手动拉取 | `router/api-router.go`、`router/channel-router.go`、`controller/channel.go` 的 `FetchUpstreamModels`、`controller/channel_upstream_update.go` 的 `fetchChannelUpstreamModelIDs`。指定平台密钥的 `GET /api/channel/fetch_models/:id?key_id=…` 会持久化结果 |
| 同步和能力 | `service/platform_site_auth_flow.go`、`service/upstream_site.go`、`service/upstream_site_adapters.go`、`model/platform_site_resources.go`、`model/upstream_channel.go`、`controller/upstream_channel.go`。子密钥编辑路径的 `:keyId` 使用子记录 ID，拉取和测试的 `key_id` 使用路由密钥 ID |
| 目录和计价 | `controller/model.go`、`controller/user.go`、`service/group.go`、`model/model_meta.go`、`model/pricing.go`、`model/missing_models.go`、`model/model_auto_sync.go`、`relay/helper/price.go` |
| 分发和转发 | `middleware/distributor.go`、`model/ability.go`、`model/channel_cache.go`、`model/channel_satisfy.go`、`model/upstream_routing.go`、`service/channel_select.go`、`relay/helper/model_mapped.go`、`relay/compatible_handler.go` |
| 手测、恢复、日志和对账 | `controller/channel-test.go`、`controller/system_task_handlers.go`、`model/routing_key.go`、`model/routing_key_health.go`、`service/log_info_generate.go`、`service/platform_site_usage_cost.go` |

### 三个本机参考项目

- **New API**　`router/relay-router.go`、`middleware/auth.go`、`controller/model.go`。标准 `GET /v1/models` 经令牌认证和分组、模型限制、计价过滤，OpenAI 格式读取 `data[].id`。401、403 或业务失败不能当作空列表。`GET /api/user/models` 经用户身份认证，返回账号分组目录。
- **Sub2API**　`backend/internal/server/routes/gateway.go`、`backend/internal/server/middleware/api_key_auth.go`、`backend/internal/handler/gateway_handler.go`。普通 `GET /v1/models` 与 `GET /models` 走密钥、分组及平台规则。常规列表取模型 ID，Codex 清单另有分支。余额不足或分组停用可返回 403。
- **all-api-hub**　`src/services/apiService/` 中的 `newApiFamily/default/keyManagement.ts`、`newApiFamily/channelManagement.ts` 和 `sub2api/models/runtimeModels.ts` 区分账号目录、渠道拉取与单密钥运行时列表，后者校验 Bearer、HTTP 状态与 `data[].id`。`src/services/models/modelRedirect/` 里的匹配和增量合并可供批量预览参考。

### 2027-01-01 变更记录

**变更前**　[密钥调度](key-routing-strategy.md)和[平台站点](upstream-channel-platform-sites.md)已说明渠道映射和子密钥能力，缺少仓库别名与不同密钥实发名称的统一验收依据。

**变更后**　仓库增加可预览的渠道及全局别名规则，调度器在每把密钥内确定实际出站名。已记录本地验收结果、真实平台验证边界与回退方法。
