# New API 在 2026 年 11 月 8 日之后的变更与 NexusTok 适配清单

核查日期为 2026-12-26。上游为 [QuantumNous/new-api](https://github.com/QuantumNous/new-api)，本地比对起点为 NexusTok `6bc290fe`。本页区分上游已做的改动和本站实际纳入的修复。

## 范围与复核方法

- 本机参考快照 `/opt/project/new-api-main` 与 [v1.0.0-rc.49](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.49) 的 Git 树逐路径比对，2,677 个 blob 内容全部吻合。以该提交为开区间起点，保留 11 月 8 日发版后的同日提交。NexusTok 为独立初始化仓库，无法把日期当作两库共同祖先。
- 截止上游 `main` 于 2026-12-26 09:53:06 UTC 的 [6a39352e](https://github.com/QuantumNous/new-api/commit/6a39352e3877376fc2b833503d34a0217c18b3e4)。[完整对比](https://github.com/QuantumNous/new-api/compare/48a6c87f9e7757fdc58e5be9bcb4f8281ad0dfd0...6a39352e3877376fc2b833503d34a0217c18b3e4) 共 163 次提交，按标题前缀分为 99 次修复、30 次功能、4 次性能优化、2 次重构和 28 次其他变更。提交数包含合入、撤回、测试及维护，不能直接当作缺陷数。
- 复核时可在上游仓库运行 `git log --reverse --format='%H %cs %s' 48a6c87f..6a39352e`。下表使用 GitHub 提交时间的 UTC 日期，按提交顺序排列。每行均链接到完整提交，发布边界按标签指向的提交划分。

## 版本摘要

| 发布或截点 | UTC 日期 | 数量 | 主要影响 |
| --- | --- | ---: | --- |
| [v1.0.0-rc.50](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.50) | 2026-11-12 | 9 | 插件体系、跨节点刷新、余额更新、图片计费、透传重试和渠道表单 |
| [v1.0.0-rc.51](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.51) | 2026-11-13 | 6 | 无 AVX 处理器兼容、密码提示、路由工具及插件抽屉 |
| [v1.0.0-rc.52](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.52) | 2026-11-27 | 50 | 渠道错误归因、分组展示、任务轮询、模型排序与协议转换 |
| [v1.0.0-rc.53](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.53) | 2026-12-17 | 43 | 流式输出与计费、用户统计、方舟模型获取、任务索引和插件路由 |
| main 未发版 | 2026-12-26 | 55 | 订阅退款、钱包与令牌、支付、图片与音频计价、停机写回、流式终帧和缓存控制 |

## 本站差异与处理顺序

| 优先核对范围 | 本地入口与差异 | 处理原则 |
| --- | --- | --- |
| 日志与模型可见范围 | `controller/log.go` 的本人统计仍使用用户名，管理员另外有跨库上游成本汇总。模型广场按行判断分组 | 个人查询固定使用登录用户 ID，保留管理员过滤。对可见模型逐个裁剪分组，避免改写共享缓存 |
| 任务、渠道与调度 | `model/task.go` 按进度排除满进度任务。`model/channel.go` 批量标签更新在事务外回读。`model/channel_cache.go` 对分组空白处理不一致 | 以终态判断轮询，保留现有 CAS、租约和平台子密钥条件。保留零优先级跨渠道同档和原权重 |
| 额度 | `model/subscription.go` 退款从事务内另开连接。`service/quota.go` 固定单价未传给音频计算 | 优先修复可独立验证的资金一致性和计价缺口。钱包缓存、批量账务和支付回调需核对整条资金链 |
| Relay | 本站沿用独立 `relaykit`、现有 Adaptor 和任务协议 | 从可复现的转换缺口入手。改变失败是否收费、重试或归因需同时验证流交付、健康样本、预扣和日志 |
| 前端 | `web/src/features/` 有本站独立的渠道编辑、模型自动同步、价格保护与成本显示 | 对照实际组件定位交互问题，保留本站入口和多语言设置 |
| 插件与发布 | 本站 `pkg/jsplugin` 采用 Sobek，模块中没有上游新引入的 moego、moejs 和独立 pluginkit | 跳过专属于这些依赖的崩溃修补。切换引擎、清除旧敏感词设置、自动清理历史任务、扩展外部插件授权均需独立设计 |

## 阅读逐项清单

“待核对”表示已整理上游行为，尚未完成本站适用性验证。“独立评估”表示引入新能力、改变计费策略或涉及成套迁移。“不适用”指当前没有对应前置模块。“维护”只涉及上游工程流程、依赖或文档。本次已合入的条目以“已修复”或明确写出的部分范围为准。

### v1.0.0-rc.50（9 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 1 | 11-08 | [8faf1d45](https://github.com/QuantumNous/new-api/commit/8faf1d45e8c101974dc7483324d3d91c8a462ffe) | 界面 | 登录注册协议同意文本使用翻译 | 已修复 |
| 2 | 11-09 | [bd6bb530](https://github.com/QuantumNous/new-api/commit/bd6bb53019fb7e21804b31ab7365c9b2097f4b6c) | 选配 | 用 HOST 指定服务监听地址 | 独立评估 |
| 3 | 11-10 | [0409decc](https://github.com/QuantumNous/new-api/commit/0409deccfff2b0e8babc28ca552af44d526375bf) | 转发 | DeepSeek Chat 将 developer 角色转换为 system | 已修复 |
| 4 | 11-11 | [579573ac](https://github.com/QuantumNous/new-api/commit/579573ac74513736e83842b6ed243c261de16dd4) | 支付 | 易支付新增 RSA 签名方式 | 独立评估 |
| 5 | 11-11 | [be5e3153](https://github.com/QuantumNous/new-api/commit/be5e3153d9734ac0a24220d0694fc3fad2f208d3) | 界面 | 切换渠道时清空模型重定向的同步状态 | 不适用（本站无该批量重定向面板和同步引用） |
| 6 | 11-12 | [a9932d1f](https://github.com/QuantumNous/new-api/commit/a9932d1f98276d93ff4f61e04cddfbd04de01467) | 界面 | 风险确认框在输入法组合结束和失焦时同步文字 | 已修复 |
| 7 | 11-12 | [f3d8b737](https://github.com/QuantumNous/new-api/commit/f3d8b737b64842df0365c2a6696c276fbc409193) | 部分 | 按需读取请求体、独立透传重试读游标，切换 JSON 和正则运行库 | 部分修复（独立发送及重试读游标，保留原解析器） |
| 8 | 11-12 | [7b857f5a](https://github.com/QuantumNous/new-api/commit/7b857f5a1e91a1109189d06f1fc1abca50d53f96) | 部分 | 引入提供商及请求插件、市场、跨节点刷新、任务清理、余额后台更新和图像计费改造 | 部分修复（仅渠道余额刷新间隔，未替换任务架构、增加自动清理或迁移插件市场） |
| 9 | 11-12 | [f2aa9123](https://github.com/QuantumNous/new-api/commit/f2aa91232ed3e5878a614762ace6736a2b74257f) | 插件 | Vertex AI 插件升级至 1.3.1 并使用部署地区 | 独立评估 |

### v1.0.0-rc.51（6 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 10 | 11-12 | [0bda086f](https://github.com/QuantumNous/new-api/commit/0bda086fb4c2f83ac0397e4a60d90686578d67ad) | 依赖 | 前端依赖整体升级 | 维护 |
| 11 | 11-13 | [6ef123cd](https://github.com/QuantumNous/new-api/commit/6ef123cd5bad027b1aa7627e473b9910c05be346) | 账号 | 优化密码校验与提示 | 独立评估 |
| 12 | 11-13 | [87c8848f](https://github.com/QuantumNous/new-api/commit/87c8848f3c441c72553eefa3fa0f4963c6c8d632) | 界面 | 合规锁定提示指明超级管理员 | 已修复 |
| 13 | 11-13 | [b20e0566](https://github.com/QuantumNous/new-api/commit/b20e0566b235716383da42450c6c536689de9b43) | 依赖 | 对齐 TanStack 路由开发工具与核心版本 | 维护 |
| 14 | 11-13 | [1122e0f7](https://github.com/QuantumNous/new-api/commit/1122e0f78371ed6b98752ea0ed92cf80eaf75d23) | 插件 | 渠道插件设置限制在抽屉内 | 独立评估 |
| 15 | 11-13 | [c9c6da27](https://github.com/QuantumNous/new-api/commit/c9c6da2786b6a0912215127e78e28fbc6650c85f) | 异构 | moego 修复无 AVX 处理器的 SIGILL | 不适用 |

### v1.0.0-rc.52（50 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 16 | 11-13 | [e00ec881](https://github.com/QuantumNous/new-api/commit/e00ec88194a83c0efa85185cb86242fa69fafd17) | 选配 | 新增豆包 Seedream 5.5 模型 | 独立评估 |
| 17 | 11-13 | [b388140a](https://github.com/QuantumNous/new-api/commit/b388140acfd80369ec6243b16869daff1b4051f4) | 维护 | 插件市场摘要长度建议 | 维护 |
| 18 | 11-15 | [57345547](https://github.com/QuantumNous/new-api/commit/57345547be11b8cc0d58252622d7319545fc6fdd) | 插件 | 请求插件声明范围并由管理员统一确认 | 独立评估 |
| 19 | 11-15 | [09ac035a](https://github.com/QuantumNous/new-api/commit/09ac035a2ab28371421943e33898b595501e5988) | 插件 | 修复多个请求插件作用域匹配 | 独立评估 |
| 20 | 11-15 | [288dea54](https://github.com/QuantumNous/new-api/commit/288dea5499571c40aceee6c8b47b726fb6d21bc8) | 维护 | 精简项目议题与合并请求模板 | 维护 |
| 21 | 11-15 | [1c63cc8c](https://github.com/QuantumNous/new-api/commit/1c63cc8c903630cf16611515d81b9785134daf19) | 转发 | 请求自身导致的错误不应停用渠道 | 已修复 |
| 22 | 11-16 | [f36c460f](https://github.com/QuantumNous/new-api/commit/f36c460f0e86bb814c88642daf3e4764a3886a8a) | 维护 | 维护者模板豁免规则 | 维护 |
| 23 | 11-16 | [ab85ae75](https://github.com/QuantumNous/new-api/commit/ab85ae75d9e8b720daa85b2768c058361ae1459c) | 界面 | 特殊分组倍率规则默认折叠 | 待核对 |
| 24 | 11-16 | [ce8fc49e](https://github.com/QuantumNous/new-api/commit/ce8fc49e4b1a874aa917dce4f1a8416c52ec8ec0) | 渠道 | 批量打标签在同一事务读取新渠道数据 | 已修复 |
| 25 | 11-17 | [bb30732b](https://github.com/QuantumNous/new-api/commit/bb30732b839781aac57c4b084226d134c9d2d04b) | 界面 | 统一缓存计费类别和时长文案 | 待核对 |
| 26 | 11-17 | [e8c6a5d9](https://github.com/QuantumNous/new-api/commit/e8c6a5d953afe874345f7b6031f6b3cf1f4d7ed3) | 转发 | Gemini 文本块按原文拼接 | 已修复 |
| 27 | 11-17 | [669d7749](https://github.com/QuantumNous/new-api/commit/669d774976369e986f03b6e24fff1042f6f94832) | 转发 | Gemini 4 按模型映射思考等级 | 已修复 |
| 28 | 11-18 | [3546e938](https://github.com/QuantumNous/new-api/commit/3546e93827a3ea3e97e9f5c1a90a8567830edd78) | 转发 | GPT-6.2 Astra 和 Sol 沿用 GPT-6 参数规则 | 已修复 |
| 29 | 11-18 | [58f786fb](https://github.com/QuantumNous/new-api/commit/58f786fbfed6fe616a8eafb1d9d4cb51bbe268ec) | 维护 | 说明 Midjourney 图片的访问范围 | 维护 |
| 30 | 11-18 | [a1d1fb0c](https://github.com/QuantumNous/new-api/commit/a1d1fb0cca76d3a1a7f3a1995d09abd1e9804c73) | 维护 | 说明超级管理员发布的站点内容范围 | 维护 |
| 31 | 11-18 | [3a407cc9](https://github.com/QuantumNous/new-api/commit/3a407cc9b064fe79a4ffac4146b2690c465dc929) | 账号 | 被删除账号的 API 请求统一返回 401 | 独立评估 |
| 32 | 11-20 | [b2d12187](https://github.com/QuantumNous/new-api/commit/b2d12187a07b884eec601589992aa4a93714f30c) | 异构 | 用 moego WebP 并行压缩图片 | 不适用 |
| 33 | 11-20 | [329e899e](https://github.com/QuantumNous/new-api/commit/329e899ebeee564907ddd9298eb0e5182197ac9e) | 任务 | 修复图片任务插件的参数覆盖，补百炼用例 | 待核对 |
| 34 | 11-20 | [4407b847](https://github.com/QuantumNous/new-api/commit/4407b8470f4a7e286247da2b59e674639d158dec) | 任务 | 进度 100% 但未结束时继续轮询 | 已修复 |
| 35 | 11-20 | [5cc15921](https://github.com/QuantumNous/new-api/commit/5cc159213b0df1243acebfdb18cecb6f7879ddc4) | 任务 | JSON 输入也能构造纯文本 multipart | 待核对 |
| 36 | 11-20 | [48f9df96](https://github.com/QuantumNous/new-api/commit/48f9df96ea7c68eae04a0f3687869f232f48929f) | 任务 | 修复私有渠道任务媒体下载 | 待核对 |
| 37 | 11-20 | [a85f7e84](https://github.com/QuantumNous/new-api/commit/a85f7e844d79e705d63d8a3ae38e05624861995e) | 转发 | Gemini 4 按模型家族前缀匹配 | 已修复 |
| 38 | 11-20 | [ac1330c5](https://github.com/QuantumNous/new-api/commit/ac1330c5c86c3dccd560068706321050de15ea16) | 选配 | 可灵 4.0 增加横竖 4 比 3 尺寸 | 独立评估 |
| 39 | 11-20 | [8542c9d6](https://github.com/QuantumNous/new-api/commit/8542c9d6490b4330fe18160930f81ae7428bc777) | 渠道 | 模型广场只显示当前可用分组 | 已修复 |
| 40 | 11-22 | [185e1e51](https://github.com/QuantumNous/new-api/commit/185e1e51a0110b09098f466cebbdf4633cea2855) | 异构 | 升级 moego 并统一正则引擎 | 不适用 |
| 41 | 11-22 | [1a395c76](https://github.com/QuantumNous/new-api/commit/1a395c76a9c4111fe83080297b9fd0dfe6600025) | 支付 | 易支付 RSA 回调校验商户编号 | 独立评估 |
| 42 | 11-22 | [51a1ceea](https://github.com/QuantumNous/new-api/commit/51a1ceeaec14ede2130ade924dcc46a6316a49a5) | 转发 | 补全 DeepSeek 支持的端点元数据 | 已修复 |
| 43 | 11-23 | [ede88eb1](https://github.com/QuantumNous/new-api/commit/ede88eb1cc8383131d28b60dc86cdbe9194a84a9) | 插件 | 支持批量更新市场插件 | 独立评估 |
| 44 | 11-23 | [cb074d31](https://github.com/QuantumNous/new-api/commit/cb074d31e296b53ce252d402a7063079cbf7f990) | 界面 | 同步价格时按阶梯展示上游表达式 | 待核对 |
| 45 | 11-24 | [c53dcf33](https://github.com/QuantumNous/new-api/commit/c53dcf3356744bbb50fc61cb72af05053caed2f6) | 转发 | Chat 转 Gemini 时保留缓存用量 | 已修复 |
| 46 | 11-24 | [6627f0e3](https://github.com/QuantumNous/new-api/commit/6627f0e3f37c002564b630a73e5afb0d28a92d3b) | 依赖 | 更新 OpenTelemetry trace | 维护 |
| 47 | 11-25 | [def76a60](https://github.com/QuantumNous/new-api/commit/def76a60d6453525c11cbb03cae3d279a826e6f0) | 插件 | 放宽插件响应与 JSON 克隆大小限制 | 独立评估 |
| 48 | 11-25 | [c27abf36](https://github.com/QuantumNous/new-api/commit/c27abf36268001ebfcf4f478ba0f7bae1c19de22) | 选配 | 模型广场增加推荐与用量排序 | 独立评估 |
| 49 | 11-26 | [81c1fd20](https://github.com/QuantumNous/new-api/commit/81c1fd20efade39a5d5692c8018dfef4cfb30e1d) | 异构 | 打开模型排序对话框时才读取选项 | 不适用 |
| 50 | 11-27 | [fde819b0](https://github.com/QuantumNous/new-api/commit/fde819b05adfb057059f5efddf24b74fbdf97160) | 渠道 | 匿名访问分组接口跳过用户查询 | 已修复 |
| 51 | 11-27 | [00056f5d](https://github.com/QuantumNous/new-api/commit/00056f5db7cc672155eec76d22623c78a16ce6ef) | 账号 | 密码重置按存储地址精确匹配并一次性消费验证码 | 独立评估 |
| 52 | 11-27 | [5f8525d8](https://github.com/QuantumNous/new-api/commit/5f8525d83ce2d0bd5ca339be9f22d792bf20160f) | 转发 | Claude 思考用量映射为推理令牌 | 已修复 |
| 53 | 11-27 | [3333fc67](https://github.com/QuantumNous/new-api/commit/3333fc67661f35eed392e3e8cb2bc9fe7277c638) | 计费 | Gemini 缺少用量时内联音频按时长估算 | 待核对 |
| 54 | 11-27 | [caa32a30](https://github.com/QuantumNous/new-api/commit/caa32a3012fad325b51c737f3d4c897671742a27) | 转发 | Claude SSE 数据帧去掉多余换行 | 已修复 |
| 55 | 11-27 | [0c1be7b1](https://github.com/QuantumNous/new-api/commit/0c1be7b1a97f07a36ef50072381abb2b6aac9432) | 异构 | 插件契约单独拆分 pluginkit | 不适用 |
| 56 | 11-27 | [5ff8157d](https://github.com/QuantumNous/new-api/commit/5ff8157dd22cf37764cb963bd455bbf6687d3ec3) | 转发 | Claude 工具输入顶层组合 schema 兼容 | 待核对 |
| 57 | 11-27 | [dc2750cd](https://github.com/QuantumNous/new-api/commit/dc2750cd5d233efc4ad0f855c91431c39f992ff1) | 异构 | 独立构建 pluginkit 使用仓库中的 relaykit | 不适用 |
| 58 | 11-27 | [d6ab606b](https://github.com/QuantumNous/new-api/commit/d6ab606bd361fb96f14b1eabd7707103a800e667) | 选配 | 海螺支持 MiniMax-H3-Max | 独立评估 |
| 59 | 11-27 | [bea36164](https://github.com/QuantumNous/new-api/commit/bea3616473070fc1c6060e4b029fd66429c1d5f8) | 选配 | 高级自定义渠道支持 Responses 转 Messages | 独立评估 |
| 60 | 11-27 | [92866e5e](https://github.com/QuantumNous/new-api/commit/92866e5eac0c20b534d487c0d48ae49620297da9) | 撤回 | 提供商插件按渠道开关路由的第一版 | 已撤回 |
| 61 | 11-27 | [5456425f](https://github.com/QuantumNous/new-api/commit/5456425f98d8c64a5caedfd6e1398339c7edbc46) | 撤回 | 撤回前一版，最终方案见第 64 项 | 已撤回 |
| 62 | 11-27 | [50a97670](https://github.com/QuantumNous/new-api/commit/50a9767024d11560558c1958ba6491e2c138eabd) | 转发 | 所有适用分组均未配置模型时返回 404 | 待核对 |
| 63 | 11-27 | [d35242c5](https://github.com/QuantumNous/new-api/commit/d35242c55f2519664394ba253af6b0b6eff18ace) | 插件 | 可灵插件发布 1.2.1 | 独立评估 |
| 64 | 11-27 | [94446442](https://github.com/QuantumNous/new-api/commit/944464420b831fb04ed407bab0203b57e2a0b438) | 插件 | 提供商插件路由开关按渠道配置 | 独立评估 |
| 65 | 11-27 | [04dfcbb7](https://github.com/QuantumNous/new-api/commit/04dfcbb7128982d78b63a2ecb15f6d20c7305f44) | 维护 | 校准上游开发指引 | 维护 |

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
| 73 | 12-03 | [080997bf](https://github.com/QuantumNous/new-api/commit/080997bf237508908ceac2f95b4721daa5c06b4e) | 转发 | Claude 输出后停止切换渠道并转发错误 | 待核对 |
| 74 | 12-05 | [6e40d9a6](https://github.com/QuantumNous/new-api/commit/6e40d9a639ff048ac4e0ac6634b724a8c16215cb) | 界面 | 自定义 HTML 页脚使用统一净化组件 | 已具备（页脚已由 HtmlContent 和 DOMPurify 严格净化，保留原样式约束） |
| 75 | 12-09 | [7572c759](https://github.com/QuantumNous/new-api/commit/7572c75985e9b30d17d2a162e7acf17b256bbb16) | 维护 | 记录订阅管理权限和议题分类规则 | 维护 |
| 76 | 12-10 | [bdad0460](https://github.com/QuantumNous/new-api/commit/bdad0460966bd8f20c3931d6d2b04f7f602b450a) | 转发 | 高级自定义渠道改写 Gemini 原生流地址 | 已修复 |
| 77 | 12-12 | [bc4b67ac](https://github.com/QuantumNous/new-api/commit/bc4b67acf39f49ddda6133d65a90c52cb93043f6) | 插件 | 插件声明只读 GET 资源路由 | 独立评估 |
| 78 | 12-13 | [20649adf](https://github.com/QuantumNous/new-api/commit/20649adf131345d2eb4bca20bda5eea50f06c535) | 转发 | GPT-6.3 Astra 使用 GPT-6 采样参数规则 | 已修复 |
| 79 | 12-13 | [fc1800b3](https://github.com/QuantumNous/new-api/commit/fc1800b3977887350a0bb7940238b9b21bafd9e0) | 运维 | 规范对外错误、诊断和日志导出的字段 | 待核对 |
| 80 | 12-13 | [e9f1bef0](https://github.com/QuantumNous/new-api/commit/e9f1bef02d1dcf285127ce1dd41a324365537556) | 支付 | Stripe 订单关联服务端创建的结账会话 | 独立评估 |
| 81 | 12-13 | [3e216325](https://github.com/QuantumNous/new-api/commit/3e21632584a8a8c6e193f2549922fa87df232b77) | 依赖 | 升级 Go 压缩库 klauspost/compress | 已修复 |
| 82 | 12-13 | [74e8edc8](https://github.com/QuantumNous/new-api/commit/74e8edc8dbeb991ee7f18a6c852df96311c80e7c) | 依赖 | 更新 Electron 的 cross-spawn | 维护 |
| 83 | 12-13 | [fc58d962](https://github.com/QuantumNous/new-api/commit/fc58d962e93f5510b589873e7bd515519f0aa24d) | 依赖 | 更新 Rsbuild React 插件 | 维护 |
| 84 | 12-13 | [9ae91353](https://github.com/QuantumNous/new-api/commit/9ae913537dd1b739702cc148ef27e3855d2042bd) | 依赖 | 更新 oxlint | 维护 |
| 85 | 12-13 | [782f63f6](https://github.com/QuantumNous/new-api/commit/782f63f6aeb0a8921c72d8e2dceabf268402cd13) | 依赖 | 更新 Node 类型 | 维护 |
| 86 | 12-13 | [4a07196d](https://github.com/QuantumNous/new-api/commit/4a07196d74e838d910bad3de4e323300ac0955b5) | 依赖 | 更新表单解析器依赖 | 维护 |
| 87 | 12-13 | [657fcd76](https://github.com/QuantumNous/new-api/commit/657fcd7636d48f1adb80905f6f750c20909ac267) | 依赖 | 更新图标包 | 维护 |
| 88 | 12-13 | [1a28c9d0](https://github.com/QuantumNous/new-api/commit/1a28c9d07708a05d111640ee8ff3513cb00e2993) | 选配 | 百炼视频增加 happywan | 独立评估 |
| 89 | 12-13 | [8cbf6f6f](https://github.com/QuantumNous/new-api/commit/8cbf6f6f64348129c7e4f2de4f31af01ae8a9fbd) | 任务 | Vidu 结果与制品优先使用水印视频 | 已修复 |
| 90 | 12-13 | [f165fba6](https://github.com/QuantumNous/new-api/commit/f165fba68efae4ba8e9dfcb0f904c5dd0e418eea) | 转发 | Chat 和 Responses 支持自定义工具双向转换 | 待核对 |
| 91 | 12-13 | [464c5899](https://github.com/QuantumNous/new-api/commit/464c589982263194e1cd1a80d375861707abbc5c) | 计费 | 低额度通知按实际结算后的余额判断 | 待核对 |
| 92 | 12-13 | [abb94811](https://github.com/QuantumNous/new-api/commit/abb94811a6128699c556f08e9614557f77820f32) | 任务 | 声明豆包草稿对视频协议的依赖 | 已修复 |
| 93 | 12-13 | [8a84f11a](https://github.com/QuantumNous/new-api/commit/8a84f11a2906e57c0412347c8b6ff3072ef23d1a) | 依赖 | 更新 Brotli 至 1.2.7 | 已修复 |
| 94 | 12-13 | [4efdd213](https://github.com/QuantumNous/new-api/commit/4efdd213f195f871e15b2754c4efd0c6c812ab1e) | 依赖 | 更新 Go、Web 和 Electron 依赖并稳定 SQLite 测试 | 维护 |
| 95 | 12-13 | [233c4de4](https://github.com/QuantumNous/new-api/commit/233c4de4ac0ebba83b2092c1558fd6270f5cc824) | 界面 | 俄语和越南语区分时间与耗时 | 已修复 |
| 96 | 12-13 | [a99e6f9d](https://github.com/QuantumNous/new-api/commit/a99e6f9df903aeb56102285daf7f6843028a1c9f) | 界面 | 修复渠道、用户分组和供应商筛选名误译，标题提到 image，实际调整筛选展示 | 已适配（渠道分组已有保护，供应商沿用相同选项，用户页无此筛选器） |
| 97 | 12-13 | [eb34206a](https://github.com/QuantumNous/new-api/commit/eb34206a16231ab7ba2ad86c1f9390fd446b0ead) | 界面 | 保留价格同步分页并说明控制台选项 | 部分修复（价格同步保留页码和每页行数，未更改计费编辑器与控制台布局） |
| 98 | 12-13 | [d05ada25](https://github.com/QuantumNous/new-api/commit/d05ada256055c95403791fd32c3916fba6cfd6e8) | 选配 | 渠道可选择无输出失败免扣费 | 独立评估 |
| 99 | 12-13 | [db1ea6e9](https://github.com/QuantumNous/new-api/commit/db1ea6e9681286687f7ae7956c616fdb4ccbb9d7) | 日志 | 本人用量、RPM 和 TPM 按用户 ID 统计 | 已修复 |
| 100 | 12-13 | [2802c7a9](https://github.com/QuantumNous/new-api/commit/2802c7a9e924d09c6fe3d2551d6ec6f6f8b45ba1) | 运维 | 对外错误与存储诊断隐藏网络细节 | 待核对 |
| 101 | 12-13 | [f895c2e7](https://github.com/QuantumNous/new-api/commit/f895c2e77b98c7f59f2016d9a478a37183cdd03c) | 转发 | Claude 和 Bedrock 按实际送达输出判断重试与结算 | 待核对 |
| 102 | 12-13 | [1e7d0932](https://github.com/QuantumNous/new-api/commit/1e7d0932f4406ec169a805eb2d8ca2f8201eb4ff) | 账号 | 统一账户邮件的发送条件和外部响应 | 独立评估 |
| 103 | 12-13 | [75bc8dcf](https://github.com/QuantumNous/new-api/commit/75bc8dcf80e506f6b10667a4729bac5037f32a70) | 选配 | AstrLink 导入供应商入口 | 独立评估 |
| 104 | 12-14 | [65e80c79](https://github.com/QuantumNous/new-api/commit/65e80c796ab47c42e0e37a27fddf6bf21c6f6b11) | 异构 | 更新渠道免扣费开关的界面测试 | 不适用 |
| 105 | 12-17 | [1ed50703](https://github.com/QuantumNous/new-api/commit/1ed5070315b912e9902e66b4725cefac08ec6dbc) | 任务 | 修复豆包单张参考图和百炼图片模型映射 | 部分修复（豆包单图。本站百炼插件仅提供视频，没有上游图片任务映射入口） |
| 106 | 12-17 | [f45ab1c2](https://github.com/QuantumNous/new-api/commit/f45ab1c2d5ffbf3f7a8ef732a5287767eabef2c2) | 插件 | 任务插件批量查询收集未命中项并支持自定义错误 | 独立评估 |
| 107 | 12-17 | [dcd91be6](https://github.com/QuantumNous/new-api/commit/dcd91be658dfee3f6c933155c9cd56b668698b58) | 转发 | Chat 转 Responses 接受扁平自定义工具和工具选择 | 待核对 |
| 108 | 12-17 | [01432535](https://github.com/QuantumNous/new-api/commit/0143253591179419b6a1a374ee8e350018dd6c66) | 插件 | 插件并发、挂起和空闲池上限可配置 | 独立评估 |

### main 未发版（55 项）

| 序号 | 日期 | 上游提交 | 类别 | 上游变更 | 本站处理 |
| ---: | --- | --- | --- | --- | --- |
| 109 | 12-19 | [bd900c86](https://github.com/QuantumNous/new-api/commit/bd900c868ca578dbb1316288233fa86cacea929d) | 选配 | Gemini Helium 思考等级 | 已修复 |
| 110 | 12-21 | [712452ff](https://github.com/QuantumNous/new-api/commit/712452ffe007248016bf678228210b73af3f1204) | 转发 | 兼容常用 Base64 变体并将无效媒体输入返回 400 | 待核对 |
| 111 | 12-22 | [a301bc17](https://github.com/QuantumNous/new-api/commit/a301bc17decaecce6a2277b7c9a2f793849d5ee0) | 插件 | 百炼语音转写与字段时长限制 | 独立评估 |
| 112 | 12-22 | [74c0c729](https://github.com/QuantumNous/new-api/commit/74c0c729fb9bd1998ea554d4f953ade3fac6b363) | 任务 | 更新 Vidu 并补水印用例 | 已修复 |
| 113 | 12-22 | [820c4e6b](https://github.com/QuantumNous/new-api/commit/820c4e6bca6cf0418627a114f1bf3b268f71d1b0) | 维护 | 发布前核对插件市场同步 | 维护 |
| 114 | 12-22 | [caedc72f](https://github.com/QuantumNous/new-api/commit/caedc72f93b9e2f1fd711b211d8c9215d8ad519d) | 计费 | 订阅额度退款与预扣记录同事务提交 | 已修复 |
| 115 | 12-22 | [0fb8bc03](https://github.com/QuantumNous/new-api/commit/0fb8bc0336a1b4cf98d40c590344d311e7daffd1) | 异构 | Linux amd64 无 AVX 构建兼容性修复 | 不适用 |
| 116 | 12-22 | [ecb04dee](https://github.com/QuantumNous/new-api/commit/ecb04deef2f03522ab460b5032e616d54710f916) | 计费 | 直接写库时资金与令牌差额共同结算 | 部分修复（实时语音按次价格） |
| 117 | 12-22 | [e1f6cc41](https://github.com/QuantumNous/new-api/commit/e1f6cc414f2c70d138d646f9028116e491ada1d9) | 渠道 | 重建渠道缓存时补齐缺失分组映射 | 已修复 |
| 118 | 12-22 | [7ff301fb](https://github.com/QuantumNous/new-api/commit/7ff301fbe98042020ad0b8b62dee51c45b5eed38) | 账号 | 绑定与登录共用一次性验证码逻辑 | 独立评估 |
| 119 | 12-22 | [81ccb574](https://github.com/QuantumNous/new-api/commit/81ccb574d0a4b2f2402e8a901564a855d1328d0d) | 计费 | Gemini 原生按最终生成的图像数量结算 | 待核对 |
| 120 | 12-22 | [69b6fd00](https://github.com/QuantumNous/new-api/commit/69b6fd004ef6e0c797f743c9f1bd46fd31763fa1) | 渠道 | 按管理权限返回渠道配置并隐藏短密钥 | 待核对 |
| 121 | 12-23 | [fe1d2e19](https://github.com/QuantumNous/new-api/commit/fe1d2e19c1148e2d03d8e1f8855935895a770b56) | 计费 | Gemini 断流时保留已预留图片费用 | 待核对 |
| 122 | 12-23 | [eacc5ef5](https://github.com/QuantumNous/new-api/commit/eacc5ef508b531382dd467b252e5d58c45b81007) | 计费 | 音频按次计价传入实际模型价格 | 已修复 |
| 123 | 12-23 | [cfa2d8fc](https://github.com/QuantumNous/new-api/commit/cfa2d8fc33430fc14babd5072d5d2e871ace283c) | 支付 | 各渠道充值入账统一计算，修复 Creem 金额换算 | 独立评估 |
| 124 | 12-23 | [48b80d5d](https://github.com/QuantumNous/new-api/commit/48b80d5d8f5b2e35078aeed47ab73275863b48d0) | 转发 | 非透传 Gemini 规范化内联 Base64 | 待核对 |
| 125 | 12-23 | [850ada42](https://github.com/QuantumNous/new-api/commit/850ada42c0aca2285a00153a76ee152a87c2affc) | 计费 | 钱包直接预扣按数据库余额判断并处理缓存竞态 | 待核对 |
| 126 | 12-23 | [8ee27c64](https://github.com/QuantumNous/new-api/commit/8ee27c64a8dcabe08f591b20249bdb7ad4874130) | 插件 | 插件内联媒体规范化及实例级读取限制 | 独立评估 |
| 127 | 12-23 | [8f7a9d3f](https://github.com/QuantumNous/new-api/commit/8f7a9d3f3ad32af906f6359849ffb1b58926e509) | 运维 | 退出前写回待处理批量账务变更 | 待核对 |
| 128 | 12-23 | [ad1988f7](https://github.com/QuantumNous/new-api/commit/ad1988f70283bc7893d3d69147a789177ac8a55a) | 支付 | Stripe 已支付订单可重试履约并防重复入账 | 独立评估 |
| 129 | 12-23 | [9e6e9e77](https://github.com/QuantumNous/new-api/commit/9e6e9e77ea40a2e61a12aab0e96ebd460d3a73cc) | 选配 | Claude Opus 和 Sonnet 5.6 思考能力 | 已适配（Opus 与 Sonnet 5.6 默认强度、禁用回退及跨协议转换。本站 DTO 无 block_binding） |
| 130 | 12-23 | [96fbc6bb](https://github.com/QuantumNous/new-api/commit/96fbc6bb1aac76bfc5677e59088afd33668bdbf8) | 插件 | 请求插件共享模型匹配并支持正则 | 独立评估 |
| 131 | 12-23 | [7a6baa0c](https://github.com/QuantumNous/new-api/commit/7a6baa0cba5becf8c76ab0352ee3ade0086570d0) | 界面 | 用户抽屉的订阅表格保持宽度 | 已修复 |
| 132 | 12-23 | [1e4ca0b2](https://github.com/QuantumNous/new-api/commit/1e4ca0b24e2972a2c53047923d12b58dcc2c0563) | 维护 | 登录流程过期测试使用保留期常量 | 维护 |
| 133 | 12-23 | [159636f1](https://github.com/QuantumNous/new-api/commit/159636f1da5191f1ee8e2fea1f051d1557097555) | 任务 | Google Veo 使用 sampleCount 传视频数量 | 已修复 |
| 134 | 12-23 | [e45011db](https://github.com/QuantumNous/new-api/commit/e45011db171a61ca6e83926cb47c88f86016d36f) | 选配 | 令牌分组允许恢复为跟随用户分组 | 已修复 |
| 135 | 12-23 | [73d610e3](https://github.com/QuantumNous/new-api/commit/73d610e319117529c33c7f3c751cb878591183b3) | 支付 | 保留结账与手工履约的精确充值数量 | 独立评估 |
| 136 | 12-23 | [ba83a025](https://github.com/QuantumNous/new-api/commit/ba83a025c253a3d213ff355591094857a140983d) | 支付 | Stripe 结账使用实际折扣与数量 | 独立评估 |
| 137 | 12-23 | [eeed74f5](https://github.com/QuantumNous/new-api/commit/eeed74f5f06ab150c11d6b69f034a904b857b692) | 运维 | Compose 增加三分钟优雅停机期 | 待核对 |
| 138 | 12-23 | [e608ed09](https://github.com/QuantumNous/new-api/commit/e608ed091293e2a3871a91fafc05de06fe127527) | 支付 | Pancake 查询订单暂时失败时触发回调重试 | 独立评估 |
| 139 | 12-23 | [97eef98d](https://github.com/QuantumNous/new-api/commit/97eef98d8faba96203a11c0f8ac6be4bb1ac5c51) | 计费 | Responses 按工具用量统计搜索次数 | 待核对 |
| 140 | 12-23 | [b373c5fe](https://github.com/QuantumNous/new-api/commit/b373c5feed4867f920b82c325d2a5cbe8bea603e) | 计费 | Imagen 和即梦按交付图片数结算 | 待核对 |
| 141 | 12-24 | [bce0802e](https://github.com/QuantumNous/new-api/commit/bce0802e6b02de1c062065ae7a0284d184977898) | 计费 | 统一 Responses JSON 和 SSE 搜索计数 | 待核对 |
| 142 | 12-24 | [11976406](https://github.com/QuantumNous/new-api/commit/11976406b1851d6738819a501d01deb458555499) | 支付 | 统一多种支付提供方的报价和下单金额 | 独立评估 |
| 143 | 12-24 | [3ed5604e](https://github.com/QuantumNous/new-api/commit/3ed5604e31c6f1275f904b11a0fb4f4cf76a9024) | 运维 | 隔离批量写入失败并在关闭前写回 | 待核对 |
| 144 | 12-24 | [bd43861a](https://github.com/QuantumNous/new-api/commit/bd43861af9771240c5a09d288f9306a276a152d5) | 选配 | 新增 OpenCode 渠道 | 独立评估 |
| 145 | 12-24 | [d59561fd](https://github.com/QuantumNous/new-api/commit/d59561fd6c62ca09f014fd2ac44639be5fe28762) | 计费 | 结合上游用量与输出结果结算失败请求 | 待核对 |
| 146 | 12-25 | [cf85b18b](https://github.com/QuantumNous/new-api/commit/cf85b18b46a8a1316c51649bc331fa8ec76d8700) | 运维 | 限制看板关闭等待时间并取消未完成写入 | 待核对 |
| 147 | 12-25 | [370cdc90](https://github.com/QuantumNous/new-api/commit/370cdc90939cbd6b2e4d30fd525c33a4abb0cba5) | 转发 | OpenAI 转 Claude 流只发一次 message_start | 已修复 |
| 148 | 12-25 | [26f9a1c8](https://github.com/QuantumNous/new-api/commit/26f9a1c801bee66defd49d7085f7bb24003088f1) | 异构 | 升级 moejs 和 moego 到新预览版 | 不适用 |
| 149 | 12-25 | [4ad62ad8](https://github.com/QuantumNous/new-api/commit/4ad62ad84f00b8cefd7634b31d5367b698616291) | 转发 | 修复 Chat 转 Messages 流事件和历史工具调用 | 待核对 |
| 150 | 12-25 | [faad5a13](https://github.com/QuantumNous/new-api/commit/faad5a136a8d7a7dbc425486b8252326f62d52d2) | 转发 | Responses 流正确传播上游错误 | 待核对 |
| 151 | 12-25 | [dea1ad31](https://github.com/QuantumNous/new-api/commit/dea1ad3149ca7293d65166fe16627d4d20762059) | 转发 | Responses 推理内容避免重复写入 Chat 正文 | 已修复 |
| 152 | 12-25 | [9cf7a50d](https://github.com/QuantumNous/new-api/commit/9cf7a50d0db5fb53acb5bd87df279ebe0ba239b5) | 转发 | 补齐 Responses 缓冲终帧的正文与工具调用 | 待核对 |
| 153 | 12-25 | [2f085577](https://github.com/QuantumNous/new-api/commit/2f085577c1ce238fc66c837964a69154418e0e8f) | 转发 | 保留 Claude 多段思考并在明确结束时补停止原因 | 待核对 |
| 154 | 12-25 | [6190ceaf](https://github.com/QuantumNous/new-api/commit/6190ceaf7a416f2cec75080843810af9d0e629f8) | 转发 | 限制 OpenRouter 上的 Claude 缓存标记 | 待核对 |
| 155 | 12-25 | [7c2758ea](https://github.com/QuantumNous/new-api/commit/7c2758eadae0e335c3aa88d21e9cdff81a80393e) | 转发 | 修正 Responses 转 Chat 的 JSON Schema 层级 | 已修复 |
| 156 | 12-25 | [9f90e336](https://github.com/QuantumNous/new-api/commit/9f90e336892c37fa7b7db89b0f1fdad48eb3a207) | 维护 | 跳过不相关前端检查并行分片测试 | 维护 |
| 157 | 12-26 | [39be81d5](https://github.com/QuantumNous/new-api/commit/39be81d536131002a69e21e3aba77058f9eaa34a) | 转发 | 校验 Claude 工具结束并保留 Responses 流结果 | 待核对 |
| 158 | 12-26 | [d95323c2](https://github.com/QuantumNous/new-api/commit/d95323c269f022b0a9c054d28b8560ac601783b4) | 转发 | OpenRouter Chat 保留 Messages 缓存提示 | 待核对 |
| 159 | 12-26 | [6dc37c48](https://github.com/QuantumNous/new-api/commit/6dc37c4824eac38c146e287104517a61d866a8a5) | 转发 | OpenAI Chat 转换保留 Claude 缓存控制 | 待核对 |
| 160 | 12-26 | [d95c0565](https://github.com/QuantumNous/new-api/commit/d95c05659af6cd1e4d568bc73cccc5dbe80a85f3) | 转发 | 跨 OpenAI 协议保留缓存控制 | 待核对 |
| 161 | 12-26 | [78a63db1](https://github.com/QuantumNous/new-api/commit/78a63db1d35e0cbd31213652ad813648042a7f81) | 转发 | Responses 显式缓存边界映射到原生 Claude | 待核对 |
| 162 | 12-26 | [b0bd33ed](https://github.com/QuantumNous/new-api/commit/b0bd33edb82056855be8c22e3ff70795498cbc51) | 转发 | Messages 缓存边界映射到支持的 OpenAI 端点 | 待核对 |
| 163 | 12-26 | [6a39352e](https://github.com/QuantumNous/new-api/commit/6a39352e3877376fc2b833503d34a0217c18b3e4) | 选配 | 从 Claude 会话派生 OpenAI 提示缓存键，可选启用 | 独立评估 |

## 2026-12-26 核查记录

**变更前** 仓库没有按指定基线追踪上游发版及未发版改动的清单。

**变更后** 记录固定版本范围、逐项原始链接、本站差异与处理状态。后续复核从上文截止提交继续，已撤回的实现不重复移植。
