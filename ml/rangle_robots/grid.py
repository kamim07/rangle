"""The even grid that an encoder leaves in the stored positions of a joint.

A motor reports whole steps. Whatever linear unit a recorder writes, the numbers
stay on an even grid, and its step tells the unit. Smoothed, resampled and
simulated movements have no grid.
"""

from typing import NamedTuple

import numpy as np

FEWEST = 12  # different values; with fewer, all could lie on a multiple of the step
SHARE = 0.98  # of the values must lie on the grid; the rest may be glitches
FINEST = 10  # steps shorter than this many rounding errors cannot be told from none


class Grid(NamedTuple):
    step: float
    phase: float  # where the grid passes zero, as a share of a step, from -0.5 to 0.5
    share: float  # of the different values that lie on it
    values: int  # different values


def rounding(values):
    """The error of the values as 32-bit numbers, which is how data sets store them."""
    return np.spacing(np.maximum(np.abs(values), 1e-3).astype(np.float32)).astype(float)


def find_grid(column):
    """The grid of one joint, or None if its values lie on none or are too few to tell."""
    values = np.unique(np.asarray(column, np.float32))
    values = values[np.isfinite(values)].astype(float)
    if len(values) < FEWEST:
        return None
    slack = 1.5 * rounding(values).max()
    gaps = np.diff(values)
    gaps = np.unique(gaps[gaps > 4 * slack])
    best = None
    # Neighbouring values are a few steps apart, so the step is a small part of a small gap.
    for gap in gaps[np.unique(np.linspace(0, min(len(gaps) - 1, 40), 12).astype(int))] if len(gaps) else ():
        for part in range(1, 7):
            step = settle(values, gap / part, slack) if gap / part > FINEST * slack else None
            if step is None or step < FINEST * slack or best and step < 1.01 * best.step:
                continue
            count = np.round((values - values[len(values) // 2]) / step)
            near = np.abs(values - values[len(values) // 2] - count * step) <= 1.5 * slack
            if near.mean() < SHARE:
                continue
            step, start = np.polyfit(count[near], values[near], 1)
            phase = start / step
            best = Grid(float(step), float(phase - np.round(phase)), float(near.mean()), len(values))
    return best


def settle(values, step, slack):
    """Improves a step on longer and longer distances. None if it does not hold."""
    reach = 8 * step
    while True:
        far = values[np.minimum(np.searchsorted(values, values + reach), len(values) - 1)] - values
        far = far[far > step / 2]
        far = far[:: 1 + len(far) // 300]
        count = np.round(far / step)
        near = np.abs(far - count * step) < 0.2 * step
        if near.sum() < 4 or near.mean() < 0.7:
            return None
        step = (far[near] @ count[near]) / (count[near] @ count[near])
        if reach > values[-1] - values[0]:
            return step
        reach *= 2.5
