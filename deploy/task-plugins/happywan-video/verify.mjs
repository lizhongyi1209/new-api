import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

const source = await readFile(new URL("plugin.js", import.meta.url));
const driver = await import("data:text/javascript;base64," + source.toString("base64"));
const image = "https://example.com/cat.jpg";
const video = "https://example.com/clip.mp4";
const asyncHeaders = { "X-Dashscope-Async": "enable" };

function decode(body, headers = asyncHeaders) {
  return driver.native.createVideoTask({ body: { kind: "json", value: body }, requestHeaders: headers });
}
function rejects(body, message, headers) {
  assert.throws(() => decode(body, headers), (error) => error.message.includes(message), JSON.stringify(body));
}

// Text-to-video: resolution and duration follow the official defaults and are
// sent explicitly; the reservation is the automatic maximum of 45 seconds.
const t2v = decode({ model: "happywan", input: { prompt: "A cat" } });
assert.equal(t2v.action, "text_to_video");
assert.deepEqual(t2v.requestBody.parameters, { reference_task_type: "auto", resolution: "1080P", duration: -1 });
assert.deepEqual(driver.extractUsage({ model: "happywan", requestBody: t2v.requestBody }), { output_seconds: 45, input_seconds: 0, resolution: "1080P" });

const explicit = decode({
  model: "happywan-prime",
  input: { prompt: "A cat" },
  parameters: { resolution: "480p", ratio: "16:9", duration: 2, audio: true, return_last_frame: true, output_format: "mp4", watermark: false },
});
assert.deepEqual(explicit.requestBody.parameters, {
  reference_task_type: "auto",
  resolution: "480P",
  ratio: "16:9",
  duration: 2,
  audio: true,
  return_last_frame: true,
  output_format: "mp4",
  watermark: false,
});
assert.deepEqual(driver.extractUsage({ model: "happywan-prime", requestBody: explicit.requestBody }), { output_seconds: 2, input_seconds: 0, resolution: "480P" });
const submit = driver.buildSubmitRequest({ model: "happywan-prime", baseUrl: "https://upstream.example/", apiKey: "k", requestBody: explicit.requestBody });
assert.equal(submit.url, "https://upstream.example/api/v1/services/aigc/video-generation/video-synthesis");
assert.equal(submit.headers["X-DashScope-Async"], "enable");
assert.deepEqual(submit.body, explicit.requestBody);

// Frames, references, editing and extension.
assert.equal(decode({ model: "happywan", input: { prompt: "p", media: [{ type: "first_frame", url: image }] } }).action, "image_to_video");
assert.equal(decode({ model: "happywan", input: { media: [{ type: "last_frame", url: image }] } }).action, "image_to_video");
assert.equal(
  decode({ model: "happywan", input: { prompt: "p", media: [{ type: "first_frame", url: image }, { type: "last_frame", url: "data:image/png;base64,AAAA" }] } }).action,
  "first_tail_to_video",
);
const reference = decode({
  model: "happywan",
  input: { prompt: "Image 1 dances to Audio 1", media: [{ type: "reference_image", url: image }, { type: "reference_video", url: video }, { type: "reference_audio", url: "data:audio/mp3;base64,AAAA" }] },
  parameters: { reference_task_type: "reference", resolution: "720P", duration: 10 },
});
assert.equal(reference.action, "reference_to_video");
assert.deepEqual(driver.extractUsage({ model: "happywan", requestBody: reference.requestBody }), { output_seconds: 10, input_seconds: 45, resolution: "720P" });
const edit = decode({ model: "happywan", input: { prompt: "make it night", media: [{ type: "reference_video", url: video }] }, parameters: { reference_task_type: "edit", ratio: "adaptive", duration: -1 } });
assert.equal(edit.action, "videoEdit");
assert.equal(decode({ model: "happywan", input: { media: [{ type: "reference_video", url: video }] }, parameters: { reference_task_type: "extend", duration: 5 } }).action, "videoExtend");

// Rejected locally with 400, before billing.
rejects({ model: "happywan", input: { prompt: "p" }, parameters: { duration: 46 } }, "duration must be -1 or an integer between 2 and 45");
rejects({ model: "happywan", input: { prompt: "p" }, parameters: { duration: 1 } }, "duration");
rejects({ model: "happywan", input: { prompt: "p" }, parameters: { duration: 2.5 } }, "duration");
rejects({ model: "happywan", input: { prompt: "p" }, parameters: { duration: "5" } }, "duration");
rejects({ model: "happywan", input: { prompt: "p" }, parameters: { resolution: "4K" } }, "resolution must be 480P, 720P or 1080P");
rejects({ model: "happywan", input: { prompt: "p" }, parameters: { ratio: "2:1" } }, "ratio must be one of");
rejects({ model: "happywan", input: { prompt: "p", media: [{ type: "first_frame", url: image }, { type: "reference_image", url: image }] } }, "The two modes are mutually exclusive");
rejects({ model: "happywan-xxx", input: { prompt: "p" } }, "Model not exist.");
rejects({ model: "happywan", input: {} }, "At least one of input.prompt or input.media is required");
rejects({ model: "happywan", input: { prompt: "p" } }, "current user api does not support synchronous calls", {});
rejects({ model: "happywan", input: { prompt: "p", media: [{ type: "first_frame", url: image }, { type: "first_frame", url: image }] } }, "at most 1 first_frame");
rejects({ model: "happywan", input: { prompt: "p", media: Array(51).fill({ type: "reference_image", url: image }) } }, "at most 50 reference_image");
rejects({ model: "happywan", input: { prompt: "p", media: Array(11).fill({ type: "reference_video", url: video }) } }, "at most 10 reference_video");
rejects({ model: "happywan", input: { prompt: "p", media: Array(11).fill({ type: "reference_audio", url: video }) } }, "at most 10 reference_audio");
rejects({ model: "happywan", input: { prompt: "p", media: [{ type: "driving_audio", url: video }] } }, "type must be one of");
rejects({ model: "happywan", input: { prompt: "p", media: [{ type: "reference_video", url: "data:video/mp4;base64,AAAA" }] } }, "reference_video must be a public HTTP or HTTPS URL");
rejects({ model: "happywan", input: { prompt: "p", media: [{ type: "reference_image", url: "oss://bucket/a.png" }] } }, "public HTTP or HTTPS URL or a Base64 data URI");
rejects({ model: "happywan", input: { prompt: "p" }, parameters: { reference_task_type: "reference" } }, "require parameters.reference_task_type to be auto");
rejects({ model: "happywan", input: { prompt: "p", media: [{ type: "first_frame", url: image }] }, parameters: { reference_task_type: "edit" } }, "reference_task_type to be auto");
rejects({ model: "happywan", input: { prompt: "p", media: [{ type: "reference_image", url: image }] }, parameters: { reference_task_type: "edit" } }, "requires a reference_video");
rejects({ model: "happywan", input: { media: [{ type: "reference_video", url: video }] }, parameters: { reference_task_type: "edit", duration: 5 } }, "duration to be -1");
rejects({ model: "happywan", input: { media: [{ type: "reference_video", url: video }] }, parameters: { reference_task_type: "edit", ratio: "16:9" } }, "ratio to be adaptive");
rejects({ model: "happywan", input: { media: [{ type: "reference_video", url: video }, { type: "reference_image", url: image }] }, parameters: { reference_task_type: "extend" } }, "only accepts reference_video");
rejects({ model: "happywan", input: { prompt: "p" }, parameters: { seed: 1 } }, "parameters.seed is not supported");
rejects({ model: "happywan", input: { prompt: "p", negative_prompt: "x" } }, "input.negative_prompt is not supported");

// Settlement reads the provider's reported durations and resolution.
const done = (usage) => ({ output: { task_id: "up", task_status: "SUCCEEDED", video_url: video }, usage });
assert.deepEqual(driver.extractUsageOnComplete({}, null, done({ output_video_duration: 2, input_video_duration: 0, SR: 480 })), { output_seconds: 2, input_seconds: 0, resolution: "480P" });
assert.deepEqual(driver.extractUsageOnComplete({}, null, done({ output_video_duration: 4.8, input_video_duration: 5, SR: 720 })), { output_seconds: 4.8, input_seconds: 5, resolution: "720P" });
assert.equal(driver.extractUsageOnComplete({}, null, done({ SR: 480 })), null);
assert.equal(driver.extractUsageOnComplete({}, null, done({ output_video_duration: 46, SR: 480 })), null);
assert.equal(driver.extractUsageOnComplete({}, null, done({ output_video_duration: 5, SR: 2160 })), null);

// Polling: success waits for usage; provider failures keep their code and message.
assert.deepEqual(driver.parseTaskResult({ taskId: "up" }, done({ output_video_duration: 2, SR: 480 })), { taskId: "up", status: "SUCCESS", url: video });
assert.equal(driver.parseTaskResult({ taskId: "up" }, done({})).status, "IN_PROGRESS");
assert.equal(driver.parseTaskResult({ taskId: "up" }, { output: { task_status: "RUNNING" } }).status, "IN_PROGRESS");
assert.deepEqual(driver.parseTaskResult({ taskId: "up" }, { output: { task_id: "up", task_status: "FAILED", code: "InvalidParameter", message: "Unable to inspect media[0]" } }), {
  taskId: "up",
  status: "FAILURE",
  reason: "InvalidParameter: Unable to inspect media[0]",
});
assert.equal(driver.parseTaskResult({ taskId: "up" }, { output: { task_status: "NEW" } }).status, "UNKNOWN");

// Presenters answer in DashScope's own envelopes with the provider's links.
const stored = { request_id: "r", output: { task_id: "up", task_status: "SUCCEEDED", video_url: video, last_frame_url: image }, usage: { output_video_duration: 2 } };
assert.deepEqual(driver.native.taskStatus({}, { task_id: "task_pub", status: "SUCCESS", data: stored }), { ...stored, output: { ...stored.output, task_id: "task_pub" } });
assert.equal(driver.native.taskStatus({}, { task_id: "task_pub", status: "FAILURE", fail_reason: "timeout", data: { output: { task_status: "RUNNING" } } }).output.task_status, "FAILED");
assert.deepEqual(driver.native.error({}, { httpStatus: 400, message: "bad", requestId: "r" }), { code: "InvalidParameter", message: "bad", request_id: "r" });
assert.deepEqual(driver.native.error({ params: { task_id: "task_x" } }, { httpStatus: 404, message: "missing", requestId: "r" }), {
  __status: 200,
  __body: { request_id: "r", output: { task_id: "task_x", task_status: "UNKNOWN" } },
});
console.log("Passed HappyWan request, validation, reservation, settlement, polling and presenter checks.");
