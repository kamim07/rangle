const TICK = 1000; // milliseconds
export const pause = milliseconds => new Promise(resolve => setTimeout(resolve, milliseconds));

/**
 * Calls act once nothing was heard for the given time. Phones stop a page while
 * the screen is off or another app is in front, and then everybody seems to have
 * been silent for long. So this counts its own ticks instead of looking at a
 * clock: while the page is stopped, there are none.
 */
export class Patience {
  constructor(milliseconds, act) {
    this.all = this.left = Math.ceil(milliseconds / TICK);
    this.timer = setInterval(() => {
      if (--this.left > 0) return;
      this.stop();
      act();
    }, TICK);
  }
  heard() { this.left = this.all; }
  stop() { clearInterval(this.timer); }
}
