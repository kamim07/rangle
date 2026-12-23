import { createHash } from 'node:crypto';
import { mkdir, readFile, rename, rm, writeFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';

/**
 * Fetches the pose models that phones load from this origin: the larger one, and
 * the smaller one for phones that are too slow for it. The files are not in the
 * repository because of their size. Their addresses have a version, and their
 * bytes are pinned as well: anything else is refused and never written. Behind a
 * proxy, set NODE_USE_ENV_PROXY=1.
 *
 * Both are BlazePose GHUM 3D by Google, Apache License 2.0 according to its model
 * card, https://storage.googleapis.com/mediapipe-assets/Model%20Card%20BlazePose%20GHUM%203D.pdf
 */
const released = (name, bytes, sha256) => ({ url: `https://storage.googleapis.com/mediapipe-models/pose_landmarker/${name}/float16/1/${name}.task`, bytes, sha256 });
export const MODELS = [
  released('pose_landmarker_heavy', 30664242, '64437af838a65d18e5ba7a0d39b465540069bc8aae8308de3e318aad31fcbc7b'),
  released('pose_landmarker_full', 9398198, '5134a3aad27a58b93da0088d431f366da362b44e3ccfbe3462b3827a839011b1'),
];
export const fileOf = model => model.url.split('/').at(-1);
const FOLDER = new URL('../web/viewer/pose/', import.meta.url);

export const genuine = (data, { bytes, sha256 }) => data.length === bytes && createHash('sha256').update(data).digest('hex') === sha256;

/** Returns "present" or "fetched"; throws when the right bytes cannot be had. */
export async function fetchPose(model, { folder = FOLDER, get = fetch } = {}) {
  const target = new URL(fileOf(model), folder);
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
  for (const model of MODELS) console.log(`${fileOf(model)} ${await fetchPose(model)}: ${model.bytes} bytes, SHA-256 ${model.sha256}`);
}
