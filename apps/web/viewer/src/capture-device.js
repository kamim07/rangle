import { Camera, CameraError } from './capture-camera.js';
import { DeviceLine, ServerError } from './capture-api.js';
import { SessionClock } from './capture-clock.js';
import { DetectorPool } from './capture-detector.js';
import { angleBetween, GravitySensor } from './capture-gravity.js';
import { choosePerson, countSeen, framing, LINES, seen, useful } from './capture-joints.js';
import { MARGIN, readTrack, Take, TakeError } from './capture-take.js';
import { $, count, facts, make, readCode, say } from './capture-dom.js';
import { COLOURS, JOINT_LABELS } from './motion-player.js';

const COMPARISONS = 12, RECHECK = 20000; // clock comparisons at the start, then milliseconds between checks
const POLL = 1000, PREVIEW = 120; // milliseconds
// Degrees by which a phone that stands still may appear to tilt, and to turn. At
// 2 degrees the figure is 10 cm beside its place.
const TILTED = 3, TURNED = 2;
const RETRIES = [0, 1000, 3000, 7000]; // milliseconds before each attempt to send
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));

/** The page as one camera: join, show what is seen, record, calculate, send. */
export class DeviceRole {
  constructor(code) {
    this.camera = new Camera($('video'));
    this.camera.onEnd = () => this.fail('カメラが止まりました。もう一度つないでください。');
    $('device').hidden = false;
    $('join-input').value = code ?? '';
    say($('status'), code ? '「カメラを使ってつなぐ」を押してください。' : 'コードを入力してください。');
    $('join-form').addEventListener('submit', event => { event.preventDefault(); void this.join(); });
    $('leave').addEventListener('click', () => { void this.leave('カメラを止めました。'); });
    $('resend').addEventListener('click', () => { void this.send(); });
    $('show-sent').addEventListener('click', () => this.showSent());
    $('sent-close').addEventListener('click', () => $('sent').close());
    $('sent-frame').addEventListener('input', () => this.showFrame());
    // Free the place at once; a reload would otherwise use up a second one.
    addEventListener('pagehide', () => { void this.line?.leave(); });
    addEventListener('pageshow', event => { if (event.persisted) location.reload(); });
    document.addEventListener('visibilitychange', () => {
      if (document.hidden || !this.running) return;
      void this.stayAwake();
      void this.compare(3);
    });
  }

  async join() {
    const code = readCode($('join-input').value), button = $('join-form').querySelector('button');
    if (!code) { say($('status'), 'コードは8文字です。担当者の画面で確かめてください。'); $('join-input').focus(); return; }
    button.disabled = true;
    // Phones show these questions only as a direct answer to a tap.
    this.gravity = new GravitySensor();
    const tilt = this.gravity.start();
    void this.stayAwake();
    this.clock = new SessionClock();
    this.line = new DeviceLine(this.clock);
    this.pool = new DetectorPool();
    try {
      say($('status'), 'つないでいます');
      const reply = await this.line.join(code);
      this.index = reply.index;
      await tilt;
      await this.camera.open();
    } catch (error) {
      await this.stop();
      say($('status'), error instanceof ServerError && error.status === 404 ? 'コードが違うか、期限が切れています。担当者の画面で確かめてください。'
        : error instanceof CameraError || error instanceof ServerError ? error.message : 'つなげませんでした。もう一度押してください。');
      button.disabled = false;
      return;
    }
    button.disabled = false;
    Object.assign(this, { running: true, state: 'waiting', message: '', person: null, finished: 0, task: null, tuned: false, broken: false, repairs: 0, samples: [] });
    $('ready').hidden = true;
    $('live').hidden = false;
    say($('who'), `カメラ${this.index + 1}`);
    say($('status'), '準備しています。初めて使うときは1分ほどかかります。');
    this.camera.watch(time => this.onFrame(time));
    this.poll = setInterval(() => { void this.report(); }, POLL);
    this.recheck = setInterval(() => { void this.compare(3); }, RECHECK);
    this.ticker = setInterval(() => this.tick(), 100);
    void this.report();
    void this.compare(COMPARISONS);
    try {
      await this.pool.open();
    } catch (error) {
      this.fail(error.message);
      return;
    }
    if (!this.running) return this.pool.close();
    // For whoever runs the server: this costs every recording half of its frames.
    if (this.pool.reason) console.warn(`capture: calculating on the page instead of a worker (${this.pool.reason})`);
    if (this.state === 'waiting') this.beReady();
  }

  /** The screen must stay on, otherwise the camera stops. */
  async stayAwake() {
    try { this.awake = await navigator.wakeLock?.request('screen'); } catch { this.awake = null; }
  }

  async compare(times) {
    for (let i = 0; i < times && this.line?.token; i++) await this.line.now().catch(() => {});
  }

  /** Tells the host how this device is doing and learns about recordings. */
  async report() {
    if (this.reporting || !this.running) return;
    this.reporting = true;
    const now = performance.now();
    try {
      const reply = await this.line.report({ state: this.state, seen: this.person ? countSeen(this.person) : 0, gravity: !!this.up(),
        clock_ms: Math.round(this.clock.sigma(now) * 1000), message: this.message });
      this.offline = false;
      if (reply.record) this.schedule(reply.record);
    } catch (error) {
      if (error.status === 404 && this.running) await this.leave('この準備は終わりました。続けるときは、新しいコードでつないでください。');
      this.offline = error.status === 0;
    } finally { this.reporting = false; }
  }
  enter(state, message = '') {
    Object.assign(this, { state, message });
    void this.report();
  }
  up() { return this.camera.rear ? this.gravity.read() : null; }

  // ---- live picture ----------------------------------------------------------

  onFrame(time) {
    const take = this.task?.take;
    if (take) {
      const seconds = this.clock.seconds(time);
      if (seconds >= this.task.from - MARGIN && seconds <= this.task.to + MARGIN) take.offer(time, () => this.camera.grab());
      return;
    }
    // At least half of the time is rest: a hot phone records badly. On the page
    // every look holds up everything else, so there it is more.
    const rest = this.pool.parallel ? Math.max(PREVIEW, this.pool.each * 2) : Math.max(400, this.pool.each * 4);
    if (this.looking || this.busy || this.broken || !this.pool.members.length || time - (this.looked ?? 0) < rest) return;
    this.looked = time;
    void this.look();
  }
  async look() {
    this.looking = true;
    try {
      const image = this.camera.grab(), size = [image.width, image.height], people = await this.pool.detect(image);
      if (!this.running) return;
      this.person = choosePerson(people, ...size);
      this.draw(this.person, size);
      this.advise(framing(this.person, ...size));
      if (!this.tuned && !this.task && this.state !== 'waiting' && useful(this.person)) await this.tune();
      this.repairs = 0;
    } catch {
      if (this.running) await this.repair();
    } finally { this.looking = false; }
  }
  async repair() {
    this.repairs = (this.repairs ?? 0) + 1;
    if (this.repairs > 3) return this.fail('関節を読み取れません。ページを読み込み直すか、別の端末を使ってください。');
    await this.pool.repair().catch(error => this.fail(error.message));
  }

  /**
   * Three pictures of the person decide which chip calculates from now on. That
   * keeps the whole device busy, so nobody should start a recording meanwhile.
   */
  async tune() {
    this.samples.push(this.camera.grab());
    if (this.samples.length < 3) return;
    this.tuned = true;
    const { state, message } = this, words = $('status').textContent, wait = '計算の方法を選んでいます。数秒待ってください。';
    this.enter('waiting', wait);
    say($('status'), wait);
    const again = await this.pool.tune(this.samples.splice(0));
    if (!this.running || this.broken || this.state !== 'waiting') return;
    this.tuned = !again;
    this.enter(state, message);
    say($('status'), words);
  }
  beReady() {
    this.enter('ready');
    say($('status'), '準備ができました。担当者の合図を待っています。');
  }

  draw(person, [width, height]) {
    $('view').style.aspectRatio = `${width} / ${height}`;
    const canvas = $('joints'), box = canvas.getBoundingClientRect(), dense = Math.min(devicePixelRatio || 1, 2);
    canvas.width = Math.round(box.width * dense);
    canvas.height = Math.round(box.height * dense);
    if (!person) return;
    const pen = canvas.getContext('2d'), scale = Math.min(canvas.width / width, canvas.height / height);
    const at = ([x, y]) => [(canvas.width - width * scale) / 2 + x * scale, (canvas.height - height * scale) / 2 + y * scale];
    const colour = j => j < 2 ? COLOURS.base : j % 2 ? COLOURS.right : COLOURS.left;
    pen.lineCap = 'round';
    for (const [a, b] of LINES) {
      if (!seen(person, a) || !seen(person, b)) continue;
      // A dark edge keeps the lines visible on bright pictures.
      for (const [style, thick] of [['#101010', 7], [a % 2 === b % 2 ? colour(b) : COLOURS.base, 4]]) {
        pen.beginPath();
        pen.moveTo(...at(person[a]));
        pen.lineTo(...at(person[b]));
        Object.assign(pen, { strokeStyle: style, lineWidth: thick * dense });
        pen.stroke();
      }
    }
    person.forEach((_, j) => {
      if (!seen(person, j)) return;
      pen.beginPath();
      pen.arc(...at(person[j]), 4.5 * dense, 0, Math.PI * 2);
      Object.assign(pen, { fillStyle: colour(j), strokeStyle: '#101010', lineWidth: 1.5 * dense });
      pen.fill();
      pen.stroke();
    });
  }

  /** Shows advice only once it has been true for a moment. */
  advise(advice) {
    const now = performance.now();
    if (this.candidate?.text !== advice.text) this.candidate = { ...advice, since: now };
    if (now - this.candidate.since < 400 && $('advice').textContent) return;
    say($('advice'), advice.text);
    $('advice').toggleAttribute('data-good', advice.good);
  }

  // ---- recording -------------------------------------------------------------

  schedule({ number, from, to }) {
    if (number <= this.finished || this.task?.number === number || this.busy) return;
    const now = this.clock.seconds(performance.now());
    if (to < now) { this.finished = number; return; }
    this.task = { number, from, to };
    $('resend').hidden = true;
    if (!this.pool.members.length) { this.miss('準備が終わる前に記録が始まりました。もう一度撮り直してください。'); return; }
    if (now > from - MARGIN + 0.5) this.miss('合図が届くのが遅れました。通信を確認して、もう一度撮り直してください。');
  }
  miss(message) {
    this.finished = this.task.number;
    this.task = null;
    this.enter('failed', message);
    say($('status'), message);
  }

  /** Ten times a second: countdown, begin and end of a recording. */
  tick() {
    const { task } = this, big = $('big');
    const now = this.clock.ready ? this.clock.seconds(performance.now()) : 0;
    if (!task) { say(big, ''); this.list(); return; }
    if (!task.take && now >= task.from - MARGIN) this.begin(task);
    if (now < task.from) {
      say(big, String(Math.ceil(task.from - now)));
      say($('status'), 'まもなく記録します。端末に触らないでください。');
    } else if (now <= task.to) {
      say(big, String(Math.ceil(task.to - now)));
      say($('status'), '記録しています。端末に触らないでください。');
      $('view').toggleAttribute('data-recording', true);
    } else if (now > task.to + MARGIN + 0.15 && task.take) void this.finish(task);
    this.list();
  }
  begin(task) {
    task.up = this.up();
    task.take = new Take(this.pool, task.to - task.from);
    this.enter('recording');
  }

  async finish(task) {
    this.task = null;
    this.finished = task.number;
    this.busy = true;
    say($('big'), '');
    $('view').toggleAttribute('data-recording', false);
    const { take } = task, moved = this.moved(task), work = $('work');
    this.enter('processing');
    say($('status'), '関節の位置を計算しています。この画面を開いたままにしてください。');
    work.hidden = false;
    take.onProgress = (done, all) => { work.max = all; work.value = done; };
    try {
      if (moved) throw new TakeError('記録の間に端末が動いたため、送りませんでした。端末を固定して、撮り直してください。');
      await take.finish();
      const now = performance.now(), track = take.track({ offset: this.clock.offset(now), clockSigma: this.clock.sigma(now), up: task.up });
      this.parcel = { number: task.number, bytes: track.bytes, note: track.note };
      await this.send();
    } catch (error) {
      take.cancel();
      const message = error instanceof TakeError ? error.message : '計算が途中で止まりました。もう一度撮り直してください。';
      this.enter('failed', message);
      say($('status'), message);
      if (!(error instanceof TakeError)) await this.repair();
    } finally {
      this.busy = false;
      work.hidden = true;
    }
  }

  /** Whether somebody tilted or turned the phone during a recording. */
  moved({ up, from, to }) {
    const after = this.up(), now = performance.now(), moment = seconds => now - (this.clock.seconds(now) - seconds) * 1000;
    return !!up && !!after && angleBetween(up, after) > TILTED || this.gravity.turned(moment(from), moment(to)) > TURNED;
  }

  /** Nothing can be calculated again, so sending is tried several times. */
  async send() {
    const { number, bytes, note } = this.parcel;
    $('resend').hidden = true;
    let failure, hopeless = false;
    for (const wait of RETRIES) {
      await pause(wait);
      if (!this.running) return;
      say($('status'), '送っています');
      try {
        await this.line.upload(number, bytes);
        this.sent = bytes;
        $('show-sent').disabled = false;
        this.enter('sent', note);
        say($('status'), `送りました（${count(bytes.length)}バイト）。${note || '次の記録を待っています。'}`);
        return;
      } catch (error) {
        failure = error;
        hopeless = error.status >= 400 && error.status < 500 && error.status !== 429;
        if (hopeless) break;
      }
    }
    if (!this.running) return;
    this.enter('failed', `送れませんでした。${failure.message}`);
    say($('status'), `送れませんでした。${failure.message}`);
    $('resend').hidden = hopeless;
  }

  // ---- numbers ----------------------------------------------------------------

  list() {
    const now = performance.now();
    if (now - (this.listed ?? 0) < 500) return;
    this.listed = now;
    const tilt = this.up() ? '測れています' : this.camera.rear ? '測れません（なくても記録できます）' : '使いません（背面カメラではないため）';
    facts($('numbers'), [
      ['見えている関節', `${this.person ? countSeen(this.person) : 0} / 20`],
      ['時計の誤差', this.clock.ready ? `約${Math.round(this.clock.sigma(now) * 1000)}ミリ秒` : '確認しています'],
      ['端末の傾き', tilt],
      ['計算の速さ', this.pool.each ? `1枚あたり${Math.round(this.pool.pace)}ミリ秒${this.pool.members.length > 1 ? `（${this.pool.members.length}つ同時）` : ''}` : '準備しています'],
      ...this.offline ? [['通信', '切れています。つながるまで待っています。']] : [],
      ...navigator.wakeLock ? [] : [['画面', '自動で消えないように、端末の設定を変えてください。']],
    ]);
  }

  showSent() {
    const track = this.opened = readTrack(this.sent);
    say($('sent-size'), `合計${count(this.sent.length)}バイト（見出し40バイト + ${count(track.count)}コマ × 104バイト）。写真や映像を入れる場所はありません。`);
    facts($('sent-facts'), [
      ['計算した画像の大きさ', `${track.width} × ${track.height}`], ['最初のコマの時刻', `準備開始から${track.start.toFixed(3)}秒`],
      ['時計の誤差', `${Math.round(track.clockSigma * 1000)}ミリ秒`], ['上の向き', track.up ? track.up.map(v => v.toFixed(3)).join(', ') : 'なし'],
    ]);
    Object.assign($('sent-frame'), { max: track.count - 1, value: 0 });
    this.showFrame();
    $('sent').showModal();
  }
  showFrame() {
    const i = Number($('sent-frame').value), { time, points } = this.opened.frame(i);
    const words = `${i + 1} / ${this.opened.count}コマ目 ・ 最初から${time.toFixed(6)}秒`;
    say($('sent-time'), words);
    $('sent-frame').setAttribute('aria-valuetext', words);
    $('sent-rows').replaceChildren(...points.map((point, j) => make('tr', {}, make('th', { scope: 'row', textContent: JOINT_LABELS[j] }),
      ...point ? [make('td', { textContent: point[0].toFixed(1) }), make('td', { textContent: point[1].toFixed(1) }), make('td', { textContent: `${Math.round(point[2] * 100)}%` })]
        : [make('td', { colSpan: 3, textContent: '見えていない' })])));
  }

  // ---- end ----------------------------------------------------------------------

  /** Nothing works without repair by a person. The host is told before leaving. */
  fail(message) {
    if (!this.running || this.broken) return;
    this.broken = true;
    this.enter('failed', message);
    say($('status'), message);
    setTimeout(() => { void this.leave(message); }, 2500);
  }
  async leave(message) {
    if (!this.running) return;
    await this.stop();
    $('live').hidden = true;
    $('ready').hidden = false;
    say($('who'), '');
    say($('status'), message);
  }
  async stop() {
    this.running = false;
    for (const timer of [this.poll, this.recheck, this.ticker]) clearInterval(timer);
    this.task?.take?.cancel();
    this.task = this.person = null;
    for (const image of this.samples?.splice(0) ?? []) image.close();
    this.camera.close();
    this.pool?.close();
    this.gravity?.stop();
    void this.awake?.release().catch(() => {});
    await this.line?.leave();
  }
}
