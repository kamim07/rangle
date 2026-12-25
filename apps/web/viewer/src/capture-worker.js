import { explained, Pose, proveConfined } from './capture-pose.js';

/**
 * Looks for people in pictures, away from the page, so that the page stays
 * responsive. Requests are { id, type, … }; every one is answered once.
 */
let pose;

const answers = {
  check() { return proveConfined(); },
  async open({ files }) { pose = await Pose.open('module_', files); },
  detect({ images: [image], searching }) {
    const start = performance.now(), people = pose.detect(image, searching);
    return { people, each: performance.now() - start };
  },
  tune({ images }) { return pose.tune(images); },
};

self.addEventListener('message', async ({ data }) => {
  try {
    self.postMessage({ id: data.id, value: await answers[data.type](data) });
  } catch (error) {
    const { code, message } = explained(error);
    self.postMessage({ id: data.id, failure: { code, message } });
  } finally {
    for (const image of data.images ?? []) image.close();
  }
});
