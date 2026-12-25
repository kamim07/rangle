import { Camera, CameraError } from './capture-camera.js';
import { DeviceLine, ServerError } from './capture-api.js';
import { SessionClock } from './capture-clock.js';
import { DetectorPool } from './capture-detector.js';
import { MEGABYTES, PoseFiles } from './capture-files.js';
import { chooseUp, GravitySensor, pictureStands, STILL, stood } from './capture-gravity.js';
import { bodyDirection, choosePerson, countSeen, flawOf, LINES, othersThan, seen, useful } from './capture-joints.js';
import { pause } from './capture-patience.js';
import { explained } from './capture-pose.js';
import { MARGIN, readTrack, Take, TakeError } from './capture-take.js';
import { count, readCode } from './capture-dom.js';
import { $, facts, make, say } from './dom.js';
import { JOINT as J } from './motion-codec.js';
import { COLOURS, JOINT_LABELS } from './motion-player.js';

const COMPARISONS = 12, RECHECK = 20000; // clock comparisons at the start, then milliseconds between checks
const POLL = 1000, PREVIEW = 120; // milliseconds
const SILENT = 2000; // milliseconds without a picture after which the camera counts as stopped
// Milliseconds after which joints no longer belong to the picture on the screen.
// Slow phones look less often, but nothing is shown for longer than the last one.
const OLD_IN_MOTION = 700, OLD = 2500, OLDEST = 5000;
const SEARCH = 2000; // milliseconds between two looks for other people
// So many looks together tell how the picture stands. None is older than this, or
// than the time in which a slow phone looks several times.
const LOOKS = 9, LONGEST = 15000, SEVERAL = 20;
const RETRIES = [0, 1000, 3000, 7000]; // milliseconds before each attempt to send
const IDLE = ['ready', 'sent', 'failed']; // states in which the next recording may begin
const FLAWS = { missing: '人が映っていません', feet: '足が切れています', head: '頭が切れています', side: '体が横にはみ出しています', small: 'もっと近づけてください', hidden: '体の一部が隠れています' };
const CROWDED = 'ほかの人が映っています。画面の外へ出てもらってください（鏡に映った姿も同じです）。';
// Of the head, the point that is sent is the tip of the nose.
const LABELS = JOINT_LABELS.map((label, j) => j === J.nose ? '鼻' : label);
const megabytes = bytes => Math.round(bytes / 1e6);

/** Why this phone could not record right now, in words for both pages, or ''. */
export function hindrance({ hidden, still, alive, stands }) {
  if (hidden) return 'カメラの画面が隠れています。端末でこの画面を開いたままにしてください。';
  if (still) return 'カメラの映像が止まっています。ほかのアプリを閉じても戻らないときは、つなぎ直してください。';
  if (!alive) return '計算の準備をしています。数秒待ってください。';
  if (stands === 'sideways') return '映像が横に倒れています。端末の「画面の回転ロック」を解除するか、端末を縦に置いてください。';
  if (stands === 'upside down') return '端末が上下逆さまです。向きを直してください。';
  return '';
}

/** What the person placing the phone should do now. */
export function framing(person, width, height) {
  const flaw = flawOf(person, width, height);
  return { good: !flaw, text: FLAWS[flaw] ?? '全身が入っています' };
}

/** The page as one camera: join, show what is seen, record, calculate, send. */
export class DeviceRole {
  constructor(code) {
    this.camera = new Camera($('video'));
    this.files = new PoseFiles(); // for every preparation this page joins
    this.camera.onEnd = () => this.fail('カメラが止まりました。もう一度つないでください。');
    $('device').hidden = false;
    $('join-input').value = code ?? '';
    say($('status'), code ? '「カメラを使ってつなぐ」を押してください。' : 'コードを入力してください。');
    say($('size'), `初めて使うときは、約${MEGABYTES}MBを読み込みます。Wi‑Fiにつないでください。`);
    $('join-form').addEventListener('submit', event => { event.preventDefault(); void this.join(); });
    $('leave').addEventListener('click', () => this.leave('カメラを止めました。'));
    $('resend').addEventListener('click', () => { void this.send(); });
    $('show-sent').addEventListener('click', () => this.showSent());
    $('sent-close').addEventListener('click', () => $('sent').close());
    $('sent-frame').addEventListener('input', () => this.showFrame());
    // Free the place at once; a reload would otherwise use up a second one.
    addEventListener('pagehide', () => { void this.line?.leave(); });
    addEventListener('pageshow', event => { if (event.persisted) location.reload(); });
    document.addEventListener('visibilitychange', () => {
      if (!this.running) return;
      this.framed = performance.now(); // the camera needs a moment to come back
      // Before the page is stopped, the staff member has to know.
      void this.report();
      if (document.hidden) return;
      void this.stayAwake();
      void this.compare(3);
    });
  }

  async join() {
    const code = readCode($('join-input').value), button = $('join-form').querySelector('button');
    if (!code) { say($('status'), 'コードは8文字です。担当者の画面で確かめてください。'); $('join-input').focus(); return; }
    button.disabled = true;
    this.forgetRecording();
    // Phones show these questions only as a direct answer to a tap.
    this.gravity = new GravitySensor();
    const tilt = this.gravity.start();
    void this.stayAwake();
    this.clock = new SessionClock();
    this.line = new DeviceLine(this.clock);
    this.pool = new DetectorPool({ files: this.files });
    try {
      say($('status'), 'つないでいます');
      const reply = await this.line.join(code);
      this.index = reply.index;
      await tilt;
      await this.camera.open();
    } catch (error) {
      this.stop();
      say($('status'), error instanceof ServerError && error.status === 404 ? 'コードが違うか、期限が切れています。担当者の画面で確かめてください。'
        : error instanceof CameraError || error instanceof ServerError ? error.message : 'つなげませんでした。もう一度押してください。');
      button.disabled = false;
      button.focus();
      return;
    }
    button.disabled = false;
    Object.assign(this, { running: true, person: undefined, size: null, looks: [], stands: 'upright', searched: 0, crowd: 0, crowded: false, finished: 0, task: null,
      opened: false, tuned: false, tilts: false, broken: false, busy: false, repairs: 0, samples: [], framed: performance.now() });
    $('ready').hidden = true;
    $('live').hidden = false;
    $('live-title').focus();
    say($('who'), `カメラ${this.index + 1}`);
    this.camera.watch(time => this.onFrame(time));
    this.poll = setInterval(() => { void this.report(); }, POLL);
    this.recheck = setInterval(() => { void this.compare(3); }, RECHECK);
    this.ticker = setInterval(() => this.tick(), 100);
    this.enter('waiting', `準備しています。初めて使うときは約${MEGABYTES}MBを読み込みます。`);
    void this.compare(COMPARISONS);
    this.files.onProgress = (got, all) => this.loading(got, all);
    try {
      await this.pool.open();
    } catch (error) {
      this.fail(explained(error).message);
      this.files.stop(); // the other file is of no use now
      return;
    } finally { $('work').hidden = true; }
    if (!this.running) return this.pool.close();
    // For whoever runs the server: this costs every recording half of its frames.
    if (this.pool.reason) console.warn(`capture: calculating on the page instead of a worker (${this.pool.reason})`);
    this.opened = true;
    if (this.state === 'waiting') this.enter('ready', '準備ができました。担当者の合図を待っています。');
  }
  /** How much of the large files has arrived, for both pages. */
  loading(got, all) {
    if (!this.running || this.opened || this.broken) return;
    const whole = Math.max(all, MEGABYTES * 1e6);
    this.progress('読み込みの進み具合', got, whole);
    this.message = `部品を読み込んでいます（${megabytes(got)} / ${megabytes(whole)}MB）。`;
  }

  progress(label, value, max) {
    Object.assign($('work'), { max, value, hidden: false });
    $('work').setAttribute('aria-label', label);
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
    // News must not wait for the next turn: in the background there may be none.
    if (this.reporting) { this.outdated = true; return; }
    if (!this.running) return;
    this.reporting = true;
    const now = performance.now(), hindered = this.hindered(), { line } = this;
    try {
      const reply = await line.report({ state: hindered ? 'waiting' : this.state, seen: countSeen(this.person), gravity: !!this.up(),
        clock_ms: Math.round(this.clock.sigma(now) * 1000), message: hindered + this.message + this.crowding() });
      this.offline = false;
      if (reply.record && line === this.line) this.schedule(reply.record);
    } catch (error) {
      if (error.status === 404 && line === this.line) this.leave('この準備は終わりました。続けるときは、新しいコードでつないでください。');
      this.offline = error.status === 0;
    } finally { this.reporting = false; }
    if (!this.outdated) return;
    this.outdated = false;
    void this.report();
  }
  /** words are for whoever stands at this phone, message is for the staff member. */
  enter(state, words, message = '') {
    Object.assign(this, { state, words, message });
    this.tell();
    void this.report();
  }
  /** What stands in the way of the next recording, or ''. The last good news is no proof. */
  hindered() {
    if (this.broken || !IDLE.includes(this.state)) return '';
    return hindrance({ hidden: document.hidden, still: performance.now() - this.framed > SILENT, alive: this.pool.alive, stands: this.stands });
  }
  tell() {
    const hindered = this.hindered();
    if (!this.task) say($('status'), hindered && this.state === 'ready' ? hindered : hindered + this.words);
  }
  /** Other people are no hindrance, but the staff member has to know. A recording may have said so already. */
  crowding() { return this.crowded && IDLE.includes(this.state) && !this.message.includes('ほかの人') ? CROWDED : ''; }

  /** The line of gravity in the picture. It means nothing unless the picture surely looks away from the user. */
  plumb() { return this.camera.rear ? this.gravity.line() : null; }
  up() { return chooseUp(this.plumb(), null, this.gravity.sign); }

  // ---- live picture ----------------------------------------------------------

  onFrame(time) {
    this.framed = performance.now();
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
    const now = performance.now(), searching = this.crowd === 1 || now - this.searched > SEARCH;
    try {
      const image = this.camera.grab(), size = [image.width, image.height], people = await this.pool.detect(image, undefined, searching);
      if (!this.running || this.task?.take) return;
      if (searching) this.searched = now;
      this.judge(people, size, now, searching);
      this.show(people, size, now);
      if (!this.tuned && !this.task && this.state !== 'waiting' && useful(this.person)) await this.tune();
      this.repairs = 0;
    } catch {
      if (this.running) await this.repair();
    } finally { this.looking = false; }
  }
  async repair() {
    this.repairs = (this.repairs ?? 0) + 1;
    if (this.repairs > 3) return this.fail('関節を読み取れません。ページを読み込み直すか、別の端末を使ってください。');
    await this.pool.repair().catch(error => this.fail(explained(error).message));
  }

  /** How the picture stands and whether the athlete is alone in it. One look is not enough to tell. */
  judge(people, size, time, searching) {
    const person = choosePerson(people, ...size), others = othersThan(person, people).length > 0;
    // A chair can look like somebody for a moment.
    if (others || searching) this.crowd = Math.max(0, Math.min(2, this.crowd + (others ? 1 : -1)));
    if (this.crowd !== 1) this.crowded = this.crowd === 2;
    if (this.size?.join() !== size.join()) this.looks = []; // the phone was turned
    this.size = size;
    const oldest = time - Math.max(LONGEST, this.pool.each * SEVERAL);
    this.looks = [...this.looks, ...person ? [{ person, time }] : []].filter(look => look.time > oldest).slice(-LOOKS);
    const body = bodyDirection(this.looks.map(look => look.person)), plumb = this.plumb();
    this.gravity.learn(body, plumb);
    this.stands = pictureStands(plumb, body, this.gravity.sign);
  }
  /** Shows what was found in the picture of that moment. */
  show(people, size, time) {
    this.person = choosePerson(people, ...size);
    this.shownAt = time;
    this.draw(this.person, size);
    this.advise(this.stands !== 'upright' ? { good: false, text: hindrance({ alive: true, stands: this.stands }) }
      : this.crowded ? { good: false, text: CROWDED } : framing(this.person, ...size));
  }
  /** Joints and advice that no longer belong to the picture on the screen are worse than none. */
  forget() {
    if (this.person === undefined) return;
    this.person = this.candidate = undefined;
    $('joints').getContext('2d').clearRect(0, 0, $('joints').width, $('joints').height);
    say($('advice'), '');
    $('advice').removeAttribute('data-good');
  }

  /**
   * Three pictures of the person decide which chip calculates from now on. That
   * keeps the whole device busy, so nobody should start a recording meanwhile.
   */
  async tune() {
    this.samples.push(this.camera.grab());
    if (this.samples.length < 3) return;
    const { state, words, message } = this, wait = '計算の方法を選んでいます。数秒待ってください。';
    this.enter('waiting', wait, wait);
    let again = true;
    try { again = await this.pool.tune(this.samples.splice(0)); } finally {
      this.tuned = !again;
      if (this.running && !this.broken && this.state === 'waiting') this.enter(state, words, message);
    }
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
    if (!this.opened) { this.miss('準備が終わる前に記録が始まりました。もう一度撮り直してください。'); return; }
    if (now > from - MARGIN + 0.5) this.miss('合図が届くのが遅れました。通信を確認して、もう一度撮り直してください。');
  }
  miss(message) {
    this.finished = this.task.number;
    this.task = null;
    // A phone that is still loading remains one that is still loading.
    if (this.opened) this.enter('failed', message, message); else this.enter('waiting', message, message);
  }

  /** Ten times a second: countdown, begin and end of a recording. */
  tick() {
    const { task } = this, big = $('big'), clock = performance.now();
    if (clock - this.shownAt > (task?.take ? OLD_IN_MOTION : Math.min(OLDEST, Math.max(OLD, this.pool.each * 5)))) this.forget();
    this.list();
    if (!task) { say(big, ''); this.tell(); return; }
    const now = this.clock.ready ? this.clock.seconds(clock) : 0;
    if (!task.take && now >= task.from - MARGIN) this.begin(task);
    // Somebody may have touched the phone just before the start.
    if (task.take) task.plumb ??= this.plumb();
    if (now < task.from) {
      say(big, String(Math.ceil(task.from - now)));
      say($('status'), 'まもなく記録します。端末に触らないでください。');
    } else if (now <= task.to) {
      say(big, String(Math.ceil(task.to - now)));
      say($('status'), '記録しています。端末に触らないでください。');
      $('view').toggleAttribute('data-recording', true);
    } else if (now > task.to + MARGIN + 0.15 && task.take) void this.finish(task);
  }
  begin(task) {
    this.forget();
    task.plumb = this.plumb();
    task.take = new Take(this.pool, task.to - task.from);
    // Only what is still true for the picture on the screen; slow phones show nothing meanwhile.
    task.take.onSeen = (people, time) => { if (this.task === task && performance.now() - time < OLD_IN_MOTION) this.show(people, task.take.size, time); };
    this.enter('recording', '');
  }

  async finish(task) {
    this.task = null;
    this.finished = task.number;
    this.busy = true;
    say($('big'), '');
    $('view').toggleAttribute('data-recording', false);
    this.forget();
    const { take } = task, moved = this.moved(task), { line } = this;
    this.enter('processing', '関節の位置を計算しています。この画面を開いたままにしてください。');
    take.onProgress = (done, all) => this.progress('計算の進み具合', done, all);
    try {
      if (moved) throw new TakeError('記録の間に端末が動いたため、送りませんでした。端末を固定して、撮り直してください。');
      await take.finish();
      if (line !== this.line) return; // meanwhile this phone joined something else
      const now = performance.now(), track = take.track({ offset: this.clock.offset(now), clockSigma: this.clock.sigma(now), plumb: task.plumb, sign: this.gravity.sign });
      // Said only where it is news: the list shows phones that can never measure it.
      const note = track.note + (this.tilts && !track.up ? '端末の傾きを測れませんでした。端末を固定して撮り直すと確実です。' : '');
      this.parcel = { number: task.number, bytes: track.bytes, note };
      await this.send();
    } catch (error) {
      take.cancel();
      const message = error instanceof TakeError ? error.message : '計算が途中で止まりました。もう一度撮り直してください。';
      if (!this.running || line !== this.line) return;
      this.enter('failed', message, message);
      if (!(error instanceof TakeError)) await this.repair();
    } finally {
      if (line === this.line) {
        this.busy = false;
        $('work').hidden = true;
      }
    }
  }

  /** Whether somebody tilted or turned the phone during a recording. */
  moved({ plumb, from, to }) {
    const now = performance.now(), moment = seconds => now - (this.clock.seconds(now) - seconds) * 1000;
    return stood(plumb, this.plumb(), this.gravity.turned(moment(from), moment(to)), STILL.phones) === 'moved';
  }

  /** Nothing can be calculated again, so sending is tried several times. */
  async send() {
    const { number, bytes, note } = this.parcel, { line } = this, gone = () => !this.running || line !== this.line;
    $('resend').hidden = true;
    let failure, hopeless = false;
    for (const wait of RETRIES) {
      await pause(wait);
      if (gone()) return;
      this.words = '送っています';
      this.tell();
      try {
        await line.upload(number, bytes);
        if (gone()) return;
        this.sent = bytes;
        $('show-sent').disabled = false;
        this.enter('sent', `送りました（${count(bytes.length)}バイト）。${note || '次の記録を待っています。'}`, note);
        return;
      } catch (error) {
        failure = error;
        hopeless = error.status >= 400 && error.status < 500 && error.status !== 429;
        if (hopeless) break;
      }
    }
    if (gone()) return;
    const message = `送れませんでした。${failure.message}`;
    this.enter('failed', message, message);
    $('resend').hidden = hopeless;
  }
  /** Another preparation has nothing to do with the recordings of the last one. */
  forgetRecording() {
    this.parcel = this.sent = null;
    $('resend').hidden = $('show-sent').disabled = true;
    if ($('sent').open) $('sent').close();
  }

  // ---- numbers ----------------------------------------------------------------

  list() {
    const now = performance.now();
    if (now - (this.listed ?? 0) < 500) return;
    this.listed = now;
    const up = this.up(), tilt = up ? '測れています' : this.camera.rear ? '測れません（なくても記録できます）' : '使いません（背面カメラではないため）';
    this.tilts ||= !!up;
    facts($('numbers'), [
      ['見えている関節', this.person === undefined ? '確認していません' : `${countSeen(this.person)} / 20`],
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
    $('sent-rows').replaceChildren(...points.map((point, j) => make('tr', {}, make('th', { scope: 'row', textContent: LABELS[j] }),
      ...point ? [make('td', { textContent: point[0].toFixed(1) }), make('td', { textContent: point[1].toFixed(1) }), make('td', { textContent: `${Math.round(point[2] * 100)}%` })]
        : [make('td', { colSpan: 3, textContent: '見えていない' })])));
  }

  // ---- end ----------------------------------------------------------------------

  /** Nothing works without repair by a person. The host is told before leaving. */
  fail(message) {
    if (!this.running || this.broken) return;
    this.broken = true;
    this.enter('failed', message, message);
    const { line } = this;
    setTimeout(() => { if (line === this.line) this.leave(message); }, 2500);
  }
  leave(message) {
    if (!this.running) return;
    this.stop();
    $('live').hidden = true;
    $('ready').hidden = false;
    say($('who'), '');
    say($('status'), message);
    $('ready-title').focus();
  }
  /** The server hears the goodbye when it can; nobody has to wait for that. */
  stop() {
    this.running = false;
    for (const timer of [this.poll, this.recheck, this.ticker]) clearInterval(timer);
    this.task?.take?.cancel();
    this.task = null;
    this.forget();
    for (const image of this.samples?.splice(0) ?? []) image.close();
    this.camera.close();
    this.pool?.close();
    this.gravity?.stop();
    this.forgetRecording();
    void this.awake?.release().catch(() => {});
    void this.line?.leave();
  }
}
