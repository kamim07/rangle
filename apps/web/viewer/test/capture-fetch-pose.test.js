import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { mkdtemp, readdir, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { pathToFileURL } from 'node:url';
import { fetchPose, MODELS } from '../fetch-pose.mjs';

const right = new TextEncoder().encode('the pinned model');
const model = { url: 'https://models.example/1/pose.task', bytes: right.length, sha256: createHash('sha256').update(right).digest('hex') };

async function place(t) {
  const name = await mkdtemp(join(tmpdir(), 'pose-'));
  t.after(() => rm(name, { recursive: true, force: true }));
  return { folder: pathToFileURL(`${name}/pose/`), files: () => readdir(join(name, 'pose')).catch(() => []), file: join(name, 'pose', 'pose.task') };
}
const answer = (body, status = 200) => { const asked = []; return { asked, get: async url => { asked.push(url); return new Response(body, { status }); } }; };

test('the addresses have a version and the bytes are pinned', () => {
  // The names are those that capture-pose.js asks for.
  assert.deepEqual(MODELS.map(model => model.url.split('/').at(-1)), ['pose_landmarker_heavy.task', 'pose_landmarker_full.task']);
  for (const model of MODELS) {
    assert.match(model.url, /^https:\/\/storage\.googleapis\.com\/.*\/float16\/\d+\/\w+\.task$/);
    assert.match(model.sha256, /^[0-9a-f]{64}$/);
  }
});

test('fetches once and then finds the file', async t => {
  const { folder, file, files } = await place(t), { get, asked } = answer(right);
  assert.equal(await fetchPose(model, { folder, get }), 'fetched');
  assert.equal(await fetchPose(model, { folder, get }), 'present');
  assert.deepEqual(asked, [model.url]);
  assert.deepEqual(new Uint8Array(await readFile(file)), right);
  assert.deepEqual(await files(), ['pose.task'], 'no partial file stays');
});

test('refuses anything else and leaves nothing behind', async t => {
  const { folder, file, files } = await place(t), other = right.slice();
  other[3] ^= 1;
  await assert.rejects(fetchPose(model, { folder, get: answer(other).get }), /did not deliver the pinned file/);
  await assert.rejects(fetchPose(model, { folder, get: answer(right.slice(1)).get }), /did not deliver the pinned file/);
  await assert.rejects(fetchPose(model, { folder, get: answer('gone', 404).get }), /answered 404/);
  assert.deepEqual(await files(), []);
  await fetchPose(model, { folder, get: answer(right).get });
  await writeFile(file, 'damaged');
  await assert.rejects(fetchPose(model, { folder, get: answer(other).get }));
  assert.deepEqual(await files(), [], 'a damaged file is not served any longer');
  assert.equal(await fetchPose(model, { folder, get: answer(right).get }), 'fetched');
});
