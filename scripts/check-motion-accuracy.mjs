#!/usr/bin/env node
// Runs the capture page's own pose worker over folders of pictures and prints
// the joints it would send. Used by check-motion-accuracy.py.
import { execFileSync } from 'node:child_process';
import { createReadStream } from 'node:fs';
import { readdir, stat, writeFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import path from 'node:path';
import { followPerson } from '../apps/web/viewer/src/capture-joints.js';

const [web, out, model, ...folders] = process.argv.slice(2);
if (!folders.length) throw new Error('usage: check-motion-accuracy.mjs <web root> <output.json> <heavy|full> <folder of jpg>...');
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
    const result = await page.evaluate(async ([index, names, model]) => {
      const worker = new Worker('/viewer/capture-worker.js', { type: 'module' });
      let id = 0;
      const ask = (type, images = [], more = {}) => new Promise((resolve, reject) => {
        const mine = ++id, hear = ({ data }) => { if (data.id !== mine) return; worker.removeEventListener('message', hear); if (data.failure) reject(new Error(data.failure.message)); else resolve(data.value); };
        worker.addEventListener('message', hear);
        worker.addEventListener('error', event => reject(new Error(event.message)), { once: true });
        worker.postMessage({ id: mine, type, images, ...more }, images);
      });
      await ask('open', [], { model });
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
    // The frames are 1/60 s apart; the page follows one person in the same way.
    const joints = followPerson(result.rows.map((people, i) => ({ time: i / 60, people })), ...result.size);
    return { width: result.size[0], height: result.size[1], milliseconds: result.each, joints };
  }));
  await writeFile(out, JSON.stringify(cameras));
} finally {
  await browser.close();
  server.close();
}
