import { boxOf, jointsOf, seen } from './capture-joints.js';

/**
 * The pose model. This file runs in a worker or, where that is not possible, on
 * the page. Pictures end here: what comes out are the joints of each person.
 */

const at = name => new URL(`./pose/${name}`, import.meta.url).href;

/** message can be shown to people. */
export class PoseError extends Error {
  constructor(code, message) { super(message); this.code = code; }
}

/**
 * The pose library reports its use to its maker once a minute. The policy
 * connect-src 'self' stops that, but a worker does not inherit the page's
 * policy: it obeys only the headers of its own script. So the policy is tested
 * here, in the place where the library will run. A data: address is refused by
 * the same rule and never touches the network, and the violation event shows
 * that the refusal came from the policy and not from some other failure.
 */
export async function confined(scope = globalThis, patience = 1000) {
  const refused = new Promise(resolve => {
    const heard = event => { if (/^connect-src/.test(event.effectiveDirective)) { scope.removeEventListener('securitypolicyviolation', heard); resolve(true); } };
    scope.addEventListener('securitypolicyviolation', heard);
    setTimeout(() => { scope.removeEventListener('securitypolicyviolation', heard); resolve(false); }, patience);
  });
  try { await scope.fetch('data:,'); return false; } catch { return refused; }
}

async function readModel(model) {
  const response = await fetch(at(`pose_landmarker_${model}.task`), { credentials: 'omit' });
  if (!response.ok) throw new PoseError('model_missing', '姿勢を読み取るためのファイルがサーバーにありません。管理者に連絡してください。');
  return new Uint8Array(await response.arrayBuffer());
}

export class Pose {
  /** kind is "module" in a module worker and "script" on a page; model is "heavy" or "full". */
  static async open(kind, model) {
    if (!await confined()) throw new PoseError('not_confined', 'この画面の安全設定を確認できないため、カメラを使えません。管理者に連絡してください。');
    const [{ PoseLandmarker }, modelAssetBuffer] = await Promise.all([import('./pose/vision_bundle.mjs'), readModel(model)]);
    const name = kind === 'module' ? 'vision_wasm_module_internal' : 'vision_wasm_internal';
    const pose = new Pose(), canvas = kind === 'module' ? new OffscreenCanvas(1, 1) : document.createElement('canvas');
    // Both chips receive the picture through a graphics context, and phones take
    // that away in the background. Afterwards the model sees nothing at all.
    canvas.addEventListener('webglcontextlost', () => { pose.lost = true; });
    // IMAGE and not VIDEO: following a person from frame to frame loses bodies
    // that turn quickly, so every picture is looked at on its own.
    pose.landmarker = await PoseLandmarker.createFromOptions({ wasmLoaderPath: at(`${name}.js`), wasmBinaryPath: at(`${name}.wasm`) }, {
      baseOptions: { modelAssetBuffer, delegate: 'CPU' }, canvas, runningMode: 'IMAGE', numPoses: 2,
      minPoseDetectionConfidence: 0.3, minPosePresenceConfidence: 0.3,
    });
    return pose;
  }

  /** The joints of everybody in the picture. The caller closes the picture. */
  detect(image) {
    if (this.lost) throw new PoseError('context_lost', '計算が途中で止まりました。');
    return this.landmarker.detect(image).landmarks.map(points => jointsOf(points, image.width, image.height));
  }

  /**
   * Moves the calculation to the graphics chip if that is faster and gives the
   * same joints on these pictures, which show the person who will be recorded.
   */
  async tune(images) {
    const timed = () => {
      const results = images.map(image => this.detect(image)), start = performance.now();
      for (const image of images) this.detect(image);
      return { results, each: (performance.now() - start) / images.length };
    };
    const safe = timed();
    let fast = null;
    try {
      await this.landmarker.setOptions({ baseOptions: { delegate: 'GPU' } });
      fast = timed();
    } catch { /* no usable graphics chip */ }
    if (fast && fast.each < safe.each * 0.8 && fast.results.every((people, i) => sameJoints(safe.results[i], people))) return { chip: 'GPU', each: fast.each };
    await this.landmarker.setOptions({ baseOptions: { delegate: 'CPU' } });
    return { chip: 'CPU', each: safe.each };
  }

  close() { this.landmarker.close(); }
}

/** True when two results for one picture differ by less than the model's own error. */
export function sameJoints(a, b) {
  if (a.length !== b.length || !a.length) return false;
  return a.every(person => {
    const box = boxOf(person);
    if (!box) return true;
    return b.some(other => {
      const gaps = [];
      let changed = 0;
      person.forEach((_, j) => {
        if (seen(person, j) !== seen(other, j)) changed++;
        else if (seen(person, j)) gaps.push(Math.hypot(person[j][0] - other[j][0], person[j][1] - other[j][1]) / box.size);
      });
      gaps.sort((x, y) => x - y);
      return changed <= 2 && gaps.length > 0 && gaps[gaps.length >> 1] <= 0.012 && gaps[Math.floor(gaps.length * 0.9)] <= 0.04;
    });
  });
}
