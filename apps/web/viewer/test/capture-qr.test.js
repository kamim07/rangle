import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import test from 'node:test';
import { encodeQr, qrPath } from '../src/capture-qr.js';

// Made with another encoder (qrcode 8.3.1 for Python): "rangle", version 1,
// level M, mask 2. It has padding, which the full codes below have not.
const KNOWN = `
#######..###..#######
#.....#..####.#.....#
#.###.#.##.##.#.###.#
#.###.#.#...#.#.###.#
#.###.#.##.##.#.###.#
#.....#.#.#.#.#.....#
#######.#.#.#.#######
........#..##........
#.#####.....#.#####..
##...#.##...#..#..#.#
......#.#.##.#..####.
..####...#.....####.#
###.#.##.###.#..#....
........#.######.#.##
#######...#.#.##...#.
#.....#.#######..##.#
#.###.#.#.#.#......#.
#.###.#.###.#..####..
#.###.#.#..#.#...#...
#.....#..#.....#.##..
#######.#..#.#..#..#.`.trim();
// Every version filled to its limit, where qrcode and segno 1.6.6 agree: mask,
// characters, and the SHA-256 of the rows written with 0 and 1.
const FULL = [
  [1, 14, 'e56c876e13e3269518ca526be1fa79143efd19a14e40ad04d3e8372a7094ac99'], [2, 26, 'fbd7405adfb2d7dc35fd3a892e0e180cff76be4f4c317de253406d8697962d89'],
  [3, 42, 'e1e55794dd0725a51dff539745e839dc9e4f55ea51198d7157fb3fc993ab153d'], [4, 62, '5c82c4370f53261275ca705f0001a6bb0e0909c0e48a8d456e70cd6afaf9f3ee'],
  [5, 84, 'fe3f5642de7577a7264bb67ced1c3768a444ab7c7fce3c34b33c4a62b8962ae8'], [6, 106, '4302be01cda22a6df5101701644b0da10817e3e64b34c31c905bec2481769fba'],
  [7, 122, 'ca9267b6a081a237da487834a05ee991edb1d8c201c8a7dde571d14bf0abb38a'], [0, 152, '612b08e50ed667f07cd5750d503d80782c593584be68e910a2f484fa4df0c160'],
  [1, 180, 'ad050114b5bc5a5b2c0d6519c82cab531bd7be38acb80ad02c8c63471206ebce'], [2, 213, '74902d335712625c929b0f1144daece04c3459fc30dae0bf4863bc7fee589526'],
];
const long = `https://rangle.example/demo/capture.html#join=ABCD-EFGH&${'abcdefghij0123456789'.repeat(12)}`;

test('draws the same modules as other encoders', () => {
  assert.equal(encodeQr('rangle', 2).map(row => row.map(dark => dark ? '#' : '.').join('')).join('\n'), KNOWN);
  FULL.forEach(([mask, length, sha], i) => {
    const cells = encodeQr(long.slice(0, length), mask);
    assert.equal(cells.length, 21 + 4 * i);
    assert.equal(createHash('sha256').update(cells.map(row => row.join('')).join('\n')).digest('hex'), sha, `version ${i + 1}`);
  });
});

/**
 * A reference decoder that shares no code with the encoder. It follows the
 * steps a reader takes: format, mask, zigzag, blocks, check bytes, text.
 */
function decode(cells) {
  const size = cells.length, version = (size - 17) / 4, bit = (x, y) => cells[y][x];
  const read = places => places.reduce((value, [x, y]) => value * 2 + bit(x, y), 0);
  const around = [[8, 0], [8, 1], [8, 2], [8, 3], [8, 4], [8, 5], [8, 7], [8, 8], [7, 8], [5, 8], [4, 8], [3, 8], [2, 8], [1, 8], [0, 8]].reverse();
  const beside = [...Array.from({ length: 7 }, (_, i) => [8, size - 1 - i]), ...Array.from({ length: 8 }, (_, i) => [size - 8 + i, 8])];
  const format = read(around);
  assert.equal(read(beside), format, 'both copies of the format agree');
  let valid = (format ^ 0x5412);
  for (let i = 14; i >= 10; i--) if (valid >> i & 1) valid ^= 0x537 << (i - 10);
  assert.equal(valid, 0, 'the format has a valid check');
  const level = (format ^ 0x5412) >> 13, mask = (format ^ 0x5412) >> 10 & 7;
  assert.equal(level, 0, 'level M');
  if (version >= 7) {
    const bits = Array.from({ length: 18 }, (_, i) => [size - 11 + i % 3, Math.floor(i / 3)]).reverse();
    assert.equal(read(bits) >> 12, version);
    assert.equal(read(bits.map(([x, y]) => [y, x])), read(bits));
    let rest = read(bits);
    for (let i = 17; i >= 12; i--) if (rest >> i & 1) rest ^= 0x1f25 << (i - 12);
    assert.equal(rest, 0, 'the version has a valid check');
  }
  const steps = version === 1 ? [] : [6, ...{ 2: [18], 3: [22], 4: [26], 5: [30], 6: [34], 7: [22, 38], 8: [24, 42], 9: [26, 46], 10: [28, 50] }[version]];
  const patterns = steps.flatMap(y => steps.map(x => [x, y])).filter(([x, y]) => !(x < 9 && y < 9 || x > size - 10 && y < 9 || x < 9 && y > size - 10));
  const fixed = (x, y) => x === 6 || y === 6 || x < 9 && y < 9 || x >= size - 8 && y < 9 || x < 9 && y >= size - 8 ||
    version >= 7 && (x < 6 && y >= size - 11 || y < 6 && x >= size - 11) || patterns.some(([cx, cy]) => Math.abs(x - cx) < 3 && Math.abs(y - cy) < 3);
  const flips = [(i, j) => (i + j) % 2 === 0, i => i % 2 === 0, (i, j) => j % 3 === 0, (i, j) => (i + j) % 3 === 0, (i, j) => ((i >> 1) + Math.floor(j / 3)) % 2 === 0,
    (i, j) => (i * j) % 2 + (i * j) % 3 === 0, (i, j) => ((i * j) % 2 + (i * j) % 3) % 2 === 0, (i, j) => ((i + j) % 2 + (i * j) % 3) % 2 === 0][mask];
  const bits = [];
  const columns = [];
  for (let x = size - 1; x > 0; x -= 2) { if (x === 6) x--; columns.push(x); }
  columns.forEach((x, k) => {
    for (let n = 0; n < size; n++) {
      const y = k % 2 ? n : size - 1 - n;
      for (const at of [x, x - 1]) if (!fixed(at, y)) bits.push(bit(at, y) ^ flips(y, at));
    }
  });
  const words = Array.from({ length: bits.length >> 3 }, (_, i) => parseInt(bits.slice(i * 8, i * 8 + 8).join(''), 2));
  const [check, short, small, large] = [null, [10, 1, 16, 0], [16, 1, 28, 0], [26, 1, 44, 0], [18, 2, 32, 0], [24, 2, 43, 0], [16, 4, 27, 0], [18, 4, 31, 0], [22, 2, 38, 2], [22, 3, 36, 2], [26, 4, 43, 1]][version];
  const blocks = Array.from({ length: short + large }, (_, i) => ({ size: small + (i >= short), data: [], check: [] }));
  let at = 0;
  for (let i = 0; i <= small; i++) for (const block of blocks) if (i < block.size) block.data.push(words[at++]);
  for (let i = 0; i < check; i++) for (const block of blocks) block.check.push(words[at++]);
  // Every block is a multiple of the generator, so it vanishes at its roots.
  const multiply = (a, b) => { let out = 0; for (; b; b >>= 1) { if (b & 1) out ^= a; a = a << 1 ^ (a & 128 ? 285 : 0); } return out; };
  for (const block of blocks) {
    for (let i = 0, root = 1; i < check; i++, root = multiply(root, 2)) assert.equal([...block.data, ...block.check].reduce((sum, v) => multiply(sum, root) ^ v, 0), 0, 'check bytes');
  }
  const stream = blocks.flatMap(block => block.data).map(v => v.toString(2).padStart(8, '0')).join('');
  assert.equal(stream.slice(0, 4), '0100', 'byte mode');
  const wide = version < 10 ? 8 : 16, length = parseInt(stream.slice(4, 4 + wide), 2);
  return { version, text: new TextDecoder().decode(Uint8Array.from({ length }, (_, i) => parseInt(stream.slice(4 + wide + 8 * i, 12 + wide + 8 * i), 2))) };
}

test('a decoder that follows the standard reads every version', () => {
  assert.equal(decode(KNOWN.split('\n').map(row => [...row].map(c => Number(c === '#')))).text, 'rangle', 'the decoder itself is right');
  const versions = new Set();
  for (let length = 1; length <= 213; length += 4) {
    const text = long.slice(0, length), got = decode(encodeQr(text));
    assert.equal(got.text, text);
    versions.add(got.version);
  }
  assert.deepEqual([...versions].sort((a, b) => a - b), [1, 2, 3, 4, 5, 6, 7, 8, 9, 10]);
  for (let mask = 0; mask < 8; mask++) assert.equal(decode(encodeQr('https://例え.jp/#join=ABCD-EFGH', mask)).text, 'https://例え.jp/#join=ABCD-EFGH');
});

test('refuses what does not fit', () => {
  assert.equal(encodeQr('x'.repeat(213)).length, 57);
  assert.throws(() => encodeQr('x'.repeat(214)), RangeError);
});

test('leaves the empty border that readers need', () => {
  const { path, size } = qrPath([[1, 0], [0, 1]]);
  assert.equal(size, 10);
  assert.equal(path, 'M4 4h1v1h-1zM5 5h1v1h-1z');
});
