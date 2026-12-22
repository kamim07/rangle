# RGM and RGK: files for one person's movement

Version 1. This text is normative. [日本語の説明](motion-format.md) explains purpose and use.

Two binary formats, free to implement:

| File | Content | Size |
| --- | --- | --- |
| **RGK** (`.rgk`) | what one camera saw: 20 joints per frame in image coordinates, with times | 104 bytes per frame |
| **RGM** (`.rgm`) | one person's movement in space: 20 joints per frame in metres | compact form about 0.5–0.9 KB per second at 2 mm; plain form 123 bytes per frame |

Neither has a field for pictures, names, places or free text. That does **not** make the content anonymous: people can be recognised by how they move. Treat both as personal data.

Three readers exist: Go (`motion`), JavaScript (`apps/web/viewer/src/motion-codec.js`) and Python (`clients/python/rgm.py`). The Python one was written from this text alone, without access to the other two. All must agree with the files in `testdata/motion` (section 7).

This text specifies reading, because every valid file must mean the same to all readers. A writer runs the same steps with an encoder; section 4 says how it must end a file.

## 1. Conventions

Integers and IEEE 754 floats are little-endian. `u8`, `u16`, `u32`, `i16` have their usual meaning. A `varint` is an unsigned LEB128 number: 7 bits per byte, least significant first, the high bit set on all bytes but the last; only the shortest spelling is valid. No permitted value needs more than 3 bytes. CRC-32 is the one of zip and PNG (polynomial `0xEDB88320` reflected, initial value and final xor `0xFFFFFFFF`).

Space is measured in metres: right-handed, **z up, floor at z = 0**. Left and right are always the person's own.

A producer places the figure so that its feet stand at about z = 0 and so that in the first frame with both hips it faces +x, that is, its left hip lies in the direction of +y from its right hip. The origin on the floor is arbitrary but fixed within a file. Readers check none of this; joints may lie below the floor.

### Joints

| | | | |
| --- | --- | --- | --- |
| 0 head (midpoint of the ears) | 5 right elbow | 10 left hip | 15 right ankle |
| 1 nose | 6 left wrist | 11 right hip | 16 left heel |
| 2 left shoulder | 7 right wrist | 12 left knee | 17 right heel |
| 3 right shoulder | 8 left hand (base of the index finger) | 13 right knee | 18 left toe |
| 4 left elbow | 9 right hand | 14 left ankle | 19 right toe |

Every joint of every frame has a state: **missing** (no position; a joint is *present* when it is not missing), **estimated** (filled in from neighbouring frames) or **measured** (seen by two or more cameras; a reflection in a mirror counts as one). A viewer must not draw estimated joints like measured ones.

### Segments and the standard body

A segment is the distance between two places. `mid(a, b)` is the midpoint of two joints.

| # | Segment | Share of height | Between |
| --- | --- | --- | --- |
| 0 | upper arm | 0.172 | shoulder – elbow, both sides |
| 1 | forearm | 0.150 | elbow – wrist, both sides |
| 2 | hand | 0.050 | wrist – hand, both sides |
| 3 | thigh | 0.245 | hip – knee, both sides |
| 4 | shank | 0.243 | knee – ankle, both sides |
| 5 | heel | 0.040 | ankle – heel, both sides |
| 6 | foot | 0.095 | ankle – toe, both sides |
| 7 | shoulders | 0.200 | left shoulder – right shoulder |
| 8 | hips | 0.115 | left hip – right hip |
| 9 | trunk | 0.288 | mid(hips) – mid(shoulders) |
| 10 | neck | 0.130 | mid(shoulders) – head |
| 11 | face | 0.060 | head – nose |

The **standard body** has the height 1.60 m, so its lengths are `share × 1.6` computed in double precision. A file marked "standard body" carries the movement on this body and therefore no body measurements of the person.

## 2. RGM, plain form

For exchange between programs and for tests. Length is exactly `20 + 123 × frames`.

| Offset | Type | Field |
| --- | --- | --- |
| 0 | 8 bytes | `RANGLEM1` |
| 8 | u16 | frames, 2–1800 |
| 10 | u8 | joints per frame, always 20 |
| 11 | u8 | flags; bit 0: standard body; other bits 0 |
| 12 | f32 | frames per second (fps), 1–240; frame i is at i / fps seconds |
| 16 | u16 | position error the producer expects for a typical measured joint, millimetres |
| 18 | u8 | cameras used |
| 19 | u8 | share of measured joints among all joints of all frames, percent, 0–100, as stated by the producer; readers do not compare it with the bits |
| 20 | i16 × 3 × 20 × frames | x, y, z in millimetres, frame by frame, joints in order |
| 20 + 120 × frames | 3 bytes × frames | bit j (least significant first) set: joint j was measured; bits 20–23 zero |

A missing joint is (−32768, −32768, −32768) with its bit clear. A joint with a position and a clear bit is estimated. Any other use of −32768 is an error.

Metres become millimetres like this: `v = |x| × 1000` in double precision; round `v` to the nearest whole number, halves up; restore the sign.

### Checks every reader makes

1. Header values and the total length are as above; at least one joint in the whole file is present.
2. For each frame and each row of the segment table (both sides where it says so) whose joints are all present, let `d` be the distance and `s` the standard length.
   - standard body: `|d − s| ≤ 0.0031`
   - otherwise: `0.3 s − 0.0301 ≤ d ≤ 2.2 s + 0.0501`

   Coordinates are the whole millimetres of the file divided by 1000. No distance between whole millimetres equals one of these limits, so the last bit of a reader's arithmetic does not matter.

A file that fails is rejected as a whole.

## 3. RGM, compact form

The form that is stored and sent. It starts with the byte `0xB6`.

| Order | Type | Field |
| --- | --- | --- |
| 1 | u8 | `0xB6` |
| 2 | u8 | flags as in the plain form |
| 3 | u8 | frames per second, 1–240; a producer resamples to a whole number first |
| 4 | u8 | step, in 1/16 mm, 1–255 |
| 5 | varint | frames, 2–1800 |
| 6 | varint | claimed error in millimetres, 0–65535 |
| 7 | u8, u8 | cameras; measured percent, 0–100 |
| 8 | u16 × 12 | segment lengths in 0.1 mm, not zero, in the order of the table; the length in metres is `value / 10000` in double precision; **only when the standard-body flag is clear** |
| 9 | bytes | body, range coded (section 4) |
| last | u32 | CRC-32 of everything before it |

A producer must decode its own output and must not release a file in which any joint has moved by more than the tolerance it promises. The reference encoder promises 2 mm for the decoded values; the rounding to whole millimetres that every reader applies afterwards can add up to 0.9 mm (half a millimetre per axis).

The body is coded outwards from the hips (section 5), so a joint can only be placed when both hips and every joint between it and the hips are present in that frame; for head and arms these include both shoulders. A producer first fills in the joints between as estimated, or drops the ones that depend on them.

A reader checks the CRC first, then decodes, then rounds the positions to millimetres and applies the checks of section 2. After rounding, the coordinates of a present joint must lie within ±32767 mm; the computed places of missing joints are not checked. It rejects a file of more than 262,144 bytes, and one that does not end as section 4 says. No valid file has fewer than 14 bytes.

## 4. Range decoder

All values are unsigned integers. Products stay below 2⁴⁸.

```
start:      size = 0xFFFFFFFF; code = 0
            4 times: code = (code << 8 | next()) mod 2^32
next():     the next body byte, or 0 after the end; count every call
normalise:  while size < 2^24: size = size << 8; code = (code << 8 | next()) mod 2^32
```

A **context** holds a probability `p` (start 32768) and a counter `n` (start 0).

```
bit(context):
    bound = floor(size × p / 65536)
    if code < bound: result = 0; size = bound;                 p = p + floor((65535 − p) × rate[n] / 65536)
    else:            result = 1; code −= bound; size −= bound; p = p − floor(p × rate[n] / 65536)
    p = clamp(p, 200, 65335)
    if n < 16: n = n + 1
    normalise

rate = 26000 18000 13500 10800 9000 7700 6700 5900 5200 4600 4100 3700 3300 3000 2800 2600 2400

even():                                   an evenly likely bit, without a context
    size = floor(size / 2)
    if code >= size: result = 1; code −= size    else: result = 0
    normalise
```

**The end.** After the last decision `next()` must have been called exactly 3 times past the end of the body, and `code` must be below 2²⁴. Everything else is an error. For given decisions exactly one body fulfils this, so nothing can be hidden behind a movement.

A writer keeps the interval `[low, low + size)` of a range coder. After the last decision it takes the smallest multiple of 2²⁴ that is not below `low` and writes it without its last three bytes, which are zero.

## 5. Body

### 5.1 States

First all states, frame by frame, joints 0–19. `before[j]` is the state of joint j in the previous frame (0 missing, 1 estimated, 2 measured), 0 for the first frame. There are two sets of three contexts, `M` and `E`.

```
if bit(M[before[j]]) = 1: missing
else if bit(E[before[j]]) = 1: estimated
else: measured
```

### 5.2 Order of the frames

```
for i = 0, 4, 8, … < frames:                 visit(i, stride 4, level 0 if i = 0 else 1)
for i = 2, 6, 10, … < frames:                visit(i, stride 2, level 2)
for i = 1, 3, 5, … < frames:                 visit(i, stride 1, level 3)
```

`visit` decodes one frame (section 5.5).

### 5.3 Prediction

`predict(i, stride)` for a series of vectors whose earlier visited members are known. The sum is formed in the listed order, starting from zero. Offsets count strides.

| Case (first that applies) | Offsets and weights |
| --- | --- |
| stride 4, i = 0 | (0, 0, 0) |
| stride 4, i = 4 | value at i − 4 |
| stride 4, otherwise | −1: 1.5, −2: −0.5 |
| i − 5s ≥ 0 and i + 5s < frames | −5: 0.01171875, −3: −0.09765625, −1: 0.5859375, 1: 0.5859375, 3: −0.09765625, 5: 0.01171875 |
| i + s < frames, i + 3s < frames, i − 3s ≥ 0 | −3: −0.0625, −1: 0.5625, 1: 0.5625, 3: −0.0625 |
| i + s < frames, i + 3s < frames | −1: 0.375, 1: 0.75, 3: −0.125 |
| i + s < frames, i − 3s ≥ 0 | −3: −0.125, −1: 0.75, 1: 0.375 |
| i + s < frames | −1: 0.5, 1: 0.5 |
| i − 3s ≥ 0 | −1: 1.5, −3: −0.5 |
| otherwise | value at i − s |

### 5.4 Numbers

Signed integers with an adaptive length. `longer[level][group][expected][0…19]` and `top[0…20]` are contexts, with levels 0–3, groups 0–4 and `expected` 0–9. Every number belongs to one of 60 slots with a memory `recent`, 0 at the start; the slots 3c + 2 of section 5.5 are not used.

```
number(level, group, slot):
    expected = min(floor((recent[slot] + 4) / 8), 9)
    length = 0
    while length < 20 and bit(longer[level][group][expected][length]) = 1: length = length + 1
    recent[slot] = floor((2 × recent[slot] + 8 × length + 1) / 3)
    if length = 0: return 0
    value = 1
    for k = length − 2 down to 0:
        value = 2 × value + (bit(top[length]) if k = length − 2 else even())
    if even() = 1: return −value
    return value
```

### 5.5 One frame

`step` is the header value divided by 16000 (metres). Two series run through the frames: the root (middle of the hips) and one unit direction per channel.

Channels, in this order:

| c | Segment | Start | End | Group |
| --- | --- | --- | --- | --- |
| 0 | hips, *across* | root | joints 10, 11 | 1 |
| 1 | trunk | root | chest | 1 |
| 2 | shoulders, *across* | chest | joints 2, 3 | 1 |
| 3 | neck | chest | 0 | 1 |
| 4 | face | 0 | 1 | 4 |
| 5, 6 | upper arm | 2; 3 | 4; 5 | 2 |
| 7, 8 | forearm | 4; 5 | 6; 7 | 3 |
| 9, 10 | hand | 6; 7 | 8; 9 | 4 |
| 11, 12 | thigh | 10; 11 | 12; 13 | 2 |
| 13, 14 | shank | 12; 13 | 14; 15 | 3 |
| 15, 16 | heel | 14; 15 | 16; 17 | 4 |
| 17, 18 | foot | 14; 15 | 18; 19 | 4 |

```
root = predict(root series)
if joints 10 and 11 are not missing:
    for k = 0, 1, 2: root[k] = root[k] + number(level, group 0, slot 57 + k) × step
store root

for each channel c with segment length L:
    start = as in the table; joints and chest of this frame as computed below
    d = unit((0, 0, 1) if i = 0 else predict(direction series c))
    if all joints involved are not missing:
        if bit(far) = 1:
            axis = min(4 × even() + 2 × even() + even(), 5)        first call has weight 4
            d = the axis floor(axis / 2) with sign + if axis is even, − if odd
        grain = step / (L × 0.5) if across, else step / L
        (e1, e2) = tangent(d)
        a = number(level, group, slot 3c) × grain
        b = number(level, group, slot 3c + 1) × grain
        d = unit(d + e1 × a + e2 × b)                              component by component, left to right
    store d
    across:      first end joint = start + d × (L × 0.5), second = start − d × (L × 0.5)
    otherwise:   end = start + d × L
```

"All joints involved" are both joints of the start and of the end; for the root and the end of channel 0 joints 10 and 11, for the chest joints 2 and 3. Positions are computed for missing joints as well, because children may need them, but only joints that are not missing get a position in the result. `far` is one context.

```
unit(v):     n = sqrt(v·v); v / n if n > 1e−9, else (0, 0, 1)
v·w:         (v0 w0 + v1 w1) + v2 w2
v × w:       (v1 w2 − v2 w1, v2 w0 − v0 w2, v0 w1 − v1 w0)
tangent(d):  k = index of the smallest |d[k]|, the lowest index on a tie; u = unit vector of axis k
             e1 = unit(d × u); e2 = d × e1
```

Decoders use IEEE 754 double precision and only `+ − × /` and square root, in the order given and without fused multiply-add. Then every decoder obtains the same bits.

## 6. RGK, one camera's joints

Length is exactly `40 + 104 × frames`.

| Offset | Type | Field |
| --- | --- | --- |
| 0 | 8 bytes | `RANGLEK1` |
| 8 | u16, u16 | width and height of the analysed image in pixels, 64–4096 each |
| 12 | u16 | frames, 15–1800 |
| 14 | u8 | joints per frame, always 20 |
| 15 | u8 | flags; bit 0: the up direction is known; other bits 0 |
| 16 | f32 × 3 | up direction in camera axes (x right, y down, z forward), length between 0.999 and 1.001; twelve zero bytes when the flag is clear |
| 28 | f32 | standard deviation of the clock's error in seconds, 0–60; it also says which clock is meant, see below |
| 32 | f64 | time of the first frame in seconds on that clock, within ±10⁹; on the camera's own clock at least 0 and below 3600 |
| 40 | 104 bytes × frames | u32 microseconds since the first frame: 0 in the first, then rising by at least 1000 each time, never above 30,000,000; then 20 × (u16 x, u16 y, u8 confidence) |

`x = u16 / 65535 × width`, `y = u16 / 65535 × height`, `confidence = u8 / 255`; x runs to the right and y down from the top left corner, and 0 and 65535 are the outer edges of the image. The image must not be mirrored. A joint was not seen exactly when its confidence is 0; its x and y are then 0 as well.

A reader rejects a file that breaks any rule of this section, including values that are not numbers.

### Which clock

| Clock error (offset 28) | The times are |
| --- | --- |
| 0 to below 1 | on a clock that all cameras share, because they compared theirs. The time of the first frame may be negative |
| exactly 1 | on no such clock: they mean nothing outside this file. A camera that knows no time writes this |
| above 1, up to 60 | what the camera's own clock showed, set by the network and never compared with another camera's. The time of the first frame is the number of seconds since the last full hour, so it lies in 0 ≤ t < 3600; all time zones that differ by whole hours write the same. The later frames may pass the end of the hour. For a phone that sets its clock automatically, 2 is honest, also after some days without a network |

**A camera that did not compare its clock must not write a value below 1.** A program that believes such times gets a movement from moments that do not belong together, and that movement looks plausible.

Nothing in the file tells the day, the hour or the year: seconds since 1970 lie outside the range of the first case, and the last case leaves only minute and second. A writer should round them to a tenth of a second.

The solver of this repository believes times with an error of up to 0.2 as they are, up to small corrections. For all others it has to be told to find the clocks by the movement (`FreeClocks`, `-free-clocks`). It then tries only the shifts between two recordings that differ from what their own clocks show by at most 3 × √(a² + b²), with a and b their clock errors: 8.5 s for two times 2. The difference of two times within the hour is taken the short way round.

## 7. Test files

All in `testdata/motion`.

| Files | Use |
| --- | --- |
| `cases.json` and the `.rgm` files beside it | typical movements, with the SHA-256 of the **plain form** that a correct reader produces |
| `edge/cases.json` | small files that each depend on one rule, with the same SHA-256 and a note on the rule |
| `edge/reject.json` | files that every reader must reject, with the reason |
| `track.rgk`, `track.json` | the same track as RGK and as text. `Time` is the start time plus microseconds / 10⁶; a joint that was not seen is all zeros |

## 8. Changes

22 December 2026: the clock error in RGK was limited to 1; values up to 60 now mean a camera's own clock. Readers of the first version refuse such files.

A new layout gets a new first byte or a new magic. Readers reject what they do not know; there are no optional extensions, so nothing can travel unnoticed in an ignored field. Bytes that decode to a plausible movement can still be chosen freely by a hostile producer: the checks limit what a file can look like, they do not prove where it came from.
