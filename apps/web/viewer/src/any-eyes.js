import { boxOf, countSeen, distinct, ENOUGH, othersThan } from './capture-joints.js';
import { FrameQueue } from './capture-frames.js';

/**
 * Looks for the person and the reflection in every picture. The pose model was
 * made for one body: with two it finds the larger or the smaller one, and often
 * a third of the other. So as soon as it is known where both are, each is looked
 * at in a part of the picture of its own. That costs two looks, no more than
 * searching the whole picture twice, and shows the model a larger reflection.
 *
 * It takes the place of a DetectorPool for a Take.
 */

const NEAR = 400; // milliseconds between two pictures of which one tells where to look in the other
const ROOM = 0.8, RUN = 1.2; // half a part's side as a share of the body, and what is added per second in between
const KNOWN = 60; // sightings that are remembered

/** A picture that knows when it was taken, for a place where only the picture is handed on. */
export class Timed {
  constructor(image, time) { Object.assign(this, { image, time }); }
  close() { this.image.close(); }
}
export class TimedQueue extends FrameQueue {
  push(frame) { super.push({ ...frame, image: new Timed(frame.image, frame.time), searched: true }); }
}

/** The square around a body in which it has to be a moment later or earlier, kept inside the picture. */
export function partOf(box, apart, width, height) {
  const half = box.size * (ROOM + RUN * apart / 1000), left = Math.max(0, Math.floor(box.x - half)), top = Math.max(0, Math.floor(box.y - half));
  return { left, top, width: Math.min(width, Math.ceil(box.x + half)) - left, height: Math.min(height, Math.ceil(box.y + half)) - top };
}
const good = body => countSeen(body) >= ENOUGH;

export class Eyes {
  constructor(pool, cut = cutOut) {
    Object.assign(this, { pool, cut });
    this.sightings = []; // { time, boxes } of pictures in which both were seen well
    this.pictures = this.looks = 0;
  }
  get parallel() { return this.pool.parallel; }
  get members() { return this.pool.members; }
  /** Milliseconds per picture, not per look. */
  get pace() { return this.pool.pace * (this.pictures ? this.looks / this.pictures : 2); }
  repair() { return this.pool.repair(); }

  /** Everybody in the picture, which is closed as soon as nobody needs it any more. */
  async detect({ image, time }, member) {
    this.pictures++;
    try {
      const known = this.near(time), found = [];
      if (known) for (const [k, box] of known.boxes.entries()) found.push(await this.look(image, partOf(box, Math.abs(known.time - time), image.width, image.height), box, known.boxes[1 - k], member));
      let people = distinct(found.filter(Boolean));
      // Whoever has left the place, and the first picture of all.
      if (people.filter(good).length < 2) people = distinct([...people, ...await this.ask(this.cut(image), member, true)]);
      this.remember(people, time);
      return people;
    } finally { image.close(); }
  }
  ask(image, member, searching) { this.looks++; return this.pool.detect(image, member, searching); }

  /** One body in one part of the picture: whoever is nearest to where it has to be. Another one who stands apart is painted over. */
  async look(image, part, box, other, member) {
    if (part.width < 32 || part.height < 32) return null;
    const people = await this.ask(this.cut(image, part, apart(box, other) ? other : null), member, false);
    const all = people.map(body => body.map(joint => joint && [joint[0] + part.left, joint[1] + part.top, joint[2]])).filter(good);
    const far = body => { const its = boxOf(body); return Math.hypot(its.x - box.x, its.y - box.y) + Math.abs(its.size - box.size); };
    return all.sort((a, b) => far(a) - far(b))[0] ?? null;
  }

  near(time) {
    const best = this.sightings.reduce((a, b) => a && Math.abs(a.time - time) <= Math.abs(b.time - time) ? a : b, null);
    return best && Math.abs(best.time - time) <= NEAR ? best : null;
  }
  remember(people, time) {
    const [first, second] = people.filter(good).sort((a, b) => boxOf(b).size - boxOf(a).size);
    if (!second || !othersThan(first, [second]).length) return;
    this.sightings.push({ time, boxes: [first, second].map(boxOf) });
    // Pictures are not looked at in the order of time, so the oldest look goes and not the earliest picture.
    if (this.sightings.length > KNOWN) this.sightings.shift();
  }
}

/** Whether two bodies stand beside each other without touching. */
const apart = (a, b) => a.right < b.left || b.right < a.left;

/** A copy of a part of a picture, or of all of it, with a grey field where hidden is. */
export function cutOut(image, { left, top, width, height } = { left: 0, top: 0, width: image.width, height: image.height }, hidden = null) {
  const canvas = new OffscreenCanvas(width, height), pen = canvas.getContext('2d', { alpha: false });
  pen.drawImage(image, left, top, width, height, 0, 0, width, height);
  if (hidden) {
    pen.fillStyle = '#808080';
    pen.fillRect(hidden.left - left, hidden.top - top, hidden.right - hidden.left, hidden.bottom - hidden.top);
  }
  return canvas.transferToImageBitmap();
}
