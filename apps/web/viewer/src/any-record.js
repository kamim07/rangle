import { AnyCamera } from './any-camera.js';
import { BODIES, sign } from './any-draw.js';
import { Eyes, Timed } from './any-eyes.js';
import { Sound } from './any-sound.js';
import { AnyTake } from './any-take.js';
import { Trouble } from './any-trouble.js';
import { advice, flawOf, LiveTwo } from './any-two.js';
import { $, say } from './capture-dom.js';
import { DetectorPool } from './capture-detector.js';
import { MEGABYTES, PoseFiles } from './capture-files.js';
import { GravitySensor, pictureStands, STILL, stood } from './capture-gravity.js';
import { bodyDirection, choosePerson, LINES, seen } from './capture-joints.js';
import { MARGIN } from './capture-take.js';

/**
 * Recording by one phone for itself: the live picture with the joints found in
 * it, a countdown with loud signals, the recording and the search for joints
 * afterwards. Nobody has to stand at the phone. What comes out are files with
 * joints; the pictures are gone by then.
 */

const PREVIEW = 120, ON_PAGE = 400; // least milliseconds between two looks in a worker, and on the page itself
const OLD = 2500; // milliseconds after which joints no longer belong to the picture on the screen
const STEADY = 400; // milliseconds that something has to be true before it is said
const LOOKS = 9; // so many looks together tell how the picture stands
const SHORTEST = 2000; // milliseconds of a recording that are worth keeping when it ends early
const LEVEL = 1500; // milliseconds after which a phone that can measure its tilt has done so
const WALK = 20_000, MINUTE = 60_000; // milliseconds that it takes at least to reach the other phones
const LAST = 5; // seconds of a long countdown that are counted aloud

/** The full minute at which several phones begin together, by the clock that each of them has. */
export const nextMinute = now => Math.ceil((now + WALK) / MINUTE) * MINUTE;

/** The codes of capture-pose.js and the keys that say the same here. */
const POSE = { model_missing: 'pose.missing', not_confined: 'pose.unsafe', not_loaded: 'pose.network' };
export const troubleOf = error => error?.name === 'Trouble' || error?.name === 'OfflineError' || !error?.code ? error : new Trouble(POSE[error.code] ?? 'pose.failed', {}, error);

export class Recorder {
  /**
   * offline is the promise of Offline.start(). The page hears about
   *   onReady()             the first time that a recording can begin
   *   onPhase(phase)        opening, ready, counting, recording, finding
   *   onProgress(done, all, what)  what is "programs", in bytes, or "joints"
   *   onTracks(files, notes)
   *   onTrouble(error, over)  over means that nothing goes on without a new start
   */
  constructor({ speech, offline, ...told }) {
    Object.assign(this, { speech, offline, told, sound: new Sound(), files: new PoseFiles(), phase: 'closed' });
    this.camera = new AnyCamera($('video'));
    // A call takes the camera away. What was filmed until then is in memory, and finding the joints needs no camera.
    this.camera.onEnd = () => {
      this.blind = true;
      if (this.phase !== 'finding' && !this.cut()) this.end(new Trouble('camera.ended'));
    };
    document.addEventListener('visibilitychange', () => {
      if (this.phase === 'closed' || document.hidden) return;
      void this.stayAwake();
      this.shownAt = 0;
    });
  }
  enter(phase) {
    this.phase = phase;
    this.told.onPhase(phase);
  }

  /** Has to be called by a tap: phones ask for the motion sensor and play sound only then. */
  async open(mirror) {
    const run = this.run = {}, gone = () => this.run !== run;
    this.close(run);
    Object.assign(this, { mirror, blind: false, felt: false, level: '', readyAt: Infinity, take: null, plan: null, tuned: false, looks: [], stands: 'upright', two: new LiveTwo(), last: null, values: {}, ready: false, looked: 0, shownAt: 0, failures: 0 });
    this.sound.open();
    this.gravity = new GravitySensor();
    const tilt = this.gravity.start();
    void this.stayAwake();
    this.enter('opening');
    try {
      await tilt;
      await this.camera.open();
      if (gone()) return;
      this.camera.watch(time => this.onFrame(time));
      this.ticker = setInterval(() => this.tick(), 100);
      await this.load(gone);
      if (gone()) return;
      this.pool = new DetectorPool({ files: this.files });
      this.eyes = new Eyes(this.pool);
      await this.pool.open();
    } catch (error) {
      if (!gone()) this.end(troubleOf(error));
      return;
    }
    if (gone()) return;
    this.readyAt = performance.now();
    this.enter('ready');
  }
  /** The programs are kept on the device where that is possible, so the next time needs no network. */
  async load(gone) {
    const tell = (done, all) => { if (!gone()) this.told.onProgress(done, all, 'programs'); }, offline = await this.offline;
    this.files.onProgress = (done, all) => tell(done, Math.max(all, MEGABYTES * 1e6));
    if (!offline) return;
    this.loading = new AbortController();
    try { await offline.keep(['engine', 'pose'], { progress: tell, signal: this.loading.signal }); } catch (error) {
      // Without room for it, or on a site that lists no such files, everything still works while there is a network.
      if (error.code === 'no_network' || gone()) throw error;
    }
  }
  async stayAwake() {
    try { this.awake = await navigator.wakeLock?.request('screen'); } catch { this.awake = null; }
  }

  // ---- live picture ------------------------------------------------------------------

  onFrame(time) {
    const { plan, take } = this;
    if (take) {
      if (time >= plan.from - MARGIN * 1000 && time <= plan.to + MARGIN * 1000) take.offer(time, () => this.camera.grab());
      return;
    }
    if (this.looking || !['ready', 'counting'].includes(this.phase)) return;
    const pace = (this.mirror ? this.eyes.pace : this.pool.pace) || 0;
    if (time - this.looked < (this.pool.parallel ? Math.max(PREVIEW, pace * 2) : Math.max(ON_PAGE, pace * 4))) return;
    this.looked = time;
    void this.look(time);
  }
  async look(time) {
    this.looking = true;
    try {
      const image = this.camera.grab(), size = [image.width, image.height];
      const people = this.mirror ? await this.eyes.detect(new Timed(image, time)) : await this.pool.detect(image);
      this.failures = 0;
      if (['ready', 'counting'].includes(this.phase) && !this.take) this.show(people, size, time);
    } catch (error) {
      if (this.phase === 'closed') return;
      if (++this.failures > 3) this.end(new Trouble('pose.failed', {}, error)); else await this.pool.repair().catch(error => this.end(troubleOf(error)));
    } finally { this.looking = false; }
  }
  /** Draws who was found and says the one thing that has to be put right. */
  show(people, size, time) {
    const { person, reflection } = this.mirror ? this.two.look(people, time / 1000) : { person: choosePerson(people, ...size), reflection: null };
    if (this.size?.join() !== size.join()) this.looks = []; // the phone was turned
    Object.assign(this, { size, shownAt: performance.now() });
    this.looks = [...this.looks, ...person ? [person] : []].slice(-LOOKS);
    const body = bodyDirection(this.looks), plumb = this.plumb();
    this.gravity.learn(body, plumb);
    this.stands = pictureStands(plumb, body, this.gravity.sign);
    this.last = { person, reflection };
    this.advice = this.stands === 'sideways' ? 'sideways' : this.stands === 'upside down' ? 'down' : advice(person, reflection, ...size, this.mirror);
    // Both of them, from head to feet, need a wide picture.
    if (this.mirror && this.advice && size[1] > size[0] && this.stands === 'upright') this.advice = 'upright';
    this.draw();
    this.tell();
  }
  /** A value once it has been the same for a moment. What changes with every picture cannot be read. */
  steady(name, value) {
    const now = performance.now(), one = this.values[name] ??= { value, next: value, since: now };
    if (one.next !== value) Object.assign(one, { next: value, since: now });
    if (now - one.since >= STEADY) one.value = one.next;
    return one.value;
  }
  /** Writes what is seen, also again when another language was chosen. */
  tell() {
    if (!this.last) return;
    for (const name of ['person', 'mirror']) {
      const flaw = flawOf(this.last[name === 'mirror' ? 'reflection' : name], ...this.size), state = this.steady(name, !flaw ? 'yes' : flaw === 'missing' ? 'none' : 'no'), chip = $(`chip-${name}`);
      if (chip.dataset.state !== state) { chip.dataset.state = state; chip.querySelector('.state').replaceChildren(sign(state)); }
    }
    const key = this.steady('advice', this.advice);
    this.ready = !key;
    say($('advice'), this.speech.say(key ? `live.${key}` : 'live.good'));
    $('advice').toggleAttribute('data-good', !key);
  }
  /** Joints that no longer belong to the picture on the screen are worse than none. */
  forget() {
    if (!this.last) return;
    Object.assign(this, { last: null, ready: false, values: {} });
    this.draw();
    say($('advice'), '');
    for (const name of ['person', 'mirror']) { const chip = $(`chip-${name}`); chip.dataset.state = ''; chip.querySelector('.state').replaceChildren(); }
  }
  draw() {
    if (this.size) $('view').style.aspectRatio = `${this.size[0]} / ${this.size[1]}`;
    const canvas = $('joints'), pen = canvas.getContext('2d'), box = canvas.getBoundingClientRect(), dense = Math.min(devicePixelRatio || 1, 2);
    canvas.width = Math.round(box.width * dense);
    canvas.height = Math.round(box.height * dense);
    if (!this.last || !this.size) return;
    const [width, height] = this.size, scale = Math.min(canvas.width / width, canvas.height / height);
    const at = ([x, y]) => [(canvas.width - width * scale) / 2 + x * scale, (canvas.height - height * scale) / 2 + y * scale];
    pen.lineCap = 'round';
    for (const [name, person] of Object.entries(this.last)) {
      if (!person) continue;
      // The reflection has gaps in its lines as well, for people who do not tell the colours apart.
      pen.setLineDash(name === 'reflection' ? [7 * dense, 7 * dense] : []);
      for (const [style, thick] of [['#101010', 7], [BODIES[name], 4]]) {
        pen.beginPath();
        for (const [a, b] of LINES) if (seen(person, a) && seen(person, b)) { pen.moveTo(...at(person[a])); pen.lineTo(...at(person[b])); }
        Object.assign(pen, { strokeStyle: style, lineWidth: thick * dense });
        pen.stroke();
      }
    }
  }

  // ---- recording ---------------------------------------------------------------------

  /**
   * Whether this phone can tell which way is up, said before anybody walks to the
   * mirror: "silent" if it reports no motion, "unsure" if it does and the browser
   * does not say which camera this is. A phone that is held in a hand and shakes
   * is neither.
   */
  feel() {
    this.felt ||= this.gravity.samples.length > 0;
    if (performance.now() - this.readyAt > LEVEL) this.level = !this.felt ? 'silent' : !this.camera.rear ? 'unsure' : '';
    const node = $('level');
    node.hidden = !this.level;
    say(node, this.level ? this.speech.say(`live.level.${this.level}`) : '');
  }

  /** The line of gravity in the picture. It means nothing unless the camera surely looks away from the user. */
  plumb() { return this.camera.rear ? this.gravity.line() : null; }

  /** wait is in milliseconds from now, clock the time of day at which it ends if several phones begin together. */
  begin(wait, seconds, clock = null) {
    if (this.phase !== 'ready' && this.phase !== 'counting') return;
    this.sound.open();
    this.take?.cancel();
    this.take = null;
    const from = performance.now() + wait;
    // Of a wait of a minute only the end is counted aloud.
    this.plan = { from, to: from + seconds * 1000, seconds, clock, left: Infinity, aloud: clock ? LAST : Infinity };
    this.enter('counting');
  }
  /** Ends the recording now and uses what there is. False when that is too little. */
  cut() {
    const { plan, take } = this, now = performance.now();
    if (this.phase !== 'recording' || !take || !plan) return false;
    if (plan.over) return true;
    if (now - plan.from < SHORTEST) return false;
    // A finger on the screen may have shaken the phone just now, so that moment does not count.
    Object.assign(plan, { to: now - MARGIN * 1000, after: this.plumb() });
    take.seconds = (plan.to - plan.from) / 1000;
    return true;
  }
  /** What "stop" means everywhere: the end of the movement. Before there is one, back to the live picture. */
  halt() {
    if (!['counting', 'recording'].includes(this.phase) || this.cut()) return;
    this.take?.cancel();
    this.take = this.plan = null;
    say($('big'), '');
    this.enter('ready');
  }
  /** Ten times a second: countdown, begin and end. */
  tick() {
    const now = performance.now(), { plan, take } = this;
    this.feel();
    if (now - this.shownAt > Math.max(OLD, (this.eyes?.pace || 0) * 6)) this.forget();
    if (!plan) return;
    if (now < plan.from) {
      const left = Math.ceil((plan.from - now) / 1000);
      if (left < plan.left) {
        plan.left = left;
        if (left <= plan.aloud) this.sound.play(this.ready ? 'good' : 'bad');
      }
      say($('big'), this.speech.number(left));
      if (!take && plan.from - now <= MARGIN * 1000 + 50) this.film(plan);
      return;
    }
    if (this.phase === 'counting') { this.enter('recording'); this.sound.play('start'); }
    // Somebody may have touched the phone just before the start.
    plan.plumb ??= this.plumb();
    if (now <= plan.to) say($('big'), this.speech.number(Math.ceil((plan.to - now) / 1000)));
    else if (!plan.over) { plan.over = true; this.sound.play('end'); say($('big'), ''); }
    if (now > plan.to + MARGIN * 1000 + 150) void this.finish(plan, take);
  }
  film(plan) {
    plan.plumb = this.plumb();
    plan.day = Date.now() - performance.now();
    this.take = new AnyTake(this.pool, plan.seconds, { mirror: this.mirror, tuned: this.tuned });
    this.take.onProgress = (done, all) => { if (this.phase === 'finding') this.told.onProgress(done, all, 'joints'); };
    this.take.onSeen = (people, time) => { if (this.phase === 'recording' && performance.now() - time < 700) this.show(people, this.take.size, time); };
  }
  async finish(plan, take) {
    const { run } = this, after = plan.after ?? this.plumb();
    this.plan = this.take = null;
    this.finishing = take;
    this.forget();
    this.enter('finding');
    try {
      const limit = STILL[this.mirror ? 'mirror' : 'phones'], state = stood(plan.plumb, after, this.gravity.turned(plan.from - MARGIN * 1000, plan.to + MARGIN * 1000, limit.lasting), limit);
      if (state === 'moved') throw new Trouble('take.moved');
      await take.finish();
      this.tuned = take.chosen;
      if (this.run !== run) return;
      const { files, notes } = take.tracks({ plumb: plan.plumb, sign: this.gravity.sign, clock: plan.day });
      // Other phones would contradict one that moved. At a mirror nothing does.
      this.told.onTracks(files, this.mirror && state === 'unknown' ? [...notes, 'unwatched'] : notes);
    } catch (error) {
      take.cancel();
      if (this.run !== run) return;
      if (this.blind) return this.end(error);
      // Everything is still open, so the next recording can begin at once.
      this.enter('ready');
      this.told.onTrouble(error.name === 'Trouble' ? error : new Trouble('take.part', {}, error), false);
    } finally { if (this.finishing === take) this.finishing = null; }
  }

  // ---- end ---------------------------------------------------------------------------

  end(error) {
    if (this.phase === 'closed') return;
    this.close();
    this.told.onTrouble(error, true);
  }
  /** Gives back the camera, the memory and the screen. */
  close(run = null) {
    this.run = run;
    this.phase = 'closed';
    clearInterval(this.ticker);
    this.loading?.abort();
    this.take?.cancel();
    this.finishing?.cancel();
    this.take = this.finishing = this.plan = null;
    say($('big'), '');
    this.camera.close();
    this.pool?.close();
    this.pool = this.eyes = null;
    this.gravity?.stop();
    $('level').hidden = true;
    this.forget();
    void this.awake?.release().catch(() => {});
    this.awake = null;
  }
}
