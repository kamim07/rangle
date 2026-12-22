/**
 * A small QR code encoder (ISO/IEC 18004): byte mode, error correction level M,
 * versions 1 to 10, so up to 213 bytes. That is all a join address needs, and
 * no address has to be handed to a third party to be drawn.
 */

// Per version: check bytes per block, then the data bytes of every block.
const BLOCKS = [null, [10, 16], [16, 28], [26, 44], [18, 32, 32], [24, 43, 43], [16, 27, 27, 27, 27], [18, 31, 31, 31, 31],
  [22, 38, 38, 39, 39], [22, 36, 36, 36, 37, 37], [26, 43, 43, 43, 43, 44]];
const ALIGNMENT = [null, [], [6, 18], [6, 22], [6, 26], [6, 30], [6, 34], [6, 22, 38], [6, 24, 42], [6, 26, 46], [6, 28, 50]];
const MASKS = [(x, y) => (x + y) % 2, (x, y) => y % 2, x => x % 3, (x, y) => (x + y) % 3, (x, y) => (Math.floor(x / 3) + Math.floor(y / 2)) % 2,
  (x, y) => x * y % 2 + x * y % 3, (x, y) => (x * y % 2 + x * y % 3) % 2, (x, y) => ((x + y) % 2 + x * y % 3) % 2];

// Arithmetic in GF(256) with the polynomial x^8 + x^4 + x^3 + x^2 + 1.
const EXP = new Uint8Array(510), LOG = new Uint8Array(256);
for (let i = 0, v = 1; i < 255; i++) {
  EXP[i] = EXP[i + 255] = v;
  LOG[v] = i;
  v = v << 1 ^ (v & 128 ? 0x11d : 0);
}
const times = (a, b) => a && b ? EXP[LOG[a] + LOG[b]] : 0;

/** The check bytes: the remainder of the data divided by (x - 1)(x - 2)(x - 4)… */
function checkBytes(data, count) {
  let divisor = [1];
  for (let i = 0; i < count; i++) {
    const next = [...divisor, 0];
    divisor.forEach((v, k) => { next[k + 1] ^= times(v, EXP[i]); });
    divisor = next;
  }
  const rest = [...data, ...new Array(count).fill(0)];
  for (let i = 0; i < data.length; i++) {
    const lead = rest[i];
    divisor.forEach((v, k) => { rest[i + k] ^= times(v, lead); });
  }
  return rest.slice(data.length);
}

const sum = rows => rows.reduce((a, b) => a + b, 0);
const countBits = version => version < 10 ? 8 : 16;

/** Header, text and padding, split into blocks and interleaved. */
function codewords(bytes, version) {
  const [check, ...sizes] = BLOCKS[version], bits = [];
  const put = (value, length) => { for (let i = length - 1; i >= 0; i--) bits.push(value >> i & 1); };
  put(4, 4);
  put(bytes.length, countBits(version));
  for (const b of bytes) put(b, 8);
  const room = sum(sizes) * 8;
  put(0, Math.min(4, room - bits.length));
  while (bits.length % 8) bits.push(0);
  for (let i = 0; bits.length < room; i++) put(i % 2 ? 0x11 : 0xec, 8);
  const data = Array.from({ length: room / 8 }, (_, i) => bits.slice(i * 8, i * 8 + 8).reduce((a, b) => a << 1 | b, 0));
  let at = 0;
  const blocks = sizes.map(size => data.slice(at, at += size)), checks = blocks.map(block => checkBytes(block, check)), out = [];
  for (let i = 0; i < Math.max(...sizes); i++) for (const block of blocks) if (i < block.length) out.push(block[i]);
  for (let i = 0; i < check; i++) for (const block of checks) out.push(block[i]);
  return out;
}

/** Appends the remainder of a polynomial division, as format and version do. */
function protect(value, length, divisor, checkLength) {
  let rest = value << checkLength;
  for (let i = length + checkLength - 1; i >= checkLength; i--) if (rest >> i & 1) rest ^= divisor << (i - checkLength);
  return value << checkLength | rest;
}

/** Everything except data and mask. Cells are 0 or 1; null is free for data. */
function frame(version) {
  const size = 17 + 4 * version, cells = Array.from({ length: size }, () => new Array(size).fill(null));
  const square = (cx, cy, radius, dark) => {
    for (let y = -radius; y <= radius; y++) {
      for (let x = -radius; x <= radius; x++) {
        if (cells[cy + y]?.[cx + x] !== undefined) cells[cy + y][cx + x] = Number(dark(Math.max(Math.abs(x), Math.abs(y))));
      }
    }
  };
  for (const [x, y] of [[3, 3], [size - 4, 3], [3, size - 4]]) square(x, y, 4, r => r !== 2 && r !== 4);
  const centres = ALIGNMENT[version], last = centres.at(-1);
  for (const y of centres) {
    for (const x of centres) if (!(x === 6 && (y === 6 || y === last) || y === 6 && x === last)) square(x, y, 2, r => r !== 1);
  }
  for (let i = 8; i < size - 8; i++) cells[6][i] = cells[i][6] = (i + 1) % 2;
  if (version >= 7) {
    const bits = protect(version, 6, 0x1f25, 12);
    for (let i = 0; i < 18; i++) {
      const a = Math.floor(i / 3), b = size - 11 + i % 3;
      cells[a][b] = cells[b][a] = bits >> i & 1;
    }
  }
  return cells;
}

/** Format information: level M (00) and the mask, written twice. */
function writeFormat(cells, mask) {
  const size = cells.length, bits = protect(mask, 5, 0x537, 10) ^ 0x5412;
  for (let i = 0; i < 15; i++) {
    const bit = bits >> i & 1;
    // Around the top left corner, stepping over the timing pattern.
    if (i < 8) cells[i < 6 ? i : i + 1][8] = bit; else cells[8][i < 9 ? 7 : 14 - i] = bit;
    if (i < 8) cells[8][size - 1 - i] = bit; else cells[size - 15 + i][8] = bit;
  }
  cells[size - 8][8] = 1;
}

/** How hard a pattern is to read; the least of eight masks is used. */
function penalty(cells) {
  const size = cells.length;
  let total = 0, dark = 0;
  const lines = [...cells, ...cells.map((_, x) => cells.map(row => row[x]))].map(row => row.join(''));
  for (const line of lines) {
    for (const [run] of line.matchAll(/0{5,}|1{5,}/g)) total += run.length - 2;
    // Look-alikes of the corner pattern next to four light cells.
    for (const pattern of ['10111010000', '00001011101']) for (let i = line.indexOf(pattern); i >= 0; i = line.indexOf(pattern, i + 1)) total += 40;
  }
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      dark += cells[y][x];
      if (x && y && sum([cells[y][x], cells[y - 1][x], cells[y][x - 1], cells[y - 1][x - 1]]) % 4 === 0) total += 3;
    }
  }
  return total + 10 * Math.floor(Math.abs(dark / size / size - 0.5) * 20);
}

/** Returns rows of 0 and 1. A fixed mask is only useful for comparisons. */
export function encodeQr(text, fixedMask = null) {
  const bytes = new TextEncoder().encode(text);
  const version = BLOCKS.findIndex((row, v) => row && 4 + countBits(v) + 8 * bytes.length <= 8 * sum(row.slice(1)));
  if (version < 0) throw new RangeError('the text is too long for a QR code of version 10');
  const free = frame(version), size = free.length, words = codewords(bytes, version);
  writeFormat(free, 0); // reserves the cells
  const draw = mask => {
    const cells = free.map(row => [...row]);
    let i = 0;
    for (let right = size - 1; right > 0; right -= 2) {
      if (right === 6) right = 5; // the vertical timing pattern
      for (let step = 0; step < size; step++) {
        for (const x of [right, right - 1]) {
          const y = (right + 1 & 2) === 0 ? size - 1 - step : step;
          if (cells[y][x] !== null) continue;
          const bit = i < words.length * 8 ? words[i >> 3] >> (7 - (i & 7)) & 1 : 0;
          cells[y][x] = bit ^ Number(MASKS[mask](x, y) === 0);
          i++;
        }
      }
    }
    writeFormat(cells, mask);
    return cells;
  };
  if (fixedMask !== null) return draw(fixedMask);
  return MASKS.map((_, mask) => draw(mask)).map(cells => ({ cells, cost: penalty(cells) })).reduce((a, b) => b.cost < a.cost ? b : a).cells;
}

/** One SVG path with the four empty cells that readers need around the code. */
export function qrPath(cells, border = 4) {
  const parts = [];
  cells.forEach((row, y) => row.forEach((dark, x) => { if (dark) parts.push(`M${x + border} ${y + border}h1v1h-1z`); }));
  return { path: parts.join(''), size: cells.length + 2 * border };
}
