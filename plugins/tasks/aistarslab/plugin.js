// Populated by the existing upstream config synchronizer, never by model-name guesses.
const SYNCED_MODELS = {};

const MODELS = [
  "seedance-720p-c49",
  "seedance-720p-c50",
  "seedance-720p-fast-c49",
  "seedance-720p-fast-c50",
  "seedance-720p-fast-c58",
  "seedance-1080p-c47",
  "seedance-1080p-c48",
  "seedance-1080p-c53",
  "seedance-1080p-c64",
  "seedance-1080p-seedance-2.5-c54",
  "seedance-480p-c47",
  "seedance-480p-c48",
  "seedance-480p-c50",
  "seedance-480p-c53",
  "seedance-480p-c64",
  "seedance-480p-fast-c47",
  "seedance-480p-fast-c48",
  "seedance-480p-fast-c53",
  "seedance-480p-fast-c64",
  "seedance-480p-seedance-2.5-c54",
  "seedance-480p-seedance-2.5-c63",
  "seedance-4k-c47",
  "seedance-4k-c48",
  "seedance-4k-c64",
  "seedance-720p-c47",
  "seedance-720p-c48",
  "seedance-720p-c53",
  "seedance-720p-c64",
  "seedance-720p-fast-c47",
  "seedance-720p-fast-c48",
  "seedance-720p-fast-c53",
  "seedance-720p-fast-c64",
  "seedance-720p-seedance-2.5-c54",
  "seedance-720p-seedance-2.5-c63",
];

const USAGE_SCHEMA = {
  seconds: {
    type: "number",
    unit: "second",
    description: { en: "Video generation unit price", zh: "视频生成单价" },
  },
  videos: {
    type: "number",
    unit: "count",
    description: { en: "Video generation unit price", zh: "视频生成单价" },
  },
  video_input: {
    enum: ["none", "video"],
    enumLabels: { none: { en: "No reference video", zh: "无参考视频" }, video: { en: "With reference video", zh: "有参考视频" } },
    description: { en: "Reference video input", zh: "参考视频输入" },
  },
};

export const meta = {
  apiVersion: 1,
  key: "aistarslab",
  name: "AistarsLab Video",
  icon: "Jimeng.Color",
  description: {
    en: "AistarsLab video generation",
    zh: "AistarsLab 视频生成",
  },
  version: "1.1.0",
  author: { name: "Carmin" },
  models: MODELS,
  videoCapabilities: MODELS.reduce(function (result, model) {
    if (SYNCED_MODELS[model]) {
      const caps = SYNCED_MODELS[model];
      result[model] = {
        requestFormat: "unified_video_v1",
        maxPromptChars: 15000,
        resolutions: [caps.resolution],
        ratios: caps.ratios,
        minSeconds: caps.minSeconds,
        maxSeconds: caps.maxSeconds,
        frames: caps.modes.includes("frames2video"),
        maxImages: caps.maxImages,
        maxVideos: caps.maxVideos,
        maxAudios: caps.maxAudios,
      };
      if (caps.secondsSteps) result[model].secondsSteps = caps.secondsSteps;
      result[model].modes = caps.modes;
      if (!caps.modes.includes("text2video") && !caps.modes.includes("image2video"))
        result[model].requiredImages = caps.modes.includes("first-frame-to-video") ? 1 : 2;
      for (const key of ["minSeconds", "maxSeconds", "ratios"]) if (result[model][key] === undefined) delete result[model][key];
      return result;
    }
    const caps = staticCapability(model);
    // Preserve existing runtime defaults; migrate only the Canvas operator limits into metadata.
    const channel = (model.match(/-c(\d+)$/) || [])[1] || "";
    if (["53", "54", "58", "63", "64"].includes(channel)) caps.modes = ["text2video", "image2video"];
    if (["54", "63"].includes(channel)) {
      caps.maxSeconds = 30;
      caps.maxImages = 30;
      caps.maxVideos = 10;
      caps.maxAudios = 10;
      if (channel === "63") caps.ratios = ["16:9", "9:16", "1:1"];
    }
    if (channel === "58") {
      caps.minSeconds = 5;
      caps.secondsSteps = [5, 10, 15];
      caps.ratios = ["16:9", "9:16"];
      caps.maxVideos = 0;
      caps.maxAudios = 0;
    }
    result[model] = {
      requestFormat: "unified_video_v1",
      maxPromptChars: 15000,
      resolutions: [caps.resolution],
      ratios: caps.ratios,
      minSeconds: caps.minSeconds,
      maxSeconds: caps.maxSeconds,
      frames: caps.modes.includes("frames2video"),
      maxImages: caps.maxImages,
      maxVideos: caps.maxVideos,
      maxAudios: caps.maxAudios,
    };
    if (caps.secondsSteps) result[model].secondsSteps = caps.secondsSteps;
    return result;
  }, {}),
  fetchMode: "per_task",
  usageSchema: USAGE_SCHEMA,
  usageExamples: [
    { label: "5s video", facts: { seconds: 5, videos: 1, video_input: "none" } },
    { label: "10s video", facts: { seconds: 10, videos: 1, video_input: "none" } },
    { label: "5s video with reference video", facts: { seconds: 5, videos: 1, video_input: "video" } },
  ],
  protocols: [{ name: "openai_responses", supports: ["stream", "sync", "background"] }, "openai_video"],
};

// Keep aligned with relay/common.MaxTaskDurationSeconds.
const MAX_SECONDS = 3600;
const MAX_PROMPT_CHARS = 15000;

function trimmed(value) {
  return value === undefined || value === null ? "" : String(value).trim();
}

function isBlank(value) {
  return value === undefined || value === null || (typeof value === "string" && value.trim() === "");
}

function integer(value, fallback, fieldName) {
  if (isBlank(value)) return fallback;
  const parsed = Number(value);
  if (!Number.isInteger(parsed)) throw new Error((fieldName || "seconds") + " must be a positive integer");
  return parsed;
}

function positiveInteger(value, fieldName) {
  const parsed = integer(value, null, fieldName);
  if (parsed === null || parsed <= 0) throw new Error(fieldName + " must be a positive integer");
  return parsed;
}

function gcd(a, b) {
  let x = Math.abs(a);
  let y = Math.abs(b);
  while (y) {
    const t = x % y;
    x = y;
    y = t;
  }
  return x || 1;
}

function ratioFromDimensions(width, height, allowedRatios) {
  const divisor = gcd(width, height);
  const exact = String(width / divisor) + ":" + String(height / divisor);
  if (!Array.isArray(allowedRatios) || !allowedRatios.length || allowedRatios.includes(exact)) return exact;
  const target = width / height;
  let best = "";
  let bestDiff = Infinity;
  for (const ratio of allowedRatios) {
    const parts = String(ratio).split(":").map(Number);
    if (parts.length !== 2 || !parts[0] || !parts[1]) continue;
    const candidate = parts[0] / parts[1];
    const diff = Math.abs(target - candidate) / candidate;
    if (diff < bestDiff) {
      bestDiff = diff;
      best = ratio;
    }
  }
  return best && bestDiff <= 0.03 ? best : exact;
}

function normalizeSizeValue(raw, allowedRatios) {
  const value = trimmed(raw);
  if (!value) return "";
  const dims = value.match(/^([1-9][0-9]*)\s*[xX*×]\s*([1-9][0-9]*)$/);
  if (dims) return ratioFromDimensions(Number(dims[1]), Number(dims[2]), allowedRatios);
  return value;
}

function pickMetadataString(source, req, key) {
  if (!isBlank(source[key])) return trimmed(source[key]);
  const dotted = req["metadata." + key];
  if (!isBlank(dotted)) return trimmed(dotted);
  return "";
}

function normalizeMediaList(value, fieldName) {
  if (value === undefined || value === null) return [];
  if (Array.isArray(value)) return value;
  if (typeof value === "string") return trimmed(value) ? [value] : [];
  if (typeof value === "object" && value.__fileRef) return [value];
  throw new Error(fieldName + " must be a string or array");
}

function pickMetadataMedia(source, req, key) {
  const nested = source[key];
  if (Array.isArray(nested)) return nested;
  if (!isBlank(nested)) return normalizeMediaList(nested, "metadata." + key);
  const dotted = req["metadata." + key];
  if (Array.isArray(dotted)) return dotted;
  if (!isBlank(dotted)) return normalizeMediaList(dotted, "metadata." + key);
  return [];
}

function hasProvidedMetadataMedia(source, req, key) {
  return source[key] !== undefined || req["metadata." + key] !== undefined;
}

function uniqueURLs(values, kind) {
  const result = [];
  for (const raw of values || []) {
    if (raw && typeof raw === "object" && !Array.isArray(raw) && raw.__fileRef) {
      result.push(raw);
      continue;
    }
    const value = trimmed(raw);
    if (!value || result.includes(value)) continue;
    if (new RegExp("^data:" + kind + "/", "i").test(value)) {
      result.push({ __dataUrl: value, encoding: "publicUrl", mediaKind: kind });
      continue;
    }
    if (!/^https?:\/\//i.test(value)) {
      throw new Error("reference " + kind + " must be an http(s) URL");
    }
    result.push(value);
  }
  return result;
}

function mediaFromContent(metadata) {
  const result = { images: [], videos: [], audios: [] };
  for (const item of Array.isArray(metadata.content) ? metadata.content : []) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue;
    const mapping = {
      image_url: ["images", "image_url"],
      video_url: ["videos", "video_url"],
      audio_url: ["audios", "audio_url"],
    };
    const target = mapping[item.type];
    if (!target) continue;
    const media = item[target[1]];
    const value = media && typeof media === "object" ? media.url : "";
    if (trimmed(value)) result[target[0]].push(trimmed(value));
  }
  return result;
}

function normalizeMetadata(req) {
  const source = req.metadata || {};
  if (!source || typeof source !== "object" || Array.isArray(source)) throw new Error("metadata must be an object");
  const referenceMedia = { images: [], videos: [], audios: [] };
  let referenceMode = "";
  if (req.references !== undefined) {
    if (!Array.isArray(req.references)) throw new Error("references must be an array");
    if (
      ["image", "images", "videos", "audios", "input_reference"].some(function (key) {
        return req[key] !== undefined;
      }) ||
      ["images", "videos", "audios", "content"].some(function (key) {
        return source[key] !== undefined;
      }) ||
      ["images", "videos", "audios"].some(function (key) {
        return hasProvidedMetadataMedia(source, req, key);
      })
    ) {
      throw new Error("references cannot be combined with legacy reference media");
    }
    const frames = {};
    for (const ref of req.references) {
      if (!ref || typeof ref !== "object" || Array.isArray(ref)) throw new Error("each reference must be an object");
      if (!["image", "video", "audio"].includes(ref.type)) throw new Error("reference type must be image, video or audio");
      if (!["reference", "first_frame", "last_frame"].includes(ref.role)) throw new Error("reference role must be reference, first_frame or last_frame");
      if (ref.type !== "image" && ref.role !== "reference") throw new Error("only images support frame roles");
      if (typeof ref.url !== "string" || !/^https?:\/\/[^\s]+$/i.test(ref.url.trim())) throw new Error("reference media must use public HTTP(S) URLs");
      if (
        ref.duration_seconds !== undefined &&
        (ref.type !== "video" ||
          typeof ref.duration_seconds !== "number" ||
          !Number.isFinite(ref.duration_seconds) ||
          ref.duration_seconds <= 0 ||
          ref.duration_seconds > MAX_SECONDS)
      ) {
        throw new Error("reference duration_seconds must be between 0 and 3600 for video media");
      }
      if (ref.role !== "reference") {
        if (frames[ref.role]) throw new Error("frame references require one first_frame and at most one last_frame");
        frames[ref.role] = ref.url.trim();
      } else {
        const key = { image: "images", video: "videos", audio: "audios" }[ref.type];
        referenceMedia[key].push(ref.url.trim());
      }
    }
    if (frames.last_frame && !frames.first_frame) throw new Error("last_frame requires first_frame");
    if (frames.first_frame) {
      if (referenceMedia.images.length) throw new Error("frame roles cannot be mixed with ordinary image references");
      referenceMedia.images = [frames.first_frame];
      if (frames.last_frame) referenceMedia.images.push(frames.last_frame);
      referenceMode = frames.last_frame ? "frames2video" : "image2video";
      const mode = trimmed(req.mode_type) || trimmed(source.mode_type);
      if (mode && mode !== referenceMode) throw new Error("mode_type must agree with reference frame roles");
    }
  }
  const contentMedia = mediaFromContent(source);
  const metaImages = pickMetadataMedia(source, req, "images");
  const metaVideos = pickMetadataMedia(source, req, "videos");
  const metaAudios = pickMetadataMedia(source, req, "audios");
  const images = uniqueURLs(
    normalizeMediaList(req.image, "image").concat(
      normalizeMediaList(req.images, "images"),
      metaImages,
      contentMedia.images,
      referenceMedia.images,
    ),
    "image",
  );
  const videos = uniqueURLs(
    normalizeMediaList(req.videos, "videos").concat(metaVideos, contentMedia.videos, referenceMedia.videos),
    "video",
  );
  const audios = uniqueURLs(
    normalizeMediaList(req.audios, "audios").concat(metaAudios, contentMedia.audios, referenceMedia.audios),
    "audio",
  );
  return {
    resolution: trimmed(req.resolution) || pickMetadataString(source, req, "resolution"),
    size: pickMetadataString(source, req, "size"),
    ratio: trimmed(source.ratio),
    mode_type: referenceMode || trimmed(req.mode_type) || pickMetadataString(source, req, "mode_type"),
    images: images,
    videos: videos,
    audios: audios,
  };
}

function staticCapability(model) {
  if (SYNCED_MODELS[model]) return SYNCED_MODELS[model];
  const name = trimmed(model).toLowerCase();
  const match = name.match(/-c(\d+)$/);
  if (!name.startsWith("seedance-") || !match) return null;
  const channel = match[1];
  const capability = {
    strict: ["47", "48", "49", "50"].includes(channel),
    minSeconds: 4,
    maxSeconds: 15,
    maxImages: 9,
    maxVideos: 3,
    maxAudios: 3,
    modes: ["text2video", "image2video", "frames2video"],
    ratios: ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "2:3", "3:2"],
    resolution: "",
  };
  if (["47", "48", "50"].includes(channel)) {
    capability.modes = ["text2video", "image2video"];
    capability.ratios = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
  }
  if (channel === "50") {
    capability.ratios = ["16:9", "9:16", "1:1", "4:3", "3:4"];
    capability.resolution = "720p";
    return capability;
  }
  if (channel === "49") {
    capability.ratios = ["16:9", "9:16", "1:1"];
    capability.resolution = "720p";
    return capability;
  }
  if (name.includes("1080p")) capability.resolution = "1080p";
  else if (name.includes("480p")) capability.resolution = "480p";
  else if (name.includes("720p")) capability.resolution = "720p";
  else if (name.includes("4k")) capability.resolution = "4K";
  return capability;
}

function normalizedRequest(req, upstreamModel, publicModel) {
  if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
  const model = trimmed(upstreamModel || req.model);
  if (!model) throw new Error("model is required");
  const prompt = trimmed(req.prompt);
  const n = integer(req.n, 1, "n");
  if (n !== 1) throw new Error("only n=1 is supported");
  const width = isBlank(req.width) ? null : positiveInteger(req.width, "width");
  const height = isBlank(req.height) ? null : positiveInteger(req.height, "height");
  const metadata = normalizeMetadata(req);
  const capability = SYNCED_MODELS[publicModel] || SYNCED_MODELS[req.model] || SYNCED_MODELS[model] || staticCapability(model) || staticCapability(req.model);
  let defaultSeconds = 4;
  if (capability && capability.secondsSteps && capability.secondsSteps.length) {
    defaultSeconds = capability.secondsSteps.includes(4) ? 4 : capability.secondsSteps[0];
  } else if (capability && capability.minSeconds && capability.minSeconds > defaultSeconds) {
    defaultSeconds = capability.minSeconds;
  }
  const hasSeconds = !isBlank(req.seconds);
  const hasDuration = !isBlank(req.duration);
  let seconds = hasSeconds
    ? positiveInteger(req.seconds, "seconds")
    : hasDuration
      ? positiveInteger(req.duration, "duration")
      : defaultSeconds;
  if (seconds <= 0 || seconds > MAX_SECONDS) throw new Error("seconds must be between 1 and " + MAX_SECONDS);
  const hasAnyReference = metadata.images.length > 0 || metadata.videos.length > 0 || metadata.audios.length > 0;
  let mode = metadata.mode_type;
  if (!mode) mode = hasAnyReference ? "image2video" : "text2video";
  if (capability && capability.strict && mode === "image2video" && !capability.modes.includes(mode)) {
    if (metadata.images.length === 1 && !metadata.videos.length && !metadata.audios.length && capability.modes.includes("first-frame-to-video")) {
      mode = "first-frame-to-video";
    } else if (metadata.images.length === 2 && !metadata.videos.length && !metadata.audios.length && capability.modes.includes("frames2video")) {
      mode = "frames2video";
    }
  }
  let resolution = metadata.resolution;
  if (!resolution && capability) resolution = capability.resolution;
  if (/^[24]k$/i.test(resolution)) resolution = resolution.toUpperCase();
  const allowedRatios = capability && capability.ratios ? capability.ratios : null;
  let size = normalizeSizeValue(req.size, allowedRatios) || normalizeSizeValue(metadata.size, allowedRatios) || normalizeSizeValue(metadata.ratio, allowedRatios);
  if (!size && width !== null && height !== null) {
    size = ratioFromDimensions(width, height, allowedRatios);
  }
  if (!size) {
    size = allowedRatios && allowedRatios.length && !allowedRatios.includes("16:9") ? allowedRatios[0] : "16:9";
  }
  let standardRatio = "";
  for (const key of ["aspect_ratio", "ratio"]) {
    if (req[key] === undefined) continue;
    if (typeof req[key] !== "string" || !/^[1-9][0-9]{0,3}:[1-9][0-9]{0,3}$/.test(req[key].trim()))
      throw new Error("aspect_ratio must be a ratio such as 16:9");
    const ratio = req[key].trim();
    if (standardRatio && standardRatio !== ratio) throw new Error("aspect_ratio and ratio must match");
    standardRatio = ratio;
  }
  if (standardRatio) {
    for (const value of [normalizeSizeValue(req.size, allowedRatios), normalizeSizeValue(metadata.size, allowedRatios), normalizeSizeValue(metadata.ratio, allowedRatios)]) {
      if (value && value !== standardRatio) throw new Error("size and aspect_ratio must match");
    }
    size = standardRatio;
  }

  if (capability && capability.strict) {
    if (capability.secondsSteps && capability.secondsSteps.length) {
      if (!capability.secondsSteps.includes(seconds)) {
        throw new Error("seconds must be one of " + capability.secondsSteps.join(", ") + " for model " + req.model);
      }
    } else if (
      (capability.minSeconds !== undefined && seconds < capability.minSeconds) ||
      (capability.maxSeconds !== undefined && seconds > capability.maxSeconds)
    ) {
      throw new Error("seconds must be between " + capability.minSeconds + " and " + capability.maxSeconds + " for model " + req.model);
    }
    if (metadata.images.length > capability.maxImages || metadata.videos.length > capability.maxVideos || metadata.audios.length > capability.maxAudios) {
      throw new Error("input limits exceeded: images<=" + capability.maxImages + ", videos<=" + capability.maxVideos + ", audios<=" + capability.maxAudios);
    }
    if (!capability.modes.includes(mode)) throw new Error("mode is not supported by the selected model");
    if (capability.ratios && !capability.ratios.includes(size)) throw new Error("aspect ratio is not supported by the selected model");
    if (capability.resolution && resolution.toLowerCase() !== capability.resolution.toLowerCase()) {
      throw new Error("resolution is not supported by the selected model");
    }
  }
  if (mode === "text2video" && hasAnyReference) throw new Error("text2video does not accept reference images, videos or audios");
  if (mode === "image2video" && !hasAnyReference) throw new Error("image2video requires at least one reference image, video or audio");
  if (mode === "first-frame-to-video" && (metadata.images.length !== 1 || metadata.videos.length || metadata.audios.length))
    throw new Error("first-frame-to-video requires exactly one image and no reference videos or audios");
  if (mode === "frames2video" && metadata.images.length !== 2) throw new Error("frames2video requires exactly two images in first/last order");
  if ([...prompt].length > MAX_PROMPT_CHARS) throw new Error("prompt must be at most " + MAX_PROMPT_CHARS + " characters");

  const body = {
    model: model,
    prompt: prompt,
    seconds: String(seconds),
    size: size,
    n: 1,
    metadata: {
      resolution: resolution,
      mode_type: mode,
      images: metadata.images,
      videos: metadata.videos,
      audios: metadata.audios,
    },
  };
  if (resolution) body.resolution = resolution;
  return body;
}

function providerVideosURL(baseURL) {
  const base = trimmed(baseURL).replace(/\/+$/, "");
  return /\/v1$/i.test(base) ? base + "/videos" : base + "/v1/videos";
}

export function buildSubmitRequest(ctx) {
  const body = normalizedRequest(ctx.requestBody, ctx.upstreamModel, ctx.model);
  return {
    url: providerVideosURL(ctx.baseUrl),
    method: "POST",
    headers: { Authorization: "Bearer " + ctx.apiKey, Accept: "application/json", "Content-Type": "application/json" },
    body: body,
  };
}

export function parseSubmitResponse(_ctx, resp) {
  const body = resp.body || {};
  if (!body.id) {
    const message = body.error && body.error.message ? body.error.message : "provider response did not contain a task id";
    throw new Error(message);
  }
  return { taskId: String(body.id), taskData: body };
}

export function buildQueryRequest(ctx) {
  return {
    url: providerVideosURL(ctx.baseUrl) + "/" + encodeURIComponent(ctx.taskId),
    method: "GET",
    headers: { Authorization: "Bearer " + ctx.apiKey, Accept: "application/json" },
  };
}

function resultURL(body) {
  const metadata = (body && body.metadata) || {};
  return trimmed(metadata.result_url || body.result_url || body.url);
}

export function parseTaskResult(_ctx, body) {
  const statusMap = {
    queued: "SUBMITTED",
    pending: "SUBMITTED",
    in_progress: "IN_PROGRESS",
    processing: "IN_PROGRESS",
    running: "IN_PROGRESS",
    completed: "SUCCESS",
    succeeded: "SUCCESS",
    success: "SUCCESS",
    done: "SUCCESS",
    failed: "FAILURE",
    cancelled: "FAILURE",
    canceled: "FAILURE",
    expired: "FAILURE",
  };
  const rawStatus = trimmed(body && body.status).toLowerCase();
  let status = statusMap[rawStatus];
  if (!status) status = body && body.error && body.error.message ? "FAILURE" : "IN_PROGRESS";
  const result = { status: status };
  if (body && Number(body.progress) > 0 && Number(body.progress) < 100) result.progress = String(Number(body.progress)) + "%";
  if (status === "SUCCESS") {
    result.progress = "100%";
    const url = resultURL(body);
    if (url) result.url = url;
  }
  if (status === "FAILURE") result.reason = trimmed(body && body.error && body.error.message) || rawStatus || "task failed";
  return result;
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const body = normalizedRequest(ctx.requestBody || {}, ctx.upstreamModel, ctx.model);
  const facts = { seconds: Number(body.seconds), videos: 1 };
  facts.video_input = body.metadata && Array.isArray(body.metadata.videos) && body.metadata.videos.length ? "video" : "none";
  return facts;
}

export function extractUsageOnComplete() {
  return null;
}

function artifactVideoURL(ctx) {
  const data = (ctx && ctx.data) || {};
  return resultURL(data.data && typeof data.data === "object" ? data.data : data);
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" && artifactVideoURL(task) ? [{ key: "video", type: "video" }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  const url = artifactVideoURL(ctx);
  if (!url) throw new Error("artifact_not_found");
  return { url: url, method: ctx.clientRequest.method, credentialless: true };
}

function responsesInput(req) {
  const texts = [];
  const images = [];
  const input = req.input;
  if (typeof input === "string") texts.push(input);
  else if (Array.isArray(input)) {
    for (const item of input) {
      if (typeof item === "string") {
        texts.push(item);
        continue;
      }
      if (!item || typeof item !== "object" || Array.isArray(item)) continue;
      const content = item.content === undefined ? [item] : Array.isArray(item.content) ? item.content : [item.content];
      for (const part of content) {
        if (typeof part === "string") texts.push(part);
        else if (part && typeof part === "object" && !Array.isArray(part)) {
          if (["input_text", "text"].includes(part.type) && typeof part.text === "string") texts.push(part.text);
          if (["input_image", "image_url"].includes(part.type)) {
            const image = part.image_url && typeof part.image_url === "object" ? part.image_url.url : part.image_url;
            if (trimmed(image)) images.push(trimmed(image));
          }
        }
      }
    }
  }
  return { prompt: texts.filter(trimmed).join("\n"), images: images };
}

function videoText(ctx) {
  const artifact = ctx && ctx.artifacts && ctx.artifacts.video;
  const url = trimmed(artifact && artifact.url);
  if (!url) throw new Error("video artifact is unavailable");
  const escaped = url.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return '<video controls src="' + escaped + '"></video>';
}

export const protocols = {
  openai_responses: {
    decodeRequest: function (ctx) {
      if (!ctx.body || ctx.body.kind !== "json") throw new Error("JSON body required");
      const req = ctx.body.value;
      if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
      if (req.input !== undefined && typeof req.input !== "string" && !Array.isArray(req.input)) throw new Error("input must be a string or array");
      const input = responsesInput(req);
      const requestBody = Object.assign({}, req, { prompt: input.prompt || trimmed(req.prompt) });
      if (input.images.length) requestBody.images = [].concat(req.images || [], input.images);
      if (Object.prototype.hasOwnProperty.call(req, "seconds")) requestBody.seconds = req.seconds;
      normalizedRequest(requestBody, ctx.upstreamModel || req.model);
      return { kind: "submit", model: req.model, action: "generate", requestBody: requestBody };
    },
    renderEvents: function (ctx, task, previousState) {
      const status = String(task.status || "UNKNOWN").toUpperCase();
      const value = Number(String(task.progress || "").replace("%", ""));
      const progress = Number.isFinite(value) && value >= 0 && value <= 100 ? value : null;
      const state = { status: status, progress: progress };
      if (status === "SUCCESS") {
        const events = previousState && previousState.status === status ? [] : [{ type: "output", data: videoText(ctx) }];
        return { events: events, state: state, done: true };
      }
      if (status === "FAILURE")
        return { events: [{ type: "error", code: "task_failed", message: task.fail_reason || "task failed" }], state: state, done: true };
      if (previousState && previousState.status === status && previousState.progress === progress) return { events: [], state: state, done: false };
      const event = { type: "progress", message: status.toLowerCase() };
      if (progress !== null) event.progress = progress;
      return { events: [event], state: state, done: false };
    },
    renderFinal: function (ctx) {
      return {
        output: [
          { type: "message", status: "completed", role: "assistant", content: [{ type: "output_text", text: videoText(ctx), annotations: [], logprobs: [] }] },
        ],
        metadata: { vendor: "aistarslab" },
      };
    },
  },
  openai_video: {
    decodeRequest: function (ctx) {
      if (!ctx.body || (ctx.body.kind !== "json" && ctx.body.kind !== "multipart")) {
        throw new Error("JSON or multipart body required");
      }
      let req;
      if (ctx.body.kind === "json") {
        if (!ctx.body.value || typeof ctx.body.value !== "object" || Array.isArray(ctx.body.value)) throw new Error("JSON object required");
        req = Object.assign({}, ctx.body.value);
      } else {
        req = {};
        const fields = ctx.body.fields || {};
        const listFieldNames = new Set(["images", "videos", "audios", "metadata.images", "metadata.videos", "metadata.audios"]);
        const first = function (name) {
          const values = fields[name] || [];
          if (values.length > 1) throw new Error(name + " must be provided once");
          return values[0];
        };
        for (const name of Object.keys(fields)) {
          const values = fields[name] || [];
          if (listFieldNames.has(name)) {
            if (values.length === 1 && trimmed(values[0]).startsWith("[")) {
              try {
                const parsed = JSON.parse(values[0]);
                if (!Array.isArray(parsed)) throw new Error();
                req[name] = parsed;
              } catch {
                throw new Error(name + " must be a URL string or JSON array string");
              }
            } else if (values.length > 1) {
              req[name] = values;
            } else {
              req[name] = values[0];
            }
          } else {
            req[name] = first(name);
          }
        }
        if (req.metadata !== undefined) {
          if (isBlank(req.metadata)) {
            delete req.metadata;
          } else {
            try {
              req.metadata = JSON.parse(req.metadata);
            } catch {
              throw new Error("metadata must be a JSON object string");
            }
            if (!req.metadata || typeof req.metadata !== "object" || Array.isArray(req.metadata)) {
              throw new Error("metadata must be a JSON object string");
            }
          }
        }
        if (req.references !== undefined) {
          if (isBlank(req.references)) {
            delete req.references;
          } else {
            try {
              req.references = JSON.parse(req.references);
            } catch {
              throw new Error("references must be a JSON array string");
            }
          }
        }
        for (const numField of ["seconds", "duration", "n", "width", "height"]) {
          if (!isBlank(req[numField])) req[numField] = Number(req[numField]);
        }
        const files = ctx.body.files || [];
        if (files.length > 1) throw new Error("input_reference must be provided once");
        if (files.length === 1) {
          if (files[0].field !== "input_reference") throw new Error("unexpected file field: " + files[0].field);
          req.images = [{ __fileRef: files[0].ref, encoding: "publicUrl", mediaKind: "image", maxBytes: 31457280 }];
        }
      }
      const model = ctx.model || req.model;
      normalizedRequest(req, ctx.upstreamModel || model);
      return { kind: "submit", model: model, action: "generate", requestBody: Object.assign({}, req, { model: model }) };
    },
    render: function (_ctx, task) {
      const statusMap = { NOT_START: "queued", SUBMITTED: "queued", QUEUED: "queued", IN_PROGRESS: "in_progress", SUCCESS: "completed", FAILURE: "failed" };
      const output = {
        id: task.task_id,
        task_id: task.task_id,
        object: "video",
        model: "",
        status: statusMap[task.status] || "unknown",
        progress: Number(String(task.progress || "0").replace("%", "")),
        created_at: task.created_at,
      };
      if (task.updated_at) output.completed_at = task.updated_at;
      if (task.status === "FAILURE") output.error = { message: task.fail_reason || "task failed", code: "task_failed" };
      return output;
    },
  },
};
