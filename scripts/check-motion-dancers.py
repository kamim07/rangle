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
no new detections, only a change of coordinates (see reflection below). Nobody
can walk or reach through a mirror, so only pairs are used in which all joints
stay in front of it all the time, and the hips by at least 0.15 m. A mirror is
never late either, so the second camera is read at the instants of the first;
cameras that are off by more than a tenth of a second are left out.
The same two cameras are then solved as two phones, for comparison, and the
recording at the mirror is spoiled in the ways that a tracker, a class or a
forgotten option spoil it.

With --free-clocks no phone has compared its clock with another: every phone
starts and stops at a random moment, up to 8 s apart and with at least 4 s in
common, has its own picture rate and writes what its own clock shows, 2 s off
(standard deviation). The same takes are solved once more without any clock.
Dances follow a beat and repeat their steps, so a wrong shift often looks almost
right; that is what this is about.

Needs Python with numpy, and Go. Reads about 1.6 MB per recording from the
published archives. Nothing it downloads belongs in Git.
"""
import argparse
import io
import itertools
import json
import os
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


HOUR = 3600
NO_CLOCK, OWN_CLOCK = 1, 2  # seconds; what a track says about clocks that were never compared, see motion/track.go


def track(points, width, height, times, up, clock=0.03):
    """clock is the error that the track states. Whoever gives times that no other phone shares must not leave it out."""
    out = b"RANGLEK1" + struct.pack("<HHHBB3ffd", width, height, len(points), 20, 1, *up, clock, times[0])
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


def mirrors(cameras, joints):
    """Pairs of cameras that can stand for a phone and a mirror: the angle between
    them in degrees, how far the hips are in front of the mirror at least and most
    of the time, and the same for the joint that comes closest."""
    out, hips = [], (joints[:, 10] + joints[:, 11]) / 2
    centres = {c: placed(cameras[c])[1] for c in "12345678"}
    for a, first in centres.items():
        for b, second in centres.items():
            if a == b:
                continue
            u, v = first - np.nanmedian(hips, 0), second - np.nanmedian(hips, 0)
            angle = np.degrees(np.arccos(u[:2] @ v[:2] / np.linalg.norm(u[:2]) / np.linalg.norm(v[:2])))
            towards = (second - first) / np.linalg.norm(second - first)
            before, all_ = ((first + second) / 2 - hips) @ towards, ((first + second) / 2 - joints) @ towards
            if 40 < angle < 140:
                out.append((a + b, angle, np.nanmin(before), np.nanmedian(before), np.nanmin(all_)))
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
    """Solves tracks and returns the movement, the report and the reason of a refusal."""
    run = subprocess.run([solver, "solve", "-partial", *flags, "-stature", f"{height:.4f}", "-o", result, *files], capture_output=True, text=True)
    if run.returncode:
        said = json.loads(run.stderr.splitlines()[-1])
        return None, None, said.get("reason") or said.get("code") or "failed"
    motion = subprocess.run([solver, "export", "-format", "json", result], capture_output=True, text=True, check=True).stdout
    return json.loads(motion), json.loads(run.stdout), ""


def sampled(points, frames):
    """Detections between two pictures."""
    first = frames.astype(int)
    share = (frames - first)[:, None, None]
    out = points[first] * (1 - share) + points[first + 1] * share
    out[..., 2] = np.minimum(points[first][..., 2], points[first + 1][..., 2])
    return out


SPOILED = {"tenth": "exchanged for a tenth of the take", "third": "exchanged for a third", "often": "exchanged again and again, a quarter in all",
           "other": "reflection of another dancer in step", "flipped": "reflection flipped already", "forgotten": "without -mirror"}


def spoiled(way, person, reflection, other, width, random):
    """The two tracks as somebody may hand them over by mistake."""
    one, two, count = person.copy(), reflection.copy(), len(person)
    wrong = np.zeros(count, bool)
    if way in ("tenth", "third"):
        length = count // {"tenth": 10, "third": 3}[way]
        start = int(random.integers(count // 10, count * 9 // 10 - length))
        wrong[start:start + length] = True
    while way == "often" and wrong.mean() < 0.25:
        start = int(random.integers(0, count))
        wrong[start:start + int(random.integers(2, 13))] = True
    one[wrong], two[wrong] = reflection[wrong], person[wrong]
    if way == "other":
        two = other
    if way == "flipped":
        two = reflection[:, [0, 1] + [j ^ 1 for j in range(2, 20)]]
        two[..., 0] = width - two[..., 0]
    return one, two


def measure_mirrors(options, solver, recordings, chosen):
    # The same choreography to the same music, by another dancer.
    same = {}
    for name in recordings.names:
        genre, kind, _, _, music, steps = name.split("_")
        if kind == "sBM":
            same.setdefault((genre, music, steps), []).append(name)

    def aligned(name):
        """Detections, reference, cameras, and by how many pictures each camera is ahead, if it fits the reference and is not far off."""
        seen, truth, cameras = recordings.get(name)
        ahead = {c: skew(cameras[c], seen[int(c) - 1], truth) for c in "12345678"}
        return seen, truth, cameras, {c: at for c, (at, misses) in ahead.items() if misses <= 10 and abs(at) <= RATE / 10}

    def read(seen, camera, frames):
        return sampled(seen[int(camera) - 1], frames) if frames[0] >= 0 and frames[-1] < seen.shape[1] - 1 else None

    def take(name):
        seen, truth, cameras, ahead = aligned(name)
        height, random, rows = stature(truth), np.random.default_rng(sum(map(ord, name))), []
        start = RATE + int(random.integers(0, options.every))
        kept = np.arange(start, min(start + int(options.seconds * RATE), seen.shape[1]), options.every)
        pairs = [p for p in mirrors(cameras, truth[kept]) if p[2] >= options.before and p[4] >= 0 and set(p[0]) <= set(ahead)]
        partner = next((n for n in same.get((name.split("_")[0], *name.split("_")[4:]), []) if n.split("_")[3] != name.split("_")[3]), None)
        for low, high in ((40, 70), (70, 110), (110, 140)):
            fitting = [p for p in pairs if low <= p[1] < high]
            if not fitting:
                continue
            pair, angle, least, before, _ = fitting[int(random.integers(0, len(fitting)))]
            first, second = (cameras[c] for c in pair)
            theirs = [seen[int(pair[0]) - 1, kept], read(seen, pair[1], kept + ahead[pair[0]] - ahead[pair[1]])]
            if theirs[1] is None:
                continue
            ups = [placed(c)[0] @ np.array([0, 0, 1.0]) + random.normal(size=3) * 0.017 for c in (first, second)]
            ups = [up / np.linalg.norm(up) for up in ups]
            clocks = [kept / RATE + random.uniform(-0.05, 0.05) for _ in pair]
            shown = reflection(theirs[1], first, second)
            takes = {"mirror": ((theirs[0], shown), ["-mirror"]), "two phones": (theirs, [])}
            other = None
            if partner:
                their_seen, _, _, their_ahead = aligned(partner)
                if pair[1] in their_ahead:
                    other = read(their_seen, pair[1], kept + ahead[pair[0]] - their_ahead[pair[1]])
            for way in SPOILED:
                if way != "other" or other is not None:
                    tracks = spoiled(way, theirs[0], shown, other if other is None else reflection(other, first, second), first["size"][0], random)
                    takes[way] = tracks, [] if way == "forgotten" else ["-mirror"]
            for way, (tracks, flags) in takes.items():
                stem, files = options.work / f"{name}-{pair}-{way.split()[0]}", []
                for k, points in enumerate(tracks):
                    phones = way == "two phones" and k == 1
                    files.append(stem.with_name(f"{stem.name}-{k}.rgk"))
                    files[-1].write_bytes(track(points, *(second if phones else first)["size"], clocks[1 if phones else 0], ups[1 if phones else 0]))
                motion, report, refused = solve(solver, stem.with_name(stem.name + ".rgm"), files, height, *flags)
                row = {"name": name, "layout": pair, "way": way, "angle": angle, "least": least, "before": before, "refused": refused, "stature": height}
                if motion:
                    row["claimed"], row["notes"], row["fit"] = report["error_mm"], report["notes"], [c["fit_pixels"] for c in report["cameras"]]
                    row["error"], row["p95"], _ = compare(motion, truth, RATE + round(ahead[pair[0]]))
                rows.append(row)
        return rows

    with ThreadPoolExecutor(options.parallel) as pool:
        rows = sum(pool.map(take, chosen), [])
    (options.work / "results-mirror.json").write_text(json.dumps(rows, indent=1))
    print(f"{len({r['name'] for r in rows})} of {len(chosen)} recordings, {len({r['name'].split('_')[3] for r in rows})} dancers, {options.seconds:g} s each, {RATE // options.every} pictures a second, no joint ever behind the mirror and the hips at least {options.before:g} m before it\n")
    print("| takes | n | refused | median mm | 90 % below | worst | claimed | above 1.5 x claim | above 2 x |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |")

    def line(label, part):
        error, claim = (np.array([r[k] for r in part if not r["refused"]]) for k in ("error", "claimed"))
        if len(error):
            print(f"| {label} | {len(part)} | {len(part) - len(error)} | {np.median(error):.0f} | {np.percentile(error, 90):.0f} | {error.max():.0f} | {np.median(claim):.0f} | {(error > 1.5 * claim).sum()} | {(error > 2 * claim).sum()} |")
        elif part:
            print(f"| {label} | {len(part)} | {len(part)} | - | - | - | - | - | - |")

    for low, high, label in ((40, 140, "all"), (40, 70, "45 degrees"), (70, 110, "90 degrees"), (110, 140, "135 degrees")):
        for way in ("mirror", "two phones"):
            line(f"{way}, {label}", [r for r in rows if r["way"] == way and low <= r["angle"] < high])
    for way, label in SPOILED.items():
        line(f"mirror, {label}", [r for r in rows if r["way"] == way])
    for way in ("mirror", "two phones", *SPOILED):
        part = [r for r in rows if r["way"] == way]
        print(f"\n{way}: refused {dict(Counter(r['refused'] for r in part if r['refused']))}, notes {dict(Counter(n for r in part for n in r.get('notes', [])))}")


def skew(camera, seen, truth):
    """How many frames the pictures of a camera are ahead of the reference, and how well they then fit, in pixels.

    A few of the published cameras are up to two seconds off."""
    at = rotation(camera["rotation"]) @ (truth * 100 @ np.array([[1.0, 0, 0], [0, 0, -1], [0, 1, 0]])).reshape(-1, 3).T + np.array(camera["translation"], float).reshape(3, 1)
    at = np.array(camera["matrix"]) @ at
    at = (at[:2] / at[2]).T.reshape(truth.shape[0], -1, 2)

    def misses(ahead):
        kept = np.arange(max(0, -int(np.floor(ahead))), min(len(truth), len(truth) - int(np.floor(ahead)) - 1), 5)
        first, share = kept + int(np.floor(ahead)), ahead % 1
        return np.nanmedian(np.linalg.norm(at[first] * (1 - share) + at[first + 1] * share - seen[kept, :, :2], axis=2))

    near = min(np.arange(-150, 151, 3), key=misses)
    best = min(np.arange(near - 3, near + 3.1, 0.5), key=misses)
    return best, misses(best)


def alone(random, frames, count, together=True):
    """First and last frame of phones that are started and stopped by hand, or of one that missed what the others saw."""
    while True:
        start = random.uniform(0, min(8, frames / RATE - 4.2), count)
        stop = np.minimum(start + random.uniform(4.2, 25, count), frames / RATE - 0.1)
        if not together:
            start[0], stop[0] = (0, start[1:].min()) if random.random() < 0.5 else (stop[1:].max(), frames / RATE - 0.1)
            stop[0] = min(stop[0], start[0] + 25)
        if (stop - start).min() >= 4 and (not together or stop.min() - start.max() >= 4):
            return (start * RATE).astype(int), (stop * RATE).astype(int)


def run(command):
    """The exit code, both outputs and the processor time of a run."""
    process = subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    out, errors = process.stdout.read(), process.stderr.read()
    _, status, usage = os.wait4(process.pid, 0)
    process.returncode = os.waitstatus_to_exitcode(status)
    return process.returncode, out, errors, usage.ru_utime + usage.ru_stime


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--work", type=Path, required=True, help="folder for results; complete archives placed there are used instead of the network")
    parser.add_argument("--per-genre", type=int, default=12, help="recordings per dance genre, of ten genres")
    parser.add_argument("--seconds", type=float, default=6, help="length of a take")
    parser.add_argument("--every", type=int, default=4, help="use every n-th picture of 60 a second")
    parser.add_argument("--wrong-phone", action="store_true", help="let the second phone of three or four film another dancer all the time")
    parser.add_argument("--mirror", action="store_true", help="let one camera and a mirror stand for two cameras")
    parser.add_argument("--before", type=float, default=0.15, help="with --mirror: distance in metres that the hips keep to the mirror all the time")
    parser.add_argument("--draw", type=int, default=7, help="which recordings are chosen at random")
    parser.add_argument("--without", type=Path, nargs="*", default=[], help="files results*.json of earlier runs, whose recordings are not chosen again")
    parser.add_argument("--free-clocks", action="store_true", help="phones that never compared their clocks")
    parser.add_argument("--parallel", type=int, default=4)
    options = parser.parse_args()
    options.work = options.work.resolve()
    options.work.mkdir(parents=True, exist_ok=True)
    solver = options.work / "rangle-motion"
    subprocess.run(["go", "build", "-o", solver, "./cmd/rangle-motion"], cwd=REPOSITORY, check=True)
    recordings, chosen = Recordings(options.work), []
    before = {row["name"] for file in options.without for row in json.loads(file.read_text())}
    for genre in GENRES:
        names = [name for name in recordings.names if name.startswith(genre) and name not in before]
        chosen += [str(name) for name in np.random.default_rng(options.draw).choice(names, min(options.per_genre, len(names)), replace=False)]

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

    def take_alone(name):
        seen, truth, cameras = recordings.get(name)
        height, rows = stature(truth), []
        ahead, misses = {}, {}
        for c in "12345678":
            ahead[c], misses[c] = skew(cameras[c], seen[int(c) - 1], truth)
        if max(misses.values()) > 10:
            return [{"name": name, "mode": "unusable"}]
        for layout, mode in itertools.product(sum(LAYOUTS.values(), []), ("alone", "clockless", "stated", "apart")):
            if mode == "apart" and len(truth) < 9 * RATE:
                continue  # too short for two recordings of 4 s after each other
            random, files = np.random.default_rng(sum(map(ord, name + layout))), []
            start, stop = alone(random, len(truth), len(layout), mode != "apart")
            clocks = np.random.default_rng(sum(map(ord, name + layout)) + 1)
            # When each phone began by a clock that is right, and by its own.
            began = np.array([first + ahead[c] for c, first in zip(layout, start)]) / RATE + clocks.uniform(0, HOUR)
            zeros = {"alone": (began + clocks.normal(0, OWN_CLOCK, len(layout))) % HOUR, "clockless": began * 0, "stated": start / RATE + random.uniform(-0.05, 0.05, len(layout))}
            zeros["apart"] = zeros["alone"]
            stem = options.work / f"{name}-{layout}-{mode}"
            for c, first, last, zero in zip(layout, start, stop, zeros[mode]):
                kept = np.arange(first, last, random.choice([1, 2, 4]))
                up = rotation(cameras[c]["rotation"]) @ np.array([0, 1.0, 0]) + random.normal(size=3) * 0.017
                files.append(stem.with_name(f"{stem.name}-{c}.rgk"))
                files[-1].write_bytes(track(seen[int(c) - 1, kept], *cameras[c]["size"], (kept - first) / RATE + zero, up / np.linalg.norm(up), {"stated": 0.03, "clockless": NO_CLOCK}.get(mode, OWN_CLOCK)))
            result = stem.with_name(stem.name + ".rgm")
            code, out, errors, spent = run([solver, "solve", "-partial", "-stature", f"{height:.4f}", *(["-free-clocks"] if mode != "stated" else []), "-o", result, *files])
            row = {"name": name, "layout": layout, "mode": mode, "refused": "", "stature": height, "processor": spent}
            rows.append(row)
            if code:
                said = json.loads(errors.splitlines()[-1])
                row["refused"], row["reason"] = said.get("code") or "failed", said.get("reason")
                continue
            report = json.loads(out)
            row["claimed"], row["used"] = report["error_mm"], len(report["cameras"])
            used = [c["track"] for c in report["cameras"]]
            if mode != "stated":
                late = np.array([c["clock_shift_ms"] for c in report["cameras"]]) / 1000 - (zeros[mode] - began)[used]
                late = (late - late[0] + HOUR / 2) % HOUR - HOUR / 2
                # One phone missed what the others saw, so whoever uses it is wrong.
                row["off"] = 1e6 if mode == "apart" and 0 in used else float(np.abs(late).max() * 1000)
            if mode != "apart":
                motion = json.loads(subprocess.run([solver, "export", "-format", "json", result], capture_output=True, text=True, check=True).stdout)
                row["error"], row["p95"], _ = compare(motion, truth, int(max(start[c] + ahead[layout[c]] for c in used)))
        return rows

    if options.mirror:
        measure_mirrors(options, solver, recordings, chosen)
        return
    with ThreadPoolExecutor(options.parallel) as pool:
        rows = sum(pool.map(take_alone if options.free_clocks else take, chosen), [])
    (options.work / ("results-wrong.json" if options.wrong_phone else "results-clocks.json" if options.free_clocks else "results.json")).write_text(json.dumps(rows, indent=1))

    def line(label, part):
        good = [r for r in part if not r["refused"]]
        if not good:
            print(f"| {label} | {len(part)} | {len(part)} | - | - | - | - | - |")
            return
        error, claim = np.array([r["error"] for r in good]), np.array([r["claimed"] for r in good])
        print(f"| {label} | {len(part)} | {len(part) - len(good)} | {np.median(error):.0f} | {np.percentile(error, 90):.0f} | {error.max():.0f} | {np.median(claim):.0f} | {(error > 1.5 * claim).sum()} |")

    heading = "| takes | n | refused | median mm | 90 % below | worst | claimed | above 1.5 x claim |\n| --- | --- | --- | --- | --- | --- | --- | --- |"
    if options.free_clocks:
        unusable = [r["name"] for r in rows if r["mode"] == "unusable"]
        rows = [r for r in rows if r["mode"] != "unusable"]
        print(f"{len(chosen) - len(unusable)} recordings of {len({r['name'].split('_')[3] for r in rows})} dancers. Left out because the published reference misses the pictures of a camera by more than 10 pixels: {', '.join(unusable) or 'none'}\n")
        ways = (("alone", "found by the movement and the phones' clocks"), ("clockless", "found by the movement alone"), ("stated", "known to 50 ms"))
        print("| phones | clocks | n | within 30 ms | 30 to 100 ms | wrong | clocks refused | refused later |\n| --- | --- | --- | --- | --- | --- | --- | --- |")
        for (count, layouts), (mode, label) in itertools.product(LAYOUTS.items(), ways[:2]):
            part = [r for r in rows if r["layout"] in layouts and r["mode"] == mode]
            off = np.array([r["off"] for r in part if not r["refused"]])
            clocks = sum(r.get("reason") in ("same_again", "not_together", "other_time", "clock_off", "little_seen", "few_pictures") for r in part)
            print(f"| {count} | {label} | {len(part)} | {(off <= 30).sum()} | {((off > 30) & (off <= 100)).sum()} | {(off > 100).sum()} | {clocks} | {len(part) - len(off) - clocks} |")
        print("\n| phones, one missed it all | n | accepted with that one |\n| --- | --- | --- |")
        for count, layouts in LAYOUTS.items():
            apart = [r for r in rows if r["layout"] in layouts and r["mode"] == "apart"]
            print(f"| {count} | {len(apart)} | {sum(not r['refused'] and r['off'] > 100 for r in apart)} |")
        print("\n" + heading)
        for (count, layouts), (mode, label) in itertools.product(LAYOUTS.items(), ways):
            line(f"{count} cameras, clocks {label}", [r for r in rows if r["layout"] in layouts and r["mode"] == mode])
        for count, layouts in LAYOUTS.items():
            alone_, stated = (np.array([r["processor"] for r in rows if r["layout"] in layouts and r["mode"] == mode]) for mode in ("alone", "stated"))
            print(f"\n{count} cameras, processor seconds: median {np.median(alone_):.1f}, longest {alone_.max():.1f}; with known clocks {np.median(stated):.1f} and {stated.max():.1f}")
        for mode, label in ways:
            print(f"\nrefusals, clocks {label}:", dict(Counter(r.get("reason") or r["refused"] for r in rows if r["refused"] and r["mode"] == mode)))
        return
    print(f"{len(chosen)} recordings of {len({n.split('_')[3] for n in chosen})} dancers, {options.seconds:g} s each, {RATE // options.every} pictures a second\n")
    print(heading)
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
