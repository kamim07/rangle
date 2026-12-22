/**
 * The solver, away from the page: package motion compiled to WebAssembly
 * (cmd/rangle-motion-web). A request is { type, files, text }, the answer is
 * { file, json } or { failure }. engine.js sends one request at a time.
 */
const at = name => new URL(`./engine/${name}`, import.meta.url);
const fail = (code, error) => ({ failure: { code, reason: code, message: String(error?.message ?? error) } });

async function start() {
  const response = await fetch(at('engine.wasm'));
  if (!response.ok) throw new Error(`engine.wasm answered ${response.status}`);
  await import('./engine/wasm_exec.js');
  const go = new globalThis.Go();
  // The memory of WebAssembly never shrinks, so Go collects earlier than on a server. Recordings
  // that do not fit together took 780 MB without this, and 300 MB with it.
  go.env = { GOGC: '40' };
  // Some file servers do not know what .wasm is, and browsers compile while loading only what is named correctly.
  const known = /^application\/wasm\b/.test(response.headers.get('Content-Type'));
  const { instance } = known ? await WebAssembly.instantiateStreaming(response, go.importObject) : await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
  void go.run(instance);
}

const started = start().then(() => null, error => fail('engine_missing', error));

self.addEventListener('message', async ({ data: { type, files, text } }) => {
  let answer = await started;
  if (!answer) try {
    const run = globalThis.rangleMotion[type];
    // Nothing comes back from a program that has ended in the middle of its work.
    answer = run ? run(files, text) ?? fail('engine_failed', 'the solver stopped') : fail('not_available', type);
    if (typeof answer.failure === 'string') answer = { failure: JSON.parse(answer.failure) };
  } catch (error) { answer = fail('engine_failed', error); }
  self.postMessage(answer, answer.file ? [answer.file.buffer] : []);
});
