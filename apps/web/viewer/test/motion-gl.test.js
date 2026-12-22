import assert from 'node:assert/strict';
import test from 'node:test';
import { FigureRenderer } from '../src/motion-gl.js';

globalThis.devicePixelRatio = 1;

/** The rows of a trail as they reach the graphics card: ten numbers for each corner. */
function rowsOf(points) {
  const renderer = new FigureRenderer(() => {}), sent = [];
  renderer.canvas = { width: 100, height: 100 };
  renderer.programs = { trail: { program: {}, names: {} } };
  renderer.gl = new Proxy({}, { get: (_, name) => name === 'bufferData' ? (_, data) => sent.push(...data) : name === name.toUpperCase() ? 1 : () => {} });
  renderer.drawTrails([{ tint: '#ffffff', points }], new Float32Array(16), [0, 0, 100, 100]);
  return Array.from({ length: sent.length / 10 }, (_, i) => sent.slice(i * 10, i * 10 + 10));
}

test('a trail is solid only between two measured points, and dashed where one was estimated', () => {
  // A point is a place, the way up to it and whether it was measured.
  const point = (x, measured) => [x, 0, 0, x, measured];
  const rows = rowsOf([point(0, true), point(1, true), point(2, false), point(3, false), point(4, true), null, point(6, true), point(7, true)]);
  const dashed = new Map();
  for (const row of rows) dashed.set(row[0], (dashed.get(row[0]) ?? false) || row[9] > 0);
  assert.deepEqual([...dashed], [[0, false], [1, true], [2, true], [3, true], [6, false]]);
});
