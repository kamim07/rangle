"""Units of LeRobot data sets, which do not say in which one they are written."""

from typing import NamedTuple

import numpy as np

from .grid import find_grid

TURN = 2 * np.pi
# How drivers turn whole steps into numbers: step, unit, what makes such steps.
STEPS = (
    (360 / 4095, "deg", "12-bit encoder, LeRobot since June 2025"),
    (360 / 4096, "deg", "12-bit encoder, LeRobot before June 2025"),
    (TURN / 4096, "rad", "12-bit encoder"),
    (TURN / 4095, "rad", "12-bit encoder"),
    (TURN / 2**14, "rad", "14-bit encoder"),
    (TURN / 2**16, "rad", "16-bit encoder"),
    (TURN / 2**19, "rad", "19-bit encoder"),
    (25 / 65535, "rad", "16-bit position on the CAN bus, 12.5 rad each way"),
    (np.radians(0.001), "rad", "whole thousandths of a degree"),
    (3.14 / 180 / 1000, "rad", "whole thousandths of a degree, turned into radians with 3.14 for pi"),
)
DEGREES = 360 / 4095  # one step of today's LeRobot


class Joint(NamedTuple):
    unit: str  # deg, old deg, percent, rad, grid (a step without a known unit), none or still
    step: float = 0.0
    phase: float = 0.0
    reach: int = 0  # encoder steps between the ends of the owner's calibration, for percent
    source: str = ""


def describe(column, gripper=False):
    """What the numbers of one joint are."""
    values = np.unique(np.asarray(column, np.float32))
    if len(values) < 12:
        return Joint("still")
    grid = find_grid(values)
    if grid is None:
        return Joint("none")
    step, phase = grid.step, grid.phase
    # LeRobot writes a share of the calibrated reach: 0 to 100 for grippers, -100 to 100 for joints.
    low, span = (0, 100) if gripper else (-100, 200)
    reach = span / step
    start = low / step - phase
    inside = values[0] >= low - 1e-3 and values[-1] <= low + span + 1e-3
    if inside and 200 < reach < 4096 and near(reach) and near(start, 0.02) and (gripper or not same(step, DEGREES)):
        return Joint("percent", step, phase, round(reach), "share of the reach that the owner calibrated")
    for known, unit, source in STEPS:
        if same(step, known) or same(2 * step, known):
            old = source.endswith("before June 2025")
            return Joint("old deg" if old else unit, step, phase, 0, source)
    return Joint("grid", step, phase)


def arm_unit(joints):
    """The unit of a whole arm of the SO-100, SO-101 or Koch kind, or None if its joints disagree."""
    units = {joint.unit for k, joint in enumerate(joints) if k % 6 != 5 and joint.unit != "still"}
    if units == {"percent", "deg"}:  # a reach of 2275 steps makes one percent one degree
        return "percent"
    return units.pop() if len(units) == 1 and units <= {"deg", "old deg", "percent"} else None


def to_degrees(numbers, joints):
    """States or actions of such arms as today's LeRobot writes them: degrees from the middle of the reach.

    Joints whose scale the recording does not tell become NaN. Grippers stay as they are.
    An action is the goal of the arm that moved, so it takes the joints of the state too.
    """
    unit, out = arm_unit(joints), np.array(numbers, float)
    for k, joint in enumerate(joints):
        if k % 6 == 5:
            continue
        if unit == "percent" and (joint.reach or joint.unit == "deg"):
            out[:, k] *= (joint.reach or 2275) * DEGREES / 200
        elif unit == "old deg":  # huggingface.co/docs/lerobot/backwardcomp
            out[:, k] = {1: 90 - out[:, k], 2: out[:, k] - 90}.get(k % 6, out[:, k])
        elif unit != "deg":
            out[:, k] = np.nan
    return out


def near(number, slack=0.005):
    return abs(number - round(number)) < slack


def same(step, known):
    return abs(step / known - 1) < 2e-5


def moved(joint):
    """Whether somebody added a number to this joint after it was recorded."""
    return joint.unit in ("deg", "old deg") and not near(2 * joint.phase, 0.02)
