/**
 * Stands in for capture-camera.js: a camera that films an artificial athlete in
 * front of a mirror. Its pictures are empty, but they and every part that is cut
 * out of them remember when and where they were taken, so fake-detector.js can
 * tell who would be in them. The test server hands it out under the name of the file it replaces.
 */
export const origins = new WeakMap(); // picture → { time, left, top, hidden }
export const SIZE = [640, 360];
const { drawImage } = OffscreenCanvasRenderingContext2D.prototype, { transferToImageBitmap } = OffscreenCanvas.prototype;
OffscreenCanvasRenderingContext2D.prototype.drawImage = function (image, ...place) {
  const from = origins.get(image);
  if (from) origins.set(this.canvas, place.length > 4 ? { time: from.time, left: from.left + place[0], top: from.top + place[1] } : from);
  return drawImage.call(this, image, ...place);
};
OffscreenCanvasRenderingContext2D.prototype.fillRect = function (left, top, width, height) {
  const from = origins.get(this.canvas);
  if (from) origins.set(this.canvas, { ...from, hidden: { left: from.left + left, top: from.top + top, width, height } });
};
OffscreenCanvas.prototype.transferToImageBitmap = function () {
  const picture = transferToImageBitmap.call(this);
  if (origins.has(this)) origins.set(picture, origins.get(this));
  return picture;
};

export class CameraError extends Error {}
export class Camera {
  constructor(video) { this.video = video; }
  async open() {
    if (globalThis.noCamera) throw new CameraError('not allowed');
    this.stream = {};
    // What a call does.
    globalThis.takeCamera = () => { this.close(); this.onEnd(); };
  }
  get rear() { return !globalThis.unknownCamera; }
  watch(onFrame) {
    const { stream } = this;
    this.time = performance.now();
    // A computer that is busy with other tests is late, but its pictures still have the times of an even clock.
    this.timer = setInterval(() => { for (; this.stream === stream && performance.now() >= this.time + 1000 / 30;) onFrame(this.time += 1000 / 30); }, 1000 / 30);
  }
  grab() {
    const canvas = new OffscreenCanvas(...SIZE);
    canvas.getContext('2d', { alpha: false });
    origins.set(canvas, { time: this.time, left: 0, top: 0 });
    return canvas.transferToImageBitmap();
  }
  close() {
    clearInterval(this.timer);
    this.stream = null;
  }
}
