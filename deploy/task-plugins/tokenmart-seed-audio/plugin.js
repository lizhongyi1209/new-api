// Seed Audio 1.5 on BytePlus ModelArk's synchronous audio API, served to
// clients at the vendor's own path and answered in the vendor's envelope.
// The upstream (TokenMart) speaks the same protocol and answers in one
// request; the gateway stores the returned files and settles on the billed
// duration the upstream reports (usage.duration_ms).
const MODELS = ["dola-seed-audio-1-5-261128"];
// Billing scenes of the official price list, named as TokenMart names them.
const TASKS = ["t2a", "reference", "reference_video", "dubbing", "separate"];
// The longest billable output of one request: 360 s of audio, and for track
// separation six tracks of 360 s. A request reserves this until it settles.
const MAX_SECONDS = { t2a: 360, reference: 360, reference_video: 360, dubbing: 360, separate: 2160 };
const ROLES = ["reference_audio", "reference_image", "reference_video", "separate_audio", "dubbing_video"];
const CONTENT_TYPES = { text: "text", audio_url: "audio_url", image_url: "image_url", video_url: "video_url" };
// Ark's error codes for the statuses the gateway answers with
// (docs.byteplus.com/en/docs/ModelArk/1299023).
const ERROR_CODES = {
  400: "InvalidParameter",
  401: "AuthenticationError",
  403: "AccessDenied",
  404: "NotFound",
  408: "RequestTimeout",
  413: "InvalidParameter",
  429: "RateLimitExceeded",
};

export const meta = {
  apiVersion: 1,
  key: "tokenmart-seed-audio",
  name: { en: "O1KEY Seed Audio (official format)", zh: "O1KEY Seed Audio（官方格式）" },
  version: "1.1.0",
  icon: "Doubao.Color",
  author: { name: "O1Key" },
  description: {
    en: "Seed Audio 1.5 over the ModelArk synchronous audio API",
    zh: "方舟官方同步接口的 Seed Audio 1.5 音频生成",
  },
  fetchMode: "per_task",
  auth: "api_key",
  models: MODELS,
  routes: [
    {
      method: "POST",
      path: "/api/v3/contents/generations",
      type: "submit",
      models: MODELS,
      decode: "createAudio",
      render: "audioCreated",
    },
  ],
  usageSchema: {
    seconds: { type: "number", unit: "second", description: { en: "Billed audio seconds", zh: "计费音频秒数" } },
    task: { enum: TASKS },
  },
  usageExamples: [
    { label: "t2a · 60s", facts: { seconds: 60, task: "t2a" } },
    { label: "reference · 60s", facts: { seconds: 60, task: "reference" } },
    { label: "reference_video · 60s", facts: { seconds: 60, task: "reference_video" } },
    { label: "dubbing · 60s", facts: { seconds: 60, task: "dubbing" } },
    { label: "separate · 60s", facts: { seconds: 60, task: "separate" } },
  ],
};

function invalid(message) {
  return new Error(message);
}

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

// audioTask names the billing scene of an Ark body from its content roles,
// as the official price list does: a reference video makes any reference
// request the video scene.
function audioTask(body) {
  const roles = body.content.map(function (item) {
    return item.role;
  });
  if (roles.indexOf("dubbing_video") >= 0) return "dubbing";
  if (roles.indexOf("separate_audio") >= 0) return "separate";
  if (roles.indexOf("reference_video") >= 0) return "reference_video";
  if (roles.indexOf("reference_audio") >= 0 || roles.indexOf("reference_image") >= 0) return "reference";
  return "t2a";
}

// validateRequest checks the parts of an Ark body the gateway bills on and
// leaves every other rule to the upstream, which rejects an invalid request
// before generating anything.
function validateRequest(body) {
  if (!isObject(body)) throw invalid("request body must be an object");
  if (typeof body.model !== "string" || !body.model.trim()) throw invalid("model is required");
  if (!Array.isArray(body.content) || !body.content.length) throw invalid("content is required");
  body.content.forEach(function (item, index) {
    if (!isObject(item)) throw invalid("content[" + index + "] must be an object");
    if (!Object.prototype.hasOwnProperty.call(CONTENT_TYPES, item.type))
      throw invalid("content[" + index + "].type must be one of text, audio_url, image_url, video_url");
    if (item.type === "text") {
      if (item.role !== undefined) throw invalid("content[" + index + "].role is not supported for text");
      return;
    }
    if (ROLES.indexOf(item.role) < 0) throw invalid("content[" + index + "].role must be one of " + ROLES.join(", "));
  });
  if (body.stream !== undefined) throw invalid("stream is not supported");
  return body;
}

export function buildSubmitRequest(ctx) {
  const body = validateRequest(ctx.requestBody);
  const sent = Object.assign({}, body, { model: ctx.upstreamModel || body.model });
  return {
    method: "POST",
    url: ctx.baseUrl.replace(/\/+$/, "") + "/api/v3/contents/generations",
    body: sent,
    headers: { "Content-Type": "application/json", Accept: "application/json", Authorization: "Bearer " + ctx.apiKey },
    action: audioTask(body),
  };
}

// extractUsage reserves the longest output the scene can bill.
export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const task = audioTask(validateRequest(ctx.requestBody));
  return { seconds: MAX_SECONDS[task], task: task };
}

export function parseSubmitResponse(ctx, resp) {
  const body = resp.body;
  if (!isObject(body)) throw new Error("invalid audio generation response");
  if (isObject(body.error)) throw new Error((body.error.code || "upstream_error") + ": " + (body.error.message || "audio generation failed"));
  const audios = isObject(body.content) && Array.isArray(body.content.audios) ? body.content.audios : [];
  if (!audios.length) throw new Error("audio generation returned no audio");
  // The synchronous API has no vendor task; keep the host-issued public id.
  const taskId = String(ctx.publicTaskId || "").trim();
  if (!taskId) throw new Error("missing gateway task id");
  return { taskId: taskId, taskData: body, immediate: { status: "SUCCESS", progress: "100%", url: String(audios[0].url || "") } };
}

// Every request completes in its submission, so there is no task to query.
// The stored reply serves the task's files through listArtifacts.
export function buildQueryRequest() {
  throw new Error("Seed Audio requests complete synchronously and have no task to query");
}

export function parseTaskResult() {
  return { status: "UNKNOWN", reason: "Seed Audio requests complete synchronously" };
}

// extractUsageOnComplete settles on the duration Ark bills (duration_ms);
// for track separation that is the sum of every returned track.
export function extractUsageOnComplete(ctx, _result, body) {
  const usage = (body && body.usage) || {};
  const ms = Number(usage.duration_ms);
  if (!Number.isFinite(ms) || ms < 0) return null;
  return { seconds: Math.min(ms / 1000, 3600) };
}

// The files of a stored reply, in the order Ark returns them: every audio
// track, the subtitles, the source-language subtitles and the dubbed video.
const ARTIFACT_LISTS = [
  ["audios", "audio"],
  ["subtitles", "subtitle"],
  ["subtitles_source", "subtitle-source"],
];
const ARTIFACT_TYPES = {
  mp3: ["audio", "audio/mpeg"],
  wav: ["audio", "audio/wav"],
  pcm: ["audio", "audio/pcm"],
  ogg: ["audio", "audio/ogg"],
  opus: ["audio", "audio/ogg"],
  srt: ["file", "application/x-subrip"],
  jsonl: ["file", "application/jsonl"],
  mp4: ["video", "video/mp4"],
  mov: ["video", "video/quicktime"],
};

// taskFiles maps each artifact key of a stored reply to its file link.
function taskFiles(data) {
  const files = [];
  if (!isObject(data) || !isObject(data.content)) return files;
  ARTIFACT_LISTS.forEach(function (entry) {
    const list = data.content[entry[0]];
    if (!Array.isArray(list)) return;
    list.forEach(function (item, index) {
      const url = isObject(item) && typeof item.url === "string" ? item.url.trim() : "";
      if (url) files.push({ key: entry[1] + "-" + index, url: url, fallback: entry[1] === "audio" ? "audio" : "file" });
    });
  });
  const video = typeof data.content.video_url === "string" ? data.content.video_url.trim() : "";
  if (video) files.push({ key: "video", url: video, fallback: "video" });
  return files;
}

function fileType(file) {
  const match = /\.([A-Za-z0-9]+)$/.exec(file.url.split(/[?#]/)[0]);
  const known = match && ARTIFACT_TYPES[match[1].toLowerCase()];
  if (known) return { key: file.key, type: known[0], mimeType: known[1] };
  return { key: file.key, type: file.fallback };
}

export function listArtifacts(task) {
  if (task.status !== "SUCCESS") return [];
  return taskFiles(task.data).map(fileType);
}

// The stored files are public links (the gateway's result storage, or Ark's
// 24-hour storage when storing failed), fetched without channel credentials.
export function buildContentRequest(ctx) {
  const file = taskFiles(ctx.data).find(function (item) {
    return item.key === ctx.artifactKey;
  });
  if (!file) throw new Error("artifact_not_found");
  return { url: file.url, method: ctx.clientRequest.method, credentialless: true };
}

export const native = {
  // Ark's own body, checked for the billing scene and sent as is.
  createAudio: function (ctx) {
    if (!ctx.body || ctx.body.kind !== "json") throw invalid("JSON body required");
    const body = validateRequest(ctx.body.value);
    return { kind: "submit", model: body.model.trim(), action: audioTask(body), requestBody: body };
  },
  // Ark's reply, with the gateway task id and the gateway's file links.
  audioCreated: function (ctx, task) {
    const data = isObject(task.data) ? task.data : {};
    return Object.assign({}, data, { id: task.task_id });
  },
  // Ark's error envelope. An upstream error keeps its own code, message and
  // parameter; the gateway's own errors take Ark's code for the status.
  error: function (ctx, error) {
    let upstream = null;
    try {
      const parsed = JSON.parse(error.message);
      if (isObject(parsed) && isObject(parsed.error)) upstream = parsed.error;
    } catch (_) {}
    // TokenMart wraps Ark's code as upstream_code; its own codes (ERR_*) and
    // error types are the reseller's and stay out of the reply.
    if (upstream) {
      const out = { code: upstream.upstream_code || ERROR_CODES[error.httpStatus] || "InternalServiceError", message: upstream.message || "" };
      if (upstream.param) out.param = upstream.param;
      return { error: out };
    }
    return { error: { code: ERROR_CODES[error.httpStatus] || "InternalServiceError", message: error.message } };
  },
};
