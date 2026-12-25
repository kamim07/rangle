"""Where a fixed camera stood, how long its lens is, and how far the zeros of the arm's joints are off.

All of it comes from ordinary recordings of an SO-100 or SO-101 arm: pictures and the joint angles
that belong to them. The arm is the measuring stick, because its shape is known. No markers and no
neural network. Lengths are metres, angles degrees, focal lengths shares of the picture's width.
"""

import itertools
from pathlib import Path
from typing import NamedTuple

import cv2
import numba
import numpy as np

SHAPE = np.load(Path(__file__).with_name("so101.npz"))
POINTS, LINK, CHAIN = SHAPE["points"] / 1e4, SHAPE["link"].astype(int), SHAPE["chain"]
BASE, POINTS, LINK = POINTS[LINK == 0], POINTS[LINK > 0], LINK[LINK > 0]
WEIGHT = np.where(LINK < 5, 1, 0.2)  # many owners change the hand, so its outline has little to say in the end
SPACING = 0.003  # metres between the points
LOW, APART = 0.45, 0.015  # an answer needs this much of the outline, and halves that agree this well
BEND = 40
GENERATIONS = (1, 256), (0.7, 128), (0.5, 64), (0.35, 32), (0.25, 32), (0.18, 16)  # size of the changes, survivors


class View(NamedTuple):
    """A camera and the arm it sees. A point p of the arm's base frame lies at turn @ p + shift."""

    turn: np.ndarray
    shift: np.ndarray
    focal: float
    zeros: np.ndarray  # degrees to add to the five joints; the first is 0, it defines the front
    bend: float = 0.0  # of the lens, below 0 for wide ones: seen = 2 straight / (1 + sqrt(1 - 4 bend straight**2))

    @property
    def place(self):
        return -self.turn.T @ self.shift

    def far(self, other):
        """Metres and degrees between two views."""
        cosine = (np.trace(self.turn @ other.turn.T) - 1) / 2
        return np.linalg.norm(self.place - other.place), np.degrees(np.arccos(np.clip(cosine, -1, 1)))

    def moved(self, step):
        """The view after small changes: 3 of turn, 3 of shift, the log of the focal length, the bend, 4 of zeros."""
        zeros = (self.zeros + np.r_[0, step[8:]] + 180) % 360 - 180
        turn = cv2.Rodrigues(np.asarray(step[:3], float))[0] @ self.turn
        return View(turn, self.shift + step[3:6], self.focal * np.exp(step[6]), zeros, self.bend + step[7])

    def seen(self, points):
        """Where the lens shows points of the base frame, in widths from the middle of the picture."""
        at = points @ self.turn.T + self.shift
        at = at[:, :2] / np.maximum(at[:, 2:], 0.05)
        return at * self.focal * 2 / (1 + np.sqrt(np.maximum(1 - 4 * self.bend * (at**2).sum(1, keepdims=True), 0)))


class Fit(NamedTuple):
    share: float  # of the arm's outline (points times WEIGHT) that lies within 2 pixels of the seen one
    view: View
    low: float = 0.0  # the same share where it is worst: a quarter of the pictures have less. 0 if few show the arm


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
def gains(angles, points, link, turns, shifts, focals, zeros, bends, votes, grow):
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
                across = (at[0, 0] * x + at[0, 1] * y + at[0, 2] * z + at[0, 3]) / depth
                down = (at[1, 0] * x + at[1, 1] * y + at[1, 2] * z + at[1, 3]) / depth
                scale = focal * 2 / (1 + np.sqrt(max(1 - 4 * bends[n] * (across * across + down * down), 0.0)))
                column, row = int(np.floor(scale * across + width / 2)), int(np.floor(scale * down + height / 2))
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
    place = middle - look * np.exp(random.uniform(np.log(0.2), np.log(2.5), count))[:, None]
    right = np.cross(look, (0, 0, 1.0))
    right /= np.linalg.norm(right, axis=1, keepdims=True) + 1e-9
    down = np.cross(look, right)
    roll = random.normal(0, 0.15, count) + random.choice([0, 0, 0, np.pi, np.pi / 2, -np.pi / 2], count)
    cosine, sine = np.cos(roll)[:, None], np.sin(roll)[:, None]
    turn = np.stack([right * cosine + down * sine, down * cosine - right * sine, look], 1)
    zeros = random.normal(0, 1, (count, 5)) * (0, 1, 1, 1, 0) * random.choice([6, 6, 6, 20], (count, 1))
    focal = np.exp(random.uniform(np.log(0.4), np.log(1.5), count))
    return turn, -np.einsum("nij,nj->ni", turn, place), focal, zeros, random.choice([0, 0, 0, -0.2, -0.4], count)


def changed(random, cameras, size):
    """Slightly different cameras and arms."""
    turns, shifts, focals, zeros, bends = cameras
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
    bends = bends + random.normal(0, 0.1 * size, count)
    return turns, moved - np.einsum("nij,j->ni", turns, (0.2, 0, 0.1)), focals * longer, zeros, bends


def search(angles, pictures, random, count=40000, keep=6):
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
def draw(frames, points, link, turn, shift, focal, bend, nearest, depths):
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
        across = (frame[0, 0] * x + frame[0, 1] * y + frame[0, 2] * z + frame[0, 3]) / depth
        down = (frame[1, 0] * x + frame[1, 1] * y + frame[1, 2] * z + frame[1, 3]) / depth
        scale = focal * 2 / (1 + np.sqrt(max(1 - 4 * bend * (across * across + down * down), 0.0)))
        column, row = int(np.floor(scale * across + width / 2)), int(np.floor(scale * down + height / 2))
        if 0 <= column < width and 0 <= row < height:
            total, count = total + depth, count + 1
            if depth < depths[row, column]:
                depths[row, column], nearest[row, column] = depth, k
    return total / max(count, 1)


def outline(frames, view, width, height):
    """The arm's silhouettes, and the picture and surface point of every second pixel on their edges."""
    some = slice(None, None, 3 if width < 200 else 1)
    spacing = SPACING * (1.7 if width < 200 else 1)
    nearest, depths = np.zeros((height, width), np.int32), np.zeros((height, width))
    camera = np.ascontiguousarray(view.turn), view.shift, view.focal * width, view.bend, nearest, depths
    draw(frames[0], BASE, np.zeros(len(BASE), int), *camera)
    # Edges in front of the base cannot be told from it, nor from the picture's own border.
    usable = cv2.dilate((nearest >= 0).astype(np.uint8), np.ones((7, 7), np.uint8)) == 0
    usable[:2] = usable[-2:] = usable[:, :2] = usable[:, -2:] = False
    silhouettes, picture, points = [], [], []
    for number, frame in enumerate(frames):
        depth = draw(frame, POINTS[some], LINK[some], *camera)
        gap = int(np.ceil(view.focal * width * spacing / max(depth, 0.05))) + 1
        shape = cv2.copyMakeBorder((nearest >= 0).astype(np.uint8), 9, 9, 9, 9, cv2.BORDER_CONSTANT)
        shape = cv2.morphologyEx(shape, cv2.MORPH_CLOSE, np.ones((2 * gap + 1,) * 2, np.uint8))[9:-9, 9:-9]
        inner = cv2.erode(shape, np.ones((3, 3), np.uint8), borderValue=1)
        edge = nearest[(shape > inner) & (nearest >= 0) & usable][::2]
        silhouettes.append(shape)
        picture.append(np.full(len(edge), number))
        points.append(edge * (some.step or 1))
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
    apart, colour, pixel = np.zeros(count, np.float32), np.zeros(3, np.float32), np.zeros((3, count), np.float32)
    for a in range(height):
        for b in range(width):
            if len(always) and free[:, a, b].all():
                result[:, a, b] = always[:, a, b]
                continue
            for i in range(count):
                for c in range(3):
                    pixel[c, i] = pictures[i, a, b, c]
            for c in range(3):
                known = 0
                for i in range(count):
                    if free[i, a, b]:
                        values[known] = pixel[c, i]
                        known += 1
                colour[c] = middle(values, known) if known else 0
            if known < 4:
                result[:, a, b] = 2
                continue
            known = 0
            for i in range(count):
                apart[i] = max(abs(pixel[0, i] - colour[0]), abs(pixel[1, i] - colour[1]), abs(pixel[2, i] - colour[2]))
                if free[i, a, b]:
                    values[known] = apart[i]
                    known += 1
            limit = max(14.0, 4 * middle(values, known))
            for i in range(count):
                result[i, a, b] = apart[i] > limit
                if shadows and result[i, a, b]:
                    dim = (pixel[:, i] * colour).sum() / max((colour * colour).sum(), 1.0)
                    if 0.45 < dim < 1 and np.abs(pixel[:, i] - dim * colour).max() < 9:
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


def fit(shots, views, rounds=range(20), weigh=WEIGHT):
    """Improves the views of cameras that see the same arm: they share its zeros. One camera alone works too.

    Gauss-Newton with weights that let go of what is not the arm: cables, shadows, objects. shots: the angles and the
    scene of each camera. rounds: the later ones look for the outline closer to where it is drawn. weigh: the points.
    """
    steps = np.r_[np.full(7, 2e-3), 0.01, np.full(4, 0.2)]
    most = np.r_[np.tile(np.r_[np.full(3, 0.1), np.full(3, 0.08), 0.1, 0.1, 0.5], len(shots)), np.full(4, 4)]
    edges = [0.8] * len(shots)  # pixels between the drawn outline and the seen one, which is blurred; found on the way
    fields = [None] * len(shots)
    for number in rounds:
        normal, value, fits = np.zeros((len(most), len(most))), np.zeros(len(most)), []
        for k, ((angles, scene), view, edge) in enumerate(zip(shots, views, edges, strict=True)):
            height, width = scene.pictures.shape[1:3]
            silhouettes, picture, points = outline(pose(angles, view.zeros), view, width, height)
            if len(points) < 200:
                return [Fit(0.0, view) for view in views]
            if number < 4 or number % 4 == 0 or number in (rounds[0], rounds[-1]):
                fields[k] = distances(scene, silhouettes)

            def errors(step, angles=angles, view=view, field=fields[k], size=(width, height)):
                new, width = view.moved(step), size[0]
                at = new.seen(placed(pose(angles, new.zeros), picture, points)) * width + np.array(size) / 2 - 0.5
                x, y = np.clip(at, 0, np.array(size) - 1.01).T
                a, b = x.astype(int), y.astype(int)
                x, y = x - a, y - b
                top = field[picture, b, a] * (1 - x) + field[picture, b, a + 1] * x
                return top * (1 - y) + (field[picture, b + 1, a] * (1 - x) + field[picture, b + 1, a + 1] * x) * y

            error = errors(np.zeros(len(steps))) + edge
            known, reach = np.isfinite(error), max(3, 24 * 0.7**number)
            near = known & (np.abs(error) < reach)
            if near.sum() < 200:
                return [Fit(0.0, view) for view in views]
            if number == rounds[-1]:
                heavy = weigh[points] * known
                good, count = (np.abs(error) < 2) * heavy, np.bincount(picture, heavy)
                share, clear = float(good.sum() / heavy.sum()), count > 40
                low = np.sort(np.bincount(picture, good)[clear] / count[clear])
                enough = 3 * len(low) >= len(angles)
                fits.append(Fit(share, view, min(share, float(low[len(low) // 4])) if enough else 0.0))
                continue
            slopes = [(errors(step) - errors(-step)) / (2 * step.max()) for step in np.diag(steps)]
            slopes = np.stack([*slopes, np.ones(len(error))], 1)
            soft = max(2, reach / 4)
            weight = np.where(near & np.isfinite(slopes).all(1), weigh[points] / (1 + (error / soft) ** 2), 0)
            slopes, error = np.nan_to_num(slopes), np.nan_to_num(error)
            # Without evidence the zeros stay near 0, unless they are far off already, and the edge near 0.8.
            prior = soft**2 * len(error) / 4000 * np.r_[np.zeros(7), BEND, 1 / (36 + view.zeros[1:] ** 2), 40]
            at = np.r_[9 * k : 9 * k + 8, len(most) - 4 : len(most), 9 * k + 8]
            normal[np.ix_(at, at)] += slopes.T @ (slopes * weight[:, None]) + np.diag(prior)
            value[at] += slopes.T @ (weight * error) + prior * np.r_[np.zeros(7), view.bend, view.zeros[1:], edge - 0.8]
        if fits:
            return fits
        step = -np.linalg.solve(normal + 1e-3 * np.diag(np.diag(normal)), value)
        step *= min(1, (most / np.maximum(np.abs(step), 1e-12)).min())
        parts = step[:-4].reshape(-1, 9)
        views = [view.moved(np.r_[part[:8], step[-4:]]) for view, part in zip(views, parts, strict=True)]
        edges = [edge + part[8] for edge, part in zip(edges, parts, strict=True)]


def solve(angles, pictures):
    """The best fits for the pictures of one fixed camera and the scene that each of them needs, the best one first.

    angles: rows of six numbers, five in degrees and the gripper in percent. pictures: (count, height, width, 3).
    """

    def ranked(found):
        return sorted(found, key=lambda one: -one[0].share)

    def fits(scenes, starts, rounds, weigh=np.ones(len(POINTS))):
        return ranked([(fit([(angles, scenes[k])], [view], rounds, weigh)[0], k) for view, k in starts])

    def views(found):
        return [(one.view, shadows) for one, shadows in found]

    def different(found, least):
        kept = []
        for one in found:
            if all(drift(angles, other[0], one[0], ratio(pictures)) > least for other in kept):
                kept.append(one)
        return kept

    small, large = ([scene(pictures, width, shadows) for shadows in (False, True)] for width in (160, 320))
    found = []
    for seed in range(4):  # until two searches agree. One is enough for a clear picture and for one without an arm
        starts = search(angles, pictures, np.random.default_rng(seed))
        ways = {shadows for _, shadows in found[:1]} or (0, 1)  # what the first search liked better
        some = fits(small, [(view, shadows) for view in starts for shadows in ways], range(8))[:6]
        some = fits(small, views(some), range(8, 20))
        same = found and drift(angles, found[0][0], some[0][0], ratio(pictures)) < 0.01
        found = ranked(found + some)
        if same or not 0.3 < found[0][0].share < 0.85:
            break
    # The hand is small, so the search often takes the wrong one of its four ways.
    view, shadows = views(found)[0]
    turned = [(view._replace(zeros=view.zeros + (0, 0, 0, 0, quarter)), shadows) for quarter in (90, 180, 270)]
    found = ranked(found + fits(small, turned, range(6, 20)))
    found = found[:3] + different(found, 0.03)[1:2]
    # Many hands are not the usual one. They help to find the view, but the last word has the rest of the arm.
    found = fits(large, views(fits(large, views(found), range(10))), range(4, 20), WEIGHT)
    done = []
    for _ in range(4):  # a far camera with a long lens looks almost like a near one, so the way there is long
        starts = [one for one in found[:2] if not any(one is other for other in done)]
        done += starts
        again = fits(large, views(fits(small, views(starts), range(20), WEIGHT)), range(4, 20), WEIGHT)
        better = again[0][0].share - found[0][0].share
        found = ranked(again + found)
        if better < 0.01:
            break
    return [(one, large[shadows]) for one, shadows in different(found, 0.003)]


def ratio(pictures):
    return pictures.shape[1] / pictures.shape[2]


def drawn(angles, found):
    """Where a fit puts points of the arm and of the table in front of it, as shares of the picture's width."""
    every = np.flatnonzero(LINK < 5)[::97]
    frames = pose(angles, found.view.zeros)
    arm = placed(frames, np.repeat(np.arange(len(angles)), len(every)), np.tile(every, len(angles)))
    x, y = np.meshgrid(np.linspace(0.1, 0.4, 7), np.linspace(-0.2, 0.2, 9))
    points = np.r_[arm, np.c_[x.ravel(), y.ravel(), np.zeros(x.size)]]
    return found.view.seen(points), np.arange(len(points)) < len(arm)


def drift(angles, one, other, shape=0.75):
    """How far apart two fits draw the arm and the table, whichever is worse: a share of the picture's width."""
    if not (one.share and other.share):  # one of them failed
        return np.inf
    (first, arm), (second, _) = drawn(angles, one), drawn(angles, other)
    inside = (np.abs(first) < (0.5, shape / 2)).all(1)
    apart = np.linalg.norm(first - second, axis=1)
    return max((np.median(apart[part & inside]) for part in (arm, ~arm) if (part & inside).any()), default=np.inf)


def locate(shots):
    """Where the cameras of one data set stood: for each a fit and its errors, or None if the pictures do not tell.

    shots: the angles and the pictures of each camera. All cameras see the same arm, so an answer needs zeros that suit
    all cameras that have one. And each half of the pictures must keep the arm and the table where all pictures draw
    them. From far away a longer lens looks the same, so a camera's place is less certain than what it draws.
    The errors are the largest differences to these halves and to other solutions that fit almost as well.
    """
    shots = [(np.ascontiguousarray(angles, float), pictures) for angles, pictures in shots]
    found = [solve(*shot) for shot in shots]
    team, tries = [], [[]]  # the cameras with an answer and their fits, the best ones first
    for k in sorted(range(len(shots)), key=lambda k: -found[k][0][0].low):
        joined = [[one] for one in found[k]]
        if team:
            joined = []
            for old, new in itertools.product(tries[:2], found[k][:2]):
                for zeros in (old[0][0].view.zeros, new[0].view.zeros):
                    both, scenes = zip(*old, new, strict=True)
                    seen = [(shots[c][0], scene) for c, scene in zip([*team, k], scenes, strict=True)]
                    fits = fit(seen, [one.view._replace(zeros=zeros) for one in both], range(6, 20))
                    joined.append(list(zip(fits, scenes, strict=True)))
            joined.sort(key=lambda fits: -sum(one.share for one, _ in fits))
        alone = sum(found[c][0][0].share for c in [*team, k])
        good = sum(one.share for one, _ in joined[0]) > alone - 0.05 * len(joined[0])  # no camera spoils another
        if good and min(one.low for one, _ in joined[0]) >= LOW:
            team, tries = [*team, k], joined
    if not team:
        return [None] * len(shots)
    best, scenes = zip(*tries[0], strict=True)
    halves = []
    for h in (0, 1):
        parts = [(shots[c][0][h::2].copy(), scene(shots[c][1][h::2], 320, s.shadows)) for c, s in zip(team, scenes)]
        halves.append(fit(parts, [one.view for one in best], range(6, 20)))
    level = sum(one.share for one in best) - 0.02 * len(best)
    rivals = [[one for one, _ in fits] for fits in tries[1:] if sum(one.share for one, _ in fits) > level]
    answers = [None] * len(shots)
    for c, one, *others in zip(team, best, *halves, *rivals, strict=True):
        apart = [drift(shots[c][0], one, other, ratio(shots[c][1])) for other in others]
        if max(apart[:2]) <= APART and max(apart) <= 2 * APART:
            metres, degrees = np.max([other.view.far(one.view) for other in others], 0)
            zeros = np.max([np.abs((other.view.zeros - one.view.zeros + 180) % 360 - 180) for other in others], 0)
            answers[c] = one, {"picture": max(apart), "metres": metres, "degrees": degrees, "zeros": zeros}
    return answers
