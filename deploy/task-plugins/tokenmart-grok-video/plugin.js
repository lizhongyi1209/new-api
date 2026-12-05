// Grok Imagine video 1.5 on ServiceInference (TokenMart) channels.
// It replaces the built-in ServiceInference adaptor's submit and poll for
// grok-imagine-video-1.5. The channel's adaptor still validates the request
// (generation, edit or extension) and builds the vendor body
// (ctx.officialRequest), and the gateway keeps that adaptor's create and query
// responses, so clients see no change.
//
// Usage is what the request asks for, as before: generation bills its seconds
// at the resolution's rate plus each input image, extension bills the
// extended seconds, and editing is one flat charge.
export const meta = {
  apiVersion: 1,
  key: "tokenmart-grok-video",
  name: "TokenMart Grok Video",
  description: { en: "Grok Imagine video on ServiceInference channels", zh: "ServiceInference 渠道的 Grok Imagine 视频" },
  version: "1.1.0",
  icon: "Grok",
  author: { name: "O1Key" },
  fetchMode: "per_task",
  auth: "api_key",
  models: ["grok-imagine-video-1.5"],
  usageSchema: {
    seconds: { type: "number", unit: "second", description: { en: "Billable video duration", zh: "计费视频时长" } },
    resolution: { enum: ["480p", "720p", "1080p"], description: { en: "Output video resolution", zh: "输出视频分辨率" } },
    operation: {
      enum: ["generate", "edit", "extend"],
      description: { en: "Video operation", zh: "视频操作" },
      enumLabels: { generate: { en: "Generate", zh: "生成" }, edit: { en: "Edit", zh: "编辑" }, extend: { en: "Extend", zh: "延长" } },
    },
    input_images: { type: "number", unit: "count", description: { en: "Input images", zh: "输入图片数量" } },
  },
  usageExamples: [{ label: "480p · 8s", facts: { seconds: 8, resolution: "480p", operation: "generate", input_images: 0 } }],
};

function base(ctx) {
  return ctx.baseUrl.replace(/\/+$/, "");
}

function headers(ctx) {
  return { "Content-Type": "application/json", Accept: "application/json", Authorization: "Bearer " + ctx.apiKey };
}

export function buildSubmitRequest(ctx) {
  if (!ctx.officialRequest) throw new Error("This plugin requires a ServiceInference channel");
  return { method: "POST", url: base(ctx) + "/v1/video/generate", headers: headers(ctx), body: ctx.officialRequest };
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const body = ctx.officialRequest || {};
  const duration = typeof body.duration === "number" ? body.duration : null;
  if (ctx.action === "videoEdit") return { seconds: 0, resolution: "480p", operation: "edit", input_images: 0 };
  if (ctx.action === "videoExtend") return { seconds: duration === null ? 6 : duration, resolution: "480p", operation: "extend", input_images: 0 };
  const resolution = body.resolution === "720p" || body.resolution === "1080p" ? body.resolution : "480p";
  const images = (body.reference_images || []).length + (body.image ? 1 : 0);
  return { seconds: duration === null ? 8 : duration, resolution: resolution, operation: "generate", input_images: images };
}

export function parseSubmitResponse(_ctx, resp) {
  const body = resp.body;
  const task = body && typeof body === "object" ? body.task || {} : {};
  if (!String(task.id || "").trim()) throw new Error("task id is empty");
  return { taskId: task.id, taskData: body };
}

export function buildQueryRequest(ctx) {
  return { method: "GET", url: base(ctx) + "/v1/video/tasks/" + encodeURIComponent(ctx.taskId), headers: headers(ctx) };
}

function videoTask(body) {
  const wrapped = body && typeof body.task === "object" && body.task !== null ? body.task : null;
  if (wrapped && (String(wrapped.id || "").trim() || String(wrapped.status || "").trim())) return wrapped;
  return body || {};
}

function goJSON(value) {
  if (value === null || typeof value !== "object") return JSON.stringify(value);
  if (Array.isArray(value)) return "[" + value.map(goJSON).join(",") + "]";
  return "{" + Object.keys(value).sort().map(function (key) { return JSON.stringify(key) + ":" + goJSON(value[key]); }).join(",") + "}";
}

function upstreamError(value) {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  if (typeof value === "object" && !Array.isArray(value)) {
    if (typeof value.message === "string" && value.message.trim()) return value.message;
    if (typeof value.error === "string" && value.error.trim()) return value.error;
  }
  return goJSON(value).replace(/</g, "\\u003c").replace(/>/g, "\\u003e").replace(/&/g, "\\u0026");
}

export function parseTaskResult(_ctx, body) {
  const task = videoTask(body);
  const metadata = task.metadata || {};
  switch (String(task.status || "").trim().toLowerCase()) {
    case "pending":
    case "queued":
    case "submitted":
      return { taskId: task.id || "", status: "QUEUED", progress: "20%" };
    case "preparing":
      return { taskId: task.id || "", status: "IN_PROGRESS", progress: "0%" };
    case "processing":
    case "running":
    case "in_progress":
      return { taskId: task.id || "", status: "IN_PROGRESS", progress: "50%" };
    case "completed":
    case "succeeded":
    case "success": {
      let url = (task.outputs || [])[0] || "";
      if (!url && task.content) url = task.content.url || "";
      if (!url && metadata.video) url = metadata.video.url || "";
      if (!url && metadata.content) url = metadata.content.url || "";
      return { taskId: task.id || "", status: "SUCCESS", progress: "100%", url: url };
    }
    case "failed":
    case "failure":
    case "error":
    case "cancelled":
    case "canceled":
      return { taskId: task.id || "", status: "FAILURE", progress: "100%", reason: upstreamError(task.error) || "task failed" };
    default:
      return { taskId: task.id || "", status: "IN_PROGRESS", progress: "30%" };
  }
}

// The task log previews the stored poll response's video. The URL is the
// upstream's own link (a signed link expires about a day after completion),
// so it is fetched without the channel credentials.
function artifactVideoUrl(task) {
  if (task.status !== "SUCCESS") return "";
  const result = parseTaskResult(task, task.data || {});
  return result.status === "SUCCESS" ? String(result.url || "").trim() : "";
}

export function listArtifacts(task) {
  return /^https?:\/\//i.test(artifactVideoUrl(task)) ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

export function buildContentRequest(ctx) {
  const url = ctx.artifactKey === "video" ? artifactVideoUrl(ctx) : "";
  if (!/^https?:\/\//i.test(url)) throw new Error("artifact_not_found");
  return { url: url, method: ctx.clientRequest.method, credentialless: true };
}
