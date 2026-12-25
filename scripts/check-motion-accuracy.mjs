#!/usr/bin/env node
// Runs the capture page's own pose worker over folders of pictures and prints
// the joints it would send. With "alone" as the last argument it prints what the
// same model says about space from each camera by itself, for comparison.
// Used by check-motion-accuracy.py and check-motion-markers.py.
import { execFileSync } from 'node:child_process';
import { createReadStream } from 'node:fs';
import { readdir, stat, writeFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import path from 'node:path';
import { followPerson } from '../apps/web/viewer/src/capture-joints.js';

const [web, out, model, rate, ...folders] = process.argv.slice(2), alone = folders.at(-1) === 'alone' && folders.pop() !== undefined;
if (!folders.length) throw new Error('usage: check-motion-accuracy.mjs <web root> <output.json> <heavy|full> <pictures a second> <folder of jpg>... [alone]');
const POLICY = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; img-src 'self'; worker-src 'self'";
const TYPES = { '.html': 'text/html', '.js': 'text/javascript', '.mjs': 'text/javascript', '.wasm': 'application/wasm' };

const server = createServer(async (request, response) => {
  const name = decodeURIComponent(new URL(request.url, 'http://x').pathname);
  response.setHeader('Content-Security-Policy', POLICY);
  if (name === '/') { response.setHeader('Content-Type', 'text/html'); response.end('<!doctype html><title>check</title>'); return; }
  const frame = name.match(/^\/frames\/(\d+)\/([\w.-]+)$/), file = frame ? path.join(folders[Number(frame[1])], frame[2]) : path.join(web, path.normalize(name));
  if (!(await stat(file).catch(() => null))?.isFile()) { response.statusCode = 404; response.end(); return; }
  response.setHeader('Content-Type', TYPES[path.extname(file)] ?? 'application/octet-stream');
  createReadStream(file).pipe(response);
});
await new Promise(done => server.listen(0, '127.0.0.1', done));
const root = execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim();
const browser = await createRequire(path.join(root, 'x.js'))('playwright').chromium.launch({ args: ['--enable-unsafe-swiftshader', '--use-angle=swiftshader'] });
try {
  const cameras = await Promise.all(folders.map(async (folder, index) => {
    const names = (await readdir(folder)).filter(name => name.endsWith('.jpg')).sort(), page = await browser.newPage();
    await page.goto(`http://127.0.0.1:${server.address().port}/`);
    if (alone) return page.evaluate(inSpace, [index, names, model]);
    const result = await page.evaluate(async ([index, names, model]) => {
      const worker = new Worker('/viewer/capture-worker.js', { type: 'module' });
      let id = 0;
      const ask = (type, images = [], more = {}) => new Promise((resolve, reject) => {
        const mine = ++id, hear = ({ data }) => { if (data.id !== mine) return; worker.removeEventListener('message', hear); if (data.failure) reject(new Error(data.failure.message)); else resolve(data.value); };
        worker.addEventListener('message', hear);
        worker.addEventListener('error', event => reject(new Error(event.message)), { once: true });
        worker.postMessage({ id: mine, type, images, ...more }, images);
      });
      // As on the page: it loads the two large files and hands them over.
      const load = async name => (await fetch(`/viewer/pose/${name}`)).blob(), runtime = await load('vision_wasm_module_internal.wasm');
      await ask('check');
      await ask('open', [], { files: { model: await load(`pose_landmarker_${model}.task`), runtime: await WebAssembly.compile(await runtime.arrayBuffer()) } });
      const rows = [];
      let size, spent = 0;
      for (const name of names) {
        const image = await createImageBitmap(await (await fetch(`/frames/${index}/${name}`)).blob());
        size = [image.width, image.height];
        const { people, each } = await ask('detect', [image]);
        rows.push(people);
        spent += each;
      }
      worker.terminate();
      return { rows, size, each: spent / names.length };
    }, [index, names, model]);
    // The page follows one person in the same way.
    const joints = followPerson(result.rows.map((people, i) => ({ time: i / rate, people })), ...result.size);
    return { width: result.size[0], height: result.size[1], milliseconds: result.each, joints };
  }));
  await writeFile(out, JSON.stringify(cameras));
} finally {
  await browser.close();
  server.close();
}

/** Runs in the page: 33 points in metres around the hips per picture, or null. */
async function inSpace([index, names, model]) {
  const { PoseLandmarker } = await import('/viewer/pose/vision_bundle.mjs');
  const landmarker = await PoseLandmarker.createFromOptions({ wasmLoaderPath: '/viewer/pose/vision_wasm_internal.js', wasmBinaryPath: '/viewer/pose/vision_wasm_internal.wasm' }, {
    baseOptions: { modelAssetBuffer: new Uint8Array(await (await fetch(`/viewer/pose/pose_landmarker_${model}.task`)).arrayBuffer()), delegate: 'CPU' },
    runningMode: 'IMAGE', numPoses: 2, minPoseDetectionConfidence: 0.3, minPosePresenceConfidence: 0.3,
  });
  const rows = [], tall = points => Math.max(...points.map(p => p.y)) - Math.min(...points.map(p => p.y));
  for (const name of names) {
    const image = await createImageBitmap(await (await fetch(`/frames/${index}/${name}`)).blob());
    const { landmarks, worldLandmarks } = landmarker.detect(image);
    image.close();
    // The athlete is the tallest person in the picture.
    const who = landmarks.reduce((best, points, i) => best < 0 || tall(points) > tall(landmarks[best]) ? i : best, -1);
    rows.push(who < 0 ? null : worldLandmarks[who].map(p => [p.x, p.y, p.z]));
  }
  landmarker.close();
  return rows;
}
