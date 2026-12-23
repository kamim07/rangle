import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { createServer } from 'node:net';
import { createRequire } from 'node:module';
import { join } from 'node:path';

/** What the tests and the check-*.mjs need to work with a real browser. */

/** Playwright, from here or from where npm installs for all projects, or undefined. */
export function playwright() {
  for (const place of [() => import.meta.url, () => join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(), 'x.js')]) {
    try { return createRequire(place())('playwright'); } catch { /* the next place */ }
  }
}
/** Chromium, or undefined. Tests that need it are skipped then. */
export function findChromium() {
  const chromium = playwright()?.chromium;
  return chromium && existsSync(chromium.executablePath()) ? chromium : undefined;
}

/** A proxy at the end of the road: it notes who was to be reached and refuses. */
export async function openWitness() {
  const reached = [];
  const server = createServer(socket => {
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
