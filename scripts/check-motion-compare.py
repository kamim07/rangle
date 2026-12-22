#!/usr/bin/env python3
"""Movements of real dancers for calibrating and checking motion/compare.

Uses AIST++ like check-motion-dancers.py, which reads and explains the data. In
its basic dances three dancers of a genre perform the same choreographies, each
to pieces of music of different speed. From every chosen performance this script
writes what two to four phones would have made of it, once for every layout, and
the published reference. Layouts without a common camera give pairs of movements
whose true difference is zero; other pairs differ as people do.

  python3 scripts/check-motion-compare.py --work /tmp/motion-compare
  go test ./motion/compare -run Dancers -v -compare.dancers /tmp/motion-compare

Needs Python with numpy, and Go. Nothing it writes belongs in Git.
"""
import argparse
import importlib.util
import random
import struct
import subprocess
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("dancers", HERE / "check-motion-dancers.py")
dancers = importlib.util.module_from_spec(spec)
spec.loader.exec_module(dancers)

LAYOUTS = ["137", "248", "1357", "13", "28"]
CHOREOGRAPHIES = ["ch01", "ch03", "ch05", "ch07", "ch09"]
# The three dancers of a genre share some pieces of music in pairs. Of these the
# first and second share number 0, the first and third 3, the second and third 5.
MUSIC = [("0", "3"), ("0", "5"), ("3", "5")]
LIMBS = [(2, 3), (10, 11), (2, 4), (3, 5), (4, 6), (5, 7), (10, 12), (11, 13), (12, 14), (13, 15), (2, 10), (3, 11), (0, 1)]
EVERY = 4  # 15 pictures a second


def reference(points):
    """The published movement as a plain RGM file of 30 poses a second."""
    points = points[dancers.RATE::2][:1800].copy()
    with np.errstate(invalid="ignore"):
        points[..., 2] -= np.nanmin(points[..., 14:16, 2]) - 0.05
    known = np.isfinite(points).all(-1)
    for a, b in LIMBS:  # the reference has moments of its own in which a body part has no human length
        length = np.linalg.norm(points[:, a] - points[:, b], axis=1)
        with np.errstate(invalid="ignore"):
            known[np.abs(np.log(length / np.nanmedian(length))) > 0.5] = False
    points[~known] = -32.768
    out = b"RANGLEM1" + struct.pack("<HBBfHBB", len(points), 20, 0, 30, 0, 9, int(known.mean() * 100))
    out += np.round(points * 1000).astype("<i2").tobytes()
    for row in known:
        out += int(sum(1 << j for j, k in enumerate(row) if k)).to_bytes(3, "little")
    return out


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--work", type=Path, required=True, help="folder for results; complete archives placed there are used instead of the network")
    parser.add_argument("--advanced", type=int, default=3, help="free performances per dancer besides the shared choreographies")
    parser.add_argument("--performances", type=int, default=300, help="how many of all these are used, chosen at random")
    parser.add_argument("--seconds", type=float, default=15, help="longest take")
    parser.add_argument("--parallel", type=int, default=2)
    options = parser.parse_args()
    options.work.mkdir(parents=True, exist_ok=True)
    solver = options.work / "rangle-motion"
    subprocess.run(["go", "build", "-o", solver, "./cmd/rangle-motion"], cwd=dancers.REPOSITORY, check=True)
    recordings, chosen = dancers.Recordings(options.work), []
    for genre in dancers.GENRES:
        names = [name for name in recordings.names if name.startswith(genre)]
        for number, dancer in enumerate(sorted({name.split("_")[3] for name in names})):
            own = [name for name in names if name.split("_")[3] == dancer]
            chosen += [name for name in own if "_sBM_" in name and name[-4:] in CHOREOGRAPHIES and name.split("_")[4][-1] in MUSIC[number]]
            chosen += [name for name in own if "_sFM_" in name][:options.advanced]
    random.Random(1).shuffle(chosen)
    chosen = chosen[:options.performances]

    def take(name):
        seen, truth, cameras = recordings.get(name)
        height, refused = dancers.stature(truth), 0
        (options.work / f"{name}-reference.rgm").write_bytes(reference(truth))
        for layout in LAYOUTS:
            chance, files = np.random.default_rng(sum(map(ord, name + layout))), []
            for c in layout:
                camera, start = cameras[c], dancers.RATE + int(chance.integers(0, EVERY))
                kept = np.arange(start, min(start + int(options.seconds * dancers.RATE), seen.shape[1]), EVERY)
                up = dancers.rotation(camera["rotation"]) @ np.array([0, 1.0, 0]) + chance.normal(size=3) * 0.017
                files.append(options.work / f"{name}-{layout}-{c}.rgk")
                files[-1].write_bytes(dancers.track(seen[int(c) - 1, kept], *camera["size"], kept / dancers.RATE + chance.uniform(-0.05, 0.05), up / np.linalg.norm(up)))
            result = options.work / f"{name}-{layout}.rgm"
            run = subprocess.run([solver, "solve", "-partial", "-standard", "-stature", f"{height:.4f}", "-o", result, *files], capture_output=True, text=True)
            refused += run.returncode != 0
        return refused

    with ThreadPoolExecutor(options.parallel) as pool:
        refused = sum(pool.map(take, chosen))
    print(f"{len(chosen)} performances, {len(chosen) * len(LAYOUTS)} movements, {refused} refused by the solver")


if __name__ == "__main__":
    main()
