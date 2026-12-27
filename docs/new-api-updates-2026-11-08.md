# New API 在 2026 年 11 月 8 日之后的变更与 NexusTok 适配清单

上游快照核查日期为 2026-12-26，本站适配结果更新至 2026-12-27。上游为 [QuantumNous/new-api](https://github.com/QuantumNous/new-api)，本地比对起点为 NexusTok [6bc290fe](https://github.com/c1cadaBob/NexusTok/commit/6bc290fe49ca436b0aada7906db1ce0729d64a52)。本页区分上游已做的改动和本站实际纳入的修复。

## 适配结论

截至 2026-12-27，在 NexusTok 分支 `c1cadaBob/pearlside` 上，**前十三阶段直接对应上游条目的 73 个代码提交涉及 116 条记录**，另有两次专项回归测试环境修正。其中 76 条已修复、37 条按本站接口适配、3 条仅修复部分内容。其余 47 条包括已具备、可选功能、不适用、维护及已撤回记录。数字按上游提交去重，同一问题可能涉及多次提交。

| 处理结果 | 数量 | 如何阅读 |
| --- | ---: | --- |
| 已修复 | 76 | 本站对应路径已修改并验证，详情见下方本地提交 |
| 已适配 | 37 | 按本站的接口、资金、插件及协议约束落地，涉及第 4、7、11、14、15、18、19、25、40、43、47、56、64、73、79、80、96、98、102、106、108、116、119、120、127、129、130、135、142、143、145、148、150、154、157、161、162 项 |
| 部分修复 | 3 | 第 8、97、105 项只覆盖表中注明的部分 |
| 已具备 | 2 | 第 23、74 项已由原有组件处理，无需重复修改 |
| 后续优先 | 0 | 此前列出的第 62 项已完成，见第六阶段记录 |
| 专项迁移 | 0 | 原 27 条专项都已核对，其中 26 条落地，1 条缺少对应接口 |
| 可选功能 | 11 | 需要增加部署选项、模型、渠道或改变产品策略，未开启 |
| 不适用 | 9 | 缺少前置模块、配置或界面，直接套用补丁没有对应入口 |
| 维护 | 23 | 上游自有文档、工作流、版本号或依赖组合，未同步 |
| 已撤回 | 2 | 第 60、61 项相互抵消 |

[查看第十三阶段结果](#第十三阶段插件响应与流式转换) · [查看第十二阶段结果](#第十二阶段插件市场升级和版本管理) · [查看第十一阶段结果](#第十一阶段提供商插件和请求处理插件) · [查看第十阶段结果](#第十阶段跨节点配置刷新和历史任务清理) · [查看第九阶段结果](#第九阶段请求体存储与运行库) · [查看第八阶段结果](#第八阶段失败请求收费策略) · [查看专项迁移结果](#2026-12-27-专项迁移顺序) · [查看第六阶段结果](#第六阶段模型路由状态码) · [查看第五阶段结果](#第五阶段任务媒体下载和错误诊断信息安全) · [查看第四阶段结果](#第四阶段账号安全和渠道管理权限) · [查看第三阶段结果](#第三阶段支付一致性和订单履约) · [查看第二阶段结果](#第二阶段资金一致性和流式请求异常) · [查看本站提交](#本站代码提交对照) · [查看尚未覆盖的范围](#尚未覆盖的范围) · [按版本查看全部记录](#逐项清单) · [查看测试和复现命令](#验证记录)

## 范围与复核方法

- 本机参考快照 `/opt/project/new-api-main` 与 [v1.0.0-rc.49](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.49) （`48a6c87f`）的 Git 树逐路径比对，2,677 个 blob 内容全部吻合。以该提交为开区间起点，保留 11 月 8 日发版后的同日提交。NexusTok 为独立初始化仓库，无法把日期当作两库共同祖先。
- 截止上游 `main` 于 2026-12-26 09:53:06 UTC 的 [6a39352e](https://github.com/QuantumNous/new-api/commit/6a39352e3877376fc2b833503d34a0217c18b3e4)。[完整对比](https://github.com/QuantumNous/new-api/compare/48a6c87f9e7757fdc58e5be9bcb4f8281ad0dfd0...6a39352e3877376fc2b833503d34a0217c18b3e4) 共 163 次提交，按标题前缀分为 99 次修复、30 次功能、4 次性能优化、2 次重构和 28 次其他变更。提交数包含合入、撤回、测试及维护，不能直接当作缺陷数。
- 复核时可在上游仓库运行 `TZ=UTC git log --reverse --date=iso-strict-local --format='%H %cd %s' 48a6c87f..6a39352e`。GitHub 比对接口与本地 `git rev-list --count` 的结果均为 163。上游起止版本之间共改动 860 个文件，增加 115,456 行，删除 14,918 行。逐项清单使用 GitHub 提交时间的 UTC 日期，按提交顺序排列。每行均链接到完整提交，发布边界按标签指向的提交划分。

## 版本摘要

| 发布或截点 | UTC 日期 | 数量 | 主要影响 |
| --- | --- | ---: | --- |
| [v1.0.0-rc.50](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.50) | 2026-11-12 | 9 | 插件体系、跨节点刷新、余额更新、图片计费、透传重试和渠道表单 |
| [v1.0.0-rc.51](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.51) | 2026-11-13 | 6 | 无 AVX 处理器兼容、密码提示、路由工具及插件抽屉 |
| [v1.0.0-rc.52](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.52) | 2026-11-27 | 50 | 渠道错误归因、分组展示、任务轮询、模型排序与协议转换 |
| [v1.0.0-rc.53](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.53) | 2026-12-17 | 43 | 流式输出与计费、用户统计、方舟模型获取、任务索引和插件路由 |
| main 未发版 | 2026-12-26 | 55 | 订阅退款、钱包与令牌、支付、图片与音频计价、停机写回、流式终帧和缓存控制 |

## 变更前的本站差异与处理原则

| 优先核对范围 | 本地入口与差异 | 处理原则 |
| --- | --- | --- |
| 账号和渠道权限 | 本站已有 AuthFlow、会话版本、Casbin、平台站点和独立审计库。上游没有本站相同的多种密钥存储结构 | 复用现有校验、权限与日志入口，按实际模型裁剪响应，复核会话撤销、重放与配置保留 |
| 日志与模型可见范围 | `controller/log.go` 的本人统计仍使用用户名，管理员另外有跨库上游成本汇总。模型广场按行判断分组 | 个人查询固定使用登录用户 ID，保留管理员过滤。对可见模型逐个裁剪分组，避免改写共享缓存 |
| 任务、渠道与调度 | `model/task.go` 按进度排除满进度任务。`model/channel.go` 批量标签更新在事务外回读。`model/channel_cache.go` 对分组空白处理不一致 | 以终态判断轮询，保留现有 CAS、租约和平台子密钥条件。保留零优先级跨渠道同档和原权重 |
| 额度 | `model/subscription.go` 退款从事务内另开连接。`service/quota.go` 固定单价未传给音频计算 | 优先修复可独立验证的资金一致性和计价缺口。钱包缓存、批量账务和支付回调需核对整条资金链 |
| Relay | 本站沿用独立 `relaykit`、现有 Adaptor 和任务协议 | 从可复现的转换缺口入手。改变失败是否收费、重试或归因需同时验证流交付、健康样本、预扣和日志 |
| 前端 | `web/src/features/` 有本站独立的渠道编辑、模型自动同步、价格保护与成本显示 | 对照实际组件定位交互问题，保留本站入口和多语言设置 |
| 插件与发布 | 本站 `pkg/jsplugin` 采用 Sobek，未使用 moejs 和独立 pluginkit | 第九阶段引入 moego 处理宿主 JSON 和两模块的正则。第十阶段接入配置刷新和系统任务清理。第十一阶段接入提供商和请求处理插件。第十二阶段升级插件市场，支持版本复核、回退和批量更新。第十三阶段接入提供商普通响应与流式事件转换。切换引擎、清除旧敏感词设置、扩展外部插件授权仍需独立设计 |

## 本站代码提交对照

### 第一阶段

先用 [fc77c479](https://github.com/c1cadaBob/NexusTok/commit/fc77c479c88231fca4b267c002d0ea618d5aea57) 建立初始清单，再按下面的顺序修改本站代码。每一行对应一个本地提交。上游序号与逐项清单一致，完整差异可以在提交链接中查看。

| 本站提交 | 上游序号 | 本站实际变更 |
| --- | --- | --- |
| [4de22fd8](https://github.com/c1cadaBob/NexusTok/commit/4de22fd895134ecf943e554570a035109aeda9f3) | 39、50、99 | 按登录账号统计本人使用量并隔离模型广场与管理员看板的分组数据 |
| [2362c004](https://github.com/c1cadaBob/NexusTok/commit/2362c00478500f6c1a6f32afbe16ad1eff773fe3) | 34、68 | 修复满进度异步任务漏轮询并统一未完成状态查询 |
| [766105ec](https://github.com/c1cadaBob/NexusTok/commit/766105ec91362b33eccd86d9768858ff5e991bb1) | 24、117 | 修复批量标签回读和渠道缓存重建时的分组偏差 |
| [89ab72b4](https://github.com/c1cadaBob/NexusTok/commit/89ab72b43224b63c7e8f8220f941a4abe1af3297) | 69、114 | 将订阅退款和幂等标记置于同一事务并修复超额补扣 |
| [984060a3](https://github.com/c1cadaBob/NexusTok/commit/984060a3d0a3798e4cee84e71f474947538a018e) | 116、122 | 修复音频与实时语音的按次单价结算 |
| [a58df038](https://github.com/c1cadaBob/NexusTok/commit/a58df0385e403ad6d99f83a23c448c7b1a4da3e7) | 26、45、71、76 | 修复 Gemini 文本拼接、流结束帧与缓存用量转换 |
| [ff335d8d](https://github.com/c1cadaBob/NexusTok/commit/ff335d8d945a4b1921cb06c26b0b42b9eb90b35f) | 52、54 | 保留 Claude 推理用量并修正流式帧边界 |
| [12477599](https://github.com/c1cadaBob/NexusTok/commit/12477599c71b2a6eb6312310199eaa1c2cef5f45) | 151、155 | 修复 Responses 推理正文重复与结构化输出层级 |
| [901ad051](https://github.com/c1cadaBob/NexusTok/commit/901ad05122565792fd2137b5640079d2ac1b0f2b) | 3、27、28、37、42、78、109 | 校准 DeepSeek 角色与端点及 GPT 和 Gemini 的模型参数 |
| [e37134a8](https://github.com/c1cadaBob/NexusTok/commit/e37134a8178a422115cf2c8f640f334898ff688f) | 81、93 | 同步两项上游压缩库更新并校正依赖清单 |
| [d0925cb4](https://github.com/c1cadaBob/NexusTok/commit/d0925cb4d2010cdcf3267016b47b0bbc024fa011) | 7 | 隔离透传重试的读取位置并避免提前关闭上传请求体 |
| [883b0e4f](https://github.com/c1cadaBob/NexusTok/commit/883b0e4f10a3c35e2041992e8b0d0f66b8307c51) | 72 | 区分限流期间客户端主动断开与 Redis 故障 |
| [906996c0](https://github.com/c1cadaBob/NexusTok/commit/906996c0d0b9d49169b8c85a8a8790cf8c0db04a) | 89、112、133 | 修正 Veo 视频数量参数并统一 Vidu 结果和产物地址 |
| [2afc062b](https://github.com/c1cadaBob/NexusTok/commit/2afc062b96f325689988a4eaa2d1782dd6b2e003) | 1、12、95 | 补齐协议提示翻译并区分日志的时间和耗时 |
| [406f920f](https://github.com/c1cadaBob/NexusTok/commit/406f920fa4f29a4fabf87f215871bf2c33f0bb23) | 6、96、97、131 | 修正风险确认框输入、价格同步分页和后台表格显示 |
| [efd8ba98](https://github.com/c1cadaBob/NexusTok/commit/efd8ba98d6846bb4415316aff29d9b455d634e11) | 66 | 恢复火山方舟渠道的上游模型获取及检查选项 |
| [cedc7b78](https://github.com/c1cadaBob/NexusTok/commit/cedc7b781fb0575ca1c4291ff4ec4fdb7c4eb1eb) | 70 | 统一游乐场与中继 API 的渠道匹配路径 |
| [af1eb84a](https://github.com/c1cadaBob/NexusTok/commit/af1eb84aa4633e428d4d67451d351a7268aec4a9) | 21 | 避免本地请求错误触发渠道停用或影响密钥健康状态 |
| [cb4bae09](https://github.com/c1cadaBob/NexusTok/commit/cb4bae091dba2949272d13303b2d3f83a434fd10) | 67 | 按 OpenAI 有效流式输出记录首响时间 |
| [aa3bf6f8](https://github.com/c1cadaBob/NexusTok/commit/aa3bf6f819d355f8d6563a36263a3514963ec596) | 147 | 统一 Chat 转 Claude 流式终帧处理并消除重复起始事件 |
| [aa703d52](https://github.com/c1cadaBob/NexusTok/commit/aa703d524b400356acc56fb7c3e9ae61ce662c0f) | 92、105 | 修复豆包视频草稿依赖与单图首帧丢失 |
| [d4b43923](https://github.com/c1cadaBob/NexusTok/commit/d4b43923be5ef86e6bf173037e79987a82ef1ce7) | 134 | 允许令牌从指定分组切换回跟随用户分组 |
| [b1c5ee99](https://github.com/c1cadaBob/NexusTok/commit/b1c5ee9981fd777ca2e5dd2b930dcb310f4763ce) | 8 | 阻止渠道余额刷新间隔无效时连续轮询 |
| [60598e96](https://github.com/c1cadaBob/NexusTok/commit/60598e96ac6bf0e9df8578bd8a8096fa5f0285e8) | 129 | 校准 Claude Opus 和 Sonnet 5.6 的自适应思考强度 |
| [ad78bea5](https://github.com/c1cadaBob/NexusTok/commit/ad78bea50b531bd1314dfebccbc965ad346adb57) | 35 | 修复任务插件从 JSON 构造表单及上游请求边界 |
| [52e0fdbf](https://github.com/c1cadaBob/NexusTok/commit/52e0fdbf8c1c4564274971461a6cfdd1766bd854) | 137 | 为 Compose 应用容器预留三分钟停机时间 |
| [263ad890](https://github.com/c1cadaBob/NexusTok/commit/263ad890899d76058d67dce3cfb92f73817e3aca) | 44 | 修复价格同步预览的阶梯字段和长度阈值 |

### 第二阶段资金一致性和流式请求异常

2026-12-26 从 [29ced97c](https://github.com/c1cadaBob/NexusTok/commit/29ced97c1d32451865bf7f347ce8917888d611cd) 继续核对。第二阶段共 13 个代码提交，涉及 10 条上游记录。第 116 项与第一阶段重叠，第 145 项当时尚未覆盖的适配器、非流式路径与仅输入失败结算见[第八阶段](#第八阶段失败请求收费策略)。

**变更前** 资金和令牌在部分路径分开入账。实时语音可能重复扣款。上游在 HTTP 200 后通过事件报错时，部分适配器可能返回成功、换渠道或全额退款。

**变更后** 资金与令牌使用同一主库事务，统计、日志与主库资金分开处理。对流中断分别判断是否可以重试和是否已经交付有效内容。下表是本站的处理规则。

| 情况 | 重试与返回 | 资金和记录 |
| --- | --- | --- |
| 首帧前遇到上游错误 | 按原有状态码、渠道约束和亲和规则判断能否重试 | 最终未交付且无上游实际用量或工具执行时退预扣。无输出失败的记录规则见第八阶段 |
| 已发起始或纯用量事件后失败 | 停止切换渠道，可写时发送一次通用错误 | 不算部分交付。未报实际用量且无已执行计费工具时退预扣，其余按第八阶段处理 |
| 已发正文、思考、工具或其他有效输出后失败 | 不切换渠道，不追加成功结束帧 | 优先采用有效用量，缺失时按已写出内容估算。仅记一次中断消费，不另记同一笔错误成本，不计成功样本 |
| 客户端取消或写入失败 | 停止写入，不切换渠道 | 根据有效交付决定退扣或结算，不记密钥和模型性能失败 |
| 实时语音会话断开 | 等待读取协程退出 | 每轮优先采用上游用量，缺失时使用本地估算。按累计费用与预扣金额的差额一次结算，包含已发生的输入和尾段 |
| 结算确认回滚或数据库回执丢失 | 开始结算后禁止退回整笔预扣，提交结果不明禁止自动重放 | 按已确认预扣额记账，按请求编号核对管理员字段及服务端错误日志 |

**运维注意事项**

- 即使启用批量更新，钱包、订阅与令牌也立即写入主库。建议先让旧节点完成在途请求和原队列写回，再统一升级，并关注主库写入负载。没有追溯修改历史账单。
- 普通钱包请求保留信任额度免预扣、追加预留和最终结算允许欠费的原有规则。实时语音按量计费时每轮只补足累计预留的差额，追加时严格检查可用额度，余额不足就停止下一轮，已发生用量仍需结算。按次计费不逐轮扣款。订阅预留严格检查套餐上限，已交付后超出上限的部分不再从钱包补扣，令牌和用量仍按实际消费记录。
- 普通用户可见 `other.stream_status.partial_output`。管理员另可查看 `other.admin_info.stream_interrupted` 及结算失败时的 `settlement_failure`，后者含 `expected_quota`、`pre_consumed_quota`、`commit_unknown`。预扣和退款失败还需核对服务端日志。主库资金、独立日志库和统计之间没有分布式事务。
- 低余额提醒在 Redis 开启时使用 30 天去重标记。Redis 不可用时跳过本次提醒，关闭 Redis 时仅进程内去重。退出阶段默认 HTTP 等待 120 秒，处理器和系统任务另共享 15 秒，用量和看板写回另共享 30 秒。强制终止或持续故障仍可能丢失未写回统计。
- 本次将成功写入并刷新作为 SSE 交付依据，无法证明客户端已读。Gemini 保留有效帧后自然 EOF 的兼容性。第 145 项的后续结算规则见第八阶段。多段思考、历史工具、补帧与跨协议终态见专项迁移记录。支付订单与履约见下方第三阶段记录。

| 本站提交 | 上游序号 | 本站实际变更 |
| --- | --- | --- |
| [25aa499f](https://github.com/c1cadaBob/NexusTok/commit/25aa499ffacd87d348c5b7d71521835dbad51617) | 116、125 | 钱包或订阅与令牌联合预扣、追加、结算和退款，按已确认金额记账 |
| [a94ee8a5](https://github.com/c1cadaBob/NexusTok/commit/a94ee8a529e9ec392afdee77ad0ac1dd72a3f499) | 116 | 异步任务和旧版 Midjourney 的退款、重算校验原额度并在同一事务更新 |
| [b3552d70](https://github.com/c1cadaBob/NexusTok/commit/b3552d708494fc97a841f5f76248f048627a13fb) | 91 | 用已提交余额判断低额度提醒，按用户去重并在到账后恢复 |
| [6315c6d4](https://github.com/c1cadaBob/NexusTok/commit/6315c6d4fc0a4e567ee09bfb441dbc89feb34b69) | 127、143、146 | 逐行隔离失败统计，关停时等待请求和任务并限时写回看板 |
| [030218f4](https://github.com/c1cadaBob/NexusTok/commit/030218f4ed84308859bcbe9269784853bd4630a8) | 73、101、145 | 公共流式写入和重试边界，Claude、Bedrock 部分交付结算 |
| [3cfa1c00](https://github.com/c1cadaBob/NexusTok/commit/3cfa1c00b956bb3f3f7083cf944d20aeaaa68cba) | 145、150 | Chat、Responses、双向转换及缓冲的失败终态和已交付内容 |
| [5e6afc20](https://github.com/c1cadaBob/NexusTok/commit/5e6afc20836207258c680a2bbe6d326361d3532f) | 116、145 | 实时语音按连接累计预留、一次结算，等待双端读取退出 |
| [6fe4f925](https://github.com/c1cadaBob/NexusTok/commit/6fe4f92533c15b2502721a005d6ae3faf9a63733) | 145、150 | Gemini 原生、Chat、Responses 识别错误和空流，停止补发成功尾帧 |
| [0b720c27](https://github.com/c1cadaBob/NexusTok/commit/0b720c274e0518bf22e176572023f885e817aed4) | 101、145、150 | 对齐正常和中断时的计费选择，核对实际用量来源、日志和密钥健康 |
| [ca3a4874](https://github.com/c1cadaBob/NexusTok/commit/ca3a48746ecf902af397f996b90636808bbe960d) | 91、125 | 已到账余额回填去重，令牌预扣以数据库额度为准 |
| [86fa26e7](https://github.com/c1cadaBob/NexusTok/commit/86fa26e79c5a27a0ef964c452d544ee109e7fc29) | 91 | 统一签到奖励与余额入账，验证超限回滚和重复签到 |
| [1435bb06](https://github.com/c1cadaBob/NexusTok/commit/1435bb064caeb7c8d40628cfa4476a123ed2b636) | 91 | 补齐邀请奖励转入后的缓存刷新、提醒恢复和余额上限校验 |
| [59ceacf0](https://github.com/c1cadaBob/NexusTok/commit/59ceacf02e2a8ed5c587f5f0a91dda040595af08) | 101、145 | 在请求返回前采集性能样本，排除客户端取消和写入失败 |

### 第三阶段支付一致性和订单履约

2026-12-26 从 [7c031128](https://github.com/c1cadaBob/NexusTok/commit/7c031128b8212ca15fe0896fffc57ae3729ec4e7) 继续核对。9 个代码提交覆盖 7 条上游记录，其中最后一笔提交处理核查第 128 项时在本站复现的跨订单限购问题。

**变更前** 询价、创建支付链接和补单各自换算金额。小数购买量可能被截断，Creem 的额度可能被再次换算。Stripe 和 Pancake 查单或履约失败可能被当成成功。不同订单同时付款时，限购次数也可能读到旧值。

**变更后** 充值以创建订单时保存的整数额度为准，回调与管理员补单使用相同的主库事务。订单状态与钱包一起提交。首次成功提交后才刷新缓存、记录充值日志。订阅开通、关联流水和订阅订单在同一事务里更新，关联流水不增加钱包余额。主库和独立日志库之间没有分布式事务。

| 本站提交 | 上游序号 | 本站实际变更 |
| --- | --- | --- |
| [1b1c8356](https://github.com/c1cadaBob/NexusTok/commit/1b1c835611aae7d5141e33896913f8e4250833e1) | 123、128、135 | 五个网关和人工补单共用订单锁、待支付条件、钱包上限检查及额度快照 |
| [14f1a629](https://github.com/c1cadaBob/NexusTok/commit/14f1a62974aef08db713eca06a5eb8081e6dc9cf) | 135、142 | 易支付、Waffo、Pancake 共用询价和下单计算，按各自币种精度处理 |
| [fbee4daa](https://github.com/c1cadaBob/NexusTok/commit/fbee4daa86ee71cc6d454b74d223b051107276e2) | 80、128、136 | Stripe 充值和订阅绑定结账会话，按付款状态处理重投，充值复核币种和折扣小计 |
| [101ecb2e](https://github.com/c1cadaBob/NexusTok/commit/101ecb2e2b84a4e64dff62790157bd63aad6894b) | 138 | Pancake 区分临时故障和永久不匹配，核对买家、币种和付款小计 |
| [438c064f](https://github.com/c1cadaBob/NexusTok/commit/438c064fb3687c36c46b29374c4830b213d8866b) | 123、128、142 | 易支付核对金额，Creem 核对商品，Waffo 保留授权中和支付中状态，缩减回调日志 |
| [cc692a9b](https://github.com/c1cadaBob/NexusTok/commit/cc692a9bcf16ba8506bb7be4133ab47b1a638ad3) | 142 | 钱包接口按网关配置筛选入口，金额响应保留原字段并增加预计到账额度和已知币种 |
| [e7bdbb4c](https://github.com/c1cadaBob/NexusTok/commit/e7bdbb4ce6321eec403351b140aa5b244ff2a320) | 135、142 | 复用钱包充值卡、确认框和支付逻辑，分方式判断下限，切换后丢弃迟到的报价和错误 |
| [16d47a52](https://github.com/c1cadaBob/NexusTok/commit/16d47a5206d8046cd46d611b1d47432f80760516) | 80、123、135、136 | 充值记录分别展示购买量和结账金额，区分失败状态，补单前可核对完整单号 |
| [100d29cc](https://github.com/c1cadaBob/NexusTok/commit/100d29cc903bfd5e22eaec7af8781fe6827949f6) | 128 | 在线付款与余额购买先锁用户再读取套餐，防止两笔不同订单突破同一套餐的限购次数 |

**升级和对账**

1. 升级前按支付网关筛选 Stripe 的旧 `ref_`、`sub_ref_` 在途订单。旧订单缺少服务端会话绑定，新回调不会按 `client_reference_id` 自动匹配。确认实际付款且尚未履约后，旧充值可由管理员补单，旧订阅需单独核对开通。Creem 也使用类似前缀，不能只看单号。
2. 主库先通过原有迁移入口给 `top_ups` 增加五个可空字段。旧记录不回填。统一升级处理订单的节点，避免旧节点忽略新快照。询价之后配置仍可变，下单时重新计算，创建后的充值按订单履约。
3. 核对支付回调配置。Stripe、Creem 和 Pancake 的订阅入口依赖已有回调开关及对应的充值配置。Stripe 直接按原价购买整数单位可沿用原 Price，调整价格时需要 Prices 读取权限。Stripe 分组倍率同时影响收费和到账，预设折扣仅影响收费。记录的结账小计已含本站折扣，未扣除用户在 Stripe 输入的优惠码，也不含另计税费。实际收款以支付方账单为准。
4. 付款重试依靠支付方再次投递，没有增加主动查单、历史补发或自动退款。若不同订单均已收款且超出限购，后到订单保持待处理，需人工核对。网关响应与旧单规则见[计费与额度](architecture/billing-and-quota.md)，回调验签和日志范围见[认证与授权](architecture/authentication-and-authorization.md)，数据库变化见[缓存与后台任务](architecture/data-cache-and-background-jobs.md)。

### 第四阶段账号安全和渠道管理权限

2026-12-26，从 [23390fdf](https://github.com/c1cadaBob/NexusTok/commit/23390fdfa75d9b3250c3e789c197b72bcec9863a) 继续核对。以下 5 个代码提交包含 1 个测试修正，共覆盖 6 条上游记录。

**变更前** API 令牌所属账号被删除时可能返回服务器错误。验证器动态码能在相邻时间段或不同入口重复使用。注册和找回凭据保存在发信节点内存，公开发信响应可能反映地址是否存在。渠道读写接口对敏感配置的可见范围不一致，短密钥可能完整显示。

**变更后** 账号状态与存储故障分别处理。验证器动态码按当前时间段原子消费。注册和找回凭据按用途绑定主库记录，邮件受理结果与投递结果分开。渠道路由编辑与敏感配置按服务端权限分开，查看密钥继续走独立安全验证。

| 本站提交 | 上游序号 | 本站实际变更 |
| --- | --- | --- |
| [1c4b03ca](https://github.com/c1cadaBob/NexusTok/commit/1c4b03caecdd75169d04dadbabff67060a5e9f0e) | 31 | 普通与只读 API 令牌所属用户已删除时返回 401，禁用账号返回 403，存储故障返回 500 |
| [6b02a985](https://github.com/c1cadaBob/NexusTok/commit/6b02a98588259745a2ffa3889a31470b20ad5869) | 118 | 验证器启用、登录与敏感操作共用时间段记录。重复使用不累计错误次数，使用备用码不重开当前时间段 |
| [a4228d1e](https://github.com/c1cadaBob/NexusTok/commit/a4228d1e8258ab8384778b7cb527b4806730e80b) | 11、51、102 | 四个密码设置入口增加本地强度及确认提示。公开邮件按配置受理、限流、后台投递，密码重置核对邮箱、用户与鉴权版本，提交后撤销会话。收窄访问日志中的查询参数 |
| [f6d4e7fc](https://github.com/c1cadaBob/NexusTok/commit/f6d4e7fc6e01c586dd7e0c768227e9aacbaae93e) | 102 | 登录连续提交测试直接使用现有人机校验逻辑，去掉旧模拟接口 |
| [4e38c8bf](https://github.com/c1cadaBob/NexusTok/commit/4e38c8bfe3ba52fe4bbd8c7dfae3a4aba8736a19) | 120 | 统一渠道列表、搜索、详情、保存、模型应用的权限判断与密钥预览。模型状态更新保留未知配置并检查并发冲突。补齐插件渠道编辑授权与 ClickHouse 操作审计兼容性 |

**升级和使用**

1. 先让主节点迁移 `two_fas.last_used_step`，旧记录初始值为 0。统一升级所有认证节点，保持服务器和验证器时间同步。刚启用两步验证或刚用过动态码时，下一次操作请等待验证器刷新到下一个 30 秒时间段。
2. 各节点共用主库和相同的 `SESSION_SECRET`。升级前内存中的注册验证码和重置链接需要重新申请。新申请按用途分别生效，只有最近签发且 SMTP 已接受的凭据可用，有效期 10 分钟。注册短码累计输错 5 次失效。发信任务不持久化，进程意外退出后可能需要重发。重置成功仍按现有协议返回一个新随机密码，不会关闭两步验证。见[账号与会话](authentication.md)及[发信限流](rate-limiting.md)。
3. 注册、个人改密、管理员设置密码和系统初始化提供七种语言的密码提示。建议至少 15 个字符。服务端仍按 8 至 128 个 Unicode 码点校验新密码，默认写入 Argon2id，兼容历史 bcrypt。显式使用旧 bcrypt 写入模式时仍有 72 字节限制。
4. 普通管理员仍可按授权维护路由。自定义管理客户端应省略不可见的配置字段，避免把精简视图作为完整设置回传。编辑任务插件渠道还需要绑定权限。渠道地址只向普通视图展示 HTTP(S) 来源，短密钥完全隐藏，长密钥最多保留前四字节。详见[渠道权限](architecture/authentication-and-authorization.md)与[密钥调度](key-routing-strategy.md)。
5. 采用 ClickHouse 24.8 日志库时需要启用实验性 JSON。直接查询 `audit_logs.other` 的报表工具需兼容该版本的 `nexustok_audit_v1` 文本字段。本站审计接口同时识别这种记录和原生 JSON，未迁移历史日志。见[数据存储](architecture/data-cache-and-background-jobs.md)。

### 第五阶段任务媒体下载和错误诊断信息安全

2026-12-27，从 [b4af77fe](https://github.com/c1cadaBob/NexusTok/commit/b4af77fe9165252c9c854a93e366d69a6dd5c1ca) 继续核对原清单。两个代码提交覆盖第 36、79、100 项。

**变更前** 私有渠道的插件可以提交、查询任务，下载同一渠道的产物时却可能被公共抓取策略拦截。中继、流式失败事件、任务和使用日志的错误过滤范围不一致，可能返回内部地址、驱动信息或带凭据的连接参数。

**变更后** 只有经过插件校验且与原渠道同源的非 `credentialless` 请求才复用渠道传输。错误在公开输出、写入及历史读取时处理，保留原有内部判断、业务媒体字段和日志权限。

| 本站提交 | 上游序号 | 本站实际变更 |
| --- | --- | --- |
| [fa5cbe97](https://github.com/c1cadaBob/NexusTok/commit/fa5cbe9709b12514ad8de894167a61652f465165) | 36 | 视频和产物入口按协议、主机和有效端口比对原渠道，逐跳检查重定向。复用原有代理和 TLS 校验。旧链接、无凭据请求与额外允许的主机仍受公共抓取限制 |
| [86fb8e9c](https://github.com/c1cadaBob/NexusTok/commit/86fb8e9c1194f50b29d8dfba875e7ce162b68daa) | 79、100 | 统一中继、渠道测试、任务、使用日志、健康样本和后台任务的错误处理。保护两类 Responses 失败事件、数据库查询错误及 HTTP 异常响应。本站没有使用日志明细 CSV 接口，按实际查询入口适配 |

**升级和使用**

- 无需修改全局私网抓取设置或数据库结构。只有带任务插件执行快照并满足[同源下载条件](architecture/tasks-and-plugins.md#2026-12-27-私有渠道任务媒体下载)的请求走渠道传输。证书仍需有效。旧成功任务中的合法媒体地址保留兼容读取，失败原因不会用作下载地址。
- 识别出的网络异常显示为 `Network connection failed or server not responding`。排查时可结合请求 ID、HTTP 状态码、业务错误码、渠道编号和流结束原因。查看权限与[密钥健康策略](key-routing-strategy.md)保持原样。历史记录在相关接口读取时过滤，未批量重写数据库或已有进程日志。详见[诊断范围](architecture/data-cache-and-background-jobs.md#2026-12-27-使用日志数据库和后台任务的错误信息)和[第五阶段验证记录](#第五阶段验证记录)。

### 第六阶段模型路由状态码

2026-12-27，从 [5a8f2b79](https://github.com/c1cadaBob/NexusTok/commit/5a8f2b790f47a0000c0817d602130e7d0927d82b) 继续核对。一个代码提交处理上游第 62 项。

**变更前** 首次选渠没有可用候选时统一返回 HTTP 503。平台站点不写入普通能力表，不能只查询 <code>abilities</code>。自动分组中的查询错误也可能被误判为空候选。

**变更后** 首次普通选渠无候选且未报告查询错误时，按实际适用分组核对本地模型配置。普通渠道核对能力记录，包含禁用记录。平台站点核对父渠道模型与有效映射链。所有请求可用分组都未配置模型才返回 404。模型已配置但渠道禁用、密钥不可用、额度耗尽、快照缺失或请求约束筛空时返回 503。选渠和配置核对自身发生错误时也返回 503。自动分组继续尝试其他分组，其他分组成功时照常转发。

| 本站提交 | 上游序号 | 本站实际变更 |
| --- | --- | --- |
| [6efefe5c](https://github.com/c1cadaBob/NexusTok/commit/6efefe5c92530a59a15a13a4e82128900583a0d0) | 62 | 区分模型未配置与模型已配置但暂不可用。保留 <code>error.code=model_not_found</code> 和请求 ID，客户端按 HTTP 404 或 503 识别。插件提交的模型未配置错误为 <code>404 / model_not_found</code>，模型已配置但不可用为 <code>503 / server_error</code>，任务查询的 <code>404 / task_not_found</code> 不变 |

**使用与影响**

- 收到 404 时检查模型名称、当前请求可用分组和平台站点映射，避免把该请求当作短暂故障原样重试。收到 503 时按服务暂不可用处理，可保留请求 ID 并按客户端策略退避重试。
- HTTP 响应结构、业务错误码、令牌权限校验、固定渠道流程和上游真实返回状态不变。无需修改密钥优先级或调度公式。重试阶段不增加模型配置查询。
- 具体查询入口、适用分组、失败回退及插件边界见[首次选渠模型状态码说明](architecture/relay-routing-and-conversion.md#2026-12-27-首次选渠的模型状态码)和[第六阶段验证记录](#第六阶段验证记录)。

### 对现有使用方式的影响

- **密钥优先级为 0 时仍跨渠道同档调度**。其他密钥的排序和权重、平台映射及可用模型限制保持原样。普通中继的本地转换错误和下游断开不计入密钥失败窗口。已识别的上游中断计入失败，已写出响应时停止重试。手动测试和自动恢复策略保持原样。详见[密钥调度策略](key-routing-strategy.md)。
- **火山方舟渠道（类型 45）恢复模型发现入口**，同步开关仍由管理员控制。保留本站已有的模型资料与价格自动同步、人工价格保护和管理员上游成本汇总。个人统计按登录 ID 过滤。全站性能汇总由管理员看板使用专门的接口和缓存键。详见[访问范围和权限](architecture/authentication-and-authorization.md)与[后台任务](architecture/data-cache-and-background-jobs.md)。
- **已交付请求最多补扣到订阅额度上限**。系统记录未覆盖额度，不追加扣钱包。预留时仍严格校验余额。退款和幂等标记同事务提交。音频与实时语音在按次且有用量时按模型实际单价结算。示例为 0.02 美元 × 500,000 × 0.75，得到 7,500 额度。阶梯预览只显示各档明确列出的价格，保留显式零价。这些变更不改写用户的价格配置，也不追溯调整历史账单。详见[计费与额度](architecture/billing-and-quota.md)。
- **协议转换与任务执行**继续使用独立 `relaykit`、现有适配器和 Sobek 宿主。调整内置豆包、Google Veo、Vidu 插件，不覆盖用户自定义副本。渠道能力的变化见[能力矩阵](architecture/provider-capability-matrix.md)，具体流处理、轮询和插件行为见[请求转换](architecture/relay-routing-and-conversion.md)和[任务与插件](architecture/tasks-and-plugins.md)。
- **部署前请核对渠道余额刷新间隔**。`CHANNEL_UPDATE_FREQUENCY` 的单位为分钟。未设置、设为 0 或设为负整数时不启用刷新，非整数或超范围会使启动校验失败。生产和开发 Compose 为应用预留三分钟停机时间。存量部署要同步配置并在更新容器后生效，单独拉取镜像不会更新本地 Compose 文件。部署参数、文案与前端预览不改变供应商能力，不单独增加矩阵条目。

各批变更前后的详细差异见[实现偏差登记](architecture/implementation-deviations.md)中 2026-12-26 和 2026-12-27 的对应记录。

## 专项迁移结果与验收条件

### 2026-12-27 专项迁移顺序

**变更前** 第六阶段完成模型路由状态码后仍有 27 条专项记录，部分依赖被列为可选功能。

**变更后** 按资金风险、交付正确性和前置依赖分成十组。第 41 项依赖此前列为可选的第 4 项，因此一并处理。合计核对 28 条上游记录，其中 16 条修复、11 条适配，第 126 项因本站缺少请求插件附件接口而不适用。十个功能提交计入上方统计，两个测试环境修正单列在[验证记录](#2026-12-27-专项回归环境)。

| 顺序 | 上游序号 | 范围与验收条件 | 进度 |
| --- | --- | --- | --- |
| P0-1 | 4、41 | 易支付同时校验签名、商户、时间与金额，保留 MD5 旧模式，验证重复履约和配置回滚 | 已完成 |
| P0-2 | 139、141 | Responses 搜索次数优先采信精确上报值，区分有效零、动作、Azure 及其他供应商，JSON 与 SSE 一致 | 已完成 |
| P0-3 | 53 | Gemini 内联音频仅在缺用量时估算，约束时长并验证混合内容 | 已完成 |
| P0-4 | 119、121、140 | Gemini、Imagen、即梦按交付数结算，核对断流、重复输出、预留与差额 | 已完成 |
| P1-1 | 110、124、126 | 统一 Base64 变体和输入错误，核查附件权限，生成请求透传保持原字节 | 已完成 |
| P1-3 | 56、90、107 | Claude 工具约束及 Chat、Responses 自定义工具往返，覆盖扁平与嵌套参数 | 已完成 |
| P1-2 | 149、152、153、157 | 多内容块和工具历史保序，终帧补全且不重复，异常流不伪造成功 | 已完成 |
| P2-1 | 106、108、47 | 任务批量查询缺失项和错误，验证 Sobek 排队、取消、回收与内存预算 | 已完成 |
| P2-2 | 154、158、159、160、161、162 | 按实际端点保留缓存边界，核对数量、位置、时长和不支持时的行为 | 已完成 |
| P2-3 | 25 | 对齐缓存计费变量、编辑器、用量日志和多语言时长 | 已完成 |

实施时先处理 P1-3 的自定义工具定义，再处理依赖此定义的 P1-2 终帧恢复。P1-1 的完成范围包括第 126 项的适用性核查，未为插件增加附件读取权限。

**上线前核对**

- 易支付继续默认使用 MD5。切换到 RSA 或更换商户前应处理旧待支付订单。回调按接收时的配置验签，旧订单没有签名配置快照，也不会自动查单。
- 原生 Responses 搜索采用上报次数。Azure 的 `bing_web_search` 默认价为每千次 14 美元，可在工具价格中覆盖。按张计费需要在原始表达式中显式使用 `image_count`，例如 `tier("images", fixed(0.01)) * image_count`。已有固定按次价保持原规则。
- 任务插件提交即使收到成功状态，若响应体超过限制，仍会返回 502 并停止重投。上游可能已经接单，需核实后再提交。默认容量、错误字段及查询语义见[任务与插件](architecture/tasks-and-plugins.md#2026-12-27-插件批量查询错误字段和-sobek-资源限制)。

#### P0-1 易支付签名与商户校验

[本站提交 af7cbcc7](https://github.com/c1cadaBob/NexusTok/commit/af7cbcc75e5c96ae511ec7da5ac3766def6b1e50)

2026-12-27 变更前只支持 MD5。变更后保留旧配置，管理员可选 RSA。切换前需核对待支付订单，回调不降级。配置和订单边界见[支付说明](architecture/billing-and-quota.md#2026-12-27-易支付签名和商户校验)。

使用临时双密钥和隔离主库、独立日志库执行 `TEST_MANAGE_USER_DIALECT=<sqlite|mysql|postgres> TEST_MANAGE_USER_SEPARATE_LOG_DB=1 GOMAXPROCS=4 go test -p 1 ./controller -run '^Test(Epay|Payment)' -count=1 -v`。SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 全部通过。MySQL 和 PostgreSQL 使用本地容器及对应测试 DSN。覆盖私钥密文、商户不匹配、签名过期、降级拒绝、待付款、金额不符、重复投递和数据库写入失败。未接入真实支付平台。

#### P0-2 Responses 搜索次数与计价

[本站提交 53853325](https://github.com/c1cadaBob/NexusTok/commit/5385332539eab855d3187242d88d5a1ce8c00dae)

2026-12-27 变更前原生 Responses 按输出项累计搜索，流式只看逐项事件，忽略上报次数和动作类型。变更后 OpenAI 与 Azure 共用 JSON 和 SSE 终帧的 tool_usage.web_search.num_requests。非负整数按十进制精确读取，零次覆盖逐项计数，小数、负数和字符串回退。OpenAI 回退仅接受已完成的搜索，兼容省略状态或动作。日期版本归入标准或预览键。Azure 有效上报按 bing_web_search 单独计价，默认每千次 14 美元，沿用工具单价和管理员零价覆盖。其他渠道不采信此字段。

执行 `GOMAXPROCS=4 go test -p 2 ./relay/channel/openai ./relay/common ./setting/operation_setting ./service -count=1`，以及前端工具价格校验测试和类型检查。覆盖仅终帧、重复事件、超长指数、下溢和供应商差异。

#### P0-3 Gemini 内联音频用量

[本站提交 f5ac2419](https://github.com/c1cadaBob/NexusTok/commit/f5ac2419766908db4955759d8d3a480f398d3421)

2026-12-27 变更前部分缺量响应把每个有 MIME 类型的分片算作一张图片，非流式和流式口径也不一致。变更后 JSON 和 SSE 优先采用上游输出用量，缺量时先估文本。没有文本令牌才按非空图片每张 1,400 枚，加上可测 16 位 PCM 每秒 25 枚，合并时长后向上取整。覆盖估算时替换旧 AUDIO 明细，保留提示和缓存用量。

执行 `GOMAXPROCS=4 go test -p 2 ./relay/channel/gemini ./service -count=1`，验证多分片、图片和音频混合、不可测音频、无效载荷、实际用量优先和超限审计。

#### P0-4 按成品图数量结算

[本站提交 ef95c4b9](https://github.com/c1cadaBob/NexusTok/commit/ef95c4b9fb2209994d078cc47e95dbc3ccca64d6)

2026-12-27 变更前本站没有 image_count 表达式变量，Imagen 和即梦按请求量保留费用，无法反映部分交付。变更后图片请求可在原始表达式中显式乘 image_count，预扣按 n 或 Gemini 原生 candidateCount，缺省一张，限制为 1 到 128。未乘该变量的固定价表达式仍按次收取。原生 Gemini 忽略思考草图、空图片和通配 MIME。正常结束按有效正数结算，中断或缺结束标识不能下调预留，交付更多时补差。

执行 `GOMAXPROCS=4 go test -p 3 ./pkg/billingexpr ./relay/helper ./relay/common ./service ./relay ./relay/channel/{openai,gemini,jimeng} ./setting/billing_setting -count=1`，验证预扣、分组倍率、普通按次价、超限、断流、客户端关闭及部分交付。

#### P1-1 内联媒体与错误归因

[本站提交 db0df2ce](https://github.com/c1cadaBob/NexusTok/commit/db0df2ce460c0bc5247abee181203d488c8b1dff)

2026-12-27 变更前内联媒体仅支持带填充的标准 Base64，缓存只比对前缀与长度，错误可能被当作渠道失败。变更后统一处理 RFC 4648 标准和网址安全字母表、带或不带填充、换行及 data 前缀，缓存按完整载荷与类型区分。解码和图片头校验发现的输入错误返回 400，跳过重试、渠道错误处理和失败采样。下载和存储故障保留原分类。

执行 `GOMAXPROCS=4 go test -p 3 ./controller ./relay ./relay/helper ./service ./pkg/jsplugin -count=1`，覆盖计数端点、同前缀附件、非透传转发与透传重试副本。第 126 项的请求插件读取接口在本站不存在。

#### P1-3 自定义工具往返与 Claude 输入约束

[本站提交 8ef26c04](https://github.com/c1cadaBob/NexusTok/commit/8ef26c04f406d9a92503de37eaad90774e31d248)

2026-12-27 变更前 Chat 与 Responses 间的自定义工具会丢失类型、语法、选择或原始输入，Claude 不接受工具顶层组合约束。变更后复用工具编解码与流式状态，Chat 转 Responses 支持扁平和嵌套 custom、tool_choice、grammar，反向输出嵌套定义并关联 tool 结果。自定义工具用 input，普通函数用 arguments。Claude 工具仅展开顶层 oneOf、anyOf、allOf，前两者取分支必填交集，后者取并集，再合并顶层必填。同名差异保留为属性内 anyOf。

第 152 项终帧恢复需要自定义工具定义，先处理此依赖。执行 `cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1`，并在根模块验证 ./relay、OpenAI、Claude、Gemini 和 ./service。

#### P1-2 流式工具结束与 Responses 缓冲输出恢复

[本站提交 853504a8](https://github.com/c1cadaBob/NexusTok/commit/853504a8aa9045f2a5467d43e498e6e87a8d5de7)

2026-12-27 变更前跨协议时混合内容块、并行调用和多段思考可能丢失，Claude 只报用量也可能被当作结束，Responses 终帧缺输出时可能漏掉正文或工具。变更后 Chat 转 Messages 按块顺序发送并校验工具参数。Claude 转 Chat 合并多段思考，仅明确停止时补结束原因，未闭合、缺标识或参数损坏的工具不补成功调用。Responses 缓冲按事件索引、标识和终帧合并正文与完整工具，歧义、中断或取消时不恢复工具，自定义工具仅恢复给 Chat。

独立构建并测试 relaykit，根模块验证 OpenAI、Claude、Gemini、relay/common、service、relay。覆盖多块、重复事件、缺停止原因、裸 EOF、失败终帧和缓存命中显式清零。

#### P2-1 插件批量查询、错误字段和 Sobek 资源限制

[本站提交 d534d4e9](https://github.com/c1cadaBob/NexusTok/commit/d534d4e9b50aaba4c14b29bc28d5da2c86e31da1)

2026-12-27 变更前动态查询缺少任意任务即返回 404。插件无法区分部分上游拒绝原因。执行槽默认 8，排队数和空闲池没有独立上限，宿主无限制读取提交和轮询响应。变更后动态路由可选 missing=collect，按原顺序保留可见任务及重复项，ctx.missedTaskIds 按首次出现去重，未找到、其他用户和其他平台统一处理，全部未命中时传空任务数组。默认仍为 404。提交路由可选 upstreamError=structured，要求 native.error，当前尝试的 error.upstream 仅含 status、合法 retryAfter 及 400/422 的受限 code。每个引擎的 PLUGIN_CONCURRENCY 默认 8、最高 128，PLUGIN_MAX_PARKED 控制等待数量，默认取 64 与并发数四倍的较大值，最高 4096。PLUGIN_IDLE_POOL_SIZE 默认 2，负数禁用，上限为并发数。空闲实例使用弱引用，超时与取消中断的实例不复用。提交成功和轮询响应受 MAX_FILE_DOWNLOAD_MB 限制，默认 64 MiB，提交错误响应最多读取 64 KiB。

使用隔离库测试查询可见性。验证错误白名单、重复与全部未命中、触及响应上限和超出一字节、排队取消、满队列及竞态。未改变任务租约、状态 CAS、计费和查询 SQL。

#### P2-2 跨协议提示缓存边界与端点限制

[本站提交 73803b93](https://github.com/c1cadaBob/NexusTok/commit/73803b93597db7752ce81dd2aff707c830a91eed)

2026-12-27 变更前协议转换可能丢失缓存位置、提前系统指令，或将预热请求改为生成。兼容地址和原生地址缺少区分。变更后 Chat 与 Responses 保留可表达的显式位置、键和保留策略。请求级时长仅转换 30 分钟，内容块允许 30 分钟或 12 小时。转出 Responses 时拒绝预热、比较请求和无法表达的请求级时长。转入 Claude 后按工具、系统、消息、请求的顺序合计最多四个位置。跨供应商只映射边界，不扩大时长。

relaykit 独立构建和全部测试、根模块 relay、relay/common、service、OpenAI、Claude 和 Gemini 测试通过。覆盖原生与兼容地址、快照模型、并行工具图片、超限和严格策略。使用本地转换结果验证，未向供应商发起计费请求。

#### P2-3 缓存价格分类、编辑确认与用量日志

[本站提交 67828c38](https://github.com/c1cadaBob/NexusTok/commit/67828c387feb3b58ad76fc7cdaacb156b954ece8)

2026-12-27 变更前普通写入和 Claude 的 5 分钟写入共用模糊标签，旧表单切换时可直接清除一小时价格，明细也无法区分未配置与显式零价。变更后价格摘要、分组、明细、编辑器、估算器和用量日志按本站变量展示缓存费用。cr 表示读取，cc 表示普通写入或 Claude 的 5 分钟写入，cc1h 表示 Claude 的 1 小时写入。移除已配置的缓存价格前需确认。缓存提示的保留时长不会自动成为新计费项。

前端定价、编辑器与日志详情定向测试、七种语言同步、类型检查、变更文件静态检查和生产构建通过。覆盖映射模型、显式零价、取消与确认、切换模型和隐藏用量。未改变后端计费或已有价格。

### 第八阶段失败请求收费策略

2026-12-27 将第 145 项和第 98 项合并在同一功能提交「适配第八阶段生成失败收费策略与渠道无输出免扣费开关」中。实施范围见[计费与额度](architecture/billing-and-quota.md#2026-12-27-生成失败结算与渠道免扣费)和[渠道额外设置](channel/other_setting.md#2026-12-27-无输出失败不扣费)。

**变更前** 部分生成请求已由上游计入输入用量，网关在没有交付正文时仍退回预扣。部分转换路径只保留末帧，无法区分正常空回复、未完成和已生成推理。渠道没有独立的减免选项。

**变更后** 在转换前按本次尝试保存上游累计用量和生成结果。渠道开关 `setting.no_charge_empty_failure` 默认关闭。对于最终失败且有真实用量的生成请求，关闭时也会按现有定价结算，升级可能改变此类账单。开启时仅对符合条件的无输出失败按零结算。保留原有 HTTP 返回、重试、已交付流的异常处理和错误脱敏。

| 生成结果 | 默认关闭 | 开启免扣费 |
| --- | --- | --- |
| 未交付且未报实际用量、也未执行计费工具的传输错误、仅起始帧后中断 | 沿用退款，不新增估算费或固定费 | 相同 |
| 最终生成失败，仅报输入用量，未产生输出或执行计费工具 | 按原模型价格结算 | 按零结算，释放预留 |
| 已进入正常结算流程，判定生成未完成且无输出 | 保留原定价和用量回退 | 按零结算 |
| 已交付部分内容后中断 | 按有效用量，缺失时按已交付内容估算 | 相同 |
| 已生成正文、推理、工具输出，有输出用量明细或已执行计费工具 | 按对应计费路径处理 | 不减免 |
| 正常空结束、排队、安全拦截、客户端取消或写入失败 | 沿用各自处理 | 不适用减免 |

用量日志区分「无输出失败」和「无输出失败 · 已免扣费」。实际减免后管理员可查 `other.admin_info.quota_before_waiver`。上游真实成本优先，缺失时按减免前额度和密钥倍率快照估算。结算异常保留预扣和对账字段，不标为已免扣费。没有回写历史账单。

**验证** 在本地模拟上游，按单倍率验证仅报 5 个输入令牌后失败，关闭扣 5、开启扣 0，已交付 3 个输出令牌后中断扣 8。另核对订阅与令牌释放、重试隔离、失败终帧省略或变更工具标识、Chat 转 Responses 时按实际搜索次数计价、跨协议缓存清零、Gemini 单条和批量向量、终帧用量与健康样本。真实 SQLite 3.50.4、MySQL 8.2.0 和 PostgreSQL 15.19 的控制器与固定价结算用例通过。测试前设置隔离库的 `TEST_MYSQL_DSN`、`TEST_POSTGRES_DSN`、`TEST_FIXED_MYSQL_DSN`、`TEST_FIXED_POSTGRES_DSN`，执行命令如下。

```sh
GOMAXPROCS=4 go test -p 1 ./controller ./service -run '^(TestGenerationFailureOutcomes|TestGenerationRetryAndEmbedding|TestChannelErrorHealthDatabaseMatrix|TestFixedPriceBillingDatabaseMatrix|TestEstimatePlatformSiteUsageCostRequiresRatioSnapshot)$' -count=1 -v
GOMAXPROCS=4 go test -p 2 ./... -count=1
(cd relaykit && GOWORK=off go build ./... && GOMAXPROCS=4 GOWORK=off go test -p 3 ./... -count=1)
(cd web && bun run test --maxWorkers=4 && bun run typecheck && bun run i18n:sync && bun run build)
```

**验证边界** 日志与主库同库，未单独验证 ClickHouse。未连接真实供应商。本站在错误帧结束读取，无法采用错误帧之后追加的用量。本站没有独立 Responses WebSocket 入口，Realtime 仍按会话结算。

### 第九阶段请求体存储与运行库

2026-12-27 在「适配第九阶段请求体按需读取与 JSON 和正则运行库」中完成第 7 项，合并核对第 15、40、148 项。第一阶段的 [d0925cb4](https://github.com/c1cadaBob/NexusTok/commit/d0925cb4d0b9d49169b8c85a8a8790cf8c0db04a) 已隔离 HTTP 上传和重试的读取位置。

**变更前** 模型分发、亲和、任务协议判断和表单解析会把已落盘的正文重新读入内存。磁盘解码可能忽略首个 JSON 值后的内容。表达式计费总是保留原 JSON，渠道参数覆盖还可能使图片提交张数与入口预扣依据不一致。

**变更后** 复用 `BodyStorage` 和 `kitutil`，将宿主 JSON、按路径取值、主模块与 relaykit 的 Go 业务正则分别接入 `moego/json`、`moego/ojson`、`moego/regexp`。采用上游快照的 `v0.1.0-alpha.6`，包含第 7 项最初预览版之后的 CPU 兼容修复。独立 relaykit 保留标准库 JSON 默认值，本站插件继续使用 Sobek。没有引入 moejs、WebP 编码器或调整发布流水线。

- [请求体与转发](architecture/relay-routing-and-conversion.md#2026-12-27-请求体按需读取)中区分只读借用、分段取值、完整校验和独立重放。磁盘缓存按原设置生效。分块或解压后长度未知时，缓存余量允许才在达到阈值时转存。已有模型及亲和配置无需迁移。
- [表达式计费](architecture/billing-and-quota.md#2026-12-27-按需保留请求体与图片数量复核)仅在使用 `param()` 时保留原始 JSON。复杂路径、完整插件输入、自定义 DTO 解码和部分适配器仍可能读取或分配整份正文。没有测量生产吞吐量或峰值内存。
- **升级注意** 磁盘 JSON 尾随第二个值或垃圾字符、重复顶层 `model`（含大小写及转义变体）会被拒绝。图片透传或覆盖后的 JSON 复核 `n`，阿里另查 `parameters.n`。本站在转换前按入口数量预扣，改变计费张数的覆盖会返回本地 400，跳过上游和重试。等量覆盖仍可用。未改变第八阶段失败结算规则。

[第九阶段验证记录](#第九阶段验证记录)列出三库、独立日志库、竞态和无 AVX 模拟环境的复现命令。

### 第十阶段跨节点配置刷新和历史任务清理

2026-12-27 在「适配第十阶段跨节点配置刷新和历史系统任务清理」中继续处理第 8 项 [7b857f5a](https://github.com/QuantumNous/new-api/commit/7b857f5a1e91a1109189d06f1fc1abca50d53f96)。该项仍计入部分修复。

**变更前** 配置分散依赖写入节点本地更新、周期加载或缓存过期。管理员无法核对其他实例是否已采用变更。后台维护记录持续累积。

**变更后** 复用主库系统任务和实例心跳，七类配置按版本刷新。超级管理员可在「系统信息」的实例列表展开「同步状态」，核对各版本、时间和来源节点，在「系统任务」查看确认进度与清理数量。详见[同步和保留规则](architecture/data-cache-and-background-jobs.md#2026-12-27-跨节点配置刷新和历史系统任务清理)及[验证记录](#第十阶段验证记录)。

- 多实例共用主库，使用稳定且唯一的 `NODE_NAME`，保留至少一个主节点。每 3 秒检查版本，重载失败重试。在线旧版节点未上报会阻止全部确认。升级期间应逐个核对节点状态，敏感权限变更存在传播延迟。
- **首次升级注意** 无清理历史时主节点首次调度就会入队，默认保留 30 天。需要更长历史时应在升级前备份或提前配置 `system_task_setting.retention_days`。后续可在「系统设置 → 运维 → 日志维护」调整。到期仅删除已结束的系统任务，每类留最新一条。用户生成任务、用量日志、订单、账单和更新备份均不清理。

### 第十一阶段提供商插件和请求处理插件

2026-12-27 在「适配第十一阶段提供商插件和请求处理插件」中继续处理第 8 项 [7b857f5a](https://github.com/QuantumNous/new-api/commit/7b857f5a1e91a1109189d06f1fc1abca50d53f96)。第十一阶段当时未能直接拉取该提交的原始快照，按本机留存的上游第 25、162 项后续源码和插件协议核对。第 14、18、19、64、130 项由不适用改为已适配，第 8 项仍计入部分修复。

**变更前** 类型 61 仅用于异步任务。普通请求无法绑定提供商路由，也没有管理请求处理实例、授权范围或控制执行顺序的入口。

**变更后** 沿用 Sobek、原插件版本管理和 `TaskPluginEnabled` 总开关。超级管理员在「插件管理」启停插件和管理请求处理实例。已有渠道无需变更，新实例默认关闭。详见[配置和顺序](architecture/tasks-and-plugins.md#2026-12-27-提供商插件和请求处理插件)、[脚本协议](plugin-api/v1.md#2026-12-27-提供商插件和请求处理插件)及[验证记录](#第十一阶段验证记录)。

- **提供商插件** 在类型 61 渠道选择 `openai-provider`，填写实际地址、密钥、分组和模型，可单独启停路由或恢复插件默认值。通过高级自定义适配器转发，由宿主管理网络和静态认证。仅具备任务能力的模块可走原任务入口。
- **请求处理插件** 选择 `request-effort` 新建实例，为支持的模型设置默认推理强度。可按全局、分组或渠道绑定，也可确认脚本声明的范围。跟随声明时取当前声明与确认范围的交集。普通请求按阶段执行，管理端渠道测试不加载客户请求实例。插件拒绝或执行失败不触发换渠、渠道处罚或失败收费，已预扣时退款。
- **保留边界** 仅启用接入的 JSON 请求阶段。表单上传、实时 WebSocket、异步任务和附件读取不在范围内。第十一阶段保留本站原有市场与宿主响应解析。市场升级和响应转换分别见第十二、十三阶段。第十一阶段未引入动态凭据、脚本签名、响应及流转换、`reply`、`report` 或整套图片计费框架。

### 第十二阶段插件市场升级和版本管理

2026-12-27 在「适配第十二阶段插件市场升级、版本管理与批量更新」中核对上游第 8 项 [7b857f5a](https://github.com/QuantumNous/new-api/commit/7b857f5a1e91a1109189d06f1fc1abca50d53f96) 和第 43 项 [ede88eb1](https://github.com/QuantumNous/new-api/commit/ede88eb1cc8383131d28b60dc86cdbe9194a84a9) 的原始代码。第 43 项由不适用改为已适配，第 8 项仍计入部分修复。

**变更前** 本站已有来源管理、单项审核、源码差异和版本记录。市场更新要先保存再激活。原清单按缺少服务端批量协议判断第 43 项不适用。复核上游后确认批量由浏览器对同一来源逐项执行，可沿用本站上传接口。

**变更后** 超级管理员在「插件管理」查看[市场和版本历史](architecture/tasks-and-plugins.md#2026-12-27-插件市场与版本管理)。详见[索引与管理参数](plugin-api/v1.md#2026-12-27-插件市场与版本管理)及[验证记录](#第十二阶段验证记录)。

- **插件市场** 支持三类插件筛选，按名称、标识、作者、模型、短码和介绍搜索。展示推荐、安装量、撤回提示、多语言说明和更新日志。保留本站两个默认来源，第三方来源由超级管理员添加。短码仅在当前索引搜索，无安装上报。声明的摘要用于检查源码一致性，本站未认证发布者。
- **版本管理** 市场写入校验来源、编译后的身份、路由冲突和当前状态，按单个插件在同一事务内保存并切换。注册失败时提示已保存，需查看运行状态。手动上传保留原流程。历史版本可复制摘要、比较源码、确认回退或删除。删除当前版本按剩余版本的保存时间选取，内置版本可以禁用。
- **批量更新** 仅当前来源筛选出的已安装插件参加。需有明确的更高版本、匹配的当前源码与目标摘要，并检查启用、运行、撤回、标识和 API 条件。确认前复查来源及已装列表，变化项跳过，逐项报告进度和结果，仅重试失败项。关页可能中断批次，成功项不会整体回滚。没有新增后台自动升级。

### 第十三阶段插件响应与流式转换

2026-12-27 在「适配第十三阶段插件响应与流式响应转换」中继续处理第 8 项 [7b857f5a](https://github.com/QuantumNous/new-api/commit/7b857f5a1e91a1109189d06f1fc1abca50d53f96)。已核对该提交中的提供商适配器、事件流读取、插件加载器及 v1 协议。第 8 项仍计入部分修复，条目统计不变。

**变更前** 提供商只能准备请求并复用宿主协议。上游特有的响应封装、事件格式和模型列表无法由插件转换，渠道新建预览也没有提交插件专属配置。

**变更后** 类型 61 按已选路由调用 `convertResponse` 和适用的 `convertStreamEvent`。插件详情沙箱可分别试运行。见[示例和函数约束](plugin-api/v1.md#2026-12-27-插件响应与流式转换)、[覆盖的协议](architecture/provider-capability-matrix.md#2026-12-27-插件响应与流式转换)和[验证记录](#第十三阶段验证记录)。

- **普通响应** 使用 `plugin` 或与宿主转换器组合的 `+plugin`，保留现有请求准备和静态认证。模型列表可转换后交给原校验器去重。新建预览与保存复用渠道表单配置。
- **流式响应** 支持 SSE、逐行文本和 AWS EventStream。按事件传递独立状态，非流式客户端收到事件流可聚合为普通响应。校验输出与可识别的主要原生用量。私有格式的用量仍需可信插件映射。
- **失败处理** 普通转发将脚本执行失败与上游报错分开。前者不换渠、不处罚密钥、不收违规费。中途失败保留宿主的部分用量结算。修复并发流写日志时计数及切换标记的竞争。其余差异见[未接入的上游能力](architecture/implementation-deviations.md#2026-12-27-插件响应与流式转换)。

### 尚未覆盖的范围

截至 2026-12-27，专项队列已处理完毕。以下三条仍保留部分修复状态，详细范围可按序号查阅[逐项清单](#逐项清单)。

| 优先核对的影响 | 上游序号 | 本站保留的行为 |
| --- | --- | --- |
| 插件与部署 | 8 | 已适配跨节点配置刷新、历史系统任务清理、提供商与请求处理插件、市场和版本管理、普通 JSON 与流式事件转换。动态凭据、脚本签名、连续请求、二进制输出及整套图片计费框架仍未引入。按张计费见第 119、121、140 项 |
| 百炼图片任务 | 105 | 本站百炼任务插件只提供视频，没有图片任务映射入口 |
| 控制台布局 | 97 | 已保留价格同步分页，本轮只更新缓存价格展示与编辑，未迁移上游控制台布局 |

另有 11 条可选功能未启用。涉及新模型与渠道、监听地址、广场排序、路由转换、外部工具导出及会话缓存键派生等产品选择。第 163 项不会仅因跨协议缓存标记已适配而启用。

## 逐项清单

每行给出上游提交链接、UTC 月日、变更内容及本站结论。类别沿用上游变更主题，处理状态以最后一列为准。第 9、63 项按实际差异标注为版本号变更。第 96 项以筛选器代码的实际变化为准。

### v1.0.0-rc.50（9 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 1 | 11-08 | [8faf1d45](https://github.com/QuantumNous/new-api/commit/8faf1d45e8c101974dc7483324d3d91c8a462ffe) | 界面 | 登录注册协议同意文本使用翻译 | 已修复 |
| 2 | 11-09 | [bd6bb530](https://github.com/QuantumNous/new-api/commit/bd6bb53019fb7e21804b31ab7365c9b2097f4b6c) | 选配 | 用 HOST 指定服务监听地址 | 可选功能（会同时改变 HTTP 和诊断服务的绑定地址，保留现有端口和容器监听方式） |
| 3 | 11-10 | [0409decc](https://github.com/QuantumNous/new-api/commit/0409deccfff2b0e8babc28ca552af44d526375bf) | 转发 | DeepSeek Chat 将 developer 角色转换为 system | 已修复 |
| 4 | 11-11 | [579573ac](https://github.com/QuantumNous/new-api/commit/579573ac74513736e83842b6ed243c261de16dd4) | 支付 | 易支付新增 RSA 签名方式 | 已适配（保留 MD5 默认值，增加 RSA 订单签名、私钥加密与整组保存） |
| 5 | 11-11 | [be5e3153](https://github.com/QuantumNous/new-api/commit/be5e3153d9734ac0a24220d0694fc3fad2f208d3) | 界面 | 切换渠道时清空模型重定向的同步状态 | 不适用（本站无该批量重定向面板和同步引用） |
| 6 | 11-12 | [a9932d1f](https://github.com/QuantumNous/new-api/commit/a9932d1f98276d93ff4f61e04cddfbd04de01467) | 界面 | 风险确认框在输入法组合结束和失焦时同步文字 | 已修复 |
| 7 | 11-12 | [f3d8b737](https://github.com/QuantumNous/new-api/commit/f3d8b737b64842df0365c2a6696c276fbc409193) | 请求体 | 按需读取请求体、独立透传重试读游标，切换 JSON 和正则运行库 | 已适配（第一阶段隔离上传重试，第九阶段按需读取、严格解码、复核图片数量并切换运行库） |
| 8 | 11-12 | [7b857f5a](https://github.com/QuantumNous/new-api/commit/7b857f5a1e91a1109189d06f1fc1abca50d53f96) | 部分 | 引入提供商及请求插件、市场、跨节点刷新、任务清理、余额后台更新和图像计费改造 | 部分修复（已校准渠道余额刷新间隔，[第十阶段](#第十阶段跨节点配置刷新和历史任务清理)适配跨节点刷新与历史系统任务清理。[第十一阶段](#第十一阶段提供商插件和请求处理插件)适配提供商与请求处理插件。[第十二阶段](#第十二阶段插件市场升级和版本管理)适配插件市场和版本管理。[第十三阶段](#第十三阶段插件响应与流式转换)适配普通响应和流式事件转换。动态凭据、脚本签名、连续请求、二进制输出及整套图片计费框架仍未引入。按张计费见第 119、121、140 项） |
| 9 | 11-12 | [f2aa9123](https://github.com/QuantumNous/new-api/commit/f2aa91232ed3e5878a614762ace6736a2b74257f) | 插件 | Vertex AI 插件仅将版本号从 1.3.0 改为 1.3.1 | 维护（仅上游版本号变化。本站 Vertex AI 1.0.2 已用 region 读取地区，未重标版本） |

### v1.0.0-rc.51（6 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 10 | 11-12 | [0bda086f](https://github.com/QuantumNous/new-api/commit/0bda086fb4c2f83ac0397e4a60d90686578d67ad) | 依赖 | 前端依赖整体升级 | 维护（本站使用独立的 Bun 锁文件及前端版本组合，未整体换版） |
| 11 | 11-13 | [6ef123cd](https://github.com/QuantumNous/new-api/commit/6ef123cd5bad027b1aa7627e473b9910c05be346) | 账号 | 优化密码校验与提示 | 已适配（四个入口共用本地强度与确认提示，沿用服务端新密码长度和旧密码兼容规则） |
| 12 | 11-13 | [87c8848f](https://github.com/QuantumNous/new-api/commit/87c8848f3c441c72553eefa3fa0f4963c6c8d632) | 界面 | 合规锁定提示指明超级管理员 | 已修复 |
| 13 | 11-13 | [b20e0566](https://github.com/QuantumNous/new-api/commit/b20e0566b235716383da42450c6c536689de9b43) | 依赖 | 对齐 TanStack 路由开发工具与核心版本 | 维护（需配套核对本站路由生成和开发工具依赖，生产页面无对应改动） |
| 14 | 11-13 | [1122e0f7](https://github.com/QuantumNous/new-api/commit/1122e0f78371ed6b98752ea0ed92cf80eaf75d23) | 插件 | 渠道插件设置限制在抽屉内 | 已适配（在渠道编辑抽屉内配置提供商路由与参数，后端校验绑定权限及声明） |
| 15 | 11-13 | [c9c6da27](https://github.com/QuantumNous/new-api/commit/c9c6da2786b6a0912215127e78e28fbc6650c85f) | 运行库 | moego 修复无 AVX 处理器的 SIGILL | 已适配（采用含后续修复的 alpha.6，QEMU 模拟无 AVX 启动与定向测试通过） |

### v1.0.0-rc.52（50 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 16 | 11-13 | [e00ec881](https://github.com/QuantumNous/new-api/commit/e00ec88194a83c0efa85185cb86242fa69fafd17) | 选配 | 新增豆包 Seedream 5.5 模型 | 可选功能（需核准图片模型、尺寸、价格和任务参数，未新增默认价格） |
| 17 | 11-13 | [b388140a](https://github.com/QuantumNous/new-api/commit/b388140acfd80369ec6243b16869daff1b4051f4) | 维护 | 插件市场摘要长度建议 | 维护（仅上游插件市场的提交指引） |
| 18 | 11-15 | [57345547](https://github.com/QuantumNous/new-api/commit/57345547be11b8cc0d58252622d7319545fc6fdd) | 插件 | 请求插件声明范围并由管理员统一确认 | 已适配（超级管理员确认插件声明范围，升级扩大范围需重新确认） |
| 19 | 11-15 | [09ac035a](https://github.com/QuantumNous/new-api/commit/09ac035a2ab28371421943e33898b595501e5988) | 插件 | 修复多个请求插件作用域匹配 | 已适配（逐实例计算确认范围与当前声明的交集，按全局、分组、渠道顺序去重） |
| 20 | 11-15 | [288dea54](https://github.com/QuantumNous/new-api/commit/288dea5499571c40aceee6c8b47b726fb6d21bc8) | 维护 | 精简项目议题与合并请求模板 | 维护（保留本站议题与合并请求模板） |
| 21 | 11-15 | [1c63cc8c](https://github.com/QuantumNous/new-api/commit/1c63cc8c903630cf16611515d81b9785134daf19) | 转发 | 请求自身导致的错误不应停用渠道 | 已修复 |
| 22 | 11-16 | [f36c460f](https://github.com/QuantumNous/new-api/commit/f36c460f0e86bb814c88642daf3e4764a3886a8a) | 维护 | 维护者模板豁免规则 | 维护（使用本站维护者规则） |
| 23 | 11-16 | [ab85ae75](https://github.com/QuantumNous/new-api/commit/ab85ae75d9e8b720daa85b2768c058361ae1459c) | 界面 | 特殊分组倍率规则默认折叠 | 已具备（分组倍率编辑器已使用默认折叠的 Collapsible） |
| 24 | 11-16 | [ce8fc49e](https://github.com/QuantumNous/new-api/commit/ce8fc49e4b1a874aa917dce4f1a8416c52ec8ec0) | 渠道 | 批量打标签在同一事务读取新渠道数据 | 已修复 |
| 25 | 11-17 | [bb30732b](https://github.com/QuantumNous/new-api/commit/bb30732b839781aac57c4b084226d134c9d2d04b) | 界面 | 统一缓存计费类别和时长文案 | 已适配（按本站 cr、cc、cc1h 统一缓存定价和时长，无独立 GPT 12 小时计费项） |
| 26 | 11-17 | [e8c6a5d9](https://github.com/QuantumNous/new-api/commit/e8c6a5d953afe874345f7b6031f6b3cf1f4d7ed3) | 转发 | Gemini 文本块按原文拼接 | 已修复 |
| 27 | 11-17 | [669d7749](https://github.com/QuantumNous/new-api/commit/669d774976369e986f03b6e24fff1042f6f94832) | 转发 | Gemini 4 按模型映射思考等级 | 已修复 |
| 28 | 11-18 | [3546e938](https://github.com/QuantumNous/new-api/commit/3546e93827a3ea3e97e9f5c1a90a8567830edd78) | 转发 | GPT-6.2 Astra 和 Sol 沿用 GPT-6 参数规则 | 已修复 |
| 29 | 11-18 | [58f786fb](https://github.com/QuantumNous/new-api/commit/58f786fbfed6fe616a8eafb1d9d4cb51bbe268ec) | 维护 | 说明 Midjourney 图片的访问范围 | 维护（上游说明文档，本站媒体访问仍按自身路由和配置执行） |
| 30 | 11-18 | [a1d1fb0c](https://github.com/QuantumNous/new-api/commit/a1d1fb0cca76d3a1a7f3a1995d09abd1e9804c73) | 维护 | 说明超级管理员发布的站点内容范围 | 维护（保留本站的站点内容发布和净化说明） |
| 31 | 11-18 | [3a407cc9](https://github.com/QuantumNous/new-api/commit/3a407cc9b064fe79a4ffac4146b2690c465dc929) | 账号 | 被删除账号的 API 请求统一返回 401 | 已修复（普通与只读 API 令牌都区分删除、禁用与存储故障，已验证缓存开关） |
| 32 | 11-20 | [b2d12187](https://github.com/QuantumNous/new-api/commit/b2d12187a07b884eec601589992aa4a93714f30c) | 异构 | 用 moego WebP 并行压缩图片 | 不适用（本站未使用 moego 的 WebP 编码器） |
| 33 | 11-20 | [329e899e](https://github.com/QuantumNous/new-api/commit/329e899ebeee564907ddd9298eb0e5182197ac9e) | 任务 | 修复图片任务插件的参数覆盖，补百炼用例 | 不适用（缺少对应图片协议的任务宿主，本站百炼任务插件仅提供视频） |
| 34 | 11-20 | [4407b847](https://github.com/QuantumNous/new-api/commit/4407b8470f4a7e286247da2b59e674639d158dec) | 任务 | 进度 100% 但未结束时继续轮询 | 已修复 |
| 35 | 11-20 | [5cc15921](https://github.com/QuantumNous/new-api/commit/5cc159213b0df1243acebfdb18cecb6f7879ddc4) | 任务 | JSON 输入也能构造纯文本 multipart | 已修复 |
| 36 | 11-20 | [48f9df96](https://github.com/QuantumNous/new-api/commit/48f9df96ea7c68eae04a0f3687869f232f48929f) | 任务 | 修复私有渠道任务媒体下载 | 已修复（插件同源下载复用原渠道，保留公共抓取、跨源和证书限制） |
| 37 | 11-20 | [a85f7e84](https://github.com/QuantumNous/new-api/commit/a85f7e844d79e705d63d8a3ae38e05624861995e) | 转发 | Gemini 4 按模型家族前缀匹配 | 已修复 |
| 38 | 11-20 | [ac1330c5](https://github.com/QuantumNous/new-api/commit/ac1330c5c86c3dccd560068706321050de15ea16) | 选配 | 可灵 4.0 增加横竖 4 比 3 尺寸 | 可选功能（本站可灵插件不含 4.0，独立增加尺寸会误报能力） |
| 39 | 11-20 | [8542c9d6](https://github.com/QuantumNous/new-api/commit/8542c9d6490b4330fe18160930f81ae7428bc777) | 渠道 | 模型广场只显示当前可用分组 | 已修复 |
| 40 | 11-22 | [185e1e51](https://github.com/QuantumNous/new-api/commit/185e1e51a0110b09098f466cebbdf4633cea2855) | 运行库 | 升级 moego 并统一正则引擎 | 已适配（主模块与独立 relaykit 的 Go 业务正则统一使用 moego/regexp） |
| 41 | 11-22 | [1a395c76](https://github.com/QuantumNous/new-api/commit/1a395c76a9c4111fe83080297b9fd0dfe6600025) | 支付 | 易支付 RSA 回调校验商户编号 | 已修复（充值通知、订阅通知与返回页统一验签，RSA 严格核对商户及时间） |
| 42 | 11-22 | [51a1ceea](https://github.com/QuantumNous/new-api/commit/51a1ceeaec14ede2130ade924dcc46a6316a49a5) | 转发 | 补全 DeepSeek 支持的端点元数据 | 已修复 |
| 43 | 11-23 | [ede88eb1](https://github.com/QuantumNous/new-api/commit/ede88eb1cc8383131d28b60dc86cdbe9194a84a9) | 插件 | 支持批量更新市场插件 | 已适配（[第十二阶段](#第十二阶段插件市场升级和版本管理)按来源和筛选结果批量复核，逐项提交并支持重试失败项） |
| 44 | 11-23 | [cb074d31](https://github.com/QuantumNous/new-api/commit/cb074d31e296b53ce252d402a7063079cbf7f990) | 界面 | 同步价格时按阶梯展示上游表达式 | 已修复（采用本站现有计费变量。第 25 项涉及的 cc12h 尚未引入） |
| 45 | 11-24 | [c53dcf33](https://github.com/QuantumNous/new-api/commit/c53dcf3356744bbb50fc61cb72af05053caed2f6) | 转发 | Chat 转 Gemini 时保留缓存用量 | 已修复 |
| 46 | 11-24 | [6627f0e3](https://github.com/QuantumNous/new-api/commit/6627f0e3f37c002564b630a73e5afb0d28a92d3b) | 依赖 | 更新 OpenTelemetry trace | 维护（跟随本站 Go 可观测性依赖组合维护） |
| 47 | 11-25 | [def76a60](https://github.com/QuantumNous/new-api/commit/def76a60d6453525c11cbb03cae3d279a826e6f0) | 插件 | 放宽插件响应与 JSON 克隆大小限制 | 已适配（限制宿主响应读取，本站无脚本 fetch 和 JSON 克隆接口） |
| 48 | 11-25 | [c27abf36](https://github.com/QuantumNous/new-api/commit/c27abf36268001ebfcf4f478ba0f7bae1c19de22) | 选配 | 模型广场增加推荐与用量排序 | 可选功能（推荐及用量排序需要新增排序配置和统计范围，保留当前广场顺序） |
| 49 | 11-26 | [81c1fd20](https://github.com/QuantumNous/new-api/commit/81c1fd20efade39a5d5692c8018dfef4cfb30e1d) | 异构 | 打开模型排序对话框时才读取选项 | 不适用（依赖第 48 项的模型排序对话框） |
| 50 | 11-27 | [fde819b0](https://github.com/QuantumNous/new-api/commit/fde819b05adfb057059f5efddf24b74fbdf97160) | 渠道 | 匿名访问分组接口跳过用户查询 | 已修复 |
| 51 | 11-27 | [00056f5d](https://github.com/QuantumNous/new-api/commit/00056f5db7cc672155eec76d22623c78a16ce6ef) | 账号 | 密码重置按存储地址精确匹配并一次性消费验证码 | 已修复（只向唯一启用账号的存储地址投递，重置时复核邮箱、账号和鉴权版本，令牌只可成功消费一次） |
| 52 | 11-27 | [5f8525d8](https://github.com/QuantumNous/new-api/commit/5f8525d83ce2d0bd5ca339be9f22d792bf20160f) | 转发 | Claude 思考用量映射为推理令牌 | 已修复 |
| 53 | 11-27 | [3333fc67](https://github.com/QuantumNous/new-api/commit/3333fc67661f35eed392e3e8cb2bc9fe7277c638) | 计费 | Gemini 缺少用量时内联音频按时长估算 | 已修复（缺量估算与音频结算明细） |
| 54 | 11-27 | [caa32a30](https://github.com/QuantumNous/new-api/commit/caa32a3012fad325b51c737f3d4c897671742a27) | 转发 | Claude SSE 数据帧去掉多余换行 | 已修复 |
| 55 | 11-27 | [0c1be7b1](https://github.com/QuantumNous/new-api/commit/0c1be7b1a97f07a36ef50072381abb2b6aac9432) | 异构 | 插件契约单独拆分 pluginkit | 不适用（本站任务插件契约保留在 pkg/jsplugin，未拆分 pluginkit） |
| 56 | 11-27 | [5ff8157d](https://github.com/QuantumNous/new-api/commit/5ff8157dd22cf37764cb963bd455bbf6687d3ec3) | 转发 | Claude 工具输入顶层组合 schema 兼容 | 已适配（按映射结构展开 Claude 工具输入并提示约束损失） |
| 57 | 11-27 | [dc2750cd](https://github.com/QuantumNous/new-api/commit/dc2750cd5d233efc4ad0f855c91431c39f992ff1) | 异构 | 独立构建 pluginkit 使用仓库中的 relaykit | 不适用（本站无 pluginkit 模块，已独立编译现有 relaykit） |
| 58 | 11-27 | [d6ab606b](https://github.com/QuantumNous/new-api/commit/d6ab606bd361fb96f14b1eabd7707103a800e667) | 选配 | 海螺支持 MiniMax-H3-Max | 可选功能（需校验模型可用端点、参数限制和定价来源） |
| 59 | 11-27 | [bea36164](https://github.com/QuantumNous/new-api/commit/bea3616473070fc1c6060e4b029fd66429c1d5f8) | 选配 | 高级自定义渠道支持 Responses 转 Messages | 可选功能（需明确自定义路由何时启用新转换并覆盖流式与非流式请求） |
| 60 | 11-27 | [92866e5e](https://github.com/QuantumNous/new-api/commit/92866e5eac0c20b534d487c0d48ae49620297da9) | 撤回 | 提供商插件按渠道开关路由的第一版 | 已撤回（上游第 61 项取消了此版本） |
| 61 | 11-27 | [5456425f](https://github.com/QuantumNous/new-api/commit/5456425f98d8c64a5caedfd6e1398339c7edbc46) | 撤回 | 撤回前一版，最终方案见第 64 项 | 已撤回（撤销第 60 项，替代方案见第 64 项） |
| 62 | 11-27 | [50a97670](https://github.com/QuantumNous/new-api/commit/50a9767024d11560558c1958ba6491e2c138eabd) | 转发 | 所有适用分组均未配置模型时返回 404 | 已修复（首次无候选时结合普通能力、平台父渠道映射和请求适用分组核对。配置存在但暂不可用及查询失败保留 503） |
| 63 | 11-27 | [d35242c5](https://github.com/QuantumNous/new-api/commit/d35242c55f2519664394ba253af6b0b6eff18ace) | 插件 | 可灵插件仅将版本号从 1.2.0 改为 1.2.1 | 维护（上游仅改版本号，本站可灵 1.0.2 与该插件支持的模型不同） |
| 64 | 11-27 | [94446442](https://github.com/QuantumNous/new-api/commit/944464420b831fb04ed407bab0203b57e2a0b438) | 插件 | 提供商插件路由开关按渠道配置 | 已适配（按渠道覆盖插件默认开关，支持重置并恢复跟随默认值） |
| 65 | 11-27 | [04dfcbb7](https://github.com/QuantumNous/new-api/commit/04dfcbb7128982d78b63a2ecb15f6d20c7305f44) | 维护 | 校准上游开发指引 | 维护（依旧执行 NexusTok 仓库的开发约定） |

### v1.0.0-rc.53（43 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 66 | 12-02 | [f0c94957](https://github.com/QuantumNous/new-api/commit/f0c94957fda7c60da9d3a354875cfdf4e7a45e6a) | 渠道 | 恢复火山方舟上游模型发现 | 已修复 |
| 67 | 12-02 | [b6977863](https://github.com/QuantumNous/new-api/commit/b6977863258161e6f8e3a574c39d55920a2034ac) | 转发 | OpenAI 首次响应时间按有效输出记录 | 已修复 |
| 68 | 12-02 | [0d0d396f](https://github.com/QuantumNous/new-api/commit/0d0d396f487206da2170436dd80e9353208562da) | 任务 | 使用已有状态索引筛选未完成任务 | 已修复 |
| 69 | 12-02 | [1c0b4d64](https://github.com/QuantumNous/new-api/commit/1c0b4d64714184408403fa8c9b7ff584575386cd) | 计费 | 订阅补扣超额时扣到上限并记录差额 | 已修复 |
| 70 | 12-02 | [16369071](https://github.com/QuantumNous/new-api/commit/16369071a17e9a34615d5fb6068a215ef25bd6c6) | 转发 | 统一游乐场路径后再匹配渠道路由 | 已修复 |
| 71 | 12-02 | [5f56c685](https://github.com/QuantumNous/new-api/commit/5f56c685d471ae49a6917b8930688aec27b5f3c3) | 转发 | Gemini 流结束原因只在终止块发送 | 已修复 |
| 72 | 12-02 | [5911c8cc](https://github.com/QuantumNous/new-api/commit/5911c8cca84a5efc3b39d63499aaf0116cd061df) | 转发 | 客户端取消 Redis 限流检查时返回 499 | 已修复 |
| 73 | 12-03 | [080997bf](https://github.com/QuantumNous/new-api/commit/080997bf237508908ceac2f95b4721daa5c06b4e) | 转发 | Claude 输出后停止切换渠道并转发错误 | 已适配（Claude 已发事件后不切换渠道，向客户端发送对应协议的通用错误，过滤上游原始诊断） |
| 74 | 12-05 | [6e40d9a6](https://github.com/QuantumNous/new-api/commit/6e40d9a639ff048ac4e0ac6634b724a8c16215cb) | 界面 | 自定义 HTML 页脚使用统一净化组件 | 已具备（页脚已由 HtmlContent 和 DOMPurify 严格净化，保留原样式约束） |
| 75 | 12-09 | [7572c759](https://github.com/QuantumNous/new-api/commit/7572c75985e9b30d17d2a162e7acf17b256bbb16) | 维护 | 记录订阅管理权限和议题分类规则 | 维护（本站沿用现有订阅管理权限与议题约定） |
| 76 | 12-10 | [bdad0460](https://github.com/QuantumNous/new-api/commit/bdad0460966bd8f20c3931d6d2b04f7f602b450a) | 转发 | 高级自定义渠道改写 Gemini 原生流地址 | 已修复 |
| 77 | 12-12 | [bc4b67ac](https://github.com/QuantumNous/new-api/commit/bc4b67acf39f49ddda6133d65a90c52cb93043f6) | 插件 | 插件声明只读 GET 资源路由 | 不适用（未引入上游插件声明的资源路由，保留既有宿主权限检查） |
| 78 | 12-13 | [20649adf](https://github.com/QuantumNous/new-api/commit/20649adf131345d2eb4bca20bda5eea50f06c535) | 转发 | GPT-6.3 Astra 使用 GPT-6 采样参数规则 | 已修复 |
| 79 | 12-13 | [fc1800b3](https://github.com/QuantumNous/new-api/commit/fc1800b3977887350a0bb7940238b9b21bafd9e0) | 运维 | 规范对外错误、诊断和日志导出的字段 | 已适配（按本站角色过滤使用日志，保护错误响应、任务、健康记录和数据库诊断。本站无使用日志明细 CSV 接口） |
| 80 | 12-13 | [e9f1bef0](https://github.com/QuantumNous/new-api/commit/e9f1bef02d1dcf285127ce1dd41a324365537556) | 支付 | Stripe 订单关联服务端创建的结账会话 | 已适配（充值和订阅按服务端结账会话摘要定位，旧编号在途订单须独立核对） |
| 81 | 12-13 | [3e216325](https://github.com/QuantumNous/new-api/commit/3e21632584a8a8c6e193f2549922fa87df232b77) | 依赖 | 升级 Go 压缩库 klauspost/compress | 已修复 |
| 82 | 12-13 | [74e8edc8](https://github.com/QuantumNous/new-api/commit/74e8edc8dbeb991ee7f18a6c852df96311c80e7c) | 依赖 | 更新 Electron 的 cross-spawn | 维护（需按本站 Electron 锁文件独立验证桌面打包） |
| 83 | 12-13 | [fc58d962](https://github.com/QuantumNous/new-api/commit/fc58d962e93f5510b589873e7bd515519f0aa24d) | 依赖 | 更新 Rsbuild React 插件 | 维护（需与本站 Rsbuild 版本共同升级验证） |
| 84 | 12-13 | [9ae91353](https://github.com/QuantumNous/new-api/commit/9ae913537dd1b739702cc148ef27e3855d2042bd) | 依赖 | 更新 oxlint | 维护（保留仓库当前检查工具及规则） |
| 85 | 12-13 | [782f63f6](https://github.com/QuantumNous/new-api/commit/782f63f6aeb0a8921c72d8e2dceabf268402cd13) | 依赖 | 更新 Node 类型 | 维护（跟随本站 Node 类型与 TypeScript 版本组合） |
| 86 | 12-13 | [4a07196d](https://github.com/QuantumNous/new-api/commit/4a07196d74e838d910bad3de4e323300ac0955b5) | 依赖 | 更新表单解析器依赖 | 维护（需配合本站表单与校验库版本验证） |
| 87 | 12-13 | [657fcd76](https://github.com/QuantumNous/new-api/commit/657fcd7636d48f1adb80905f6f750c20909ac267) | 依赖 | 更新图标包 | 维护（未更换本站图标依赖） |
| 88 | 12-13 | [1a28c9d0](https://github.com/QuantumNous/new-api/commit/1a28c9d07708a05d111640ee8ff3513cb00e2993) | 选配 | 百炼视频增加 happywan | 可选功能（新增百炼视频模型需核对时长、计费和轮询能力） |
| 89 | 12-13 | [8cbf6f6f](https://github.com/QuantumNous/new-api/commit/8cbf6f6f64348129c7e4f2de4f31af01ae8a9fbd) | 任务 | Vidu 结果与制品优先使用水印视频 | 已修复 |
| 90 | 12-13 | [f165fba6](https://github.com/QuantumNous/new-api/commit/f165fba68efae4ba8e9dfcb0f904c5dd0e418eea) | 转发 | Chat 和 Responses 支持自定义工具双向转换 | 已修复（自定义工具定义、历史、响应与流式事件双向保留） |
| 91 | 12-13 | [464c5899](https://github.com/QuantumNous/new-api/commit/464c589982263194e1cd1a80d375861707abbc5c) | 计费 | 低额度通知按实际结算后的余额判断 | 已修复（按主库实际余额判断，去重标记有效期内只提醒一次，充值、签到、邀请转入、兑换、人工加款和退款达到阈值后恢复） |
| 92 | 12-13 | [abb94811](https://github.com/QuantumNous/new-api/commit/abb94811a6128699c556f08e9614557f77820f32) | 任务 | 声明豆包草稿对视频协议的依赖 | 已修复 |
| 93 | 12-13 | [8a84f11a](https://github.com/QuantumNous/new-api/commit/8a84f11a2906e57c0412347c8b6ff3072ef23d1a) | 依赖 | 更新 Brotli 至 1.2.7 | 已修复 |
| 94 | 12-13 | [4efdd213](https://github.com/QuantumNous/new-api/commit/4efdd213f195f871e15b2754c4efd0c6c812ab1e) | 依赖 | 更新 Go、Web 和 Electron 依赖并稳定 SQLite 测试 | 维护（未整体升级三个项目的依赖，本次单独验证现有 SQLite 环境） |
| 95 | 12-13 | [233c4de4](https://github.com/QuantumNous/new-api/commit/233c4de4ac0ebba83b2092c1558fd6270f5cc824) | 界面 | 俄语和越南语区分时间与耗时 | 已修复 |
| 96 | 12-13 | [a99e6f9d](https://github.com/QuantumNous/new-api/commit/a99e6f9df903aeb56102285daf7f6843028a1c9f) | 界面 | 保留渠道、用户分组与供应商筛选的原始名称，避免误译 | 已适配（渠道分组已有保护，供应商名称保留原文，本站用户页无此筛选器） |
| 97 | 12-13 | [eb34206a](https://github.com/QuantumNous/new-api/commit/eb34206a16231ab7ba2ad86c1f9390fd446b0ead) | 界面 | 保留价格同步分页并说明控制台选项 | 部分修复（价格同步保留页码和每页行数，第 25 项另行适配缓存价格编辑，未迁移控制台布局） |
| 98 | 12-13 | [d05ada25](https://github.com/QuantumNous/new-api/commit/d05ada256055c95403791fd32c3916fba6cfd6e8) | 选配 | 渠道可选择无输出失败免扣费 | 已适配（渠道额外设置增加无输出失败不扣费，默认关闭。与第 145 项共用结算和日志） |
| 99 | 12-13 | [db1ea6e9](https://github.com/QuantumNous/new-api/commit/db1ea6e9681286687f7ae7956c616fdb4ccbb9d7) | 日志 | 本人用量、RPM 和 TPM 按用户 ID 统计 | 已修复 |
| 100 | 12-13 | [2802c7a9](https://github.com/QuantumNous/new-api/commit/2802c7a9e924d09c6fe3d2551d6ec6f6f8b45ba1) | 运维 | 对外错误与存储诊断隐藏网络细节 | 已修复（过滤连接错误、流式失败事件和已保存的诊断字段，保留业务错误、媒体数据与内部判断） |
| 101 | 12-13 | [f895c2e7](https://github.com/QuantumNous/new-api/commit/f895c2e77b98c7f59f2016d9a478a37183cdd03c) | 转发 | Claude 和 Bedrock 按实际送达输出判断重试与结算 | 已修复（本站 Claude 和 Bedrock 流区分写入失败、仅起始事件和实际输出，部分交付走统一结算） |
| 102 | 12-13 | [1e7d0932](https://github.com/QuantumNous/new-api/commit/1e7d0932f4406ec169a805eb2d8ca2f8201eb4ff) | 账号 | 统一账户邮件的发送条件和外部响应 | 已适配（公开邮件按开关、限流与人机校验受理，投递成功才激活挑战。邮箱绑定保留独立操作证明） |
| 103 | 12-13 | [75bc8dcf](https://github.com/QuantumNous/new-api/commit/75bc8dcf80e506f6b10667a4729bac5037f32a70) | 选配 | AstrLink 导入供应商入口 | 可选功能（外部工具配置导出需要单独定义数据范围与用户确认） |
| 104 | 12-14 | [65e80c79](https://github.com/QuantumNous/new-api/commit/65e80c796ab47c42e0e37a27fddf6bf21c6f6b11) | 异构 | 更新渠道免扣费开关的界面测试 | 不适用（本站使用渠道额外设置，已覆盖保存与回显，未使用上游 Quick options 开关数量断言） |
| 105 | 12-17 | [1ed50703](https://github.com/QuantumNous/new-api/commit/1ed5070315b912e9902e66b4725cefac08ec6dbc) | 任务 | 修复豆包单张参考图和百炼图片模型映射 | 部分修复（豆包单图。本站百炼插件仅提供视频，没有上游图片任务映射入口） |
| 106 | 12-17 | [f45ab1c2](https://github.com/QuantumNous/new-api/commit/f45ab1c2d5ffbf3f7a8ef732a5287767eabef2c2) | 插件 | 任务插件批量查询收集未命中项并支持自定义错误 | 已适配（动态批量查询与当前提交错误，沿用认证前宿主响应） |
| 107 | 12-17 | [dcd91be6](https://github.com/QuantumNous/new-api/commit/dcd91be658dfee3f6c933155c9cd56b668698b58) | 转发 | Chat 转 Responses 接受扁平自定义工具和工具选择 | 已修复（扁平与嵌套输入、选择和名称校验） |
| 108 | 12-17 | [01432535](https://github.com/QuantumNous/new-api/commit/0143253591179419b6a1a374ee8e350018dd6c66) | 插件 | 插件并发、挂起和空闲池上限可配置 | 已适配（同步 Sobek 按引擎限制执行、排队和空闲实例） |

### main 未发版（55 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 109 | 12-19 | [bd900c86](https://github.com/QuantumNous/new-api/commit/bd900c868ca578dbb1316288233fa86cacea929d) | 选配 | Gemini Helium 思考等级 | 已修复 |
| 110 | 12-21 | [712452ff](https://github.com/QuantumNous/new-api/commit/712452ffe007248016bf678228210b73af3f1204) | 转发 | 兼容常用 Base64 变体并将无效媒体输入返回 400 | 已修复（四种编码、400 和渠道归因） |
| 111 | 12-22 | [a301bc17](https://github.com/QuantumNous/new-api/commit/a301bc17decaecce6a2277b7c9a2f793849d5ee0) | 插件 | 百炼语音转写与字段时长限制 | 可选功能（须核对语音转写的文件与时长上限、预扣和实际用量） |
| 112 | 12-22 | [74c0c729](https://github.com/QuantumNous/new-api/commit/74c0c729fb9bd1998ea554d4f953ade3fac6b363) | 任务 | 更新 Vidu 并补水印用例 | 已修复 |
| 113 | 12-22 | [820c4e6b](https://github.com/QuantumNous/new-api/commit/820c4e6bca6cf0418627a114f1bf3b268f71d1b0) | 维护 | 发布前核对插件市场同步 | 维护（本站无对应市场同步发布流程） |
| 114 | 12-22 | [caedc72f](https://github.com/QuantumNous/new-api/commit/caedc72f93b9e2f1fd711b211d8c9215d8ad519d) | 计费 | 订阅额度退款与预扣记录同事务提交 | 已修复 |
| 115 | 12-22 | [0fb8bc03](https://github.com/QuantumNous/new-api/commit/0fb8bc0336a1b4cf98d40c590344d311e7daffd1) | 维护 | Linux amd64 发布构建关闭 CGO 并在无 AVX 环境验证启动 | 维护（本站 Linux amd64 已关闭 CGO，第九阶段在本地用 QEMU Nehalem 模拟启动，未改发布流水线） |
| 116 | 12-22 | [ecb04dee](https://github.com/QuantumNous/new-api/commit/ecb04deef2f03522ab460b5032e616d54710f916) | 计费 | 直接写库时资金与令牌差额共同结算 | 已适配（钱包或订阅和令牌同事务提交。资金始终直写，统计可批量。实时语音按累计目标追加预留，断开只结算差额） |
| 117 | 12-22 | [e1f6cc41](https://github.com/QuantumNous/new-api/commit/e1f6cc414f2c70d138d646f9028116e491ada1d9) | 渠道 | 重建渠道缓存时补齐缺失分组映射 | 已修复 |
| 118 | 12-22 | [7ff301fb](https://github.com/QuantumNous/new-api/commit/7ff301fbe98042020ad0b8b62dee51c45b5eed38) | 账号 | 验证器启用、登录和敏感操作共用一次性动态码逻辑 | 已修复（仅接受服务器当前 30 秒时间段，启用和验证原子消费，同一时间段并发仅一次成功） |
| 119 | 12-22 | [81ccb574](https://github.com/QuantumNous/new-api/commit/81ccb574d0a4b2f2402e8a901564a855d1328d0d) | 计费 | Gemini 原生按最终生成的图像数量结算 | 已适配（新增显式 image_count，原生按成品数结算） |
| 120 | 12-22 | [69b6fd00](https://github.com/QuantumNous/new-api/commit/69b6fd004ef6e0c797f743c9f1bd46fd31763fa1) | 渠道 | 按管理权限返回渠道配置并隐藏短密钥 | 已适配（按本站读、写、操作与敏感权限裁剪响应，统一密钥预览并保留隐藏配置与审计记录） |
| 121 | 12-23 | [fe1d2e19](https://github.com/QuantumNous/new-api/commit/fe1d2e19c1148e2d03d8e1f8855935895a770b56) | 计费 | Gemini 断流时保留已预留图片费用 | 已修复（断流保留预留数量，已交付更多时补差） |
| 122 | 12-23 | [eacc5ef5](https://github.com/QuantumNous/new-api/commit/eacc5ef508b531382dd467b252e5d58c45b81007) | 计费 | 音频按次计价传入实际模型价格 | 已修复 |
| 123 | 12-23 | [cfa2d8fc](https://github.com/QuantumNous/new-api/commit/cfa2d8fc33430fc14babd5072d5d2e871ace283c) | 支付 | 各渠道充值入账统一计算，修复 Creem 金额换算 | 已修复（五个网关与人工补单共用事务。旧 Creem 使用原始额度，不再二次换算） |
| 124 | 12-23 | [48b80d5d](https://github.com/QuantumNous/new-api/commit/48b80d5d8f5b2e35078aeed47ab73275863b48d0) | 转发 | 非透传 Gemini 规范化内联 Base64 | 已修复（非透传 Gemini 内联媒体规范化） |
| 125 | 12-23 | [850ada42](https://github.com/QuantumNous/new-api/commit/850ada42c0aca2285a00153a76ee152a87c2affc) | 计费 | 钱包直接预扣按数据库余额判断并处理缓存竞态 | 已修复（预扣以主库余额和令牌条件更新为准，覆盖并发竞争、Redis 不可用、过期快照与到账后回填） |
| 126 | 12-23 | [8ee27c64](https://github.com/QuantumNous/new-api/commit/8ee27c64a8dcabe08f591b20249bdb7ad4874130) | 插件 | 插件内联媒体规范化及实例级读取限制 | 不适用（请求插件对常见内联媒体字段做遮罩，未开放附件读取或实例级读取授权） |
| 127 | 12-23 | [8f7a9d3f](https://github.com/QuantumNous/new-api/commit/8f7a9d3f3ad32af906f6359849ffb1b58926e509) | 运维 | 退出前写回待处理批量账务变更 | 已适配（余额变动不再排队，退出前等待请求及任务收尾后写回用量统计） |
| 128 | 12-23 | [ad1988f7](https://github.com/QuantumNous/new-api/commit/ad1988f70283bc7893d3d69147a789177ac8a55a) | 支付 | Stripe 已支付订单可重试履约并防重复入账 | 已修复（已付款回调查询或履约异常返回 503，重投和补单不重复入账或开通订阅） |
| 129 | 12-23 | [9e6e9e77](https://github.com/QuantumNous/new-api/commit/9e6e9e77ea40a2e61a12aab0e96ebd460d3a73cc) | 选配 | Claude Opus 和 Sonnet 5.6 思考能力 | 已适配（Opus 与 Sonnet 5.6 默认强度、禁用回退及跨协议转换。本站 DTO 无 block_binding） |
| 130 | 12-23 | [96fbc6bb](https://github.com/QuantumNous/new-api/commit/96fbc6bb1aac76bfc5677e59088afd33668bdbf8) | 插件 | 请求插件共享模型匹配并支持正则 | 已适配（复用高级自定义的精确名及 `re:` 规则，匹配原模型名与基础名） |
| 131 | 12-23 | [7a6baa0c](https://github.com/QuantumNous/new-api/commit/7a6baa0cba5becf8c76ab0352ee3ade0086570d0) | 界面 | 用户抽屉的订阅表格保持宽度 | 已修复 |
| 132 | 12-23 | [1e4ca0b2](https://github.com/QuantumNous/new-api/commit/1e4ca0b24e2972a2c53047923d12b58dcc2c0563) | 维护 | 登录流程过期测试使用保留期常量 | 维护（仅调整上游登录流程的测试样本时间） |
| 133 | 12-23 | [159636f1](https://github.com/QuantumNous/new-api/commit/159636f1da5191f1ee8e2fea1f051d1557097555) | 任务 | Google Veo 使用 sampleCount 传视频数量 | 已修复 |
| 134 | 12-23 | [e45011db](https://github.com/QuantumNous/new-api/commit/e45011db171a61ca6e83926cb47c88f86016d36f) | 选配 | 令牌分组允许恢复为跟随用户分组 | 已修复 |
| 135 | 12-23 | [73d610e3](https://github.com/QuantumNous/new-api/commit/73d610e319117529c33c7f3c751cb878591183b3) | 支付 | 保留结账与手工履约的精确充值数量 | 已适配（固化整数到账额度，小数购买量单独保存，旧记录按原网关规则处理） |
| 136 | 12-23 | [ba83a025](https://github.com/QuantumNous/new-api/commit/ba83a025c253a3d213ff355591094857a140983d) | 支付 | Stripe 结账使用实际折扣与数量 | 已修复（Stripe 结账按分组、折扣和数量计算，核对币种最小单位及会话小计） |
| 137 | 12-23 | [eeed74f5](https://github.com/QuantumNous/new-api/commit/eeed74f5f06ab150c11d6b69f034a904b857b692) | 运维 | Compose 增加三分钟优雅停机期 | 已修复 |
| 138 | 12-23 | [e608ed09](https://github.com/QuantumNous/new-api/commit/e608ed091293e2a3871a91fafc05de06fe127527) | 支付 | Pancake 查询订单暂时失败时触发回调重试 | 已修复（Pancake 充值和订阅查询故障返回 503，履约失败返回 500，订单不符不发放） |
| 139 | 12-23 | [97eef98d](https://github.com/QuantumNous/new-api/commit/97eef98d8faba96203a11c0f8ac6be4bb1ac5c51) | 计费 | Responses 按工具用量统计搜索次数 | 已修复（精确计数、动作过滤与上限） |
| 140 | 12-23 | [b373c5fe](https://github.com/QuantumNous/new-api/commit/b373c5feed4867f920b82c325d2a5cbe8bea603e) | 计费 | Imagen 和即梦按交付图片数结算 | 已修复（过滤空图与双表示，按有效数量调整） |
| 141 | 12-24 | [bce0802e](https://github.com/QuantumNous/new-api/commit/bce0802e6b02de1c062065ae7a0284d184977898) | 计费 | 统一 Responses JSON 和 SSE 搜索计数 | 已修复（原生 JSON 和 SSE 共用计数及 Azure 分支） |
| 142 | 12-24 | [11976406](https://github.com/QuantumNous/new-api/commit/11976406b1851d6738819a501d01deb458555499) | 支付 | 统一多种支付提供方的报价和下单金额 | 已适配（按网关共用询价和下单计算，保留原响应并附带预计到账额度和已知币种，钱包丢弃过期报价） |
| 143 | 12-24 | [3ed5604e](https://github.com/QuantumNous/new-api/commit/3ed5604e31c6f1275f904b11a0fb4f4cf76a9024) | 运维 | 隔离批量写入失败并在关闭前写回 | 已适配（用量和次数按行提交，已回滚行回队，提交结果不明告警对账，关闭时重试可确定回滚的行） |
| 144 | 12-24 | [bd43861a](https://github.com/QuantumNous/new-api/commit/bd43861af9771240c5a09d288f9306a276a152d5) | 选配 | 新增 OpenCode 渠道 | 可选功能（新渠道需独立接入端点、请求转换、模型发现和计价规则） |
| 145 | 12-24 | [d59561fd](https://github.com/QuantumNous/new-api/commit/d59561fd6c62ca09f014fd2ac44639be5fe28762) | 计费 | 结合上游用量与输出结果结算失败请求 | 已适配（在转换前保留实际用量、输出与工具信息，最终失败沿用本站重试和结算流程。无独立 Responses WebSocket 入口） |
| 146 | 12-25 | [cf85b18b](https://github.com/QuantumNous/new-api/commit/cf85b18b46a8a1316c51649bc331fa8ec76d8700) | 运维 | 限制看板关闭等待时间并取消未完成写入 | 已修复（统计与看板共享 30 秒退出写入预算，取消周期写入，超时停止等待并报告） |
| 147 | 12-25 | [370cdc90](https://github.com/QuantumNous/new-api/commit/370cdc90939cbd6b2e4d30fd525c33a4abb0cba5) | 转发 | OpenAI 转 Claude 流只发一次 message_start | 已修复 |
| 148 | 12-25 | [26f9a1c8](https://github.com/QuantumNous/new-api/commit/26f9a1c801bee66defd49d7085f7bb24003088f1) | 运行库 | 升级 moejs 和 moego 到新预览版 | 已适配（采用快照中的 moego v0.1.0-alpha.6，本站插件保留 Sobek） |
| 149 | 12-25 | [4ad62ad8](https://github.com/QuantumNous/new-api/commit/4ad62ad84f00b8cefd7634b31d5367b698616291) | 转发 | 修复 Chat 转 Messages 流事件和历史工具调用 | 已修复（多内容块、工具历史与并行流顺序） |
| 150 | 12-25 | [faad5a13](https://github.com/QuantumNous/new-api/commit/faad5a136a8d7a7dbc425486b8252326f62d52d2) | 转发 | Responses 流正确传播上游错误 | 已适配（Responses 流式与缓冲、Chat 互转识别失败和取消。保留可用用量，过滤原始错误，不伪造成功终帧） |
| 151 | 12-25 | [dea1ad31](https://github.com/QuantumNous/new-api/commit/dea1ad3149ca7293d65166fe16627d4d20762059) | 转发 | Responses 推理内容避免重复写入 Chat 正文 | 已修复 |
| 152 | 12-25 | [9cf7a50d](https://github.com/QuantumNous/new-api/commit/9cf7a50d0db5fb53acb5bd87df279ebe0ba239b5) | 转发 | 补齐 Responses 缓冲终帧的正文与工具调用 | 已修复（终帧补全与重复、冲突和取消处理） |
| 153 | 12-25 | [2f085577](https://github.com/QuantumNous/new-api/commit/2f085577c1ce238fc66c837964a69154418e0e8f) | 转发 | 保留 Claude 多段思考并在明确结束时补停止原因 | 已修复（思考保序与明确停止信号） |
| 154 | 12-25 | [6190ceaf](https://github.com/QuantumNous/new-api/commit/6190ceaf7a416f2cec75080843810af9d0e629f8) | 转发 | 限制 OpenRouter 上的 Claude 缓存标记 | 已适配（结合第 158 项按 OpenRouter 方言处理） |
| 155 | 12-25 | [7c2758ea](https://github.com/QuantumNous/new-api/commit/7c2758eadae0e335c3aa88d21e9cdff81a80393e) | 转发 | 修正 Responses 转 Chat 的 JSON Schema 层级 | 已修复 |
| 156 | 12-25 | [9f90e336](https://github.com/QuantumNous/new-api/commit/9f90e336892c37fa7b7db89b0f1fdad48eb3a207) | 维护 | 跳过不相关前端检查并行分片测试 | 维护（未改变本站 CI 的触发条件和分片策略） |
| 157 | 12-26 | [39be81d5](https://github.com/QuantumNous/new-api/commit/39be81d536131002a69e21e3aba77058f9eaa34a) | 转发 | 校验 Claude 工具结束并保留 Responses 流结果 | 已适配（工具完整性、HTTP 流终态与用量，本站无独立 Responses WebSocket） |
| 158 | 12-26 | [d95323c2](https://github.com/QuantumNous/new-api/commit/d95323c269f022b0a9c054d28b8560ac601783b4) | 转发 | OpenRouter Chat 保留 Messages 缓存提示 | 已修复（多模型显式提示保留，未标记的系统文本沿用原形态） |
| 159 | 12-26 | [6dc37c48](https://github.com/QuantumNous/new-api/commit/6dc37c4824eac38c146e287104517a61d866a8a5) | 转发 | OpenAI Chat 转换保留 Claude 缓存控制 | 已修复（工具、系统与消息共享四个位置） |
| 160 | 12-26 | [d95c0565](https://github.com/QuantumNous/new-api/commit/d95c05659af6cd1e4d568bc73cccc5dbe80a85f3) | 转发 | 跨 OpenAI 协议保留缓存控制 | 已修复（双向转换、前缀顺序和不可转换请求校验） |
| 161 | 12-26 | [78a63db1](https://github.com/QuantumNous/new-api/commit/78a63db1d35e0cbd31213652ad813648042a7f81) | 转发 | Responses 显式缓存边界映射到原生 Claude | 已适配（仅原生 Claude，工具文本上提，不扩展工具媒体读取） |
| 162 | 12-26 | [b0bd33ed](https://github.com/QuantumNous/new-api/commit/b0bd33edb82056855be8c22e3ff70795498cbc51) | 转发 | Messages 缓存边界映射到支持的 OpenAI 端点 | 已适配（按映射后模型与端点转换，工具图片重排诊断） |
| 163 | 12-26 | [6a39352e](https://github.com/QuantumNous/new-api/commit/6a39352e3877376fc2b833503d34a0217c18b3e4) | 选配 | 从 Claude 会话派生 OpenAI 提示缓存键，可选启用 | 可选功能（从会话派生提示缓存键会改变跨请求关联，未启用，需独立验证用户与渠道隔离） |

## 验证记录

### 第十三阶段验证记录

2026-12-27 使用 Go 1.26.6。主模块 43 个含测试的包、静态检查、构建及 7 个包的定向竞态测试通过。前端 5 个变更文件的格式和静态检查、类型检查、143 个文件共 1413 项测试和生产构建通过。协议 Schema、5 组路由声明样例及类型声明校验通过。提取上述示例，用 `CompilePlugin` 和 `CallIsolated` 验证普通响应、沙箱事件及结束状态。

```sh
go test -p 4 ./... -count=1
go vet -p 4 ./...
go build -p 4 ./...
GOMAXPROCS=4 go test -race -p 2 ./pkg/jsplugin ./middleware ./relay ./relay/channel/advancedcustom ./relay/channel ./relay/helper ./controller -run 'TestProvider|TestRequestPlugin|TestAdaptor|TestFetch.*AdvancedCustom|TestStreamScanner|TestSetupContextForSelectedChannel|TestDoRequestReturnsUpstreamRedirect' -count=1
(cd web && bun run typecheck && bun run test --maxWorkers=4 && bun run build)
python3 -m json.tool docs/plugin-api/v1.schema.json >/dev/null
web/node_modules/.bin/tsgo --ignoreConfig --noEmit --target es2022 docs/plugin-api/v1.d.ts
```

覆盖加载和路由开关、普通响应与上游失败、Chat 与 Messages 组合、Messages、Responses 和 Gemini 原生流式输出及用量、跨协议用量、模型列表与新建预览、流事件过滤和多条输出、首批前报错、中途异常与部分用量、聚合、状态与输出上限、客户端取消、截断与 AWS 校验失败。使用本地模拟上游与管道，未在生产环境联调，未改数据库行为或 relaykit。

### 第十二阶段验证记录

2026-12-27 使用 Go 1.26.6。主模块 43 个含测试的包、静态检查、构建及定向竞态均通过。前端 19 个变更文件的静态检查、类型检查、143 个文件共 1412 项测试和生产构建通过。七种语言各新增 28 项，翻译同步通过。

```sh
go test -p 4 ./... -count=1
go vet -p 4 ./...
go build -p 4 ./...
# 下两条命令仅在隔离测试库设置 TEST_MYSQL_DSN 和 TEST_POSTGRES_DSN 后执行，测试会清理系统任务并写入插件和渠道。
go test -p 4 ./model ./controller -run 'Test.*(TaskPlugin|SystemTaskDatabaseCompatibility)' -count=1 -v
GOMAXPROCS=4 go test -race -p 2 ./controller ./model -run 'Test.*(TaskPlugin|Marketplace|SystemTaskDatabaseCompatibility)' -count=1
(cd web && bun run typecheck && bun run test --maxWorkers=4 && bun run build)
(cd web && bun run i18n:sync)
```

SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 均执行并通过「市场安装与历史版本切换」。覆盖首装、当前状态改变、复用同一版本、同版本不同源码回滚、历史切换及删除保护。控制器验证来源、脚本身份、启用、路由冲突和本节点注册。前端模拟索引和下载，验证筛选范围、撤回、摘要、版本复核、部分失败及重试。未改数据库结构、独立日志库或 relaykit。未在真实市场安装插件，未进行生产或多机联调。

### 第十一阶段验证记录

2026-12-27 使用 Go 1.26.6。主模块 43 个含测试的包、relaykit 独立模块 10 个含测试的包、构建、静态检查及定向竞态通过。前端变更文件的静态检查、类型检查、142 个测试文件共 1400 项测试及生产构建通过。七种语言各补齐 23 项。

```sh
go test -p 4 ./... -count=1
go vet -p 4 ./...
go build -p 4 ./...
GOMAXPROCS=4 go test -race -p 2 ./relay ./pkg/jsplugin ./model ./controller -run 'TestRequestPlugin|TestProviderPlugin|TestSystemTaskDatabaseCompatibility' -count=1
(cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1)
# 只在隔离测试库设置 TEST_MYSQL_DSN 和 TEST_POSTGRES_DSN，测试会清空系统任务表并写入插件及渠道数据。
go test -p 4 ./model -run '^TestSystemTaskDatabaseCompatibility$' -count=1 -v
(cd web && bun run typecheck && bun run test --maxWorkers=4 && bun run build)
(cd web && bun run i18n:sync)
```

SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 实例均通过。覆盖插件源码与实例保存、拒绝扩大范围、从主库重载、渠道路由及实例绑定持久化。使用现有表，无结构迁移，未改独立日志库。本地 HTTP 测试上游验证路由开关、请求体、业务头、静态认证及模型列表。另覆盖权限和配置可见性、阶段顺序、显式拒绝和异常处理。本阶段未做生产流量或多机联调。

### 第十阶段验证记录

2026-12-27 使用 Go 1.26.6。主模块 43 个含测试的包、构建、静态检查、定向竞态、前端类型检查和构建通过。前端全量 142 个测试文件的 1399 项全部通过。七种语言的新增条目完整。主库复用既有表，无结构迁移，未改独立日志库或 relaykit。

```sh
go test -p 4 ./... -count=1
go vet -p 4 ./...
go build -p 4 ./...
go test -race -p 3 -count=1 -run 'Test(NodeSync|SystemTaskDatabaseCompatibility|CustomProviderReload|Telegram)' ./model ./service ./router ./oauth
# 只在隔离测试库设置 TEST_MYSQL_DSN 和 TEST_POSTGRES_DSN，测试会清空系统任务表。
go test ./model -count=1 -v -run '^TestSystemTaskDatabaseCompatibility$'
(cd web && bun run typecheck && bun run test --maxWorkers=4 && bun run build)
(cd web && bun run i18n:sync)
```

- SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 均通过。复核跨批删除、边界、保留最新版本、无效配置、取消及幂等，验证 OAuth 版本写入失败时配置及绑定一起回滚，过期编辑不能重新创建已删除的提供商。未在最低支持版本或生产库执行。
- Docker 禁用外部网络，以两个独立网关进程共享临时 SQLite，一主一从，未启用 Redis。首次清理成功。测试向临时库写入保留期及对应 `sync_options` 记录，两节点均拒绝无效值，改为 7 天后各自重试成功，主节点记录两份确认。未使用生产流量或真实 OAuth 提供商。版本读取期间再写入、节点失联、未上报和无在线节点另有自动化用例。

### 第九阶段验证记录

2026-12-27 使用 Go 1.26.6。主模块构建和 43 个有测试的包、独立 relaykit 构建和 10 个有测试的包、9 个包的定向竞态检查全部通过。模拟上游核对图片透传原始字节和不合规请求零发送，未访问真实供应商。

```sh
export GOMAXPROCS=4
go build -p 2 ./...
go test -p 2 ./... -count=1
(cd relaykit && GOWORK=off go build ./... && GOWORK=off go test -p 3 ./... -count=1)
go test -race -p 2 ./common ./middleware ./relay ./relay/helper ./relay/common ./relay/channel ./service ./oauth ./pkg/billingexpr -run 'Body|Multipart|JSONModel|Borrowed|ChannelAffinity|RequestDeepCopy|GetAndValid|ImageCount|BillingExpr|RegexReplace|Upstream|AccessDeniedMessage|BillingRequestDependencies' -count=1
```

真实 SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 的新旧 JSON、空值、健康样本、固定价结算和系统任务用例均通过。三库同库与分库日志及独立 ClickHouse 24.8.14.39 的管理员成本统计共七组通过。审计库矩阵通过。JSON 往返用例在隔离表上两次运行 AutoMigrate，生产表结构与迁移代码无改动。以下命令仅用于隔离测试库，预先设置 `TEST_MYSQL_DSN`、`TEST_POSTGRES_DSN`、`TEST_CLICKHOUSE_DSN`。

```sh
export GOMAXPROCS=4
export TEST_FIXED_MYSQL_DSN="$TEST_MYSQL_DSN" TEST_FIXED_POSTGRES_DSN="$TEST_POSTGRES_DSN"
go test -p 1 ./model ./controller ./service -run '^(TestJSONColumn.*|TestChannelErrorHealthDatabaseMatrix|TestFixedPriceBillingDatabaseMatrix|TestSystemTaskDatabaseCompatibility|TestRoutingKeyHealthSamplePersistenceDatabaseMatrix)$' -count=1 -v
export AUDIT_MYSQL_DSN="$TEST_MYSQL_DSN" AUDIT_POSTGRES_DSN="$TEST_POSTGRES_DSN" AUDIT_CLICKHOUSE_DSN="$TEST_CLICKHOUSE_DSN"
d=$(mktemp -d)
go test -c -o "$d/controller.test" ./controller
(
  cd controller || exit 1
  for dialect in sqlite mysql postgres
  do
    for separate in 0 1
    do
      TEST_MANAGE_USER_DIALECT=$dialect TEST_MANAGE_USER_SEPARATE_LOG_DB=$separate "$d/controller.test" -test.run '^TestAdminUpstreamCostStats$' -test.v
    done
  done
  TEST_MANAGE_USER_CLICKHOUSE=1 "$d/controller.test" -test.run '^TestAdminUpstreamCostStats$' -test.v
  "$d/controller.test" -test.run '^TestAuditDatabaseMatrix$' -test.v
)
```

Linux amd64 无 CGO 构建在 QEMU 10.2.1 的 Nehalem CPU 模型下启动、JSON 与正则定向用例及本机 purego 用例均通过。未使用无 AVX 物理主机。复现时将 `qemu` 指向本机的 qemu-x86_64。

```sh
(
  export CGO_ENABLED=0 GOAMD64=v1 GOMAXPROCS=3
  d=$(mktemp -d)
  qemu=$(command -v qemu-x86_64)
  go build -p 3 -o "$d/nexustok" .
  "$qemu" -cpu Nehalem "$d/nexustok" --version
  go test -p 2 -exec "$qemu -cpu Nehalem" ./common ./relay/common ./middleware -run 'HostJSONCodecConformance|JSONModelRouting|ReusableJSONBody|RegexReplace' -count=1
  go test -tags purego -p 2 ./common ./relay/common -run 'HostJSONCodecConformance|RegexReplace' -count=1
)
```

### 2026-12-27 专项回归环境

最终回归包含十个专项功能以及[并发注销测试库配置](https://github.com/c1cadaBob/NexusTok/commit/cc7ada74fdca008d947f92cdf876569150cc6c5d)和[调额测试同步点](https://github.com/c1cadaBob/NexusTok/commit/bbeb23cefab1a85ace82bb42a8b1f3dea51a31fd)两次测试修正。使用真实 SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 隔离库，无生产结构变更。支付和并发调额使用同类型独立日志库。MySQL 和 PostgreSQL 的连接通过本机临时测试环境提供。

| 检查 | 结果 |
| --- | --- |
| 主模块 | `go mod verify`、`GOMAXPROCS=4 go test -p 1 ./... -count=1`、`GOMAXPROCS=4 go build -o "$td/gateway-final" .` 通过，43 个带测试的包通过。构建目标位于临时目录 |
| 独立模块 | `cd relaykit && GOWORK=off go build ./... && GOWORK=off GOMAXPROCS=4 go test -p 3 ./... -count=1` 通过，10 个带测试的包通过 |
| 插件 | `GOMAXPROCS=4 go test -race -p 2 ./pkg/jsplugin -run '^TestEngine' -count=1` 通过。三库各运行一次原生动态路由测试，覆盖可见范围、缺失项与结构化错误 |
| 前端 | 在 `web/` 执行 `bun run test --maxWorkers=3`，139 个文件共 1,386 项全部通过。`bun run i18n:sync`、`bun run typecheck`、`bun run build` 通过。22 个变更的 TypeScript 文件通过 oxlint 和 oxfmt 检查。七种语言的键及变更词条占位符一致 |
| 易支付 | 三库各通过 9 个顶层测试，命令见 [P0-1](#p0-1-易支付签名与商户校验)。验签和履约使用隔离环境，未对真实商户下单。安全控制及保留边界见[认证与授权](architecture/authentication-and-authorization.md#2026-12-27-易支付签名和商户校验) |

任务动态查询的仓库用例默认使用 SQLite。三库验证时用临时 Go overlay 将测试建库替换成项目已有的 `newAuditTestDatabase` 并设置对应数据库类型，未改业务代码或断言。对每种数据库执行 `TEST_MANAGE_USER_DIALECT=$d GOMAXPROCS=4 go test -overlay="$td/query.json" -p 1 ./middleware -run '^TestNativeTaskRouteQueryAndStructuredError$' -count=1 -v`。其中 `$td` 为本轮临时目录，覆盖文件不随仓库发布。仓库内可直接运行同一测试的默认 SQLite 版本。

并发注销使用 `TEST_SECURITY_DIALECT=$d GOMAXPROCS=4 go test -p 1 ./controller -run '^TestSecurityAccountDeletionConcurrentRequestsHaveOneWinner$' -count=$runs -v`。下文的三种数据库依次对应 `sqlite`、`mysql`、`postgres`，注销测试重复次数依次为 10、1、1。

**变更前** 控制器隔离测试库使用裸 SQLite 路径，同一验证凭据的两次并发注销可能同时失败，重跑十次中两次出现 SQLITE_BUSY。

**变更后** 测试库沿用 common.SQLitePath 的 30 秒 busy_timeout、WAL、立即写事务。SQLite 连续十次、MySQL 和 PostgreSQL 各一次均只有一次注销成功，并验证删除标记和会话版本。生产连接配置、身份验证和注销逻辑未修改。

**2026-12-27 并发调额测试** 变更前，两次调额在事务内等待对方开始查询，SQLite 的立即写锁会阻止第二次请求进入该同步点。变更后，两个请求在事务前同时放行，三库均要求两次成功、快照首尾连续，余额从 1,000 分别增加 10 和 20 后为 1,030。未修改生产调额或数据库连接逻辑。

使用 SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 和各自独立的日志库，分别执行 `TEST_MANAGE_USER_DIALECT=<sqlite|mysql|postgres> TEST_MANAGE_USER_SEPARATE_LOG_DB=1 GOMAXPROCS=4 go test -p 1 ./controller -run '^TestManageUserQuotaConcurrentSnapshots$' -count=3 -timeout=90s -v`，九次全部通过。

### 第六阶段验证记录

2026-12-27，核对代码提交 [6efefe5c](https://github.com/c1cadaBob/NexusTok/commit/6efefe5c92530a59a15a13a4e82128900583a0d0)。本阶段仅修改首次选渠状态判定、相关错误处理与架构文档，没有修改数据库结构、独立日志库、前端或独立 <code>relaykit</code> 模块。

| 验证范围 | 实测结果 |
| --- | --- |
| 主库路由状态矩阵 | SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 均通过，无跳过。每库测试缓存开启和关闭，各覆盖 26 种用例，共 156 项。包括普通能力、平台映射、分组权限、自动分组、禁用渠道、密钥健康、额度耗尽、路径过滤、游乐场、Gemini 路径、查询故障后回退和请求 ID。 |
| 后端定向回归 | <code>middleware</code>、<code>service</code>、<code>model</code>、<code>i18n</code>、<code>router</code> 定向测试通过。任务插件额外覆盖模型未配置 404 和暂不可用 503，并确认错误码隔离。 |
| 主模块全量回归 | Go 1.26.6，<code>go test -p 1 ./... -count=1</code> 通过，43 个有测试的包通过，39 个包没有测试文件。 |
| 主程序构建 | <code>go build -o "$t/gateway" .</code> 通过。未执行独立 <code>relaykit</code>、前端或数据库迁移验证，因为本阶段未改动对应代码或结构。 |

**复测命令**

主模块最终全量验证执行以下命令。主程序输出写入临时目录。

```bash
export GOMAXPROCS=4
go test -p 1 ./... -count=1
go build -o "$t/gateway" .
```

主库矩阵在 SQLite 临时库及隔离的 MySQL、PostgreSQL 测试库运行。后两者通过 <code>TEST_MYSQL_DSN</code> 和 <code>TEST_POSTGRES_DSN</code> 环境变量指定。连接地址为回环临时实例，不含生产数据库。专项命令如下。

```bash
export GOMAXPROCS=4
go test -p 1 ./controller -run '^TestDistributeModelAvailability$' -v -count=1
go test -p 2 ./middleware ./service ./model ./i18n ./router -count=1
go test -p 1 ./middleware -run 'Test(TaskPluginModelRouteErrors|PrepareTaskPluginStaticQueryHidesTaskExistenceAndSanitizesErrors|RespondTaskPluginErrorNeverExposesInternalDetails|NoAvailableChannelMessageNamesClaimingTaskPlugin)' -count=1 -v
```

### 第五阶段验证记录

2026-12-27，核对至本站 [86fb8e9c](https://github.com/c1cadaBob/NexusTok/commit/86fb8e9c1194f50b29d8dfba875e7ce162b68daa)。变更前核对了私有渠道下载被公共抓取策略阻断、请求与诊断错误内容不一致的问题。变更后在 Go 1.26.6、Bun 1.3.14 和 Vitest 4.1.11 环境中复测。沿用 12 月 26 日的上游快照。

| 验证范围 | 实测结果 |
| --- | --- |
| 媒体下载 | 通过。内置 Google 插件 1.0.3 与本地 HTTP、HTTPS、代理测试服务覆盖视频和产物入口、GET 与 HEAD、Range、条件头、同源跳转、跨源拒绝、旧地址、无凭据回退和证书校验。没有访问生产渠道 |
| 错误与任务 | 通过。覆盖 OpenAI、Claude、Responses 两类失败事件、异常前后已写入状态、任务 429、嵌套连接信息、业务错误和大整数保留。回归时发现 Sora 失败任务的正常媒体 URL 被误删，收窄过滤范围后原用例通过 |
| 主库 | SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 均通过。覆盖错误翻译、行查询、活动任务幂等、迁移稳定性、审计空库与升级、密钥健康、未完成任务与失败任务写入和读取 |
| 独立日志库 | SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 和 ClickHouse 24.8.14.39 的使用日志可见范围及管理员成本统计通过。另验证独立 MySQL、PostgreSQL 和 ClickHouse 的审计新建与升级。ClickHouse 24.8 连接启用 `allow_experimental_json_type=1`。本阶段未改表结构 |
| 构建和回归 | 主程序构建和主模块 43 个有测试的包通过。独立 `relaykit` 构建和 10 个有测试的包通过。前端类型检查与使用日志 16 个测试文件共 179 项通过，测试环境有 `scrollTo` 未实现提示 |

**复测命令**

以下主模块全量测试不注入外部数据库配置。真实数据库验证单独执行。主程序输出位置使用临时目录。

```bash
t="$(mktemp -d)"
export GOMAXPROCS=4
go test -p 2 ./controller ./middleware ./relay/channel/task/jsplugin -run 'TaskMedia|PrivateChannelMedia|Artifact|VideoProxy|ContentRequest|TestTaskAdaptorPreservesSoraVideoResponseFields' -count=1
go test ./controller -run 'Test(PublicConnectionErrors|DiagnosticFailureResponses|DiscoveryAndWeChatFailureMessages|DiagnosticLogVisibility|FailedTaskDiagnostics|PrivateChannelMedia)' -count=1
go test -p 1 ./... -count=1
(cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1)
go build -o "$t/gateway" .
(cd web && bun run typecheck && bunx vitest run --maxWorkers=3 src/features/usage-logs)
```

`$t` 为临时工作目录。数据库命令在单独环境运行，使用隔离测试库的 `TEST_MYSQL_DSN`、`TEST_POSTGRES_DSN`、`TEST_CLICKHOUSE_DSN` 与相应的 `AUDIT_MYSQL_DSN`、`AUDIT_POSTGRES_DSN`、`AUDIT_CLICKHOUSE_DSN`。SQLite 使用临时文件。下列数据库专项测试无跳过。

```bash
export GOMAXPROCS=4
go test -p 1 ./model ./controller -count=1 -run 'Test(SanitizeDBError|GormLogger|MigrationSchemaStability|SystemTaskDatabaseCompatibility|AuditDatabaseMatrix|IndependentAuditLogStores|RoutingKeyHealthSamplePersistenceDatabaseMatrix)' -v
go test -p 1 ./controller -run 'Test(ChannelErrorHealthDatabaseMatrix|UnfinishedTaskQueriesDatabaseMatrix)' -count=1 -v
for d in sqlite mysql postgres; do
  TEST_MANAGE_USER_DIALECT="$d" TEST_MANAGE_USER_SEPARATE_LOG_DB=1 go test ./controller -run 'Test(DiagnosticLogVisibility|AdminUpstreamCostStats|FailedTaskDiagnostics)' -count=1 -v
done
TEST_MANAGE_USER_CLICKHOUSE=1 go test ./controller -run 'Test(DiagnosticLogVisibility|AdminUpstreamCostStats)' -count=1 -v
```

**安全参考和验证边界**

- 参考 [OWASP ASVS 5.0.0](https://github.com/OWASP/ASVS/tree/v5.0.0/5.0/en) 的服务端请求目标校验 V1.3.6、敏感日志 V16.2.5 和异常响应 V16.5.1。核对 OWASP 的[认证](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)、[会话](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)、[OAuth 2.0](https://cheatsheetseries.owasp.org/cheatsheets/OAuth2_Cheat_Sheet.html)、[服务端请求防护](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html)、[日志](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html)和[错误处理](https://cheatsheetseries.owasp.org/cheatsheets/Error_Handling_Cheat_Sheet.html)指南。
- 使用本地测试服务验证微信和 OIDC Discovery 失败消息，未改变认证协议、会话和管理权限。使用日志验证覆盖个人、令牌、管理员和超级管理员视图，未增加 CSV 导出。生产环境宜关闭调试，`DEBUG=true` 仍可能记录原始 SQL 参数、驱动错误与上游正文。覆盖范围限于已识别的错误类型和字段，无法保证任意第三方自由文本均被识别。本次未做全站合规评估。

### 第四阶段验证记录

2026-12-26，核对至本站 [4e38c8bf](https://github.com/c1cadaBob/NexusTok/commit/4e38c8bfe3ba52fe4bbd8c7dfae3a4aba8736a19)。变更前核对了已删除账号状态码不符、动态码重复使用和路由表单要求隐藏字段。变更后按下列组合复测。使用 Go 1.26.6、Bun 1.3.14 和 Vitest 4.1.11。邮件、Turnstile 和 Redis 使用本地测试服务或替身，未连接生产邮箱、真实 Cloudflare 或生产数据。

| 验证范围 | 实测结果 |
| --- | --- |
| 账号 | SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 各通过 14 个顶层测试。覆盖缓存开关、删除、禁用、存储故障、并发消费、启用回滚、备用码、会话轮换、邮箱大小写及加号、投递失败、新旧凭据、过期、尝试上限与账号变更 |
| 主库迁移 | 每种数据库都从 v0.2.11 和空库分别初始化，再用新版各启动两次。12 次复核通过，检查历史双因素记录、失败次数、用户和软删除索引、唯一约束及新字段默认值。未更改日志表结构 |
| 渠道与审计 | 三种主库分别搭配同库、同引擎独立日志库、ClickHouse 24.8.14.39，各组 13 个顶层测试通过。三种主库另配 ClickHouse 25.8.4.13 均通过渠道读写和真实审计回读，共 12 种组合。检查未授权、只读、普通管理、敏感写入、Root、脱敏搜索、空密钥保存、插件权限、模型增删、陈旧更新及配置保留 |
| 审计存储 | 同库与独立日志库测试覆盖新库、旧表、重复启动、历史原生 JSON 与 24.8 封装记录混合读取、大整数、布尔值、日期样式字符串、引号、角色过滤和 TTL 隔离。首次验证 24.8 时发现原生写入与查询选项不兼容，修正后两个 ClickHouse 版本均通过 |
| 构建和测试 | 主模块 43 个有测试的包通过，后端构建与控制器、中间件定向竞态检查通过。前端 138 个文件 1,375 项通过，类型检查、生产构建和 30 个变更文件的 Oxlint 检查通过。首次全量运行中登录测试模拟接口失效，审计页面另有一次查询失败。修正前者后，两个文件 32 项单独复测及全量重跑均通过。Oxfmt 标出两个渠道文件，经与 23390fdf 的格式化差异逐行比对，均为已有排版，保留原样 |

**账号、渠道和日志库复现命令**

在仓库根目录运行。仅使用本机回环测试实例，连接变量指向允许创建临时数据库的隔离环境。分别用两个 ClickHouse 版本执行相应步骤，24.8 的连接参数包含 `allow_experimental_json_type=1`。测试数据库与容器在验证后统一清理。

```bash
set -e
(
  : "${TEST_MYSQL_DSN:?}" "${TEST_POSTGRES_DSN:?}" "${TEST_CLICKHOUSE_DSN:?}"
  export AUDIT_MYSQL_DSN="$TEST_MYSQL_DSN" AUDIT_POSTGRES_DSN="$TEST_POSTGRES_DSN"
  export AUDIT_CLICKHOUSE_DSN="$TEST_CLICKHOUSE_DSN"
  account='TestTokenOwnerStatus|TestSecurityEnrollmentTwoFAFlowAndSessionRotation|TestSecurityEnrollmentSetupAndEnableRollback|TestSecurityEnrollmentTwoFAFailureAccountingAndStorageErrors|TestSecurityEnrollmentSingleUseTOTP|TestRegistrationCode|TestAccountEmail|TestSecurityAccountEmail|TestSecurityAccountPassword'
  channel='TestChannelReaderResponses|TestChannelKeyPreview|TestChannelHasSensitive|TestChannelFieldsAreClassified|TestClearChannelReadOnly|TestFetchAdvanced|TestFetchModels|TestUpdateChannelTaskPlugin'
  unset TEST_MANAGE_USER_SEPARATE_LOG_DB TEST_MANAGE_USER_CLICKHOUSE
  for db in sqlite mysql postgres
  do
    export TEST_MANAGE_USER_DIALECT="$db" TEST_SECURITY_DIALECT="$db"
    go test ./controller -run "$account" -v -count=1
    go test ./controller -run "$channel" -v -count=1
    TEST_MANAGE_USER_SEPARATE_LOG_DB=1 go test ./controller -run "$channel" -v -count=1
    TEST_MANAGE_USER_CLICKHOUSE=1 go test ./controller -run "$channel" -v -count=1
  done
  go test ./controller -run 'TestAuditDatabaseMatrix|TestIndependentAuditLogStores' -v -count=1
)
# 切换到 25.8 的独立测试连接后执行
(
  : "${TEST_CLICKHOUSE_25_DSN:?}"
  export TEST_CLICKHOUSE_DSN="$TEST_CLICKHOUSE_25_DSN" AUDIT_CLICKHOUSE_DSN="$TEST_CLICKHOUSE_25_DSN"
  export AUDIT_MYSQL_DSN="$TEST_MYSQL_DSN" AUDIT_POSTGRES_DSN="$TEST_POSTGRES_DSN"
  export TEST_MANAGE_USER_CLICKHOUSE=1
  go test ./controller -run 'TestChannelReaderResponses|TestIndependentAuditLogStores' -v -count=1
  for db in sqlite mysql postgres
  do
    TEST_MANAGE_USER_DIALECT="$db" TEST_SECURITY_DIALECT="$db" go test ./controller -run 'TestChannelReaderResponses' -v -count=1
  done
)
```

<details>
<summary>展开查看双因素验证字段迁移复核</summary>

将下面程序保存为仓库外的 `migrate.go`，设置 `MIGRATE_GO` 为其绝对路径。每种服务端数据库各准备两个独立空库，仅在隔离测试环境运行，重复插入相同用户预期会触发唯一约束。

```go
package main

import (
	"fmt"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"os"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	common.IsMasterNode = true
	common.SQLitePath = os.Getenv("FILE")
	must(model.InitDB())
	db := model.DB
	if os.Args[1] == "seed" {
		must(db.Create(&model.TwoFA{UserId: 45, Secret: "test-fixture", IsEnabled: true, FailedAttempts: 2}).Error)
		return
	}
	var row model.TwoFA
	must(db.Where("user_id = ?", 45).First(&row).Error)
	if !row.IsEnabled || row.Secret != "test-fixture" || row.FailedAttempts != 2 || !db.Migrator().HasIndex(&model.TwoFA{}, "UserId") || !db.Migrator().HasIndex(&model.TwoFA{}, "DeletedAt") {
		panic("数据或索引异常")
	}
	var step int64
	must(db.Model(&row).Select("last_used_step").Scan(&step).Error)
	if step != 0 {
		panic("默认值异常")
	}
	if db.Create(&model.TwoFA{UserId: 45, Secret: "test-duplicate"}).Error == nil {
		panic("唯一约束失效")
	}
	fmt.Println("验证成功")
}
```

```bash
set -e
: "${MIGRATE_GO:?}" "${MYSQL_UPGRADE_DSN:?}" "${MYSQL_FRESH_DSN:?}"
: "${PG_UPGRADE_DSN:?}" "${PG_FRESH_DSN:?}"
work=$(mktemp -d)
mkdir "$work/tag"
git archive v0.2.11 | tar -x -C "$work/tag"
(cd "$work/tag" && go build -o "$work/olddb" "$MIGRATE_GO")
go build -o "$work/newdb" "$MIGRATE_GO"
(
  cd "$work"
  unset LOG_SQL_DSN
  for mode in upgrade fresh
  do
    bin=./newdb
    mysql="$MYSQL_FRESH_DSN"
    pg="$PG_FRESH_DSN"
    if [ "$mode" = upgrade ]
    then
      bin=./olddb
      mysql="$MYSQL_UPGRADE_DSN"
      pg="$PG_UPGRADE_DSN"
    fi
    for dsn in '' "$mysql" "$pg"
    do
      export FILE="$work/$mode.db" SQL_DSN="$dsn"
      "$bin" seed
      ./newdb verify
      ./newdb verify
    done
  done
)
```

</details>

**独立回归**

在未导出上述数据库连接的终端运行，前端依赖已安装。前端构建结果用于主模块嵌入。

```bash
set -e
(
  cd web
  mapfile -t files < <(git diff --relative --name-only 23390fdf..4e38c8bf -- . | grep -E '\.tsx?$')
  bunx oxlint "${files[@]}"
  bun run typecheck
  bun run build
  bunx vitest run --maxWorkers=3
)
go test ./common ./controller ./middleware ./relay/common ./router ./model -run 'SMTP|TestSendEmail|TestSetUpLogger|TestSanitizeURLForLog|TestResetUserPassword|Turnstile|EmailVerification|ValidateAndFill' -count=1
GOMAXPROCS=4 go test -race -p 1 -count=1 ./controller ./middleware -run 'TestAccountEmail|TestRegistrationCode|TestSecurityEnrollmentSingleUseTOTP|TestChannelReaderResponses|TestTokenOwnerStatus|TestTurnstile|TestSetUpLogger'
GOMAXPROCS=4 go test -p 1 ./... -count=1
GOMAXPROCS=4 go build -o "$(mktemp -d)/gateway" .
```

**安全参考与边界**

- 参照 [OWASP ASVS 5.0.0](https://github.com/OWASP/ASVS/tree/v5.0.0/5.0/en) 的密码与恢复 V6.2.1、V6.2.3、V6.2.5 至 V6.2.9、V6.3.8、V6.4.3，一次性凭据 V6.5.1 至 V6.5.3、V6.5.5、V6.5.8、V6.6.2、V6.6.3，会话 V7.4.1 至 V7.4.3，服务端字段授权 V8.1.2、V8.2.3、V8.3.1 和日志 V16.2.5。
- 查阅 OWASP 的[认证](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)、[会话](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)、[密码存储](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)、[找回密码](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html)、[多因素认证](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html)、[CSRF](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)、[授权](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)及[输入校验](https://cheatsheetseries.owasp.org/cheatsheets/Input_Validation_Cheat_Sheet.html)指南。
- 本次核对仅覆盖上述改动。密码提示在浏览器本地运行，服务端未引入至少 3,000 项的常见密码拒绝清单（V6.2.4）和泄露密码库比对（V6.2.12）。未对生产时钟、反向代理日志、集群失效传播或实际邮件到达率做实测，不能据此宣称系统全面符合 ASVS。

### 第三阶段验证记录

2026-12-26，核对至本站 [100d29cc](https://github.com/c1cadaBob/NexusTok/commit/100d29cc903bfd5e22eaec7af8781fe6827949f6)。使用 Go 1.26.6、Bun 1.3.14 和 Vitest 4.1.11。Stripe 使用真实 SDK 请求本地测试服务，Stripe、易支付和 Creem 使用本地签名样本，Waffo 和 Pancake 从解析后的通知进入。没有接入真实商户、收款、退款或改写生产订单。

| 验证范围 | 实测结果 |
| --- | --- |
| SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 | 各自使用同库日志、同类型独立日志库和 ClickHouse 24.8.14.39 独立日志库，共 9 种组合。每组 26 个顶层测试全部通过，无跳过。覆盖报价、历史换算、余额上限、同一笔订单补单与回调并发、支付凭据不符、查询超时、履约回滚和重投 |
| 限购与回滚 | MySQL 8.2.0 默认 REPEATABLE READ 下，修复前在线订单和余额购买均可超购。修复后 MySQL 和 PostgreSQL 用第二个连接提交首笔，SQLite 按顺序写入。每组只创建一份订阅和一笔关联流水，余额保持 1,500,000 |
| 建库与升级 | 每种主库各跑新建两次、v0.2.11 初始化两次并升级后再启动两次，共 18 次通过。核对余额、历史充值与订阅状态、充值订单号和用户索引、两种订单号的唯一性、旧记录的五个空字段以及新快照重启后保持一致。日志表结构未变 |
| 构建与回归 | 主模块 43 个有测试的包与独立 relaykit 10 个有测试的包通过，两边构建通过。控制器、模型和服务三个包的支付定向竞态检查通过。前端 133 个文件共 1,300 项通过，其中钱包 4 个文件 17 项通过。12 个变更文件的格式、静态检查和前端类型检查、生产构建均通过。测试环境仍有页面跳转、滚动及计时器提示 |

**支付与日志库复现命令**

在仓库根目录执行，提前导出三个指向本机回环测试实例的连接变量。测试会创建和删除隔离库。ClickHouse 24.8 的测试连接带 `allow_experimental_json_type=1`。SQLite 由测试创建临时文件。

```bash
set -e
: "${TEST_MYSQL_DSN:?}" "${TEST_POSTGRES_DSN:?}" "${TEST_CLICKHOUSE_DSN:?}"
work=$(mktemp -d)
go test -c -o "$work/test-controller" ./controller
tests='TestPayment|TestStripe|TestPancakeOrderLookupRetry|TestEpay|TestCreem|TestWaffo|TestTopUp|TestRequestAmount|TestValidateTopUp|TestValidateCredited|TestFormatWaffo|TestGetWaffo'
(
  cd controller
  for kind in sqlite mysql postgres
  do
    export TEST_MANAGE_USER_DIALECT="$kind"
    for mode in 0 1
    do
      TEST_MANAGE_USER_SEPARATE_LOG_DB="$mode" TEST_MANAGE_USER_CLICKHOUSE=0 \
        "$work/test-controller" -test.run "$tests" -test.v -test.timeout 100s
    done
    TEST_MANAGE_USER_SEPARATE_LOG_DB=0 TEST_MANAGE_USER_CLICKHOUSE=1 \
      "$work/test-controller" -test.run "$tests" -test.v -test.timeout 160s
  done
)
rm "$work/test-controller"
rmdir "$work"
```

<details>
<summary>展开查看新库与 v0.2.11 升级验证程序和命令</summary>

将下方程序保存到仓库外的临时文件 `migrate.go`。它只使用两个版本共有的 Go 字段，用数据库列名核对新增快照。重复插入订单号的语句预期报唯一约束错误。仅对专用空库执行。

```go
package main

import (
	"fmt"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"os"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	common.IsMasterNode = true
	common.SQLitePath = os.Getenv("TEST_SQLITE_PATH")
	check(model.InitDB())
	check(model.InitLogDB())
	db := model.DB
	if os.Args[1] == "init" {
		check(db.Create(&model.User{Username: "order-migration", Quota: 29}).Error)
		check(db.Create(&model.TopUp{UserId: 1, TradeNo: "ref_legacy", PaymentMethod: "creem", PaymentProvider: "creem", Amount: 500000, Money: 9.99, Status: "pending"}).Error)
		check(db.Create(&model.SubscriptionOrder{TradeNo: "sub_old", UserId: 1, PlanId: 1, Money: 12, Status: "success"}).Error)
	}
	var top model.TopUp
	check(db.Where("trade_no = ?", "ref_legacy").First(&top).Error)
	if top.Amount != 500000 || top.Money != 9.99 || top.Status != "pending" || top.PaymentProvider != "creem" {
		panic("历史数据不一致")
	}
	var u model.User
	check(db.Where("username=?", "order-migration").First(&u).Error)
	if u.Quota != 29 {
		panic("余额不一致")
	}
	var sub model.SubscriptionOrder
	check(db.Where("trade_no=?", "sub_old").First(&sub).Error)
	if sub.Status != "success" || sub.Money != 12 {
		panic("订阅不一致")
	}
	for _, idx := range []string{"TradeNo", "UserId"} {
		if !db.Migrator().HasIndex(&top, idx) {
			panic("索引缺失" + idx)
		}
	}
	if db.Create(&model.TopUp{TradeNo: top.TradeNo}).Error == nil {
		panic("订单号可重复")
	}
	if db.Create(&model.SubscriptionOrder{TradeNo: sub.TradeNo}).Error == nil {
		panic("订阅订单号可重复")
	}
	if os.Args[2] == "new" {
		var count int64
		check(db.Model(&top).Where("credit_quota IS NULL AND fractional_units IS NULL AND checkout_money IS NULL AND checkout_currency IS NULL AND checkout_product IS NULL").Count(&count).Error)
		if count != 1 {
			panic("旧订单错误回填")
		}
		if os.Args[1] != "again" {
			row := model.TopUp{UserId: u.Id, TradeNo: "order_snapshot", PaymentProvider: "stripe", Money: 1.25, Status: "pending"}
			check(db.Create(&row).Error)
			check(db.Model(&row).Updates(map[string]any{"credit_quota": 625000, "fractional_units": 1.25, "checkout_money": 1.17, "checkout_currency": "USD", "checkout_product": "price_demo"}).Error)
		}
		count = 0
		check(db.Model(&model.TopUp{}).Where("trade_no=? AND credit_quota=? AND fractional_units=? AND checkout_money=? AND checkout_currency=? AND checkout_product=?", "order_snapshot", 625000, 1.25, 1.17, "USD", "price_demo").Count(&count).Error)
		if count != 1 {
			panic("新订单快照不一致")
		}
	}
	fmt.Println("已验证", common.MainDatabaseType(), os.Args[1], os.Args[2])
}
```

在仓库根目录将 `MIGRATE_GO` 设为上述文件的绝对路径。MySQL 和 PostgreSQL 各准备两个独立空库，分别导出下列升级和新库连接变量。SQLite 使用新临时目录内的不同文件。每次重新执行需更换空库。

```bash
set -e
: "${MIGRATE_GO:?}" "${MYSQL_UPGRADE_DSN:?}" "${MYSQL_FRESH_DSN:?}"
: "${PG_UPGRADE_DSN:?}" "${PG_FRESH_DSN:?}"
work=$(mktemp -d)
mkdir "$work/baseline"
git archive v0.2.11 | tar -x -C "$work/baseline"
(cd "$work/baseline" && go build -o "$work/migrate-old" "$MIGRATE_GO")
go build -o "$work/migrate-new" "$MIGRATE_GO"
(
  cd "$work"
  unset LOG_SQL_DSN
  for dsn in '' "$MYSQL_UPGRADE_DSN" "$PG_UPGRADE_DSN"
  do
    export SQL_DSN="$dsn" TEST_SQLITE_PATH="$work/upgrade.sqlite"
    ./migrate-old init old
    ./migrate-old again old
    ./migrate-new upgrade new
    ./migrate-new again new
  done
  for dsn in '' "$MYSQL_FRESH_DSN" "$PG_FRESH_DSN"
  do
    export SQL_DSN="$dsn" TEST_SQLITE_PATH="$work/fresh.sqlite"
    ./migrate-new init new
    ./migrate-new again new
  done
)
```

</details>

**独立回归命令**

在没有外部数据库变量的终端中运行。前端依赖已安装。主模块构建会嵌入前端产物。

```bash
set -e
(
  cd web
  files=$(git diff --name-only --relative 7c031128..100d29cc -- src/features/wallet)
  bunx oxfmt --check $files
  bunx oxlint $files
  bun run typecheck
  bunx vitest run src/features/wallet
  bunx vitest run --maxWorkers=3
  bun run build
)
export GOMAXPROCS=4
go test -race -p 1 ./controller ./model ./service -count=1 -run 'TestPayment|TestStripe|TestPancake|TestEpay|TestCreem|TestWaffo|TestTopUp|TestRecharge|TestCompleteSubscriptionOrder|TestExpireSubscriptionOrder'
go test -p 1 ./... -count=1
work=$(mktemp -d)
go build -o "$work/gateway" .
rm "$work/gateway"
rmdir "$work"
(cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1)
```

### 第二阶段验证记录

2026-12-26，Go 1.26.6，核对至本站 [59ceacf0](https://github.com/c1cadaBob/NexusTok/commit/59ceacf02e2a8ed5c587f5f0a91dda040595af08)。本阶段不修改数据库结构或前端，使用隔离主库、日志库、miniredis 和本机 HTTP、WebSocket 测试服务。没有使用商业上游、触发真实付款、部署或发布。

| 验证项目 | 结果及范围 |
| --- | --- |
| SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 15.19 | 三库定向测试均无跳过。覆盖直写与批量、钱包和订阅与令牌共同回滚、重复退款、任务旧副本、并发争用、已提交但回执丢失、统计回队、低余额恢复、签到、邀请额度转入和实时语音多轮预留 |
| 三库中断请求 | 本机模拟上游，Relay 真实处理。测试预扣 100，只有角色帧后报错全额退回。已交付且报告输入 5、输出 3 时按测试倍率扣 8，钱包和令牌一致。两种请求都只调用上游一次，每次落一条对应日志、一条失败样本和零条成功样本 |
| 日志统计 | SQLite、MySQL、PostgreSQL 各自同库和独立日志库，以及 SQLite 主库配 ClickHouse 24.8.14.39 共 7 种组合通过。ClickHouse 24.8 首次建测试审计表因未启用 JSON 失败，仅在隔离测试连接加 `allow_experimental_json_type=1` 后通过 |
| 竞态与回归 | 初测发现异步采样读取 Redis 开关与测试清理存在竞态，处理后 7 个包的定向竞态测试通过。主模块 43 个、独立 relaykit 10 个有测试的包全部通过，两边构建通过 |

以下命令从仓库根目录分两组执行。第一组仅使用隔离测试库，须事先将下列五个连接变量导出到测试环境。服务层直接在指定库建表和写入测试数据，控制器的 MySQL、PostgreSQL 和 ClickHouse 测试需能创建隔离数据库。ClickHouse 24.8 测试连接需带上述 JSON 参数。日志统计和人工调整回归在各自路径修正后执行，最后一次性能采样调整后另复跑三库结算和中断请求。

```bash
set -e
: "${TEST_MYSQL_DSN:?}" "${TEST_POSTGRES_DSN:?}" "${TEST_CLICKHOUSE_DSN:?}"
: "${TEST_FIXED_MYSQL_DSN:?}" "${TEST_FIXED_POSTGRES_DSN:?}"
go test ./service -run '^TestFixedPriceBillingDatabaseMatrix$' -count=1 -v
go test ./controller -run 'TestChannelErrorHealthDatabaseMatrix|TestStreamRetryStopsAfterWrite' -count=1 -v
work=$(mktemp -d)
go test -c -o "$work/testcontroller" ./controller
for kind in sqlite mysql postgres
do
  TEST_MANAGE_USER_DIALECT="$kind" go test ./controller -run '^TestManageUserQuotaCacheUsesCommittedIntegerDifference$' -count=1 -v
  for mode in 0 1
  do
    (cd controller && TEST_MANAGE_USER_DIALECT="$kind" TEST_MANAGE_USER_SEPARATE_LOG_DB="$mode" TEST_MANAGE_USER_CLICKHOUSE=0 "$work/testcontroller" -test.run '^TestAdminUpstreamCostStats$' -test.v)
  done
done
(cd controller && TEST_MANAGE_USER_DIALECT=sqlite TEST_MANAGE_USER_SEPARATE_LOG_DB=0 TEST_MANAGE_USER_CLICKHOUSE=1 "$work/testcontroller" -test.run '^TestAdminUpstreamCostStats$' -test.v)
rm "$work/testcontroller"
rmdir "$work"
```

第二组在没有外部测试库环境变量的终端中运行。定向竞态测试中的数据库用例使用 SQLite，完整三库验证以上一组为准。

```bash
set -e
GOMAXPROCS=4 go test -race -p 1 ./controller ./relay/channel/{openai,gemini,claude,aws} ./service ./model -count=1 -run 'TestRealtimeUsageAcrossDisconnect|TestStreamDeliveryAndErrorSettlement|TestFailedFirstWrite|TestFixedPriceBillingDatabaseMatrix|TestAwsStreamHandler|TestClaudeStream|TestGeminiInterruptedStream|TestWalletReminderUsesCommittedBalanceAndRearms|TestChannelErrorHealthDatabaseMatrix|TestStreamRetryStopsAfterWrite'
go test -p 1 ./... -count=1
work=$(mktemp -d)
go build -o "$work/gateway" .
rm "$work/gateway"
rmdir "$work"
(cd relaykit && GOWORK=off go build ./... && GOWORK=off go test ./... -count=1)
```

### 第一阶段验证环境

2026-12-26 使用 Go 1.26.6、Bun 1.3.14，核对至本站 `263ad890`。验证使用本地 HTTP 测试服务和隔离数据库，未发起商业上游付费请求、真实支付、发布或线上部署。没有新增数据库表、字段、索引或迁移。

### 第一阶段数据库验证

| 数据库与版本 | 实测范围 | 结果 |
| --- | --- | --- |
| SQLite 3.50.4 | 模型可见范围、未完成任务、渠道标签和分组缓存、错误归因与密钥健康、按次计价、订阅退款和补扣、统计同库与分库 | 通过 |
| MySQL 8.2.0 | 与 SQLite 相同的定向用例，使用独立 MySQL 实例 | 通过 |
| PostgreSQL 15.19 | 与 SQLite 相同的定向用例，使用独立 PostgreSQL 实例 | 通过 |
| ClickHouse 24.8.14.39 | SQLite 主库配独立 ClickHouse 日志库，核对管理员成本汇总与本人统计 | 通过 |

控制器四组用例各跑三种主库。计费套件在三库验证音频、实时语音、订阅上限、重复退款与失败回滚。统计测试包含三种同库、三种同引擎分库及一种独立 ClickHouse 日志库，共七种组合。统计用例验证筛选条件、零成本和未知成本、账号改名及外部身份参数不能改变本人统计范围。未对未移植项目进行数据库兼容性承诺。

在仓库根目录使用独立测试实例串行执行以下命令。通过环境变量提供专用空库的连接参数，隔离测试需能创建和清理测试库。不要使用生产库。缺少外部数据库变量会导致部分用例跳过或回退，因此先检查变量。

```bash
set -e
: "${TEST_MYSQL_DSN:?}" "${TEST_POSTGRES_DSN:?}" "${TEST_CLICKHOUSE_DSN:?}"
go test ./controller -run 'Test(ModelSquareGroupVisibility|UnfinishedTaskQueriesDatabaseMatrix|ChannelTagAndCacheDatabaseMatrix|ChannelErrorHealthDatabaseMatrix)' -count=1 -v

export TEST_FIXED_MYSQL_DSN="$TEST_MYSQL_DSN"
export TEST_FIXED_POSTGRES_DSN="$TEST_POSTGRES_DSN"
go test ./service -run 'TestFixedPriceBillingDatabaseMatrix|TestRecalculate_.*Subscription|TestRefundTaskQuota_Subscription' -count=1 -timeout=120s -v

work=$(mktemp -d)
trap 'rm -f "$work/testcontroller" && rmdir "$work"' EXIT
go test -c -o "$work/testcontroller" ./controller
(
  cd controller
  for dialect in sqlite mysql postgres
  do
    for mode in 0 1
    do
      TEST_MANAGE_USER_DIALECT="$dialect" TEST_MANAGE_USER_SEPARATE_LOG_DB="$mode" TEST_MANAGE_USER_CLICKHOUSE=0 \
        "$work/testcontroller" -test.run '^TestAdminUpstreamCostStats$' -test.v
    done
  done
  TEST_MANAGE_USER_DIALECT=sqlite TEST_MANAGE_USER_SEPARATE_LOG_DB=0 TEST_MANAGE_USER_CLICKHOUSE=1 \
    "$work/testcontroller" -test.run '^TestAdminUpstreamCostStats$' -test.v
)
```

### 第一阶段构建与回归

在不带上述数据库变量的独立终端中执行全量测试。前端需要已安装依赖，主程序编译会嵌入前端构建产物。

```bash
set -e
(
  cd web
  files=$(git diff --name-only --relative 6bc290fe..263ad890 -- src | grep -E '\.tsx?$')
  bunx oxlint $files
  bunx oxfmt --check $files
  bun run typecheck
  bun run test --maxWorkers=3
  bun run build
)
go mod verify
go test -p 1 ./... -count=1
work=$(mktemp -d)
trap 'rm -f "$work/gateway" && rmdir "$work"' EXIT
go build -o "$work/gateway" .
(
  cd relaykit
  GOWORK=off go test ./... -count=1
  GOWORK=off go build ./...
)
bash -n scripts/deploy.sh
for file in docker-compose.yml docker-compose.dev.yml
do
  POSTGRES_PASSWORD=compose-check REDIS_PASSWORD=compose-check \
    docker compose --env-file /dev/null -f "$file" config --quiet
done
```

- 主模块有测试的 43 个包和独立 `relaykit` 有测试的 10 个包均通过，依赖校验、主程序构建和独立模块构建通过。
- 前端 132 个测试文件、1,289 个用例在三个并发进程下全部通过。四个并发进程与构建同时运行时，`usage-logs/audit/__tests__/viewer.test.tsx` 有一次未等到审计表格单元格。复测未修改该用例或延长超时。仍有测试环境的页面跳转、滚动和计时器警告。
- 阶梯预览新增用例在修复前有两项失败，修复后价格同步测试文件的 15 项均通过。17 个本次改动的 TypeScript 文件格式及静态检查通过，整体类型检查与生产构建通过。
- 部署脚本语法与两份 Compose 配置解析通过。另用 `config --format json` 核对仅应用服务 `nexustok` 有 `stop_grace_period=3m0s`。没有执行停机或部署。
- 本次对模型可见范围、本人统计和管理员汇总的检查参考 OWASP ASVS 5.0.0 V8.2.1、V8.2.2、V8.2.3、V8.3.1，以及认证与会话管理指南。匿名访问全站汇总返回 401，响应禁止缓存。范围和参考链接见[权限核查记录](architecture/authentication-and-authorization.md)。未覆盖后续账号与支付迁移，也未进行全站安全审计。

## 2026-12-26 第一阶段核查记录

**变更前** 本站没有从指定基线追踪上游发版和未发版提交的完整清单。初次比对后仍有部分条目只标注了初步判断。

**变更后** 每项均可查阅上游原始提交和本站处理结论。已纳入项目可按序号反查本地提交，未纳入项目列出原因，优先事项列出建议验收条件。已核对 163 个序号、日期、提交哈希及 53 条映射，后续增量核查从上游 `6a39352e` 之后开始。
