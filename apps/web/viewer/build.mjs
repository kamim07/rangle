import { build } from 'esbuild';
import { copyFile, mkdir, readFile, writeFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';
import { LOADED } from './src/any-languages.js';
import { patchTextureSizing } from './texture-sizing.mjs';

const upstream = JSON.parse(await readFile(new URL('node_modules/@mkkellogg/gaussian-splats-3d/package.json', import.meta.url), 'utf8'));
let patchedModules = 0;

const notices = await Promise.all([
  ['GaussianSplats3D 0.4.7', 'node_modules/@mkkellogg/gaussian-splats-3d/LICENSE'],
  ['three 0.160.0', 'node_modules/three/LICENSE'],
].map(async ([name, path]) => `${name}\n\n${await readFile(new URL(path, import.meta.url), 'utf8')}`));
await build({
  entryPoints: { viewer: 'src/index.js', 'private-preview': 'src/private-preview.js', delivery: 'src/delivery.js', 'frame-worker': 'src/frame-worker.js',
    'temporal-worker': 'src/temporal-worker.js' },
  bundle: true, format: 'esm', minify: true,
  legalComments: 'eof', outdir: '../web/viewer',
  plugins: [{
    name: 'gaussian-splats-texture-sizing',
    setup(bundler) {
      bundler.onLoad({ filter: /gaussian-splats-3d\.module\.js$/ }, async ({ path }) => {
        const contents = patchTextureSizing(await readFile(path, 'utf8'), upstream.version);
        patchedModules++;
        return { contents, loader: 'js' };
      });
    },
  }],
  banner: { js: '/*! GaussianSplats3D and three.js MIT notices: ./THIRD_PARTY_LICENSES.txt */' },
});
if (patchedModules !== 1) throw new Error('GaussianSplats3D texture sizing patch was not applied exactly once');
await writeFile(new URL('../web/viewer/THIRD_PARTY_LICENSES.txt', import.meta.url), notices.join('\n\n'));

// Joint-only replay and capture. They share nothing with the Gaussian viewer,
// so an old phone loads a small page instead of a splat renderer.
// Browsers read modules as UTF-8, whatever a server or a page says about them. Only
// about the first script of a worker Chromium believes the server, so those stay ASCII.
for (const [charset, entryPoints] of Object.entries({
  utf8: { 'motion-view': 'src/motion-view.js', 'motion-embed': 'src/motion-embed.js', capture: 'src/capture-page.js', engine: 'src/engine.js', offline: 'src/offline.js', any: 'src/any-page.js', 'any-early': 'src/any-early.js',
    // A page loads only the language that it shows.
    ...Object.fromEntries(LOADED.map(code => [`any-words-${code}`, `src/any-words-${code}.js`])) },
  ascii: { 'capture-worker': 'src/capture-worker.js', 'engine-worker': 'src/engine-worker.js' },
})) await build({
  entryPoints, charset, bundle: true, format: 'esm', minify: true, legalComments: 'eof', outdir: '../web/viewer',
  external: ['./pose/*', './engine/*'],
  plugins: [{
    // The lists of words are run here, so that a phone gets words and neither notes for translators nor a second language.
    name: 'words-of-one-language',
    setup(bundler) {
      bundler.onLoad({ filter: /any-words-\w+\.js$/ }, async ({ path }) => ({ contents: `export const words = ${JSON.stringify((await import(pathToFileURL(path))).words)};` }));
    },
  }],
  banner: { js: '/*! three.js MIT notice: ./THIRD_PARTY_LICENSES.txt; MediaPipe Apache-2.0: ./pose/LICENSE and ./pose/NOTICE */' },
});
// The pose runtime is served from this origin: the page's security policy
// allows no other. The model file itself is fetched by fetch-pose.mjs.
const pose = new URL('../web/viewer/pose/', import.meta.url);
await mkdir(pose, { recursive: true });
for (const name of ['LICENSE', 'NOTICE', 'vision_bundle.mjs', 'wasm/vision_wasm_internal.js', 'wasm/vision_wasm_internal.wasm',
  'wasm/vision_wasm_module_internal.js', 'wasm/vision_wasm_module_internal.wasm']) {
  // Many file servers do not know .mjs, and browsers refuse a module without the right type.
  await copyFile(new URL(`node_modules/@mediapipe/tasks-vision/${name}`, import.meta.url), new URL(name.split('/').at(-1).replace('.mjs', '.js'), pose));
}
