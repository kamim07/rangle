"""Where a fixed camera stood, how long its lens is, and how far the zeros of the arm's joints are off.

All of it comes from ordinary recordings of an SO-100 or SO-101 arm: pictures and the joint angles
that belong to them. The arm is the measuring stick, because its shape is known. No markers and no
neural network. Lengths are metres, angles degrees, focal lengths shares of the picture's width.
"""

from pathlib import Path
from typing import NamedTuple

import cv2
import numba
import numpy as np

SHAPE = np.load(Path(__file__).with_name("so101.npz"))
POINTS, LINK, CHAIN = SHAPE["points"] / 1e4, SHAPE["link"].astype(int), SHAPE["chain"]
BASE, POINTS, LINK = POINTS[LINK == 0], POINTS[LINK > 0], LINK[LINK > 0]
SPACING = 0.003  # metres between the points
GENERATIONS = (1, 256), (0.7, 128), (0.5, 64), (0.35, 32), (0.25, 32), (0.18, 16)  # size of the changes, survivors


class View(NamedTuple):
    """A camera and the arm it sees. A point p of the arm's base frame lies at turn @ p + shift."""

    turn: np.ndarray
    shift: np.ndarray
    focal: float
    zeros: np.ndarray  # degrees to add to the five joints; the first is 0, it defines the front

    @property
    def odd(self):
        """The zeros without the quarter turn in which the owner mounted the hand."""
        return self.zeros - np.r_[0, 0, 0, 0, 90 * np.round(self.zeros[4] / 90)]

    @property
    def place(self):
        return -self.turn.T @ self.shift

    def far(self, other):
        """Metres and degrees between two views."""
        cosine = (np.trace(self.turn @ other.turn.T) - 1) / 2
        return np.linalg.norm(self.place - other.place), np.degrees(np.arccos(np.clip(cosine, -1, 1)))

    def moved(self, step):
        """The view after small changes: 3 of turn, 3 of shift, the log of the focal length, 4 of zeros."""
        zeros = self.zeros + np.r_[0, step[7:]]
        turn = cv2.Rodrigues(np.asarray(step[:3], float))[0] @ self.turn
        return View(turn, self.shift + step[3:6], self.focal * np.exp(step[6]), zeros)


class Fit(NamedTuple):
    share: float  # of the arm's outline that lies within 2 of 320 pixels of the seen one
    view: View


@numba.njit(cache=True, fastmath=True)
def pose(angles, zeros):
    """The seven links' frames (3x4) for rows of five joint angles and the opening of the gripper in percent."""
    frames = np.zeros((len(angles), 7, 3, 4))
    for i in range(len(angles)):
        for a in range(3):
            frames[i, 0, a, a] = 1
        for joint in range(6):
            angle = angles[i, joint] + zeros[joint] if joint < 5 else min(max(angles[i, 5], 0.0), 100.0) * 1.1 - 10
            cosine, sine = np.cos(np.radians(angle)), np.sin(np.radians(angle))
            before, chain, frame = frames[i, joint], CHAIN[joint], frames[i, joint + 1]
            for a in range(3):
                x, y, z, w = before[a, 0] * chain[0] + before[a, 1] * chain[1] + before[a, 2] * chain[2]
                frame[a] = x * cosine + y * sine, y * cosine - x * sine, z, w + before[a, 3]
    return frames


def placed(frames, picture, points):
    """The base-frame places of these surface points in these pictures."""
    frame = frames[picture, LINK[points]]
    return np.einsum("kij,kj->ki", frame[:, :3, :3], POINTS[points]) + frame[:, :3, 3]


def shrunk(pictures, width):
    """Smaller copies without the changes of brightness that a whole picture shares."""
    height = round(width * pictures.shape[1] / pictures.shape[2])
    small = np.array([cv2.resize(p, (width, height), interpolation=cv2.INTER_AREA) for p in pictures], np.float32)
    change = (small - np.median(small, 0)).reshape(len(small), -1, 3)
    return small - np.median(change, 1)[:, None, None]


# 1. The search: many cameras are tried. What the arm does not cover must keep its colour.


def evidence(pictures, width, colours=3, same=14, other=34, reward=0.2):
    """How well every picture agrees with up to three background colours of a pixel: reward if it does, -1 if not."""
    small = shrunk(pictures, width)
    apart = np.abs(small[:, None] - small[None]).max(-1)
    alike = np.clip((other - apart) / (other - same), 0, 1)
    free, votes = np.ones(small.shape[:3], np.float32), []
    for _ in range(colours):
        best = ((alike * free[None]).sum(1) * (free > 0.5)).argmax(0)
        vote = np.take_along_axis(alike, best[None, None], 0)[0]
        votes.append(vote * (1 + reward) - 1)
        free = free * (1 - vote)
    return np.ascontiguousarray(np.stack(votes).transpose(2, 3, 0, 1), np.float32)


@numba.njit(cache=True, fastmath=True)
def gains(angles, points, link, turns, shifts, focals, zeros, votes, grow):
    """For each camera and arm, how much better the pictures are explained with the arm than without."""
    height, width, colours, pictures = votes.shape
    total, seen = np.zeros((height, width, colours), np.float32), np.zeros((height, width), np.int32)
    for i in range(pictures):
        total += votes[..., i]
    covered, result, whole = np.zeros_like(total), np.zeros(len(focals)), np.zeros((7, 3, 4))
    for n in range(len(focals)):
        turn, shift, focal = turns[n], shifts[n], focals[n] * width
        covered[:], seen[:] = 0, -1
        frames = pose(angles, zeros[n])
        for i in range(pictures):
            for k in range(7):
                for a in range(3):
                    for b in range(4):
                        whole[k, a, b] = 0
                        for c in range(3):
                            whole[k, a, b] += turn[a, c] * frames[i, k, c, b]
                    whole[k, a, 3] += shift[a]
            for k in range(len(points)):
                (x, y, z), at = points[k], whole[link[k]]
                depth = at[2, 0] * x + at[2, 1] * y + at[2, 2] * z + at[2, 3]
                if depth < 0.05:
                    continue
                across = at[0, 0] * x + at[0, 1] * y + at[0, 2] * z + at[0, 3]
                down = at[1, 0] * x + at[1, 1] * y + at[1, 2] * z + at[1, 3]
                column = int(np.floor(focal * across / depth + width / 2))
                row = int(np.floor(focal * down / depth + height / 2))
                for a in range(max(0, row - grow), min(height, row + grow + 1)):
                    for b in range(max(0, column - grow), min(width, column + grow + 1)):
                        if seen[a, b] != i:
                            seen[a, b] = i
                            for c in range(colours):
                                covered[a, b, c] += votes[a, b, c, i]
        for a in range(height):
            for b in range(width):
                if seen[a, b] >= 0:
                    with_arm, without = -1e9, -1e9
                    for c in range(colours):
                        with_arm = max(with_arm, total[a, b, c] - covered[a, b, c])
                        without = max(without, total[a, b, c])
                    result[n] += with_arm - without
    return result


def guesses(random, count):
    """Cameras that look at the work space from anywhere above the table, and zeros of the joints."""
    around, height = random.uniform(-np.pi, np.pi, count), random.uniform(-0.1, 1, count)
    flat = np.sqrt(1 - height**2)
    look = -np.c_[flat * np.cos(around), flat * np.sin(around), height]
    middle = random.uniform((-0.05, -0.25, -0.05), (0.4, 0.25, 0.25), (count, 3))
    place = middle - look * np.exp(random.uniform(np.log(0.2), np.log(1.6), count))[:, None]
    right = np.cross(look, (0, 0, 1.0))
    right /= np.linalg.norm(right, axis=1, keepdims=True) + 1e-9
    down = np.cross(look, right)
    roll = random.normal(0, 0.15, count) + random.choice([0, 0, 0, np.pi, np.pi / 2, -np.pi / 2], count)
    cosine, sine = np.cos(roll)[:, None], np.sin(roll)[:, None]
    turn = np.stack([right * cosine + down * sine, down * cosine - right * sine, look], 1)
    zeros = random.normal(0, 1, (count, 5)) * (0, 1, 1, 1, 0) * random.choice([6, 6, 6, 20], (count, 1))
    return turn, -np.einsum("nij,nj->ni", turn, place), np.exp(random.uniform(np.log(0.5), np.log(1.5), count)), zeros


def changed(random, cameras, size):
    """Slightly different cameras and arms."""
    turns, shifts, focals, zeros = cameras
    count = len(turns)
    small = np.array([cv2.Rodrigues(step)[0] for step in random.normal(0, 0.12 * size, (count, 3))])
    # The arm stays where it is in the picture: turning happens around it, and a longer lens moves away from it.
    arm = np.einsum("nij,j->ni", turns, (0.2, 0, 0.1)) + shifts
    longer = np.exp(random.normal(0, 0.2 * size, count))
    moved = arm + random.normal(0, 0.05 * size, (count, 3)) * arm[:, 2:]
    moved[:, 2] *= longer
    turns = small @ turns
    zeros = zeros + random.normal(0, 8 * size, (count, 5)) * (0, 1, 1, 1, 1)
    zeros[:, 4] += random.choice([0, 90, -90, 180], count, p=[0.7, 0.1, 0.1, 0.1])  # owners mount the hand in four ways
    return turns, moved - np.einsum("nij,j->ni", turns, (0.2, 0, 0.1)), focals * longer, zeros


def search(angles, pictures, random, count=40000, keep=8):
    """The most promising views: many random ones, then smaller and smaller changes of fewer and fewer good ones."""
    votes = evidence(pictures, 40)

    def best(cameras, chosen, every, grow, left, copies=1):
        rows = np.linspace(0, len(angles) - 1, min(chosen, len(angles))).astype(int)
        some = np.ascontiguousarray(votes[..., rows])
        score = gains(angles[rows], POINTS[::every], LINK[::every], *cameras, some, grow).reshape(-1, copies)
        order = np.argsort(-score.max(1))[:left]
        order = order * copies + score.argmax(1)[order]  # the best child of each parent
        return [part[order] for part in cameras]

    cameras = best(guesses(random, count), 5, 90, 1, 4000)
    cameras = best(cameras, 16, 104, 1, 512)
    for size, left in GENERATIONS:
        copies = 4096 // len(cameras[0])
        parents = [np.repeat(part, copies, 0) for part in cameras]
        children = changed(random, parents, size)
        for parent, child in zip(parents, children):
            child[::copies] = parent[::copies]  # parents stay in the race
        cameras = best(children, 16, 104, 1, left, copies)
    found = []
    for view in map(View, *best(cameras, len(angles), 17, 0, left)):
        apart = [np.r_[view.far(other), np.abs(view.zeros - other.zeros).max()] / (0.05, 10, 30) for other in found]
        if all(max(parts) > 1 for parts in apart):
            found.append(view)
    return found[:keep]


# 2. The fit: the arm's outline is laid on the seen one by least squares.


@numba.njit(cache=True, fastmath=True)
def draw(frames, points, link, turn, shift, focal, nearest, depths):
    """Writes the number of the nearest point into every pixel; returns the mean distance."""
    height, width = nearest.shape
    nearest[:], depths[:], total, count = -1, 1e9, 0.0, 0
    whole = np.zeros((len(frames), 3, 4))
    for k in range(len(frames)):
        for a in range(3):
            for b in range(4):
                whole[k, a, b] = (turn[a] * frames[k, :3, b]).sum() + (shift[a] if b == 3 else 0)
    for k in range(len(points)):
        frame, (x, y, z) = whole[link[k]], points[k]
        depth = frame[2, 0] * x + frame[2, 1] * y + frame[2, 2] * z + frame[2, 3]
        if depth < 0.05:
            continue
        across = frame[0, 0] * x + frame[0, 1] * y + frame[0, 2] * z + frame[0, 3]
        down = frame[1, 0] * x + frame[1, 1] * y + frame[1, 2] * z + frame[1, 3]
        column = int(np.floor(focal * across / depth + width / 2))
        row = int(np.floor(focal * down / depth + height / 2))
        if 0 <= column < width and 0 <= row < height:
            total, count = total + depth, count + 1
            if depth < depths[row, column]:
                depths[row, column], nearest[row, column] = depth, k
    return total / max(count, 1)


def outline(frames, view, width, height):
    """The arm's silhouettes, and the picture and surface point of every second pixel on their edges."""
    nearest, depths = np.zeros((height, width), np.int32), np.zeros((height, width))
    camera = np.ascontiguousarray(view.turn), view.shift, view.focal * width, nearest, depths
    draw(frames[0], BASE, np.zeros(len(BASE), int), *camera)
    # Edges in front of the base cannot be told from it, nor from the picture's own border.
    usable = cv2.dilate((nearest >= 0).astype(np.uint8), np.ones((7, 7), np.uint8)) == 0
    usable[:2] = usable[-2:] = usable[:, :2] = usable[:, -2:] = False
    silhouettes, picture, points = [], [], []
    for number, frame in enumerate(frames):
        depth = draw(frame, POINTS, LINK, *camera)
        gap = int(np.ceil(view.focal * width * SPACING / max(depth, 0.05))) + 1
        shape = cv2.copyMakeBorder((nearest >= 0).astype(np.uint8), 9, 9, 9, 9, cv2.BORDER_CONSTANT)
        shape = cv2.morphologyEx(shape, cv2.MORPH_CLOSE, np.ones((2 * gap + 1,) * 2, np.uint8))[9:-9, 9:-9]
        inner = cv2.erode(shape, np.ones((3, 3), np.uint8), borderValue=1)
        edge = nearest[(shape > inner) & (nearest >= 0) & usable][::2]
        silhouettes.append(shape)
        picture.append(np.full(len(edge), number))
        points.append(edge)
    return np.array(silhouettes), np.concatenate(picture), np.concatenate(points)


@numba.njit(cache=True, fastmath=True)
def middle(values, count):
    for i in range(1, count):
        value, j = values[i], i - 1
        while j >= 0 and values[j] > value:
            values[j + 1] = values[j]
            j -= 1
        values[j + 1] = value
    return values[count // 2]


@numba.njit(cache=True, fastmath=True)
def differs(pictures, free, always, shadows):
    """Where a picture is not the background, 2 where fewer than four pictures show the background.

    always: the same where the arm covers a pixel in no picture, which is most of the work and known before.
    shadows: whether what only dims the background counts as background.
    """
    count, height, width, _ = pictures.shape
    result, values = np.zeros((count, height, width), np.uint8), np.zeros(count, np.float32)
    apart, colour = np.zeros(count, np.float32), np.zeros(3, np.float32)
    for a in range(height):
        for b in range(width):
            if len(always) and free[:, a, b].all():
                result[:, a, b] = always[:, a, b]
                continue
            for c in range(3):
                known = 0
                for i in range(count):
                    if free[i, a, b]:
                        values[known] = pictures[i, a, b, c]
                        known += 1
                colour[c] = middle(values, known) if known else 0
            if known < 4:
                result[:, a, b] = 2
                continue
            known = 0
            for i in range(count):
                apart[i] = np.abs(pictures[i, a, b] - colour).max()
                if free[i, a, b]:
                    values[known] = apart[i]
                    known += 1
            limit = max(14.0, 4 * middle(values, known))
            for i in range(count):
                result[i, a, b] = apart[i] > limit
                if shadows and result[i, a, b]:
                    dim = (pictures[i, a, b] * colour).sum() / max((colour * colour).sum(), 1.0)
                    if 0.45 < dim < 1 and np.abs(pictures[i, a, b] - dim * colour).max() < 9:
                        result[i, a, b] = 0
    return result


class Scene(NamedTuple):
    """The pictures of a camera at one size."""

    pictures: np.ndarray
    differs: np.ndarray  # from the background, if the arm covered nothing
    shadows: bool  # whether they count as background: right for most arms, wrong for grey ones


def scene(pictures, width, shadows=False):
    small = shrunk(pictures, width)
    nothing = np.ones(small.shape[:3], bool), np.zeros((0, 0, 0), np.uint8)
    return Scene(small, differs(small, *nothing, shadows), shadows)


def distances(scene, silhouettes):
    """How many pixels every pixel lies outside (or, negative, inside) of what moves in front of the background."""
    grown = np.array([cv2.dilate(shape, np.ones((5, 5), np.uint8)) for shape in silhouettes])
    result, size = [], silhouettes[0].size
    for found in differs(scene.pictures, grown == 0, scene.differs, scene.shadows):
        shape = cv2.medianBlur((found == 1).astype(np.uint8), 5)
        for value, least in ((1, size / 1500), (0, size / 3000)):  # drop specks, then fill holes
            _, parts, stats, _ = cv2.connectedComponentsWithStats((shape == value).astype(np.uint8))
            small = stats[:, 4] < least
            small[0] = False
            shape[small[parts]] = 1 - value
        outside, inside = (cv2.distanceTransform(s, cv2.DIST_L2, 5) for s in (1 - shape, shape))
        result.append(np.where(found == 2, np.nan, np.where(shape > 0, 0.5 - inside, outside - 0.5)))
    return np.array(result, np.float32)


def fit(angles, scene, view, rounds=20):
    """Improves a view. Gauss-Newton with weights that let go of what is not the arm: cables, shadows, objects."""
    height, width = scene.pictures.shape[1:3]
    steps = np.r_[np.full(7, 2e-3), np.full(4, 0.2)]
    most = np.r_[np.full(3, 0.1), np.full(3, 0.08), 0.1, np.full(4, 4), 0.5]
    edge = 0.8  # pixels between the drawn outline and the seen one, which is blurred; found on the way
    for number in range(rounds):
        frames = pose(angles, view.zeros)
        silhouettes, picture, points = outline(frames, view, width, height)
        if len(points) < 200:
            return Fit(0.0, view)
        if number < 4 or number % 4 == 0 or number == rounds - 1:
            field = distances(scene, silhouettes)

        def errors(step):
            new = view.moved(step)
            at = placed(pose(angles, new.zeros), picture, points) @ new.turn.T + new.shift
            at = at[:, :2] / np.maximum(at[:, 2:], 1e-3) * new.focal * width + (width / 2 - 0.5, height / 2 - 0.5)
            x, y = np.clip(at, 0, (width - 1.01, height - 1.01)).T
            a, b = x.astype(int), y.astype(int)
            x, y = x - a, y - b
            top = field[picture, b, a] * (1 - x) + field[picture, b, a + 1] * x
            return top * (1 - y) + (field[picture, b + 1, a] * (1 - x) + field[picture, b + 1, a + 1] * x) * y

        error = errors(np.zeros(len(steps))) + edge
        known, reach = np.isfinite(error), max(3, 24 * 0.7**number)
        near = known & (np.abs(error) < reach)
        if near.sum() < 200:
            return Fit(0.0, view)
        if number == rounds - 1:
            return Fit(float(np.mean(np.abs(error[known]) < 2)), view)
        slopes = [(errors(step) - errors(-step)) / (2 * step.max()) for step in np.diag(steps)]
        slopes = np.stack([*slopes, np.ones(len(error))], 1)
        soft = max(2, reach / 4)
        weight = np.where(near & np.isfinite(slopes).all(1), 1 / (1 + (error / soft) ** 2), 0)
        slopes, error = np.nan_to_num(slopes), np.nan_to_num(error)
        # Without evidence the zeros stay near 0, unless they are far off already, and the edge near 0.8.
        prior = soft**2 * len(error) / 4000 * np.r_[np.zeros(7), 1 / (36 + view.odd[1:] ** 2), 40]
        value = np.r_[np.zeros(7), view.odd[1:], edge - 0.8]
        normal = slopes.T @ (slopes * weight[:, None]) + np.diag(prior)
        step = -np.linalg.solve(normal + 1e-3 * np.diag(np.diag(normal)), slopes.T @ (weight * error) + prior * value)
        step *= min(1, (most / np.maximum(np.abs(step), 1e-12)).min())
        view, edge = view.moved(step[:-1]), edge + step[-1]


def solve(angles, pictures, seed=0, near=None):
    """The best fit for pictures of one fixed camera and the joint angles that belong to them.

    angles: rows of six numbers, five in degrees and the gripper in percent. pictures: (count, height, width, 3).
    near: a view that is tried too, after a change.
    """
    random = np.random.default_rng(seed)
    views = search(angles, pictures, random)
    if near:
        views += map(View, *changed(random, [np.array([part]) for part in near], 0.5))
    small = [scene(pictures, 160, shadows) for shadows in (False, True)]
    fits = [(fit(angles, small[shadows], view), shadows) for shadows in (0, 1) for view in views]
    best, shadows = max(fits, key=lambda found: found[0].share)
    for quarter in (90, 180, 270):  # the hand is small, so the search often takes the wrong one of its four ways
        turned = best.view._replace(zeros=best.view.zeros + (0, 0, 0, 0, quarter))
        fits.append((fit(angles, small[shadows], turned), shadows))
    fits = sorted(fits, key=lambda found: -found[0].share)[:2]
    if fits[0][0].share < 0.3:
        return fits[0][0]
    fits = [fit(angles, scene(pictures, 320, shadows), found.view) for found, shadows in fits]
    return max(fits, key=lambda found: found.share)


def drawn(angles, found):
    """Where a fit puts points of the arm and of the table in front of it, as shares of the picture's width."""
    every = np.arange(0, len(POINTS), 97)
    frames = pose(angles, found.view.zeros)
    arm = placed(frames, np.repeat(np.arange(len(angles)), len(every)), np.tile(every, len(angles)))
    x, y = np.meshgrid(np.linspace(0.1, 0.4, 7), np.linspace(-0.2, 0.2, 9))
    at = np.r_[arm, np.c_[x.ravel(), y.ravel(), np.zeros(x.size)]] @ found.view.turn.T + found.view.shift
    return at[:, :2] / np.maximum(at[:, 2:], 0.05) * found.view.focal, np.arange(len(at)) < len(arm)


def drift(angles, one, other, ratio=0.75):
    """How far apart two fits draw the arm and the table, whichever is worse: a share of the picture's width."""
    (first, arm), (second, _) = drawn(angles, one), drawn(angles, other)
    inside = (np.abs(first) < (0.5, ratio / 2)).all(1)
    apart = np.linalg.norm(first - second, axis=1)
    return max((np.median(apart[part & inside]) for part in (arm, ~arm) if (part & inside).any()), default=np.inf)


def locate(angles, pictures):
    """The camera and its errors, or None if the pictures do not tell.

    Each half of the pictures is solved alone and must draw the arm and the table where all pictures do. From far
    away a longer lens looks the same, so the camera's place is much less certain than what it draws.
    """
    angles = np.ascontiguousarray(angles, float)
    whole = solve(angles, pictures)
    if whole.share < 0.45:
        return None
    halves = [solve(angles[k::2].copy(), pictures[k::2], k + 1, whole.view) for k in (0, 1)]
    apart = max(drift(angles, whole, half, pictures.shape[1] / pictures.shape[2]) for half in halves)
    if apart > 0.015:
        return None
    metres, degrees = np.max([half.view.far(whole.view) for half in halves], 0)
    # The four ways to mount the hand look alike while the gripper is closed.
    turns = [(half.view.zeros - whole.view.zeros + 180) % 360 - 180 for half in halves]
    return whole, {"picture": apart, "metres": metres, "degrees": degrees, "zeros": np.abs(turns).max(0)}
