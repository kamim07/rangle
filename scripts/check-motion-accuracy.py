#!/usr/bin/env python3
"""How far is the motion solver from a calibrated reference on real footage?

Fetches one public recording (the single-person demo of Pose2Sim 0.10.51,
BSD-3-Clause: one adult, 1.7 s, four fixed cameras with a laboratory
calibration), runs the capture page's pose model over it, gives the solver only
what phones would send, with wrong clocks and a slightly wrong gravity sensor,
and compares the result with joints triangulated from the known calibration.

The reference uses the same pose model. It shows what the missing calibration
and clocks cost, not how well the model finds a hip or a wrist.

  npm ci --prefix apps/web/viewer && npm run build --prefix apps/web/viewer
  npm run fetch-pose --prefix apps/web/viewer
  python3 scripts/check-motion-accuracy.py --work /tmp/motion-accuracy

Needs Python with numpy, Go, Node, ffmpeg and a global Playwright with Chromium.
Nothing it downloads belongs in Git.
"""
import argparse
import hashlib
import json
import struct
import subprocess
import urllib.request
import xml.etree.ElementTree as ElementTree
import zipfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np

REPOSITORY = Path(__file__).resolve().parent.parent
SOURCE = "https://files.pythonhosted.org/packages/58/43/31b264fa2e27ace239a9a5ad0fef433459d1c6f4d671c2ba39a17dd741ce/pose2sim-0.10.51-py3-none-any.whl"
SHA256 = "8dd638dab1d76d70a2da8590acd6317d73a3a12b03d77320e536567f747c0693"
DEMO = "Pose2Sim/Demo_SinglePerson/"
RATE, FRAMES, STATURE = 60, 100, 1.66  # the height is estimated from the reference; it is not published
CAMERA_SETS = {3: [(0, 1, 2), (0, 1, 3), (0, 2, 3), (1, 2, 3)], 2: [(0, 1), (0, 3), (1, 2), (2, 3)]}


def fetch(work):
    wheel = work / SOURCE.rsplit("/", 1)[1]
    if not wheel.exists():
        with urllib.request.urlopen(SOURCE, timeout=120) as response:
            wheel.write_bytes(response.read())
    if hashlib.sha256(wheel.read_bytes()).hexdigest() != SHA256:
        raise SystemExit(f"{wheel} is not the pinned file")
    names = [DEMO + f"videos/cam0{c}.mp4" for c in range(1, 5)] + [DEMO + "calibration/Calib.qca.txt"]
    with zipfile.ZipFile(wheel) as archive:
        for name in names:
            (work / Path(name).name).write_bytes(archive.read(name))
    folders = []
    for c in range(1, 5):
        folder = work / f"frames{c}"
        folder.mkdir(exist_ok=True)
        subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", work / f"cam0{c}.mp4", "-vf", "scale=-2:640:flags=area", "-q:v", "2", folder / "%03d.jpg"], check=True)
        folders.append(folder)
    return folders


def rotation(w):
    angle = np.linalg.norm(w)
    if angle < 1e-12:
        return np.eye(3)
    k = w / angle
    cross = np.array([[0, -k[2], k[1]], [k[2], 0, -k[0]], [-k[1], k[0], 0]])
    return np.eye(3) + np.sin(angle) * cross + (1 - np.cos(angle)) * cross @ cross


class Reference:
    """The laboratory calibration and the joints triangulated with it."""

    def __init__(self, path, cameras):
        self.k, self.r, self.c = [], [], []
        for camera, seen in zip(ElementTree.parse(path).getroot().iter("camera"), cameras):
            lens, place = camera.find("intrinsic").attrib, camera.find("transform").attrib
            scale = seen["height"] / 1920 / 64  # the file counts 1/64 pixels of the full picture
            self.k.append(np.array([float(lens["focalLengthU"]), float(lens["focalLengthV"]), float(lens["centerPointU"]), float(lens["centerPointV"])]) * scale)
            matrix = np.array([[float(place[f"r{a}{b}"]) for b in (1, 2, 3)] for a in (1, 2, 3)])
            self.r.append(np.diag([1, -1, -1]) @ matrix)
            self.c.append(np.array([float(place[axis]) for axis in "xyz"]) / 1000)
        self.joints = np.stack([joints_of(seen) for seen in cameras])  # camera, frame, joint, (x, y, confidence)
        self.unit = cameras[0]["height"] / 1920
        # The cameras had moved a little after calibration: the published angles
        # miss the picture by up to 23 of 1920 pixels. Turning each camera by less
        # than a degree and shifting its time by a frame at most removes that.
        # Positions and lenses stay as measured.
        frames, x, prior = np.arange(4.0, 96, 4), np.zeros(16), np.tile([1 / np.radians(1.5)] * 3 + [1 / 0.3], 4) * 2
        for _ in range(12):
            r = np.r_[self.miss(x, frames)[0], prior * x]
            jacobian = np.zeros((len(r), 16))
            for k in range(16):
                y = x.copy()
                y[k] += 1e-4
                jacobian[:, k] = (np.r_[self.miss(y, frames)[0], prior * y] - r) / 1e-4
            x = x + np.linalg.lstsq(jacobian.T @ jacobian + 1e-6 * np.eye(16), -jacobian.T @ r, rcond=None)[0]
        self.x = x
        self.points = np.full((FRAMES, 20, 3), np.nan)
        self.points[4:96] = self.miss(x, np.arange(4.0, 96))[1]

    def at(self, camera, frames):
        g = np.clip(frames, 0, FRAMES - 1.001)
        i = g.astype(int)
        u = (g - i)[:, None, None]
        a, b = self.joints[camera][i], self.joints[camera][i + 1]
        out = a * (1 - u) + b * u
        out[..., 2] = np.minimum(a[..., 2], b[..., 2])
        return out

    def miss(self, x, frames):
        """Residuals in full-size pixels and the points that cause them."""
        x = x.reshape(4, 4)
        turns = [rotation(x[c, :3]) @ self.r[c] for c in range(4)]
        seen = np.stack([self.at(c, frames + x[c, 3] * 10) for c in range(4)]).reshape(4, -1, 3)
        trust = np.where(seen[..., 2] > 0.3, seen[..., 2], 0.0)
        weight = trust.copy()
        for _ in range(4):
            normal, right = np.zeros((seen.shape[1], 3, 3)), np.zeros((seen.shape[1], 3))
            for c in range(4):
                fu, fv, cu, cv = self.k[c]
                ray = np.stack([(seen[c, :, 0] - cu) / fu, (seen[c, :, 1] - cv) / fv, np.ones(seen.shape[1])], 1) @ turns[c]
                ray /= np.linalg.norm(ray, axis=1, keepdims=True)
                across = np.eye(3) - ray[:, :, None] * ray[:, None, :]
                normal += weight[c][:, None, None] * across
                right += weight[c][:, None] * (across @ self.c[c])
            points = np.linalg.solve(normal + 1e-9 * np.eye(3), right[..., None])[..., 0]
            errors = []
            for c in range(4):
                q = (points - self.c[c]) @ turns[c].T
                errors.append(np.stack([self.k[c][0] * q[:, 0] / q[:, 2] + self.k[c][2], self.k[c][1] * q[:, 1] / q[:, 2] + self.k[c][3]], 1) - seen[c, :, :2])
            errors = np.stack(errors) / self.unit
            weight = trust / (1 + (np.linalg.norm(errors, axis=-1) / 12) ** 2)
        points = np.where(((trust > 0).sum(0) >= 2)[:, None], points, np.nan)
        return (np.sqrt(weight)[..., None] * errors).ravel(), points.reshape(len(frames), 20, 3)


def joints_of(seen):
    out = np.zeros((len(seen["joints"]), 20, 3))
    for f, person in enumerate(seen["joints"]):
        for j, point in enumerate(person or []):
            if point:
                out[f, j] = point
    return out


def track(points, width, height, times, up, sigma):
    out = b"RANGLEK1" + struct.pack("<HHHBB3ffd", width, height, len(points), 20, 1, *up, sigma, times[0])
    for time, row in zip(times, points):
        out += struct.pack("<I", round((time - times[0]) * 1e6))
        for x, y, confidence in row:
            level = round(min(confidence, 1) * 255)
            seen = level > 0 and 0 <= x <= width and 0 <= y <= height
            out += struct.pack("<HHB", *((round(x / width * 65535), round(y / height * 65535), level) if seen else (0, 0, 0)))
    return out


def compare(motion, rate, truth):
    """Mean joint distance after the best shift, turn about the vertical and start time."""
    p = np.array([[s["Position"] if s["State"] else [np.nan] * 3 for s in frame] for frame in motion["Frames"]])
    best = np.inf
    for lag in np.arange(0, FRAMES - 4 - (len(p) - 1) * RATE / rate, 0.25):
        g = lag + np.arange(len(p)) * RATE / rate
        i = np.minimum(g.astype(int), FRAMES - 2)
        u = (g - i)[:, None, None]
        q = truth[i] * (1 - u) + truth[i + 1] * u
        ok = np.isfinite(p).all(-1) & np.isfinite(q).all(-1)
        if ok.mean() < 0.8:
            continue
        a, b = p[ok] - p[ok].mean(0), q[ok] - q[ok].mean(0)
        turn = np.arctan2((a[:, 0] * b[:, 1] - a[:, 1] * b[:, 0]).sum(), (a[:, 0] * b[:, 0] + a[:, 1] * b[:, 1]).sum())
        c, s = np.cos(turn), np.sin(turn)
        best = min(best, np.linalg.norm(a @ np.array([[c, s, 0], [-s, c, 0], [0, 0, 1]]) - b, axis=1).mean())
    return best * 1000


def bends(x):
    """Knee and elbow angles in degrees."""
    out = []
    for a, b, c in ((10, 12, 14), (11, 13, 15), (2, 4, 6), (3, 5, 7)):
        u, v = x[:, a] - x[:, b], x[:, c] - x[:, b]
        out.append(np.degrees(np.arccos(np.clip((u * v).sum(1) / np.linalg.norm(u, axis=1) / np.linalg.norm(v, axis=1), -1, 1))))
    return np.concatenate(out)


def one_camera(rows, up, truth):
    """How far off the same model is when each camera has to manage alone.

    The model gives points around the hips. The true place of the person is
    handed to it in every frame, and the best heading for the whole recording.
    """
    forward = np.array([0, 0, 1.0]) - up * up[2]
    forward /= np.linalg.norm(forward)
    level = np.stack([forward, np.cross(up, forward), up])
    frames = [i for i, row in enumerate(rows) if row and np.isfinite(truth[i]).all()]
    points = np.array([rows[i] for i in frames])
    points = np.concatenate([(points[:, 7:8] + points[:, 8:9]) / 2, points[:, [0, 11, 12, 13, 14, 15, 16, 19, 20, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32]]], 1) @ level.T
    best = None
    for turn in np.radians(np.arange(360)):
        c, s = np.cos(turn), np.sin(turn)
        gap = points @ np.array([[c, s, 0], [-s, c, 0], [0, 0, 1]]) - truth[frames]
        far = np.linalg.norm(gap - gap.mean(1, keepdims=True), axis=-1).mean() * 1000
        best = far if best is None else min(best, far)
    return best, np.median(np.abs(bends(points) - bends(truth[frames])))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--work", type=Path, required=True, help="folder for downloads and results")
    parser.add_argument("--models", nargs="+", default=["heavy", "full"], choices=["heavy", "full"])
    parser.add_argument("--trials", type=int, default=3, help="random clock, gravity and frame offsets per camera set and rate")
    options = parser.parse_args()
    options.work.mkdir(parents=True, exist_ok=True)
    folders = fetch(options.work)
    solver = options.work / "rangle-motion"
    subprocess.run(["go", "build", "-o", solver, "./cmd/rangle-motion"], cwd=REPOSITORY, check=True)
    cameras = {}
    for model in options.models:
        out = options.work / f"joints-{model}.json"
        subprocess.run(["node", REPOSITORY / "scripts/check-motion-accuracy.mjs", REPOSITORY / "apps/web/web", out, model, *folders], check=True)
        cameras[model] = json.loads(out.read_text())
    best = cameras[options.models[0]]
    reference = Reference(options.work / "Calib.qca.txt", best)
    turned = np.degrees(np.linalg.norm(reference.x.reshape(4, 4)[:, :3], axis=1))
    print(f"reference: model {options.models[0]}, cameras turned by {turned.round(2)} degrees to fit the pictures\n")

    def trial(job):
        model, chosen, step, seed = job
        random = np.random.default_rng(seed)
        name = f"{model}-{''.join(map(str, chosen))}-{step}-{seed}"
        files = []
        for c in chosen:
            seen, start = cameras[model][c], int(random.integers(0, step))
            kept = np.arange(start, FRAMES, step)
            up = reference.r[c] @ np.array([0, 0, 1.0]) + random.normal(size=3) * 0.017
            files.append(options.work / f"{name}-{c}.rgk")
            files[-1].write_bytes(track(joints_of(seen)[kept], seen["width"], seen["height"], kept / RATE + random.uniform(-0.05, 0.05), up / np.linalg.norm(up), 0.03))
        result = options.work / f"{name}.rgm"
        run = subprocess.run([solver, "solve", "-stature", str(STATURE), "-o", result, *files], capture_output=True, text=True)
        if run.returncode:
            return job, None, json.loads(run.stderr.splitlines()[-1]).get("code", "failed")
        claimed = json.loads(run.stdout)["error_mm"]
        motion = json.loads(subprocess.run([solver, "export", "-format", "json", result], capture_output=True, text=True, check=True).stdout)
        return job, compare(motion, 30, reference.points), claimed

    print("| model | cameras | frames/s | mean joint error, median (worst) | claimed | above 1.5 x claim | refused |")
    print("| --- | --- | --- | --- | --- | --- | --- |")
    with ThreadPoolExecutor(4) as pool:
        for model in options.models:
            for count, sets in CAMERA_SETS.items():
                for step in (2, 4):
                    rows = list(pool.map(trial, [(model, chosen, step, seed) for chosen in sets for seed in range(options.trials)]))
                    good = [(error, claim) for _, error, claim in rows if error is not None]
                    errors, claims = np.array([e for e, _ in good]), np.array([c for _, c in good])
                    print(f"| {model} | {count} | {RATE // step} | {np.median(errors):.0f} ({errors.max():.0f}) mm | {np.median(claims):.0f} mm | {(errors > 1.5 * claims).sum()} of {len(good)} | {len(rows) - len(good)} |", flush=True)
    for model in options.models:
        print(f"\n{model}: {np.mean([c['milliseconds'] for c in cameras[model]]):.0f} ms per picture on this computer, one core")
    out = options.work / "alone.json"
    subprocess.run(["node", REPOSITORY / "scripts/check-motion-accuracy.mjs", REPOSITORY / "apps/web/web", out, options.models[0], *folders, "alone"], check=True)
    print(f"\nOne camera, the 3D output of model {options.models[0]}: mean joint error and median knee and elbow difference")
    for c, rows in enumerate(json.loads(out.read_text())):
        up = rotation(reference.x.reshape(4, 4)[c, :3]) @ reference.r[c] @ np.array([0, 0, 1.0])
        print("camera %d: %.0f mm, %.0f degrees" % (c + 1, *one_camera(rows, up / np.linalg.norm(up), reference.points)))


if __name__ == "__main__":
    main()
