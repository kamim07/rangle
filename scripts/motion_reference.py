"""What the scripts that compare motion/ with a reference have in common."""
import http.client
import io
import json
import os
import re
import subprocess
import sys
import urllib.request
from pathlib import Path

import numpy as np

REPOSITORY = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(REPOSITORY / "clients/python"))
import rgm  # noqa: E402

# What detectors usually see of a person, as shares of the height.
USUAL = {part: float(share) for part, share in re.findall(r'\{"(\w+)", [\d.]+, ([\d.]+)\}', (REPOSITORY / "motion/skeleton.go").read_text())}
JOINTS = {1: 0, 2: 5, 3: 6, 4: 7, 5: 8, 6: 9, 7: 10, 10: 11, 11: 12, 12: 13, 13: 14, 14: 15, 15: 16}  # rangle: COCO


class Remote(io.RawIOBase):
    """A published file, read in pieces."""

    def __init__(self, url):
        self.url, self.position = url, 0
        self.length = int(self.piece(0, 1)[1].split("/")[1])

    def piece(self, first, count):
        request = urllib.request.Request(self.url, headers={"Range": f"bytes={first}-{first + count - 1}"})
        for attempt in range(4):
            try:
                with urllib.request.urlopen(request, timeout=120) as response:
                    return response.read(), response.headers["Content-Range"]
            except (OSError, http.client.HTTPException):
                if attempt == 3:
                    raise

    def seekable(self):
        return True

    readable = seekable

    def tell(self):
        return self.position

    def seek(self, offset, whence=io.SEEK_SET):
        self.position = offset + (0, self.position, self.length)[whence]
        return self.position

    def readinto(self, buffer):
        count = max(0, min(len(buffer), self.length - self.position))
        if count:
            buffer[:count] = self.piece(self.position, count)[0]
        self.position += count
        return count


def ours(points):
    """COCO's 17 points as rangle's 20 joints: the head is the middle of the ears, hands and feet stay unknown."""
    out = np.full(points.shape[:-2] + (20, 3), np.nan)
    for joint, theirs in JOINTS.items():
        out[..., joint, :] = points[..., theirs, :]
    out[..., 0, :] = (points[..., 3, :] + points[..., 4, :]) / 2
    if points.ndim == 4:
        out[..., 0, 2] = np.minimum(points[..., 3, 2], points[..., 4, 2])
    return out


def joints_of(seen):
    """What check-motion-accuracy.mjs wrote about one camera, with zeros for joints it did not see."""
    return np.array([[point or [0] * 3 for point in person or [None] * 20] for person in seen["joints"]], float)


def rotation(w):
    """The matrix of a turn about the axis w by its length in radians."""
    angle = np.linalg.norm(w)
    if angle < 1e-12:
        return np.eye(3)
    k = np.asarray(w) / angle
    cross = np.array([[0, -k[2], k[1]], [k[2], 0, -k[0]], [-k[1], k[0], 0]])
    return np.eye(3) + np.sin(angle) * cross + (1 - np.cos(angle)) * cross @ cross


def between(rows, at):
    """Rows of an array at places between two of them."""
    first = at.astype(int)
    share = (at - first)[:, None, None]
    return rows[first] * (1 - share) + rows[first + 1] * share


def at(times, places, wanted):
    """Places between two rows of the reference; nothing across holes above 0.1 s."""
    k = np.clip(np.searchsorted(times, wanted, side="right") - 1, 0, len(times) - 2)
    share = (wanted - times[k]) / (times[k + 1] - times[k])
    out = places[k] * (1 - share)[:, None, None] + places[k + 1] * share[:, None, None]
    out[(share < 0) | (share > 1) | (times[k + 1] - times[k] > 0.1)] = np.nan
    return out


def read_trc(path):
    """Times and places by name, in metres and with z upwards, of a TRC file with y upwards."""
    lines = [line.split("\t") for line in Path(path).read_text("utf-8", "replace").splitlines()]
    scale = {"mm": 0.001, "m": 1.0}[dict(zip(lines[1], lines[2]))["Units"].strip()]
    names = [name.strip() for name in lines[3][2:] if name.strip()]
    rows = np.array([[float(x) if x.strip() else np.nan for x in (line + [""] * 3 * len(names))[1:2 + 3 * len(names)]] for line in lines[5:] if line[0].strip()])
    places = rows[:, 1:].reshape(len(rows), -1, 3)[..., [0, 2, 1]] * [1, -1, 1] * scale
    return rows[:, 0], dict(zip(names, places.swapaxes(0, 1)))


def detected(points, at):
    """Detections (x, y, confidence) between two pictures, as sure as the weaker one."""
    first, out = at.astype(int), between(points, at)
    out[..., 2] = np.minimum(points[first][..., 2], points[first + 1][..., 2])
    return out


def track(points, width, height, times, up, clock=0.03):
    """What a phone sends. clock is the error that it states; whoever gives times that no other phone shares must not leave it out."""
    def sent(x, y, confidence):
        if not (0 <= x <= width and 0 <= y <= height and confidence > 0):  # which is also so for NaN
            return None
        # Rounded here, because detectors often report halves of a step. Another way to round them moves the results a little.
        x, y, confidence = round(x / width * 65535), round(y / height * 65535), round(min(confidence, 1) * 255)
        return [x / 65535 * width, y / 65535 * height, confidence / 255] if confidence > 0 else None

    joints = [[sent(*joint) for joint in row] for row in points]
    return rgm.write_track(rgm.Track(width, height, times[0], clock, list(up), [time - times[0] for time in times], joints))


def stature(truth):
    """The height of somebody whose height nobody published: it fits legs, trunk and neck, with what detectors usually see (motion/skeleton.go)."""
    def length(a, b):
        return np.nanmedian(np.linalg.norm(a - b, axis=1))

    def middle(a, b):
        return (truth[:, a] + truth[:, b]) / 2

    legs = sum(length(truth[:, a], truth[:, b]) for a, b in ((10, 12), (11, 13), (12, 14), (13, 15))) / 2
    return (legs + length(middle(10, 11), middle(2, 3)) + length(middle(2, 3), truth[:, 0])) / sum(USUAL[part] for part in ("thigh", "shank", "trunk", "neck"))


def build_solver(work):
    solver = work.resolve() / "rangle-motion"  # the command below runs elsewhere
    subprocess.run(["go", "build", "-o", solver, "./cmd/rangle-motion"], cwd=REPOSITORY, check=True)
    return solver


def solve(solver, stem, tracks, stature, *flags):
    """Writes tracks and what the solver makes of them to files that begin with stem.

    Returns the path of the movement, the report, the reason of a refusal and the
    processor seconds. A refusal leaves neither movement nor report."""
    result, files = stem.with_name(f"{stem.name}.rgm"), []
    for number, data in enumerate(tracks):
        files.append(stem.with_name(f"{stem.name}-{number}.rgk"))
        files[-1].write_bytes(data)
    process = subprocess.Popen([solver, "solve", *flags, "-stature", f"{stature:.4f}", "-o", result, *files], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    out, errors = process.stdout.read(), process.stderr.read()
    _, status, usage = os.wait4(process.pid, 0)
    process.returncode, spent = os.waitstatus_to_exitcode(status), usage.ru_utime + usage.ru_stime
    if process.returncode:
        said = json.loads(errors.splitlines()[-1])
        return None, None, said.get("reason") or said.get("code") or "failed", spent
    return result, json.loads(out), "", spent


def movement(path):
    """A file as rgm.Motion, and its places as an array with NaN for missing joints."""
    m = rgm.read_motion(Path(path).read_bytes())
    return m, np.array([[p or [np.nan] * 3 for p in frame] for frame in m.positions], float)


def fit(p, q):
    """Distances of the joints in metres after the best shift and turn about the vertical, NaN where p or q lacks one."""
    ok = np.isfinite(p).all(-1) & np.isfinite(q).all(-1)
    far = np.full(ok.shape, np.nan)
    if ok.any():
        a, b = p[ok] - p[ok].mean(0), q[ok] - q[ok].mean(0)
        turn = np.arctan2((a[:, 0] * b[:, 1] - a[:, 1] * b[:, 0]).sum(), (a[:, 0] * b[:, 0] + a[:, 1] * b[:, 1]).sum())
        c, s = np.cos(turn), np.sin(turn)
        far[ok] = np.linalg.norm(a @ np.array([[c, s, 0], [-s, c, 0], [0, 0, 1]]) - b, axis=1)
    return far


def angle(points, a, b, c):
    """The angle at the middle one of three joints in degrees, for every frame."""
    a, b, c = (points[:, rgm.JOINTS.index(name)] for name in (a, b, c))
    u, v = a - b, c - b
    with np.errstate(invalid="ignore"):
        return np.degrees(np.arccos(np.clip((u * v).sum(1) / np.linalg.norm(u, axis=1) / np.linalg.norm(v, axis=1), -1, 1)))


def bends(points):
    """All knee and elbow angles."""
    limbs = [("hip", "knee", "ankle"), ("shoulder", "elbow", "wrist")]
    return np.concatenate([angle(points, *(f"{side}_{joint}" for joint in limb)) for limb in limbs for side in ("left", "right")])
