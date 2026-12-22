#!/usr/bin/env python3
"""Read and write RGM and RGK, two file formats for one person's movement.

RGM holds a movement in space: 20 joints per frame in metres, right-handed,
z up, floor at z = 0. RGK holds what one camera saw: 20 joints per frame in
image coordinates. "Section" below means a section of docs/motion-format.en.md.

This reader was written from that text alone, without looking at the Go and
JavaScript ones, to find out whether the text is sufficient.

    import rgm

    motion = rgm.read_motion(open("jump.rgm", "rb").read())
    motion.fps                          frames per second
    motion.positions[0][5]              [x, y, z] of joint 5, None if missing
    motion.states[0][5]                 State.MISSING, ESTIMATED or MEASURED
    motion.path("left_knee")            one joint through all frames
    rgm.JOINTS                          the names of the 20 joints, in order

An array for numpy, frames x 20 x 3, with NaN for the missing joints:

    gap = [float("nan")] * 3
    numpy.array([[p or gap for p in frame] for frame in motion.positions])

Command line:

    python3 rgm.py file.rgm             one line about the file
    python3 rgm.py --csv file.rgm       a table with every joint of every frame

Needs Python 3.10 or later and nothing else.
"""

import argparse
import csv
import io
import math
import os
import struct
import sys
import zlib
from dataclasses import dataclass
from enum import IntEnum

__all__ = [
    "JOINTS", "State", "Motion", "Track", "MotionError",
    "read_motion", "write_plain", "read_track", "write_track",
]


# ---------------------------------------------------------------------------
# What a file contains

JOINTS = (
    "head", "nose",
    "left_shoulder", "right_shoulder",
    "left_elbow", "right_elbow",
    "left_wrist", "right_wrist",
    "left_hand", "right_hand",
    "left_hip", "right_hip",
    "left_knee", "right_knee",
    "left_ankle", "right_ankle",
    "left_heel", "right_heel",
    "left_toe", "right_toe",
)


class MotionError(ValueError):
    """The bytes are not a valid file, or no valid file can hold the content."""


class State(IntEnum):
    """What is known about one joint in one frame."""

    MISSING = 0      # no position
    ESTIMATED = 1    # filled in from neighbouring frames
    MEASURED = 2     # seen by two or more cameras


@dataclass
class Motion:
    """One person's movement in space (RGM)."""

    fps: float
    positions: list[list[list[float] | None]]
    """positions[frame][joint] is [x, y, z] in metres, or None if missing."""
    states: list[list[State]]
    """states[frame][joint]"""
    standard_body: bool
    """The movement is shown on the standard body, not on the person's own."""
    claimed_error_mm: int
    """The typical position error the producer claims, in millimetres."""
    cameras: int
    measured_percent: int
    """Share of measured joints as the producer states it, 0 to 100."""

    @property
    def times(self) -> list[float]:
        """The time of every frame in seconds, starting at 0."""
        return [i / self.fps for i in range(len(self.positions))]

    def path(self, joint: str) -> list[list[float] | None]:
        """One joint through all frames, for example path("left_knee")."""
        index = JOINTS.index(joint)
        return [frame[index] for frame in self.positions]


@dataclass
class Track:
    """What one camera saw (RGK)."""

    width: int
    height: int
    """Size of the analysed image in pixels."""
    start_time: float
    """Time of the first frame in seconds, on the clock that clock_uncertainty
    speaks of."""
    clock_uncertainty: float
    """Standard deviation of the error of the clock in seconds. Up to 1 it is a
    clock that the cameras share after comparing theirs; at exactly 1 the times
    mean nothing outside this track. Above 1 it is the camera's own clock, and
    start_time counts from the last full hour."""
    up: list[float] | None
    """Up as a unit vector in camera axes (x right, y down, z forward)."""
    times: list[float]
    """times[frame] in seconds since the first frame."""
    joints: list[list[list[float] | None]]
    """joints[frame][joint] is [x, y, confidence], x and y in pixels and the
    confidence from 0 to 1, or None if the joint was not seen."""

    def path(self, joint: str) -> list[list[float] | None]:
        """One joint through all frames, for example path("left_knee")."""
        index = JOINTS.index(joint)
        return [frame[index] for frame in self.joints]


# ---------------------------------------------------------------------------
# The body: segments and how they hang together (sections 1 and 5.5)

# Two places are not joints: the root (middle of the hips) and the chest
# (middle of the shoulders). They follow the 20 joints in lists of places.
_ROOT, _CHEST = 20, 21
_MIDDLES = {_ROOT: (10, 11), _CHEST: (2, 3)}

# Share of the body height, in the order of the segment table.
_SHARES = (
    0.172,  # 0 upper arm
    0.150,  # 1 forearm
    0.050,  # 2 hand
    0.245,  # 3 thigh
    0.243,  # 4 shank
    0.040,  # 5 heel
    0.095,  # 6 foot
    0.200,  # 7 shoulders
    0.115,  # 8 hips
    0.288,  # 9 trunk
    0.130,  # 10 neck
    0.060,  # 11 face
)
_STANDARD_LENGTHS = tuple(share * 1.6 for share in _SHARES)


@dataclass
class _Channel:
    """One segment of the figure: it leads from a known place to new ones."""

    segment: int             # row of the segment table
    start: int
    ends: tuple[int, ...]    # two ends: the segment lies across its start
    group: int

    def __post_init__(self):
        self.across = len(self.ends) == 2
        places = (self.start, *self.ends)
        # All joints involved, those of the start and those of the end.
        self.joints = sorted({j for p in places for j in _MIDDLES.get(p, (p,))})


_CHANNELS = (
    _Channel(8, _ROOT, (10, 11), 1),
    _Channel(9, _ROOT, (_CHEST,), 1),
    _Channel(7, _CHEST, (2, 3), 1),
    _Channel(10, _CHEST, (0,), 1),
    _Channel(11, 0, (1,), 4),
    _Channel(0, 2, (4,), 2), _Channel(0, 3, (5,), 2),
    _Channel(1, 4, (6,), 3), _Channel(1, 5, (7,), 3),
    _Channel(2, 6, (8,), 4), _Channel(2, 7, (9,), 4),
    _Channel(3, 10, (12,), 2), _Channel(3, 11, (13,), 2),
    _Channel(4, 12, (14,), 3), _Channel(4, 13, (15,), 3),
    _Channel(5, 14, (16,), 4), _Channel(5, 15, (17,), 4),
    _Channel(6, 14, (18,), 4), _Channel(6, 15, (19,), 4),
)


# ---------------------------------------------------------------------------
# Vectors (section 5.5). The order of the operations is part of the format.

def _dot(v, w):
    return (v[0] * w[0] + v[1] * w[1]) + v[2] * w[2]


def _cross(v, w):
    return (
        v[1] * w[2] - v[2] * w[1],
        v[2] * w[0] - v[0] * w[2],
        v[0] * w[1] - v[1] * w[0],
    )


def _unit(v):
    n = math.sqrt(_dot(v, v))
    if n > 1e-9:
        return (v[0] / n, v[1] / n, v[2] / n)
    return (0.0, 0.0, 1.0)


def _axis(k, sign=1.0):
    return tuple(sign if i == k else 0.0 for i in range(3))


def _tangent(d):
    """Two directions at right angles to d and to each other."""
    k = min(range(3), key=lambda i: abs(d[i]))    # the first one on a tie
    e1 = _unit(_cross(d, _axis(k)))
    return e1, _cross(d, e1)


# ---------------------------------------------------------------------------
# RGM

# The longest plain form has 221,420 bytes.
_LONGEST_FILE = 256 * 1024


def read_motion(data: bytes) -> Motion:
    """Reads an RGM file, plain or compact. Raises MotionError if invalid."""
    _require(len(data) <= _LONGEST_FILE, "the file is too long")
    if data[:8] == _PLAIN_MAGIC:
        return _read_plain(data)
    if data[:1] == _COMPACT_MAGIC:
        # Rounding to millimetres and the checks are those of the plain form.
        return _read_plain(_pack_plain(_decode_compact(data)))
    raise MotionError("not an RGM file: unknown first bytes")


def write_plain(motion: Motion) -> bytes:
    """Returns the plain form. Raises MotionError if readers would reject it."""
    data = _pack_plain(motion)
    _read_plain(data)
    return data


def _require(condition, message):
    if not condition:
        raise MotionError(message)


# ---------------------------------------------------------------------------
# RGM, plain form (section 2)

_PLAIN_MAGIC = b"RANGLEM1"
_PLAIN_HEADER = struct.Struct("<8sHBBfHBB")
_NO_POSITION = (-32768, -32768, -32768)
_STATES = tuple(State)


def _read_plain(data):
    _require(len(data) >= _PLAIN_HEADER.size, "the header is cut off")
    (_, frames, joints, flags, fps, error_mm, cameras, percent
     ) = _PLAIN_HEADER.unpack_from(data)
    _require(2 <= frames <= 1800, f"{frames} frames, not 2 to 1800")
    _require(joints == 20, f"{joints} joints per frame, not 20")
    _require(flags <= 1, f"unknown flags {flags:#04x}")
    _require(1 <= fps <= 240, f"{fps} frames per second, not 1 to 240")
    _require(percent <= 100, f"{percent} percent measured")
    _require(len(data) == 20 + 123 * frames,
             f"{len(data)} bytes, not the {20 + 123 * frames} of {frames} frames")

    values = struct.unpack_from(f"<{60 * frames}h", data, 20)
    positions, states = [], []
    for i in range(frames):
        at = 20 + 120 * frames + 3 * i
        measured = int.from_bytes(data[at:at + 3], "little")
        _require(measured < 1 << 20, f"frame {i}: bits 20 to 23 are not zero")
        row, row_states = [], []
        for j in range(20):
            at = 60 * i + 3 * j
            millimetres = values[at:at + 3]
            bit = measured >> j & 1
            if -32768 in millimetres:
                if millimetres != _NO_POSITION or bit:
                    raise MotionError(
                        f"frame {i}, {JOINTS[j]}: -32768 beside a position")
                row.append(None)
                row_states.append(State.MISSING)
            else:
                row.append([v / 1000 for v in millimetres])
                row_states.append(State.MEASURED if bit else State.ESTIMATED)
        _check_segments(i, row, flags == 1)
        positions.append(row)
        states.append(row_states)
    _require(any(any(row) for row in positions), "no joint is present")

    return Motion(fps, positions, states, flags == 1, error_mm, cameras, percent)


def _check_segments(i, row, standard_body):
    """Every segment whose joints are all present must have a likely length."""
    def place(p):
        if p not in _MIDDLES:
            return row[p]
        a, b = (row[j] for j in _MIDDLES[p])
        return [(a[k] + b[k]) / 2 for k in range(3)]

    for channel in _CHANNELS:
        if any(row[j] is None for j in channel.joints):
            continue
        if channel.across:
            a, b = (row[j] for j in channel.ends)
        else:
            a, b = place(channel.start), place(channel.ends[0])
        v = [a[k] - b[k] for k in range(3)]
        d = math.sqrt(_dot(v, v))
        s = _STANDARD_LENGTHS[channel.segment]
        # No distance between whole millimetres equals one of these limits, so
        # every reader decides alike.
        if standard_body:
            likely = abs(d - s) <= 0.0031
        else:
            likely = 0.3 * s - 0.0301 <= d <= 2.2 * s + 0.0501
        if not likely:
            names = ", ".join(JOINTS[j] for j in channel.joints)
            raise MotionError(
                f"frame {i}: {d:.3f} m between {names}, usual are {s:.3f} m")


def _pack_plain(motion):
    """The plain form without the checks that readers make."""
    frames = len(motion.positions)
    _require(len(motion.states) == frames, "positions and states differ in length")
    try:
        parts = [_PLAIN_HEADER.pack(
            _PLAIN_MAGIC, frames, 20, 1 if motion.standard_body else 0,
            motion.fps, motion.claimed_error_mm, motion.cameras,
            motion.measured_percent)]
    except (struct.error, OverflowError, TypeError) as error:
        raise MotionError(f"the header cannot be written: {error}") from error

    masks = []
    for i, (row, row_states) in enumerate(zip(motion.positions, motion.states)):
        _require(len(row) == len(row_states) == 20, f"frame {i}: not 20 joints")
        measured = 0
        for j, (position, state) in enumerate(zip(row, row_states)):
            _require(state in _STATES, f"frame {i}, {JOINTS[j]}: state {state}")
            _require((position is None) == (state == State.MISSING),
                     f"frame {i}, {JOINTS[j]}: position and state disagree")
            if position is None:
                millimetres = _NO_POSITION
            else:
                _require(len(position) == 3, f"frame {i}, {JOINTS[j]}: not x, y, z")
                millimetres = [_to_millimetres(v) for v in position]
            parts.append(struct.pack("<3h", *millimetres))
            if state == State.MEASURED:
                measured |= 1 << j
        masks.append(measured.to_bytes(3, "little"))
    return b"".join(parts + masks)


def _to_millimetres(metres):
    """Rounds half away from zero."""
    size = abs(metres * 1000)
    if not size < 32767.5:    # also true for NaN
        raise MotionError(f"coordinate {metres} m is beyond 32.767 m")
    whole = math.floor(size)
    if size - whole >= 0.5:
        whole += 1
    return whole if metres > 0 else -whole


# ---------------------------------------------------------------------------
# RGM, compact form (section 3)

_COMPACT_MAGIC = b"\xb6"


def _decode_compact(data):
    """Returns the Motion before rounding to millimetres."""
    content, checksum = data[:-4], data[-4:]
    _require(content and zlib.crc32(content) == int.from_bytes(checksum, "little"),
             "the CRC-32 does not match, the file is damaged")

    stream = io.BytesIO(content)
    _, flags, fps, step = _take(stream, 4)
    frames = _take_varint(stream)
    error_mm = _take_varint(stream)
    cameras, percent = _take(stream, 2)
    _require(flags <= 1, f"unknown flags {flags:#04x}")
    _require(1 <= fps <= 240, f"{fps} frames per second, not 1 to 240")
    _require(step >= 1, "the step is zero")
    _require(2 <= frames <= 1800, f"{frames} frames, not 2 to 1800")
    _require(error_mm <= 65535, f"claimed error of {error_mm} mm")
    _require(percent <= 100, f"{percent} percent measured")
    if flags == 1:
        lengths = _STANDARD_LENGTHS
    else:
        tenths = struct.unpack("<12H", _take(stream, 24))
        _require(all(tenths), "a segment has the length zero")
        lengths = [t / 10000 for t in tenths]

    coder = _RangeDecoder(stream.read())
    states = _decode_states(coder, frames)
    positions = _decode_positions(coder, states, step / 16000, lengths)
    coder.finish()
    for row, row_states in zip(positions, states):
        for j, state in enumerate(row_states):
            if state == State.MISSING:
                row[j] = None
    return Motion(fps, positions, states, flags == 1, error_mm, cameras, percent)


def _take(stream, count):
    chunk = stream.read(count)
    _require(len(chunk) == count, "the header is cut off")
    return chunk


def _take_varint(stream):
    """An unsigned LEB128 number of at most 4 bytes in its shortest spelling."""
    value = 0
    for shift in range(0, 28, 7):
        byte = _take(stream, 1)[0]
        value |= (byte & 0x7F) << shift
        if byte < 0x80:
            _require(byte or shift == 0, "a varint is longer than necessary")
            return value
    raise MotionError("a varint has more than 4 bytes")


# ---------------------------------------------------------------------------
# Range decoder (section 4)

_RATE = (26000, 18000, 13500, 10800, 9000, 7700, 6700, 5900, 5200,
         4600, 4100, 3700, 3300, 3000, 2800, 2600, 2400)


def _contexts(count):
    """Fresh contexts, each a list of the probability p and the counter n."""
    return [[32768, 0] for _ in range(count)]


class _RangeDecoder:
    """Turns the body into a series of binary decisions."""

    def __init__(self, body):
        self._body = body
        self._calls = 0    # of _next, also those after the end of the body
        self._size = 0xFFFFFFFF
        self._code = 0
        for _ in range(4):
            self._code = self._code << 8 | self._next()

    def _next(self):
        at = self._calls
        self._calls += 1
        if at < len(self._body):
            return self._body[at]
        if at >= len(self._body) + 3:
            raise MotionError("the body ends too early")
        return 0

    def _normalise(self):
        while self._size < 1 << 24:
            self._size <<= 8
            self._code = (self._code << 8 | self._next()) & 0xFFFFFFFF

    def bit(self, context):
        """A bit whose probability the context has learnt from earlier bits."""
        p, n = context
        bound = self._size * p >> 16
        if self._code < bound:
            result = 0
            self._size = bound
            p += (65535 - p) * _RATE[n] >> 16
        else:
            result = 1
            self._code -= bound
            self._size -= bound
            p -= p * _RATE[n] >> 16
        context[0] = min(max(p, 200), 65335)
        context[1] = min(n + 1, 16)
        self._normalise()
        return result

    def even(self):
        """A bit that is 0 or 1 with the same probability."""
        self._size >>= 1
        result = 0
        if self._code >= self._size:
            result = 1
            self._code -= self._size
        self._normalise()
        return result

    def finish(self):
        """Checks for the one proper ending, which leaves no room for more."""
        _require(self._calls == len(self._body) + 3 and self._code < 1 << 24,
                 "the body has another ending")


# ---------------------------------------------------------------------------
# Body of the compact form (section 5)

def _decode_states(coder, frames):
    """Section 5.1: states[frame][joint]."""
    missing, estimated = _contexts(3), _contexts(3)
    states = []
    before = [State.MISSING] * 20
    for _ in range(frames):
        row = []
        for state in before:
            if coder.bit(missing[state]):
                row.append(State.MISSING)
            elif coder.bit(estimated[state]):
                row.append(State.ESTIMATED)
            else:
                row.append(State.MEASURED)
        states.append(row)
        before = row
    return states


def _visits(frames):
    """Section 5.2: frame, stride and level in the order of decoding."""
    for i in range(0, frames, 4):
        yield i, 4, 0 if i == 0 else 1
    for i in range(2, frames, 4):
        yield i, 2, 2
    for i in range(1, frames, 2):
        yield i, 1, 3


def _predict(series, i, s):
    """Section 5.3: what frame i should be, from known frames s apart."""
    frames = len(series)
    if s == 4 and i == 0:
        return (0.0, 0.0, 0.0)
    if s == 4 and i == 4:
        return series[0]
    if s == 4:
        terms = (-1, 1.5), (-2, -0.5)
    elif i - 5 * s >= 0 and i + 5 * s < frames:
        terms = ((-5, 0.01171875), (-3, -0.09765625), (-1, 0.5859375),
                 (1, 0.5859375), (3, -0.09765625), (5, 0.01171875))
    elif i + 3 * s < frames and i - 3 * s >= 0:
        terms = (-3, -0.0625), (-1, 0.5625), (1, 0.5625), (3, -0.0625)
    elif i + 3 * s < frames:
        terms = (-1, 0.375), (1, 0.75), (3, -0.125)
    elif i + s < frames and i - 3 * s >= 0:
        terms = (-3, -0.125), (-1, 0.75), (1, 0.375)
    elif i + s < frames:
        terms = (-1, 0.5), (1, 0.5)
    elif i - 3 * s >= 0:
        terms = (-1, 1.5), (-3, -0.5)
    else:
        return series[i - s]

    x = y = z = 0.0
    for offset, weight in terms:
        v = series[i + offset * s]
        x += weight * v[0]
        y += weight * v[1]
        z += weight * v[2]
    return (x, y, z)


class _NumberDecoder:
    """Section 5.4: signed integers with an adaptive length."""

    def __init__(self, coder):
        self._coder = coder
        self._size = [[[_contexts(20) for _ in range(10)]    # expected length
                       for _ in range(5)]                    # group
                      for _ in range(4)]                     # level
        self._top = _contexts(21)
        self._recent = [0] * 60                              # one per slot

    def read(self, level, group, slot):
        bit, even = self._coder.bit, self._coder.even
        recent = self._recent[slot]
        size = self._size[level][group][min((recent + 4) // 8, 9)]
        length = 0
        while length < 20 and bit(size[length]):
            length += 1
        self._recent[slot] = (2 * recent + 8 * length + 1) // 3
        if length == 0:
            return 0
        value = 1
        if length >= 2:
            value = 2 * value + bit(self._top[length])
        for _ in range(length - 2):
            value = 2 * value + even()
        return -value if even() else value


def _decode_positions(coder, states, step, lengths):
    """Section 5.5: positions[frame][joint] in metres, also of missing joints."""
    frames = len(states)
    numbers = _NumberDecoder(coder)
    far = _contexts(1)[0]
    roots = [None] * frames
    directions = [[None] * frames for _ in _CHANNELS]
    positions = [None] * frames

    for i, stride, level in _visits(frames):
        present = [state != State.MISSING for state in states[i]]
        places = [None] * 22    # the joints, the root and the chest

        root = _predict(roots, i, stride)
        if present[10] and present[11]:
            root = tuple([root[k] + numbers.read(level, 0, 57 + k) * step
                          for k in range(3)])
        roots[i] = places[_ROOT] = root

        for c, channel in enumerate(_CHANNELS):
            reach = lengths[channel.segment]
            if channel.across:
                reach = reach * 0.5
            d = _unit((0.0, 0.0, 1.0) if i == 0
                      else _predict(directions[c], i, stride))
            if all([present[j] for j in channel.joints]):
                if coder.bit(far):
                    axis = min(4 * coder.even() + 2 * coder.even() + coder.even(), 5)
                    d = _axis(axis // 2, -1.0 if axis % 2 else 1.0)
                grain = step / reach
                e1, e2 = _tangent(d)
                a = numbers.read(level, channel.group, 3 * c) * grain
                b = numbers.read(level, channel.group, 3 * c + 1) * grain
                d = _unit([d[k] + e1[k] * a + e2[k] * b for k in range(3)])
            directions[c][i] = d

            start = places[channel.start]
            places[channel.ends[0]] = [start[k] + d[k] * reach for k in range(3)]
            if channel.across:
                places[channel.ends[1]] = [start[k] - d[k] * reach for k in range(3)]

        positions[i] = places[:20]
    return positions


# ---------------------------------------------------------------------------
# RGK (section 6)

_TRACK_MAGIC = b"RANGLEK1"
_TRACK_HEADER = struct.Struct("<8sHHHBB3ffd")
_TRACK_FRAME = struct.Struct("<I" + "HHB" * 20)


def read_track(data: bytes) -> Track:
    """Reads an RGK file. Raises MotionError if it is invalid."""
    _require(data[:8] == _TRACK_MAGIC, "not an RGK file: unknown first bytes")
    _require(len(data) >= _TRACK_HEADER.size, "the header is cut off")
    (_, width, height, frames, joints, flags, up_x, up_y, up_z, uncertainty,
     start_time) = _TRACK_HEADER.unpack_from(data)
    _require(64 <= width <= 4096 and 64 <= height <= 4096,
             f"image of {width} x {height} pixels, not 64 to 4096")
    _require(15 <= frames <= 1800, f"{frames} frames, not 15 to 1800")
    _require(joints == 20, f"{joints} joints per frame, not 20")
    _require(flags <= 1, f"unknown flags {flags:#04x}")
    up = [up_x, up_y, up_z]
    if flags == 1:
        _require(abs(math.sqrt(_dot(up, up)) - 1) <= 0.001,
                 "the up direction is not a unit vector")
    else:
        _require(up == [0, 0, 0], "an up direction is given but not flagged")
        up = None
    _require(0 <= uncertainty <= 60, f"clock uncertainty of {uncertainty} s")
    _require(abs(start_time) <= 1e9,
             f"first frame at {start_time} s, which may be a calendar time")
    _require(uncertainty <= 1 or 0 <= start_time < 3600,
             f"first frame at {start_time} s of the camera's own clock, "
             "which tells more than minute and second")
    _require(len(data) == 40 + 104 * frames,
             f"{len(data)} bytes, not the {40 + 104 * frames} of {frames} frames")

    times, rows = [], []
    before = None
    for i in range(frames):
        microseconds, *values = _TRACK_FRAME.unpack_from(data, 40 + 104 * i)
        if i == 0:
            _require(microseconds == 0, "the first frame is not at time 0")
        else:
            _require(microseconds >= before + 1000,
                     f"frame {i} is less than 1 ms after the one before")
        _require(microseconds <= 30_000_000, f"frame {i} is later than 30 s")
        before = microseconds
        times.append(microseconds / 1_000_000)
        row = []
        for j in range(0, 60, 3):
            x, y, confidence = values[j:j + 3]
            if confidence:
                row.append([x / 65535 * width, y / 65535 * height, confidence / 255])
            else:
                _require(not (x or y),
                         f"frame {i}: a joint that was not seen has a place")
                row.append(None)
        rows.append(row)
    return Track(width, height, start_time, uncertainty, up, times, rows)


def write_track(track: Track) -> bytes:
    """Returns the RGK file. Raises MotionError if readers would reject it."""
    frames = len(track.joints)
    _require(len(track.times) == frames, "times and joints differ in length")
    try:
        parts = [_TRACK_HEADER.pack(
            _TRACK_MAGIC, track.width, track.height, frames, 20,
            0 if track.up is None else 1, *(track.up or (0, 0, 0)),
            track.clock_uncertainty, track.start_time)]
    except (struct.error, OverflowError, TypeError) as error:
        raise MotionError(f"the header cannot be written: {error}") from error
    for i, (time, row) in enumerate(zip(track.times, track.joints)):
        _require(len(row) == 20, f"frame {i}: not 20 joints")
        values = [_to_steps(time, 30, 30_000_000)]
        for joint in row:
            if joint is None:
                values += (0, 0, 0)
            else:
                _require(len(joint) == 3, f"frame {i}: not x, y, confidence")
                values += (_to_steps(joint[0], track.width, 65535),
                           _to_steps(joint[1], track.height, 65535),
                           _to_steps(joint[2], 1, 255))
        parts.append(_TRACK_FRAME.pack(*values))
    data = b"".join(parts)
    read_track(data)
    return data


def _to_steps(value, limit, steps):
    """The nearest of the whole numbers 0 to steps for a value of 0 to limit."""
    _require(0 <= value <= limit, f"{value} is not between 0 and {limit}")
    return math.floor(value / limit * steps + 0.5)


# ---------------------------------------------------------------------------
# Command line

def _summary(motion):
    frames = len(motion.positions)
    return ", ".join((
        f"{frames} frames at {motion.fps:g} per second ({motion.times[-1]:.2f} s)",
        "standard body" if motion.standard_body else "own body lengths",
        f"{motion.cameras} cameras",
        f"claimed error {motion.claimed_error_mm} mm",
        f"{motion.measured_percent} % measured",
    ))


def _write_csv(motion, file):
    table = csv.writer(file, lineterminator="\n")
    table.writerow(["time"] + [f"{joint}_{column}" for joint in JOINTS
                               for column in ("x", "y", "z", "state")])
    for time, row, states in zip(motion.times, motion.positions, motion.states):
        cells = [f"{time:.6f}"]
        for position, state in zip(row, states):
            cells += [f"{v:.3f}" for v in position] if position else ["", "", ""]
            cells.append(state.name.lower())
        table.writerow(cells)


def main(arguments=None) -> int:
    parser = argparse.ArgumentParser(description="Shows what an RGM file contains.")
    parser.add_argument("file", help="an RGM file, plain or compact")
    parser.add_argument("--csv", action="store_true", help=(
        "print a table instead of one line: the time in seconds and, for every "
        "joint, x, y, z in metres and the state"))
    options = parser.parse_args(arguments)
    try:
        with open(options.file, "rb") as file:
            motion = read_motion(file.read(_LONGEST_FILE + 1))
    except OSError as error:
        print(f"{options.file}: {error.strerror}", file=sys.stderr)
        return 1
    except MotionError as error:
        print(f"{options.file}: {error}", file=sys.stderr)
        return 1
    try:
        if options.csv:
            _write_csv(motion, sys.stdout)
        else:
            print(f"{options.file}: {_summary(motion)}")
        sys.stdout.flush()
    except BrokenPipeError:    # for example: rgm.py --csv file.rgm | head
        os.dup2(os.open(os.devnull, os.O_WRONLY), sys.stdout.fileno())
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
