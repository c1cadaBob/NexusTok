# NexusTok 插件 API v1

> 文档状态：代码事实基线
> 事实基线日期：2026-12-27
> 主要代码来源：`pkg/jsplugin/`、`plugins/tasks/`、`controller/plugin_protocol.go`、`router/task-plugin-protocol-router.go`、`model/task_plugin.go`
> 关联架构文档：[`../architecture/tasks-and-plugins.md`](../architecture/tasks-and-plugins.md)、[`../architecture/billing-and-quota.md`](../architecture/billing-and-quota.md)、[`../architecture/provider-capability-matrix.md`](../architecture/provider-capability-matrix.md)

单文件同步 ECMAScript 模块通过 `meta.apiVersion: 1` 声明版本。元数据见 [JSON Schema](./v1.schema.json)，入口签名见 [类型声明](./v1.d.ts)。宿主还会在载入时检查导出函数、路由冲突及配置约束。

## 2026-12-27 提供商插件和请求处理插件

**变更前** v1 仅包含异步任务接口。

**变更后** 支持仅声明 `meta.relay` 的提供商、仅导出请求处理函数的插件，以及与任务组合的模块。三类共享插件管理和启停流程。下方任务生命周期、凭据上下文及产物约定只适用于任务入口。普通转发使用[提供商及请求处理协议](./v1.md#2026-12-27-提供商插件和请求处理插件)，操作步骤见[插件管理](../architecture/tasks-and-plugins.md#2026-12-27-提供商插件和请求处理插件)。

## Contract and lifecycle

Every task plugin exports `meta`, `buildSubmitRequest`, `parseSubmitResponse`, and
`parseTaskResult`. A `per_task` plugin also exports `buildQueryRequest`; a
`batch` plugin exports `buildBatchQueryRequest` and `parseBatchResult`.
`meta.author.name` is required and `meta.author.url`, when present, must be an
absolute HTTP(S) URL. 脚本声明的作者和市场索引中的作者均为展示信息，本站不验证发布者身份。
Plugins may declare authenticated vendor-native `meta.routes` and claim
host-owned names through `meta.protocols`. Submit and dynamic routes name a
`native` decoder and presenter; query routes name only a presenter. Protocol
bindings are registered once by the host registry, and protocol decoders receive
the host-parsed `body` union plus the pinned model. Shared protocol hooks are
synchronous transformations; Go owns connections and wire framing.

The host selects a channel, invokes the request-building hook, validates the
returned URL against the channel host, performs HTTP, and gives the decoded
response to the matching parse hook. It owns persistence, retries, polling,
billing, and settlement. Plugins only transform data and report usage facts.
See [v1.d.ts](./v1.d.ts) for signatures and
[v1.schema.json](./v1.schema.json) for machine-readable shapes.

Plugins that expose task outputs export `listArtifacts(task)` and
`buildContentRequest(ctx)` together. Artifacts are projected on explicit reads
from persisted `Task.Data`; they are never stored as a second source of truth.
The list contains only stable `key`, `type`, and optional `mimeType` fields.
The content hook receives the selected key, raw decoded task data, the explicit
private upstream task id, the producer plugin version, channel authentication,
and a safe client Range/conditional-header subset. Its URL and headers exist
only for that proxy request.

When a Responses observation reaches persisted `SUCCESS`, the host also runs
the pinned plugin's `listArtifacts` and injects a read-only
`ctx.artifacts[key] = {key, type, mimeType?, url}` map into `renderEvents` or
`renderFinal`. Each `url` is a long-lived host-signed capability URL, never the
provider URL from `Task.Data`. Nonterminal and failed tasks receive no artifact
map. Capability construction or rendering failure fails only that Responses
observation; it cannot change the task, billing settlement, or refunds.
The absolute URL uses `TaskPublicAddress`, falling back only to
`ServerAddress`; multi-node deployments must share the effective
`CRYPTO_SECRET`.
Dashboard artifact reads return each `content_url` (or the legacy
`legacy_content_url`) directly, without a temporary URL exchange. Capability
generation and verification are stateless and have no expiry; after
verification the host still loads the task, owner, and plugin needed to serve
the artifact. Rotating `CRYPTO_SECRET` invalidates issued URLs. The `access`
query is redacted before request logging.
Deployment boundaries and concurrency environment variables are documented in
[v1.md](./v1.md#generic-task-management-api).

The host requires `protocols.openai_video.render` to return a JSON object and
preserves provider extensions, including output URLs and metadata. Plugins may
return `task.data` to expose the latest persisted upstream snapshot. The host
still overwrites `id`, `object`, `model`, `status`, `progress`, `created_at`, and
`completed_at`, and removes legacy `task_id`. This is field-level projection,
not byte-for-byte HTTP forwarding: known private task IDs are replaced before
rendering, polling may redact inline video data, and retrieval reads the latest
saved snapshot rather than issuing a new upstream request. Artifact content
endpoints remain available for proxied downloads.

Provider-authenticated content URLs must use the channel base host or a
plugin-declared `meta.allowedHosts` entry. A public dynamic CDN URL may instead
set `credentialless: true`; the host then permits only GET/HEAD with no
plugin-supplied headers or body and applies SSRF checks to the initial URL and
every redirect.

Registry publication is generation-atomic. A request pins one plugin generation
for its full lifetime, while background polling may use a later active plugin
version. New versions must continue parsing responses for in-flight tasks.
Root administrators can inspect the local node with
`GET /api/plugin/task/runtime/status`. The response includes the node-local generation,
a deterministic revision of the active database overrides, the latest rebuild
outcome, and plugin-level compile or routing errors. Generation numbers are
local to a node; compare database revisions when diagnosing rollout lag between
nodes. If the database snapshot is temporarily unavailable, the endpoint keeps
serving node-local state and the last known revision with `database_error` set.

For live diagnosis, start the process with `DEBUG=true` and filter logs on
`task_plugin`. Plugin registry, routing, endpoint ownership, channel selection,
submit durability, polling adapters, and protocol observation emit safe
key/value lifecycle events. Request-context events carry the request id;
scheduled, background, and context-less work is labeled `SYSTEM`. Plugin
`console.log` output is also forwarded in DEBUG mode. Hook-time output is
prefixed with plugin key/version; module-initialization output may have an empty
identity during initial upload validation. Do not print credentials, headers,
request bodies, upstream payloads, or private URLs from plugin code; free-form
console output cannot be redacted by the host.

## Fixtures and dry runs

A fixture case is `{name?, hook, member?, args, expected?, expectedError?}`.
Keep deterministic cases for every exported hook, its main error branch, batch
behavior, renderers, usage, and content requests. Run a fixture locally with:

```sh
nexustok plugin lint plugin.js
nexustok plugin test plugin.js --fixture golden.json
```

Root administrators can open the plugin detail Sandbox tab, choose a hook, and
submit an `args` JSON array. `POST /api/plugin/task/:key/dryrun` compiles the
active database source or factory source in a temporary registry and invokes
only that synchronous function. Dry runs never execute a request descriptor and
therefore never contact an upstream service.

## Upload and release

Upload from the root-only task plugin page or `POST /api/plugin/task` with
`{"source":"...","remark":"..."}`. The server compiles the module, validates
v1 metadata and required exports, and rejects invalid source before saving it.
Use semantic plugin versions. Reusing a key/version with different source is
rejected; activate or roll back a stored version through the management page.

For a third-party platform, create a channel of type `Task Plugin`, select the
plugin key, provide an explicit base URL, and configure models. Clients may use
the plugin's declared native routes. The generic management surface remains
`POST /v1/tasks/:pluginKey`, `GET /v1/tasks/:taskId`, and
`GET /v1/tasks/:taskId/artifacts` plus
`GET|HEAD /v1/tasks/:taskId/artifacts/:key/content`.

## Security boundary

Plugins have no `fetch`, filesystem, `require`, imports, async functions, or
environment access. The host limits execution time, concurrency, input size,
allowed request hosts, and resolves OAuth credentials outside JavaScript.
Multipart files enter JavaScript only as opaque references.

This is not a hard memory-isolation boundary. A plugin sees data needed for the
current request and can influence an authenticated upstream request. Uploading a
plugin is an administrator-level trust decision equivalent to configuring a
channel credential. Review source and version diffs before activation. Never run
untrusted plugins merely because they compile.

Usage hooks may return facts such as seconds, resolution, or upstream units, but
must never calculate prices or attempt quota settlement. The host owns all
pricing and clamps billing conversions.

## 与架构文档的关系

本文和[`v1.md`](./v1.md)、Schema、TypeScript 声明共同保留插件 Manifest、协议、字段和安全边界等详细契约；架构文档说明插件在任务提交、轮询、Responses、Artifact、计费和版本 pinning 中的整体位置。修改契约时必须在同一次功能提交中同步这些文件。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-09-25 | 补充架构索引与元信息 | 已有插件契约没有统一事实基线和架构入口 | 增加事实基线、代码来源、架构分工和变更记录；保留现有英文契约 | Sobek 插件、任务协议、Artifact、计费和版本发布 | `pkg/jsplugin/`、`router/task-plugin-protocol-router.go`、`model/task_plugin.go` 静态核对 |

## 2026-12-26 异步任务满进度与终态

**变更前** 进度先到 100% 会使任务脱离轮询和超时扫描。

**变更后** 宿主的任务存在性检查、轮询和超时查询统一按状态索引区间排除 SUCCESS 和 FAILURE。100% 的非终态任务仍需取得终态，超时条件仍为提交时间严格早于截止时间。插件接口、租约、CAS 与结算规则不变。

## 2026-12-26 修正 Veo 视频数量参数并统一 Vidu 结果和产物地址

**变更前** Google Veo 写入 numberOfVideos，可能与 metadata 中的数量冲突。Vidu 的结果和下载仅识别原视频地址。

**变更后** 内置 Google Veo 删除旧数量参数并固定 sampleCount 为 1。内置 Vidu 的结果和下载优先选取非空 watermarked_url，缺失或空白时回退到 url。两个内置插件版本均为 1.0.3，不覆盖自定义插件。

## 2026-12-27 私有渠道产物

**变更前** 私有渠道的插件下载也被公共抓取策略拦截。

**变更后** [同源渠道内容请求](./v1.md#2026-12-27-任务内容请求的渠道边界)可复用渠道客户端。无凭据请求和额外允许的主机不享有此例外。

## 2026-12-27 插件失败信息

**变更前** 插件运行时和任务视图可能返回连接错误原文。

**变更后** 宿主处理插件错误及失败任务中的诊断，业务媒体链接沿用原协议。详见[插件失败信息与任务数据](v1.md#2026-12-27-插件失败信息与任务数据)。

## 2026-12-27 区分模型与任务的 404

**变更前** 原生路由错误码无法区分模型未配置和任务不存在。

**变更后** 提交阶段识别 `model_not_found`，查询阶段保留 `task_not_found`。详见[原生路由的模型错误](v1.md#2026-12-27-原生路由的模型错误)。

## 2026-12-27 插件批量查询、错误字段和 Sobek 资源限制

**变更前** 动态查询缺少任意任务即返回 404。插件无法区分部分上游拒绝原因。执行槽默认 8，排队数和空闲池没有独立上限，宿主无限制读取提交和轮询响应。

**变更后** 动态路由可选 missing=collect，按原顺序保留可见任务及重复项，ctx.missedTaskIds 按首次出现去重，未找到、其他用户和其他平台统一处理，全部未命中时传空任务数组。默认仍为 404。提交路由可选 upstreamError=structured，要求 native.error，当前尝试的 error.upstream 仅含 status、合法 retryAfter 及 400/422 的受限 code。每个引擎的 PLUGIN_CONCURRENCY 默认 8、最高 128，PLUGIN_MAX_PARKED 控制等待数量，默认取 64 与并发数四倍的较大值，最高 4096。PLUGIN_IDLE_POOL_SIZE 默认 2，负数禁用，上限为并发数。空闲实例使用弱引用，超时与取消中断的实例不复用。提交成功和轮询响应受 MAX_FILE_DOWNLOAD_MB 限制，默认 64 MiB，提交错误响应最多读取 64 KiB。仅允许十进制秒数或 HTTP 日期作为重试提示。错误码允许 32 位有符号整数，或 invalid_request_error、invalid_parameter、invalid_value、content_policy_violation。未开启结构化选项时沿用旧错误格式。认证失败仍由宿主处理。

## 2026-12-27 插件市场与版本管理

**变更前** 管理端支持单个插件的源码上传、市场安装与手动激活。索引缺少撤回提示和批量升级入口。

**变更后** 三类插件共用[市场索引和版本接口](./v1.md#2026-12-27-插件市场与版本管理)。超级管理员可在「插件管理」筛选同一来源的更新、检查源码与版本说明、确认升级、回退或删除非当前版本。市场安装逐个保存并切换，手动上传后续版本仍只保存。脚本 API、函数签名、Manifest Schema 与类型声明不变。参见[批量跳过条件和回退步骤](../architecture/tasks-and-plugins.md#2026-12-27-插件市场与版本管理)。

## 2026-12-27 插件响应与流式转换

**变更前** 提供商只能准备出站请求，沙箱不列出响应函数。

**变更后** 在类型 61 提供商的 `meta.relay` 路由上设置 `converter: "plugin"` 或使用宿主转换器名加 `+plugin`，实现 `convertResponse` 和适用的 `convertStreamEvent`。可在插件详情的沙箱逐次试运行。见[完整示例、状态和失败处理](./v1.md#2026-12-27-插件响应与流式转换)及[启用和回退](../architecture/tasks-and-plugins.md#2026-12-27-插件响应与流式转换)。已有插件无需修改。
