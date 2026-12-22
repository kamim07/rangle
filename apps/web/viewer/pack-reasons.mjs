import { readFile, writeFile } from 'node:fs/promises';

/**
 * Copies the sentences of the solver and of the comparison into a file that
 * browsers can import: node pack-reasons.mjs. Run it again whenever
 * testdata/motion/reasons.json or compare-reasons.json changes; a test compares them.
 */
const FOLDER = new URL('../../../testdata/motion/', import.meta.url);

/** Reasons by key as { ja, en }. The comparison is newer than the solver, so its file may not be there. */
export async function reasons(folder = FOLDER) {
  const files = await Promise.all(['reasons.json', 'compare-reasons.json'].map(name => readFile(new URL(name, folder), 'utf8').catch(error => { if (error.code === 'ENOENT' && name !== 'reasons.json') return '{}'; throw error; })));
  return Object.fromEntries(files.flatMap(text => Object.entries(JSON.parse(text))).map(([key, { ja, en }]) => [key, { ja, en }]));
}
export const asModule = rows => `/** Copied from testdata/motion by pack-reasons.mjs. Do not change it here. */\nexport const REASONS = Object.freeze(${JSON.stringify(rows, null, 2)});\n`;

if (process.argv[1] && import.meta.url === new URL(process.argv[1], 'file://').href) {
  await writeFile(new URL('src/any-reasons.js', import.meta.url), asModule(await reasons()));
}
