/** Stands in for engine-worker.js: prepared answers, and what it was asked for in the report. */
const file = async name => new Uint8Array(await (await fetch(new URL(`./${name}`, import.meta.url))).arrayBuffer());
const acts = {
  async solve(files, text) {
    const options = JSON.parse(text);
    if (options.stature === 2) return { failure: { code: 'geometry_not_found', reason: 'no_places', message: 'refused' } };
    return { file: await file('attempt.rgm'), json: JSON.stringify({ notes: ['size_unknown', 'narrow_angle', 'newer_than_this_page'], cameras: files.map((_, track) => ({ track })).filter(({ track }) => track !== 2), asked: options, sizes: files.map(one => one.length) }) };
  },
  async compare([first, second]) {
    if (first.length === second.length) return { failure: { code: 'not_comparable', reason: 'other_movement', message: 'refused' } };
    return { json: new TextDecoder().decode(await file('comparison.json')) };
  },
  async export(files, format) { return { file: new TextEncoder().encode(format) }; },
};
self.addEventListener('message', async ({ data: { type, files, text } }) => {
  const answer = await acts[type](files, text);
  self.postMessage({ asked: { type, text, files: files.length }, ...answer });
});
