import { Camera } from './capture-camera.js';
import { Trouble } from './any-trouble.js';

/** The camera of capture-camera.js, with keys of any-words.js instead of sentences. */
export class AnyCamera extends Camera {
  async open() {
    if (!globalThis.isSecureContext) throw new Trouble('camera.insecure');
    if (!navigator.mediaDevices?.getUserMedia || !this.video.requestVideoFrameCallback || !globalThis.OffscreenCanvas) throw new Trouble('camera.old');
    try { await super.open(); } catch (error) {
      // Not every browser says whether the camera is allowed. The general sentence names every usual reason.
      const { state } = await navigator.permissions?.query({ name: 'camera' }).catch(() => null) ?? {};
      throw new Trouble(state === 'denied' ? 'camera.denied' : 'camera.failed', {}, error);
    }
  }
}
