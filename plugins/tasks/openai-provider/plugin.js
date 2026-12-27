// 仅在管理员选择本插件并填写渠道地址后启用，凭据由宿主添加。
export const meta = {
  apiVersion: 1,
  key: "openai-provider",
  name: "OpenAI 兼容提供商",
  version: "1.0.0",
  author: { name: "NexusTok" },
  relay: [
    "/v1/chat/completions",
    "/v1/responses",
    "/v1/embeddings",
    "/v1/models",
  ].map(path => ({ incoming_path: path, upstream_path: path })),
}
