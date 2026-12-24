#!/usr/bin/env python3
"""How far is the motion solver from optical markers, and does it know?

Two public recordings (both CC BY 4.0) of people who also wore markers:

phones  Zenodo 19720803. 21 students exercise and walk in front of two real
        phones that nobody calibrated or synchronised. Only joints are published,
        found by YOLOv8n-pose. Where a phone stood is worked out from the markers;
        it decides which views belong to their markers and which way is down.
video   Zenodo 18163808 (COMFI). 17 adults exercise between four fixed cameras.
        The capture page's own model runs over the pictures. Those who
        walk past a camera have to be refused.

The solver gets what phones would send: joints, clocks that are up to 50 ms
wrong, a gravity sensor that is one degree off, and the height. For the phones
that degree comes on top of the fitted way down, itself about two degrees off.
Results are compared after the best shift, turn about the vertical and start time.

  npm ci --prefix apps/web/viewer && npm run build --prefix apps/web/viewer
  npm run fetch-pose --prefix apps/web/viewer
  python3 scripts/check-motion-markers.py --work /tmp/markers phones video

Settings of the solver were chosen on phones 1 to 10 and video 1012 to 2307.
What counts are the others: --people 11 12 ... 21 and --people 3361 4216 ... 4827.

Needs Python with numpy, Go, and for the video Node, ffmpeg and a global
Playwright with Chromium. Nothing it downloads belongs in Git.
"""
import argparse
import csv
import io
import json
import re
import subprocess
import warnings
import zipfile
from concurrent.futures import ProcessPoolExecutor
from functools import cached_property
from itertools import combinations
from pathlib import Path

import numpy as np

from motion_reference import REPOSITORY, Remote, at, bends, build_solver, fit, joints_of, movement, ours, read_trc, rotation, solve, track

LIMBS = [2, 3, 4, 5, 6, 7, 10, 11, 12, 13, 14, 15]  # shoulders to ankles, left first, as in motion/skeleton.go
SECONDS = 6  # from the middle of a recording


class Archive:
    """A zip file on Zenodo of which only the wanted members are fetched, once."""

    def __init__(self, url, folder):
        self.url, self.folder = url, folder

    @cached_property
    def zip(self):
        return zipfile.ZipFile(io.BufferedReader(Remote(self.url), 1 << 20))

    def __contains__(self, name):
        return name in self.zip.NameToInfo

    def get(self, name):
        path = self.folder / name
        if not path.exists():
            data = self.zip.read(name)  # complete and checked before anything is written
            path.parent.mkdir(parents=True, exist_ok=True)
            path.with_name(path.name + ".part").write_bytes(data)
            path.with_name(path.name + ".part").replace(path)
        return path


def unit(v):
    return v / np.linalg.norm(v, axis=-1, keepdims=True)


def judged(solver, stem, tracks, stature, times, truth, begin):
    """One row of the result. truth holds the joints of LIMBS at times; the movement begins at about begin."""
    result, report, refused, _ = solve(solver, stem, tracks, stature, "-partial")
    if refused:
        return {"refused": refused}
    motion, found = movement(result)
    everything = np.full((len(times), 20, 3), np.nan)
    everything[:, LIMBS] = truth
    far, true = min(((fit(found, q), q) for lag in np.arange(-0.3, 0.5, 0.02) for q in [at(times, everything, begin + lag + np.arange(len(found)) / motion.fps)]), key=lambda pair: np.nanmean(pair[0]))
    known, (knees, elbows) = np.isfinite(true).all(-1), np.split(bends(found) - bends(true), 2)
    return {"refused": "", "error": np.nanmean(far) * 1000, "claimed": report["error_mm"], "missing": np.isnan(far[known]).mean() * 100,
            **{name: [np.nanmedian(np.abs(off)), np.nanpercentile(np.abs(off), 95), np.nanmedian(off)] for name, off in (("knees", knees), ("elbows", elbows))}}


# Two phones ---------------------------------------------------------------

PHONES = "https://zenodo.org/records/19720803/files/"
ACTIONS = ["HighKnees", "JumpingJacks", "Lunges", "Squat", "Walk_2km", "Walk_5km", "Walk_8km"]
STATURES = [1.80, 1.75, 1.90, 1.79, 1.76, 1.75, 1.80, 1.84, 1.72, 1.80, 1.83, 1.80, 1.70, 1.73, 1.76, 1.79, 1.68, 1.79, 1.78, 1.72, 1.80]
LENS = 0.75  # focal length of a phone as a share of the long side; the recordings do not tell it


def centres(marker, stature):
    """Joint centres from surface markers: hips after Harrington (2007), others moved inwards by half the width of the joint."""
    left = unit(marker["LASI"] - marker["RASI"])
    front, back = (marker["LASI"] + marker["RASI"]) / 2, (marker["LPSI"] + marker["RPSI"]) / 2
    forward = front - back
    forward = unit(forward - (forward * left).sum(-1, keepdims=True) * left)
    up = np.cross(forward, left)
    width, depth = (np.nanmedian(np.linalg.norm(v, axis=1)) for v in (marker["LASI"] - marker["RASI"], front - back))
    chest = unit((marker["LSHO"] + marker["RSHO"]) / 2 - back)
    hips = [front - forward * (0.24 * depth + 0.0099) - up * (0.30 * width + 0.0109) + side * left * (0.33 * width + 0.0073) for side in (1, -1)]
    out = []
    for k, s in enumerate("LR"):
        inward = hips[1 - k] - hips[k]

        def moved(name, along, by):
            axis = unit(along)
            return marker[s + name] + unit(inward - (inward * axis).sum(-1, keepdims=True) * axis) * by

        shoulder, wrist = marker[s + "SHO"] - chest * 0.023 * stature, (marker[s + "WRA"] + marker[s + "WRB"]) / 2
        hinge = np.cross(unit(marker[s + "ELB"] - shoulder), unit(wrist - marker[s + "ELB"])) * (1, -1)[k]
        bent, frames = np.linalg.norm(hinge, axis=1) > np.sin(np.radians(20)), np.arange(len(hinge))
        elbow = marker[s + "ELB"]
        if bent.sum() > 5:
            elbow = elbow + unit(np.stack([np.interp(frames, frames[bent], unit(hinge)[bent, i]) for i in range(3)], 1)) * (0.020 * stature + 0.007)
        out.append([shoulder, elbow, wrist, hips[k], moved("KNE", marker[s + "KNE"] - hips[k], 0.029 * stature + 0.007), moved("ANK", marker[s + "ANK"] - marker[s + "KNE"], 0.020 * stature + 0.007)])
    return np.stack([side[j] for j in range(6) for side in out], 1)


def read_phone(path):
    with path.open(encoding="utf-8-sig") as file:
        rows = np.array([[float(row[key]) for key in ("frame", "keypoint", "x", "y", "confidence")] for row in csv.DictReader(file) if row["person"] == "0"])
    seen = np.full((int(rows[:, 0].max()) + 1, 17, 3), np.nan)
    seen[rows[:, 0].astype(int), rows[:, 1].astype(int)] = rows[:, 2:]
    seen[(seen[..., 0] <= 0) & (seen[..., 1] <= 0)] = np.nan
    return ours(seen[None])[0]


def belongs(seen, times, truth):
    """Rate, start, picture size and way up that fit a view to its markers, or None. It knows nothing of the solver."""
    joints, count, length = seen[:, LIMBS], len(seen), times[-1] - times[0]
    tall = np.nanmedian(np.nanmax(joints[..., 1], 1) - np.nanmin(joints[..., 1], 1))

    def miss(rate, start, frames):
        """How badly a camera infinitely far away fits, as shares of the person's height, and where it looks. Linear equations find it."""
        x, p = at(times, truth, frames / rate + start + times[0]).reshape(-1, 3), joints[frames].reshape(-1, 3)
        ok = np.isfinite(x).all(1) & (np.nan_to_num(p[:, 2]) > 0.5)
        if ok.sum() < 4 * len(frames):
            return np.inf, None, None  # hardly any time in common
        x, p, gaps = np.c_[x[ok], np.ones(ok.sum())], p[ok, :2], np.zeros(ok.sum())
        for _ in range(3):
            near = gaps <= 2.5 * np.median(gaps)
            camera = np.linalg.solve(x[near].T @ x[near] + 1e-9 * np.eye(4), x[near].T @ p[near])
            gaps = np.linalg.norm(x @ camera - p, axis=1)
        return np.median(gaps), gaps / tall, unit(np.cross(camera[:3, 0], camera[:3, 1]))

    def best(rates, starts, frames):
        return min(((*miss(rate, start, frames), rate, start) for rate in rates for start in starts(rate)), key=lambda found: found[0])

    # Exercises repeat, so all pictures choose the repetition, and those that are used the exact start.
    *_, rate, about = best((24, 25, 30, 60), lambda rate: np.arange(-6, max(0, length - count / rate) + 6, 0.04), np.linspace(0, count - 1, 150).astype(int))
    middle = (length / 2 - about + np.linspace(-SECONDS / 2, SECONDS / 2, 150)) * rate
    frames = np.unique(np.clip(middle, 0, count - 1).astype(int))
    _, gaps, ahead, _, start = best([rate], lambda _: np.arange(about - 0.3, about + 0.301, 0.01), frames)
    # A phone that was moved and joints of a passer-by fit for a part of the time only.
    if gaps is None or max(map(np.median, np.array_split(gaps, SECONDS))) > 0.06:
        return None
    # The size of the picture is not published: the usual one in whose middle the person stands.
    x, y = np.nanpercentile(seen[..., 0], 99.8), np.nanpercentile(seen[..., 1], 99.8)
    middle = np.nanmedian(np.nanmean(joints[..., :2], 1), 0)
    size = min((s for s in ((1080, 1920), (1920, 1080), (2160, 3840), (3840, 2160)) if x <= s[0] and y <= s[1]), key=lambda s: np.linalg.norm(middle / s - 0.5))
    # Such a camera does not tell which end of its line of sight has the phone.
    return rate, start, size, min((upright(joints, frames, times, truth, rate, start, size, way) for way in (ahead, -ahead)), key=lambda found: found[0])[1]


def upright(joints, frames, times, truth, rate, start, size, ahead):
    """How badly a phone with a usual lens fits that looks about ahead, and the way up in it."""
    right = unit(np.cross(ahead, [0, 0, 1]))
    turn = np.stack([right, np.cross(ahead, right), ahead])
    middle, seen, focal = np.nanmean(truth, (0, 1)), joints[frames], LENS * max(size)
    trust = np.sqrt(np.where(seen[..., 2] > 0.3, seen[..., 2], 0))[..., None]

    def off(x):
        points = (at(times, truth, frames / rate + start + x[6] + times[0]) - middle) @ (rotation(x[:3]) @ turn).T + x[3:6]
        gap = (points[..., :2] / np.maximum(points[..., 2:], 0.2) * focal + np.array(size) / 2 - seen[..., :2]) * trust
        gap = np.nan_to_num(gap)
        far = np.linalg.norm(gap, axis=-1, keepdims=True) / (0.006 * max(size))
        # Whoever puts up a phone holds it about level.
        return np.r_[(gap * np.minimum(1, 1 / np.maximum(far, 1e-9)) ** 0.5).ravel(), x[:3] / 0.2 * 0.006 * max(size)]

    tall = np.nanmedian(np.nanmax(seen[..., 1], 1) - np.nanmin(seen[..., 1], 1))
    x, hold = np.array([0, 0, 0, 0, 0, focal * np.nanmedian(np.ptp(truth[..., 2], 1)) / tall, 0]), 1.0
    r = off(x)
    for _ in range(40):
        slope = np.stack([(off(x + step) - r) / 1e-4 for step in np.eye(7) * 1e-4], 1)
        square = slope.T @ slope
        y = x - np.linalg.solve(square + hold * 1e-3 * np.diag(np.diag(square)), slope.T @ r)
        q = off(y)
        x, r, hold = (y, q, hold / 10) if q @ q < r @ r else (x, r, hold * 10)
    return r @ r, rotation(x[:3]) @ turn @ np.array([0, 0, 1.0])


def phones(work, solver, person, action):
    markers, joints = (Archive(PHONES + name + ".zip", work) for name in ("02_markerbased_data", "03_markerless_data"))
    names = [f"02_markerbased_data/{person:02d}/{action}.trc"] + [f"03_markerless_data/{person:02d}/{view}/{action}.csv" for view in ("front", "side")]
    if not (work / names[0]).exists() and names[0] not in markers:
        return []
    stature = STATURES[person - 1]
    times, marker = read_trc(markers.get(names[0]))
    truth = centres({name.split(":")[-1]: places for name, places in marker.items()}, stature)
    seen = [read_phone(joints.get(name)) for name in names[1:]]
    views = [belongs(view, times, truth) for view in seen]
    row = {"set": "two phones", "who": person, "what": action}
    thighs = np.nanmedian(np.linalg.norm(truth[:, 6:8] - truth[:, 8:10], axis=2), 0)
    if None in views or thighs.min() < 0.75 * thighs.max():  # one file has a hip's marker on the thigh
        return [row | {"refused": "not its markers", "left_out": True}]
    random, middle, tracks, begins = np.random.default_rng(person * 100 + ACTIONS.index(action)), (times[0] + times[-1]) / 2, [], []
    for view, (rate, start, size, up) in zip(seen, views):
        when = np.arange(len(view)) / rate + start + times[0]
        kept = np.flatnonzero(np.abs(when - middle) <= SECONDS / 2)[::2 if rate == 60 else 1]
        begins.append(when[kept[0]])
        tracks.append(track(view[kept], *size, when[kept] - middle + 10 + random.uniform(-0.05, 0.05), unit(up + random.normal(size=3) * 0.017)))
    return [row | judged(solver, work / f"{person}-{action}", tracks, stature, times, truth, min(begins))]


# Video from fixed cameras -------------------------------------------------

VIDEO = "https://zenodo.org/records/18163808/files/"
ADULTS = [1012, 1118, 1508, 1602, 1847, 2112, 2198, 2307, 3361, 4216, 4279, 4509, 4612, 4665, 4687, 4801, 4827]
TASKS = ["Squatting", "Upper", "StraightWalking"]  # the last one leads past two of the cameras, within reach
CAMERAS = (0, 2, 4, 6)
RATE = 20  # pictures a second, half of what was filmed
CENTRES = [f"{side}_{joint}_X[mm]" for joint in ("Shoulder", "Elbow", "Wrist", "Hip", "Knee", "Ankle") for side in ("Left", "Right")]


def video(work, solver, person, task):
    get = lambda archive, name: ARCHIVES[archive].get(f"{archive}/{name}")
    stature = float(re.search(r"height: ([\d.]+)", get("metadata", f"{person}.yaml").read_text())[1])
    with get("mocap", f"aligned/{person}/{task}/joint_center_positions.csv").open() as file:
        rows = list(csv.reader(file))
    columns = np.array([rows[0].index(name) for name in CENTRES])[:, None] + np.arange(3)
    truth = np.array([[float(x or "nan") for x in row] for row in rows[1:]])[:, columns] / 1000
    first = max(0, len(truth) // 2 - 20 * SECONDS)
    truth, folders, ways = truth[first:first + 40 * SECONDS], [], []
    for c in CAMERAS:
        placed = re.findall(r"-?\d+\.\d+", get("cam_params", f"{person}/extrinsics/cam_to_world/camera_{c}/camera_{c}_extrinsics.yaml").read_text())
        ways.append((np.array(placed[:9], float).reshape(3, 3), np.array(placed[9:12], float)))
        folders.append(work / f"{person}-{task}-{c}")
        if not folders[-1].exists():
            part = next(f"videos{i}" for i in range(1, 7) if f"videos{i}/{person}/{task}/camera_{c}.mp4" in ARCHIVES[f"videos{i}"])
            film = get(part, f"{person}/{task}/camera_{c}.mp4")
            fresh = folders[-1].with_suffix(".part")
            fresh.mkdir(exist_ok=True)
            subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", film, "-vf", f"select='between(n,{first},{first + 40 * SECONDS - 1})*not(mod(n-{first},2))'", "-vsync", "0", "-q:v", "2", fresh / "%03d.jpg"], check=True)
            fresh.rename(folders[-1])
            film.unlink()
    out = work / f"{person}-{task}.json"
    if not out.exists():
        subprocess.run(["node", REPOSITORY / "scripts/check-motion-accuracy.mjs", REPOSITORY / "apps/web/web", out, "heavy", str(RATE), *folders], check=True)
    random, tracks = np.random.default_rng(person), []
    for seen, (turn, _) in zip(json.loads(out.read_text()), ways):
        points = joints_of(seen)
        tracks.append(track(points, seen["width"], seen["height"], np.arange(len(points)) / RATE + 10 + random.uniform(-0.05, 0.05), unit(turn.T @ [0, 0, 1.0] + random.normal(size=3) * 0.017)))
    middle, out = np.nanmean(truth[:, 6:8], (0, 1)), []
    for count in (4, 3, 2):
        for chosen in combinations(range(4), count):
            apart = max(np.degrees(np.arccos(unit(middle - ways[i][1]) @ unit(middle - ways[j][1]))) for i, j in combinations(chosen, 2))
            name = f"{count} cameras" if count > 2 else "2 cameras, opposite" if apart > 90 else "2 cameras, side by side"
            out.append({"set": name + ", walking past" * (task == "StraightWalking"), "who": person, "what": task} | judged(solver, work / f"{person}-{task}-{''.join(map(str, chosen))}", [tracks[c] for c in chosen], stature, np.arange(len(truth)) / 40, truth, 0))
    return out


ARCHIVES = {}


def table(rows):
    print("| recorded with | times solved | recordings (people) | refused | error, median (90 %, worst) | claimed | above 1.5 x claim | joints without a place | knees off by degrees, median (95 %) | too straight by | elbows | too straight by |" + "\n|" + " --- |" * 12)
    for name in dict.fromkeys(row["set"] for row in rows):
        group = [row for row in rows if row["set"] == name and "left_out" not in row]
        good = [row for row in group if not row["refused"]]
        error, claimed, missing, knees, elbows = (np.array([row[key] for row in good]) for key in ("error", "claimed", "missing", "knees", "elbows"))
        result = f"{np.median(error):.0f} ({np.percentile(error, 90):.0f}, {error.max():.0f}) mm | {np.median(claimed):.0f} mm | {(error > 1.5 * claimed).sum()} of {len(good)} | {missing.mean():.1f} % |" + "".join(" {:.0f} ({:.0f}) | {:.0f} |".format(*np.nanmedian(off, 0)) for off in (knees, elbows)) if good else "- | " * 8 + "- |"
        print(f"| {name} | {len(group)} | {len({(row['who'], row['what']) for row in group})} ({len({row['who'] for row in group})}) | {len(group) - len(good)} | {result}")
    print("\nleft out:", sum("left_out" in row for row in rows), "recordings of which a view cannot be matched to its markers")
    print("refused:", {reason: sum(row["refused"] == reason for row in rows) for reason in sorted({row["refused"] for row in rows if row["refused"] and "left_out" not in row})})


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--work", type=Path, required=True, help="folder for downloads and results")
    parser.add_argument("sets", nargs="+", choices=["phones", "video"])
    parser.add_argument("--people", type=int, nargs="+", help="only these")
    options = parser.parse_args()
    options.work.mkdir(parents=True, exist_ok=True)
    solver, rows = build_solver(options.work), []
    warnings.simplefilter("ignore", RuntimeWarning)  # of means over nothing but missing joints
    ARCHIVES.update({name: Archive(f"{VIDEO}{name}.zip", options.work) for name in ["metadata", "mocap", "cam_params"] + [f"videos{i}" for i in range(1, 7)]})
    with ProcessPoolExecutor(4) as pool:
        jobs = [pool.submit(phones, options.work, solver, person, action) for person in range(1, 22) for action in ACTIONS if "phones" in options.sets and person in (options.people or [person])]
        rows = [row for job in jobs for row in job.result()]
    if "video" in options.sets:  # the model already uses every core
        rows += [row for person in ADULTS if person in (options.people or [person]) for task in TASKS for row in video(options.work, solver, person, task)]
    (options.work / "results.json").write_text(json.dumps(rows))
    table(rows)


if __name__ == "__main__":
    main()
