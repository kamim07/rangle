import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { encodePack, fragmentOf, lettersOf, LONG_LINK, MAX_MARKS, MAX_TEXT, PackError, parsePack, plain, readFile as open, readText } from '../src/any-pack.js';
import { crc32, encodeMotion, parseCompact } from '../src/motion-codec.js';
import { bytesOf, readLink } from '../src/motion-link.js';

const read = async name => new Uint8Array(await readFile(new URL(`any/${name}`, import.meta.url)));
const example = await read('example.rgm'), attempt = await read('attempt.rgm'), track = await read('person.rgk');
const marks = [{ joint: 5, frame: 64, text: 'ひじを高く' }, { joint: -1, frame: 159, text: '' }, { joint: 20, frame: 0, text: 'مرفق' }];
const files = ({ movements }) => movements.map(({ bytes }) => bytes);

test('an example, an attempt and marks come back as they were', () => {
  const pack = encodePack([example, attempt], marks), back = parsePack(pack);
  assert.deepEqual(files(back), [example, attempt]);
  assert.deepEqual(back.marks, marks);
  assert.equal(back.movements[1].motion.frames, 160);
  assert.deepEqual(parsePack(encodePack([example])).marks, []);
});

test('one movement has the same link as for motion.html, everything else one of its own', () => {
  const link = fragmentOf([example]);
  assert.deepEqual(readLink(`#${link}`), { carried: link.slice(2) }, 'motion.html reads it');
  assert.deepEqual(files(readText(`#${link}`)), [example]);
  assert.match(fragmentOf([example], marks.slice(2)), /^p=/);
  assert.match(fragmentOf([example, attempt]), /^p=/);
});

test('a link of a typical movement is short enough for a message', () => {
  // Five seconds each. The numbers are the ones that the documentation names.
  assert.equal(fragmentOf([example]).length, 1913);
  assert.equal(fragmentOf([example, attempt], marks).length, 4156);
  assert.ok(4156 < LONG_LINK);
});

test('a link is found in a message, and what a messenger does to it does no harm', () => {
  const link = `https://example.org/any/anywhere.html#${fragmentOf([example, attempt], marks)}`;
  for (const text of [link, `Look: ${link}.`, `${link}\n\nSee you`, `(${link})`, encodeURIComponent(link), `見て→ ${link}。`]) assert.deepEqual(files(readText(text)), [example, attempt], text.slice(0, 20));
  assert.equal(readText('hello'), null);
  assert.equal(readText('https://example.org/any/anywhere.html'), null);
  assert.equal(readText('#p=short'), null);
});

test('every way in which a link can be cut or changed is refused', () => {
  const text = fragmentOf([example, attempt], marks);
  for (let n = 45; n < text.length; n += 37) assert.throws(() => readText(text.slice(0, n)), PackError, `cut after ${n}`);
  const pack = encodePack([example, attempt], marks);
  for (let i = 0; i < pack.length; i += 13) {
    const other = pack.slice();
    other[i] ^= 1 << i % 8;
    assert.throws(() => parsePack(other), PackError, `byte ${i}`);
  }
});

/** A package with a right sum over whatever is in it, as somebody would write it who wants to do harm. */
function forged(change) {
  const bytes = [...encodePack([example], [])].slice(0, -4), all = Uint8Array.from(change(bytes)), sum = crc32(all);
  return Uint8Array.from([...all, ...[0, 8, 16, 24].map(k => sum >>> k & 255)]);
}
test('numbers that lie are refused before anything is made of them', () => {
  assert.equal(parsePack(forged(bytes => bytes)).movements.length, 1);
  const size = bytes => bytes.slice(4, 6);
  for (const [what, change] of Object.entries({
    'no movement': b => [...b.slice(0, 3), 0, 0], 'three movements': b => [...b.slice(0, 3), 3, ...b.slice(4)], 'another version': b => [0x52, 0x50, 2, ...b.slice(3)],
    'an endless number': b => [...b.slice(0, 3), ...new Array(5000).fill(128)], 'a movement of a gigabyte': b => [...b.slice(0, 4), 128, 128, 128, 128, 4, ...b.slice(6)],
    'a movement longer than the package': b => [...b.slice(0, 4), size(b)[0], size(b)[1] + 1, ...b.slice(6)], 'too many marks': b => [...b.slice(0, -1), MAX_MARKS + 1],
    'a joint that does not exist': b => [...b.slice(0, -1), 1, 21, 0, 0], 'a frame after the end': b => [...b.slice(0, -1), 1, 0, 151, 1, 0], 'a text that is too long': b => [...b.slice(0, -1), 1, 0, 0, ...[MAX_TEXT * 4 + 1 & 127 | 128, MAX_TEXT * 4 + 1 >> 7]],
    'a text that is no text': b => [...b.slice(0, -1), 1, 0, 0, 2, 0xc3, 0x28], 'something after the end': b => [...b, 0],
  })) assert.throws(() => parsePack(forged(change)), PackError, what);
  assert.throws(() => readText(`#p=${'A'.repeat(3e6)}`), PackError);
  assert.throws(() => open(new Uint8Array(3e6)), PackError);
});

test('text stays text: no control characters, no change of direction, no endless line', () => {
  assert.equal(plain(' a\u0000b\nc\u2028d\u202e e\u2066 '), 'a b c d e');
  assert.equal([...plain('𝕏'.repeat(500))].length, MAX_TEXT);
  assert.equal(plain('<img src=x onerror=alert(1)>'), '<img src=x onerror=alert(1)>', 'shown as it was written, never read as HTML');
  assert.equal(parsePack(encodePack([example], [{ joint: 1, frame: 1, text: 'a\u202eb' }])).marks[0].text, 'ab');
});

test('a file is known by its content, whatever its name is', () => {
  const text = value => new TextEncoder().encode(value), whole = encodeMotion(parseCompact(example));
  assert.deepEqual(open(track), { track });
  assert.deepEqual(open(text(`k=${lettersOf(track)}`)).track, track);
  assert.deepEqual(files(open(example)), [example]);
  assert.deepEqual(files(open(whole)), [whole], 'the uncompressed form too');
  assert.deepEqual(files(open(encodePack([example, attempt]))), [example, attempt]);
  assert.deepEqual(files(open(text(`https://example.org/#${fragmentOf([example, attempt], marks)}\n`))), [example, attempt]);
  for (const bad of [new Uint8Array(), text('hello'), example.slice(0, -1), Uint8Array.of(255, 216, 255, 224)]) assert.throws(() => open(bad), PackError);
});

test('letters are those of a link and hold every byte', () => {
  const all = Uint8Array.from({ length: 20000 }, (_, i) => i * 7 & 255);
  assert.match(lettersOf(all), /^[\w-]+$/);
  assert.deepEqual(bytesOf(lettersOf(all)), all);
});
