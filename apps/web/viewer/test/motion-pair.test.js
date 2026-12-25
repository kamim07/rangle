import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { arrowOf, PAIR_WORDS } from '../src/motion-pair.js';
import { PLAYER_WORDS } from '../src/motion-words.js';
import { leave, parts, settled, visit } from './browser-fixture.js';

const ELBOW = 5;
const PAIR = `import { PairPlayer } from '/motion-pair.js'; import { parseCompact } from '/motion-codec.js'; import { pairOf } from '/pair-fixture.js';
  const get = async name => parseCompact(new Uint8Array(await (await fetch(name)).arrayBuffer()));
  const teacher = await get('/throw-standard.rgm'), { learner, matched, stretch } = pairOf(teacher), told = [];
  const player = new PairPlayer(document.getElementById('p'));
  for (const type of ['time', 'finding', 'joint']) player.addEventListener(type, ({ detail }) => told.push({ type, ...detail }));
  const finding = { joint: 5, from: stretch[0], to: stretch[1] };
  Object.assign(window, { player, teacher, learner, matched, told, finding, get, canShow: player.show(teacher, learner, matched) });`;
const open = (look, size = 'height:100vh;max-height:none') => visit(`<div id="p" style="${size}"></div>`, PAIR, look);
/** Where the ring and the two ends of the arrow are, in pixels of the picture. */
const pointing = page => page.evaluate(() => {
  const { root, canvas } = player, box = canvas.getBoundingClientRect(), d = root.querySelector('.arrow path').getAttribute('d'), corners = [...d.matchAll(/([-\d.]+) ([-\d.]+)/g)].map(m => [Number(m[1]), Number(m[2])]);
  const ring = root.querySelector('.spot:not(.there)'), at = e => { const r = e.getBoundingClientRect(); return [r.x - box.x + r.width / 2, r.y - box.y + r.height / 2]; };
  const places = player.places(player.moment());
  return { arrow: corners.length ? { from: corners[0].map((v, k) => (v + corners[6][k]) / 2), to: corners[3] } : null, ring: ring.hidden ? null : at(ring), learner: places.learner, teacher: places.teacher, hollow: root.querySelector('.arrow path').matches('.guess') };
});
const near = (a, b, most = 1.5) => assert.ok(Math.hypot(a[0] - b[0], a[1] - b[1]) <= most, `${a} is not at ${b}`);

test('the player for pairs has every word of the other one, and nothing in it calls a difference a mistake', async () => {
  assert.deepEqual(Object.keys(PLAYER_WORDS).filter(key => !(key in PAIR_WORDS)), []);
  for (const text of Object.values(PAIR_WORDS)) assert.doesNotMatch(text, /間違|誤|失敗|悪い|ミス|正し|スコア|点数/);
  const code = (await readFile(new URL('../src/motion-pair.js', import.meta.url), 'utf8')).replace(/PAIR_WORDS = [^]*?\}\);|\/\*\*[^]*?\*\/|^\s*\/\/.*$/gm, '');
  assert.doesNotMatch(code, /[\u3040-\u30ff\u4e00-\u9fff]/);
});

test('one figure does not load what two need', async () => {
  const seen = new Set(), walk = async name => {
    if (seen.has(name)) return;
    seen.add(name);
    for (const [, next] of (await readFile(new URL(`../src/${name}`, import.meta.url), 'utf8')).matchAll(/^import .* from '\.\/([\w-]+\.js)'/gm)) await walk(next);
  };
  for (const name of ['motion-view.js', 'motion-embed.js', 'capture-page.js']) await walk(name);
  assert.ok(seen.has('motion-player.js'));
  assert.deepEqual([...seen].filter(name => /pair|match|ghost/.test(name)), []);
});

test('an arrow ends exactly at its goal, and none is drawn where it could not be told', () => {
  assert.equal(arrowOf([10, 10], [13, 14]), '');
  for (const to of [[10, 22], [60, 10], [-90, -300]]) assert.equal(arrowOf([10, 10], to).split('L')[3], to.map(v => v.toFixed(1)).join(' '));
});

test('the teacher can be seen where the two differ and hardly where they do not', parts.options, async () => {
  const page = await open();
  assert.equal(await page.evaluate(() => canShow), true);
  const counts = await page.evaluate(async () => {
    const look = () => { const { canvas } = player, { width, height } = canvas, to = Object.assign(document.createElement('canvas'), { width, height }).getContext('2d', { willReadFrequently: true }); player.paint(true); to.drawImage(canvas, 0, 0); return to.getImageData(0, 0, width, height).data; };
    // Nothing else in the picture is this violet.
    const violet = data => { let n = 0; for (let i = 0; i < data.length; i += 4) if (data[i + 2] - data[i + 1] > 45 && data[i] - data[i + 1] > 12) n++; return n; };
    const same = teacher.frames, out = {};
    player.pause();
    player.seek(49); player.view('front', true);
    out.different = violet(look());
    player.seek(20); player.view('front', true);
    out.alike = violet(look());
    player.setMode('beside');
    out.beside = violet(look());
    return out;
  });
  assert.ok(counts.different > 300, `${counts.different} pixels at the difference`);
  assert.ok(counts.alike < counts.different / 20, `${counts.alike} pixels where there is none`);
  assert.ok(counts.beside > 3000, `${counts.beside} pixels of a figure of its own`);
  await leave(page);
});

test('a finding shows the way from the learner\'s joint to the teacher\'s, in both ways to look', parts.options, async () => {
  for (const look of [{ width: 390, height: 600 }, { width: 667, height: 290 }]) {
    const page = await open(look);
    for (const mode of ['laid', 'beside']) {
      await page.evaluate(mode => { player.setMode(mode); player.setFinding(finding); }, mode);
      await settled(page);
      const { arrow, ring, learner, teacher } = await pointing(page), length = Math.hypot(arrow.to[0] - arrow.from[0], arrow.to[1] - arrow.from[1]);
      near(arrow.from, learner[ELBOW]);
      near(ring, learner[ELBOW]);
      assert.ok(length > 18, `${mode}, ${look.width} px wide: an arrow of ${length} px`);
      assert.ok(arrow.to[1] < arrow.from[1] - 15, 'the teacher\'s elbow is higher');
      if (mode === 'laid') near(arrow.to, teacher[ELBOW]);
      else {
        assert.ok(teacher[ELBOW][0] < look.width / 2 && learner[ELBOW][0] > look.width / 2);
        near(await page.evaluate(() => { const r = player.root.querySelector('.there').getBoundingClientRect(), box = player.canvas.getBoundingClientRect(); return [r.x - box.x + r.width / 2, r.y - box.y + r.height / 2]; }), teacher[ELBOW]);
        // The same view of both: their hips are in the same place of either half.
        near([teacher[20][0] + look.width / 2, teacher[20][1]], learner[20], 6);
      }
    }
    // An arrow that was measured by somebody else: 20 cm straight up.
    await page.evaluate(() => { player.setMode('laid'); player.setFinding({ joint: 'left_wrist', from: 10, to: 20, vector: [0, 0, 0.2] }); });
    await settled(page);
    const { arrow, learner } = await pointing(page);
    near(arrow.from, learner[6]);
    assert.ok(Math.abs(arrow.to[0] - arrow.from[0]) < 4 && arrow.to[1] < arrow.from[1] - 25, `${arrow.from} to ${arrow.to}`);
    // Forward and to the left mean those of the learner's body: ahead is where the nose is.
    const [ahead, aside] = await page.evaluate(() => [[0.3, 0, 0], [0, 0.3, 0]].map((vector, i) => {
      player.setFinding({ joint: 'hips', from: 2, to: 4, vector });
      const shown = player.moment(), { way } = player.gap(shown), [a, b] = i ? [11, 10] : [0, 1], line = [0, 1].map(k => shown.joints[b][k] - shown.joints[a][k]);
      return (way[0] * line[0] + way[1] * line[1]) / Math.hypot(...line) / 0.3;
    }));
    assert.ok(ahead > 0.8 && aside > 0.99, `${ahead}, ${aside}`);
    await leave(page);
  }
});

test('an arrow is hollow where a joint was guessed and gone where nobody saw it', parts.options, async () => {
  const page = await open();
  const look = async state => {
    await page.evaluate(state => { learner.state.fill(state, 0); learner.state.fill(2, 0); for (let f = 0; f < learner.frames; f++) learner.state[f * 20 + 5] = state; player.show(teacher, learner, matched); player.setFinding(finding); }, state);
    await settled(page);
    return pointing(page);
  };
  const measured = await look(2), guessed = await look(1), missing = await look(0);
  assert.deepEqual([measured.hollow, guessed.hollow, !!guessed.arrow], [false, true, true]);
  assert.deepEqual([missing.arrow, missing.ring], [null, null]);
  await leave(page);
});

test('with reduced motion a finding stands still at its clearest moment', parts.options, async () => {
  const page = await open();
  await page.evaluate(() => player.setFinding(finding));
  await settled(page);
  const { playing, frame, selected, speed, shown } = await page.evaluate(() => ({ playing: player.playing, frame: player.frame, selected: player.selected, speed: player.speed, shown: player.speeds.value }));
  assert.deepEqual([playing, selected, speed, shown], [false, ELBOW, 0.25, '0.25']);
  assert.ok(frame >= 44 && frame <= 54, `step ${frame}`);
  await leave(page);
});

test('a finding repeats slowly until somebody goes elsewhere, and then everything is as before', parts.options, async () => {
  const page = await open({ reducedMotion: 'no-preference' });
  const seen = await page.evaluate(async () => {
    player.setSpeed(0.5);
    player.setMarks([finding, { joint: 'hips', from: 5, to: 9 }]);
    player.setFinding(finding);
    // Its own clock, so that a slow computer takes no part in this.
    player.changed = () => {};
    const times = [];
    for (let now = 0; now < 16000; now += 100) { player.advance(now); times.push(player.time); }
    delete player.changed;
    return { times, from: player.motion.timeOf(finding.from), to: player.motion.timeOf(finding.to), start: player.motion.timeOf(player.motion.clearest(5, finding.from, finding.to)), playing: player.playing, zoomed: player.focus.zoomed };
  });
  const { times, from, to, start } = seen, steps = times.slice(1).map((t, i) => t - times[i]);
  assert.equal(seen.playing, true);
  assert.ok(times.slice(0, 9).every(t => t === start), 'it begins with a rest at the clearest moment');
  assert.ok(Math.min(...times) >= from - 0.13 && Math.max(...times) <= to + 0.13, `${Math.min(...times)} to ${Math.max(...times)}`);
  assert.ok(Math.min(...times) < from && Math.max(...times) > to, 'with a little before and after it');
  assert.ok(steps.every(step => step <= 0.025 + 1e-9), 'at a quarter of the speed');
  assert.ok(steps.filter(step => step < -0.2).length >= 3, 'again and again');
  assert.ok(steps.filter(step => step === 0).length >= 24, 'and it rests every time');
  // Within the stretch it stays a finding.
  const states = await page.evaluate(() => { const state = () => ({ finding: !!player.finding, selected: player.selected, speed: player.speed, pressed: [...player.marks.children].map(b => b.getAttribute('aria-pressed')).join() }), out = [state()]; told.length = 0; player.step(1); player.seek(50); out.push(state()); player.seek(80); out.push(state()); return [...out, told.filter(t => t.type === 'finding')]; });
  assert.deepEqual(states, [{ finding: true, selected: ELBOW, speed: 0.25, pressed: 'true,false' }, { finding: true, selected: ELBOW, speed: 0.25, pressed: 'true,false' },
    { finding: false, selected: -1, speed: 0.5, pressed: 'false,false' }, [{ type: 'finding', index: -1, finding: null }]]);
  await page.waitForFunction(() => !player.camera.glide && player.camera.zoomed === 1);
  // What the page does itself is no news to it.
  assert.deepEqual(await page.evaluate(() => { told.length = 0; player.setFinding(finding); player.setFinding(null); player.setFinding(null); return told.filter(t => t.type === 'finding'); }), []);
  await leave(page);
});

test('a stretch on the time line can be chosen by finger and by keyboard, and says what it is', parts.options, async () => {
  const page = await open({ width: 320, height: 480 });
  await page.evaluate(() => player.setMarks([finding, { joint: 'hips', from: 5, to: 9 }, { from: 48, to: 70 }]));
  const boxes = await page.evaluate(() => { const line = player.slider.getBoundingClientRect(); return [...player.marks.children].map(b => { const { x, y, width, height } = b.getBoundingClientRect(); return { x, y, width, height, name: b.getAttribute('aria-label'), at: (x - line.x - 8) / (line.width - 16) }; }); });
  assert.deepEqual(boxes.map(b => b.name), ['右ひじの違い、1.67秒から2.03秒まで', '腰の違い、0.17秒から0.30秒まで', '全身の違い、1.83秒から2.57秒まで']);
  assert.ok(boxes.every(b => b.width >= 24 && b.x >= 0 && b.x + b.width <= 320), JSON.stringify(boxes));
  assert.ok(Math.abs(boxes[0].at - 44 / 94) < 0.01);
  assert.ok(boxes[0].y !== boxes[2].y, 'two at the same time do not cover each other');
  await page.touchscreen.tap(boxes[0].x + boxes[0].width / 2, boxes[0].y + boxes[0].height / 2);
  assert.deepEqual(await page.evaluate(() => told.findLast(t => t.type === 'finding')), { type: 'finding', index: 0, finding: { joint: 5, from: 44, to: 54 } });
  await page.evaluate(() => player.marks.children[1].focus());
  await page.keyboard.press('Enter');
  assert.deepEqual(await page.evaluate(() => [told.findLast(t => t.type === 'finding').index, player.selected]), [1, 20]);
  await page.keyboard.press('Enter');
  assert.deepEqual(await page.evaluate(() => [told.findLast(t => t.type === 'finding').index, player.finding, player.selected]), [-1, null, -1]);
  await leave(page);
});

test('"time" tells the frames of both, and the clock the time of the learner', parts.options, async () => {
  const page = await open();
  const rows = await page.evaluate(async () => { const out = []; for (const step of [0, 33, 60, 94]) { player.seek(step); await new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))); out.push([told.findLast(t => t.type === 'time'), player.root.querySelector('.clock').textContent, matched[step], learner.duration]); } return out; });
  rows.forEach(([detail, clock, pair, whole], i) => {
    assert.deepEqual([detail.step, detail.teacher, detail.learner], [[0, 33, 60, 94][i], ...pair]);
    assert.ok(Math.abs(detail.seconds - pair[1] / 30) < 0.034);
    assert.equal(clock, `${detail.seconds.toFixed(2)} / ${whole.toFixed(2)}秒`);
  });
  await leave(page);
});

test('a tap chooses a joint of the figure that was tapped, and says nothing about a difference', parts.options, async () => {
  const page = await open();
  await page.evaluate(() => { player.setMode('beside'); player.pause(); player.seek(30); player.view('front', true); });
  await settled(page);
  for (const who of ['teacher', 'learner']) {
    const spot = (await pointing(page))[who][13], box = await page.evaluate(() => { const { x, y } = player.canvas.getBoundingClientRect(); return [x, y]; });
    await page.touchscreen.tap(box[0] + spot[0], box[1] + spot[1]);
    await settled(page);
    assert.equal(await page.evaluate(() => told.findLast(t => t.type === 'joint').joint), 13, who);
    assert.equal((await pointing(page)).arrow, null);
    await page.evaluate(() => { told.length = 0; });
  }
  await leave(page);
});

test('everything fits on phones, in long words and in both directions, and has a name', parts.options, async () => {
  const long = { lang: 'de', front: 'Vorne', left: 'Links', right: 'Rechts', back: 'Hinten', top: 'Oben', teacher: 'Vorbild', learner: 'Übende', play: 'Abspielen', speed1: 'Normal', trails: 'Spuren', legendEstimated: 'geschätzt' };
  for (const html of ['lang="ja"', 'lang="ar" dir="rtl"']) for (const [width, height] of [[320, 480], [430, 700], [568, 280], [740, 320]]) {
    const page = await open({ width, height, html });
    for (const words of [{}, long]) for (const mode of ['laid', 'beside']) {
      await page.evaluate(([words, mode]) => { player.setWords(words); player.setMode(mode); player.setMarks([finding]); }, [words, mode]);
      await settled(page);
      const { boxes, sideways, free, nameless } = await page.evaluate(() => {
        const { root } = player, controls = [...root.querySelectorAll('button,select,input')].filter(e => e.getClientRects().length && getComputedStyle(e).visibility === 'visible');
        return { sideways: document.documentElement.scrollWidth - innerWidth, free: player.pane.clientHeight, nameless: controls.filter(e => !e.getAttribute('aria-label')).length,
          boxes: controls.map(e => { const { left, top, right, bottom } = e.getBoundingClientRect(); return [e.getAttribute('aria-label'), left, top, right, bottom]; }) };
      });
      const where = `${html} ${width}×${height} ${mode} ${words.lang ?? 'ja'}`;
      assert.deepEqual([sideways, nameless], [0, 0], where);
      assert.ok(free >= height * 0.55, `${where}: ${free} px for the figures`);
      for (const [i, [name, left, top, right, bottom]] of boxes.entries()) {
        assert.ok(left >= 0 && top >= 0 && right <= width && bottom <= height + 0.5, `${where}: ${name} is cut off`);
        assert.ok(right - left >= 24 && bottom - top >= 18, `${where}: ${name} is ${right - left}×${bottom - top}`);
        for (const [other, l, t, r, b] of boxes.slice(i + 1)) assert.ok(Math.min(right, r) - Math.max(left, l) < 1 || Math.min(bottom, b) - Math.max(top, t) < 1, `${where}: ${name} covers ${other}`);
      }
    }
    await leave(page);
  }
});

test('arrow, rings and stretches keep their colours where the system chooses all others', parts.options, async () => {
  const page = await open({ forcedColors: 'active' });
  await page.evaluate(() => { player.setMode('beside'); player.setMarks([finding]); player.setFinding(finding); });
  await settled(page);
  assert.deepEqual(await page.evaluate(() => [getComputedStyle(player.root.querySelector('.arrow path')).fill, ...['.spot:not(.there)', '.there'].map(s => getComputedStyle(player.root.querySelector(s)).borderTopColor), getComputedStyle(player.marks.firstChild, '::before').backgroundColor]),
    ['rgb(255, 224, 74)', 'rgb(255, 101, 0)', 'rgb(183, 156, 255)', 'rgb(255, 224, 74)']);
  await leave(page);
});

test('a lost graphics context comes back with both figures', parts.options, async () => {
  const page = await open();
  const differ = await page.evaluate(async () => {
    const look = () => { const to = Object.assign(document.createElement('canvas'), { width: 300, height: 300 }).getContext('2d'); player.paint(true); to.drawImage(player.canvas, 0, 0, 300, 300); return to.getImageData(0, 0, 300, 300).data; };
    const until = async test => { while (!test()) await new Promise(done => setTimeout(done, 20)); };
    player.setFinding(finding);
    const before = look(), lose = player.renderer.gl.getExtension('WEBGL_lose_context');
    lose.loseContext();
    await until(() => player.renderer.gone);
    const excuse = player.root.querySelector('.sorry').textContent, hidden = getComputedStyle(player.root.querySelector('.arrow')).visibility;
    lose.restoreContext();
    await until(() => !player.renderer.gone);
    const after = look();
    let n = 0;
    for (let i = 0; i < before.length; i++) if (Math.abs(before[i] - after[i]) > 8) n++;
    return { n, excuse, hidden };
  });
  assert.equal(differ.n, 0);
  assert.match(differ.excuse, /表示できなくなりました/);
  assert.equal(differ.hidden, 'hidden');
  await leave(page);
});

test('two figures outside the screen cost nothing', parts.options, async () => {
  const page = await visit('<div id="p" style="height:400px"></div><div style="height:3000px"></div>', PAIR, { reducedMotion: 'no-preference', prepare: () => { window.steps = 0; const next = window.requestAnimationFrame; window.requestAnimationFrame = run => { window.steps++; return next(run); }; } });
  await page.evaluate(() => player.setFinding(finding));
  await page.waitForFunction(() => window.steps > 6);
  await page.evaluate(() => scrollTo(0, 700));
  await page.waitForFunction(() => !player.visible);
  assert.equal(await page.evaluate(async () => { const pause = () => new Promise(done => setTimeout(done, 250)); await pause(); const { steps } = window; await pause(); return window.steps - steps; }), 0);
  await page.evaluate(() => scrollTo(0, 2500));
  await page.waitForFunction(() => !player.renderer.gl);
  await leave(page);
});

test('fifty pairs one after the other leave nothing behind', parts.options, async () => {
  const page = await open({}, 'height:300px'), session = await page.context().newCDPSession(page);
  const run = times => page.evaluate(times => { for (let i = 0; i < times; i++) { player.show(teacher, learner, matched); player.setMarks([finding, { from: 3, to: 9 }]); player.setFinding(finding); player.setMode(i % 2 ? 'beside' : 'laid'); player.paint(true); } player.clear(); }, times);
  const size = async () => { await settled(page); await session.send('HeapProfiler.collectGarbage'); return { heap: (await session.send('Runtime.getHeapUsage')).usedSize, ...await session.send('Memory.getDOMCounters') }; };
  await page.evaluate(() => { const { gl } = player.renderer; window.made = 0; for (const name of ['createBuffer', 'createTexture', 'createProgram', 'createVertexArray', 'createFramebuffer']) { const real = gl[name]; gl[name] = (...rest) => { window.made++; return real.apply(gl, rest); }; } });
  await run(5);
  const before = await size();
  await run(50);
  const after = await size();
  assert.equal(await page.evaluate(() => made), 0, 'nothing new on the graphics card');
  assert.ok(after.heap - before.heap < 300_000, `${after.heap - before.heap} bytes more`);
  assert.ok(after.nodes - before.nodes <= 20 && after.jsEventListeners - before.jsEventListeners <= 5, JSON.stringify([before, after]));
  await leave(page);
});

test('another language reaches every word of two figures, and only this server is asked', parts.options, async () => {
  const page = await open();
  const left = await page.evaluate(async () => {
    const { PAIR_WORDS } = await import('/motion-pair.js');
    player.setMarks([finding]);
    player.setFinding(finding);
    player.setWords(Object.fromEntries(Object.keys(PAIR_WORDS).map(key => [key, key === 'lang' ? 'fr' : `«${key}» {joint} {from} {to} {time}`])));
    player.paint(false);
    return [...player.root.querySelectorAll('*')].flatMap(e => [...[...e.childNodes].filter(n => n.nodeType === 3).map(n => n.data), e.title, e.getAttribute('aria-label'), e.getAttribute('aria-valuetext')]).filter(Boolean);
  });
  assert.deepEqual(left.filter(text => /[\u3040-\u30ff\u4e00-\u9fff]/.test(text)), []);
  for (const key of ['teacher', 'learner', 'modes', 'laid', 'beside', 'marks']) assert.ok(left.some(text => text.startsWith(`«${key}»`)), key);
  assert.ok(left.some(text => /«mark» «rightElbow».* 1,67 2,03/.test(text)));
  assert.ok(page.asked.length > 10 && page.asked.every(url => url.startsWith(parts.home) || url.startsWith('data:') || new URL(url).hostname === '127.0.0.1'), page.asked.join());
  await leave(page);
});

test('a page hears of the moment at which the figures stop', parts.options, async () => {
  const page = await open();
  await page.evaluate(() => { player.play(); });
  await page.waitForFunction(() => told.filter(({ type }) => type === 'time').length > 2);
  const [last, step] = await page.evaluate(async () => {
    told.length = 0;
    const heard = new Promise(done => player.addEventListener('time', event => { if (!player.playing) done(event.detail.step); }));
    player.pause();
    return [await heard, player.frame];
  });
  assert.equal(last, step);
  await leave(page);
});
