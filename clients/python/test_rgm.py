#!/usr/bin/env python3
"""Tests for rgm.py. Standard library only.

    python3 clients/python/test_rgm.py
"""

import contextlib
import dataclasses
import faulthandler
import hashlib
import io
import json
import pathlib
import random
import struct
import subprocess
import sys
import time
import unittest
import zlib

import rgm

HERE = pathlib.Path(__file__).resolve().parent
VECTORS = HERE.parent.parent / "testdata" / "motion"
CASES = json.loads((VECTORS / "cases.json").read_text())
COMPACT = {case["file"]: (VECTORS / case["file"]).read_bytes() for case in CASES}
EDGE = VECTORS / "edge"
TRACK = (VECTORS / "track.rgk").read_bytes()

SLOWEST_READ = 60    # seconds for one file; the slowest known takes about 1
HANGING_TEST = 600   # seconds for one test, then the whole run is stopped


def sealed(content):
    """The content with its CRC-32, as at the end of every compact file."""
    return content + struct.pack("<I", zlib.crc32(content))


def simple(flags=1, fps=30, step=32, frames=b"\x1e", error=b"\x00", cameras=3,
           percent=97, lengths=b"", body=bytes(17)):
    """A compact file of 30 frames. Zeros in the body make every decision 0:
    all joints are measured and every segment points straight up."""
    return sealed(bytes([0xB6, flags, fps, step]) + frames + error
                  + bytes([cameras, percent]) + lengths + body)


def changed(data, offset, new):
    return data[:offset] + new + data[offset + len(new):]


class Test(unittest.TestCase):
    def setUp(self):
        faulthandler.dump_traceback_later(HANGING_TEST, exit=True, file=sys.__stderr__)
        self.addCleanup(faulthandler.cancel_dump_traceback_later)

    def refuses(self, read, data, message):
        with self.assertRaisesRegex(rgm.MotionError, message):
            read(data)


class VectorTest(Test):
    """The compact files that came with the description."""

    def test_sha256_of_the_plain_form(self):
        for case in CASES:
            with self.subTest(case["file"]):
                data = COMPACT[case["file"]]
                self.assertEqual(len(data), case["bytes"])
                motion = rgm.read_motion(data)
                self.assertEqual(len(motion.positions), case["frames"])
                self.assertEqual(motion.standard_body, case["standard"])
                plain = rgm.write_plain(motion)
                self.assertEqual(len(plain), 20 + 123 * case["frames"])
                self.assertEqual(hashlib.sha256(plain).hexdigest(), case["raw_sha256"])

    def test_no_file_is_left_out(self):
        self.assertEqual({path.name for path in VECTORS.glob("*.rgm")}, set(COMPACT))

    def test_rules_one_by_one(self):
        for case in json.loads((EDGE / "cases.json").read_text()):
            with self.subTest(case["file"], tests=case["tests"]):
                motion = rgm.read_motion((EDGE / case["file"]).read_bytes())
                plain = rgm.write_plain(motion)
                self.assertEqual(hashlib.sha256(plain).hexdigest(), case["raw_sha256"])
        for case in json.loads((EDGE / "reject.json").read_text()):
            with self.subTest(case["file"], breaks=case["breaks"]):
                self.refuses(rgm.read_motion, (EDGE / case["file"]).read_bytes(), "")

    def test_the_plain_form_gives_the_same_motion(self):
        for name, data in COMPACT.items():
            with self.subTest(name):
                motion = rgm.read_motion(data)
                plain = rgm.write_plain(motion)
                self.assertEqual(rgm.read_motion(plain), motion)
                self.assertEqual(rgm.write_plain(rgm.read_motion(plain)), plain)


class TrackTest(Test):
    """track.rgk against track.json."""

    def test_matches_the_text(self):
        text = json.loads((VECTORS / "track.json").read_text())
        track = rgm.read_track(TRACK)
        self.assertEqual((track.width, track.height), (text["Width"], text["Height"]))
        self.assertEqual(track.up, text["Up"])
        self.assertEqual(track.clock_uncertainty, text["ClockSigma"])
        own = dataclasses.replace(track, clock_uncertainty=2, start_time=3599.5)
        self.assertEqual(rgm.read_track(rgm.write_track(own)), own)
        self.assertEqual([track.start_time + t for t in track.times],
                         [frame["Time"] for frame in text["Frames"]])
        self.assertEqual(
            [[joint or [0, 0, 0] for joint in row] for row in track.joints],
            [[[p["X"], p["Y"], p["Confidence"]] for p in frame["Points"]]
             for frame in text["Frames"]])

    def test_round_trip(self):
        track = rgm.read_track(TRACK)
        self.assertEqual(rgm.write_track(track), TRACK)
        track.up = None
        self.assertEqual(rgm.read_track(rgm.write_track(track)), track)


class UseTest(Test):
    """The library as others see it."""

    def test_simple_motion(self):
        motion = rgm.read_motion(simple())
        self.assertEqual(motion.fps, 30)
        self.assertEqual(motion.times[:3], [0, 1 / 30, 2 / 30])
        self.assertEqual((motion.claimed_error_mm, motion.cameras,
                          motion.measured_percent), (0, 3, 97))
        self.assertEqual({state for row in motion.states for state in row},
                         {rgm.State.MEASURED})
        # Worked out by hand: the root lies at 0, the lengths are share x 1.6 m.
        chest = 0.288 * 1.6
        heights = {
            "left_hip": 0.092, "right_hip": -0.092,
            "left_shoulder": chest + 0.160, "right_shoulder": chest - 0.160,
            "head": chest + 0.208, "nose": chest + 0.208 + 0.096,
            "left_wrist": chest + 0.160 + 0.2752 + 0.240,
            "right_toe": -0.092 + 0.392 + 0.3888 + 0.152,
        }
        for joint, height in heights.items():
            with self.subTest(joint):
                self.assertEqual(motion.path(joint), [[0, 0, round(height, 3)]] * 30)

    def test_names(self):
        self.assertEqual(len(set(rgm.JOINTS)), 20)
        self.assertEqual(rgm.JOINTS.index("left_hip"), 10)
        self.assertEqual(rgm.JOINTS.index("right_toe"), 19)
        track = rgm.read_track(TRACK)
        self.assertEqual(track.path("nose"), [row[1] for row in track.joints])

    def test_rounding_is_half_away_from_zero(self):
        motion = rgm.read_motion(simple())
        for metres, millimetres in ((0.0005, 1), (-0.0005, -1), (0.0015, 2),
                                    (-0.0025, -3), (0.0004, 0), (-0.0004, 0)):
            for row in motion.positions:
                for position in row:
                    position[0] = metres
            again = rgm.read_motion(rgm.write_plain(motion))
            self.assertEqual(again.positions[0][0][0], millimetres / 1000)

    def test_writers_refuse_what_readers_refuse(self):
        motion = rgm.read_motion(simple())
        nothing = [[None] * 20] * 30
        for change in (
            {"fps": 0.9}, {"fps": float("nan")}, {"fps": 1e300}, {"fps": "30"},
            {"cameras": 256}, {"claimed_error_mm": -1}, {"measured_percent": 101},
            {"positions": motion.positions[:1], "states": motion.states[:1]},
            {"positions": motion.positions[:9]}, {"positions": nothing},
            {"states": [[3] * 20] * 30}, {"states": [[rgm.State.MISSING] * 20] * 30},
            {"positions": nothing, "states": [[rgm.State.MISSING] * 20] * 30},
            {"positions": [[[0, 0, 33.0]] * 20] * 30},
            {"positions": [[[0, 0, float("inf")]] * 20] * 30},
            {"positions": [[[0, 0]] * 20] * 30},
            {"positions": [[[0, 0, 0]] * 20] * 30},
        ):
            with self.subTest(change=str(change)[:60]):
                with self.assertRaises(rgm.MotionError):
                    rgm.write_plain(dataclasses.replace(motion, **change))
        track = rgm.read_track(TRACK)
        for change in (
            {"width": 63}, {"up": [0, 0, 0]}, {"up": [0, 1]},
            {"start_time": float("nan")},
            {"clock_uncertainty": 61}, {"clock_uncertainty": -1},
            {"clock_uncertainty": 2, "start_time": -0.1},
            {"clock_uncertainty": 2, "start_time": 3600}, {"times": track.times[:3]},
            {"times": [i * 0.0005 for i in range(16)]},
            {"times": [i * 2.1 for i in range(16)]},
            {"joints": [[[0, 721, 1]] * 20] * 16}, {"joints": [[[0, 0]] * 20] * 16},
            {"joints": [[None] * 19] * 16},
        ):
            with self.subTest(change=str(change)[:60]):
                with self.assertRaises(rgm.MotionError):
                    rgm.write_track(dataclasses.replace(track, **change))


class RuleTest(Test):
    """Each check of the description, broken on its own."""

    def test_compact(self):
        lengths = [round(share * 16000) for share in rgm._SHARES]
        own = lambda **new: struct.pack("<12H", *(
            new.get(f"s{k}", length) for k, length in enumerate(lengths)))
        for good in (
            simple(), simple(fps=1), simple(fps=240), simple(step=1), simple(step=255),
            simple(cameras=0), simple(cameras=255),
            simple(percent=0), simple(percent=100),
            simple(error=b"\xff\xff\x03"), simple(flags=0, lengths=own()),
        ):
            rgm.read_motion(good)
        for bad, message in (
            (b"", "first bytes"),
            (b"\xb6", "CRC-32"),
            (changed(simple(), 0, b"\xb7"), "first bytes"),
            (changed(simple(), 7, b"\x60"), "CRC-32"),
            (sealed(b"\xb6\x01\x1e"), "cut off"),
            (sealed(b"\xb6\x01\x1e\x20\x9e"), "cut off"),
            (sealed(b"\xb6\x00\x1e\x20\x1e\x00\x03\x61" + bytes(23)), "cut off"),
            (simple(flags=2), "flags"), (simple(flags=0x81), "flags"),
            (simple(fps=0), "per second"), (simple(fps=241), "per second"),
            (simple(step=0), "step"),
            (simple(frames=b"\x01"), "1 frames"),
            (simple(frames=b"\x89\x0e"), "1801 frames"),
            (simple(frames=b"\x9e\x00"), "longer than necessary"),
            (simple(frames=b"\x9e\x80\x80\x80\x00"), "more than 4 bytes"),
            (simple(error=b"\x80\x80\x04"), "65536 mm"),
            (simple(percent=101), "101 percent"),
            (simple(flags=0, lengths=own(s11=0)), "length zero"),
            (simple(flags=0, lengths=own(s1=6000)), "left_elbow, left_wrist"),
            (simple(flags=0, lengths=own(s1=400)), "left_elbow, left_wrist"),
            (simple(body=bytes(16)), "ends too early"),
            (simple(body=b""), "ends too early"),
            (simple(body=bytes(18)), "another ending"),
            (simple(body=bytes(16) + b"\x01"), "another ending"),
            (simple(body=b"\xff" * 99), "another ending|no joint"),
            (bytes(rgm._LONGEST_FILE + 1), "too long"),
        ):
            with self.subTest(message=message, bytes=len(bad)):
                self.refuses(rgm.read_motion, bad, message)

    def test_plain(self):
        good = rgm.write_plain(rgm.read_motion(simple()))
        masks = 20 + 120 * 30
        float32 = lambda value: struct.pack("<f", value)
        for offset, new in ((12, float32(1)), (12, float32(29.97)), (12, float32(240)),
                            (16, b"\xff\xff\xff\x64"), (masks, bytes(90))):
            rgm.read_motion(changed(good, offset, new))
        gone = b"\x00\x80" * 3
        for bad, message in (
            (good[:19], "cut off"),
            (good[:-1], "bytes, not"), (good + b"\0", "bytes, not"),
            (changed(good, 0, b"RANGLEM2"), "first bytes"),
            (changed(good, 8, b"\x01\x00"), "1 frames"),
            (changed(good, 8, b"\x09\x07"), "1801 frames"),
            (changed(good, 10, b"\x13"), "19 joints"),
            (changed(good, 11, b"\x03"), "flags"),
            (changed(good, 12, float32(0.99)), "per second"),
            (changed(good, 12, float32(240.1)), "per second"),
            (changed(good, 12, float32(float("nan"))), "per second"),
            (changed(good, 19, b"\x65"), "101 percent"),
            (changed(good, masks + 2, b"\x1f"), "bits 20 to 23"),
            (changed(good, 20, gone), "-32768"),                     # but measured
            (changed(good, 20, gone[:2]), "-32768"),                 # only x
            (changed(changed(good, 20, gone[:4]), masks, b"\xfe"), "-32768"),
            (changed(changed(good, 20, gone * 600), masks, bytes(90)), "no joint"),
            (changed(good, 20, b"\xe8\x03"), "head"),                # x = 1 m
        ):
            with self.subTest(message=message, bytes=len(bad)):
                self.refuses(rgm.read_motion, bad, message)
        rgm.read_motion(changed(changed(good, 20, gone), masks, b"\xfe"))

    def test_track(self):
        zero = struct.pack("<3f", 0, 0, 0)
        for offset, new in ((8, struct.pack("<2H", 64, 4096)),
                            (28, struct.pack("<f", 1)),
                            (28, struct.pack("<fd", 1.1, 0)),
                            (28, struct.pack("<fd", 60, 3599.9)),
                            (32, struct.pack("<d", -1e9)),
                            (40 + 15 * 104, struct.pack("<I", 30_000_000))):
            rgm.read_track(changed(TRACK, offset, new))
        for bad, message in (
            (b"", "first bytes"), (TRACK[:39], "cut off"),
            (TRACK[:-1], "bytes, not"), (TRACK + b"\0", "bytes, not"),
            (changed(TRACK, 7, b"2"), "first bytes"),
            (changed(TRACK, 8, struct.pack("<H", 63)), "pixels"),
            (changed(TRACK, 10, struct.pack("<H", 4097)), "pixels"),
            (changed(TRACK[:40 + 14 * 104], 12, b"\x0e"), "14 frames"),
            (changed(TRACK, 12, struct.pack("<H", 1801)), "1801 frames"),
            (changed(TRACK, 14, b"\x15"), "21 joints"),
            (changed(TRACK, 15, b"\x02"), "flags"),
            (changed(TRACK, 15, b"\x00"), "not flagged"),
            (changed(TRACK, 16, zero), "unit vector"),
            (changed(TRACK, 20, struct.pack("<f", float("nan"))), "unit vector"),
            (changed(TRACK, 28, struct.pack("<fd", 60.1, 0)), "uncertainty"),
            (changed(TRACK, 28, struct.pack("<fd", 1.1, -0.1)), "minute and second"),
            (changed(TRACK, 28, struct.pack("<fd", 1.1, 3600)), "minute and second"),
            (changed(TRACK, 28, struct.pack("<f", -0.1)), "uncertainty"),
            (changed(TRACK, 32, struct.pack("<d", float("inf"))), "first frame at"),
            (changed(TRACK, 32, struct.pack("<d", 1.8e9)), "calendar time"),
            (changed(TRACK, 48, b"\0"), "was not seen"),
            (changed(TRACK, 40, b"\x01"), "not at time 0"),
            (changed(TRACK, 144, struct.pack("<I", 999)), "frame 1 is less"),
            (changed(TRACK, 40 + 15 * 104, struct.pack("<I", 30_000_001)), "later"),
        ):
            with self.subTest(message=message, bytes=len(bad)):
                self.refuses(rgm.read_track, bad, message)


class DamageTest(Test):
    """Whatever the bytes are: MotionError or a proper result, and soon."""

    def read_any(self, data):
        """True if the file is accepted."""
        start = time.perf_counter()
        try:
            motion = rgm.read_motion(data)
        except rgm.MotionError:
            motion = None
        self.assertLess(time.perf_counter() - start, SLOWEST_READ)
        if motion is None:
            return False
        plain = rgm.write_plain(motion)
        self.assertEqual(rgm.read_motion(plain), motion)
        if data.startswith(b"RANGLEM1"):
            self.assertEqual(plain, data)
        return True

    def test_damage_to_compact_files_is_noticed(self):
        rnd = random.Random(1)
        for name, data in COMPACT.items():
            with self.subTest(name):
                for at in range(len(data)):
                    other = data[at] ^ rnd.randrange(1, 256)
                    self.assertFalse(self.read_any(changed(data, at, bytes([other]))))
                    self.assertFalse(self.read_any(data[:at]))
                for more in range(1, 40):
                    self.assertFalse(self.read_any(data + bytes(more)))
                    self.assertFalse(self.read_any(data + rnd.randbytes(more)))

    def test_compact_files_with_a_new_checksum(self):
        rnd = random.Random(2)
        for name, data in COMPACT.items():
            content = data[:-4]
            for trial in range(60):
                with self.subTest(name, trial=trial):
                    new = bytearray(content)
                    for _ in range(rnd.choice((1, 1, 2, 5, 50))):
                        new[rnd.randrange(1, len(new))] = rnd.randrange(256)
                    if trial % 3 == 1:
                        del new[rnd.randrange(1, len(new)):]
                    elif trial % 3 == 2:
                        new += rnd.randbytes(rnd.randrange(1, 300))
                    self.read_any(sealed(bytes(new)))

    def test_random_bodies(self):
        rnd = random.Random(3)
        for trial in range(150):
            with self.subTest(trial=trial):
                self.read_any(simple(
                    frames=rnd.choice((b"\x02", b"\x09", b"\x64", b"\x88\x0e")),
                    step=rnd.randrange(1, 256),
                    body=rnd.randbytes(rnd.randrange(4000))))

    def test_plain_files(self):
        rnd = random.Random(4)
        data = rgm.write_plain(rgm.read_motion(COMPACT["jump-gaps.rgm"]))
        for length in range(0, len(data), 7):
            self.assertFalse(self.read_any(data[:length]))
        for more in range(1, 200):
            self.assertFalse(self.read_any(data + rnd.randbytes(more)))
        places = [*range(20), *(rnd.randrange(20, len(data)) for _ in range(600))]
        accepted = sum(self.read_any(changed(data, at, rnd.randbytes(1)))
                       for at in places)
        self.assertGreater(accepted, 0)

    def test_track_files(self):
        rnd = random.Random(5)
        accepted = 0
        for at in range(len(TRACK)):
            self.refuses(rgm.read_track, TRACK[:at], "")
            data = changed(TRACK, at, rnd.randbytes(1))
            try:
                track = rgm.read_track(data)
            except rgm.MotionError:
                continue
            self.assertEqual(rgm.write_track(track), data)
            accepted += 1
        self.assertGreater(accepted, 0)
        for more in range(1, 200):
            self.refuses(rgm.read_track, TRACK + rnd.randbytes(more), "")

    def test_small_file_with_many_frames(self):
        smallest = simple(frames=b"\x88\x0e", body=bytes(115))
        self.assertEqual(len(smallest), 128)
        self.assertTrue(self.read_any(smallest))

    def test_longest_way_through_the_decoder(self):
        """1800 frames, all joints measured, every number with 20 digits."""
        forger = Forger(zeros=2 * 20 * 1800)
        states = rgm._decode_states(forger, 1800)
        rgm._decode_positions(forger, states, 0.002, rgm._STANDARD_LENGTHS)
        # 20 joints; the root; 19 channels with their axis. Nothing takes more.
        self.assertEqual(forger.decisions,
                         1800 * (20 * 2 + 3 * 40 + 19 * (4 + 2 * 40)))
        data = simple(frames=b"\x88\x0e", body=forger.body())
        start = time.perf_counter()
        self.refuses(rgm.read_motion, data, "beyond 32.767 m")    # known at the end
        self.assertLess(time.perf_counter() - start, SLOWEST_READ)


class Forger:
    """Stands in for the range decoder and writes the body that leads to its
    answers: `zeros` times 0, then always 1; even bits are random."""

    def __init__(self, zeros):
        self.decisions = 0
        self._zeros = zeros
        self._random = random.Random(6)
        self._low, self._size, self._out = 0, 0xFFFFFFFF, bytearray()

    def bit(self, context):
        p, n = context
        bound = self._size * p >> 16
        if self._zeros:
            self._zeros -= 1
            p += (65535 - p) * rgm._RATE[n] >> 16
            self._narrow(0, bound)
            result = 0
        else:
            p -= p * rgm._RATE[n] >> 16
            self._narrow(bound, self._size - bound)
            result = 1
        context[:] = min(max(p, 200), 65335), min(n + 1, 16)
        return result

    def even(self):
        result = self._random.randrange(2)
        half = self._size >> 1
        self._narrow(half * result, half)
        return result

    def body(self):
        """Ends as every file must: with the smallest multiple of 2^24 that is
        not below low, without its three zero bytes."""
        self._add((-(-self._low >> 24) << 24) - self._low)
        return bytes(self._out) + bytes([self._low >> 24])

    def _add(self, value):
        self._low += value
        if self._low >> 32:                 # carry into the bytes written
            self._low &= 0xFFFFFFFF
            at = len(self._out) - 1
            while self._out[at] == 255:
                self._out[at] = 0
                at -= 1
            self._out[at] += 1

    def _narrow(self, start, size):
        self.decisions += 1
        self._add(start)
        while size < 1 << 24:
            self._out.append(self._low >> 24)
            self._low = self._low << 8 & 0xFFFFFFFF
            size <<= 8
        self._size = size


class CommandLineTest(Test):
    def run_main(self, *arguments):
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = rgm.main([str(argument) for argument in arguments])
        return code, out.getvalue(), err.getvalue()

    def test_summary(self):
        code, out, err = self.run_main(VECTORS / "throw-standard.rgm")
        self.assertEqual((code, err, out.count("\n")), (0, "", 1))
        for part in ("95 frames", "30 per second", "standard body", "3 cameras",
                     "34 mm", "97 %"):
            self.assertIn(part, out)

    def test_table(self):
        code, out, err = self.run_main("--csv", VECTORS / "jump-gaps.rgm")
        rows = [line.split(",") for line in out.splitlines()]
        self.assertEqual((code, err), (0, ""))
        self.assertEqual({len(row) for row in rows}, {1 + 20 * 4})
        self.assertEqual(rows[0][:6], ["time", "head_x", "head_y", "head_z",
                                       "head_state", "nose_x"])
        self.assertEqual(len(rows), 1 + 39)
        self.assertEqual(rows[1 + 20][1:5], ["", "", "", "missing"])
        motion = rgm.read_motion(COMPACT["jump-gaps.rgm"])
        self.assertEqual([float(v) for v in rows[1][1:4]], motion.positions[0][0])
        self.assertAlmostEqual(float(rows[39][0]), 38 / 30, places=6)

    def test_errors(self):
        for path in (VECTORS / "track.rgk", VECTORS / "no such file", VECTORS):
            code, out, err = self.run_main(path)
            self.assertEqual((code, out, err.count("\n")), (1, "", 1))
            self.assertIn(str(path), err)

    def test_as_a_program(self):
        program = [sys.executable, str(HERE / "rgm.py")]
        path = str(VECTORS / "cartwheel-gaps.rgm")
        done = subprocess.run([*program, path], capture_output=True, text=True)
        self.assertEqual((done.returncode, done.stderr), (0, ""))
        self.assertIn("113 frames", done.stdout)
        with subprocess.Popen([*program, "--csv", path], stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE) as process:
            process.stdout.readline()
            process.stdout.close()          # as "| head -1" does
            self.assertEqual(process.stderr.read(), b"")


if __name__ == "__main__":
    unittest.main()
