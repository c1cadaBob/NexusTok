# 密钥调度策略与日志可观测性

> 文档状态：代码事实基线
> 事实基线日期：2026-12-27
> 主要代码来源：`model/routing_key.go`、`model/upstream_routing.go`、`middleware/distributor.go`、`service/channel_select.go`、`controller/channel-test.go`、`model/channel_cache.go`
> 关联架构文档：[`docs/architecture/relay-routing-and-conversion.md`](architecture/relay-routing-and-conversion.md)、[`docs/architecture/provider-capability-matrix.md`](architecture/provider-capability-matrix.md)、[`docs/architecture/implementation-deviations.md`](architecture/implementation-deviations.md)、[`平台站点资源获取比较`](platform-site-resource-acquisition-comparison.md)

本文档整理 NexusTok 当前密钥调度策略、迁移前历史行为、统一 `key_id` 后的候选选择、重试切换、固定渠道/显式密钥测试、模型获取与管理员密钥配置，以及使用日志中密钥诊断字段的可见性。

本文档是密钥调用方式和调度规则的同步基准。凡是相关代码行为发生变化，都必须在同一个功能提交中更新本文档，并核对接口参数、候选过滤条件、回退行为和管理员可见字段。

## 1. 历史调度策略

统一密钥 ID 迁移前，系统里存在两类不同的密钥来源：

1. **普通密钥渠道**
   - 单密钥渠道直接使用 `channels.key` 作为请求凭据。
   - 多密钥渠道仍把所有密钥存放在 `channels.key`，按换行或 Vertex AI JSON 数组拆分。
   - 多密钥状态存放在 `channels.channel_info`：
     - `multi_key_status_list` 记录某个 `key_index` 的启用、手动禁用或自动禁用状态；
     - `multi_key_disabled_reason` 和 `multi_key_disabled_time` 记录禁用原因和时间；
     - `multi_key_mode=random` 时在启用密钥中随机选择；
     - `multi_key_mode=polling` 时使用渠道级轮询游标选择下一个启用密钥。
   - 调度时普通渠道先按渠道优先级进入候选，渠道内部多密钥选择不会形成全局可观察的密钥身份。

2. **平台站点渠道**
   - 平台站点账号保存在 `platform_site_accounts`。
   - 站点同步出的子密钥保存在 `upstream_keys`，每条子密钥有自己的状态、模型能力、倍率、权重、额度、过期时间和最后使用时间。
   - 平台站点调度时会展开子密钥候选，按子密钥 `key_priority` 和权重选择。
   - 历史日志中仅平台站点能看到 `upstream_key_id`，普通多密钥只能看到 `multi_key_index`，不能稳定定位到某一条具体密钥。

历史策略的问题是：普通密钥渠道和平台站点子密钥不是同一套身份体系，普通多密钥只有索引没有全局 ID；当密钥被追加、删除或重排后，日志里的索引不再是稳定排查线索。

## 2. 统一密钥身份

迁移后，所有可调度密钥都有统一的全局数字 `key_id`。该 ID 来自 `routing_keys.id`，管理员后续可用它在使用日志、测试弹窗、密钥管理面板和数据库中定位同一条密钥。

### 2.1 全局身份表

`routing_keys` 是统一身份表：

- `id`：全局 `key_id`，自增数字；
- `channel_id`：所属渠道；
- `source`：密钥来源；
  - `key_channel`：普通密钥渠道的密钥；
  - `platform_site`：平台站点同步出的子密钥；
- `source_ref_id`：来源表内部记录 ID。

### 2.2 普通密钥渠道

普通密钥渠道的真实凭据迁移到 `channel_keys`：

- `routing_key_id`：对应的全局 `key_id`；
- `channel_id`：所属渠道；
- `key_index`：兼容旧多密钥索引；
- `secret_ciphertext`：加密后的真实密钥；
- `secret_fingerprint`：密钥指纹；
- `status`、`disabled_reason`、`disabled_time`：密钥状态与禁用信息；
- `key_priority`：密钥优先级，服务端限制为 `0..99`；
- `conversion_ratio`、`weight`、`weight_override`：倍率与权重；
- `last_used_at`：最后使用时间。

迁移后 `channels.key` 会被清空，生产调度、手动测试、余额查询、模型同步和任务轮询都不再把 `channels.key` 当作凭据来源。旧列仅作为升级过程中的临时兼容输入：如果发现历史数据尚未迁移，系统会把它迁移到 `channel_keys` 后再使用。

### 2.3 平台站点渠道

平台站点继续使用 `upstream_keys` 保存站点子密钥详情，并新增 `routing_key_id`：

- `upstream_keys.id` 仍是平台站点密钥表内部 ID；
- `upstream_keys.routing_key_id` 才是统一调度和日志使用的全局 `key_id`；
- 站点同步新增密钥时创建新的 `routing_keys`；
- 已有密钥重新同步时保留原 `routing_key_id`；
- 缺失或恢复的密钥不丢失身份，除非该来源记录被删除。

## 3. 迁移规则

数据库迁移会在表结构自动迁移后执行：

1. 为缺少 `routing_key_id` 的 `upstream_keys` 创建或复用 `routing_keys`。
2. 对 `channels.key` 非空且 `upstream_kind=key_channel` 的渠道，按历史拆分规则生成 `channel_keys` 和 `routing_keys`。
3. 迁移旧多密钥状态：
   - 旧 `key_index` 保留为 `channel_keys.key_index`；
   - 旧禁用状态、原因和时间迁移到对应 `channel_keys` 字段；
   - 旧渠道级 `key_priority`、`conversion_ratio`、`key_weight_override` 复制到每条迁移出的密钥。
4. 迁移完成后清空对应渠道的 `channels.key`。
5. 迁移是幂等的：
   - 已存在 `channel_keys` 的渠道不会重复创建密钥；
   - 已存在 `routing_key_id` 的平台子密钥不会重新分配 ID；
   - 重复启动不会重复生成身份记录。

## 4. 统一调度策略

调度候选由渠道和具体密钥组成。`RoutingKeySelection` 保存密钥选择结果，主要调度和诊断字段如下。

- `key_id`：全局密钥 ID；
- `key_source`：`key_channel` 或 `platform_site`；
- `channel_id`：所属渠道；
- `secret`：解密后的真实请求凭据；
- `key_priority`：密钥优先级；
- `key_weight`：实际参与随机选择的权重；
- `effective_priority`：有效优先级；
- 兼容诊断字段：
  - 普通多密钥保留 `multi_key_index`；
  - 平台站点保留 `upstream_key_id`。

### 4.1 有效优先级

普通单密钥、多密钥和平台站点子密钥共用 `model/upstream_routing.go` 中的
`effectiveRoutingKeyPriority`。服务端按具体密钥的 `key_priority` 计算本次调度的有效优先级。

| 密钥优先级 | 有效优先级 `effective_priority` | 选择规则 |
| --- | --- | --- |
| `0`（默认值） | `0` | 忽略渠道优先级。同一次调度中符合条件的零优先级密钥跨渠道按权重共同参与选择。 |
| `1..99` | `channel_priority * 100 + key_priority` | 先比较渠道优先级，再比较密钥优先级，数值越大越优先。 |

例如，渠道优先级分别为 `9`、`0`、`-1` 时，三个渠道中优先级为 `0` 的密钥都在同一档。
这一档排在有效优先级 `903`（渠道 `9`、密钥 `3`）之后、`-1`（渠道 `-1`、密钥 `99`）之前。
调整渠道优先级不会改变零优先级密钥的档位。密钥的可用条件和权重仍独立生效。

### 4.2 权重选择

同一个 `effective_priority` 下，系统按密钥权重做加权随机选择：

- 平台站点密钥继续根据转换倍率自动计算权重，并允许管理员覆盖；
- 普通密钥渠道密钥迁移后也有自己的权重；
- 权重越高，被选中的概率越大；
- 如果同一有效优先级内所有密钥权重都为 `0`，系统退化为等概率随机选择，并记录系统告警，便于管理员发现异常配置。

### 4.3 普通密钥渠道候选

普通密钥渠道中，每条启用的 `channel_keys` 都是独立候选：

- 模型能力继承父渠道；
- 分组能力继承父渠道；
- 渠道状态必须启用；
- 密钥状态必须启用；
- 密钥健康状态不能是“禁用”或“失效”；
- 真实请求凭据来自 `channel_keys.secret_ciphertext` 解密结果。

### 4.4 平台站点候选

平台站点渠道继续按站点快照和子密钥能力过滤：

- 父渠道必须启用；
- 站点快照必须可用；
- 子密钥状态必须启用；
- 子密钥不能过期；
- 子密钥剩余额度不能为 0 或负数；
- 子密钥模型能力必须已同步；
- 子密钥必须支持请求模型；
- 子密钥凭据必须可解密。
- 子密钥健康状态不能是“禁用”或“失效”。

### 4.5 密钥健康状态

密钥健康状态保存在 `routing_key_healths`，按全局 `routing_key_id` 维护最近 5 次样本窗口：

- `routing_key_id`：全局密钥 ID，主键；
- `channel_id` 和 `source`：定位密钥所属渠道和来源；
- `samples_json`：最近最多 5 条样本，使用 TEXT JSON 保存；
- `sample_count`、`success_count`：当前窗口样本数和成功次数；
- `max_first_latency_ms`、`last_first_latency_ms`：窗口内最大首字/首包延迟和最近一次延迟；
- `last_sample_at`、`updated_at`：最近样本时间和记录更新时间。

样本来自普通 API 请求、已经选中具体 `key_id` 的管理员手动模型测试和周期恢复测试。每个样本记录成功/失败、首字/首包延迟和时间；失败样本还记录经过脱敏与截断的错误概括。没有收到首字/首包时，失败样本的延迟表示请求发出至失败的实际耗时。`samples_json` 新增的 `error_summary` 为可选字段，旧 JSON 可直接读取且不增加数据库列。健康接口将最近最多 5 条样本以 `health_samples` 返回，状态 Tooltip 按最新优先展示。

成功测试只向对应 `routing_key_id` 的窗口追加一条成功样本，不清空历史记录，也不保证一次成功后立即恢复。排查时应先核对 `key_id`：不同密钥的成功和失败样本分别判定，不能把另一条密钥的成功测试视为当前密钥已恢复。已有密钥没有健康记录时默认显示“启用”，保持兼容并继续参与调度。

健康状态定义如下：

| 状态 | 判定规则 | 是否参与自动调度 |
| --- | --- | --- |
| 禁用 | 管理员手动禁用密钥 | 否 |
| 启用 | 无健康记录、样本不足 5 次，或最近样本超过 24 小时 | 是 |
| 正常 | 最近 5 次全部成功，且窗口内最大首字/首包延迟小于 10 秒 | 是 |
| 降级 | 最近 5 次成功次数为 2-4 次，或全部成功但首字/首包延迟达到 10 秒及以上 | 是 |
| 失效 | 未获取到密钥、凭据不可用、过期、额度耗尽、模型能力不可用、站点快照不可用，或最近 5 次成功次数小于等于 1 次 | 否 |

因此生产自动调度会过滤“禁用”和“失效”，但“启用”“正常”“降级”继续按既有 `effective_priority` 和权重规则参与候选选择。管理员显式测试某个密钥时，只要密钥不是手动禁用且凭据仍可用，可以对当前健康状态为“失效”的密钥做恢复性测试；测试成功会写入新的健康样本，后续可恢复为“启用”“降级”或“正常”。

恢复任务每分钟扫描一次。首次探测失败后等待 30 分钟，首次成功后每隔 5 分钟确认一次，最多额外确认 5 次。确认中途失败仍继续本轮。确认结束后若仍失效或自动禁用，则回到 30 分钟探测。窗口一旦达到“正常”，写入该样本的事务立即清除恢复计划，保留最近一次自动测试时间和最近 5 条样本。自动禁用密钥恢复调度资格仍按原有的可路由条件判断，可以早于窗口恢复正常。

平台站点恢复只测试同一 `routing_key_id`。先按该子密钥的已同步模型、管理员允许列表、模型映射和测试用户分组选出候选，再按本地计价配置选择测试模型。手动指定 `key_id` 和 `model` 时仍严格校验这对参数。具体顺序见第 14.22 节。

## 5. 重试与分组切换

### 5.1 普通分组

每次选择时，系统对当前分组内可用密钥的 `effective_priority` 去重并降序排列。
`retry=0` 选择最高档，`retry=1` 选择第二档，以此类推。重试索引达到档位数时返回无候选。
候选不变时，所有零优先级密钥只占一个档位，重试不会逐条尝试同档的其他密钥。

### 5.2 `auto` 分组

`auto` 分组保留原有跨分组逻辑，但每个分组内部改为耗尽有效优先级：

1. 先进入第一个自动分组；
2. 在当前分组内按有效优先级从高到低重试；
3. 当前分组没有更多有效优先级后，再进入下一个自动分组；
4. 跨分组重试仍受现有令牌配置、可用分组和请求上下文约束。

### 5.3 固定渠道与亲和命中

固定渠道、任务来源渠道、渠道亲和命中后，不再直接使用父渠道旧凭据，而是在目标渠道内部按同一套密钥规则选择具体密钥：

- 如果目标是普通密钥渠道，则在该渠道的 `channel_keys` 中选择；
- 如果目标是平台站点渠道，则在该渠道的可路由 `upstream_keys` 中选择；
- 若目标渠道没有可用密钥，请求返回无可用密钥错误。

## 6. 显式 key_id 调度与测试

渠道测试接口支持 `key_id` 参数：

- `key_id` 是全局密钥 ID；
- 旧 `upstream_key_id` 仅作为平台站点兼容参数保留；
- 当传入 `key_id` 时，服务端会校验：
  - 密钥存在；
  - 密钥属于当前渠道；
  - 密钥来源与来源表记录匹配；
  - 密钥状态启用；
  - 密钥支持测试模型；
  - 密钥凭据可解密。

校验通过后，测试请求一定携带该密钥的真实凭据，并在日志 `admin_info.key_id` 中记录同一个 ID。校验失败时会返回明确错误，不会静默回退自动路由。

平台站点前端测试弹窗仍可用“自动路由”入口；当从具体子密钥操作入口打开时，前端发送全局 `key_id`，后端按显式密钥测试。

显式密钥测试不会因为该密钥近期健康状态为“失效”而静默切换到其他密钥；它会继续使用指定密钥做恢复性测试。若密钥已手动禁用、来源不属于当前渠道、凭据缺失或无法解密，则测试会明确失败。

## 7. 手动获取模型

渠道级和子密钥级获取模型使用同一个接口，但密钥选择规则不同：

```text
GET /api/channel/fetch_models/:id
GET /api/channel/fetch_models/:id?key_id=<routing_key_id>
```

### 7.1 渠道级入口

当请求不带 `key_id` 时：

- 保持渠道级获取模型行为；
- 普通渠道使用现有自动路由选择密钥；
- 平台站点使用当前可用子密钥自动选择；
- 渠道编辑抽屉和渠道主行入口不会携带之前子密钥操作残留的 `key_id`。

### 7.2 子密钥入口

当请求带 `key_id` 时：

- `key_id` 必须是 `routing_keys.id`；
- 服务端校验该密钥属于当前渠道；
- 校验密钥状态、过期时间、额度和凭据；
- 使用该密钥解密后的真实凭据构造上游模型请求；
- 请求失败时直接返回当前密钥的错误，不静默切换其他密钥。

普通 OpenAI 兼容渠道、Gemini、Ollama、Advanced Custom 和 Codex 的模型获取路径都遵循这一规则。Codex 在模型请求返回 401 后刷新凭据时，也继续使用当前显式 `key_id`，不会切换到其他普通密钥。

### 7.3 平台站点模型同步

平台站点子密钥获取成功后：

- 返回的模型保存到对应 `upstream_keys.models`；
- `models_synced` 标记为 `true`，即使上游成功返回空模型列表也表示“同步已完成但当前没有模型”；
- 重建该子密钥的真实 `upstream_key_abilities`；
- 按所有子密钥的有效模型重建父渠道模型并集；
- 刷新相关渠道、子密钥和路由缓存。

管理员配置的允许模型列表不会被模型同步覆盖。成功获取到空模型时，子密钥会因为没有有效模型而不可路由，但不会继续被误判为“尚未同步”。

## 8. 平台站点子密钥允许模型

平台站点子密钥可以配置管理员允许使用的模型集合。该配置只限制该子密钥，不改变上游同步得到的真实模型能力：

- `allowed_models = NULL`：未配置限制，允许全部真实同步模型；
- `allowed_models = []`：明确禁止该子密钥的全部模型；
- `allowed_models = ["model-a", "model-b"]`：只允许列表中且真实同步存在的模型。

实际可路由模型为：

```text
effective_models = synced_models ∩ allowed_models
```

未配置限制时，`effective_models` 等于全部真实同步模型。允许列表中的未知模型会被管理接口拒绝；模型名比较继续复用现有模型归一化规则。

管理接口：

```text
PATCH /api/channel/:id/upstream-keys/:keyId
```

请求规则：

- 省略 `allowed_models` 表示不修改；
- `allowed_models: []` 表示明确禁用全部模型；
- `clear_allowed_models: true` 清除限制并恢复允许全部同步模型；
- `allowed_models` 和 `clear_allowed_models` 不能同时出现；
- 变更后立即重建子密钥可路由状态、父渠道模型并集和相关缓存。

模型同步只更新真实模型和真实能力记录，不会把管理员允许列表写入能力表，也不会覆盖允许列表配置。

## 9. 管理员渠道列表的按模型最低倍率

管理员渠道列表支持按指定模型计算最低倍率并排序：

```text
GET /api/channel?model=<model>&sort_by=model_ratio&sort_order=asc
GET /api/channel/search?model=<model>&sort_by=model_ratio&sort_order=asc
```

这项能力只影响管理界面的筛选、显示和排序，不参与实际请求调度，也不会改变密钥选择顺序。

管理员通过渠道列表现有的“按模型筛选”输入框指定最低倍率计算模型。该输入框支持搜索当前可用模型候选，也允许手动输入尚未出现在候选列表中的模型。筛选不含 `*` 或 `?` 时使用大小写不敏感的包含匹配；包含通配符时按完整模型名匹配，`*` 匹配零个或多个字符，`?` 匹配一个字符，例如 `gpt-*` 匹配 `gpt-4o`，需要包含匹配时使用 `*gpt-*`。启用最低倍率排序后，选中的模型只作为倍率计算目标，不再作为渠道或子密钥的前端过滤条件；未启用最低倍率排序时，输入框继续保持渠道和子密钥模型筛选行为。

计算规则：

- 普通密钥渠道只统计包含指定模型的可路由密钥；
- 平台站点只统计支持指定模型且当前可路由的子密钥；
- 可路由密钥会排除“禁用”和“失效”健康状态；
- 同一渠道取符合条件密钥中的最小生效倍率；
- 不支持指定模型、没有可用密钥或没有有效倍率的渠道仍保留，`model_ratio` 为空；
- 升序和降序时空倍率都排在最后；
- 同倍率使用渠道 ID 作为稳定排序条件；
- 未指定模型时使用渠道当前全部可用密钥中的最低倍率。

普通筛选和最低倍率排序使用同一套大小写不敏感的模型匹配规则，但用途不同：普通筛选决定管理列表中的渠道和展开子密钥是否显示；最低倍率排序只把匹配指定模型且当前可路由的密钥纳入倍率计算，展开子密钥表仍显示全部已加载密钥。模型候选使用上游密钥同步模型与 `allowed_models` 的最终有效模型交集；数据库查询只做候选预筛选，最终按模型 token 在应用层确认，并转义 SQL 的 `%`、`_`、`!` 和反斜杠，保证 SQLite、MySQL、PostgreSQL 结果一致。管理页面的搜索通配符只用于搜索、展示和倍率计算。实际路由另按 `RoutingMatchModelName` 的内置规则识别特定模型族。

平台站点的余额和已使用额度以平台同步接口返回的 `balance`、`used_quota` 为准，同时保存到 `PlatformSiteAccount` 和父渠道；执行同步渠道或更新余额时会一起刷新这两个字段。`used_quota` 明确返回 `0` 时仍视为有效上游结果；仅当上游没有返回账号级已用额度时，才将本次同步中明确返回的子密钥已用额度求和作为回退值。管理端状态查询返回后优先展示同步结果，不使用本地请求日志或本地累计值替代。Sub2API 如果使用 `api.` 转发地址，只有同协议、同端口的去 `api.` 候选管理站页面明确回指原始 API 地址时才会自动纠正管理地址；失败时保留原配置并不发送凭据。

平台站点同步的资源来源必须能回溯到参考项目真实接口。New API 资源至少包括
`/api/status`、`/api/user/self`、用户组、`/api/user/models`、`/api/pricing`、
Token 分页和 `/v1/models`；Sub2API 资源至少包括 auth/me、Profile、Groups、Group Rates、
Dashboard Usage、Usage Stats、Keys、Admin accounts/data 和 `/v1/models`。New API Token、
Sub2API 普通 Key 和 Admin Key 资源分页每页 100 条、最多 1000 页。管理地址、Relay 地址、Models
地址和协议端点分别记录来源与最近确认时间；`supported_endpoint`、group ratio、
模型限制和单密钥模型能力不能仅依据平台名称推断。

当资源同步部分成功时，路由继续使用最近成功的资源快照。安全验证、Passkey 或
Admin Key step-up 拒绝只标记资源为 `secure_verification_required`，不把旧密钥标记
为缺失；只有完整分页成功后才执行缺失判定。资源接口只返回掩码和管理员可见诊断
字段，使用日志继续通过 `other.admin_info` 保持普通用户不可见。

`GET /api/channel/:id/upstream-keys` 的当前实际响应还包含每条 Key 的 `UsedQuota`、
`RemainQuota`、`ExpiresAt`、`Models`、`ModelsSynced`、`Status`、可路由状态和不可用
原因；`KeyPreview` 仅为脱敏展示，完整 Secret 不返回。Sub2API 参考平台的
`/api/v1/user/platform-quotas` 尚未被当前适配器调用，账号级模型也不能复制为所有
子 Key；当前路由模型能力主要来自每条完整 Key 的 Relay `/v1/models` 或 `/models`
探测和 Key 自身明确的模型限制。

平台站点可以使用 `http://`、`localhost`、回环地址、私有 IPv4/IPv6 和内网 DNS
地址。私有地址和 HTTP 仅由平台站点专用同步客户端放行，其他用户可控 URL 仍受
全局 SSRF 规则约束。Sub2API 的管理地址与转发地址分开保存：持久化管理地址使用
`PlatformSiteAccount.base_url`，页面配置发现的 OpenAI 兼容地址使用
`relay_base_url`，父渠道基础地址使用实际转发地址并避免重复 `/v1`。如果最终 HTML
来源与明确声明的 Relay 同源，本轮管理请求根地址使用最终可信来源，但不覆盖持久化
管理地址；如果 Relay 是 `api.` 直接父子域，则管理请求仍使用管理地址。

平台站点的 `password` 认证继续手动输入用户名和密码；New API 主体优先使用
`username/password`，邮箱输入仅在明确凭据错误或 HTTP 401 后兼容其它主体；Sub2API
邮箱首请求严格使用 `email/password`，仅在明确凭据错误或 HTTP 401 后最多一次使用
`username/password`，不发送混合主体。Sub2API 首路由只有 404/405 才回退
`/auth/login`，400 `INVALID_REQUEST`、WAF、安全验证、限流、权限和网络错误不触发
登录重试。其它认证统一通过“自动配置”
入口和短期、管理员绑定、Origin 精确匹配、一次性消费的浏览器 Capture Session
采集。采集过程中按 Access Token/Refresh Token、Admin Key、Cookie 的顺序自动选择；
采集不到任何可用凭据时失败，不允许手动补填或静默改变认证类型。安全验证、WAF、限流、
权限拒绝、网络错误和其它非 401 结果不触发登录主体重试。前端表单只提交
`capture_id`，凭据最终仍整体加密保存。同步失败继续保留最近一次成功快照。

标签模式以标签内最小倍率作为标签排序值，按标签分页并返回该页标签下的全部渠道。没有有效倍率的标签排在最后。

前端最低倍率列、渠道卡片和标签聚合优先使用后端计算的 `model_ratio`。指定模型不存在时显示 `-`，不把渠道的其他模型倍率误显示为指定模型倍率。
最低倍率排序启用时，展开的平台站点子密钥表仍展示全部已加载子密钥；排序目标不会被误用为子密钥列表筛选条件。后端只把包含该模型且当前可路由的密钥纳入倍率计算，因此不支持该模型的渠道或密钥不会影响排序，但渠道本身仍保留在列表中。

## 10. 密钥优先级与管理入口

平台站点子密钥和普通多密钥都支持在密钥列表中直接使用加减号调整 `key_priority`：

- 服务端范围统一为 `0..99`；
- 平台站点调用 `PATCH /api/channel/:id/upstream-keys/:keyId`；
- 普通多密钥调用 `POST /api/channel/multi_key/manage`，`action=update_key`；
- 普通多密钥优先使用全局 `key_id`，`key_index` 只作为兼容回退；
- 前端连续点击使用防抖合并请求；
- 更新失败时恢复服务端值。

渠道表单、普通多密钥编辑弹窗和平台子密钥编辑弹窗均说明优先级为 `0` 时忽略渠道优先级。
编辑弹窗仍可用于精确输入倍率、权重和允许模型等配置。

平台站点子密钥展开后，子表根区域与渠道主表滚动容器的可视宽度对齐，不随整张渠道宽表扩展。桌面端不再创建独立的子密钥横向滚动容器，渠道主表滚动容器统一承载子密钥宽表的左右移动；普通表格模式使用 `table-container`，分体表头模式使用 `data-table-scroll-container` 作为渠道级滚动基准。子表根区域只限制可视宽度并使用普通相对定位，不使用 `sticky left-0` 固定整张子密钥宽表，因此密钥 ID、名称、密钥、状态、模型、倍率、优先级、权重和同步时间等普通字段会随渠道主表横向滚动。子密钥操作列固定在当前可视区域右侧，并使用不透明背景和较高层级覆盖滚动中的字段内容。纵向滚动时，固定行为只作用于展开子表范围，不提升为页面级固定。子表进入渠道页面时默认折叠，展开状态不写入或读取 localStorage；用户手动展开只在当前页面生命周期内有效。子表不提供多选、全选或批量启停工具栏，保留每个密钥行的单独启用/停用、编辑、测试、余额、拉取模型和删除操作。移动端继续使用移动端子密钥列表自己的布局。

## 11. 无可用密钥与自动禁用

首次选渠失败时，按[请求分组和模型配置](#2026-12-27-无候选时区分模型配置与密钥状态)区分 404 与 503。渠道内没有可用密钥时，系统沿用以下处理方式。

- 普通请求会返回无可用渠道或无可用密钥错误；
- 普通密钥渠道的单条密钥发生可自动禁用错误时，优先自动禁用该 `key_id` 对应的 `channel_keys`；
- 如果普通密钥渠道所有密钥都不可用，父渠道会进入自动禁用状态并关闭能力；
- 平台站点子密钥发生可自动禁用错误时，优先禁用对应 `upstream_keys`，父渠道是否仍可路由取决于其他子密钥是否可用。

手动渠道测试失败不会触发自动禁用；自动健康检查仍沿用原自动禁用策略。

## 12. 使用日志可观测字段

成功请求和可记录的失败请求都会通过 `other.admin_info` 记录管理员诊断字段：

- `key_id`：全局密钥 ID；
- `key_source`：`key_channel` 或 `platform_site`；
- `key_priority`：密钥优先级；
- `key_weight`：本次选择使用的密钥权重；
- `effective_priority`：本次选择的有效优先级，密钥优先级为 `0` 时记录数值 `0`；
- `multi_key_index`：普通多密钥兼容索引；
- `upstream_key_id`：平台站点子密钥内部 ID；
- `upstream_key_name`、`upstream_key_ratio`、`upstream_key_weight`：平台站点兼容诊断字段。

这些字段只对管理员可见：

- 后端普通用户日志会剥离整个 `admin_info`；
- 前端也会按管理员视图做防御性隐藏；
- 管理员可在使用日志表格和详情弹窗中查看 key ID 与调度参数。

## 13. 为什么余额不足测试失败以前没有使用日志

历史行为中有两条不同路径：

1. **手动渠道/模型测试失败**
   - 旧实现只在测试成功后写消费日志；
   - 测试失败时直接返回接口错误；
   - 因此“模型测试提示余额不足”这类失败不会进入使用日志。

2. **普通 API 请求预扣费余额不足**
   - 普通请求在预扣费阶段发现用户余额、令牌额度或订阅额度不足时，会返回带 `NoRecordErrorLog` 选项的错误；
   - 这是为了避免用户余额不足产生大量错误日志噪声；
   - 因此普通 API 请求的预扣费余额不足仍不会写错误日志。

本次调整只改变手动渠道/密钥测试失败：

- 手动测试失败会写 `LogTypeError`；
- quota 为 `0`；
- 不触发自动禁用；
- 管理员日志中会记录本次测试使用的 `key_id` 和调度诊断字段。

普通 API 请求的余额不足预扣失败仍保持不写错误日志。

## 与架构文档的关系

本文是密钥身份、候选过滤、优先级/权重、平台站点子密钥、模型获取和日志可观测字段的详细同步基准；架构文档只描述这些规则在完整 Relay 链路中的位置。任何路由或日志行为变更都必须先更新本文，再更新架构文档和偏差登记。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-26 | 零优先级密钥调度 | 零优先级密钥按渠道优先级分档 | 同一候选集合内统一按有效优先级 0 加权选择，1～99 继续使用原公式 | 普通密钥、平台子密钥、重试档位、管理端说明和日志 | `TestRoutingKeyPriority`、`TestUpstreamChannelDatabaseCompatibility`、渠道组件测试 |
| 2026-12-24 | 密钥恢复与选模 | 自动测试沿用父渠道默认模型，恢复正常后可能保留计划 | 限定子密钥有效模型，窗口正常时立即清除计划 | 健康样本与测试入口 | 见第 14.22 节 |
| 2026-09-25 | 补充架构索引与元信息 | 已有密钥调度详细规则没有统一事实基线和架构入口 | 增加事实基线、代码来源、架构分工和变更记录；保留统一 `key_id`、候选和日志细节 | Routing Key、平台站点、模型获取、测试和管理员日志 | `model/upstream_routing.go`、`model/routing_key.go`、`middleware/distributor.go` 静态核对 |
| 2026-09-26 | 平台站点资源同步补充 | 调度文档只描述站点总快照和子密钥能力，未记录资源来源与部分失败处理 | 补充 New API/Sub2API 资源接口、端点来源、管理/Relay 分离、安全验证失败和旧快照保留规则 | 平台站点同步、路由过滤、管理员诊断 | 参考项目路由、`service/upstream_site_adapters.go` 与资源模型设计核对 |
| 2026-09-27 | NewAPI 类平台会话与资源失败回退 | Cookie 轮换、刷新会话和资源权限失败的调度影响未明确；部分分页失败可能被误解为密钥缺失 | 统一 CookieJar 优先级和 Dashboard Refresh 契约，认证成功后保存部分快照，完整分页前禁止缺失判定，并明确 `last_sync_at` 与管理员诊断边界 | NewAPI 派生平台密钥候选、模型能力、同步回退和日志可观测性 | `service/upstream_site.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go`、平台站点专项文档 |
| 2026-09-27 | 平台站点渠道代理出站 | 平台站点认证和资源同步未读取渠道代理，代理网络失败可能被误判为密钥不可用 | NewAPI/Sub2API 的管理面请求按渠道配置复用 Transport；认证成功后的资源失败继续保留最近成功密钥、模型、倍率和权重快照，代理配置错误单独诊断 | 渠道 4 代理同步、渠道 5 认证、平台站点路由候选和管理员可见错误 | `service/upstream_site.go`、`service/platform_site_auth_flow.go`、`service/upstream_site_test.go` |
| 2026-09-29 | 校准平台站点 Key 资源与上游用量路由边界 | 文档没有集中说明管理端 `upstream-keys` 的额度/过期/模型字段、Sub2API 窗口额度缺口、账号级模型边界和父渠道 `UsedQuota` 来源 | 明确管理端返回 `UsedQuota`、`RemainQuota`、`ExpiresAt`、`Models`、`Status` 和脱敏 `KeyPreview`；完整 Secret 仍不返回；Sub2API 平台窗口额度未接入，账号级模型不能复制给所有 Key；父渠道 `UsedQuota` 来自平台同步上游累计用量 | 平台站点子密钥过滤、模型能力、额度展示、快照回退和路由调度 | `controller/upstream_channel.go`、`service/upstream_site.go`、`service/upstream_site_adapters.go`、[`平台站点资源获取比较`](platform-site-resource-acquisition-comparison.md) |
| 2026-09-30 | 旧版资源同步迁移与脱敏 fixture 验收 | New API/Sub2API 资源分页上限、登录主体兼容、Sub2API 读取顺序和完整 Key 优先级未与旧版完全对齐 | 三类 Key 资源恢复独立 1000 页；恢复受限主体兼容、New API 批量 Key 补偿、Sub2API 列表优先/详情补齐、单 Key 模型探测和失败快照边界；使用脱敏 fixture 验证路由与资源边界 | 路由候选、Key 模型能力、额度和资源状态 | `service/upstream_site_adapters.go`、`service/upstream_site_test.go`、脱敏 HTTP fixture 和 SQLite；未使用真实账号或站点 |
| 2026-10-03 | 平台认证协议修复与路由快照边界 | 认证流程保存失败可能阻断渠道创建；NewAPI 加密登录失败可能被误解为凭据或路由不可用；认证清理与快照保护的边界未记录 | 认证流程只以服务端流程身份保存，Sub2API 仅在凭据错误/401 后回退主体，NewAPI 仅在 404/405 回退明文；登录协议错误、清理告警和资源失败不删除最近成功路由快照 | 平台站点认证、路由候选、资源同步失败和管理员诊断 | `controller/upstream_channel.go`、`service/newapi_password_encryption.go`、`service/upstream_site_adapters.go`、`service/upstream_site_test.go`、脱敏 fixture 和本机参考源 |
| 2026-10-04 | Sub2API 管理资源成功与单 Key 模型失败分层 | 所有单 Key `/v1/models` 因余额不足或分组停用失败时，渠道刷新会覆盖管理资源成功结果并阻断历史路由快照 | 已有 `last_sync_at` 的渠道保留最近成功 Key 能力和路由候选，管理资源照常更新，`keys=partial`、`models=stale`；没有历史快照时仍禁止未确认模型路由，模型广场和分组目录不作为单 Key 能力 | Sub2API 资源同步、Key 候选过滤、模型能力和剩余额度刷新 | `service/upstream_site.go`、`service/upstream_site_test.go`、`docs/platform-site-resource-acquisition-comparison.md` |

### 14.1 2026-09-26 实现校准

**变更前**：平台站点的路由候选主要依赖 `UpstreamKey` 总快照和模型能力，资源来源、
管理地址与 Relay 地址的边界没有在调度基准中逐项登记；管理员资源读取失败的语义也可能
影响密钥缺失判定。

**变更后**：

- `UpstreamKey` 和 `UpstreamKeyAbility` 继续是路由兼容主数据。规范化的身份、分组、
  端点、端点能力和资源同步状态作为诊断与管理数据，不替换子密钥路由身份；
- 子密钥只有在实际密钥可解密、模型能力已确认、状态可用、未过期且额度允许时进入候选。
  New API `/api/user/models`、`/api/pricing` 或 Admin channel 模型只能提供账号诊断和
  能力来源，不能把全局模型复制到每个子密钥；
- New API 的 `supported_endpoint` 与 Sub2API 页面 `api_base_url` 分别保存端点来源。
  Sub2API 管理地址用于资源接口，Relay 地址用于模型和转发候选，不能因页面配置缺失而
  把管理地址误当作已确认的 Relay 地址；
- 资源同步部分失败、安全验证拒绝或 Refresh Token 轮换不确定时继续使用最近成功快照。
  只有完整 Token/Key 分页和详情校验成功后，才允许将未返回密钥标记为缺失；管理员倍率
  覆盖、权重覆盖和源倍率仍按既有公式保留；
- 管理员资源查询通过 `GET /api/channel/:id/upstream-resources` 读取资源状态，普通
  用户路由不会获得完整上游密钥、Cookie、Token 或 Refresh Token。

### 14.2 渠道 2、4、5 同步失败时的路由回退（2026-09-26）

平台站点同步失败必须与路由候选状态分开处理：

- `credentials_invalid` 只表示账号密码或上游认证凭据明确失败；
- `secure_verification_required` 表示 Turnstile、验证码、WAF、step-up 或人工浏览器
  验证尚未完成；
- 网络连接失败、等待响应头超时、TLS/DNS 错误记录为待重试/站点不可用诊断，不自动
  停用父渠道或删除已有子密钥；
- `sync_status=failed` 或 `running` 且 `last_sync_at > 0` 时，继续使用最近成功的
  密钥、模型能力、额度、倍率和权重快照；失败轮次不更新 `last_sync_at`，也不依据
  空响应执行密钥缺失判定；
- 只有真实返回 404/405 的兼容接口才允许尝试下一条路径。401/403、交互验证、WAF、
  step-up 和传输错误立即结束当前阶段，避免重复请求触发限流；
- 管理员可见诊断保留站点 ID、同步阶段、HTTP 状态、Content-Type、响应类别、失败
  计数和是否使用旧快照；密码、Cookie、Access Token、Refresh Token、临时令牌和完整
  响应体永远不进入日志或错误响应。

### 14.3 2026-09-27 NewAPI 类平台同步失败与路由快照

**变更前**：NewAPI 派生平台的 Refresh Cookie 轮换、Session ID 和 Bearer Token
状态可能没有持久化到同一凭据；Token 分页、明文 Key 或模型能力失败时，路由层难以
判断是账号失效、资源权限不足还是安全验证，存在误删旧密钥或误标缺失的风险。

**变更后**：

- 管理 API 的 `BaseURL` 保留路径前缀，Relay 地址不参与管理接口猜测；兼容资源路径只
  在 404/405 时尝试，401/403、HTML/WAF、业务失败和传输错误结束当前阶段；
- Dashboard Refresh 固定使用 `new_api_refresh` Cookie、`X-Auth-Session` 和当前
  Bearer Token。CookieJar 的同名轮换值优先，显式 Cookie 只补充 Jar 缺少的名称；
  轮换结果加密回写，避免下一轮调度继续使用旧 Cookie；
- 认证成功但资源失败时，继续使用最近成功的 `UpstreamKey`、
  `UpstreamKeyAbility`、模型、倍率和权重。只有完整 Token/Key 分页和校验成功后才把
  未返回密钥标记为缺失；
- 路由候选只读取已确认的真实密钥和模型能力。账号级模型、价格或 Admin 渠道诊断不能
  复制为每个子密钥的能力；资源失败状态由管理员资源接口查看，普通 Relay 不获得完整
  凭据；
- `sync_status=failed` 的本次轮次不更新 `last_sync_at`。管理员错误保留脱敏阶段、URL、
  HTTP 状态、Content-Type、响应类型、资源状态和快照回退信息，不写入密码、Cookie、
  Access Token、Refresh Token 或完整响应正文。

### 14.4 2026-09-27 平台站点渠道代理与候选快照

**变更前**：平台站点管理面没有使用渠道 `setting.proxy`，因此渠道 4 的管理认证、Refresh
和资源读取可能绕过已配置的局域网代理；路由层无法区分代理配置错误与上游凭据错误。

**变更后**：平台站点同步、密码登录和二次验证按渠道复用代理 Transport，平台会话的
CookieJar、Cookie 轮换、30 秒超时和重定向校验保持不变。代理配置无效单独显示为代理
错误；网络、认证、安全验证、权限和资源失败不删除最近成功 `UpstreamKey`、
`UpstreamKeyAbility`、模型、倍率和权重。只有完整资源分页成功后才执行密钥缺失判定，
管理 `BaseURL` 与 Relay 地址仍严格分离，兼容路径只在 404/405 时回退。

### 14.5 2026-09-27 NewAPI 子密钥能力与旧版同步边界

**变更前**：NewAPI 派生平台的 Token 列表分页、批量 Key 补偿和模型能力来源没有
完全按旧版同步契约登记；分页失败或账号级模型目录容易影响路由候选和缺失 Key 判断。

**变更后**：

- NewAPI Token 列表固定从 `p=1&page_size=100` 开始，只有完整分页和 Key 集合确认
  后才把未返回的 `UpstreamKey` 标记为缺失；`KeysComplete=false` 时继续使用最近
  成功的密钥快照；
- NewAPI Token、Sub2API 普通 Key 和 Sub2API Admin Key 资源分页上限均为 1000 页，
  由资源类型独立控制；其它管理资源分页不因本次迁移改变；
- `POST /api/token/batch/keys` 的部分响应只补偿缺失 ID，`POST /api/token/{id}/key`
  只有 404/405 才用 GET 回退，空值和掩码值不可路由；
- Sub2API Key 列表已经返回完整值时跳过详情，缺失或掩码时才读取详情；缺少模型时
  才使用该 Key 的完整 Secret 探测 `/v1/models`，失败只影响该 Key 当前轮次；
- `model_limits`/`models` 等 Token 字段是单个 Key 的首选模型来源；没有字段时才
  用该 Key 自己访问 `/v1/models`。账号级模型、价格和 Admin channel 模型不能复制
  为所有 Key；
- 没有历史成功快照时，认证成功、分页完整、至少一个完整 Key 和真实模型能力确认
  后，父渠道更新 `sync_status=success` 与 `last_sync_at`。已有 `last_sync_at` 的
  Sub2API 渠道如果管理面、身份、余额/用量和 Key 列表成功，但所有单 Key
  `/v1/models` 因 `INSUFFICIENT_BALANCE`、`GROUP_DISABLED` 等资源条件失败，则本轮
  仍更新管理资源并保持父渠道成功；`keys` 为 `partial`、`models` 为 `stale`，
  最近成功的 `UpstreamKey`、模型能力、倍率和权重继续作为路由候选。模型广场、
  分组目录或账号级模型不得冒充单 Key 能力；可选资源失败继续区分权限、安全验证、
  WAF、代理和网络错误；
- NewAPI Dashboard Refresh 继续使用 `new_api_refresh`、`X-Auth-Session` 和 Bearer
  Token；渠道代理读取 `setting.proxy`，不进入路由文档中的固定地址或源码常量。当前
  前端页面和资源展示模型保持不变。

### 14.9 2026-10-03 Sub2API Relay 地址发现与模型候选

**变更前**：Sub2API 页面配置中的 `api_base_url` 只按最初输入的管理地址解析，
跨注册域的 Relay 地址会因为“同注册域”限制被丢弃；之后单个 Key 的模型探测可能
错误地访问管理站点，导致认证成功但资源快照没有可路由模型能力。

**变更后**：

- 页面配置请求保留 HTTP 客户端跟随重定向后的最终 HTML URL。相对
  `api_base_url` 以最终 HTML 页面 URL 为解析基准，而不是以原始管理地址为基准；
- 页面明确声明的 Relay 地址只有在与最终 HTML 页面来源或原始管理地址具有相同
  协议、主机和有效端口，或与原始管理地址构成严格直接 `api.` 父子域关系时才接受。
  页面从 `hhw1231.com` 跳转到
  `hengwenapi.com`，并声明 `https://hengwenapi.com/v1` 的场景可以通过校验；
  未在页面配置中明确声明的第三方地址仍拒绝，不放宽 HTTP/HTTPS、端口、重定向
  和 SSRF 校验；
- 管理地址用于登录、当前用户、Profile、分组、额度和密钥接口；最终页面同源场景下
  本轮请求根地址切换为最终可信来源，持久化管理地址不变。发现的 Relay 地址只用于
  单 Key 的 `/v1/models` 或 `/models` 探测以及后续转发。管理地址和 Relay 地址分别
  写入平台站点快照，父渠道基础地址使用实际 Relay 根地址；
- Relay 模型探测只发送当前完整 Key 的 `Authorization` 和 `x-api-key`，清空 Cookie
  Jar，不复制管理 Cookie、Origin、Referer、`X-Requested-With` 或 `X-Auth-Session`；
  分组/账号模型目录不能替代单 Key 确认，未确认模型的 Key 不进入路由；
- 只有单个 Key 成功读取到真实模型能力后才会进入可路由模型候选。单 Key 的模型
  读取失败、部分分页失败或本轮资源同步失败时，保留最近一次成功快照，不把密钥
  误判为缺失或把认证失败覆盖为凭据失效；
- Sub2API 首次邮箱登录只发送 `email/password`；`/api/v1/auth/login` 仅在明确
  404/405 时回退 `/auth/login`，`400 INVALID_REQUEST`、安全验证、限流、权限和
  网络错误不触发路由或主体字段扩展。只有明确的 401 凭据错误允许邮箱主体最多
  一次回退为 `username/password`，条款 revision 只在上游明确要求时读取并重试
  一次；
- Relay 发现属于管理页面声明的受信范围，不等同于浏览器 Capture 登录态。浏览器
  Capture 产生的登录材料不执行后台注销；账号密码同步只清理本轮由 NexusTok
  创建的临时密码会话。

**变更记录**：2026-10-03，补充重定向后的页面来源、跨域 Relay 可信规则、单 Key
模型确认和 Sub2API 严格登录请求边界。

### 14.6 2026-09-30 NewAPI 站点路由身份与 Relay 地址

**变更前**：平台站点前端可能把 `UpstreamKey.ID` 当作规范 `key_id`，已有错误、
跨渠道或来源不匹配的 `RoutingKey` 也可能被继续使用；NewAPI 站点的管理地址、
Relay 地址和渠道请求根地址没有统一校验，模型别名判断可能直接拿下游名称匹配
上游子密钥。

**变更后**：

- 平台站点规范 `key_id` 是 `RoutingKey.ID`。历史前端或旧数据传入
  `UpstreamKey.ID` 时，仅在同一渠道、`source=platform_site` 且
  `source_ref_id=UpstreamKey.ID` 成立时兼容回退；跨渠道、错误来源、错误引用或
  已删除关系返回密钥失效错误，不跨渠道复用路由身份；
- 所有平台站点 Key 在启动迁移、资源查询和路由选择时都执行关系校验。缺失、错误或
  跨渠道关系按当前渠道和当前 `UpstreamKey` 查找或创建新的 `RoutingKey`，错误的
  旧记录保留但不再被当前 Key 使用；
- NewAPI 和 Sub2API 账号 `BaseURL` 保存管理地址，`RelayBaseURL` 保存实际 Relay
  地址，渠道 `BaseURL` 保存去除末尾 `/v1` 的 Relay 根地址。请求最终只追加一次
  `/v1`，不使用管理密码、Cookie、Dashboard Token 或掩码值作为 Relay Key；
- 自动路由、显式 `key_id` 和历史 `upstream_key_id` 使用同一模型映射判断：先把
  渠道下游别名解析成真实上游模型，再检查该子密钥已确认的模型能力。完整 Secret
  只在服务端临时内存中解密使用；
- 本次回归只使用脱敏 `httptest`、SQLite 和本地源码静态核对，未使用真实平台账号、
  密码、Cookie、Token、网络捕获或截图，也未执行真实上游计费请求。

### 14.7 2026-10-02 平台站点密码同步与路由快照边界

**变更前**：平台站点路由文档只说明凭据刷新和资源失败快照，没有明确账号密码同步
是否复用历史 Token、Cookie、Session ID，也没有记录清理失败对候选密钥和管理员可见
状态的影响。

**变更后**：

- 密码模式后台同步每轮直接用账号密码登录，不发送已保存的 Access Token、Refresh
  Token、Cookie 或 Session ID。NewAPI 资源读取后先调用
  `POST /api/user/auth/logout`，再按本轮 SID 调用 `DELETE /api/user/sessions/{sid}`；
  Sub2API 只向 `POST /api/v1/auth/logout` 提交本轮 Refresh Token。两者均不撤销其他
  设备会话，认证方式为 Access Token、Admin Key、Cookie 或浏览器 Capture 时不执行
  后台注销。
- Cleanup 的网络错误、意外 5xx、缺少 Sub2API Refresh Token 或幂等状态只形成脱敏
  告警；不会删除已有 `RoutingKey`、`UpstreamKeyAbility`、模型、额度、倍率或权重，
  也不会把账号直接改成 `credentials_invalid`。资源、分页和快照写库失败仍按最近
  成功快照过滤候选。
- 密码认证成功后长期凭据只保留密码、真实用户名、可选 User ID、认证时间和正常
  状态。用户名由 `username`、`user_name`、`login` 或邮箱字段抽取，并通过同步状态
  接口回填编辑表单；管理员可见字段仍不包含 Token、Cookie 或完整 Key。
- 自动配置产生的 Access Token、Admin Key、Cookie 或 Refresh Token 仍可进入现有加密
  凭据结构并参与后续同步，但只从已验证的 `capture_id` 进入保存链路。Capture
  解析后由 Redis/内存 claim 一次性占用，保存成功消费，校验或数据库失败释放，避免
  同一完整凭据快照被并发创建多个渠道。

### 14.8 2026-10-03 平台认证流程与登录协议失败边界

**变更前**：渠道创建阶段的认证流程失败可能被误认为平台站点不可用，认证协议失败
也没有明确说明是否会影响已有路由候选和最近成功快照。

**变更后**：

- 有 `auth_flow_id` 时，保存请求不再携带表单中的用户名和密码；旧客户端仅残留用户名
  时由后端兼容，最终用户名来自一次性流程解析，不把客户端残留值用于路由或凭据；
- NewAPI 的加密密钥读取、RSA-OAEP/v2 信封和 404/405 明文回退属于认证协议阶段。
  403、5xx、网络错误和无效加密配置直接结束认证，不发送第二种明文请求，不触碰已有
  `RoutingKey`、`UpstreamKeyAbility` 或模型能力；
- Sub2API 的邮箱优先和凭据错误后用户名回退属于认证主体兼容阶段，条款、安全验证、
  限流、权限和网络错误不重试主体；400 `INVALID_REQUEST` 也不视为凭据错误。只有
  首路由 404/405 才回退 `/auth/login`，只有响应明确要求条款时才读取公开设置并携带
  revision。资源失败、分页失败或 Cleanup 告警只影响本轮同步状态，继续按最近成功
  快照进行候选过滤；
- 管理员诊断仅保留阶段、脱敏 URL、HTTP 状态、错误类别和快照回退信息，不记录密码、
  Token、Cookie、Session ID、Admin Key 或完整上游响应。

### 14.10 2026-10-04 Capture 登录态与路由候选边界

**变更前**：自动配置 Helper 在上游登录完成前可能提交失败，导致待保存渠道无法形成
经过验证的登录态；NewAPI 旧版 Cookie 页面缺少稳定用户 ID 请求头，Sub2API 浏览器
Session Restore 的旧版客户端协调键覆盖不足。

**变更后**：只有 Capture Helper 验证当前用户或 Admin 权限成功后，Access Token、Cookie、
Admin Key 或 Refresh Token 才能进入现有加密凭据结构；暂时未登录只保持 Capture
Session `pending` 并自动/手动重试，不会创建任何路由候选。NewAPI 使用
`localStorage.uid` 等安全来源生成数字 `New-Api-User`，Cookie 验证成功后才探测
`/api/user/token`；Sub2API 使用 localStorage、页面状态和 IndexedDB 客户端 ID 恢复
浏览器会话，并通过 `/api/v1/auth/me` 验证后才提交。

Capture 产生的浏览器登录态不执行后台密码会话 Cleanup。渠道资源同步仍以每个完整
Sub2API/NewAPI Key 的真实模型能力为准：单 Key 探测失败保留最近成功的
`UpstreamKeyAbility` 和渠道模型，不使用账号级模型、分组目录或未验证模型扩张路由。
Helper 诊断只参与管理员故障定位，不参与密钥优先级、权重、倍率或可路由资格判断；
Helper `1.7.0` 合并当前站点可见 Cookie 与 `GM_cookie` Cookie，并删除完整
`auth_user` 后才提交已验证登录态；管理地址路径保持为渠道管理地址，不改变路由候选来源；
Cloudflare/Turnstile 等人工验证未完成时不产生路由变化。

无扩展 `capture_bridge` 只改变浏览器登录态回传方式，不改变路由候选判断。管理页先获取
桥接脚本并复制不含敏感值的短启动片段；片段在上游页面通过 `window.opener.postMessage`
请求脚本，随后请求或回传一次性 handoff/result。管理页校验活动窗口、Origin、Capture ID
和 Helper 版本后再完成同源提交。未经过当前用户或 Admin 验证的结果仍不会创建
`RoutingKey`、`UpstreamKeyAbility` 或渠道模型候选。

### 14.11 2026-10-05 旧版浏览器采集路径与路由候选边界

**变更前**：Capture Helper 已经具备 DOM 就绪、自动重试、NewAPI 用户头和 Sub2API
Session Restore 等兼容逻辑，但 Dashboard Refresh、Refresh Token 和代理子路径分支
仍有固定 API 路径假设。旧版 `service/upstreamaccount/capture.go` 的同源脚本路径
发现行为没有覆盖到这些刷新分支。

**变更后**：

- NewAPI 自动采集候选顺序仍为 Dashboard Refresh、Access Token、Admin Key、Cookie。
  Dashboard Refresh 现在将固定 `/api/user/auth/refresh`、同源 JavaScript 发现路径和
  由管理地址/页面配置推导的部署前缀合并尝试；请求继续携带页面 Origin、当前 Cookie
  和可用数字 `New-Api-User`，新版仅 Bearer 的站点不被旧用户头要求阻断；
- Sub2API 自动采集候选顺序仍为 Auth Token、Auth User、Refresh Token、Browser
  Restore、Access Token、Admin Key、Cookie。Refresh Token 只有在需要恢复 Access
  Token 时调用，并按 `/api/v1/auth/refresh`、兼容路径和同源发现路径尝试；恢复后仍
  必须通过 `auth/me` 验证；
- API 路径前缀从 handoff 管理地址、回传 `api_base_url`、当前页面、
  `__APP_CONFIG__` 和存储状态推导。`/api`、`/api/v1` 后缀会先剥离，仅保留反向代理
  部署前缀，从而不生成重复的 `/base/api/v1/api/v1/...`；
- 这些候选只影响已验证登录态进入现有加密凭据和路由候选的入口，不改变优先级、权重、
  倍率、单 Key 模型能力和失败时保留最近成功快照的规则。浏览器 Capture 登录态不
  参加后台密码同步 Cleanup，也不恢复旧版完整账号池、Preview 或 ChannelAccount
  同步体系。

### 14.12 2026-10-05 Sub2API `custom_endpoints` Relay 与路由资格

**变更前**：Sub2API `api_base_url` 为空或指向管理页面时，平台账号、渠道
`base_url` 和单 Key 模型探测可能共用管理地址；外部 Relay 只要满足客户端字段格式就
有被误纳入路由候选的风险。

**变更后**

- 页面配置解析以 `api_base_url` 为第一优先级，以页面公开声明的
  `custom_endpoints`/`customEndpoints` 第一个合法端点为回退；服务端在 Capture 完成
  时重新读取管理页面并精确匹配声明地址，不能仅凭 `relay_base_url`、同注册域名或
  客户端 Origin 通过；
- 平台账号的管理地址和 Relay 地址分别保存，渠道请求根地址使用 Relay 根地址；
  `RoutingKey` 仍只允许使用已由完整 Key `/v1/models` 确认的模型能力，页面账号级模型、
  分组目录和诊断字段不会扩大可路由模型集合；
- Relay 模型请求与管理请求隔离，禁止把管理 Cookie、Bearer、Origin、Referer、
  `X-Requested-With` 或 `X-Auth-Session` 传播到 Relay。资源同步部分失败时，既有
  `UpstreamKey`、`UpstreamKeyAbility`、模型和路由候选继续按最近成功快照保留；
- 真实站点脱敏验收显示渠道处于启用状态，7 条 Key 中 7 条
  `ModelsSynced=true`，模型列表可用；资源状态为 `partial/stale` 且使用最近成功快照，
  仍不改变“已确认能力才能路由”的规则。

### 14.13 2026-10-05 Sub2API Access Token 优先与路由资格

**变更前**：Capture 同时保存 Access Token 和 Refresh Token 时，后台可能先刷新；
失效 Refresh Token 会阻断仍有效的管理 Access Token，进而让本轮 Key/模型候选无法
更新。路由文档也没有明确刷新后必须重新验证当前用户。

**变更后**：

- Sub2API 认证先验证 Access Token，只有 `auth/me` 明确 HTTP 401 且有 Refresh Token
  才刷新；只有 Refresh Token 时直接刷新，刷新后的令牌轮换和过期时间解析完成后
  必须重新执行 `auth/me`。非 401、网络、WAF 和权限错误不触发令牌刷新；
- 管理地址和页面声明 Relay 继续分离，Relay 仅通过完整 Key 的 `/v1/models` 确认
  模型能力。只有 `ModelsSynced=true` 且存在 Secret、状态和额度条件允许的
  `UpstreamKey` 才进入 `RoutingKey` 候选，账号级模型目录和诊断字段不能扩大能力；
- 真实站点复核中至少 7 条 Key 在本轮同步成功确认模型并保持可路由；部分 Key 探测
  失败时沿用最近成功的能力快照并记录 `partial/stale + using_snapshot`，不删除已有
  `UpstreamKeyAbility` 或模型候选；
- Capture 登录态仍通过当前加密凭据、用户/渠道绑定和一次性 claim 消费，不参与后台
  密码同步 Cleanup，也不恢复旧版账号池、Preview 或 `ChannelAccount` 同步链路。

### 14.14 2026-10-05 Sub2API 过期时间解析与恢复候选边界

**变更前**：浏览器存储中的 `token_expires_at` 若以 JSON 数字保存，采集阶段可能
无法得到过期时间；没有 Browser Restore Client ID 或真实同源恢复路由时，空恢复请求
还可能干扰有效 `auth_token` 的优先验证。

**变更后**：采集脚本接受标量和对象两种存储形态，并将毫秒时间转换为 Unix 秒；
Sub2API 仍先使用 `auth_token` 和 `auth_user` 验证 `/api/v1/auth/me`，只有存在
`sub2api_auth_client_id` 且发现同源 `session/restore` 路由时才加入 Browser Restore
候选。缺少材料时只记录 `not_attempted`，不产生跨站或空请求。路由资格仍只来自
已确认 `ModelsSynced=true` 的完整 Key，失败时继续使用最近成功能力快照。

### 14.15 2026-10-05 Sub2API 配置包裹与 Cookie Client ID

**变更前**：Relay 候选和 Browser Restore 的路由前置材料只覆盖直接配置对象、
localStorage/sessionStorage 与 IndexedDB；Cookie 中的精确 Client ID 和
`JSON.parse` 包裹配置可能被遗漏。

**变更后**：Helper 以 localStorage、精确 `sub2api_auth_client_id` Cookie、IndexedDB
为恢复顺序，只有同源发现的 `session/restore` 才发送恢复请求；页面配置仅在有限命名
包裹字段内递归读取，并由服务端以结构化解码重新确认 Relay 声明。hash Token 只影响
脱敏存在性诊断，不改变认证候选或路由资格；只有完整 Key 的已确认模型能力进入
`RoutingKey`，资源失败仍沿用最近成功快照。

### 14.16 2026-10-05 Sub2API CSP nonce 桥接与路由资格

**变更前**：页面桥接在收到脚本后立即注入内联节点，动态 CSP nonce 尚未出现时会
导致桥接失败；路由文档没有明确该传输失败不应改变已存在的 Key、模型能力和渠道
候选。

**变更后**：桥接启动片段只在目标页面提供有效 nonce 后执行脚本；等待期间监听
`DOMContentLoaded`、脚本节点/nonce 变化并有限重试，超时向管理页发送经过窗口、
Origin、Capture ID 校验的失败消息。失败不调用完成接口、不创建或删除
`RoutingKey`，也不消费有效 Capture Session。成功采集后，Sub2API 仍先按管理地址
验证 `auth_token`/`auth/me`，再以页面公开声明的
`https://api-image.shour.bond` Relay 探测完整 Key 的 `/v1/models`；只有已确认的
`ModelsSynced=true` 能力进入路由，管理会话材料不传播到 Relay，资源失败继续使用
最近成功快照。该桥接修复不恢复旧版账号池同步体系，浏览器采集登录态不参与后台
密码 Cleanup。

### 14.17 2026-10-13 密钥自动恢复测试与路由健康样本

**变更前**：`routing_key_healths` 只保存真实请求和管理员测试产生的健康样本，失效或
自动禁用的密钥没有统一的周期恢复测试；平台站点子密钥和普通多密钥也没有共享恢复
节奏，自动禁用状态只能依赖下一次真实请求或人工操作恢复。

**变更后**：

- 所有具有统一 `routing_key_id` 的普通 `channel_keys` 和平台站点 `upstream_keys`
  都可以进入 `routing_key_recovery` 系统任务。健康状态为 `invalid` 或业务状态为
  `auto_disabled` 的密钥在到期后测试；手动禁用密钥、手动禁用父渠道、缺失密钥和
  静态不可测试凭据始终排除；
- 首次候选发现立即测试。首次失败记录失败健康样本并在 30 分钟后再次探测。首次
  成功后若尚未正常，则最多额外测试 5 次，每次间隔 5 分钟。确认阶段
  的失败不会提前结束本轮，5 次完成后按当前健康摘要决定清理状态或回到 30 分钟
  的探测节奏；
- 恢复测试不新增独立的“恢复成功/失败”判定，成功和失败都写入原有最近 5 条
  `routing_key_healths` 样本窗口，成功样本记录首包/首字延迟。正常生产路由仍由
  `RoutingKeyHealthAllowsRouting` 过滤，恢复测试只通过显式密钥选择路径绕过
  `invalid`/`auto_disabled` 的路由过滤；
- 健康样本重新满足现有可路由策略时，自动禁用密钥恢复为启用并重算父渠道可用性；
  该动作不适用于手动禁用，也不增加额外的 5/5 成功门槛。Redis 不参与恢复节奏、
  样本保存或状态判断；
- 管理接口在普通多密钥和平台站点子密钥响应中返回恢复阶段、下次测试时间和确认
  进度，前端只在存在恢复状态时展示恢复测试提示，不返回凭据、Token、Cookie 或
  上游响应正文。

### 14.18 2026-10-14 使用日志成本与密钥倍率快照

**变更前**：密钥调度会把 `upstream_key_ratio` 写入消费日志的管理员信息，但平台站点
成本按 UTC 五分钟窗口批量读取，缺少请求级关联时还会延迟重试。

**变更后**：

- 每个消费或错误日志仍通过已选中的统一 `routing_key_id` 记录当时的上游密钥倍率
  快照；估算成本时只读取脱敏的 `admin_info.upstream_key_ratio`，不会重新解密、
  猜测或复用其它密钥的倍率；
- 每条 Sub2API/NewAPI 平台站点请求只处理一次成本。成功响应若带有平台确认的成本
  按渠道倍率换算后使用；否则 Sub2API 优先查询普通用户接口 `/api/v1/usage` 并解析
  `actual_cost`，仅在路由返回 `404/405` 时兼容回退 `/api/v1/admin/usage`，NewAPI
  普通账号优先查询 `/api/log/self`，仅在路由返回 `404/405` 时回退 `/api/log/` 并解析
  `quota`。错误请求不查询上游，成本固定为 `0 estimated`；
  权限不足不伪装成路由缺失；
- 上游请求 ID按 `request_id`、`requestId`、`upstream_request_id`、`upstreamRequestId` 兼容解析，并优先精确匹配。缺少可靠 ID时，使用相同渠道、模型和三秒
  内唯一候选；多候选、时间超出容差、权限/认证/响应/安全验证失败均直接进入
  一次性估算路径；
- Sub2API 的美元成本转换为 `common.QuotaPerUnit` 额度，NewAPI 的 quota 沿用本项目
  额度单位。上游成本可覆盖估算成本，估算不能覆盖上游成本；缺少倍率快照时仍写入
  `0 estimated`，保证 root 日志成本字段有明确值；
- 成本映射仍保存在主数据库，窗口任务补查尚未确认的成本。独立日志库、
  ClickHouse 和 Redis 不参与成本持久化，成本来源文字不在前端显示，仅用绿色/黄色
  背景区分上游和估算。该规则不改变密钥候选过滤、权重、优先级或恢复测试节奏。

### 14.19 2026-10-16 平台站点真实上游成本同步修正

**变更前**：普通 `user` 平台账号的 NewAPI 成本查询固定访问管理员日志，`403` 后进入
本地估算；每条成本查询重新签发密码会话，容易触发会话签发限制；Sub2API/NewAPI 的
标准 `X-Request-ID` 没有进入本地上游请求 ID，真实 usage 记录只能依赖时间窗口匹配。

**变更后**：Sub2API 优先访问普通用户 `/api/v1/usage`，NewAPI 普通账号优先访问
`/api/log/self`；两者只有真实 HTTP `404/405` 路由缺失时才回退管理员接口，`401`、`403`、
`429` 和权限错误不回退。成本查询会话按渠道在进程内缓存并串行保护，认证失效才重认证，
`AUTH_SESSION_ISSUANCE_LIMIT` 进入失败冷却；密码临时 Token、Cookie、Session ID 不写回
凭据。响应头保持 `X-Oneapi-Request-Id` 优先并兼容标准 `X-Request-ID`/`X-Request-Id`，
匹配窗口为三秒，多候选仍拒绝自动匹配。该修正不改变密钥候选过滤、权重、优先级或恢复
测试节奏。

### 14.20 2026-10-16 平台站点成本关联与日志原因可见性

**变更前**：Sub2API usage 的 `client:<id>` 来自上游生成并由响应头返回的 ID；NexusTok
反而发送一个上游忽略的客户端 ID并保留该值，精确匹配持续失败。普通 usage 接口只读取
第一页，高并发时可能漏掉目标记录；估算原因也未区分缺失 ID和 ID无匹配。

**变更后**：Sub2API 出站请求不携带伪客户端 ID；采用响应 `X-Client-Request-ID` 作为
权威关联值并规范化为 `client:<id>`，标准响应 ID独立保留。普通 usage 接口不支持请求 ID
筛选，因此按模型/日期分页到精确命中、跨过三秒窗口或达到查询上限。仅缺少权威 ID时按
唯一模型和三秒时间窗回退；有 ID但无记录时不模糊匹配，并显示明确原因。此变更不改变
渠道/密钥候选过滤、优先级、权重、重试或结算规则。实时兜底原因和可选 HTTP 状态/错误码置于管理员专属
`other.admin_info`，前端共用成本组件展示可访问 Tooltip；老记录显示历史原因未保存，
真实上游成本不显示旧原因。NewAPI 会话签发 `429` 仍需上游管理员处理，不由 NexusTok 绕过。

### 14.21 2026-10-19 密钥健康样本可观测性

**变更前**：失败健康样本的 `first_latency_ms` 固定为 `0`，样本没有错误概括；健康接口
只返回统计字段，状态 Tooltip 只能显示“近期失败”等原因，无法判断参与最近 5 条窗口的
具体请求，也容易把不同 `routing_key_id` 的测试结果混淆。

**变更后**：普通请求、管理员手动测试和恢复测试都按已选中的统一 `routing_key_id` 记录
实际失败耗时/首字延迟；错误概括在写入 `samples_json` 前经过敏感信息脱敏和长度截断，
旧样本缺少 `error_summary` 时按空值兼容读取。健康接口在保留原状态与统计字段的同时返回
`health_samples`，前端状态 Tooltip 使用浏览器本地时间、最新优先展示最多 5 条样本，格式
为“时间-成功/失败/高延迟-首字延迟（ms）/错误内容概括”；成功样本错误位置显示 `-`，
无样本时继续显示原有原因。五样本成功数阈值、10 秒高延迟阈值和单次成功不清空窗口的
调度规则不变，也不新增数据库列或迁移。

### 14.22 2026-12-24 恢复任务按子密钥选模，健康正常后退出

**变更前** 自动恢复传入空模型，由渠道测试入口取父渠道的 `test_model` 或首个模型。
子密钥不支持时，本地校验生成的 500 错误会进入失败窗口。手动测试或普通请求使窗口
恢复正常后，旧的 `probing` 标记可能残留，`confirming` 还会继续入队。

**变更后** `RoutingKeyRecoveryCandidate.TestModels` 只读取当前子密钥的有效模型。
存在启用的能力记录时，要求分组为空或与测试用户分组匹配。没有启用记录时使用已同步的
有效模型。兼容的渠道测试模型排在首位，其余按子密钥快照顺序排列。模型映射按目标校验，
请求保留映射前的名称。优先选本地已有计价配置或允许未定价的模型。若没有命中，首选项
仍由正式计价流程解析修饰符和价格。普通渠道沿用原有默认选模。

发出请求前，`GetRoutingKeyForRecoveryTest` 复核原密钥、快照、静态可用性及模型权限。
没有匹配模型、复核时模型已不可用、本地计价失败或排队时已恢复正常的候选计入
`skipped`，不追加健康样本，不切换密钥。未测试的密钥在下一轮扫描中按现有状态重新判断。
恢复任务不修改生产优先级、权重、计费公式或平台同步规则。

手动、普通和恢复请求共用窗口。窗口正常时清除恢复阶段、下次时间和确认计数。
升级遗留的正常且已启用密钥在下一轮扫描时清理。平台站点单次测试或整批测试结束后，
前端同时刷新渠道和子密钥查询。

## 2026-12-26 管理员使用日志成本汇总

**变更前** 管理员只能逐条查看密钥对应的上游成本。

**变更后** 管理员全部日志在用量后显示上游成本，沿用金额脱敏。按筛选后的消费和错误日志中不同的请求 ID 与渠道 ID 匹配主库，实际值优先，保留已有估算。仅本人视图和令牌日志不展示。调度、重试和倍率快照不变。

## 2026-12-26 模型自动同步与密钥能力

**变更前** 管理员通过模型管理手动更新资料和价格。

**变更后** 模型管理可按周期更新本站资料及价格。两项任务均不携带渠道密钥，不向渠道发起模型获取或连接测试，不改写密钥可用模型、健康状态、优先级、权重及失败回退。标为“保留本地”的模型不参与自动同步。价格变化影响后续本站计费，日志上游成本仍按请求对应的实际值或已有估算汇总。

## 2026-12-26 本人用量按账号归属统计

**变更前** 本人用量和速率按用户名过滤，改名会漏掉历史记录。

**变更后** GET `/api/log/self/stat` 经 `UserAuth` 后由 `LogFilter.ForUser` 使用登录账号 ID，忽略外部用户名和用户 ID，拒绝无效身份。用量统计所选时段内的消费，RPM、TPM 统计最近 60 秒。管理员 `/api/log/stat` 仍支持用户名检索，成本仅对 root 开放。

## 2026-12-26 渠道标签与缓存重建

**变更前** 批量改标签后从事务外回读，能力表可能保留旧标签。缓存预建和填充分组处理空格的方式不同，读取失败还可能发布空路由。

**变更后** 同事务回读并重建能力。新增、重建能力及内存路由统一去掉空白与重复分组。内存分组按已启用渠道建表，不再为分组读取全量能力表。加载渠道或有效平台列表返回错误时保留上一版缓存。平台可用性和密钥模型过滤、零优先级同档及权重保持原规则。

## 2026-12-26 订阅退款原子性与超额结算

**变更前** 退款事务内另开连接返还额度可能与幂等标记分开提交。已交付请求补扣超过剩余额度时整笔补扣失败。

**变更后** 锁定预扣记录与订阅，额度退回和 refunded 标记同事务提交。预留仍严格拒绝超额，先按剩余额度做整数边界检查。BillingSession 和异步任务结算扣至订阅上限，系统日志记录未覆盖差额，不自动从钱包补收。订阅日志按实际差额，令牌和用量仍按完整消费。

## 2026-12-26 校准 DeepSeek 角色与端点及 GPT 和 Gemini 的模型参数

**变更前** DeepSeek 的端点清单缺少 Responses 和 Messages，Chat 直接透传 developer。GPT 新型号未按模型区分采样条件，Gemini 4 和 Helium 缺少思考等级映射。

**变更后** DeepSeek 声明 Chat、Responses 和 Messages，Chat 将 developer 改为 system。GPT-6 Sol、Luna 默认或 none 可采样，6.1 Terra 仅显式 none 可采样，6.1 Sol、6.2 Astra 与 Sol、6.3 Astra 禁用采样，渠道测试与转发统一使用 max_completion_tokens。Gemini 4 的 minimal 映为 low，Neon、Hydrogen 与 Helium 最高为 xhigh，Argon 最高为 high，Helium 保留 minimal。未修改渠道优先级、密钥限制和价格。

## 2026-12-26 隔离透传重试的读取位置并避免提前关闭上传请求体

**变更前** 可重放请求在首次发送时共用存储游标，另一次发送可能从中间开始。收到上游响应头就关闭请求体，可能中断仍在发送的数据。

**变更后** 普通请求、表单、任务与即梦在发送可重放内容时分别打开独立游标，传输层负责发送后关闭，发送前失败释放对应游标。共享存储由调用方管理，保留 HTTP/2 重放能力，未更改重试次数或候选排序。

## 2026-12-26 区分限流期间客户端主动断开与 Redis 故障

**变更前** Redis 限流过程中即使客户端已经断开也会记为 500，干扰服务错误统计。

**变更后** IP 与用户固定窗口仅在操作和请求上下文同时取消时终止并记录 499。超时与 Redis 故障仍记录错误并阻断请求，超限仍为 429。未修改限流阈值或管理员豁免。

## 2026-12-26 补齐协议提示翻译并区分日志的时间和耗时

**变更前** 登录注册页保留英文协议提示，部分合规提示混用外语，俄语和越南语使用日志的时间和耗时同名。

**变更后** 协议提示、链接及连接词均由 i18next 翻译，合规提示指明超级管理员，七种语言的日志时间和耗时各有独立标题。仅调整显示，不改变登录和授权流程。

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

## 2026-12-26 修复豆包视频草稿依赖与单图首帧丢失

**变更前** 豆包视频的 OpenAI 视频入口未声明草稿依赖，单图字段只影响任务类型，提交请求缺少首帧。

**变更后** 内置豆包插件 1.0.3 的 openai_video 在 JSON 与 multipart 两种入口均通过 originTaskIds 声明草稿，复用宿主校验与上游 ID 回填，未解析时拒绝提交。没有显式媒体或草稿时才将 input_reference 或 image 用作 first_frame。两种输入的 duration 均按 seconds 校验后传递。没有改插件协议及用户自定义副本。

## 2026-12-26 允许令牌从指定分组切换回跟随用户分组

**变更前** 令牌可以存储空分组，指定具体分组后，编辑器中没有切换回跟随用户分组的选项。

**变更后** 创建或编辑令牌时，可在主分组列表选择跟随用户，保存空分组并清空自动分组列表和跨组重试。自动分组顺序候选不包含此项。保留服务端按当前用户分组解析和校验权限的逻辑。

## 2026-12-26 资金来源和令牌共同入账

**变更前** 钱包或订阅和令牌分步提交，失败时可能只有一侧变动。批量写入开启时 Redis 余额可能先于数据库变化，文本和音频用量在结算前已累计。

**变更后** `model.QuotaAccount` 为同步请求的预扣、追加、结算和退款提供共同事务。钱包按数据库余额判断首次预扣，令牌在同一事务中检查归属与可用额度。用量统计仍可批量处理，资金与令牌始终立即落库。缓存只在提交后或提交结果未知时失效。已交付的订阅超限仍扣至套餐上限，令牌按实际用量调整。原信任旁路和钱包追加预留欠费规则保持。未进入结算的失败请求同步退款，开始结算后禁止退回预扣，结果未知禁止自动重放。文本、音频和实时语音结算失败时按已确认预扣统计，管理员可查 `other.admin_info.settlement_failure` 中的应扣额、预扣额及 `commit_unknown`。旧版 Midjourney 首次结算的令牌写入失败也回滚钱包。未改变供应商能力或引入数据库迁移。

## 2026-12-26 异步任务差额与退款防重

**变更前** 任务退款和重算先调资金、再调令牌、最后单独写任务额度。旧副本可能重复入账。

**变更后** 普通任务按主键、用户和原额度条件更新，旧版 Midjourney 退款也校验同一组条件。标记、资金和令牌在主库同事务提交。旧副本或任一写入失败不会再次更新用量或生成退款消费记录。已有预扣对应的软删除令牌仍按归属核销，初次预扣仍排除软删除令牌。消费日志与统计独立于主库事务，未引入跨库事务。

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

## 2026-12-26 充值日志与密钥统计

**变更前** 重复补单可能写入多余的充值日志。

**变更后** 仅首次入账成功时记充值日志，包含订单号、到账额度与订单金额。重复回调和重复补单不再生成充值日志。充值不参与密钥采样、路由和上游成本汇总。


## 2026-12-26 支付回调核对与日志范围

**变更前** 易支付、Creem 或 Waffo 的处理日志可能记录签名、原始载荷、客户邮箱或结账链接。Creem 订阅保留完整事件。

**变更后** 在原有匿名回调入口按支付网关验签，再按订单校验付款。上述处理器不再主动打印完整请求参数、签名、付款链接或原始响应体。Creem 即使在测试环境也要求配置回调密钥，新订阅在待付款时记录商品编号，完成后仅保留事件、订单和商品编号、币种与已付金额。既有历史记录不改写。反向代理和访问日志需单独管理。此次未修改模型调用日志、鉴权中间件、渠道优先级或密钥调度。

## 2026-12-26 认证查询日志边界

变更前，Gin 请求路径可能带上邮箱、重置令牌或人机校验参数。变更后，注册、登录、签到、邮件申请及重置页的访问日志仅记录路径，Relay URL 日志额外掩码 `turnstile`。原始请求仍供处理器校验。反向代理的访问日志需要独立配置脱敏。渠道调度、测试和计费不变。

## 2026-12-26 渠道权限、密钥预览与模型更新

**变更前** 旧多密钥预览直接截取前十个字节，短密钥可能完整显示。密钥表与平台站点的预览规则不同。读取、保存渠道和应用模型变更时，管理端还可能拿到与路由无关的配置和上游错误原文。

**变更后** 普通渠道、旧多密钥、平台站点和普通密钥路由展示名称统一使用 `model.MaskChannelKey`。去掉首尾空白后，空值不展示，少于 16 个字符或截取前四字节会破坏 UTF-8 时只显示 `****`，其余只保留前四字节加 `****`。普通密钥无明文时沿用指纹摘要。状态接口仅展示已知禁用原因，健康、恢复阶段、下次测试时间和确认次数保留。用户 API Token 展示不变。

- 渠道列表、搜索、详情与保存响应不返回密钥、原始禁用错误和多密钥禁用时间表。状态摘要只保留时间和适用的 ionet 部署标识。普通管理员通过 `has_param_override` 查看是否配置参数覆盖。敏感配置可见范围见[渠道管理授权](architecture/authentication-and-authorization.md)。
- 检测和应用模型更新时不通过配置 getter 修复原始数据。待增删模型取请求与待处理列表的交集，模型或设置已被其他操作变更时返回失败，由调用方刷新后重试。写入仅改模型和检测时间、待新增、待移除、忽略列表，保留其余配置。审计只记录必要的渠道上下文，ClickHouse 的兼容方式见[数据库与后台任务](architecture/data-cache-and-background-jobs.md)。
- 候选过滤、可用模型限制、权重、失败回退、手动测试与自动恢复保持原样。优先级为 0 的密钥仍跨渠道同档调度。此处的掩码只用于展示，不参与上游调用。

## 2026-12-27 任务媒体使用原渠道

**变更前** 原任务渠道的插件请求在下载环节可能被全局私网过滤拒绝。

**变更后** 读取时继续优先使用任务私有密钥，缺失时使用原渠道密钥。仅[同源插件请求](./architecture/tasks-and-plugins.md#2026-12-27-私有渠道任务媒体下载)可复用渠道私网传输，跨源跳转被拒绝。无凭据回退不继承渠道密钥和私网访问权限。此处不发起新一轮密钥调度，不改优先级、权重、重试或健康统计。

## 2026-12-27 渠道测试与密钥健康诊断

**变更前** 手动测试在上游返回非 200 时可能附上原始响应体，健康样本和流式错误记录可能包含内部连接信息。

**变更后** 手动测试保留可用的业务错误、错误码与耗时信息，不再拼接上游失败正文。渠道模型发现、余额、倍率和 Ollama 进度的相应错误统一处理连接信息。密钥健康失败摘要在保存和读取时都应用网络过滤与既有凭据掩码。管理员可见的错误日志、停用原因和健康样本使用过滤后的提示。错误分类仍使用内部错误，候选过滤、零优先级跨渠道同档、权重、重试、恢复测试策略和统计窗口不变。

## 2026-12-27 无候选时区分模型配置与密钥状态

**变更前** 首次普通选渠未命中时，即使当前分组从未配置该模型也返回 503。自动分组查询故障可能被当作空结果。

**变更后** 普通渠道在 `abilities` 中核对请求模型与路由标准名，包含手动、自动禁用记录。平台站点另核对父渠道模型与有效映射。所有适用分组都未配置才返回 404。已配置但最近健康窗口失效、额度耗尽、渠道禁用或请求约束筛空时仍返回 503。自动分组查询出错后继续尝试下一组，后续成功照常转发，否则返回 503。

配置核对不授予调度资格。零优先级密钥仍跨渠道同档，其他密钥按 `channel_priority * 100 + key_priority` 分档，档内按原权重选择。未选中渠道时不新增密钥健康样本或消费记录。重试次数、恢复测试、管理员可见字段与计费来源保持原样。

## 2026-12-27 Responses 搜索次数与计价

**变更前** 工具费明细未区分 Azure 搜索事务。

**变更后** 原生 Responses 的工具费明细 tool_surcharges 按结算次数记录，Azure 有效上报使用 bing_web_search。越界记录在 admin_info.quota_saturation，普通用户看不到审计字段。密钥筛选与调度权重不变。

## 2026-12-27 按成品图数量结算

**变更前** 图片日志仅写请求张数。

**变更后** 图片生成日志优先记录用于计费的实际有效数量。含 image_count 的表达式另在公开用量明细写入 estimated_image_count 和 image_count，分别为预留张数和结算张数。调度优先级与密钥权重不变。

## 2026-12-27 内联媒体与错误归因

**变更前** 内联媒体仅支持带填充的标准 Base64，缓存只比对前缀与长度，错误可能被当作渠道失败。

**变更后** 统一处理 RFC 4648 标准和网址安全字母表、带或不带填充、换行及 data 前缀，缓存按完整载荷与类型区分。解码和图片头校验发现的输入错误返回 400，跳过重试、渠道错误处理和失败采样。下载和存储故障保留原分类。候选密钥、优先级和权重不变。

## 2026-12-27 自定义工具往返与 Claude 输入约束

**变更前** 没有工具顶层组合展开提示。

**变更后** 沿用转换诊断，按 tools[i].input_schema 报告 claude_top_level_schema_union_flattened，不记录原始参数。候选、优先级、重试及权重不变。

## 2026-12-27 流式工具结束与 Responses 缓冲输出恢复

**变更前** 跨渠道重试可能继承 Messages 内容块状态，未明确结束时也可能返回成功。

**变更后** 每次初始化渠道清空 Messages 转换状态。已交付输出后的异常沿用原中断结算，不跨渠道重复发送。Responses 明确失败或取消返回错误且不重试。无新增诊断原文，候选、优先级和权重不变。

## 2026-12-27 插件批量查询、错误字段和 Sobek 资源限制

**变更前** 上游错误没有单独的结构字段，提交响应没有大小上限。

**变更后** 仅显式选择的提交路由把当前尝试的受限状态、重试提示和公开错误码交给 native.error，不转发原响应或凭据。提交成功但超限时禁止重投。密钥优先级、权重和候选不变。

## 2026-12-27 跨协议提示缓存边界与端点限制

**变更前** 仅按模型名称判断缓存能力可能误发供应商扩展。

**变更后** 每次渠道初始化重建转换选项，依据渠道类型、实际地址与映射后的模型处理标记。超过四个位置产生 cache_breakpoint_limit，工具图片重排丢失边界产生 cache_breakpoint_reordered。默认记录转换诊断，严格模式拒绝。候选过滤、优先级、权重、重试策略和管理端权限不变。

## 2026-12-27 缓存价格分类、编辑确认与用量日志

**变更前** 动态价格日志的缓存项无法直接区分写入时长，零价与未设置显示相同。

**变更后** 用量日志已有 Claude 标记时优先采用，其他情况依次参考现有上游模型名、请求模型名及表达式中的分时变量。动态价格列表与详情只在有缓存用量时显示缓存单价，明细按档区分零和未配置。未增加上游模型名的返回范围、日志字段或权限，密钥筛选、优先级、权重、回退和成本汇总不变。

## 2026-12-27 无输出失败的日志与健康样本

**变更前** 部分未完成的生成按成功采样，日志无法分辨是否按渠道策略减免，未交付的失败也可能丢失上游输入用量。

**变更后** 第八阶段只在当前尝试判定生成结果。模型限制、候选过滤、密钥优先级为 0 时跨渠道同档、其他优先级与原权重公式、失败回退顺序、手动测试及自动恢复规则均不变。重试清空前次用量和工具执行记录。部分交付不切换渠道，已结算的失败不再记成功或重复记错误成本，客户端断开或写入失败仍排除在健康失败样本外。

- 未完成且无输出的成功返回路径改为记录密钥与模型失败样本。有效输出、输出令牌或明细、已执行计费工具、正常空回复和安全拦截均不触发渠道减免。
- 用量日志沿用消费和错误类型筛选，桌面、移动端及详情用 `other.empty_failure` 标记「无输出失败」，实际减免后另写 `other.empty_failure_waived`。管理员另见 `other.admin_info.quota_before_waiver`。成本优先用上游真实记录，缺失时按减免前额度和密钥倍率快照估算。
- 已结算的失败遵循消费日志总开关。未结算的无输出失败即使关闭普通错误日志也保留错误记录。账务失败保留预扣和对账字段，不显示已免扣费。配置与计费边界见[第八阶段](new-api-updates-2026-11-08.md#第八阶段失败请求收费策略)。

## 2026-12-27 路由字段读取与图片本地校验

**变更前** 模型分发和亲和路径会回读整份磁盘缓存。图片参数覆盖后没有统一比较出站张数，调试日志可能包含转换后的图片请求正文。

**变更后** 分发完整校验 JSON，跨块识别顶层重复 `model`，含转义和大小写变体。原小写 `model`、`group` 与亲和配置中的 `gjson` 路径继续生效，简单路径可分段读取。图片 JSON 数量冲突时返回本地 400，跳过重试，不记密钥健康失败、不触发自动禁用。删除图片转发处的请求正文调试输出，管理员日志字段和脱敏范围不变。

本次不改候选过滤、模型限制、密钥优先级为 0 时跨渠道同档、其他优先级、权重、失败回退顺序、手动测试和自动恢复策略。详见[第九阶段](new-api-updates-2026-11-08.md#第九阶段请求体存储与运行库)。

## 2026-12-27 渠道与密钥配置跨节点刷新

**变更前** 渠道、密钥状态或模型列表更新后，其他实例可能仍按上一次缓存选取候选，运维人员无法核对各节点所见版本。

**变更后** 渠道维护、密钥状态与恢复、上游模型更新和平台站点同步等写入通过 `sync_channels` 通知。各节点约每 3 秒检查主库版本，更新渠道、别名与端点等本地缓存。加载失败下一轮重试。超级管理员在实例同步状态中看到来源节点、版本、时间和失败标记，同步任务不记录密钥、请求正文或原异常。

候选过滤和可用模型限制不变。密钥优先级为 0 时跨渠道同档，其他密钥继续按 `channel_priority * 100 + key_priority` 分档。档内权重、失败回退顺序、手动测试与自动恢复的入口和判定、健康样本及上游成本汇总口径保持不变。同步确认本身不发起上游调用。

## 2026-12-27 提供商插件和请求处理插件

**变更前** 插件渠道仅接收任务请求，管理端读取插件静态模型，不支持普通渠道连通性测试。

**变更后** 类型 61 在普通转发中按已注册提供商、渠道开关、入口路径与模型规则过滤。固定渠道和亲和候选同样受限。选择后再次校验，未命中时不向该渠道发送，不回退默认 OpenAI。任务仍要求固定插件身份。现有分组、密钥模型限制、健康、优先级和权重计算不变，优先级为零的密钥仍跨渠道同档调度。

- 新建预览用 `POST /api/channel/fetch_models`，类型 61 提交 `type`、`task_plugin_key`、`plugin_routes`、`plugin_config`、`base_url` 和 `key`。需要渠道敏感写入及插件绑定权限，只使用本次明确提供的地址与首行密钥，不接受已有渠道 ID。已保存渠道使用 `GET /api/channel/fetch_models/:id`。启用显式 `/v1/models` 时通过宿主静态鉴权请求上游，失败直接报告，未启用时取静态模型，二者均无则报错。余额查询 `GET /api/channel/update_balance/:id` 需显式余额路由。
- `GET /api/channel/test/:id` 继续接收 `model`、`endpoint_type`、`stream` 和密钥选择参数 `key_id` 或 `upstream_key_id`。未指明端点且默认路径不匹配时尝试已启用端点。手动与恢复测试共用渠道准备逻辑。非透传提供商执行 `prepareRequest`，不加载普通请求实例。已存渠道的获取、余额和测试沿用渠道操作权限。
- 认证由宿主使用选中密钥处理。脚本仅能增删校验过的插件业务头，渠道头覆盖最后应用。普通请求被本地插件拒绝或执行失败时不记上游失败，不切换密钥，不收违规费。插件异常警告记录插件键、版本、阶段和可选标志，不附脚本异常原文、正文或凭据。管理员可在插件管理核对运行版本及实例范围，使用日志沿用原渠道与密钥字段。

## 2026-12-27 插件市场与版本管理

**变更前** 已绑定的插件通过手动激活切换版本，渠道页面的插件选项可能保留旧缓存。

**变更后** [市场升级或版本切换](./architecture/tasks-and-plugins.md#2026-12-27-插件市场与版本管理)后刷新管理页的插件相关查询。后续请求使用对应节点已加载的插件，仍按渠道和请求实例配置执行。市场索引声明的模型、推荐及安装量不参与密钥候选过滤、模型获取或调度。密钥优先级为零时跨渠道同档，其他优先级、权重、失败回退、测试入口及日志字段均不变。

## 2026-12-27 插件响应与流式转换

**变更前** 类型 61 的模型列表须由上游直接返回 OpenAI 格式，新建预览遗漏渠道插件配置。普通提供商响应不能使用脚本转换。

**变更后** 新建预览 `POST /api/channel/fetch_models` 可提交对象 `plugin_config`，与保存共用插件键、路由覆盖及配置。切换到其他类型时不携带这些字段。已保存渠道使用 `GET /api/channel/fetch_models/:id` 和已存配置。预览仍要求本次提供地址、首行密钥及原权限。脚本不获取宿主握有的密钥。

- 启用 `/v1/models` 后，宿主使用选定版本的路径和静态认证请求上游。若路由声明 `plugin`，先调用同一版本的 `convertResponse`，再解析 `data[].id`、去空并去重。上游失败、转换错误或无有效 ID 直接报告失败，不用静态列表掩盖。没有启用列表路由时仍可读 `meta.models`。
- 手动和自动恢复测试经同一适配器执行已启用的响应转换，不加载普通请求处理实例。测试失败依原测试策略记录。普通 Relay 遇本地 `response_plugin_failed` 不换渠、不记上游密钥失败，已交付部分见[结算规则](./architecture/billing-and-quota.md#2026-12-27-插件响应与流式转换)。脚本显式报告的上游失败仍按上游规则处理。
- 响应转换失败警告含插件标识、版本和函数名，不附脚本异常原文。使用日志沿用原渠道与密钥字段。选渠过滤、健康窗口、密钥模型限制、优先级及权重不变。优先级为零的密钥继续跨渠道同档调度。

## 2026-12-27 长请求的上游成本关联

**变更前** 重试选渠后，上次响应的优先 ID 可能挡住本次的标准响应头。长流按起始时间查账时易落入本地估算。

**变更后** `PreparePlatformSiteRelayRequest` 清除前次响应 ID、来源标记和已携带成本，保留本站请求 ID。每次结算以当前平台和实际映射模型查账。精确 ID 没有命中时在 2.5 秒内最多补查三次，未即时命中继续由后台成本窗口重试，仍无法安全确认则保留估算。仅缺少 ID 时按结算前后 3 秒唯一匹配。管理员在橙色金额上可查看原因，绿色为上游实值。密钥倍率快照、优先级为零时跨渠道同档、其他优先级、权重、健康样本和重试顺序均不变。详见[平台成本](upstream-channel-platform-sites.md#2026-12-27-长请求的上游成本关联)和[延迟对账](upstream-channel-platform-sites.md#2026-12-27-上游成本延迟对账与会话节流)。

## 2026-12-27 上游成本延迟对账

**变更前** `lookupPlatformSiteUsageCost` 精确关联失败只等待 250 毫秒再查询一次，异步用量日志写入较慢时，管理员看到倍率估算。NewAPI 密码会话缓存 10 分钟时也可能遭遇上游会话签发限流。

**变更后** 有精确 ID 时按最多 3 个等待间隔补查，总计不超过 2.5 秒；NewAPI/Sub2API 的成本会话默认缓存 15 分钟，尊重已知 Token 过期时间，NewAPI `AUTH_SESSION_ISSUANCE_LIMIT` 冷却 30 分钟。后台 SystemTask 每五分钟重新匹配近期消费日志，最多重试三轮，并只让可靠上游 ID 或现有无 ID 唯一匹配覆盖估算。失败原因仍写管理员日志 `other.admin_info.upstream_cost_fallback_reason/status/code`，成功来源仍为 `upstream_cost_source=upstream`。没有改变候选过滤、密钥可用模型、优先级、权重或失败回退。

## 2026-12-27 使用日志上游成本权限

**变更前** 管理员在全部日志可读成本，root 在个人日志无法查看。

**变更后** 仅 root 能在「用量」后查看当前筛选范围的成本，两种视图均显示。个人列表只按本人请求与渠道补充金额及来源，完整估算原因仅在全部视图可见。管理员、普通用户及令牌接口不返回成本。不改变密钥候选、优先级、权重或失败回退。

## 2026-12-27 上游实付成本的渠道换算

**变更前** 上游实扣未使用渠道充值换算倍率。

**变更后** 即时查账、平台确认的携带成本和后台补账只乘一次渠道转换倍率。上游实扣已含分组定价，密钥综合倍率仍仅用于估算。结算时保存 `other.root_info.platform_site_conversion_ratio`，显式 0 代表免费。仅 root 的全部日志可见快照。无历史快照的待核对请求按补账时的渠道倍率处理，已确认的金额保持原值。渠道与密钥候选、优先级、权重、模型限制和失败回退均不变。
