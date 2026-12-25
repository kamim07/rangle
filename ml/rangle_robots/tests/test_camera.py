"""Needs ml/rangle_robots/requirements.txt."""

import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import av
import cv2
import numpy as np
import pyarrow
import pyarrow.parquet
from rangle_robots import camera, hub

ZEROS = np.array([0, 5, -6, 3, 4.0])
START = np.r_[0.03, -0.02, 0.03, 0.015, -0.01, 0.03, 0.04, np.zeros(5)]  # not quite the right camera


def recording(count=24, zeros=ZEROS, side=-0.45, bend=0.0):
    """Pictures of an arm whose joints are not where their numbers say, and the camera that took them."""
    random = np.random.default_rng(3)
    angles = np.c_[random.uniform((-60, -80, -60, -60, -30), (60, 50, 80, 80, 30), (count, 5)), np.full(count, 40)]
    look = np.array([-0.55, side, -0.7]) / np.linalg.norm([0.55, side, 0.7])
    right = np.cross(look, (0, 0, 1))
    right /= np.linalg.norm(right)
    turn = np.array([right, np.cross(look, right), look])
    view = camera.View(turn, -turn @ (np.array([0.2, 0, 0.1]) - 0.75 * look), 0.9, zeros, bend)
    height, width = 360, 480
    ground = cv2.GaussianBlur(random.uniform(0, 255, (height, width, 3)), (0, 0), 9)
    ground = np.clip((ground - ground.mean()) * 5 + 150, 0, 255)
    shapes = camera.outline(camera.pose(angles, zeros), view, width, height)[0]
    pictures = np.where(shapes[..., None], (30, 80, 200), ground) + random.normal(0, 3, (count, height, width, 3))
    pictures = np.array([cv2.GaussianBlur(p, (0, 0), 0.8) for p in pictures])
    return angles, np.clip(pictures, 0, 255).astype(np.uint8), view


class RobotCamera(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.angles, cls.pictures, cls.view = recording()

    def test_camera_lens_and_zeros_come_back(self):
        near = self.view.moved(START)._replace(zeros=np.zeros(5))
        found = camera.fit([(self.angles, camera.scene(self.pictures, 320))], [near])[0]
        far, angle = found.view.far(self.view)
        self.assertLess(far, 0.015)
        self.assertLess(angle, 1)
        self.assertAlmostEqual(found.view.focal / self.view.focal, 1, delta=0.02)
        np.testing.assert_allclose(found.view.zeros, ZEROS, atol=1.5)
        self.assertGreater(found.share, 0.9)

    def test_a_hand_of_another_shape_hardly_matters(self):
        hand = camera.LINK >= 5
        larger = np.where(hand[:, None], camera.POINTS * 1.5, camera.POINTS)
        with patch.object(camera, "POINTS", larger):
            angles, pictures, view = recording()
        found = camera.fit([(angles, camera.scene(pictures, 320))], [view.moved(START)._replace(zeros=np.zeros(5))])[0]
        self.assertLess(found.view.far(view)[0], 0.03)
        np.testing.assert_allclose(found.view.zeros[:3], ZEROS[:3], atol=2)

    def test_camera_is_found_from_nothing(self):
        odd = np.array([0, 5, -6, 13, 94.0])  # the hand is mounted a quarter turn off
        angles, pictures, view = recording(zeros=odd)
        found = camera.solve(angles, pictures)[0][0]
        self.assertGreater(found.share, 0.9)
        self.assertLess(camera.drift(angles, camera.Fit(1, view), found), 0.005)
        np.testing.assert_allclose((found.view.zeros - odd + 180) % 360, 180, atol=3)

    def test_a_wide_lens_comes_back(self):
        angles, pictures, view = recording(bend=-0.3)
        found = camera.fit([(angles, camera.scene(pictures, 320))], [view.moved(START)])[0]
        self.assertAlmostEqual(found.view.bend, -0.3, delta=0.06)
        self.assertLess(found.view.far(view)[0], 0.02)

    def test_the_formula_of_the_lens(self):
        wide = self.view._replace(bend=-0.3)
        points = np.random.default_rng(1).uniform((0, -0.2, 0), (0.4, 0.2, 0.3), (99, 3))
        straight = self.view.seen(points)
        bent = wide.seen(points)
        far = np.linalg.norm(straight, axis=1) > 0.2
        self.assertTrue((np.linalg.norm(bent, axis=1) < np.linalg.norm(straight, axis=1))[far].all())
        # The other way round: straight = bent / (1 + bend * bent**2), in units of the focal length.
        bent /= wide.focal
        np.testing.assert_allclose(bent / (1 - 0.3 * (bent**2).sum(1, keepdims=True)), straight / wide.focal, atol=1e-9)

    def test_cameras_of_one_arm_share_its_zeros(self):
        angles, pictures, view = recording(side=0.45)
        shots = [(self.angles, self.pictures), (angles, pictures)]
        starts = [v.moved(START)._replace(zeros=np.zeros(5)) for v in (self.view, view)]

        def solve(angles, pictures):
            seen = camera.scene(pictures, 320)
            return [(camera.fit([(angles, seen)], [starts[pictures is shots[1][1]]])[0], seen)]

        with patch.object(camera, "solve", solve):
            answers = camera.locate(shots)
            for (found, error), truth in zip(answers, (self.view, view), strict=True):
                self.assertLess(found.view.far(truth)[0], 0.015)
                self.assertLess(error["picture"], 0.005)
                self.assertGreater(error["metres"], 0)
                np.testing.assert_allclose(found.view.zeros, ZEROS, atol=1)
            # Pictures of an arm with other zeros do not belong to the first camera.
            shots[1] = angles - (0, 25, -25, 0, 0, 0), pictures
            self.assertEqual([answer is None for answer in camera.locate(shots)], [False, True])

    def test_no_answer_without_the_arm(self):
        views = [self.view, self.view.moved(np.r_[0.2, 0, 0, 0, 0, 0.1, np.zeros(6)])]
        moving = np.array([np.roll(p, 37 * k, 1) for k, p in enumerate(self.pictures)])
        with patch.object(camera, "search", return_value=views):
            self.assertEqual(camera.locate([(self.angles[::-1], self.pictures), (self.angles, moving)]), [None, None])

    def test_no_answer_from_a_few_pictures(self):
        few = [(self.angles[:6], self.pictures[:6])]
        with patch.object(camera, "search", return_value=[self.view]):
            self.assertEqual(camera.locate(few), [None])

    def test_black_pictures(self):
        black = np.zeros((8, 90, 120, 3), np.uint8)
        black[3, 20:40, 20:40] = 200
        for shadows in (False, True):
            self.assertEqual(camera.scene(black, 120, shadows).differs.sum(), 400)

    def test_slow_and_different_moments(self):
        time = np.arange(3000) / 30
        angles = np.c_[40 * np.sin(time / 3), 30 * np.sin(time / 5), np.zeros((3000, 4))]
        angles[1000:1100, 0] += 2 * np.arange(100)  # 60 degrees a second
        rows = hub.moments(angles, np.zeros(3000), 30)
        self.assertEqual(len(rows), 40)
        self.assertFalse(((rows > 1003) & (rows < 1097)).any())
        self.assertGreater(np.ptp(angles[rows, 0]), 70)


class Folder(hub.DataSet):
    """A data set on the disk."""

    def open(self, path):
        return io.BytesIO((Path(self.revision) / path).read_bytes())


def video(path, shades):
    path.parent.mkdir(parents=True)
    with av.open(str(path), "w", format="mp4") as file:
        stream = file.add_stream("h264", rate=30)
        context = stream.cctx
        context.width, context.height, context.pix_fmt, context.gop_size = 64, 48, "yuv420p", 12
        for shade in shades:
            file.mux(stream.encode(av.VideoFrame.from_ndarray(np.full((48, 64, 3), shade, np.uint8), "bgr24")))
        file.mux(stream.encode())


class RobotRecordings(unittest.TestCase):
    def check(self, root, info, write):
        """Every number must meet the picture of its own moment: both hold the same count."""
        info = {"fps": 30, "features": {"cam": {"dtype": "video"}}, "total_episodes": 3, **info}
        (root / "meta").mkdir()
        (root / "meta/info.json").write_text(json.dumps(info))
        write()
        data = Folder("test", root)
        numbers, episode, place = data.joints()
        chosen = np.arange(3, len(numbers), 7)
        rows, pictures = data.pictures("cam", episode[chosen], place[chosen])
        self.assertEqual(len(rows), len(chosen))
        np.testing.assert_allclose(pictures.mean((1, 2, 3)), numbers[chosen[rows], 0], atol=5)
        self.assertEqual(set(episode), {0, 1, 2})

    def test_version_3_keeps_episodes_in_one_file(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)

            def write():
                shades = np.arange(90) * 37 % 200 + 20.0
                # Ten pictures at the front belong to an episode that somebody removed.
                video(root / "video/0/0", np.r_[np.zeros(10), shades])
                columns = {"observation.state": [[s] * 6 for s in shades], "episode_index": np.repeat([0, 1, 2], 30)}
                (root / "data/0").mkdir(parents=True)
                pyarrow.parquet.write_table(pyarrow.table(columns), root / "data/0/0")
                (root / "meta/episodes/chunk-000").mkdir(parents=True)
                table = {"dataset_from_index": [0, 30, 60], "length": [30] * 3}
                table |= {f"{p}/{q}_index": [0] * 3 for p in ("data", "videos/cam") for q in ("chunk", "file")}
                table |= {"videos/cam/from_timestamp": [10 / 30, 40 / 30, 70 / 30]}
                pyarrow.parquet.write_table(pyarrow.table(table), root / "meta/episodes/chunk-000/file-000.parquet")

            paths = {"data_path": "data/{chunk_index}/{file_index}", "video_path": "video/{chunk_index}/{file_index}"}
            self.check(root, paths, write)

    def test_version_2_has_files_for_every_episode(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)

            def write():
                (root / "data").mkdir()
                for number in range(3):
                    shades = np.arange(30 * number, 30 * number + 30) * 37 % 200 + 20.0
                    video(root / f"video{number}/v", shades)
                    columns = {"observation.state": [[s] * 6 for s in shades]}
                    pyarrow.parquet.write_table(pyarrow.table(columns), root / f"data/{number}")

            self.check(root, {"data_path": "data/{episode_index}", "video_path": "video{episode_index}/v"}, write)


if __name__ == "__main__":
    unittest.main()
