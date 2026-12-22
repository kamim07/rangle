import { chooseUp } from './capture-gravity.js';
import { bodyDirection, companyOf, coverage, followPerson } from './capture-joints.js';
import { density, FrameQueue, Pace } from './capture-frames.js';
import { encodeTrack, JOINTS } from './motion-codec.js';

/** Seconds recorded before and after, because the server still shifts the clocks. */
export const MARGIN = 0.3;
const PATIENCE = 45000; // milliseconds people are willing to wait afterwards
const FAIR = 0.7, USELESS = 0.25; // share of frames that show the whole body
const MIN_FRAMES = 15; // MinTrackFrames in track.go
const COMPLETE = 0.9; // share of the filmed time that has to be calculated
const RETRIES = [0, 0, 1000, 3000, 8000, 15000]; // milliseconds before looking for living workers, at the start and whenever all have died
const SEARCH = 10; // in one of so many needed frames other people are searched for
// Somebody else in so many of these frames is worth a word. When they are there
// most of the time and nearly as prominent, nobody can tell whose joints these are.
const NOTICED = 0.2, MOSTLY = 0.5, ALIKE = 0.7;
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));

export class TakeError extends Error {}

/**
 * One recording on this device. Pictures go in, joints come out; a picture
 * exists only between offer() and the moment it was looked at.
 */
export class Take {
  /** seconds is the length that was asked for. */
  constructor(pool, seconds, capacity) {
    this.pool = pool;
    this.seconds = seconds;
    this.queue = new FrameQueue(capacity);
    this.pace = new Pace();
    this.filmed = []; // times of all frames the camera delivered on the grid
    this.needed = 0;
    this.rows = [];
    this.size = null;
    // On the page, looking at pictures would hold up the camera, so it waits.
    if (pool.parallel) this.work();
  }

  work() {
    this.done ??= this.analyse();
    this.done.catch(() => {}); // finish() reports it
  }
  /**
   * Phones take the graphics context away in the background and stop workers.
   * The pictures that wait are still there, so their successors go on with them.
   */
  async analyse() {
    let failure;
    for (const wait of RETRIES) {
      if (wait) await pause(wait);
      await this.pool.repair().catch(error => { failure = error; });
      await Promise.all(this.pool.members.map(member => this.look(member)));
      if (this.queue.over) return;
    }
    throw failure ?? new Error('the workers stop again and again');
  }
  async look(member) {
    for (let frame, failures = 0; (frame = await this.queue.take());) {
      const { time, searched } = frame;
      try {
        const people = await this.pool.detect(frame.image, member, searched);
        this.rows.push({ time, people, searched });
        failures = 0;
        this.onSeen?.(people, time);
      } catch {
        // One picture may fail. A runtime that has given up fails every time.
        if (!member.closed && ++failures === 3) member.close();
        if (member.closed) return;
      }
      this.onProgress?.(this.rows.length, this.rows.length + this.queue.length);
    }
  }

  /** time is performance.now() in milliseconds; grab() makes the picture. */
  offer(time, grab) {
    const level = this.pace.classOf(time);
    if (level < 0) return;
    this.filmed.push(time / 1000);
    if (level > this.queue.finest) return;
    let image;
    try { image = grab(); } catch { return; }
    this.size ??= [image.width, image.height];
    if (image.width !== this.size[0] || image.height !== this.size[1]) this.turned = true;
    this.queue.push({ time, level, image, searched: level === 0 && this.needed++ % SEARCH === SEARCH >> 1 });
  }

  /** After the last picture: looks at the rest, giving up detail that would take too long. */
  async finish() {
    this.queue.finish();
    while (this.queue.length * this.pool.pace > PATIENCE && this.queue.giveUpFinest()) { /* one class at a time */ }
    this.work();
    try { await this.done; } finally { this.queue.clear(); }
    this.rows.sort((a, b) => a.time - b.time);
  }
  cancel() { this.queue.clear(); }

  /**
   * The track to send. offset turns performance.now() into session seconds and
   * is one number for the whole recording. plumb is the line of gravity in the
   * picture, or null, and sign says which end of it this phone reports. note is
   * empty when all is well.
   */
  track({ offset, clockSigma, plumb, sign }) {
    const camera = density(this.filmed), times = this.rows.map(row => row.time / 1000), analysed = density(times);
    if (this.turned) throw new TakeError('記録の途中で端末の向きが変わりました。固定して撮り直してください。');
    if (camera.span < this.seconds * 0.8) throw new TakeError('記録の途中で映像が止まりました。この画面を開いたまま撮り直してください。');
    if (!camera.steady) throw new TakeError('カメラの映像が何度も途切れました。ほかのアプリを閉じて撮り直してください。');
    if (!camera.enough) throw new TakeError(`カメラの映像が1秒に${Math.round(camera.rate)}コマしかありません。明るい場所で撮り直してください。`);
    if (!analysed.enough && this.queue.lost) {
      throw new TakeError(`計算が追いつきませんでした（1秒に${Math.round(analysed.rate)}コマ）。ほかのアプリを閉じるか、別の端末を使ってください。`);
    }
    // One short track would shorten the result of all phones.
    if (!analysed.enough || times.length < MIN_FRAMES || analysed.span < camera.span * COMPLETE) {
      throw new TakeError('計算が途中で止まり、記録の一部しか残りませんでした。もう一度撮り直してください。');
    }
    const [width, height] = this.size, frames = this.rows.map((row, i) => ({ ...row, time: times[i] })), people = followPerson(frames, width, height);
    // The pictures are gone by now. This is the last chance to notice.
    const company = companyOf(frames, people, width, height), others = company.times > 1 ? company.share : 0;
    if (others >= MOSTLY && company.likeness >= ALIKE) {
      throw new TakeError('ほかの人が選手と同じくらい大きく映っていて、どちらの動きか確かめられないため、送りませんでした。画面の外へ出てもらい、撮り直してください。');
    }
    const whole = coverage(people), percent = Math.floor(whole * 100), up = chooseUp(plumb, bodyDirection(people), sign);
    if (whole < USELESS) throw new TakeError(`全身が映ったコマが${percent}%しかありません。端末の位置を直して撮り直してください。`);
    const absent = new Array(JOINTS).fill(null), note = [
      whole < FAIR ? `全身が映ったコマは${percent}%でした。位置を直して撮り直すと確実です。` : '',
      others >= NOTICED ? 'ほかの人も映っていました。選手の動きになっているか、結果で確かめてください。' : '',
    ].join('');
    const bytes = encodeTrack({ width, height, up, clockSigma, frames: times.map((time, i) => ({ time: time + offset, points: people[i] ?? absent })) });
    return { bytes, up, frames: times.length, rate: analysed.rate, whole, note };
  }
}

/** Reads a track back, so that people see the bytes that were sent and not a promise. */
export function readTrack(bytes) {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const width = view.getUint16(8, true), height = view.getUint16(10, true), count = view.getUint16(12, true);
  const frame = i => {
    const at = 40 + i * 104;
    return { time: view.getUint32(at, true) / 1e6, points: Array.from({ length: JOINTS }, (_, j) => {
      const p = at + 4 + 5 * j, confidence = bytes[p + 4];
      return confidence ? [view.getUint16(p, true) / 65535 * width, view.getUint16(p + 2, true) / 65535 * height, confidence / 255] : null;
    }) };
  };
  return { width, height, count, frame, start: view.getFloat64(32, true), clockSigma: view.getFloat32(28, true),
    up: bytes[15] ? [16, 20, 24].map(at => view.getFloat32(at, true)) : null };
}
