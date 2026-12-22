import { readTrack } from './capture-take.js';
import { origins } from './capture-camera.js';

/**
 * Stands in for capture-detector.js. Like the pose model it finds only one body
 * in a picture of two unless it is told to search, and it is late: the answer
 * comes after a moment. Who is there comes from two files with joints, played
 * forwards and backwards.
 */
const load = async name => readTrack(new Uint8Array(await (await fetch(new URL(`./${name}.rgk`, import.meta.url))).arrayBuffer()));
const seen = person => person.filter(Boolean).length;
const covers = (field, x, y) => !!field && x >= field.left && x <= field.left + field.width && y >= field.top && y <= field.top + field.height;

export class DetectorPool {
  constructor() { Object.assign(this, { members: [], parallel: true, each: 0, log: globalThis.looks = [] }); }
  get pace() { return this.each; }
  async open() {
    this.bodies = await Promise.all(['person', 'reflection'].map(load));
    this.members = [{}];
  }
  async detect(image, member, searching = false) {
    const { time, left, top, hidden } = origins.get(image), { width, height } = image, [person] = this.bodies, step = Math.floor(time / 1000 * 30) % (2 * person.count - 2), scale = 640 / person.width;
    image.close();
    this.log.push({ searching, width });
    await new Promise(done => setTimeout(done, 4));
    const alone = globalThis.nobody ? [] : globalThis.noMirror ? this.bodies.slice(0, 1) : this.bodies;
    const people = alone.map(body => body.frame(step < body.count ? step : 2 * body.count - 2 - step).points.map(p => { const at = p && !covers(hidden, p[0] * scale, p[1] * scale) && [p[0] * scale - left, p[1] * scale - top, p[2]]; return at && at[0] >= 0 && at[1] >= 0 && at[0] <= width && at[1] <= height ? at : null; }));
    const there = people.filter(body => seen(body) >= 5);
    this.each = 4;
    return searching ? there.reverse() : there.slice(0, 1);
  }
  async tune(images) {
    for (const image of images) image.close();
    globalThis.tuned = (globalThis.tuned ?? 0) + 1;
    return false;
  }
  async repair() {}
  close() { this.members = []; }
}
