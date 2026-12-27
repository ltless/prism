#!/usr/bin/env node

/**
 * Downloads the optional face models used by prism's People feature
 * (YuNet detector + ArcFace w600k_r50 recognizer) into models/faces/.
 *
 * AI indexing (RAM++ tags + CLIP embeddings) works without these files;
 * People stays empty until they are present and images are (re)indexed.
 *
 *   pnpm setup:faces
 */

import fsp from "node:fs/promises";
import path from "node:path";
import { Readable } from "node:stream";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const MODELS_DIR = process.env.AI_MODELS_PATH
  ? path.resolve(process.env.AI_MODELS_PATH)
  : path.join(__dirname, "../models");
const FACES_DIR = path.join(MODELS_DIR, "faces");

const MODELS = [
  {
    file: "face_detection_yunet_2023mar.onnx",
    url: "https://huggingface.co/opencv/face_detection_yunet/resolve/main/face_detection_yunet_2023mar.onnx",
    size: 232589,
  },
  {
    file: "face_recognition_arcface_w600k_r50.onnx",
    url: "https://huggingface.co/immich-app/buffalo_l/resolve/main/recognition/model.onnx",
    size: 174383860,
  },
];

async function fileSize(file) {
  try {
    const stat = await fsp.stat(file);
    return stat.size;
  } catch {
    return -1;
  }
}

async function download(model) {
  const dest = path.join(FACES_DIR, model.file);
  if ((await fileSize(dest)) === model.size) {
    console.log(`= ${model.file} already present (${model.size} bytes)`);
    return;
  }

  console.log(`> downloading ${model.file}...`);
  const res = await fetch(model.url, { redirect: "follow" });
  if (!res.ok || !res.body) {
    throw new Error(`${res.status} ${res.statusText} for ${model.url}`);
  }
  const tmp = `${dest}.part`;
  await fsp.mkdir(FACES_DIR, { recursive: true });
  await fsp.writeFile(tmp, Readable.fromWeb(res.body));

  const size = await fileSize(tmp);
  if (size !== model.size) {
    await fsp.rm(tmp, { force: true });
    throw new Error(`size mismatch for ${model.file}: got ${size}, expected ${model.size}`);
  }
  await fsp.rename(tmp, dest);
  console.log(`+ ${model.file} (${size} bytes)`);
}

async function main() {
  await fsp.mkdir(FACES_DIR, { recursive: true });
  console.log(`Target directory: ${FACES_DIR}`);
  for (const model of MODELS) {
    await download(model);
  }
  console.log("Face models ready. Restart the backend; new image AI jobs will detect faces.");
}

main().catch((err) => {
  console.error(`Failed to download face models: ${err.message}`);
  process.exitCode = 1;
});
