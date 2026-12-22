import { createHash } from 'node:crypto';
import { mkdir, readFile, rename, rm, writeFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';

/**
 * Fetches the pose model that phones load from this origin. The file is not in
 * the repository because of its size. Its address has a version, and its bytes
 * are pinned as well: anything else is refused and never written. Behind a
 * proxy, set NODE_USE_ENV_PROXY=1.
 */
export const MODEL = {
  url: 'https://storage.googleapis.com/mediapipe-models/pose_landmarker/pose_landmarker_full/float16/1/pose_landmarker_full.task',
  bytes: 9398198,
  sha256: '5134a3aad27a58b93da0088d431f366da362b44e3ccfbe3462b3827a839011b1',
};
const FOLDER = new URL('../web/viewer/pose/', import.meta.url);

export const genuine = (data, { bytes, sha256 } = MODEL) => data.length === bytes && createHash('sha256').update(data).digest('hex') === sha256;

/** Returns "present" or "fetched"; throws when the right bytes cannot be had. */
export async function fetchPose({ model = MODEL, folder = FOLDER, get = fetch } = {}) {
  const target = new URL(model.url.split('/').at(-1), folder);
  const there = await readFile(target).catch(() => null);
  if (there && genuine(there, model)) return 'present';
  // A wrong file must not stay where the server would hand it out.
  if (there) await rm(target);
  const response = await get(model.url, { redirect: 'error', signal: AbortSignal.timeout(120000) });
  if (!response.ok) throw new Error(`${model.url} answered ${response.status}`);
  const data = new Uint8Array(await response.arrayBuffer());
  if (!genuine(data, model)) throw new Error(`${model.url} did not deliver the pinned file (${data.length} bytes); nothing was written`);
  await mkdir(folder, { recursive: true });
  const part = new URL(`${target.href}.${process.pid}.part`);
  try {
    await writeFile(part, data);
    await rename(part, target);
  } finally { await rm(part, { force: true }); }
  return 'fetched';
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  console.log(`pose model ${await fetchPose()}: ${MODEL.bytes} bytes, SHA-256 ${MODEL.sha256}`);
}
