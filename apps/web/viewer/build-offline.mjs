import { build } from 'esbuild';
import { createHash } from 'node:crypto';
import { readFile, stat, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { MORE } from './src/any-languages.js';

/**
 * The files of the pages that work without a server, in the groups in which a
 * device stores them (src/offline.js). A new page: add it and its script to
 * pages. Paths are relative to the folder of the pages.
 */
export const GROUPS = {
  // Stored on the first visit. The first one is also what visitors of the folder see.
  pages: ['anywhere.html', 'viewer/any.js', ...Object.keys(MORE).map(code => `viewer/any-words-${code}.js`),
    'motion.html', 'motion-sample.rgm', 'viewer/motion-view.js', 'viewer/motion-embed.js', 'viewer/engine.js', 'viewer/engine-worker.js', 'viewer/offline.js'],
  // Stored when a page asks for it.
  engine: ['viewer/engine/engine.wasm', 'viewer/engine/wasm_exec.js'],
  pose: ['viewer/capture-worker.js', 'viewer/pose/vision_bundle.js', 'viewer/pose/vision_wasm_module_internal.js', 'viewer/pose/vision_wasm_module_internal.wasm',
    'viewer/pose/pose_landmarker_heavy.task', 'viewer/pose/pose_landmarker_full.task'],
};

export const entry = (group, data) => [group, data.length, createHash('sha256').update(data).digest('hex')];

/** Group, size and SHA-256 of every file that is there, by name. A group with a missing file is left out as a whole. */
export async function listFiles(folder, groups = GROUPS) {
  const list = {};
  for (const [group, names] of Object.entries(groups)) {
    const there = await Promise.all(names.map(name => stat(join(folder, name)).then(info => info.isFile(), () => false)));
    if (there.includes(false)) {
      if (group === 'pages') throw new Error(`${folder} has no ${names[there.indexOf(false)]}`);
      continue;
    }
    for (const name of names) list[name] = entry(group, await readFile(join(folder, name)));
  }
  return list;
}

/** The service worker with the list inside: a change of any file changes the worker, and that is what browsers look for. */
export async function offlineWorker(list) {
  const { outputFiles: [{ text }] } = await build({
    entryPoints: [fileURLToPath(new URL('src/offline-worker.js', import.meta.url))], bundle: true, format: 'iife', minify: true, write: false,
    define: { FILES: JSON.stringify(list) },
  });
  return text;
}

export async function writeOffline(folder, groups) {
  const list = await listFiles(folder, groups);
  await writeFile(join(folder, 'motion-offline.js'), await offlineWorker(list));
  return list;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  if (process.argv.length !== 3) throw new Error('usage: node build-offline.mjs <folder of motion.html>');
  const list = await writeOffline(process.argv[2]);
  console.log(`motion-offline.js lists ${Object.keys(list).length} files`);
}
