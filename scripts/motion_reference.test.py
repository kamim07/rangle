#!/usr/bin/env python3
"""Do the scripts that measure motion/ still fit together? They take hours and
download data, so nobody would notice soon. Needs numpy.

  python3 scripts/motion_reference.test.py
"""
import contextlib
import csv
import importlib
import io
import re
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import numpy as np

from motion_reference import REPOSITORY, bends, between, detected, movement, rgm, rotation, track

compare, dancers, performances = (importlib.import_module(name) for name in ("compare-motion", "check-motion-dancers", "check-motion-compare"))
for name in ("check-motion-accuracy", "check-motion-markers"):
    importlib.import_module(name)
THROW = REPOSITORY / "testdata/motion/throw-standard.rgm"


def ring():
    """Eight level cameras, 5 m around the middle and 1 m high, as AIST++ describes them: y up, centimetres."""
    cameras = {}
    for name, half in zip("12345678", np.radians(np.arange(8) * 22.5)):
        turn = np.pi * np.array([np.cos(half), 0, np.sin(half)])
        centre = np.array([0, 100.0, 0]) - 500 * rotation(turn)[2]
        cameras[name] = {"name": f"c0{name}", "size": [1920, 1080], "matrix": [[1500, 0, 960], [0, 1500, 540], [0, 0, 1]],
                         "distortions": [0.02], "rotation": turn, "translation": -rotation(turn) @ centre}
    return cameras


def picture(points, camera):
    turn, centre = dancers.placed(camera)
    return np.concatenate([dancers.pictured((points - centre) @ turn.T, camera), np.ones_like(points[..., :1])], -1)


class Scripts(unittest.TestCase):
    def setUp(self):
        _, places = movement(THROW)  # three seconds, after a second without movement, beside the middle of the ring
        self.truth = between(places, np.clip(np.arange(-60, 2 * len(places) - 2) / 2, 0, len(places) - 1.001)) + [1.2, 0.5, 0]
        self.cameras = ring()
        self.seen = np.stack([picture(self.truth, camera) for camera in self.cameras.values()])

    def test_a_track_says_what_was_seen(self):
        points = self.seen[0, :30] * [1, 1, 0.8]
        points[3, 4], points[5, 6, 0] = np.nan, 1921
        times = 7 + np.arange(30) / 15
        sent = rgm.read_track(track(points, 1920, 1080, times, [0, -1, 0], 2))
        self.assertEqual((sent.width, sent.height, sent.start_time, sent.clock_uncertainty, sent.up), (1920, 1080, 7, 2, [0, -1, 0]))
        self.assertEqual((sent.joints[3][4], sent.joints[5][6]), (None, None))
        np.testing.assert_allclose(sent.times, times - 7, atol=1e-6)
        np.testing.assert_allclose(sent.joints[0], points[0], atol=0.02)

    def test_between_pictures_and_angles(self):
        np.testing.assert_allclose(detected(np.array([[[0, 0, 0.9]], [[2, 4, 0.5]]]), np.array([0.25])), [[[0.5, 1, 0.5]]])
        figure = np.zeros((1, 20, 3))  # sits with bent knees and straight arms
        for joint, place in {"hip": (0, 0, 0.5), "knee": (0, 0.4, 0.5), "ankle": (0, 0.4, 0), "shoulder": (0, 0, 1), "elbow": (0, 0, 0.7), "wrist": (0, 0, 0.4)}.items():
            for side in ("left", "right"):
                figure[0, rgm.JOINTS.index(f"{side}_{joint}")] = place
        np.testing.assert_allclose(bends(figure), [90, 90, 180, 180], atol=1e-5)

    def test_a_known_reference(self):
        m, places = movement(THROW)
        turned = places @ rotation([0, 0, 1.0]) + [3, 2, 1]
        with tempfile.TemporaryDirectory() as folder:
            file = Path(folder) / "reference.csv"
            with file.open("w", newline="") as out:
                table = csv.writer(out)
                table.writerow(["time_s", *(f"{joint}_{axis}_m" for joint in rgm.JOINTS for axis in "xyz")])
                table.writerows([time + 1.25, *row.ravel()] for time, row in zip(m.times, turned))
            with mock.patch.object(sys, "argv", ["compare-motion.py", str(THROW), str(file)]), contextlib.redirect_stdout(io.StringIO()) as said:
                compare.main()
        begins, mean = re.search(r"begins ([\d.]+) s[^;]*; .*\n.* mean (\d+) mm \(claimed: 34 mm\)", said.getvalue()).groups()
        self.assertAlmostEqual(float(begins), 1.25, delta=0.005)  # the steps of the search
        self.assertLessEqual(int(mean), 2)

    def test_a_mirror_shows_what_the_second_camera_sees(self):
        first, second = self.cameras["1"], self.cameras["3"]
        (_, one), (_, two) = dancers.placed(first), dancers.placed(second)
        normal = (two - one) / np.linalg.norm(two - one)
        behind = self.truth - 2 * ((self.truth - (one + two) / 2) @ normal)[..., None] * normal
        np.testing.assert_allclose(dancers.reflection(self.seen[2], first, second)[..., :2], picture(behind, first)[:, dancers.OTHER_SIDE, :2], atol=1e-3)

    def test_every_way_to_film_gives_tracks(self):
        chance = np.random.default_rng(1)
        chosen = performances.places(self.truth, self.cameras, chance)
        self.assertGreater(len(chosen), 0)
        for layout in (*chosen[0], "f13"):
            film, _ = performances.WAYS[layout[0] if layout[0] in performances.WAYS else ""]
            tracks = [rgm.read_track(data) for data in film(layout.lstrip("mf"), self.seen, self.cameras, 600, chance)]
            self.assertEqual(len(tracks), 2 if layout[0] in "mf" else 3)
        rgm.read_motion(performances.reference(self.truth))


if __name__ == "__main__":
    unittest.main()
