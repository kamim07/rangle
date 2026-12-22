import { Pose, PoseError } from './capture-pose.js';

/**
 * Looks for people in pictures, away from the page, so that the page stays
 * responsive. Requests are { id, type, … }; every one is answered once.
 */
let pose;

const answers = {
  async open({ model }) { pose = await Pose.open('module', model); },
  detect({ images: [image] }) {
    const start = performance.now(), people = pose.detect(image);
    return { people, each: performance.now() - start };
  },
  tune({ images }) { return pose.tune(images); },
};

self.addEventListener('message', async ({ data }) => {
  try {
    self.postMessage({ id: data.id, value: await answers[data.type](data) });
  } catch (error) {
    self.postMessage({ id: data.id, failure: { code: error instanceof PoseError ? error.code : 'failed', message: error.message } });
  } finally {
    for (const image of data.images ?? []) image.close();
  }
});
