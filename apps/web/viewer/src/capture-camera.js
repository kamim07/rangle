import { analysedSize } from './capture-frames.js';
import { frameTime } from './capture-clock.js';

/** message can be shown to people. */
export class CameraError extends Error {}

const SENTENCES = {
  NotAllowedError: 'カメラの使用が許可されていません。ブラウザの設定でこのサイトのカメラを許可してから、もう一度押してください。',
  NotFoundError: 'カメラが見つかりません。カメラのある端末で開いてください。',
  NotReadableError: 'ほかのアプリがカメラを使っています。閉じてから、もう一度押してください。',
};

/** The rear camera. Pictures leave it only as small copies in memory. */
export class Camera {
  constructor(video) {
    this.video = video;
    this.canvas = null;
  }

  async open() {
    if (!globalThis.isSecureContext) throw new CameraError('このアドレスではカメラを使えません。httpsで始まるアドレスで開いてください。');
    if (!navigator.mediaDevices?.getUserMedia || !this.video.requestVideoFrameCallback || !globalThis.OffscreenCanvas) {
      throw new CameraError('このブラウザでは使えません。SafariかChromeの新しい版で、このアドレスを開いてください。');
    }
    try {
      // 60 per second is asked for because its pictures are exposed for a
      // shorter time and blur less. Cameras that only know 30 give 30. Without
      // resizeMode, browsers may cut the picture to get closer to the size.
      this.stream = await navigator.mediaDevices.getUserMedia({ audio: false,
        video: { facingMode: { ideal: 'environment' }, width: { ideal: 1280 }, height: { ideal: 720 }, frameRate: { ideal: 60 }, resizeMode: { ideal: 'none' } } });
      this.video.srcObject = this.stream;
      await this.video.play();
    } catch (error) {
      this.close();
      throw new CameraError(SENTENCES[error.name] ?? 'カメラを開けませんでした。ページを読み込み直してください。');
    }
    this.track = this.stream.getVideoTracks()[0];
    this.track.addEventListener('ended', () => this.onEnd?.());
  }

  /** Gravity is only meaningful when the picture surely looks away from the user. */
  get rear() { return this.track?.getSettings().facingMode === 'environment'; }

  /** Calls back once per camera frame with the time it was taken. */
  watch(onFrame) {
    const { video, stream } = this;
    const next = (now, metadata) => {
      if (this.stream !== stream) return;
      video.requestVideoFrameCallback(next);
      onFrame(frameTime(now, metadata));
    };
    video.requestVideoFrameCallback(next);
  }

  /** A copy of the current frame, small enough to keep many. */
  grab() {
    const [width, height] = analysedSize(this.video.videoWidth, this.video.videoHeight);
    if (!this.canvas || this.canvas.width !== width || this.canvas.height !== height) {
      this.canvas = new OffscreenCanvas(width, height);
      this.pen = this.canvas.getContext('2d', { alpha: false });
      this.pen.imageSmoothingQuality = 'medium';
    }
    this.pen.drawImage(this.video, 0, 0, width, height);
    return this.canvas.transferToImageBitmap();
  }

  close() {
    for (const track of this.stream?.getTracks() ?? []) track.stop();
    this.stream = this.canvas = null;
    this.video.srcObject = null;
  }
}
