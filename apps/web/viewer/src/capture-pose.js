import { boxOf, distinct, jointsOf, seen } from './capture-joints.js';

/**
 * The pose model. This file runs in a worker or, where that is not possible, on
 * the page. Pictures end here: what comes out are the joints of each person.
 */

export const at = name => new URL(`./pose/${name}`, import.meta.url).href;

/** message can be shown to people. */
export class PoseError extends Error {
  constructor(code, message) { super(message); this.code = code; }
}

/** One sentence for people. Whoever looks for the reason finds the original on the console. */
export function explained(error) {
  if (error instanceof PoseError) return error;
  console.error(error);
  return new PoseError('failed', '姿勢を読み取る部品を読み込めませんでした。通信を確認して、もう一度押してください。直らないときは、管理者に連絡してください。');
}

/** Whether a policy lets requests go to its own origin and nowhere else. */
function onlyOwnOrigin(policy) {
  const rule = String(policy).split(';').map(rule => rule.trim().toLowerCase().split(/\s+/)).find(([name]) => name === 'connect-src');
  return rule?.length === 2 && rule[1] === "'self'";
}

/**
 * The pose library reports its use to its maker once a minute. The policy
 * connect-src 'self' stops that, but a worker does not inherit the page's
 * policy: it obeys only the headers of its own script. So the policy is tested
 * here, in the place where the library will run. A data: address is refused by
 * the same rule and never touches the network, and the violation event shows
 * that the refusal came from the policy and not from some other failure. A
 * policy that also allows other addresses refuses data: as well, so the event
 * has to name the right one, and one that is enforced and not only reported.
 */
export async function confined(scope = globalThis, patience = 1000) {
  const refused = new Promise(resolve => {
    const answer = value => { scope.removeEventListener('securitypolicyviolation', heard); resolve(value); };
    const heard = event => { if (/^connect-src/.test(event.effectiveDirective) && event.disposition !== 'report' && onlyOwnOrigin(event.originalPolicy)) answer(true); };
    scope.addEventListener('securitypolicyviolation', heard);
    setTimeout(() => answer(false), patience);
  });
  try { await scope.fetch('data:,'); return false; } catch { return refused; }
}
let proven = false;
/** Nothing of the library may run, or be loaded, before this has succeeded. */
export async function proveConfined() {
  proven ||= await confined();
  if (!proven) throw new PoseError('not_confined', 'この画面の安全設定を確認できないため、カメラを使えません。管理者に連絡してください。');
}

// A reply from the server passes through several short tasks of the page, so one
// moment between two pictures is not enough for it.
const breathe = () => new Promise(resolve => setTimeout(resolve, 60));

export class Pose {
  /** kind is "module_" in a module worker and "" on a page; files come from PoseFiles. */
  static async open(kind, { model, runtime }) {
    await proveConfined();
    const [{ PoseLandmarker }, data] = await Promise.all([import('./pose/vision_bundle.mjs'), model.arrayBuffer()]);
    const pose = new Pose(), canvas = kind ? new OffscreenCanvas(1, 1) : document.createElement('canvas');
    // Both chips receive the picture through a graphics context, and phones take
    // that away in the background. Afterwards the model sees nothing at all.
    canvas.addEventListener('webglcontextlost', () => { pose.lost = true; });
    let failed;
    const failure = new Promise((_, reject) => { failed = reject; });
    // The library starts its runtime with the settings it finds here. Without
    // this one it would load the 14 MB again for every worker.
    globalThis.Module = { instantiateWasm(imports, done) { WebAssembly.instantiate(runtime, imports).then(instance => done(instance, runtime)).catch(failed); return {}; } };
    const name = at(`vision_wasm_${kind}internal`);
    // IMAGE and not VIDEO: following a person from frame to frame loses bodies
    // that turn quickly, so every picture is looked at on its own.
    pose.landmarker = await Promise.race([failure, PoseLandmarker.createFromOptions({ wasmLoaderPath: `${name}.js`, wasmBinaryPath: `${name}.wasm` }, {
      baseOptions: { modelAssetBuffer: new Uint8Array(data), delegate: 'CPU' }, canvas, runningMode: 'IMAGE', numPoses: 2,
      minPoseDetectionConfidence: 0.3, minPosePresenceConfidence: 0.3,
    })]);
    return pose;
  }

  look(picture) {
    if (this.lost) throw new PoseError('context_lost', '計算が途中で止まりました。');
    return this.landmarker.detect(picture).landmarks.map(points => jointsOf(points, picture.width, picture.height));
  }

  /**
   * The joints of everybody in the picture, which the caller closes. The model
   * was made for one person and overlooks a second one more often than not, even
   * somebody who is larger. When it matters, whoever was found is painted over
   * and the model looks again.
   */
  detect(image, searching = false) {
    const people = distinct(this.look(image));
    return searching && people.length === 1 ? distinct([...people, ...this.look(without(people[0], image))]) : people;
  }

  /**
   * Moves the calculation to the graphics chip if that is faster and gives the
   * same joints on these pictures, which show the person who will be recorded.
   * On a page nothing else can happen while it looks at a picture. So there it
   * breathes in between and stays on the processor: the first picture on the
   * graphics chip can take many seconds, and nothing can divide them.
   */
  async tune(images, onPage = false) {
    const timed = async () => {
      const results = [];
      let spent = 0;
      for (const image of images) { results.push(this.detect(image)); await breathe(); }
      for (const image of images) {
        const start = performance.now();
        this.detect(image);
        spent += performance.now() - start;
        await breathe();
      }
      return { results, each: spent / images.length };
    };
    const safe = await timed();
    if (onPage) return { chip: 'CPU', each: safe.each };
    let fast = null;
    try {
      await this.landmarker.setOptions({ baseOptions: { delegate: 'GPU' } });
      await breathe();
      fast = await timed();
    } catch { /* no usable graphics chip */ }
    if (fast && fast.each < safe.each * 0.8 && fast.results.every((people, i) => sameJoints(safe.results[i], people))) return { chip: 'GPU', each: fast.each };
    await this.landmarker.setOptions({ baseOptions: { delegate: 'CPU' } });
    return { chip: 'CPU', each: safe.each };
  }

  close() { this.landmarker.close(); }
}

/** The same picture with a grey field where the person is. */
function without(person, image) {
  const canvas = new OffscreenCanvas(image.width, image.height), pen = canvas.getContext('2d', { alpha: false });
  const [x, y] = [0, 1].map(k => person.filter(Boolean).map(joint => joint[k])), left = Math.min(...x), top = Math.min(...y);
  const wide = Math.max(...x) - left, high = Math.max(...y) - top, edge = 0.08 * Math.hypot(wide, high); // hair, hands and shoes
  pen.drawImage(image, 0, 0);
  pen.fillStyle = '#808080';
  pen.fillRect(left - edge, top - 1.5 * edge, wide + 2 * edge, high + 2.5 * edge);
  return canvas;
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
