"""python -m rangle_robots NAME [CAMERA ...]: what a LeRobot data set does not say about itself, as JSON."""

import json
import sys

import numpy as np

from .hub import DataSet, watch


def plain(value):
    return np.round(value, 4).tolist()


def main():
    import cv2

    from .camera import locate

    cv2.setNumThreads(1)  # its threads cost more than they save on pictures this small

    data = DataSet(sys.argv[1])
    result = {"id": data.name, "revision": data.revision, "cameras": {}}
    shots = {}
    for camera in sys.argv[2:] or data.cameras:
        result["cameras"][camera] = {"unknown": "The arm does not show where this camera stands"}
        try:
            result["unit"], angles, pictures = watch(data, camera)
        except ValueError as problem:
            result["cameras"][camera] = {"unknown": str(problem)}
            continue
        if len(pictures) >= 20:
            shots[camera] = angles, pictures
    for camera, answer in zip(shots, locate(list(shots.values())), strict=True):
        if answer:
            (share, view, low), error = answer
            result["cameras"][camera] = {
                "turn": plain(view.turn),
                "shift": plain(view.shift),
                "focal": round(view.focal, 4),
                "bend": round(view.bend, 3),
                "zeros": plain(view.zeros),
                "outline": [round(share, 2), round(low, 2)],
                "error": {key: plain(value) for key, value in error.items()},
            }
    print(json.dumps(result, indent=1))


if __name__ == "__main__":
    main()
