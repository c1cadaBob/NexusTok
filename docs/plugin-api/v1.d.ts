export type JSONValue = null | boolean | number | string | readonly JSONValue[] | {readonly [key: string]: JSONValue};
export type FileReference = Readonly<{ref: string; field: string; filename: string; mimeType: string; size: number}>;
export type FilePlaceholder = Readonly<{__fileRef: string; encoding: "base64" | "dataUrl"; mimeType?: string; maxBytes?: number}>;
export type DecodedBody =
  | Readonly<{kind: "json"; value: JSONValue}>
  | Readonly<{kind: "form"; fields: Readonly<Record<string, readonly string[]>>}>
  | Readonly<{kind: "multipart"; fields: Readonly<Record<string, readonly string[]>>; files: readonly FileReference[]}>
  | Readonly<{kind: "none"}>;

export interface NativeDecodeContext {method: string; path: string; params: Readonly<Record<string, string>>; query: Readonly<Record<string, readonly string[]>>; body: DecodedBody}
export interface ProtocolDecodeContext extends NativeDecodeContext {protocol: "openai_responses" | "openai_video"; operation: string; model: string; stream: boolean}
export type SubmitIntent = {kind: "submit"; model: string; action?: string; requestBody?: unknown; originTaskIds?: readonly string[]};
export type QueryIntent = {kind: "query"; taskIds: readonly string[]};
export type TaskIntent = SubmitIntent | QueryIntent;
export interface NativeRoute {method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE"; path: string; type: "submit" | "query" | "dynamic"; action?: string; taskIdParam?: string; missing?: "collect"; upstreamError?: "structured"; decode?: string; render: string; models?: readonly string[]}
export type ProtocolName = "openai_responses" | "openai_video";
export type ResponsesMode = "stream" | "sync" | "background";
export type ProtocolClaim =
  | "openai_video"
  | {name: "openai_responses"; supports: readonly ResponsesMode[]; models?: readonly string[]}
  | {name: "openai_video"; models?: readonly string[]};
export type LocalizedText = string | ({ en: string } & Record<string, string>);
export type UsageFieldSchema = {type: "number"; unit: "second" | "count" | "token" | "credit"; description?: LocalizedText} | {type: "boolean"; description?: LocalizedText} | {enum: readonly string[]; description?: LocalizedText; enumLabels?: Readonly<Record<string, LocalizedText>>};
export type UsageExample = {label: string; facts: Readonly<Record<string, string | number>>};
// 2026-12-27 变更前仅描述任务。变更后仅任务要求 models 与 fetchMode，提供商及请求处理入口可独立导出。
export interface ProviderRoute {
  incoming_path: string; upstream_path: string; models?: readonly string[]; converter?: string;
  auth?: {type: "none" | "header" | "query"; name?: string; value?: string};
  default_enabled?: boolean; pass_through_body_enabled?: boolean;
}
export interface ConfigSchema {
  type: "object";
  properties: Record<string, {type: "string" | "number" | "integer" | "boolean" | "array" | "object"; title: LocalizedText; [key: string]: unknown}>;
  required?: readonly string[];
}
export interface RequestContext {
  stage: "ingress" | "request" | "outbound" | "egress" | "prepareRequest";
  format: string; path: string; model: string; attempt: number; group: string;
  channel?: {id: number; type: number}; upstreamModel?: string;
  instance: {id: string; name: string}; config: Readonly<Record<string, JSONValue>>;
}
export interface RequestView {body: Readonly<Record<string, JSONValue>>; headers: Readonly<Record<string, string>>}
export type JSONPatch = {type: "json.patch"; ops: readonly (
  | {op: "add" | "replace" | "test"; path: string; value: JSONValue}
  | {op: "move" | "copy"; path: string; from: string}
  | {op: "remove"; path: string}
)[]};
export type HeaderPatch = {type: "header.patch"; set?: Record<string, string>; remove?: readonly string[]};
export type RequestDecision<T> = {action: "continue"; effects?: readonly T[]} | {action: "reject"; code: string};
export declare function ingress(ctx: RequestContext, req: RequestView): RequestDecision<JSONPatch>;
export declare function request(ctx: RequestContext, req: RequestView): RequestDecision<{type: "reasoning.set"; effort: string; override?: boolean}>;
export declare function outbound(ctx: RequestContext, req: RequestView): RequestDecision<JSONPatch | HeaderPatch>;
export declare function egress(ctx: RequestContext, req: RequestView): RequestDecision<never>;
export declare function prepareRequest(ctx: RequestContext, req: RequestView & {path: string; upstreamPath: string; model: string; stream: boolean}): void | {effects?: readonly (JSONPatch | HeaderPatch)[]};
// 2026-12-27 变更前只提供请求准备。变更后按路由使用 plugin 或宿主转换器加 +plugin。
export interface ConvertContext {
  readonly path: string;
  readonly baseUrl: string;
  readonly stream: boolean;
  readonly config: Readonly<Record<string, JSONValue>>;
  readonly state: JSONValue;
}
export type ProviderResponse = {
  status: number;
  headers: Partial<Record<"Content-Type" | "Retry-After", string>>;
} & ({body: string; bodyBase64?: never} | {bodyBase64: string; body?: never});
export type ProviderBody = string | Readonly<Record<string, JSONValue>>;
export type ProviderEvent = {event?: string; data: string; done?: never} | {done: true; event?: never; data?: never};
export type ConvertError = {message: string; status?: number; type?: string; code?: string};
export type ConvertResult = {body: ProviderBody; contentType?: string; error?: never} | {error: ConvertError; body?: never; contentType?: never};
export type StreamResult =
  | {events?: readonly {event?: string; data: ProviderBody}[]; state?: JSONValue; body?: never; error?: never}
  | {body: ProviderBody; contentType?: string; state?: JSONValue; events?: never; error?: never}
  | {error: ConvertError; body?: never; events?: never; state?: never};
export declare function convertResponse(ctx: ConvertContext, input: ProviderResponse): ConvertResult;
export declare function convertStreamEvent(ctx: ConvertContext, input: ProviderEvent): StreamResult;
export interface Meta {sortPriority?: number; website?: string; apiVersion: 1; key: string; name: string; icon?: string; description?: LocalizedText; version: string; author: {name: string; url?: string}; baseUrl?: string; channelTypes?: readonly number[]; models?: readonly string[]; relay?: readonly ProviderRoute[]; optional?: boolean; scope?: {models?: readonly string[]; channelTypes?: readonly number[]}; configSchema?: ConfigSchema; channelConfig?: ConfigSchema; fetchMode?: "per_task" | "batch"; allowedHosts?: readonly string[]; routes?: readonly NativeRoute[]; protocols?: readonly ProtocolClaim[]; usageSchema?: Readonly<Record<string, UsageFieldSchema>>; usageExamples?: readonly UsageExample[]; auth?: "none" | "api_key" | "vertex_oauth" | {type: "none" | "api_key" | "oauth2_jwt"}}
export interface TaskView {task_id: string; status: string; progress?: string; fail_reason?: string; created_at?: number; updated_at?: number; data?: unknown; properties?: Record<string, unknown>}
export interface DriverContext {requestBody: unknown; requestHeaders: Readonly<Record<string, string>>; action: string; model: string; upstreamModel: string; baseUrl: string; apiKey?: string; authHeader: string; files: readonly FileReference[]; publicTaskId: string; originTasks?: readonly {taskId: string; upstreamTaskId: string; action: string; status: string; data: unknown}[]}
export interface TaskQueryContext {taskId: string; publicTaskId: string; action: string; model: string; upstreamModel: string; baseUrl: string; apiKey?: string; authHeader: string; auth?: unknown; data: unknown; state: unknown}
export interface BatchQueryContext {baseUrl: string; apiKey?: string; authHeader: string; auth?: unknown; tasks: readonly TaskQueryContext[]}
export type HookHTTPResponse = {readonly status: number; readonly headers: Readonly<Record<string, string>>}
export interface RequestDescriptor {url: string; method?: string; headers?: Record<string, string>; /** JSON body may contain FilePlaceholder objects at any depth; the host replaces each with a Base64 or data-URL string. */ body?: unknown; credentialless?: boolean; action?: string; model?: string; rewriteModel?: string; bodyType?: "json" | "multipart"; parts?: readonly {name: string; value?: unknown; fileRef?: string; filename?: string}[]}
export interface UpstreamResponse {statusCode: number; headers: Readonly<Record<string, readonly string[]>>; body: unknown}
export interface NormalizedTaskResult {taskId?: string; status: "NOT_START" | "SUBMITTED" | "QUEUED" | "IN_PROGRESS" | "SUCCESS" | "FAILURE" | "UNKNOWN"; progress?: string; reason?: string; url?: string; remoteUrl?: string; completionTokens?: number; totalTokens?: number}
export interface TaskArtifact {key: string; type: "video" | "audio" | "image" | "file"; mimeType?: string}
export declare const meta: Meta;
export declare const native: Record<string, ((ctx: NativeDecodeContext) => TaskIntent) | ((ctx: NativeDecodeContext & {missedTaskIds?: readonly string[]}, task: TaskView | readonly TaskView[]) => unknown)> & {error?: (ctx: NativeDecodeContext, error: {code: string; message: string; httpStatus: number; retryable: boolean; requestId: string; upstream?: {status: number; code?: number | string; retryAfter?: string}}) => unknown};
export declare const protocols: {
  openai_responses?: {decodeRequest(ctx: ProtocolDecodeContext): SubmitIntent; renderEvents?(ctx: unknown, task: TaskView, previousState: unknown): unknown; renderFinal?(ctx: unknown, task: TaskView): unknown};
  openai_video?: {decodeRequest(ctx: ProtocolDecodeContext): SubmitIntent; render(ctx: unknown, task: TaskView): unknown};
};
export declare function buildSubmitRequest(ctx: DriverContext): RequestDescriptor;
export declare function parseSubmitResponse(ctx: DriverContext, response: UpstreamResponse): {taskId: string; taskData?: unknown; immediate?: NormalizedTaskResult; state?: unknown};
export declare function buildQueryRequest(ctx: TaskQueryContext): RequestDescriptor;
export declare function buildBatchQueryRequest(ctx: BatchQueryContext, tasks: readonly TaskQueryContext[]): RequestDescriptor;
export declare function parseTaskResult(ctx: TaskQueryContext, body: unknown, response: HookHTTPResponse): NormalizedTaskResult;
export declare function parseBatchResult(ctx: BatchQueryContext, body: unknown, response: HookHTTPResponse): readonly (NormalizedTaskResult & {taskId: string; data?: unknown; state?: unknown})[];
export declare function extractUsage(ctx: DriverContext & {usagePurpose?: "facts" | "billing_ratios"}): Readonly<Record<string, string | number | boolean>> | null;
export declare function extractUsageOnSubmit(ctx: DriverContext, taskData: unknown): Readonly<Record<string, string | number | boolean>> | null;
export declare function extractUsageOnComplete(task: TaskView, result: NormalizedTaskResult, data: unknown): Readonly<Record<string, string | number | boolean>> | null;
export declare function listArtifacts(task: {taskId: string; status: string; action: string; data: unknown; producerVersion: string}): readonly TaskArtifact[];
export declare function buildContentRequest(ctx: DriverContext & {artifactKey: string; data: unknown; state?: unknown; upstreamTaskId: string; clientRequest: {method: "GET" | "HEAD"; headers: Readonly<Record<string, string>>}}): RequestDescriptor;
