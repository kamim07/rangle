#!/usr/bin/env python3
"""Movements of real dancers for calibrating and checking motion/compare.

Uses AIST++ like check-motion-dancers.py, which reads and explains the data. In
its basic dances three dancers of a genre perform the same choreographies, each
to pieces of music of different speed. From a performance this script writes what
different phones would have made of it, once for every layout. Layouts without a
common camera give pairs of movements whose true difference is zero; pairs of
different performances differ as people do. There are four folders:

  short   takes of up to 15 s with two to four phones, and the published reference
  long    the free dances, takes of up to 29.5 s, as long as a phone records
  mirror  one phone and a mirror, in two places for every performance (a camera
          stands for the reflection, see check-motion-dancers.py), and three phones
  clocks  phones that never compared their clocks: each starts and stops by hand,
          has a picture rate of its own and counts from zero

  python3 scripts/check-motion-compare.py --work /tmp/motion-compare
  go test ./motion/compare -run Dancers -v -timeout 2h -compare.dancers /tmp/motion-compare

Movements that are already there are not computed again, so the script can be
stopped and started. Needs Python with numpy, and Go. Nothing it writes belongs
in Git.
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

LAYOUTS = {"short": ["137", "248", "1357", "13", "28"], "long": ["137", "248", "13", "28"], "clocks": ["f137", "f248", "f13", "f28"]}
SECONDS = {"short": 15, "long": 29.5, "mirror": 15, "clocks": 15}
CHOREOGRAPHIES = ["ch01", "ch03", "ch05", "ch07", "ch09"]
# The three dancers of a genre share some pieces of music in pairs. Of these the
# first and second share number 0, the first and third 3, the second and third 5.
MUSIC = [("0", "3"), ("0", "5"), ("3", "5")]
LIMBS = [(2, 3), (10, 11), (2, 4), (3, 5), (4, 6), (5, 7), (10, 12), (11, 13), (12, 14), (13, 15), (2, 10), (3, 11), (0, 1)]
EVERY = 4  # 15 pictures a second
TRIES = 8  # how many places for a mirror are tried for each performance
SEEDS = {"short": 0, "long": 78_000_234, "mirror": 1, "clocks": 2}  # any numbers, so that no folder repeats the chances of another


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


def level(camera, chance):
    """What a slightly wrong sensor says about the way up."""
    up = dancers.rotation(camera["rotation"]) @ np.array([0, 1.0, 0]) + chance.normal(size=3) * 0.017
    return up / np.linalg.norm(up)


def filmed(layout, seen, cameras, longest, chance):
    """The tracks of phones that agreed on the time to 50 ms, for a layout such as 137."""
    for c in layout:
        start = dancers.RATE + int(chance.integers(0, EVERY))
        kept = np.arange(start, min(start + longest, seen.shape[1]), EVERY)
        up = level(cameras[c], chance)
        yield dancers.track(seen[int(c) - 1, kept], *cameras[c]["size"], kept / dancers.RATE + chance.uniform(-0.05, 0.05), up)


def filmed_alone(layout, seen, cameras, longest, chance):
    """The same phones, started and stopped by hand within a second and a half, each with its own rate and clock."""
    for c in layout:
        start, stop = (int(late * dancers.RATE) for late in chance.uniform(0, 1.5, 2))
        kept = np.arange(dancers.RATE + start, min(dancers.RATE + longest, seen.shape[1]) - stop, chance.choice([2, 3, 4]))
        yield dancers.track(seen[int(c) - 1, kept], *cameras[c]["size"], (kept - kept[0]) / dancers.RATE, level(cameras[c], chance))


def filmed_in_mirror(pair, seen, cameras, longest, chance):
    """The first camera is the phone, the second one stands for what it sees in the mirror."""
    phone, start = cameras[pair[0]], dancers.RATE + int(chance.integers(0, EVERY))
    kept, up = np.arange(start, min(start + longest, seen.shape[1]), EVERY), level(cameras[pair[0]], chance)
    person, other = (seen[int(c) - 1, kept] for c in pair)
    for points in (person, dancers.reflection(other, phone, cameras[pair[1]])):
        yield dancers.track(points, *phone["size"], kept / dancers.RATE, up)


# Letter in front of a layout, how it is filmed, and what the solver has to be told.
WAYS = {"m": (filmed_in_mirror, ["-mirror"]), "f": (filmed_alone, ["-free-clocks"]), "": (filmed, [])}


def places(truth, cameras, chance):
    """Two places for a phone and a mirror and three phones, so that no camera of the first place is in the others: a few to try, in any order."""
    hips = (truth[dancers.RATE:, 10] + truth[dancers.RATE:, 11]) / 2
    pairs = [pair for pair, _, before in dancers.mirrors(cameras, hips) if before >= 0.3]
    apart = [("m" + p, "m" + q, three) for p in pairs for q in pairs for three in ("137", "248") if not set(p) & set(q + three)]
    return [apart[i] for i in chance.permutation(len(apart))[:TRIES]]


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--work", type=Path, required=True, help="folder for results; complete archives placed there are used instead of the network")
    parser.add_argument("--only", nargs="+", choices=list(SECONDS), default=list(SECONDS), help="which folders to fill")
    parser.add_argument("--advanced", type=int, default=3, help="free dances per dancer besides the shared choreographies")
    parser.add_argument("--performances", type=int, default=300, help="how many of all these are used, chosen at random; the folder long takes every free dance")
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

    def take(kind, name):
        """Makes the movements of a performance and tells how many there are and how many the solver refused."""
        stem, layouts = options.work / kind / name, LAYOUTS.get(kind, [])
        done = [sum(stem.with_name(f"{name}-{layout}.{end}").exists() for layout in layouts) for end in ("rgm", "refused")]
        if layouts and sum(done) == len(layouts):
            return done
        seen, truth, cameras = recordings.get(name)
        height, seed, tried = dancers.stature(truth), sum(map(ord, name)) + SEEDS[kind], {}

        def make(layout):
            result, why = stem.with_name(f"{name}-{layout}.rgm"), stem.with_name(f"{name}-{layout}.refused")
            if not result.exists() and not why.exists():
                way = layout[0] if layout[0] in WAYS else ""
                film, flags = WAYS[way]
                letters, chance, files = layout[len(way):], np.random.default_rng(seed + sum(map(ord, layout))), []
                for c, track in zip(letters, film(letters, seen, cameras, int(SECONDS[kind] * dancers.RATE), chance)):
                    files.append(stem.with_name(f"{name}-{layout}-{c}.rgk"))
                    files[-1].write_bytes(track)
                run = subprocess.run([solver, "solve", "-partial", "-standard", "-stature", f"{height:.4f}", *flags, "-o", result, *files], capture_output=True, text=True)
                if run.returncode:
                    why.write_text(run.stderr.splitlines()[-1])
            tried[layout] = result.exists()
            return tried[layout]

        if kind == "short":
            stem.with_name(f"{name}-reference.rgm").write_bytes(reference(truth))
        if kind == "mirror":
            # In many of these places too little of the person or of the reflection was detected.
            any(all(make(layout) for layout in together) for together in places(truth, cameras, np.random.default_rng(seed)))
        for layout in layouts:
            make(layout)
        return sum(tried.values()), len(tried) - sum(tried.values())

    for kind in options.only:
        (options.work / kind).mkdir(exist_ok=True)
        names = [name for name in recordings.names if "_sFM_" in name] if kind == "long" else chosen
        with ThreadPoolExecutor(options.parallel) as pool:
            counts = list(pool.map(lambda name: take(kind, name), names))
        print(f"{kind}: {len(names)} performances, {sum(n for n, _ in counts)} movements, {sum(n for _, n in counts)} refused by the solver", flush=True)


if __name__ == "__main__":
    main()
