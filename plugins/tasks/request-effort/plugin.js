// 仅为未显式指定推理强度的文本模型补默认值，实例由管理员按模型配置。
export const meta = {
  apiVersion: 1,
  key: "request-effort",
  name: "默认推理强度",
  version: "1.0.0",
  author: { name: "NexusTok" },
  configSchema: {
    type: "object",
    properties: {
      effort: {
        type: "string",
        title: "推理强度",
        enum: ["low", "medium", "high"],
        default: "medium",
      },
    },
  },
}

export function request(ctx) {
  if (!["openai", "openai_responses", "claude", "gemini"].includes(ctx.format)) {
    return { action: "continue" }
  }
  return {
    action: "continue",
    effects: [{ type: "reasoning.set", effort: ctx.config.effort }],
  }
}
