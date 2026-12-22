#!/usr/bin/env python3
"""How far is the motion solver from a nine-camera reference on real dancers?

Uses AIST++ (https://google.github.io/aistplusplus_dataset, annotations by
Google LLC, CC BY 4.0): joints that a detector found in the pictures of nine
fixed cameras, the calibration of those cameras, and the movement computed from
all nine. The videos themselves are not needed and are not fetched.

The solver gets only what two to four phones would send: joints of 15 pictures a
second, with clocks up to 50 ms wrong, a slightly wrong gravity sensor and no
calibration. The detector knows 17 points, so hands and feet are not compared.
The height of a dancer is not published; it is estimated from the reference.

  python3 scripts/check-motion-dancers.py --work /tmp/motion-dancers

With --mirror, two cameras stand for one phone and a mirror: a flat mirror
halfway between them shows the first camera what the second one sees. That takes
no new detections, only a change of coordinates (see reflection below). The
person has to be in front of that mirror, so pairs are used in which the dancer
is nearer to the first camera. The same two cameras are then solved as two
phones, for comparison.

Needs Python with numpy, and Go. Reads about 1.6 MB per recording from the
published archives. Nothing it downloads belongs in Git.
"""
import argparse
import io
import json
import pickle
import struct
import subprocess
import threading
import urllib.error
import urllib.request
import zipfile
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np

REPOSITORY = Path(__file__).resolve().parent.parent
SOURCE = "https://github.com/google/aistplusplus_dataset/releases/download/v1.0/"
RATE = 60
# Eight cameras stand every 45 degrees around the dancer, about 5 m away; the
# numbers are the published camera names. Neighbours here are 90 to 135 degrees
# apart, as the capture page asks for.
LAYOUTS = {4: ["1357"], 3: ["137", "248", "257"], 2: ["13", "28"]}
JOINTS = {1: 0, 2: 5, 3: 6, 4: 7, 5: 8, 6: 9, 7: 10, 10: 11, 11: 12, 12: 13, 13: 14, 14: 15, 15: 16}  # rangle: COCO
GENRES = {"gBR": "break", "gHO": "house", "gJB": "ballet jazz", "gJS": "street jazz", "gKR": "krump", "gLH": "LA hip-hop", "gLO": "lock", "gMH": "middle hip-hop", "gPO": "pop", "gWA": "waack"}


class Remote(io.RawIOBase):
    """A published file, read in pieces."""

    def __init__(self, url):
        self.url, self.position = url, 0
        with urllib.request.urlopen(urllib.request.Request(url, method="HEAD"), timeout=60) as response:
            self.length = int(response.headers["Content-Length"])

    def seekable(self):
        return True

    def readable(self):
        return True

    def tell(self):
        return self.position

    def seek(self, offset, whence=io.SEEK_SET):
        self.position = offset + {io.SEEK_SET: 0, io.SEEK_CUR: self.position, io.SEEK_END: self.length}[whence]
        return self.position

    def readinto(self, buffer):
        last = min(self.position + len(buffer), self.length) - 1
        if last < self.position:
            return 0
        request = urllib.request.Request(self.url, headers={"Range": f"bytes={self.position}-{last}"})
        for attempt in range(4):
            try:
                with urllib.request.urlopen(request, timeout=120) as response:
                    data = response.read()
                break
            except (urllib.error.URLError, ConnectionError, TimeoutError):
                if attempt == 3:
                    raise
        buffer[:len(data)] = data
        self.position += len(data)
        return len(data)


class Arrays(pickle.Unpickler):
    """Pickles can run code. These hold NumPy arrays, so nothing else is allowed."""

    def find_class(self, module, name):
        if (module.replace("_core", "core"), name) in {("numpy.core.multiarray", "_reconstruct"), ("numpy.core.multiarray", "scalar"), ("numpy", "ndarray"), ("numpy", "dtype"), ("_codecs", "encode")}:
            return super().find_class(module, name)
        raise pickle.UnpicklingError(f"{module}.{name} is not an array")


class Recordings:
    def __init__(self, work):
        self.work, self.lock = work, threading.Lock()
        self.archives = {name: self.archive(name) for name in ("cameras", "keypoints2d", "keypoints3d")}
        cameras = self.archives["cameras"]
        self.files = {kind: {Path(n).stem: n for n in archive.namelist() if n.endswith((".pkl", ".json")) and not n.startswith("__MACOSX")} for kind, archive in self.archives.items()}
        self.setting = dict(line.split() for line in cameras.read("cameras/mapping.txt").decode().splitlines() if line.strip())
        with urllib.request.urlopen(SOURCE + "ignore_list.txt", timeout=60) as response:
            poor = set(response.read().decode().split())
        self.names = sorted(set(self.files["keypoints2d"]) & set(self.files["keypoints3d"]) & set(self.setting) - poor)

    def archive(self, name):
        local = self.work / f"{name}.zip"
        return zipfile.ZipFile(local if local.exists() else io.BufferedReader(Remote(f"{SOURCE}{name}.zip"), 1 << 18))

    def load(self, kind, name):
        with self.lock:
            data = self.archives[kind].read(self.files[kind][name])
        return json.loads(data) if kind == "cameras" else Arrays(io.BytesIO(data)).load()

    def get(self, name):
        """Detections (camera, frame, joint, x y confidence), the reference in metres with z up, and the cameras."""
        seen = np.asarray(self.load("keypoints2d", name)["keypoints2d"], float)
        truth = np.asarray(self.load("keypoints3d", name)["keypoints3d_optim"], float) @ np.array([[1.0, 0, 0], [0, 0, 1], [0, -1, 0]]) / 100
        frames = min(seen.shape[1], len(truth))
        return ours(seen[:, :frames]), ours(truth[:frames]), {c["name"][-1]: c for c in self.load("cameras", self.setting[name])}


def ours(points):
    """COCO's 17 points as rangle's 20 joints: the head is the middle of the ears, hands and feet stay unknown."""
    out = np.full(points.shape[:-2] + (20, 3), np.nan)
    for joint, theirs in JOINTS.items():
        out[..., joint, :] = points[..., theirs, :]
    out[..., 0, :] = (points[..., 3, :] + points[..., 4, :]) / 2
    if points.ndim == 4:
        out[..., 0, 2] = np.minimum(points[..., 3, 2], points[..., 4, 2])
    return out


def rotation(w):
    angle = np.linalg.norm(w)
    k = np.asarray(w) / angle
    cross = np.array([[0, -k[2], k[1]], [k[2], 0, -k[0]], [-k[1], k[0], 0]])
    return np.eye(3) + np.sin(angle) * cross + (1 - np.cos(angle)) * cross @ cross


def stature(truth):
    """The height that fits legs, trunk and neck, with the shares of motion/skeleton.go."""
    def length(a, b):
        return np.nanmedian(np.linalg.norm(a - b, axis=1))

    def middle(a, b):
        return (truth[:, a] + truth[:, b]) / 2

    legs = sum(length(truth[:, a], truth[:, b]) for a, b in ((10, 12), (11, 13), (12, 14), (13, 15))) / 2
    return (legs + length(middle(10, 11), middle(2, 3)) + length(middle(2, 3), truth[:, 0])) / (0.245 + 0.243 + 0.288 + 0.130)


def track(points, width, height, times, up):
    out = b"RANGLEK1" + struct.pack("<HHHBB3ffd", width, height, len(points), 20, 1, *up, 0.03, times[0])
    for time, row in zip(times, points):
        out += struct.pack("<I", round((time - times[0]) * 1e6))
        for x, y, confidence in row:
            level = round(min(confidence, 1) * 255) if np.isfinite([x, y, confidence]).all() and 0 <= x <= width and 0 <= y <= height else 0
            out += struct.pack("<HHB", *((round(x / width * 65535), round(y / height * 65535), level) if level > 0 else (0, 0, 0)))
    return out


TURN = np.array([[1.0, 0, 0], [0, 0, 1], [0, -1, 0]])  # to z up, as in Recordings.get


def placed(camera):
    """Rotation (world to camera, z up) and centre in metres."""
    turn = rotation(camera["rotation"])
    return turn @ TURN, -turn.T @ np.array(camera["translation"]) / 100 @ TURN


def straight(points, camera):
    """Directions (x, y, 1) of image points, without the lens distortion."""
    matrix, bend = np.array(camera["matrix"]), camera["distortions"][0]
    seen = (points - matrix[:2, 2]) / np.diag(matrix)[:2]
    out = seen
    for _ in range(30):
        out = seen / (1 + bend * (out ** 2).sum(-1, keepdims=True))
    return np.concatenate([out, np.ones_like(out[..., :1])], -1)


def pictured(directions, camera):
    matrix, bend = np.array(camera["matrix"]), camera["distortions"][0]
    flat = directions[..., :2] / directions[..., 2:]
    return flat * (1 + bend * (flat ** 2).sum(-1, keepdims=True)) * np.diag(matrix)[:2] + matrix[:2, 2]


def reflection(points, first, second):
    """What the first camera would see in a mirror halfway to the second one,
    from what the second one saw. A camera that turns about its centre sees the
    same directions, so this is exact."""
    (turn1, centre1), (turn2, centre2) = placed(first), placed(second)
    normal = (centre2 - centre1) / np.linalg.norm(centre2 - centre1)
    world = straight(points[..., :2], second) @ turn2  # as rays from the second camera
    seen = (world - 2 * (world @ normal)[..., None] * normal) @ turn1.T
    out = np.concatenate([pictured(seen, first), points[..., 2:]], -1)
    out[~(seen[..., 2] > 0)] = np.nan
    sides = [0, 1] + [j ^ 1 for j in range(2, 20)]  # a left hand becomes a right one
    return out[..., sides, :]


def mirrors(cameras, hips):
    """Pairs of cameras that can stand for a phone and a mirror: the angle between
    them in degrees, and how far the person is in front of the mirror."""
    out = []
    centres = {c: placed(cameras[c])[1] for c in "12345678"}
    for a, first in centres.items():
        for b, second in centres.items():
            if a == b:
                continue
            u, v = first - np.nanmedian(hips, 0), second - np.nanmedian(hips, 0)
            angle = np.degrees(np.arccos(u[:2] @ v[:2] / np.linalg.norm(u[:2]) / np.linalg.norm(v[:2])))
            before = np.nanmedian(((hips - second) ** 2).sum(1) - ((hips - first) ** 2).sum(1)) / 2 / np.linalg.norm(second - first)
            if 40 < angle < 140:
                out.append((a + b, angle, before))
    return out


def compare(motion, truth, start):
    """Joint distances after the best shift, turn about the vertical and start time."""
    p = np.array([[s["Position"] if s["State"] else [np.nan] * 3 for s in frame] for frame in motion["Frames"]])
    best = None
    for lag in np.arange(start - 10, start + 26, 0.5):
        g = np.clip(lag + np.arange(len(p)) * RATE / motion["FrameRate"], 0, len(truth) - 1.001)
        i = g.astype(int)
        u = (g - i)[:, None, None]
        q = truth[i] * (1 - u) + truth[i + 1] * u
        ok = np.isfinite(p).all(-1) & np.isfinite(q).all(-1)
        a, b = p[ok] - p[ok].mean(0), q[ok] - q[ok].mean(0)
        turn = np.arctan2((a[:, 0] * b[:, 1] - a[:, 1] * b[:, 0]).sum(), (a[:, 0] * b[:, 0] + a[:, 1] * b[:, 1]).sum())
        c, s = np.cos(turn), np.sin(turn)
        far = np.linalg.norm(a @ np.array([[c, s, 0], [-s, c, 0], [0, 0, 1]]) - b, axis=1) * 1000
        if best is None or far.mean() < best[0]:
            best = far.mean(), np.percentile(far, 95), bends(p, q)
    return best


def bends(p, q):
    """Differences of knee and elbow angles in degrees."""
    def bend(x, a, b, c):
        u, v = x[:, a] - x[:, b], x[:, c] - x[:, b]
        return np.degrees(np.arccos(np.clip((u * v).sum(1) / np.linalg.norm(u, axis=1) / np.linalg.norm(v, axis=1), -1, 1)))

    out = []
    for limb in ((10, 12, 14), (11, 13, 15), (2, 4, 6), (3, 5, 7)):
        out.append(np.abs(bend(p, *limb) - bend(q, *limb)))
    return np.concatenate(out)


def solve(solver, result, files, height, *flags):
    """Solves tracks and returns the movement, the report and the code of a refusal."""
    run = subprocess.run([solver, "solve", "-partial", *flags, "-stature", f"{height:.4f}", "-o", result, *files], capture_output=True, text=True)
    if run.returncode:
        return None, None, json.loads(run.stderr.splitlines()[-1]).get("code") or "failed"
    motion = subprocess.run([solver, "export", "-format", "json", result], capture_output=True, text=True, check=True).stdout
    return json.loads(motion), json.loads(run.stdout), ""


def measure_mirrors(options, solver, recordings, chosen):
    def take(name):
        seen, truth, cameras = recordings.get(name)
        height, random, rows = stature(truth), np.random.default_rng(sum(map(ord, name))), []
        start = RATE + int(random.integers(0, options.every))
        kept = np.arange(start, min(start + int(options.seconds * RATE), seen.shape[1]), options.every)
        pairs = [p for p in mirrors(cameras, (truth[kept, 10] + truth[kept, 11]) / 2) if p[2] >= options.before]
        for low, high in ((40, 70), (70, 110), (110, 140)):
            fitting = [p for p in pairs if low <= p[1] < high]
            if not fitting:
                continue
            pair, angle, before = fitting[int(random.integers(0, len(fitting)))]
            first, second = (cameras[c] for c in pair)
            ups = [placed(c)[0] @ np.array([0, 0, 1.0]) + random.normal(size=3) * 0.017 for c in (first, second)]
            ups = [up / np.linalg.norm(up) for up in ups]
            clocks = [kept / RATE + random.uniform(-0.05, 0.05) for _ in pair]
            theirs = [seen[int(c) - 1, kept] for c in pair]
            stem = options.work / f"{name}-{pair}"
            files = {kind: stem.with_name(f"{stem.name}-{kind}.rgk") for kind in ("person", "reflection", "phone")}
            files["person"].write_bytes(track(theirs[0], *first["size"], clocks[0], ups[0]))
            files["reflection"].write_bytes(track(reflection(theirs[1], first, second), *first["size"], clocks[0], ups[0]))
            files["phone"].write_bytes(track(theirs[1], *second["size"], clocks[1], ups[1]))
            for way, names, flags in (("mirror", ("person", "reflection"), ["-mirror"]), ("two phones", ("person", "phone"), [])):
                motion, report, refused = solve(solver, stem.with_name(f"{stem.name}-{way[:3]}.rgm"), [files[n] for n in names], height, *flags)
                row = {"name": name, "layout": pair, "way": way, "angle": angle, "before": before, "refused": refused, "stature": height}
                if motion:
                    row["claimed"], row["notes"] = report["error_mm"], report["notes"]
                    row["error"], row["p95"], _ = compare(motion, truth, RATE)
                rows.append(row)
        return rows

    with ThreadPoolExecutor(options.parallel) as pool:
        rows = sum(pool.map(take, chosen), [])
    (options.work / "results-mirror.json").write_text(json.dumps(rows, indent=1))
    print(f"{len({r['name'] for r in rows})} recordings of {len({r['name'].split('_')[3] for r in rows})} dancers, {options.seconds:g} s each, {RATE // options.every} pictures a second, hips at least {options.before:g} m from the mirror\n")
    print("| takes | n | refused | median mm | 90 % below | worst | claimed | above 1.5 x claim | above 2 x |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |")
    for low, high, label in ((40, 140, "all"), (40, 70, "45 degrees"), (70, 110, "90 degrees"), (110, 140, "135 degrees")):
        for way in ("mirror", "two phones"):
            part = [r for r in rows if r["way"] == way and low <= r["angle"] < high]
            error, claim = (np.array([r[k] for r in part if not r["refused"]]) for k in ("error", "claimed"))
            if len(error):
                print(f"| {way}, {label} | {len(part)} | {len(part) - len(error)} | {np.median(error):.0f} | {np.percentile(error, 90):.0f} | {error.max():.0f} | {np.median(claim):.0f} | {(error > 1.5 * claim).sum()} | {(error > 2 * claim).sum()} |")
    print("\nperson taken for the reflection:", sum("mirror_exchanged" in r.get("notes", []) for r in rows))
    for way in ("mirror", "two phones"):
        print(f"\nrefusals, {way}:", dict(Counter(r["refused"] for r in rows if r["refused"] and r["way"] == way)))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--work", type=Path, required=True, help="folder for results; complete archives placed there are used instead of the network")
    parser.add_argument("--per-genre", type=int, default=12, help="recordings per dance genre, of ten genres")
    parser.add_argument("--seconds", type=float, default=6, help="length of a take")
    parser.add_argument("--every", type=int, default=4, help="use every n-th picture of 60 a second")
    parser.add_argument("--wrong-phone", action="store_true", help="let the second phone of three or four film another dancer all the time")
    parser.add_argument("--mirror", action="store_true", help="let one camera and a mirror stand for two cameras")
    parser.add_argument("--before", type=float, default=0.3, help="with --mirror: least distance in metres between the hips and the mirror")
    parser.add_argument("--parallel", type=int, default=4)
    options = parser.parse_args()
    options.work.mkdir(parents=True, exist_ok=True)
    solver = options.work / "rangle-motion"
    subprocess.run(["go", "build", "-o", solver, "./cmd/rangle-motion"], cwd=REPOSITORY, check=True)
    recordings, chosen = Recordings(options.work), []
    for genre in GENRES:
        names = [name for name in recordings.names if name.startswith(genre)]
        chosen += [str(name) for name in np.random.default_rng(7).choice(names, min(options.per_genre, len(names)), replace=False)]

    def take(name):
        seen, truth, cameras = recordings.get(name)
        height, rows = stature(truth), []
        if options.wrong_phone:
            other = recordings.get(chosen[chosen.index(name) - 1])[0]
            frames = min(seen.shape[1], other.shape[1])
            seen, truth, other = seen[:, :frames], truth[:frames], other[:, :frames]
        for layout in sum((LAYOUTS[count] for count in LAYOUTS if count > 2 or not options.wrong_phone), []):
            random, files = np.random.default_rng(sum(map(ord, name + layout))), []
            stem = options.work / (f"{name}-{layout}" + ("-wrong" if options.wrong_phone else ""))
            for c in layout:
                camera, start = cameras[c], RATE + int(random.integers(0, options.every))
                kept = np.arange(start, min(start + int(options.seconds * RATE), seen.shape[1]), options.every)
                up = rotation(camera["rotation"]) @ np.array([0, 1.0, 0]) + random.normal(size=3) * 0.017
                files.append(stem.with_name(f"{stem.name}-{c}.rgk"))
                source = other if options.wrong_phone and c == layout[1] else seen
                files[-1].write_bytes(track(source[int(c) - 1, kept], *camera["size"], kept / RATE + random.uniform(-0.05, 0.05), up / np.linalg.norm(up)))
            result = stem.with_name(stem.name + ".rgm")
            motion, report, refused = solve(solver, result, files, height)
            row = {"name": name, "layout": layout, "refused": refused, "stature": height}
            if motion:
                row["claimed"], row["used"] = report["error_mm"], len(report["cameras"])
                row["error"], row["p95"], angles = compare(motion, truth, RATE)
                row["angle"], row["angle95"] = float(np.nanmedian(angles)), float(np.nanpercentile(angles, 95))
            rows.append(row)
        return rows

    if options.mirror:
        measure_mirrors(options, solver, recordings, chosen)
        return
    with ThreadPoolExecutor(options.parallel) as pool:
        rows = sum(pool.map(take, chosen), [])
    (options.work / ("results-wrong.json" if options.wrong_phone else "results.json")).write_text(json.dumps(rows, indent=1))

    def line(label, part):
        good = [r for r in part if not r["refused"]]
        if not good:
            print(f"| {label} | {len(part)} | {len(part)} | - | - | - | - | - |")
            return
        error, claim = np.array([r["error"] for r in good]), np.array([r["claimed"] for r in good])
        print(f"| {label} | {len(part)} | {len(part) - len(good)} | {np.median(error):.0f} | {np.percentile(error, 90):.0f} | {error.max():.0f} | {np.median(claim):.0f} | {(error > 1.5 * claim).sum()} |")

    print(f"{len(chosen)} recordings of {len({n.split('_')[3] for n in chosen})} dancers, {options.seconds:g} s each, {RATE // options.every} pictures a second\n")
    print("| takes | n | refused | median mm | 90 % below | worst | claimed | above 1.5 x claim |\n| --- | --- | --- | --- | --- | --- | --- | --- |")
    for count, layouts in LAYOUTS.items():
        if part := [r for r in rows if r["layout"] in layouts]:
            line(f"{count} cameras", part)
    if options.wrong_phone:
        print("\nused phones:", dict(Counter(f"{r['used']} of {len(r['layout'])}" for r in rows if not r["refused"])))
        print("refusals:", dict(Counter(r["refused"] for r in rows if r["refused"])))
        return
    for genre, label in GENRES.items():
        line(f"3 cameras, {label}", [r for r in rows if r["layout"] in LAYOUTS[3] and r["name"].startswith(genre)])
    print("\nrefusals:", dict(Counter(r["refused"] for r in rows if r["refused"])))
    for count, layouts in LAYOUTS.items():
        good = [r for r in rows if r["layout"] in layouts and not r["refused"]]
        print(f"{count} cameras, knee and elbow angles: median difference {np.median([r['angle'] for r in good]):.1f} degrees, 95th percentile of a take {np.median([r['angle95'] for r in good]):.0f} degrees")


if __name__ == "__main__":
    main()
