// Omni Flash video through an OpenAI-compatible /v1/videos upstream.
// It replaces the built-in OpenAI video adaptor for the omni_flash models and
// keeps their public contract: the same request bodies (JSON or multipart),
// the same /v1/videos responses with the public task ID, and the usage facts
// (operation, resolution, seconds) the saved model prices already read.
const resolutions = ["720p", "1080p", "4k"];
const models = ["omni_flash_10s", "omni_flash-1.2", "omni_flash_abra_edit"];

export const meta = {
  apiVersion: 1,
  key: "omni-flash-video",
  name: "Omni Flash 视频",
  description: { en: "Omni Flash video generation and editing over the OpenAI video API", zh: "Omni Flash 视频生成与编辑（OpenAI 视频接口）" },
  version: "1.0.0",
  icon: "OpenAI",
  author: { name: "O1Key" },
  channelTypes: [1], // OpenAI-type channels serve these models with the OpenAI video wire format
  models: models,
  fetchMode: "per_task",
  usageSchema: {
    seconds: { type: "number", unit: "second", description: { en: "Output video duration", zh: "输出视频时长" } },
    resolution: { enum: resolutions, description: { en: "Output resolution", zh: "输出分辨率" } },
    operation: {
      enum: ["generate", "edit"],
      enumLabels: { generate: { en: "Generate", zh: "生成" }, edit: { en: "Edit", zh: "编辑" } },
      description: { en: "Video operation", zh: "视频操作" },
    },
  },
  usageExamples: [
    { label: "720p · generate", facts: { seconds: 8, resolution: "720p", operation: "generate" } },
    { label: "4k · edit", facts: { seconds: 8, resolution: "4k", operation: "edit" } },
  ],
  protocols: ["openai_video"],
};

function trimmed(value) {
  return String(value == null ? "" : value).trim();
}

function base(ctx) {
  return ctx.baseUrl.replace(/\/+$/, "");
}

function normalizeResolution(value) {
  const text = trimmed(value);
  for (const allowed of resolutions) {
    if (allowed.toLowerCase() === text.toLowerCase()) return allowed;
  }
  return text;
}

// requestedSeconds follows the built-in adaptor: seconds, else duration, else 4.
function requestedSeconds(req) {
  let seconds = Number(req.seconds);
  if (!Number.isFinite(seconds) || seconds <= 0) seconds = Number(req.duration);
  if (!Number.isFinite(seconds) || seconds <= 0) seconds = 4;
  return Math.min(seconds, 3600);
}

function operation(ctx, req) {
  if (trimmed(req.video_url) || trimmed(req.source_video_url)) return "edit";
  if (ctx.action === "video_edit" || ctx.action === "videoEdit") return "edit";
  for (const file of ctx.files || []) {
    if (file.field === "video" || file.field === "source_video") return "edit";
  }
  return "generate";
}

export function buildSubmitRequest(ctx) {
  const req = Object.assign({}, ctx.requestBody || {}, { model: ctx.upstreamModel });
  const headers = { Authorization: "Bearer " + ctx.apiKey };
  if ((ctx.files || []).length) {
    const parts = [];
    for (const key of Object.keys(req)) {
      const value = req[key];
      if (value === undefined || value === null) continue;
      parts.push({ name: key, value: typeof value === "object" ? JSON.stringify(value) : value });
    }
    for (const file of ctx.files) parts.push({ name: file.field, fileRef: file.ref, filename: file.filename });
    return { url: base(ctx) + "/v1/videos", method: "POST", headers: headers, bodyType: "multipart", parts: parts };
  }
  headers["Content-Type"] = "application/json";
  return { url: base(ctx) + "/v1/videos", method: "POST", headers: headers, body: req };
}

export function parseSubmitResponse(ctx, resp) {
  const body = resp.body || {};
  const taskId = body.id || body.task_id;
  if (!taskId) throw new Error("task_id is empty");
  return { taskId: taskId, taskData: body };
}

export function extractUsage(ctx) {
  const req = ctx.requestBody || {};
  return {
    seconds: requestedSeconds(req),
    resolution: normalizeResolution(req.resolution || "720p"),
    operation: operation(ctx, req),
  };
}

// Completion facts follow the built-in meter: the delivered duration and
// resolution when the upstream reports them; otherwise the request's facts.
export function extractUsageOnComplete(_task, _result, body) {
  let root = body || {};
  if (root.task && typeof root.task === "object") root = root.task;
  const facts = {};
  const pick = function (paths) {
    for (const path of paths) {
      let value = root;
      for (const key of path.split(".")) value = value == null ? undefined : value[key];
      if (value !== undefined && value !== null && value !== "") return value;
    }
    return undefined;
  };
  const seconds = pick(["video.duration", "metadata.video.duration", "duration_seconds", "seconds", "duration", "metadata.duration"]);
  if (seconds !== undefined) {
    const n = Number(seconds);
    if (Number.isFinite(n) && n >= 0) facts.seconds = Math.min(n, 3600);
  }
  const resolution = pick(["metadata.resolution", "video.resolution", "resolution"]);
  if (resolution !== undefined) facts.resolution = normalizeResolution(resolution);
  return facts;
}

export function buildQueryRequest(ctx) {
  return { url: base(ctx) + "/v1/videos/" + encodeURIComponent(ctx.taskId), method: "GET", headers: { Authorization: "Bearer " + ctx.apiKey } };
}

function directURL(body) {
  const output = body.output || {};
  for (const value of [output.url, body.video_url, body.url]) {
    const text = trimmed(value);
    if (/^(https?:|data:)/.test(text)) return text;
  }
  return "";
}

export function parseTaskResult(ctx, body) {
  const statuses = {
    queued: "QUEUED",
    pending: "QUEUED",
    processing: "IN_PROGRESS",
    in_progress: "IN_PROGRESS",
    completed: "SUCCESS",
    failed: "FAILURE",
    cancelled: "FAILURE",
  };
  const status = statuses[body.status];
  if (!status) return { status: "UNKNOWN", reason: "unrecognized status: " + String(body.status || "") };
  const result = { status: status };
  if (body.progress > 0 && body.progress < 100) result.progress = body.progress + "%";
  if (status === "SUCCESS") result.url = directURL(body);
  if (status === "FAILURE") result.reason = body.error && body.error.message ? body.error.message : "task failed";
  return result;
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" ? [{ key: "video", type: "video" }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  const url = directURL(ctx.data || {});
  if (url) return { url: url, method: ctx.clientRequest.method, credentialless: true };
  return {
    url: base(ctx) + "/v1/videos/" + encodeURIComponent(ctx.upstreamTaskId) + "/content",
    method: ctx.clientRequest.method,
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

const videoStatuses = { NOT_START: "queued", SUBMITTED: "queued", QUEUED: "queued", IN_PROGRESS: "in_progress", SUCCESS: "completed", FAILURE: "failed" };

export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      if (!ctx.body || (ctx.body.kind !== "json" && ctx.body.kind !== "multipart")) throw new Error("JSON or multipart body required");
      let req;
      let hasFile = false;
      if (ctx.body.kind === "json") {
        if (!ctx.body.value || typeof ctx.body.value !== "object" || Array.isArray(ctx.body.value)) throw new Error("JSON object required");
        req = Object.assign({}, ctx.body.value);
      } else {
        req = {};
        const fields = ctx.body.fields || {};
        for (const name of Object.keys(fields)) {
          const values = fields[name] || [];
          if (values.length > 1) throw new Error(name + " must be provided once");
          req[name] = values[0];
        }
        hasFile = (ctx.body.files || []).length > 0;
        if (typeof req.metadata === "string") {
          try {
            req.metadata = JSON.parse(req.metadata);
          } catch (e) {
            throw new Error("metadata must be a JSON object string");
          }
        }
      }
      const seconds = req.seconds === undefined ? req.duration : req.seconds;
      if (seconds !== undefined && seconds !== "" && (!Number.isFinite(Number(seconds)) || Number(seconds) <= 0 || Number(seconds) > 3600))
        throw new Error("seconds must be between 1 and 3600");
      const imageInput = hasFile || req.input_reference || req.image || req.images;
      return {
        kind: "submit",
        model: ctx.model,
        action: imageInput ? "image_to_video" : "text_to_video",
        requestBody: Object.assign(req, { model: ctx.model }),
      };
    },
    // The response the built-in adaptor returned: the upstream video object
    // with the public task ID and the gateway's status, progress and times.
    render: function (_ctx, task) {
      const data = task.data && typeof task.data === "object" && !Array.isArray(task.data) ? Object.assign({}, task.data) : {};
      data.id = task.task_id;
      data.task_id = task.task_id;
      data.object = "video";
      data.model = (task.properties || {}).origin_model_name || data.model || "";
      data.status = videoStatuses[task.status] || "unknown";
      data.progress = Number(String(task.progress || "0").replace("%", "")) || 0;
      data.created_at = Number(task.created_at || 0);
      const completedAt = Number(task.updated_at || task.finished_at || 0);
      if (completedAt > 0) data.completed_at = completedAt;
      if (task.status === "FAILURE" && !data.error) {
        data.error = { code: "video_generation_failed", message: task.fail_reason || "The video generation task failed." };
      }
      return data;
    },
  },
};
