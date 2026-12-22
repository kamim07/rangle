import { coverage, followPerson } from './capture-joints.js';
import { density, FrameQueue, Pace } from './capture-frames.js';
import { encodeTrack, JOINTS } from './motion-codec.js';

/** Seconds recorded before and after, because the server still shifts the clocks. */
export const MARGIN = 0.3;
const PATIENCE = 45000; // milliseconds people are willing to wait afterwards
const FAIR = 0.7, USELESS = 0.25; // share of frames that show the whole body
const MIN_FRAMES = 15; // MinTrackFrames in track.go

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
    this.rows = [];
    this.size = null;
    // On the page, looking at pictures would hold up the camera, so it waits.
    if (pool.parallel) this.work();
  }

  work() {
    if (this.done) return;
    this.done = this.pool.settled.then(() => Promise.all(this.pool.members.map(member => this.look(member))));
    this.done.catch(() => {}); // finish() reports it
  }
  async look(member) {
    for (let frame; (frame = await this.queue.take());) {
      try {
        this.rows.push({ time: frame.time, people: await this.pool.detect(frame.image, member) });
      } catch {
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
    this.queue.push({ time, level, image });
  }

  /** After the last picture: looks at the rest, giving up detail that would take too long. */
  async finish() {
    this.queue.finish();
    while (this.queue.length * this.pool.pace > PATIENCE && this.queue.giveUpFinest()) { /* one class at a time */ }
    this.work();
    await this.done;
    this.queue.clear();
    this.rows.sort((a, b) => a.time - b.time);
  }
  cancel() { this.queue.clear(); }

  /**
   * The track to send. offset turns performance.now() into session seconds and
   * is one number for the whole recording. note is empty when all is well.
   */
  track({ offset, clockSigma, up }) {
    const camera = density(this.filmed), times = this.rows.map(row => row.time / 1000), analysed = density(times);
    if (this.turned) throw new TakeError('記録の途中で端末の向きが変わりました。固定して撮り直してください。');
    if (camera.span < this.seconds * 0.8) throw new TakeError('記録の途中で映像が止まりました。この画面を開いたまま撮り直してください。');
    if (!camera.steady) throw new TakeError('カメラの映像が何度も途切れました。ほかのアプリを閉じて撮り直してください。');
    if (!camera.enough) throw new TakeError(`カメラの映像が1秒に${Math.floor(camera.rate)}コマしかありません。明るい場所で撮り直してください。`);
    if (!analysed.enough || times.length < MIN_FRAMES) {
      throw new TakeError(`計算が追いつきませんでした（1秒に${Math.floor(analysed.rate)}コマ）。ほかのアプリを閉じるか、別の端末を使ってください。`);
    }
    const [width, height] = this.size, people = followPerson(this.rows.map((row, i) => ({ time: times[i], people: row.people })), width, height);
    // The pictures are gone by now. This is the last chance to notice.
    const whole = coverage(people), percent = Math.floor(whole * 100);
    if (whole < USELESS) throw new TakeError(`全身が映ったコマが${percent}%しかありません。端末の位置を直して撮り直してください。`);
    const absent = new Array(JOINTS).fill(null);
    const bytes = encodeTrack({ width, height, up, clockSigma, frames: times.map((time, i) => ({ time: time + offset, points: people[i] ?? absent })) });
    return { bytes, frames: times.length, rate: analysed.rate, whole, note: whole < FAIR ? `全身が映ったコマは${percent}%でした。位置を直して撮り直すと確実です。` : '' };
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
