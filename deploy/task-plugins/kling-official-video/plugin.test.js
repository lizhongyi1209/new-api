import { expect, test } from "bun:test";
import {
  meta,
  buildSubmitRequest,
  buildQueryRequest,
  parseSubmitResponse,
  parseTaskResult,
  extractUsageOnComplete,
  listArtifacts,
  buildContentRequest,
} from "./plugin.js";

globalThis.utils = { unixNow: () => 0, jwtSignHS256: () => "signed" };

function task(model, action, request) {
  const ctx = {
    model,
    action,
    taskId: "test",
    officialRequest: request,
    baseUrl: "https://api-beijing.klingai.com",
  };
  ctx.state = parseSubmitResponse(ctx, { body: { data: { id: ctx.taskId } } }).state;
  return ctx;
}
function modern(ctx, extra) {
  return {
    data: [
      {
        id: ctx.taskId,
        status: "succeeded",
        outputs: [{ type: "video", duration: "5.041" }],
        ...extra,
      },
    ],
  };
}
test("4K HDR applies to output once and image Elements settle without video input", () => {
  const ctx = task("kling-4.0", "kling40Omni", {
    settings: { resolution: "4k", duration: 5, dynamic_range: "hdr" },
    contents: [{ type: "element", id: "subject", element_id: "1" }],
  });
  expect(
    extractUsageOnComplete(ctx, null, modern(ctx, { usage: { output_duration: "5" } })),
  ).toEqual({ billed_seconds: 5, video_input: "none", hdr_seconds: 5 });
  expect(
    extractUsageOnComplete(
      ctx,
      null,
      modern(ctx, { usage: { output_duration: "5", input_duration: "6.25" } }),
    ),
  ).toEqual({ billed_seconds: 11.25, video_input: "video", hdr_seconds: 5 });
});
test("a missing reference duration stays pending until final usage arrives", () => {
  const ctx = task("kling-4.0-flash", "kling40Omni", {
    settings: { duration: 5 },
    contents: [{ type: "feature_video" }],
  });
  expect(parseTaskResult(ctx, modern(ctx, { usage: { output_duration: "5" } })).status).toBe(
    "IN_PROGRESS",
  );
  expect(
    parseTaskResult(ctx, modern(ctx, { usage: { output_duration: "5", input_duration: "6" } }))
      .status,
  ).toBe("SUCCESS");
});
test("timestamps are normalized even at the duration limit", () => {
  const ctx = task("kling-4.0-flash", "kling40Text", { settings: {}, contents: [] });
  const response = modern(ctx, { outputs: [{ type: "video", duration: "20.041" }] });
  expect(extractUsageOnComplete(ctx, null, response)).toEqual({
    billed_seconds: 20,
    video_input: "none",
  });
});
test("credit models reserve from the request and settle on delivered seconds, ignoring upstream deductions", () => {
  const legacy = task("kling-v3", "textGenerate", { mode: "std", duration: "5", sound: "off" });
  expect(legacy.state).toMatchObject({ units: 3, units_source: "estimated" });
  const row = { task_id: "test", task_status: "succeed", task_result: { videos: [{ duration: "5.041" }] } };
  const receipt = { final_unit_deduction: "0.5", final_balance_deduction: { quota: "0.2", list_price: "2.5" } };
  expect(extractUsageOnComplete(legacy, null, { data: { ...row, ...receipt } })).toEqual({ units: 3, units_source: "reported" });

  const omni = task("kling-3.0-omni", "omniVideo30", { settings: { resolution: "1080p", audio: "native", duration: 5 } });
  expect(omni.state.units).toBe(5);
  const billed = modern(omni, { billing: [{ charge_type: "unit", amount: 2 }, { charge_type: "cash", currency: "CNY", amount: 0.1, list_price: 3 }] });
  expect(extractUsageOnComplete(omni, null, billed).units).toBe(5);

  const defaultDuration = task("kling-3.0-omni", "kling40Omni", { contents: [{ type: "prompt", text: "p" }], settings: { aspect_ratio: "16:9" } });
  expect(defaultDuration.state.units).toBe(3);
});
test("Motion Control reserves its longest output and settles on the rounded video length", () => {
  const facingImage = task("kling-3.0", "motionControl30", { settings: { character_orientation: "image", resolution: "720p" } });
  expect(facingImage.state).toMatchObject({ units: 9, units_source: "estimated" });
  const facingVideo = task("kling-3.0", "motionControl30", { settings: { character_orientation: "video", resolution: "1080p" } });
  expect(facingVideo.state.units).toBe(36);
  const delivered = { data: [{ id: "test", status: "succeeded", outputs: [{ type: "video", duration: "2.933" }] }] };
  expect(extractUsageOnComplete(facingImage, null, delivered)).toEqual({ units: 2.7, units_source: "reported" });
});
test("kling-3.0 on the unified routes is priced as video generation, not Motion Control", () => {
  const unified = task("kling-3.0", "kling40Text", { prompt: "p", settings: { resolution: "720p", duration: 5 } });
  expect(unified.state.creditRate).toBe(0.6);
  const motion = task("kling-3.0", "motionControl30", { settings: { resolution: "720p" } });
  expect(motion.state.creditRate).toBe(0.9);
});

// Relays of the official API (TokenMart): one Bearer key, no billing lines.
function relayTask(model, action, request) {
  const ctx = {
    model,
    action,
    taskId: "950079555921253320",
    officialRequest: request,
    apiKey: "sk-upstream",
    baseUrl: "https://model.service-inference.ai/",
  };
  ctx.state = parseSubmitResponse(ctx, { body: { code: 0, data: { id: ctx.taskId, status: "submitted" } } }).state;
  return ctx;
}
function relayDone(ctx, extra) {
  return {
    code: 0,
    data: [{ id: ctx.taskId, status: "succeeded", outputs: [{ type: "video", url: "https://cdn/x.mp4", duration: "5.04" }], ...extra }],
  };
}


test("submits to the unified path with the Bearer key and queries /tasks", () => {
  const ctx = relayTask("kling-3.0", "kling40Image", { contents: [{ type: "first_frame", url: "https://x/f.png" }] });
  const submit = buildSubmitRequest(ctx);
  expect(submit.url).toBe("https://model.service-inference.ai/image-to-video/kling-3.0");
  expect(submit.headers.Authorization).toBe("Bearer sk-upstream");
  expect(buildQueryRequest(ctx).url).toBe("https://model.service-inference.ai/tasks?task_ids=950079555921253320");
  expect(buildSubmitRequest(relayTask("kling-3.0-omni", "kling40Omni", { contents: [] })).url).toBe(
    "https://model.service-inference.ai/omni-video/kling-3.0-omni",
  );
});


test("Kling 3.0 settles credits from the rate card without billing lines", () => {
  const silent = relayTask("kling-3.0", "kling40Text", { prompt: "p", settings: { resolution: "1080p", duration: 5 } });
  expect(extractUsageOnComplete(silent, null, relayDone(silent))).toEqual({ units: 4, units_source: "reported" });
  const audio = relayTask("kling-3.0", "kling40Text", { prompt: "p", settings: { audio: "native" } });
  expect(extractUsageOnComplete(audio, null, relayDone(audio))).toEqual({ units: 4.5, units_source: "reported" });
  const omniRef = relayTask("kling-3.0-omni", "kling40Omni", {
    contents: [{ type: "feature_video", url: "https://x/v.mp4" }],
    settings: { resolution: "4k" },
  });
  expect(extractUsageOnComplete(omniRef, null, relayDone(omniRef))).toEqual({ units: 15, units_source: "reported" });
});

test("Kling 4.0 settles reported seconds and maps official statuses", () => {
  const ctx = relayTask("kling-4.0-flash", "kling40Text", { prompt: "p", settings: { duration: 3 } });
  const response = relayDone(ctx, { usage: { output_duration: "3" } });
  expect(extractUsageOnComplete(ctx, null, response)).toEqual({ billed_seconds: 3, video_input: "none" });
  expect(parseTaskResult(ctx, response)).toMatchObject({ status: "SUCCESS", url: "https://cdn/x.mp4" });
  expect(parseTaskResult(ctx, { code: 0, data: [{ id: ctx.taskId, status: "processing" }] }).status).toBe("IN_PROGRESS");
  expect(parseTaskResult(ctx, { code: 0, data: [{ id: ctx.taskId, status: "failed", message: "audit" }] })).toMatchObject({
    status: "FAILURE",
    reason: "audit",
  });
});

test("an upstream rejection surfaces its message", () => {
  const ctx = relayTask("kling-4.0", "kling40Text", { prompt: "p" });
  expect(() => parseSubmitResponse(ctx, { body: { code: 1201, message: "bad resolution" } })).toThrow("bad resolution");
});

test("Image 4.0 routes to Kling's kling-4.0 image paths and bills delivered images", () => {
  const ctx = relayTask("kling-image-4.0", "klingImage40", {
    contents: [{ type: "prompt", text: "dog" }, { type: "refer_image", url: "https://x/a.png" }, { type: "element", element_id: 1 }],
    settings: { result_type: "series", series_amount: "auto", resolution: "4k" },
  });
  expect(buildSubmitRequest(ctx).url).toBe("https://model.service-inference.ai/image-generation/kling-4.0");
  expect(ctx.state).toEqual({ images: 10, reference_images: 2, kind: "image", resolution: "4k" });
  const response = {
    code: 0,
    data: [{ id: ctx.taskId, status: "succeeded", outputs: [{ type: "image", url: "https://cdn/1.png" }, { type: "image", url: "https://cdn/2.png" }, { type: "image", url: "https://cdn/3.png" }] }],
  };
  expect(extractUsageOnComplete(ctx, null, response)).toEqual({ images: 3, reference_images: 2, kind: "image", resolution: "4k" });
  expect(parseTaskResult(ctx, response)).toMatchObject({ status: "SUCCESS", url: "https://cdn/1.png" });
  const stored = { status: "SUCCESS", action: "klingImage40", taskId: ctx.taskId, data: response };
  expect(listArtifacts(stored)).toEqual([
    { key: "image-1", type: "image" },
    { key: "image-2", type: "image" },
    { key: "image-3", type: "image" },
  ]);
  expect(buildContentRequest({ ...stored, artifactKey: "image-2", clientRequest: { method: "GET" } }).url).toBe("https://cdn/2.png");
  expect(() => buildContentRequest({ ...stored, artifactKey: "image-4", clientRequest: { method: "GET" } })).toThrow("artifact_not_found");
  const empty = { code: 0, data: [{ id: ctx.taskId, status: "succeeded", outputs: [] }] };
  expect(parseTaskResult(ctx, empty).status).toBe("IN_PROGRESS");
});

test("long images reserve one image priced by skill and length", () => {
  const ecommerce = relayTask("kling-image-4.0", "klingLongImage40", {
    contents: [{ type: "prompt", text: "p" }, { type: "refer_image", url: "https://x/a.png" }],
    settings: { skill: "ecommerce", length: "long", resolution: "2k" },
  });
  expect(buildSubmitRequest(ecommerce).url).toBe("https://model.service-inference.ai/long-image-generation/kling-4.0");
  expect(ecommerce.state).toEqual({ images: 1, reference_images: 1, kind: "ecommerce_long", resolution: "2k" });
  const webpage = relayTask("kling-image-4.0", "klingLongImage40", { contents: [{ type: "prompt", text: "p" }], settings: { skill: "webpage" } });
  expect(webpage.state).toEqual({ images: 1, reference_images: 0, kind: "webpage", resolution: "1k" });
});

test("the earlier /kling 3.0 Omni route reaches the unified path", () => {
  const ctx = relayTask("kling-3.0-omni", "omniVideo30", { contents: [{ type: "prompt", text: "p" }], settings: { resolution: "1080p", audio: "native" } });
  expect(buildSubmitRequest(ctx).url).toBe("https://model.service-inference.ai/omni-video/kling-3.0-omni");
  expect(ctx.state.creditRate).toBe(1);
});

test("serves official and relay models, including Image 4.0", () => {
  expect(meta.key).toBe("kling-official-video");
  expect(meta.models.sort()).toEqual([
    "kling-3.0",
    "kling-3.0-omni",
    "kling-4.0",
    "kling-4.0-flash",
    "kling-image-4.0",
    "kling-v2-6",
    "kling-v3",
    "kling-v3-omni",
  ]);
});

test("AccessKey|SecretKey signs a JWT while a single key is sent as Bearer", () => {
  const ctx = relayTask("kling-4.0", "kling40Text", { prompt: "p" });
  expect(buildSubmitRequest({ ...ctx, apiKey: "ak|sk" }).headers.Authorization).toBe("Bearer signed");
  expect(buildSubmitRequest({ ...ctx, apiKey: "api-key-kling-x" }).headers.Authorization).toBe("Bearer api-key-kling-x");
  expect(() => buildSubmitRequest({ ...ctx, officialRequest: null })).toThrow("kling-official-video");
});
