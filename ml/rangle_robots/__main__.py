"""python -m rangle_robots NAME [CAMERA ...]: what a LeRobot data set does not say about itself, as JSON."""

import json
import sys

import numpy as np

from .hub import DataSet, watch


def plain(value):
    return np.round(value, 4).tolist()


def main():
    from .camera import locate

    data = DataSet(sys.argv[1])
    result = {"id": data.name, "revision": data.revision, "cameras": {}}
    for camera in sys.argv[2:] or data.cameras:
        try:
            result["unit"], angles, pictures = watch(data, camera)
        except ValueError as problem:
            result["cameras"][camera] = {"unknown": str(problem)}
            continue
        found = locate(angles, pictures) if len(pictures) >= 20 else None
        if found is None:
            result["cameras"][camera] = {"unknown": "The arm does not show where this camera stands"}
            continue
        (share, view), error = found
        result["cameras"][camera] = {
            "turn": plain(view.turn),
            "shift": plain(view.shift),
            "focal": round(view.focal, 4),
            "zeros": plain(view.zeros),
            "outline": round(share, 2),
            "error": {key: plain(value) for key, value in error.items()},
        }
    print(json.dumps(result, indent=1))


if __name__ == "__main__":
    main()
