// Seedance MAX (v2) video on ServiceInference (TokenMart) channels.
// It replaces the built-in ServiceInference adaptor's submit, poll and usage
// for the -max models. The channel's adaptor still validates the request and
// builds the vendor body (ctx.officialRequest), and the gateway keeps that
// adaptor's create and query responses, so clients see no change.
const doubaoModels = [
  "doubao-seedance-2-0-260128-max",
  "doubao-seedance-2-0-fast-260128-max",
  "doubao-seedance-2-0-mini-260615-max",
  "doubao-seedance-2-5-260628-max",
  "doubao-seedance-2-5-flash-261115-max",
];
const dreaminaModels = [
  "dreamina-seedance-2-0-260128-max",
  "dreamina-seedance-2-0-fast-260128-max",
  "dreamina-seedance-2-0-mini-260615-max",
  "dreamina-seedance-2-5-260628-max",
  "dreamina-seedance-2-5-flash-261115-max",
];
const models = doubaoModels.concat(dreaminaModels);
const fullResolutions = ["480p", "720p", "1080p", "4k"];

function resolutionsFor(model) {
  const name = String(model || "").toLowerCase();
  if (name.indexOf("seedance-2-5") >= 0) return ["480p", "720p", "1080p"];
  if (name.indexOf("fast") >= 0 || name.indexOf("mini") >= 0) return ["480p", "720p"];
  return fullResolutions;
}

function schema(resolutions) {
  return {
    tokens: { type: "number", unit: "token", description: { en: "Billing tokens", zh: "计费 Token" } },
    resolution: { enum: resolutions, description: { en: "Output video resolution", zh: "输出视频分辨率" } },
    video_input: {
      enum: ["none", "video"],
      description: { en: "Reference video input", zh: "参考视频输入" },
      enumLabels: { none: { en: "No reference video", zh: "无参考视频" }, video: { en: "With reference video", zh: "有参考视频" } },
    },
  };
}

const examples = [
  { label: "720p · 5s", facts: { tokens: 108000, resolution: "720p", video_input: "none" } },
  { label: "720p · 5s + 4s input", facts: { tokens: 194400, resolution: "720p", video_input: "video" } },
];

function profile(filter, resolutions) {
  return { models: models.filter(filter), schema: schema(resolutions), examples: examples };
}

export const meta = {
  apiVersion: 1,
  key: "tokenmart-seedance",
  name: "TokenMart Seedance",
  description: { en: "Seedance MAX video on ServiceInference channels", zh: "ServiceInference 渠道的 Seedance MAX 视频" },
  version: "1.1.0",
  icon: "Doubao.Color",
  author: { name: "O1Key" },
  fetchMode: "per_task",
  auth: "api_key",
  models: models,
  usageSchema: schema(fullResolutions),
  usageExamples: examples,
  usageProfiles: [
    profile(function (m) { return m.indexOf("seedance-2-5") >= 0; }, ["480p", "720p", "1080p"]),
    profile(function (m) { return m.indexOf("seedance-2-5") < 0 && (m.indexOf("fast") >= 0 || m.indexOf("mini") >= 0); }, ["480p", "720p"]),
  ],
};

function base(ctx) {
  return ctx.baseUrl.replace(/\/+$/, "");
}

function headers(ctx) {
  return { "Content-Type": "application/json", Accept: "application/json", Authorization: "Bearer " + ctx.apiKey };
}

export function buildSubmitRequest(ctx) {
  if (!ctx.officialRequest) throw new Error("This plugin requires a ServiceInference channel");
  return { method: "POST", url: base(ctx) + "/v2/video/generate", headers: headers(ctx), body: ctx.officialRequest };
}

function normalizeEnum(value, allowed) {
  const text = String(value);
  for (const option of allowed) {
    if (option.toLowerCase() === text.toLowerCase()) return option;
  }
  return text;
}

function numeric(value) {
  if (typeof value !== "number" && typeof value !== "string") return NaN;
  if (typeof value === "string" && value.trim() === "") return NaN;
  return Number(value);
}

// The reservation the built-in meter makes: the requested duration (automatic
// -1 reserves 15 s, 30 s for 2.5; unset reserves 15 s), plus 15 s for a
// reference video, at 24 fps of output pixels per 1024-token block.
export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const body = ctx.officialRequest || {};
  const model = ctx.upstreamModel || body.model || "";
  const automatic = String(model).toLowerCase().indexOf("seedance-2-5") >= 0 ? 30 : 15;
  let seconds = 0;
  if (body.duration !== undefined && body.duration !== null) {
    seconds = numeric(body.duration);
    if (seconds === -1) seconds = automatic;
    if (!Number.isFinite(seconds) || seconds < 0 || seconds > 3600) throw new Error("duration must be finite and between 0 and 3600");
  }
  if (seconds === 0) seconds = 15;
  const allowed = resolutionsFor(model);
  const resolution = normalizeEnum(body.resolution ? body.resolution : "720p", allowed);
  const sizes = { "480p": [864, 480], "1080p": [1920, 1080], "4k": [3840, 2160] };
  const size = sizes[resolution] || [1280, 720];
  let video = false;
  for (const item of body.content || []) {
    if (item && (item.type === "video_url" || item.type === "video")) video = true;
  }
  if (video) seconds += 15;
  return { tokens: Math.ceil((seconds * size[0] * size[1] * 24) / 1024), resolution: resolution, video_input: video ? "video" : "none" };
}

export function parseSubmitResponse(_ctx, resp) {
  const body = resp.body;
  const task = body && typeof body === "object" ? body.task || {} : {};
  if (!String(task.id || "").trim()) throw new Error("task id is empty");
  return { taskId: task.id, taskData: body };
}

export function buildQueryRequest(ctx) {
  return { method: "GET", url: base(ctx) + "/v2/video/tasks/" + encodeURIComponent(ctx.taskId), headers: headers(ctx) };
}

// videoTask reads the task the way the built-in adaptor does: the "task"
// envelope when it names a task, otherwise the body itself.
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

// upstreamError formats an error the way the built-in adaptor reports it.
export function upstreamError(value) {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  if (typeof value === "object" && !Array.isArray(value)) {
    if (typeof value.message === "string" && value.message.trim()) return value.message;
    if (typeof value.error === "string" && value.error.trim()) return value.error;
  }
  return goJSON(value).replace(/</g, "\\u003c").replace(/>/g, "\\u003e").replace(/&/g, "\\u0026");
}

export function parseTaskResult(ctx, body) {
  const task = videoTask(body);
  const status = String(task.status || "").trim().toLowerCase();
  switch (status) {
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
      const metadata = task.metadata || {};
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

// Completion bills the provider's reported tokens; without them the task
// keeps its reservation.
export function extractUsageOnComplete(ctx, _result, body) {
  let root = body || {};
  if (root.task && typeof root.task === "object" && !Array.isArray(root.task)) root = root.task;
  const usage = root.metadata && typeof root.metadata.usage === "object" && root.metadata.usage !== null && !Array.isArray(root.metadata.usage) ? root.metadata.usage : root.usage || {};
  let tokens = usage.completion_tokens;
  if (tokens === undefined || tokens === null) tokens = usage.total_tokens;
  if (tokens === undefined || tokens === null) return null;
  tokens = numeric(tokens);
  if (!Number.isFinite(tokens) || tokens < 0) return null;
  const facts = { tokens: tokens };
  const metadata = root.metadata || {};
  const resolution = (metadata && metadata.resolution) || (root.video && root.video.resolution) || root.resolution;
  // A reported resolution outside the model's options leaves the requested one.
  const allowed = resolutionsFor(ctx.upstreamModel || root.model);
  if (resolution && allowed.indexOf(normalizeEnum(resolution, allowed)) >= 0) facts.resolution = normalizeEnum(resolution, allowed);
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
