// HappyWan video on Alibaba Model Studio's DashScope protocol, served to
// clients at the vendor's own paths and answered in the vendor's envelopes.
// The upstream (TokenMart) speaks the same protocol; the plugin validates the
// official limits locally so an invalid request is rejected before billing.
const MODELS = ["happywan", "happywan-prime"];
const RESOLUTIONS = ["480P", "720P", "1080P"];
const RATIOS = ["adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"];
const TASK_TYPES = ["auto", "reference", "edit", "extend"];
const OUTPUT_FORMATS = ["mp4", "mov"];
const MEDIA_LIMITS = { first_frame: 1, last_frame: 1, reference_image: 50, reference_video: 10, reference_audio: 10 };
const INPUT_FIELDS = ["prompt", "media"];
const PARAMETER_FIELDS = ["reference_task_type", "resolution", "ratio", "duration", "audio", "return_last_frame", "output_format", "watermark"];
// Output and reference-video duration limit; automatic duration (-1) and any
// reference video reserve this many seconds until the task reports usage.
const MAX_SECONDS = 45;
const STATES = {
  PENDING: "QUEUED",
  RUNNING: "IN_PROGRESS",
  SUCCEEDED: "SUCCESS",
  FAILED: "FAILURE",
  CANCELED: "FAILURE",
  CANCELLED: "FAILURE",
  UNKNOWN: "FAILURE",
};
const ERROR_CODES = {
  400: "InvalidParameter",
  401: "InvalidApiKey",
  403: "AccessDenied",
  404: "NotFound",
  413: "BadRequest.TooLarge",
  429: "Throttling",
  503: "ServiceUnavailable",
};

export const meta = {
  apiVersion: 1,
  key: "happywan-video",
  name: { en: "O1KEY HappyWan (official format)", zh: "O1KEY HappyWan（官方格式）" },
  version: "1.0.0",
  icon: "Alibaba.Color",
  author: { name: "O1Key" },
  description: {
    en: "HappyWan video over the Alibaba Model Studio DashScope protocol",
    zh: "阿里百炼官方 DashScope 协议的 HappyWan 视频生成",
  },
  fetchMode: "per_task",
  auth: "api_key",
  models: MODELS,
  routes: [
    {
      method: "POST",
      path: "/api/v1/services/aigc/video-generation/video-synthesis",
      type: "submit",
      models: MODELS,
      decode: "createVideoTask",
      render: "taskCreated",
    },
    { method: "GET", path: "/api/v1/tasks/:task_id", type: "query", render: "taskStatus" },
  ],
  usageSchema: {
    output_seconds: { type: "number", unit: "second", description: { en: "Output video seconds", zh: "输出视频秒数" } },
    input_seconds: { type: "number", unit: "second", description: { en: "Input video seconds", zh: "输入视频秒数" } },
    resolution: { enum: RESOLUTIONS },
  },
  usageExamples: [
    { label: "480P · 5s", facts: { output_seconds: 5, input_seconds: 0, resolution: "480P" } },
    { label: "1080P · 10s", facts: { output_seconds: 10, input_seconds: 0, resolution: "1080P" } },
    { label: "720P · 5s input + 10s", facts: { output_seconds: 10, input_seconds: 5, resolution: "720P" } },
  ],
};

function invalid(message) {
  return new Error(message);
}

function objectField(value, name) {
  if (value === undefined || value === null) return {};
  if (typeof value !== "object" || Array.isArray(value)) throw invalid(name + " must be an object");
  return value;
}

function headerValue(ctx, name) {
  const headers = (ctx && ctx.requestHeaders) || {};
  const wanted = name.toLowerCase();
  for (const key of Object.keys(headers)) {
    if (key.toLowerCase() === wanted) return String(headers[key] || "").trim();
  }
  return "";
}

function mediaURL(item, index) {
  const url = typeof item.url === "string" ? item.url.trim() : "";
  if (!url) throw invalid("input.media[" + index + "].url is required");
  if (/^https?:\/\//i.test(url)) return url;
  if (/^data:/i.test(url)) {
    if (item.type === "reference_video") throw invalid("input.media[" + index + "]: reference_video must be a public HTTP or HTTPS URL");
    if (!/^data:[^;,]+;base64,/i.test(url)) throw invalid("input.media[" + index + "].url must be data:{MIME_type};base64,{base64_data}");
    return url;
  }
  throw invalid("input.media[" + index + "].url must be a public HTTP or HTTPS URL or a Base64 data URI");
}

function booleanParameter(params, name, out) {
  if (params[name] === undefined) return;
  if (typeof params[name] !== "boolean") throw invalid("parameters." + name + " must be a boolean");
  out[name] = params[name];
}

// normalizeRequest validates a DashScope HappyWan body against the official
// limits and returns the body sent upstream. Resolution and duration are
// always explicit, so the upstream renders exactly what was reserved.
function normalizeRequest(model, body) {
  if (!body || typeof body !== "object" || Array.isArray(body)) throw invalid("JSON object required");
  if (MODELS.indexOf(model) < 0) throw invalid("Model not exist.");
  const input = objectField(body.input, "input");
  const params = objectField(body.parameters, "parameters");
  for (const key of Object.keys(input)) {
    if (INPUT_FIELDS.indexOf(key) < 0) throw invalid("input." + key + " is not supported");
  }
  for (const key of Object.keys(params)) {
    if (PARAMETER_FIELDS.indexOf(key) < 0) throw invalid("parameters." + key + " is not supported");
  }

  const outInput = {};
  if (input.prompt !== undefined) {
    if (typeof input.prompt !== "string") throw invalid("input.prompt must be a string");
    outInput.prompt = input.prompt;
  }
  const media = [];
  const counts = { first_frame: 0, last_frame: 0, reference_image: 0, reference_video: 0, reference_audio: 0 };
  if (input.media !== undefined) {
    if (!Array.isArray(input.media)) throw invalid("input.media must be an array");
    input.media.forEach(function (item, index) {
      if (!item || typeof item !== "object" || Array.isArray(item)) throw invalid("input.media[" + index + "] must be an object");
      if (!Object.prototype.hasOwnProperty.call(MEDIA_LIMITS, item.type))
        throw invalid("input.media[" + index + "].type must be one of first_frame, last_frame, reference_image, reference_video, reference_audio");
      counts[item.type]++;
      if (counts[item.type] > MEDIA_LIMITS[item.type]) throw invalid("input.media accepts at most " + MEDIA_LIMITS[item.type] + " " + item.type);
      media.push({ type: item.type, url: mediaURL(item, index) });
    });
  }
  if (!(outInput.prompt || "").trim() && !media.length) throw invalid("At least one of input.prompt or input.media is required");
  if (media.length) outInput.media = media;

  const frames = counts.first_frame + counts.last_frame;
  const references = counts.reference_image + counts.reference_video + counts.reference_audio;
  if (frames && references)
    throw invalid("The two modes are mutually exclusive. Do not pass reference_xx and first_frame/last_frame at the same time.");

  const out = {};
  const taskType = params.reference_task_type === undefined ? "auto" : params.reference_task_type;
  if (TASK_TYPES.indexOf(taskType) < 0) throw invalid("parameters.reference_task_type must be one of " + TASK_TYPES.join(", "));
  out.reference_task_type = taskType;

  let resolution = "1080P";
  if (params.resolution !== undefined) {
    resolution = typeof params.resolution === "string" ? params.resolution.trim().toUpperCase() : "";
    if (RESOLUTIONS.indexOf(resolution) < 0) throw invalid("parameters.resolution must be 480P, 720P or 1080P");
  }
  out.resolution = resolution;

  if (params.ratio !== undefined) {
    if (RATIOS.indexOf(params.ratio) < 0) throw invalid("parameters.ratio must be one of " + RATIOS.join(", "));
    out.ratio = params.ratio;
  }
  const ratio = out.ratio || "adaptive";

  let duration = -1;
  if (params.duration !== undefined) {
    duration = params.duration;
    if (typeof duration !== "number" || !Number.isInteger(duration) || (duration !== -1 && (duration < 2 || duration > MAX_SECONDS)))
      throw invalid("parameters.duration must be -1 or an integer between 2 and " + MAX_SECONDS);
  }
  out.duration = duration;

  booleanParameter(params, "audio", out);
  booleanParameter(params, "return_last_frame", out);
  booleanParameter(params, "watermark", out);
  if (params.output_format !== undefined) {
    if (OUTPUT_FORMATS.indexOf(params.output_format) < 0) throw invalid("parameters.output_format must be mp4 or mov");
    out.output_format = params.output_format;
  }

  if (taskType !== "auto" && !references)
    throw invalid("Text-to-video and image-to-video require parameters.reference_task_type to be auto");
  if (taskType === "edit") {
    if (!counts.reference_video) throw invalid("Video editing (reference_task_type edit) requires a reference_video");
    if (ratio !== "adaptive") throw invalid("Video editing (reference_task_type edit) requires parameters.ratio to be adaptive");
    if (duration !== -1) throw invalid("Video editing (reference_task_type edit) requires parameters.duration to be -1");
  }
  if (taskType === "extend") {
    if (!counts.reference_video || counts.reference_video !== media.length)
      throw invalid("Video extension (reference_task_type extend) only accepts reference_video input");
    if (ratio !== "adaptive") throw invalid("Video extension (reference_task_type extend) requires parameters.ratio to be adaptive");
  }
  return { model: model, input: outInput, parameters: out };
}

function videoAction(body) {
  const types = (body.input.media || []).map(function (item) {
    return item.type;
  });
  const taskType = body.parameters.reference_task_type;
  if (taskType === "edit") return "videoEdit";
  if (taskType === "extend") return "videoExtend";
  if (!types.length) return "text_to_video";
  if (types.indexOf("first_frame") >= 0 && types.indexOf("last_frame") >= 0) return "first_tail_to_video";
  if (types.indexOf("first_frame") >= 0 || types.indexOf("last_frame") >= 0) return "image_to_video";
  return "reference_to_video";
}

function reservation(body) {
  const params = body.parameters;
  const referenceVideo = (body.input.media || []).some(function (item) {
    return item.type === "reference_video";
  });
  return {
    output_seconds: params.duration === -1 ? MAX_SECONDS : params.duration,
    input_seconds: referenceVideo ? MAX_SECONDS : 0,
    resolution: params.resolution,
  };
}

export function buildSubmitRequest(ctx) {
  const body = normalizeRequest(ctx.upstreamModel || ctx.model, ctx.requestBody);
  return {
    method: "POST",
    url: ctx.baseUrl.replace(/\/+$/, "") + "/api/v1/services/aigc/video-generation/video-synthesis",
    body: body,
    headers: { "Content-Type": "application/json", Authorization: "Bearer " + ctx.apiKey, "X-DashScope-Async": "enable" },
  };
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  return reservation(normalizeRequest(ctx.upstreamModel || ctx.model, ctx.requestBody));
}

export function parseSubmitResponse(ctx, resp) {
  const body = resp.body || {},
    output = body.output || {};
  if (body.code) throw new Error(body.code + ": " + (body.message || ""));
  if (!output.task_id) throw new Error("task_id is empty");
  return { taskId: output.task_id, taskData: body };
}

export function buildQueryRequest(ctx) {
  return {
    method: "GET",
    url: ctx.baseUrl.replace(/\/+$/, "") + "/api/v1/tasks/" + encodeURIComponent(ctx.taskId),
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

export function parseTaskResult(ctx, body) {
  const output = body.output || {};
  if (output.task_id && output.task_id !== ctx.taskId) throw new Error("DashScope returned a different task");
  const status = STATES[output.task_status];
  if (!status) return { status: "UNKNOWN", reason: "unrecognized status: " + String(output.task_status || "") };
  if (status === "FAILURE") {
    const reason = output.code || output.message ? (output.code || "") + ": " + (output.message || "") : body.message || "task failed";
    return { taskId: ctx.taskId, status: status, reason: reason };
  }
  // A finished video settles only on its final usage; keep polling until the
  // upstream reports it, and the task timeout releases an unfinished reservation.
  if (status === "SUCCESS" && !extractUsageOnComplete(ctx, null, body))
    return { taskId: ctx.taskId, status: "IN_PROGRESS", reason: "Awaiting final video usage" };
  return { taskId: ctx.taskId, status: status, url: output.video_url || "" };
}

function seconds(value) {
  if (typeof value !== "number" && (typeof value !== "string" || !value.trim())) return null;
  const n = Number(value);
  return Number.isFinite(n) && n >= 0 && n <= MAX_SECONDS ? n : null;
}

export function extractUsageOnComplete(ctx, _result, body) {
  const usage = (body && body.usage) || {};
  const output = seconds(usage.output_video_duration);
  const input = usage.input_video_duration == null ? 0 : seconds(usage.input_video_duration);
  if (output === null || input === null) return null;
  const facts = { output_seconds: output, input_seconds: input };
  if (usage.SR != null) {
    const resolution = String(usage.SR).toUpperCase().replace(/P$/, "") + "P";
    if (RESOLUTIONS.indexOf(resolution) < 0) return null;
    facts.resolution = resolution;
  }
  return facts;
}

function videoURL(ctx) {
  return (((ctx && ctx.data) || {}).output || {}).video_url || "";
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" && videoURL(task) ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

export function buildContentRequest(ctx) {
  const url = videoURL(ctx);
  if (ctx.artifactKey !== "video" || !url) throw new Error("artifact_not_found");
  return { url: url, method: ctx.clientRequest.method, credentialless: true };
}

export const native = {
  // DashScope's own body. HTTP calls must be asynchronous, as on Model Studio.
  createVideoTask: function (ctx) {
    if (!ctx.body || ctx.body.kind !== "json") throw invalid("JSON body required");
    if (headerValue(ctx, "X-DashScope-Async") !== "enable") throw invalid("current user api does not support synchronous calls");
    const req = ctx.body.value;
    const body = normalizeRequest(req && req.model, req);
    return { kind: "submit", model: body.model, action: videoAction(body), requestBody: body };
  },
  // DashScope's create reply, with the gateway task id.
  taskCreated: function (ctx, task) {
    return task.data || {};
  },
  // DashScope's latest task reply, with the provider's own video and last-frame
  // links. The gateway can fail a task the provider still reports as running
  // (poll failures or the task timeout).
  taskStatus: function (ctx, task) {
    const data = task.data || {},
      output = Object.assign({}, data.output || {}, { task_id: task.task_id });
    if (task.status === "FAILURE" && ["PENDING", "RUNNING", undefined].indexOf(output.task_status) >= 0) {
      output.task_status = "FAILED";
      output.code = "InternalError";
      output.message = task.fail_reason || "task failed";
    }
    return Object.assign({}, data, { output: output });
  },
  // DashScope answers a task it does not have with status UNKNOWN.
  error: function (ctx, error) {
    if (error.httpStatus === 404 && ctx.params && ctx.params.task_id)
      return { __status: 200, __body: { request_id: error.requestId || "", output: { task_id: ctx.params.task_id, task_status: "UNKNOWN" } } };
    return { code: ERROR_CODES[error.httpStatus] || "InternalError", message: error.message, request_id: error.requestId || "" };
  },
};
