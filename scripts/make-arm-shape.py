"""Makes ml/rangle_robots/so101.npz: points on the surface of the SO-101 arm and the chain of its joints.

python scripts/make-arm-shape.py ml/rangle_robots/so101.npz

The shape is the one LeRobot publishes (lerobot/robot-urdfs), drawn by TheRobotStudio, Apache-2.0.
"""

import io
import sys
import urllib.request
import xml.etree.ElementTree as xml

import numpy as np

SOURCE = (
    "https://huggingface.co/datasets/lerobot/robot-urdfs/resolve/"
    "9c54fe5407f1998765b05ec510535a2cd94f4996/so101/"
)
JOINTS = "shoulder_pan", "shoulder_lift", "elbow_flex", "wrist_flex", "wrist_roll", "gripper"
SPACING = 0.003  # metres between points


def fetch(path):
    with urllib.request.urlopen(SOURCE + path, timeout=60) as response:
        return response.read()


def origin(element):
    """The 4x4 frame of a URDF element."""
    frame, found = np.eye(4), element.find("origin")
    if found is not None:
        (a, b, c), (x, y, z) = (
            np.array(found.get(key, "0 0 0").split(), float) for key in ("rpy", "xyz")
        )
        turn = lambda i, j, angle: np.array(  # noqa: E731
            [[np.cos(angle) if r == s and r in (i, j) else r == s for s in range(3)] for r in range(3)], float
        ) + np.sin(angle) * (np.outer(np.eye(3)[j], np.eye(3)[i]) - np.outer(np.eye(3)[i], np.eye(3)[j]))
        frame[:3, :3] = turn(0, 1, c) @ turn(2, 0, b) @ turn(1, 2, a)
        frame[:3, 3] = x, y, z
    return frame


def surface(path, random):
    """Points spread evenly over the triangles of a binary STL file."""
    data = fetch(path)
    row = np.dtype([("normal", "<3f4"), ("corners", "<9f4"), ("rest", "<u2")])
    a, b, c = np.moveaxis(np.frombuffer(data, row, offset=84)["corners"].reshape(-1, 3, 3).astype(float), 1, 0)
    area = np.linalg.norm(np.cross(b - a, c - a), axis=1) / 2
    pick = random.choice(len(a), int(area.sum() / SPACING**2 * 3), p=area / area.sum())
    u, v = random.random((2, len(pick), 1))
    u, v = np.where(u + v > 1, (1 - u, 1 - v), (u, v))
    return a[pick] + u * (b - a)[pick] + v * (c - a)[pick]


def main():
    robot, random = xml.parse(io.BytesIO(fetch("so101_new_calib.urdf"))).getroot(), np.random.default_rng(0)
    joints = {joint.get("name"): joint for joint in robot.findall("joint")}
    links = {link.get("name"): link for link in robot.findall("link")}
    names = ["base_link"] + [joints[name].find("child").get("link") for name in JOINTS]
    points, link = [], []
    for number, name in enumerate(names):
        parts = []
        for visual in links[name].findall("visual"):
            frame = origin(visual)
            parts.append(surface(visual.find("geometry/mesh").get("filename"), random) @ frame[:3, :3].T + frame[:3, 3])
        parts = np.concatenate(parts)
        _, one = np.unique(np.floor(parts / SPACING).astype(int), axis=0, return_index=True)
        points.append(parts[one])
        link.append(np.full(len(one), number, np.uint8))
    points = np.round(np.concatenate(points) * 1e4).astype(np.int16)  # tenths of a millimetre
    np.savez_compressed(sys.argv[1], points=points, link=np.concatenate(link), chain=[origin(joints[n]) for n in JOINTS])
    print(len(points), "points")


if __name__ == "__main__":
    main()
