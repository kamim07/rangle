import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { bytesOf, cleanText, LinkWatch, readLink, usableUntil } from '../src/motion-link.js';

const token = 'aB3_-'.repeat(8) + 'xyz', minute = 60_000, day = 86_400_000;

test('reads what a link asks for and tells a damaged link from none', async () => {
  assert.deepEqual(readLink(''), { sample: true });
  assert.deepEqual(readLink('#'), { sample: true });
  assert.deepEqual(readLink(`#v=${token}`), { token, whole: true });
  assert.deepEqual(readLink('#m=tgEe'), { carried: 'tgEe' });
  // What message apps add to a link or change in it.
  for (const text of [`#v=${token}。`, `#v=${token}）`, `#v=${token}%0A`, `#v%3D${token}`, `#v=${token}&utm_source=x`]) assert.deepEqual(readLink(text), { token, whole: true }, text);
  // Cut short: only the server knows, but the page can say why it was refused.
  assert.deepEqual(readLink(`#v=${token.slice(0, 20)}`), { token: token.slice(0, 20), whole: false });
  for (const text of ['#v=', '#v', '#m=', `#V=${token}`, `#token=${token}`, '#v=ab。', '#v=%E3', '#v=<img src=x>', '#notes']) assert.equal(readLink(text), null, text);
  const file = new Uint8Array(await readFile(new URL('../../../../testdata/motion/throw-gaps.rgm', import.meta.url)));
  assert.deepEqual(bytesOf(readLink(`#m=${Buffer.from(file).toString('base64url')}`).carried), file);
});

test('names the last day on which the link works all day, or the minute when it ends soon', () => {
  const now = new Date(2026, 11, 22, 10, 0).getTime(), at = (...parts) => usableUntil(new Date(...parts).toISOString(), now);
  assert.equal(at(2027, 0, 5, 14, 43), '2027年1月4日');
  assert.equal(at(2027, 0, 5, 0, 0), '2027年1月4日', 'an end at midnight belongs to the day before');
  assert.equal(at(2026, 11, 24, 10, 1), '2026年12月23日');
  assert.equal(at(2026, 11, 24, 9, 59), '12月24日9時59分');
  assert.equal(at(2026, 11, 22, 18, 0), '12月22日18時');
  // Whatever is named, the link still works then.
  for (let hours = 49; hours < 800; hours += 7) {
    const end = now + hours * 3_600_000, [, year, month, date] = usableUntil(end, now).match(/(\d+)年(\d+)月(\d+)日/);
    const over = new Date(year, month - 1, Number(date) + 1).getTime();
    assert.ok(over <= end && end - over < day + 3_600_000, `${new Date(end)} is called ${year}-${month}-${date}`);
  }
});

test('makes pasted text acceptable to the server without losing line breaks', () => {
  assert.equal(cleanText(' 右ひじ\t高く\r\n次へ\u0000\u0085 '), '右ひじ 高く \n次へ');
  assert.equal(cleanText('\t\n'), '');
  assert.ok(!/[\u0000-\u0009\u000b-\u001f\u007f-\u009f]/.test(cleanText(String.fromCharCode(...Array(200).keys()))));
});

/** A watch with a clock that only moves when the test says so. */
function watched({ ends = 30 * day, answer = async () => {} } = {}) {
  const world = { now: 1e12, visible: true, asked: 0, timer: null };
  world.end = world.now + ends;
  const pause = () => new Promise(resolve => setImmediate(resolve));
  world.watch = new LinkWatch({
    check: async () => { world.asked++; await answer(world); }, end: () => world.end, looking: () => world.visible, now: () => world.now,
    start: (run, wait) => world.timer = { run, at: world.now + wait, wait }, stop: () => { world.timer = null; },
  });
  world.pass = async milliseconds => {
    const until = world.now + milliseconds;
    while (world.timer && world.timer.at <= until) { const { run, at } = world.timer; world.now = at; world.timer = null; run(); await pause(); }
    world.now = until;
  };
  world.pause = pause;
  return world;
}

test('asks every minute while somebody looks and not at all while nobody does', async () => {
  const world = watched();
  assert.equal(world.asked, 0, 'the page has only just asked');
  await world.pass(59_000);
  assert.equal(world.asked, 0);
  await world.pass(4 * minute);
  assert.equal(world.asked, 4);
  world.visible = false;
  world.watch.plan();
  await world.pass(600 * minute);
  assert.equal(world.asked, 4);
  world.visible = true;
  await world.watch.look();
  assert.equal(world.asked, 5, 'at once when somebody comes back');
  await world.pass(minute);
  assert.equal(world.asked, 6);
});

test('asks when the link is known to end, looked at or not', async () => {
  for (const visible of [true, false]) {
    const world = watched({ ends: 90_000 });
    world.visible = visible;
    world.watch.plan();
    await world.pass(89_000);
    const before = world.asked;
    await world.pass(3000);
    assert.equal(world.asked, before + 1);
  }
  // A question that was already open when the link ended does not count for the end.
  let release;
  const world = watched({ ends: 61_000, answer: () => new Promise(resolve => { release = resolve; }) });
  await world.pass(minute);
  world.visible = false;
  world.now += 5000;
  release();
  await world.pause();
  await world.pass(1000);
  assert.equal(world.asked, 2);
});

test('goes on after a failed question and stops for good when it is closed', async () => {
  const world = watched({ answer: async () => { throw new Error('offline'); } });
  await world.pass(3 * minute);
  assert.equal(world.asked, 3);
  world.watch.close();
  await world.pass(60 * minute);
  await world.watch.look();
  assert.equal(world.asked, 3);
});

test('never lets two questions run at once, and never waits longer than a timer can', async () => {
  let open = 0, most = 0;
  const world = watched({ ends: 180 * day, answer: async () => { most = Math.max(most, ++open); await new Promise(resolve => setImmediate(resolve)); open--; } });
  await Promise.all([world.watch.look(), world.watch.look(), world.watch.look()]);
  await world.pause();
  assert.equal(most, 1);
  world.visible = false;
  world.watch.plan();
  assert.ok(world.timer.wait <= 2 ** 31 - 1);
});
