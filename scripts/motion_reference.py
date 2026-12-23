"""What the scripts that compare motion/ with a reference have in common."""
import json
import os
import subprocess
import sys
from pathlib import Path

import numpy as np

REPOSITORY = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(REPOSITORY / "clients/python"))
import rgm  # noqa: E402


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
