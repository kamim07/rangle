import { copyFile, mkdir, rm } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { GROUPS, writeOffline } from './build-offline.mjs';

/**
 * Collects the pages that work without a server into dist-motion, a folder for
 * any file server. Run "npm run build", "npm run build:engine" and, for pages
 * that look at people, "npm run fetch-pose" before; "npm run build:static" does
 * the first two.
 */
const at = path => fileURLToPath(new URL(path, import.meta.url)), web = at('../web'), out = at('dist-motion');
// Served, but not stored on devices: parts for pages that other people make, licences, and what only browsers without module workers need.
const BESIDE = ['viewer/motion-embed.js', 'viewer/engine.js', 'viewer/offline.js', 'viewer/THIRD_PARTY_LICENSES.txt', 'viewer/engine/LICENSE', 'viewer/pose/LICENSE', 'viewer/pose/NOTICE',
  'viewer/pose/vision_wasm_internal.js', 'viewer/pose/vision_wasm_internal.wasm'];

const place = async (from, to) => {
  await mkdir(dirname(join(out, to)), { recursive: true });
  await copyFile(from, join(out, to));
};
await rm(out, { recursive: true, force: true });
const missing = [];
for (const name of [...Object.values(GROUPS).flat(), ...BESIDE]) await place(join(web, name), name).catch(error => { if (error.code !== 'ENOENT') throw error; missing.push(name); });
const [first] = GROUPS.pages;
await place(join(web, first), 'index.html');
await place(at('../../../LICENSE'), 'LICENSE');
await place(at('static-README.md'), 'README.md');
const list = await writeOffline(out, { ...GROUPS, pages: ['index.html', ...GROUPS.pages] });

const groups = new Set(Object.values(list).map(([group]) => group));
console.log(`dist-motion holds ${Object.keys(list).length} listed files: ${[...groups].join(', ')}`);
if (missing.length) console.log(`not there: ${missing.join(', ')}`);
