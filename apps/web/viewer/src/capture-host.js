import { ServerError, StaffLine } from './capture-api.js';
import { SessionClock } from './capture-clock.js';
import { $, clockTime, confirmed, copyText, count, day, facts, make, readCode, reveal, say } from './capture-dom.js';
import { encodeQr, qrPath } from './capture-qr.js';
import { parseCompact } from './motion-codec.js';
import { MotionPlayer } from './motion-player.js';

const POLL = 1000; // milliseconds
const ALIVE = 6, GONE = 10; // seconds without a sign of life
const LONGEST_WAIT = 150; // seconds a device may calculate
const LENGTHS = [4, 6, 8, 10], USUAL_LENGTH = 8;
const STATES = { waiting: '準備しています', ready: '準備できました', recording: '記録しています', processing: '計算しています', sent: '送りました', failed: '記録できませんでした' };
export const ROLES = { athlete: '選手', guardian: '保護者', coach: '指導者', manager: '責任者' };
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));

export const alive = device => device.age <= ALIVE;
/** Devices that can take part in the next recording. */
export const usable = devices => devices.filter(d => alive(d) && ['ready', 'sent', 'failed'].includes(d.state));
/** Devices of a recording whose track may still arrive. */
export function pending(expected, devices, received) {
  return expected.filter(index => {
    const device = devices.find(d => d.index === index);
    return !received.includes(index) && device && device.age <= GONE && device.state !== 'failed';
  });
}
export const bytesOf = text => Uint8Array.from(atob(text), c => c.charCodeAt(0));
/** Whole days left, at least one, so that a link never outlives its recording. */
export const daysLeft = (until, now = Date.now()) => Math.max(1, Math.min(180, Math.floor((new Date(until) - now) / 86400000)));

/** The page of the staff member who runs the recording. */
export class HostRole {
  /** demo is a server that is tried out on one computer, without login. */
  constructor({ account, staff }, sessionId, demo = false) {
    this.line = new StaffLine(account.id);
    this.take = null;
    this.cursor = '';
    $('host').hidden = false;
    $('demo').hidden = !demo;
    say($('who'), demo ? account.name : `${account.name}（${staff.username}）`);
    say($('status'), '');
    $('lengths').replaceChildren(...LENGTHS.map(n => make('label', {}, make('input', { type: 'radio', name: 'seconds', value: n, checked: n === USUAL_LENGTH }), `${n}秒`)));
    const on = (id, type, act) => $(id).addEventListener(type, event => { event.preventDefault(); void this.guard(act, event.submitter ?? event.currentTarget); });
    on('open', 'click', () => this.openSession());
    on('close-session', 'click', () => this.closeSession());
    on('copy-address', 'click', () => this.copy($('copy-address'), $('address').textContent));
    on('record-form', 'submit', () => this.record());
    on('solve-now', 'click', () => this.solve());
    on('give-up', 'click', () => this.again());
    on('again', 'click', () => this.again());
    on('keep', 'click', () => { this.prepareSave(); });
    on('save-form', 'submit', () => this.save());
    on('invite', 'submit', () => this.invite());
    on('copy-link', 'click', () => this.copy($('copy-link'), $('link').value, $('link')));
    on('more', 'click', () => this.listTakes());
    $('link').addEventListener('focus', () => $('link').select());
    $('save-form').addEventListener('change', () => this.explainConsent());
    this.explainConsent();
    void this.guard(() => this.listTakes());
    if (sessionId) void this.guard(() => this.resume(sessionId));
  }

  /** Runs one action, blocks its button meanwhile and shows what went wrong. */
  async guard(act, button) {
    const focused = button && document.activeElement === button;
    if (button) button.disabled = true;
    try { await act(); } catch (error) {
      say($('status'), '');
      say($('status'), error instanceof ServerError ? error.message : '画面の処理で問題が起きました。読み込み直してください。');
      if (!(error instanceof ServerError)) console.error(error);
      if (error.status === 401) this.loggedOut(error.message);
    } finally {
      if (button) button.disabled = false;
      this.updateGo();
      // A disabled button loses the focus. Give it back unless another part of
      // the page has it; a dialog that was just closed is not part of <main>.
      if (focused && button.isConnected && !document.activeElement?.closest('main')) button.focus();
    }
  }
  /** The address keeps the session, which goes on after the next login. */
  loggedOut(message) {
    clearInterval(this.poll);
    this.dropPlayer();
    $('host').hidden = true;
    $('welcome').hidden = false;
    say($('status'), message);
  }
  async copy(button, text, field) {
    button.dataset.words ??= button.textContent;
    const done = await copyText(text, field);
    say($('status'), done ? 'コピーしました。' : 'コピーできませんでした。表示されている文字を選んでコピーしてください。');
    if (!done) return;
    button.textContent = 'コピーしました';
    setTimeout(() => { button.textContent = button.dataset.words; }, 1500);
  }

  // ---- session and devices -----------------------------------------------------

  async openSession() {
    this.clock = new SessionClock();
    let trip;
    const { session } = await this.line.openSession((...both) => { trip = both; });
    this.clock.add(...trip, session.now);
    this.enter(session);
    say($('status'), '端末をつないでください。');
    reveal($('session'));
  }
  /** After a reload the session goes on, and with it the connected devices. */
  async resume(id) {
    this.clock = new SessionClock();
    try {
      const { session } = await this.line.session(id, (...both) => { this.trip = both; });
      this.clock.add(...this.trip, session.now);
      this.enter(session);
      const last = session.records.at(-1);
      if (last?.result) this.showResult(last);
    } catch (error) {
      if (error.status !== 404) throw error;
      history.replaceState(null, '', location.pathname);
    }
  }
  enter(session) {
    this.id = session.id;
    this.session = null;
    this.current = null;
    // The number alone opens nothing: the staff login is needed as well.
    history.replaceState(null, '', `#session=${encodeURIComponent(session.id)}`);
    $('start').hidden = true;
    $('session').hidden = false;
    const code = readCode(session.code) ?? session.code, address = `${new URL('capture.html', location.href).href.split('#')[0]}#join=${code}`;
    const { path, size } = qrPath(encodeQr(address));
    say($('code'), code);
    // Long addresses break where people can still read them.
    $('address').replaceChildren(address.split('#')[0], make('wbr'), `#join=${code}`);
    $('qr').setAttribute('viewBox', `0 0 ${size} ${size}`);
    const drawing = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    drawing.setAttribute('d', path);
    $('qr').replaceChildren(drawing);
    this.show(session);
    this.again();
    clearInterval(this.poll);
    this.poll = setInterval(() => { void this.refresh(); }, POLL);
    this.ticker ??= setInterval(() => this.tick(), 100);
  }
  async refresh() {
    if (this.refreshing || !this.id) return;
    this.refreshing = true;
    let trip;
    try {
      const { session } = await this.line.session(this.id, (...both) => { trip = both; });
      if (session.id !== this.id) return;
      this.clock.add(...trip, session.now);
      if (this.offline) say($('status'), '通信が戻りました。');
      this.offline = false;
      this.show(session);
      await this.follow();
    } catch (error) {
      if (error.status === 401) this.loggedOut(error.message);
      else if (error.status === 404) this.end('この準備は終わりました。続けるときは、もう一度「準備を始める」を押してください。');
      else if (!this.offline) { this.offline = true; say($('status'), error.status ? error.message : '通信が切れています。つながるまで待っています。'); }
    } finally { this.refreshing = false; }
  }
  async closeSession() {
    if (!await confirmed('準備を終えますか？ つながっている端末はすべて切れ、保存していない記録は消えます。', '準備を終える')) return;
    await this.line.closeSession(this.id);
    this.end('準備を終えました。');
  }
  end(message) {
    clearInterval(this.poll);
    this.id = this.current = this.session = null;
    history.replaceState(null, '', location.pathname);
    this.dropPlayer();
    for (const id of ['session', 'result', 'save']) $(id).hidden = true;
    $('start').hidden = false;
    say($('status'), message);
  }

  show(session) {
    this.session = session;
    const rows = session.devices.filter(d => d.age <= 60);
    $('no-devices').hidden = rows.length > 0;
    // Rebuilding only on change keeps screen readers and text selection calm.
    const shape = JSON.stringify(rows.map(d => [d.index, d.state, d.seen, d.gravity, d.clock_ms, d.message, alive(d)]));
    if (shape !== this.shape) {
      this.shape = shape;
      $('devices').replaceChildren(...rows.map(d => {
        const state = make('span', { className: 'state', textContent: alive(d) ? STATES[d.state] ?? d.state : '応答がありません' });
        state.dataset.state = alive(d) ? d.state : 'gone';
        const row = make('li', {}, make('div', { className: 'row' }, make('strong', { textContent: `カメラ${d.index + 1}` }), state),
          make('span', { className: 'quiet', textContent: `関節 ${d.seen} / 20 ・ 時計の誤差 約${Math.round(d.clock_ms)}ミリ秒 ・ 傾き${d.gravity ? 'あり' : 'なし'}` }));
        if (d.message) row.append(make('p', { className: 'notice', textContent: d.message }));
        return row;
      }));
    }
    say($('until'), `このコードは${clockTime(session.expires_at)}まで使えます。`);
    this.updateGo();
  }
  updateGo() {
    if (!this.session) return;
    const n = usable(this.session.devices).length;
    $('go').disabled = n < 2 || !!this.current;
    say($('go-why'), n < 2 ? `準備できた端末が2台以上になると始められます（いま${n}台）。` : n === 2 ? '2台で始められます。3台あると、より正確です。' : `${n}台で記録します。`);
  }

  // ---- recording ------------------------------------------------------------------

  async record() {
    const seconds = Number(new FormData($('record-form')).get('seconds'));
    this.stature = Number($('stature').value);
    this.expected = usable(this.session.devices).map(d => d.index);
    const { record } = await this.line.record(this.id, seconds);
    this.current = record;
    this.solving = false;
    this.dropPlayer();
    for (const id of ['record-form', 'result', 'save', 'solve-now', 'give-up', 'wait']) $(id).hidden = true;
    say($('status'), '');
    reveal($('record'));
    this.tick();
  }

  /** Ten times a second: what the athlete and the staff should do now. */
  tick() {
    const { current } = this;
    $('timer').hidden = !current;
    if (!current) return;
    const now = this.clock.seconds(performance.now());
    if (now < current.from) {
      say($('phase'), 'まもなく記録します。選手は位置についてください。');
      say($('count'), String(Math.ceil(current.from - now)));
    } else if (now <= current.to) {
      say($('phase'), '記録しています。動いてください。');
      say($('count'), String(Math.ceil(current.to - now)));
    } else {
      say($('count'), '');
      $('wait').hidden = false;
      $('give-up').hidden = this.solving;
      if (this.solving) return say($('phase'), '立体の動きを計算しています。');
      const got = this.received().length;
      say($('phase'), `端末が関節の位置を計算しています（${got} / ${this.expected.length}台が届きました）。`);
      $('solve-now').hidden = got < 2;
      say($('solve-now'), `届いた${got}台で計算する`);
    }
  }
  received() { return this.session.records.find(r => r.number === this.current?.number)?.received ?? []; }

  /** After every poll: starts the calculation once nothing more is coming. */
  async follow() {
    const { current } = this;
    if (!current || this.solving) return;
    // One second later every device has reported a state of this recording.
    const since = this.clock.seconds(performance.now()) - current.to;
    if (since < 1.5) return;
    const got = this.received(), missing = pending(this.expected, this.session.devices, got);
    if (missing.length && since < LONGEST_WAIT) return;
    if (got.length >= 2) {
      // Once by itself. After a failure the staff member decides.
      if (this.tried === current) return;
      this.tried = current;
      await this.guard(() => this.solve());
      return;
    }
    const reasons = this.session.devices.filter(d => d.message).map(d => `カメラ${d.index + 1}: ${d.message}`);
    this.refuse(`使えるデータが${got.length}台分しか届きませんでした。${reasons.join(' ')}`);
  }

  async solve() {
    const { current } = this;
    if (!current || this.solving) return;
    this.solving = true;
    $('solve-now').hidden = true;
    try {
      for (let attempt = 0; ; attempt++) {
        try {
          const { record } = await this.line.solve(this.id, current.number, this.stature);
          if (this.current !== current) return;
          this.showResult(record);
          return;
        } catch (error) {
          if (error.status === 422 && this.current === current) { this.refuse(error.message); return; }
          if (!['busy', 'api_overloaded'].includes(error.code) || attempt >= 20) throw error;
          await pause((error.retryAfter || 2) * 1000);
        }
      }
    } finally { this.solving = false; }
  }

  showResult(record) {
    const { report, motion: text } = record.result, motion = parseCompact(bytesOf(text));
    this.solved = record;
    this.current = null;
    $('solved').hidden = $('keep').hidden = false;
    $('refusal').hidden = $('record').hidden = true;
    reveal($('result'));
    this.dropPlayer();
    this.player = new MotionPlayer($('player'), { compactControls: true });
    this.player.show(motion);
    facts($('facts'), [['長さ', `${motion.duration.toFixed(1)}秒`], ['使った端末', `${report.cameras.length}台`],
      ['位置のずれの目安', `約${Math.max(1, Math.round(report.error_mm / 10))}cm`], ['2台以上で測れた割合', `${report.measured_percent}%`]]);
    $('warnings').replaceChildren(...report.warnings.map(w => make('li', { textContent: w })));
    $('warnings').hidden = !report.warnings.length;
    say($('status'), '計算が終わりました。動きを確かめてください。');
  }
  refuse(message) {
    this.current = null;
    $('solved').hidden = $('keep').hidden = $('record').hidden = true;
    $('refusal').hidden = false;
    say($('refusal'), message);
    say($('status'), `記録を使えませんでした。${message}`);
    reveal($('result'));
  }
  again() {
    this.current = this.solved = null;
    this.tick();
    this.dropPlayer();
    for (const id of ['result', 'save']) $(id).hidden = true;
    $('record').hidden = $('record-form').hidden = false;
    this.updateGo();
    if (this.session?.records.length) reveal($('record'));
  }
  dropPlayer() {
    this.player?.dispose();
    this.player = null;
  }

  // ---- saving and sharing ------------------------------------------------------------

  prepareSave() {
    reveal($('save'));
    $('label').focus({ preventScroll: true });
  }
  explainConsent() {
    const minor = new FormData($('save-form')).get('adult') === 'no';
    say($('consent-text'), minor ? '保護者に、残る内容・見る人・期間を説明し、同意を得ました。本人にも説明しました。' : '本人に、残る内容・見る人・期間を説明し、同意を得ました。');
  }
  async save() {
    const adult = new FormData($('save-form')).get('adult') === 'yes';
    const { take } = await this.line.save({ session: this.id, record: this.solved.number, label: $('label').value.trim(), adult,
      consent_by: adult ? 'self' : 'guardian', consent_confirmed: $('consent').checked, days: Number($('days').value) });
    $('save-form').reset();
    this.explainConsent();
    $('save').hidden = $('keep').hidden = true;
    say($('status'), `「${take.label}」を保存しました。`);
    this.share(take);
    await this.listTakes(true);
  }

  share(take) {
    const minor = !take.adult, now = Date.now();
    if (this.take?.id !== take.id) $('new-link').hidden = true;
    this.take = take;
    say($('share-title'), `「${take.label}」を見る人`);
    const active = (take.viewers ?? []).filter(v => !v.revoked && new Date(v.expires_at) > now), guarded = active.some(v => v.role === 'guardian');
    $('guardian-rule').hidden = !minor;
    say($('guardian-rule'), `18歳未満の記録です。ほかの人のリンクは、保護者のリンクが使える間だけ使えます。${guarded ? '' : '先に保護者のリンクを作ってください。'}`);
    const first = minor && !guarded ? 'guardian' : minor ? 'coach' : 'athlete';
    $('viewer-role').replaceChildren(...Object.entries(ROLES).map(([value, text]) => make('option', { value, textContent: text, selected: value === first })));
    $('viewer-days').max = daysLeft(take.expires_at, now);
    $('viewer-days').value = Math.min(14, daysLeft(take.expires_at, now));
    $('no-viewers').hidden = active.length > 0;
    $('viewers').replaceChildren(...active.map(viewer => {
      const stop = make('button', { type: 'button', textContent: 'このリンクを止める' });
      stop.addEventListener('click', () => this.guard(() => this.uninvite(viewer, minor && viewer.role === 'guardian' && active.filter(v => v.role === 'guardian').length === 1), stop));
      const waits = minor && !guarded;
      return make('li', {}, make('strong', { textContent: `${viewer.name}（${ROLES[viewer.role] ?? viewer.role}）` }),
        make('span', { className: 'quiet', textContent: `${day(viewer.expires_at)}まで ・ 開いた回数 ${count(viewer.opens)}${waits ? ' ・ 保護者のリンクがないため、いまは使えません' : ''}` }), make('div', {}, stop));
    }));
    reveal($('share'));
  }
  async invite() {
    const name = $('viewer-name').value.trim(), role = $('viewer-role').value, { take } = this;
    const { viewer, token } = await this.line.invite(take.id, { name, role, days: Number($('viewer-days').value) });
    $('invite').reset();
    this.share({ ...take, viewers: [...take.viewers ?? [], viewer] });
    $('link').value = `${new URL('motion.html', location.href).href.split('#')[0]}#v=${token}`;
    say($('new-link-title'), `${viewer.name}（${ROLES[viewer.role]}）に渡すリンク`);
    $('new-link').hidden = false;
    $('new-link-title').focus();
    $('new-link').scrollIntoView({ block: 'nearest' });
    say($('status'), 'リンクを作りました。');
  }
  async uninvite(viewer, last) {
    if (!await confirmed(`「${viewer.name}」のリンクを止めますか？${last ? ' 保護者のリンクがなくなるため、ほかの人のリンクも使えなくなります。' : ''}`, 'リンクを止める')) return;
    await this.line.uninvite(this.take.id, viewer.id);
    $('new-link').hidden = true;
    this.share((await this.line.take(this.take.id)).take);
    say($('status'), `「${viewer.name}」のリンクを止めました。`);
  }

  async listTakes(restart = false) {
    if (restart) this.cursor = '';
    const { takes, next_cursor: next } = await this.line.takes(this.cursor);
    const rows = takes.map(take => {
      const manage = make('button', { type: 'button', textContent: '見る人とリンク' }), stop = make('button', { type: 'button', textContent: '停止して削除' }), row = make('li', {},
        make('strong', { textContent: take.label }),
        make('span', { className: 'quiet', textContent: `${day(take.created_at)}に記録 ・ ${day(take.expires_at)}まで ・ ${take.seconds.toFixed(1)}秒 ・ ${count(take.bytes)}バイト${take.adult ? '' : ' ・ 18歳未満'}` }),
        make('div', { className: 'row' }, manage, stop));
      manage.setAttribute('aria-label', `「${take.label}」を見る人とリンク`);
      stop.setAttribute('aria-label', `「${take.label}」を停止して削除`);
      manage.addEventListener('click', () => this.guard(async () => { this.share((await this.line.take(take.id)).take); }, manage));
      stop.addEventListener('click', () => this.guard(() => this.stopTake(take, row), stop));
      return row;
    });
    if (this.cursor) $('take-list').append(...rows); else $('take-list').replaceChildren(...rows);
    this.cursor = next;
    $('more').hidden = !next;
    this.countTakes();
  }
  countTakes() {
    const some = $('take-list').childElementCount > 0;
    $('no-takes').hidden = some;
    $('stopping').hidden = !some;
  }
  async stopTake(take, row) {
    if (!await confirmed(`「${take.label}」を停止して削除しますか？ 全員のリンクが使えなくなり、元には戻せません。`, '停止して削除')) return;
    await this.line.stop(take.id);
    row.remove();
    this.countTakes();
    if (this.take?.id === take.id) { $('share').hidden = true; this.take = null; }
    say($('status'), `「${take.label}」を停止して削除しました。すべてのリンクが使えなくなりました。`);
  }
}
