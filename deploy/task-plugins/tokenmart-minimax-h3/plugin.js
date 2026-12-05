// MiniMax H3 video on ServiceInference (TokenMart) channels.
// It replaces the built-in ServiceInference adaptor's submit, poll and usage
// for the MiniMax H3 models. The channel's adaptor still validates the request
// and builds the vendor body (ctx.officialRequest), and the gateway keeps that
// adaptor's create and query responses, so clients see no change.
//
// Usage follows MiniMax's per-second price list: output seconds and reference
// video seconds at the resolution's rate, plus each input image beyond the
// five free ones. H3-Max bills output seconds only.
const standardModels = ["minimax-h3", "minimax-h3-highspeed", "minimax-h3-lite"];
const maxModels = ["minimax-h3-max"];
const models = standardModels.concat(maxModels);
const freeImages = 5;
const maxSeconds = 15;
const maxImages = 9;

function resolutionsFor(model) {
  return String(model || "").toLowerCase() === "minimax-h3" ? ["768P", "2K"] : ["480P", "768P"];
}

const fields = {
  seconds: { type: "number", unit: "second", description: { en: "Output video duration", zh: "输出视频时长" } },
  input_video_seconds: { type: "number", unit: "second", description: { en: "Reference video duration", zh: "参考视频时长" } },
  billed_images: { type: "number", unit: "count", description: { en: "Input images beyond the 5 free ones", zh: "超出免费 5 张的输入图片数" } },
};

function resolution(values) {
  return { enum: values, description: { en: "Output video resolution", zh: "输出视频分辨率" } };
}

export const meta = {
  apiVersion: 1,
  key: "tokenmart-minimax-h3",
  name: "TokenMart MiniMax H3",
  description: { en: "MiniMax H3 video on ServiceInference channels", zh: "ServiceInference 渠道的 MiniMax H3 视频" },
  version: "1.1.0",
  icon: "Minimax.Color",
  author: { name: "O1Key" },
  fetchMode: "per_task",
  auth: "api_key",
  models: models,
  usageSchema: { seconds: fields.seconds, input_video_seconds: fields.input_video_seconds, billed_images: fields.billed_images, resolution: resolution(["480P", "768P"]) },
  usageExamples: [{ label: "768P · 5s", facts: { seconds: 5, input_video_seconds: 0, billed_images: 0, resolution: "768P" } }],
  usageProfiles: [
    {
      models: ["minimax-h3"],
      schema: { seconds: fields.seconds, input_video_seconds: fields.input_video_seconds, billed_images: fields.billed_images, resolution: resolution(["768P", "2K"]) },
      examples: [{ label: "768P · 5s", facts: { seconds: 5, input_video_seconds: 0, billed_images: 0, resolution: "768P" } }],
    },
    {
      models: maxModels,
      schema: { seconds: fields.seconds, resolution: resolution(["480P", "768P"]) },
      examples: [{ label: "768P · 5s", facts: { seconds: 5, resolution: "768P" } }],
    },
  ],
};

function isMax(model) {
  return maxModels.indexOf(String(model || "").toLowerCase()) >= 0;
}

function isMiniMax(model) {
  return models.indexOf(String(model || "").trim().toLowerCase()) >= 0 || String(model || "").trim().toLowerCase() === "minimax-h3-max-turbo";
}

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

function billedImages(model, images) {
  if (isMax(model)) return 0;
  return Math.max(0, Math.min(images, maxImages) - freeImages);
}

// The channel adaptor has validated the request: duration, resolution and
// media. The reservation bills the requested output and images; reference
// video is billed on completion, as before.
export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const body = ctx.officialRequest || {};
  const model = ctx.upstreamModel || body.model;
  let images = 0;
  for (const item of body.content || []) {
    if (item && item.type === "image_url") images++;
  }
  const facts = { seconds: Math.max(0, Number(body.duration) || 0), resolution: String(body.resolution || "") };
  if (!isMax(model)) {
    facts.input_video_seconds = 0;
    facts.billed_images = billedImages(model, images);
  }
  return facts;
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
  const reason = upstreamError(task.error);
  if (isMiniMax(task.model || metadata.model) && reason) return { taskId: task.id || "", status: "FAILURE", progress: "100%", reason: reason };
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
      return { taskId: task.id || "", status: "FAILURE", progress: "100%", reason: reason || "task failed" };
    default:
      return { taskId: task.id || "", status: "IN_PROGRESS", progress: "30%" };
  }
}

function integer(value) {
  const n = Number(value);
  return Number.isFinite(n) ? Math.trunc(n) : 0;
}

// Completion bills the provider's reported seconds and images. Quantities it
// does not report keep the request's values.
export function extractUsageOnComplete(ctx, _result, body) {
  const task = videoTask(body);
  const metadata = task.metadata || {};
  const usage = metadata.usage || task.usage || null;
  const model = isMiniMax(task.model) ? String(task.model).toLowerCase() : ctx.upstreamModel;
  let seconds = integer(task.duration_seconds);
  if (integer(metadata.duration) > 0) seconds = integer(metadata.duration);
  let inputVideo = 0;
  let images = 0;
  if (usage) {
    if (integer(usage.output_seconds) > 0) seconds = integer(usage.output_seconds);
    inputVideo = integer(usage.input_seconds);
    if (inputVideo === 0 && integer(usage.total_seconds) > seconds) inputVideo = integer(usage.total_seconds) - seconds;
    images = integer(usage.input_image_count);
  }
  const facts = {};
  if (seconds > 0) facts.seconds = Math.min(seconds, maxSeconds);
  const reported = String(metadata.resolution || task.resolution || "").trim().toUpperCase();
  if (reported) facts.resolution = reported;
  if (!isMax(model)) {
    facts.input_video_seconds = Math.min(Math.max(inputVideo, 0), maxSeconds);
    if (images > 0) facts.billed_images = billedImages(model, images);
  }
  return facts;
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
