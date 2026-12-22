#!/usr/bin/env python3
"""How far is a movement from a reference measurement of the same moment?

  python3 scripts/compare-motion.py movement.rgm reference.trc

The reference comes from another system, such as a motion capture laboratory or
calibrated cameras. It is a TRC file with y upwards, as Pose2Sim and OpenSim use
it, or a table like that of "rangle-motion export -format csv": a column time_s
and, for every joint it knows, <joint>_x_m, <joint>_y_m and <joint>_z_m with z
upwards. Empty cells and missing joints are fine.

Both systems have their own clock, place and heading, so the movement is first
shifted in time, moved and turned about the vertical until it fits best. It is
not scaled or tilted: those errors count. Compare the person's own size, which
"rangle-motion solve" writes without -standard.

Needs Python with numpy.
"""
import argparse
import csv
import sys
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "clients/python"))
import rgm  # noqa: E402

J = rgm.JOINTS.index
ANGLES = {  # the angle at the middle joint
    "knee": [(f"{s}_hip", f"{s}_knee", f"{s}_ankle") for s in ("left", "right")],
    "hip": [(f"{s}_shoulder", f"{s}_hip", f"{s}_knee") for s in ("left", "right")],
    "elbow": [(f"{s}_shoulder", f"{s}_elbow", f"{s}_wrist") for s in ("left", "right")],
}


# Names of joints in TRC files of Pose2Sim. Its "Head" is the top of the head and
# not the middle between the ears, so it is left out.
THEIRS = {"Nose": "nose"} | {f"{letter}{theirs}": f"{side}_{ours}" for letter, side in (("L", "left"), ("R", "right")) for theirs, ours in (
    ("Shoulder", "shoulder"), ("Elbow", "elbow"), ("Wrist", "wrist"), ("Hip", "hip"), ("Knee", "knee"), ("Ankle", "ankle"), ("Heel", "heel"), ("BigToe", "toe"))}


def movement(path):
    m = rgm.read_motion(Path(path).read_bytes())
    if m.standard_body:
        print("note: this movement is on the standard body, so differences of size count as errors", file=sys.stderr)
    places = np.array([[p or [np.nan] * 3 for p in frame] for frame in m.positions], float)
    measured = np.array([[s == rgm.State.MEASURED for s in frame] for frame in m.states])
    return np.array(m.times), places, measured, m.claimed_error_mm


def trc(path):
    lines = [line.rstrip("\r\n").split("\t") for line in Path(path).read_text().splitlines()]
    head = dict(zip(lines[1], lines[2]))
    scale = {"mm": 0.001, "m": 1.0}[head["Units"].strip()]
    names = [name.strip() for name in lines[3][2:] if name.strip()]
    rows = [row for row in lines[5:] if row and row[0].strip()]
    places = np.full((len(rows), len(rgm.JOINTS), 3), np.nan)
    for k, name in enumerate(names):
        name = THEIRS.get(name, name)
        if name in rgm.JOINTS:
            for i, row in enumerate(rows):
                cells = (row + [""] * 3 * len(names))[2 + 3 * k:5 + 3 * k]
                if all(cell.strip() for cell in cells):
                    x, y, z = (float(cell) * scale for cell in cells)
                    places[i, rgm.JOINTS.index(name)] = x, -z, y
    return np.array([float(row[1]) for row in rows]), places


def reference(path):
    if path.lower().endswith(".trc"):
        times, places = trc(path)
        if np.isfinite(places).all(-1).any(0).sum() < 3:
            raise SystemExit("the reference names fewer than three known joints")
        return times, places
    with open(path, newline="") as file:
        rows = list(csv.DictReader(file))
    if not rows or "time_s" not in rows[0]:
        raise SystemExit("the reference needs a column time_s and rows")
    def number(row, column):
        value = (row.get(column) or "").strip()
        return float(value) if value else np.nan
    known = [j for j, name in enumerate(rgm.JOINTS) if f"{name}_x_m" in rows[0]]
    if len(known) < 3:
        raise SystemExit("the reference names fewer than three joints, for example left_knee_x_m")
    places = np.full((len(rows), len(rgm.JOINTS), 3), np.nan)
    for i, row in enumerate(rows):
        for j in known:
            places[i, j] = [number(row, f"{rgm.JOINTS[j]}_{axis}_m") for axis in "xyz"]
    times = np.array([float(row["time_s"]) for row in rows])
    if (np.diff(times) <= 0).any():
        raise SystemExit("the times of the reference must rise")
    return times, places


def at(times, places, wanted):
    """Places between two rows of the reference; nothing across holes above 0.1 s."""
    k = np.clip(np.searchsorted(times, wanted, side="right") - 1, 0, len(times) - 2)
    share = (wanted - times[k]) / (times[k + 1] - times[k])
    out = places[k] * (1 - share)[:, None, None] + places[k + 1] * share[:, None, None]
    out[(share < 0) | (share > 1) | (times[k + 1] - times[k] > 0.1)] = np.nan
    return out


def fit(p, q):
    """Moves and turns p about the vertical onto q; returns it with the distances."""
    ok = np.isfinite(p).all(-1) & np.isfinite(q).all(-1)
    if ok.sum() < 60:
        return None
    a, b = p[ok] - p[ok].mean(0), q[ok] - q[ok].mean(0)
    turn = np.arctan2((a[:, 0] * b[:, 1] - a[:, 1] * b[:, 0]).sum(), (a[:, 0] * b[:, 0] + a[:, 1] * b[:, 1]).sum())
    c, s = np.cos(turn), np.sin(turn)
    far = np.full(ok.shape, np.nan)
    far[ok] = np.linalg.norm(a @ np.array([[c, s, 0], [-s, c, 0], [0, 0, 1]]) - b, axis=1)
    return far, ok.sum()


def align(times, places, theirs, truth, least):
    """Finds the time shift: every 50 ms first, then every 5 ms around the best."""
    def tried(shifts):
        best = None
        for shift in shifts:
            found = fit(places, at(theirs, truth, times + shift))
            if found and found[1] >= least and (best is None or np.nanmean(found[0]) < np.nanmean(best[1])):
                best = shift, found[0]
        return best
    best = tried(np.arange(theirs[0] - times[-1], theirs[-1] - times[0], 0.05))
    if best is None:
        raise SystemExit("the two recordings share too little: too short, or without common joints")
    return tried(best[0] + np.arange(-0.05, 0.051, 0.005))


def bend(x, joints):
    a, b, c = (x[:, J(name)] for name in joints)
    u, v = a - b, c - b
    with np.errstate(invalid="ignore"):
        return np.degrees(np.arccos(np.clip((u * v).sum(1) / np.linalg.norm(u, axis=1) / np.linalg.norm(v, axis=1), -1, 1)))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("movement", help="a .rgm file")
    parser.add_argument("reference", help="a .trc or .csv file")
    options = parser.parse_args()
    times, places, measured, claimed = movement(options.movement)
    theirs, truth = reference(options.reference)
    common = np.isfinite(truth).all(-1).any(0)
    # At least half of the movement has to overlap, or a few alike frames would win.
    least = np.isfinite(places[:, common]).all(-1).sum() / 2
    shift, far = align(times, places, theirs, truth, least)
    q = at(theirs, truth, times + shift)
    print(f"the movement begins {shift:.3f} s after the reference's zero; {np.isfinite(far).any(1).sum()} of {len(times)} frames compared")
    print(f"distance of the joints: mean {np.nanmean(far) * 1000:.0f} mm (claimed: {claimed} mm), median {np.nanmedian(far) * 1000:.0f} mm, 95 % below {np.nanpercentile(far, 95) * 1000:.0f} mm")
    for label, state in (("measured", measured), ("filled in", ~measured)):
        if np.isfinite(far[state]).any():
            print(f"  joints that were {label}: mean {np.nanmean(far[state]) * 1000:.0f} mm")
    print("angles, difference in degrees: median, 95 % below")
    for name, sides in ANGLES.items():
        gap = np.concatenate([np.abs(bend(places, s) - bend(q, s)) for s in sides])
        if np.isfinite(gap).any():
            print(f"  {name:6s} {np.nanmedian(gap):5.1f} {np.nanpercentile(gap, 95):5.1f}")
    print("joints, mean distance in mm")
    for j, name in enumerate(rgm.JOINTS):
        if np.isfinite(far[:, j]).any():
            print(f"  {name:15s} {np.nanmean(far[:, j]) * 1000:4.0f}")


if __name__ == "__main__":
    main()
