import unittest

import numpy as np
from rangle_robots import arm_unit, describe, find_grid, moved, to_degrees

LOW, HIGH = np.array([900, 830, 860, 950, 0, 2010]), np.array([3230, 3190, 3081, 3277, 4095, 3490])


def steps(seed=0, frames=2000):
    """A slow random movement of six joints in encoder steps, inside the reach of each."""
    walk = np.cumsum(np.random.default_rng(seed).normal(size=(frames, 6)), 0)
    walk = (walk - walk.min(0)) / np.ptp(walk, 0) * 0.8 + 0.1
    return np.round(LOW + walk * (HIGH - LOW)).astype(int)


def written(raw, unit):
    """What LeRobot stores: MotorsBus._normalize today, and the formula before June 2025."""
    share = (raw - LOW) / (HIGH - LOW)
    out = {
        "percent": 200 * share - 100,
        "deg": (raw - (LOW + HIGH) / 2) * 360 / 4095,
        "old deg": (raw - 2048) / 2048 * 180,
    }[unit]
    out[:, 5] = 100 * share[:, 5]
    return out.astype(np.float32)


def read(numbers):
    return [describe(column, gripper=k % 6 == 5) for k, column in enumerate(numbers.T)]


class RobotUnits(unittest.TestCase):
    def test_unit_and_reach_come_back(self):
        raw = steps()
        for unit in ("percent", "deg", "old deg"):
            joints = read(written(raw, unit))
            self.assertEqual(arm_unit(joints), unit)
            self.assertEqual(joints[5].reach, 1480)
            self.assertFalse(any(map(moved, joints)))
            if unit == "percent":
                self.assertEqual([j.reach for j in joints], list(HIGH - LOW))

    def test_percent_becomes_todays_degrees(self):
        raw = steps(1)
        percent, degrees = written(raw, "percent"), written(raw, "deg")
        np.testing.assert_allclose(to_degrees(percent, read(percent)), degrees, atol=2e-5)
        np.testing.assert_array_equal(to_degrees(degrees, read(degrees)), degrees)

    def test_a_reach_that_makes_percent_look_like_degrees(self):
        raw = steps(6)
        share = (raw[:, 2] - LOW[2]) / 2275
        percent, degrees = written(raw, "percent"), written(raw, "deg")
        percent[:, 2] = 200 * share - 100
        self.assertEqual(arm_unit(read(percent)), "percent")
        np.testing.assert_allclose(to_degrees(percent, read(percent))[:, 2], (share - 0.5) * 200, atol=2e-5)
        self.assertEqual(arm_unit(read(degrees)), "deg")

    def test_a_joint_that_stands_still(self):
        raw = steps(2)
        raw[:, 1] = 1500
        percent, degrees = written(raw, "percent"), written(raw, "deg")
        out = to_degrees(percent, read(percent))
        self.assertTrue(np.isnan(out[:, 1]).all())  # nothing tells its reach
        self.assertFalse(np.isnan(out[:, [0, 2, 3, 4, 5]]).any())
        np.testing.assert_array_equal(to_degrees(degrees, read(degrees)), degrees)

    def test_a_shifted_zero_is_seen(self):
        numbers = written(steps(3), "deg")
        numbers[:, 2] += 3.2
        self.assertEqual([moved(j) for j in read(numbers)], [False, False, True, False, False, False])

    def test_other_motors(self):
        raw = steps(4)[:, 0]
        for step, unit in ((25 / 65535, "rad"), (2 * np.pi / 2**19, "rad"), (3.14 / 180000, "rad"), (0.0123, "grid")):
            joint = describe((raw - 2000) * step)
            self.assertEqual(joint.unit, unit)
            self.assertAlmostEqual(joint.step / step, 1, places=6)

    def test_no_grid_without_an_encoder(self):
        raw = steps(5).astype(float)
        smooth = np.apply_along_axis(np.convolve, 0, written(raw, "deg"), np.hanning(9) / 4, "valid")
        for numbers in (smooth, np.random.default_rng(0).normal(size=(5000, 6)), np.sin(np.arange(3000) / 90)[:, None]):
            self.assertEqual({j.unit for j in read(numbers)}, {"none"})
        self.assertIsNone(find_grid([1.0] * 100))
        self.assertIsNone(find_grid([np.nan, 1, 2]))


if __name__ == "__main__":
    unittest.main()
