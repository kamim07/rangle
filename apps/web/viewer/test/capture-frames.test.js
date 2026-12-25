import assert from 'node:assert/strict';
import test from 'node:test';
import { analysedSize, density, FrameQueue, MAX_WAITING, Pace } from '../src/capture-frames.js';

let seed = 3;
const random = () => { seed = Math.imul(seed, 1103515245) + 12345 >>> 0; return seed / 2 ** 32; };
/** Times in milliseconds of a camera that does not tick quite evenly. */
const camera = (rate, seconds, jitter = 3) => Array.from({ length: Math.round(rate * seconds) }, (_, i) => 5000 + i * 1000 / rate + (random() - 0.5) * jitter);
const classes = times => { const pace = new Pace(); return times.map(time => ({ time, level: pace.classOf(time) })); };
const rate = rows => (rows.length - 1) / (rows.at(-1).time - rows[0].time) * 1000;
const widest = rows => Math.max(...rows.slice(1).map((row, i) => row.time - rows[i].time));

test('every class keeps the frames evenly spread at any camera speed', () => {
  for (const [speed, fine, middle] of [[60, 30, 22.5], [50, 30, 22.5], [30, 30, 22.5], [25, 25, 20], [120, 30, 22.5]]) {
    const rows = classes(camera(speed, 20)).filter(row => row.level >= 0);
    const within = level => rows.filter(row => row.level <= level);
    assert.ok(Math.abs(rate(within(2)) - fine) < 1, `${speed}: ${rate(within(2))}`);
    assert.ok(Math.abs(rate(within(1)) - middle) < 1.6, `${speed}: ${rate(within(1))}`);
    assert.ok(Math.abs(rate(within(0)) - 15) < 1, `${speed}: ${rate(within(0))}`);
    assert.ok(widest(within(0)) < 95, `${speed}: a hole of ${widest(within(0))} ms`);
    assert.ok(widest(within(2)) < 46, `${speed}: a hole of ${widest(within(2))} ms`);
  }
});

test('a camera that is slow in dim light loses nothing it needs', () => {
  const rows = classes(camera(15, 10));
  assert.ok(rows.filter(row => row.level === 0).length >= rows.length - 2);
});

test('the same frame twice is taken once', () => {
  const pace = new Pace();
  assert.deepEqual([0, 0, 33, 33, 67, 67].map(time => pace.classOf(time)), [0, -1, 1, -1, 0, -1]);
});

const picture = log => ({ open: true, close() { assert.ok(this.open, 'closed twice'); this.open = false; log.closed++; } });

test('memory stays bounded, detail goes first and as a whole', async () => {
  const log = { closed: 0 }, queue = new FrameQueue(50), rows = classes(camera(30, 5)), images = [];
  let most = 0;
  for (const { time, level } of rows) {
    const image = picture(log);
    images.push(image);
    queue.push({ time, level, image });
    most = Math.max(most, queue.length);
  }
  assert.ok(most <= 50);
  assert.equal(queue.finest, 0);
  assert.equal(images.filter(image => image.open).length, queue.length, 'whatever left the queue is closed');
  const left = queue.waiting.map(frame => frame.level);
  assert.ok(left.every(level => level === 0));
  assert.ok(queue.lost > 0, 'and it says that needed frames were lost');
  queue.clear();
  assert.equal(log.closed, images.length);
  queue.push({ time: 0, level: 0, image: picture(log) });
  assert.equal(log.closed, images.length + 1, 'nothing enters a finished queue');
});

test('gives up one class and keeps the rest while that is enough', () => {
  const log = { closed: 0 }, queue = new FrameQueue(100);
  for (const { time, level } of classes(camera(30, 4))) queue.push({ time, level, image: picture(log) });
  assert.equal(queue.finest, 1);
  assert.equal(queue.lost, 0);
  const rows = queue.waiting.toSorted((a, b) => a.time - b.time);
  assert.ok(Math.abs(rate(rows) - 22.5) < 1 && widest(rows) < 75);
});

test('no camera that delivers enough is refused for being irregular', () => {
  // Steps of 16 to 146 ms, as on a phone that is busy with something else.
  let cameras = 0;
  while (cameras < 2000) {
    const steps = Array.from({ length: 1 + Math.floor(random() * 6) }, () => 16 + random() * (random() < 0.3 ? 130 : 55)), times = [0];
    while (times.at(-1) < 8000) times.push(times.at(-1) + steps[Math.floor(random() * steps.length)]);
    const rows = classes(times).filter(row => row.level >= 0), seconds = from => density(from.map(row => row.time / 1000)), whole = seconds(rows);
    if (!whole.enough || whole.rate < 15) continue;
    cameras++;
    const needed = seconds(rows.filter(row => row.level === 0)), words = `${needed.rate} of ${whole.rate} per second with steps of ${steps.map(Math.round)}`;
    assert.ok(needed.rate >= 13.2, words);
    if (Math.max(...steps) < 80) assert.ok(needed.enough, words);
  }
});

test('hands out needed frames first and wakes who waits', async () => {
  const log = { closed: 0 }, queue = new FrameQueue();
  const first = queue.take(), second = queue.take();
  for (const [time, level] of [[1, 2], [2, 0], [3, 1], [4, 0]]) queue.push({ time, level, image: picture(log) });
  const got = [await first, await second, await queue.take(), await queue.take()];
  assert.deepEqual(got.map(frame => frame.time).sort(), [1, 2, 3, 4]);
  const order = new FrameQueue();
  for (const [time, level] of [[1, 2], [4, 0], [3, 1], [2, 0]]) order.push({ time, level, image: picture(log) });
  assert.deepEqual([(await order.take()).time, (await order.take()).time, (await order.take()).time, (await order.take()).time], [2, 4, 3, 1]);
  const last = order.take();
  order.finish();
  assert.equal(await last, null);
  assert.equal(await order.take(), null);
});

test('the longest recording fits in memory at the least useful rate', () => {
  assert.ok(MAX_WAITING >= 15 * 10.6, 'also where nothing can be analysed meanwhile');
  assert.ok(MAX_WAITING * 640 * 360 * 4 < 160e6);
});

test('pictures are made small, never large', () => {
  assert.deepEqual(analysedSize(1280, 720), [640, 360]);
  assert.deepEqual(analysedSize(1080, 1920), [360, 640]);
  assert.deepEqual(analysedSize(480, 320), [480, 320]);
});

test('an average rate does not hide a hole', () => {
  const steady = Array.from({ length: 121 }, (_, i) => i / 15);
  assert.ok(density(steady).enough);
  assert.ok(Math.abs(density(steady).rate - 15) < 1e-6);
  assert.ok(!density(steady.map(t => t * 1.25)).enough, '12 per second');
  assert.ok(!density(Array.from({ length: 200 }, (_, i) => i / 30 + (i > 90 ? 2 : 0))).enough, 'two seconds are missing');
  assert.ok(!density([]).enough && !density([1]).enough);
});
