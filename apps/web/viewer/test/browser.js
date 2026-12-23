import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import { createServer as createSocket } from 'node:net';
import { extname, join } from 'node:path';
import { after, before } from 'node:test';

/** What the tests and the check-*.mjs need to work with a real browser. */

/** Playwright, from here or from where npm installs for all projects. */
export function playwright() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try { return createRequire(place())('playwright'); } catch { /* the next place */ }
  }
  throw new Error('Playwright was not found. Install it, or run this where it is installed globally.');
}

const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.json': 'application/json' };
/** The source of a script. The browser runs the pages from there, not as they were built. */
export const sourceOf = name => new URL(`../src/${name}`, import.meta.url);
/**
 * A browser and a server for all tests of one file. find(name, path, request) says
 * what the server answers: the address of a file, or { body, type, status }, or
 * nothing. Tests with these options are skipped where there is no browser.
 */
export function stage(find, timeout = 60_000) {
  let chromium;
  try { ({ chromium } = playwright()); } catch { /* the tests are skipped */ }
  const there = !!chromium && existsSync(chromium.executablePath());
  const it = { asked: [], options: { skip: there ? false : 'needs Playwright with Chromium', timeout } };
  before(async () => {
    if (!there) return;
    it.server = createServer(async (request, response) => {
      it.asked.push(request.url);
      const { pathname } = new URL(request.url, 'http://x');
      try {
        const found = await find(pathname.split('/').at(-1), pathname, request), { body, status = 200, type = TYPES[extname(pathname)] ?? 'application/octet-stream' } = found instanceof URL ? { body: await readFile(found) } : found;
        response.writeHead(status, { 'Content-Type': type, 'Cache-Control': 'no-store' }).end(body);
      } catch { response.writeHead(404).end(); }
    });
    await new Promise(done => it.server.listen(0, '127.0.0.1', done));
    it.home = `http://127.0.0.1:${it.server.address().port}`;
    it.browser = await chromium.launch({ args: ['--enable-unsafe-swiftshader', '--use-angle=swiftshader'] });
  });
  after(async () => {
    await it.browser?.close();
    it.server?.closeAllConnections();
    it.server?.close();
  });
  return it;
}

/** A proxy at the end of the road: it notes who was to be reached and refuses. */
export async function openWitness() {
  const reached = [];
  const server = createSocket(socket => {
    socket.on('error', () => {});
    socket.once('data', data => {
      reached.push(data.toString('latin1').split('\r\n')[0]);
      socket.end('HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n');
    });
  });
  await new Promise((done, failed) => server.once('error', failed).listen(0, '127.0.0.1', done));
  return { reached, address: `http://127.0.0.1:${server.address().port}`, close: () => server.close() };
}

/** For a check that goes on after something was wrong: expect() writes a line for each question, end() the result and the exit status. */
export function report() {
  const start = Date.now();
  let failures = 0;
  return {
    expect(what, right, detail = '') {
      if (!right) failures++;
      console.log(`${right ? 'ok   ' : 'WRONG'} ${what}${detail === '' ? '' : `: ${detail}`} (${Math.round((Date.now() - start) / 1000)} s)`);
    },
    end() {
      console.log(failures ? `\n${failures} WRONG` : '\nOK');
      process.exitCode = failures ? 1 : 0;
    },
  };
}
