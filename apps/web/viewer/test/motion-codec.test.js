import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { crc32, encodeMotion, encodeTrack, JOINTS, MISSING, MotionError, parseCompact, parseMotion } from '../src/motion-codec.js';

const folder = new URL('../../../../testdata/motion/', import.meta.url);
const read = async name => new Uint8Array(await readFile(new URL(name, folder)));
const cases = JSON.parse(await readFile(new URL('cases.json', folder), 'utf8'));

test('decodes every shared file to the same millimetres as Go', async () => {
  assert.ok(cases.length >= 5);
  for (const row of cases) {
    const compact = await read(row.file);
    assert.equal(compact.length, row.bytes);
    const motion = parseCompact(compact);
    assert.equal(motion.frames, row.frames);
    assert.equal(motion.standard, row.standard);
    const raw = encodeMotion(motion);
    assert.equal(createHash('sha256').update(raw).digest('hex'), row.raw_sha256, row.file);
    const again = parseMotion(raw);
    assert.deepEqual(again.state, motion.state);
    assert.deepEqual(encodeMotion(again), raw);
  }
});

test('keeps every rule that a single file depends on', async () => {
  const list = async name => JSON.parse(await readFile(new URL(`edge/${name}`, folder), 'utf8'));
  for (const row of await list('cases.json')) {
    const raw = encodeMotion(parseCompact(await read(`edge/${row.file}`)));
    assert.equal(createHash('sha256').update(raw).digest('hex'), row.raw_sha256, `${row.file}: ${row.tests}`);
  }
  for (const row of await list('reject.json')) {
    const bytes = await read(`edge/${row.file}`);
    assert.throws(() => parseCompact(bytes), MotionError, `${row.file}: ${row.breaks}`);
  }
});

test('refuses damaged, shortened and resealed files without hanging', async () => {
  const compact = await read(cases[0].file);
  for (let i = 0; i < compact.length; i += 7) {
    const bad = compact.slice();
    bad[i] ^= 0x20;
    assert.throws(() => parseCompact(bad), MotionError);
  }
  for (const n of [0, 1, 13, 14, 100, compact.length - 1]) assert.throws(() => parseCompact(compact.subarray(0, n)), MotionError);
  // A valid checksum does not make hostile bytes drawable.
  let seed = 7, refused = 0;
  const random = n => { seed = Math.imul(seed, 1103515245) + 12345 >>> 0; return (seed >>> 8) % n; };
  for (let round = 0; round < 60; round++) {
    const bad = compact.slice();
    for (let k = 0; k < 4; k++) bad[1 + random(bad.length - 5)] = random(256);
    new DataView(bad.buffer).setUint32(bad.length - 4, crc32(bad.subarray(0, -4)), true);
    try {
      const motion = parseCompact(bad);
      assert.ok(motion.position.every(Number.isFinite));
    } catch (error) {
      assert.ok(error instanceof MotionError, error.stack);
      refused++;
    }
  }
  assert.ok(refused > 0);
  const longer = new Uint8Array(compact.length + 14);
  longer.set(compact.subarray(0, -4));
  new DataView(longer.buffer).setUint32(longer.length - 4, crc32(longer.subarray(0, -4)), true);
  assert.throws(() => parseCompact(longer), /left over/);
  const wordy = new Uint8Array([...compact.subarray(0, 4), compact[4] | 0x80, 0, ...compact.subarray(5)]);
  new DataView(wordy.buffer).setUint32(wordy.length - 4, crc32(wordy.subarray(0, -4)), true);
  assert.throws(() => parseCompact(wordy), /out of range/);
});

test('an uncompressed file has no room for anything else', async () => {
  const raw = encodeMotion(parseCompact(await read(cases[0].file)));
  assert.equal(raw.length, 20 + cases[0].frames * (JOINTS * 6 + 3));
  const longer = new Uint8Array(raw.length + 1);
  longer.set(raw);
  assert.throws(() => parseMotion(longer), MotionError);
  const flag = raw.slice();
  flag[11] |= 4;
  assert.throws(() => parseMotion(flag), MotionError);
  const spare = raw.slice();
  spare[spare.length - 1] |= 0x80;
  assert.throws(() => parseMotion(spare), MotionError);
  const stretched = raw.slice();
  new DataView(stretched.buffer).setInt16(20 + 6 * 6, 3000, true);
  assert.throws(() => parseMotion(stretched), MotionError);
});

test('packs a track into the same bytes as Go', async () => {
  const source = JSON.parse(await readFile(new URL('track.json', folder), 'utf8'));
  const bytes = encodeTrack({
    width: source.Width, height: source.Height, up: source.Up, clockSigma: source.ClockSigma,
    frames: source.Frames.map(f => ({ time: f.Time, points: f.Points.map(p => p.Confidence ? [p.X, p.Y, p.Confidence] : null) })),
  });
  assert.equal(bytes.length, 40 + 104 * source.Frames.length);
  assert.deepEqual(bytes, await read('track.rgk'));
});

test('a track drops joints outside the image and keeps its size', () => {
  const frame = i => ({ time: i / 30, points: Array.from({ length: JOINTS }, (_, j) => j === 0 ? [-5, 10, 1] : j === 1 ? null : [100, 50, 0.9]) });
  const bytes = encodeTrack({ width: 640, height: 480, clockSigma: 0.01, frames: Array.from({ length: 15 }, (_, i) => frame(i)) });
  assert.equal(bytes.length, 40 + 15 * 104);
  assert.deepEqual([...bytes.subarray(44, 54)], Array(10).fill(MISSING));
  assert.equal(bytes[15], 0);
});
