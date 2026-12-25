"""Reads LeRobot data sets from the Hugging Face hub in pieces: only the joint numbers and a few pictures."""

import io
import json

import numpy as np

from .remote import Remote
from .units import DEGREES, arm_unit, describe, to_degrees

USUAL = 2633, 2365, 2215, 2331, 3883  # median reach of 743 published arms, in steps of the encoder
HUB = "https://huggingface.co/datasets/{}/resolve/{}/{}"


class DataSet:
    """A published data set, and six neighbouring episodes of it: later ones often show another scene or camera."""

    def __init__(self, name, revision="main", first=0):
        self.name, self.revision, self.first, self.tables = name, revision, first, {}
        self.info = json.load(self.open("meta/info.json"))
        self.fps, self.features = self.info["fps"], self.info["features"]
        self.episodes = self._episodes()

    def open(self, path):
        remote = Remote(HUB.format(self.name, self.revision, path))
        # Small files come in one piece, large ones as they are read.
        return io.BytesIO(remote.read()) if remote.length < 1_500_000 else io.BufferedReader(remote, 1 << 18)

    def table(self, path, columns, first=0, count=None):
        """These columns of these rows of a Parquet file as arrays."""
        import pyarrow.parquet as parquet

        if path not in self.tables:
            self.tables[path] = parquet.ParquetFile(self.open(path))
        file = self.tables[path]
        starts = np.cumsum([0] + [file.metadata.row_group(k).num_rows for k in range(file.num_row_groups)])
        last = starts[-1] if count is None else first + count
        groups = np.flatnonzero((starts[1:] > first) & (starts[:-1] < last))
        table = file.read_row_groups(groups.tolist(), columns=columns).combine_chunks()
        rows = slice(first - starts[groups[0]], last - starts[groups[0]])
        return [np.stack(table[column].to_numpy(zero_copy_only=False))[rows] for column in columns]

    @property
    def cameras(self):
        return [key for key, feature in self.features.items() if feature["dtype"] == "video"]

    def _episodes(self):
        """Data file, first row, count of rows, and for each camera file and second."""
        info = self.info
        if "episode_index" in info["data_path"]:  # version 2 has files for every episode
            size, found = info.get("chunks_size") or 1000, []
            for episode in range(self.first, min(self.first + 6, info["total_episodes"])):
                at = {"episode_chunk": episode // size, "episode_index": episode}
                videos = {key: (info["video_path"].format(video_key=key, **at), 0.0) for key in self.cameras}
                found.append((info["data_path"].format(**at), 0, None, videos))
            return found
        start = ["dataset_from_index", "length", "data/chunk_index", "data/file_index"]
        parts = "chunk_index", "file_index", "from_timestamp"
        columns = start + [f"videos/{key}/{part}" for key in self.cameras for part in parts]
        table = np.stack(self.table("meta/episodes/chunk-000/file-000.parquet", columns), 1).astype(float)
        found = []
        for row in table[self.first : self.first + 6]:
            begin = table[(table[:, 2:4] == row[2:4]).all(1), 0].min()  # rows are counted over all files
            at = lambda k: {"chunk_index": int(row[k]), "file_index": int(row[k + 1])}  # noqa: E731, B023
            videos = {
                key: (info["video_path"].format(video_key=key, **at(4 + 3 * k)), row[6 + 3 * k])
                for k, key in enumerate(self.cameras)
            }
            found.append((info["data_path"].format(**at(2)), int(row[0] - begin), int(row[1]), videos))
        return found

    def sample(self, column="observation.state", rows=20_000):
        """Enough numbers to know the arm's joints, also from later episodes in the same file."""
        files = {path: first for path, first, _, _ in reversed(self.episodes)}
        return np.concatenate([self.table(path, [column], first, rows)[0] for path, first in files.items()])

    def joints(self, column="observation.state"):
        """The stored numbers, and for every row its episode and its place in it."""
        parts = [self.table(path, [column], first, count)[0] for path, first, count, _ in self.episodes]
        episode = np.repeat(np.arange(len(parts)), [len(rows) for rows in parts])
        place = np.concatenate([np.arange(len(rows)) for rows in parts])
        return np.concatenate(parts).astype(np.float32), episode, place

    def pictures(self, camera, episode, place):
        """Pictures of one camera for these rows, 480 pixels wide. Rows without a picture are left out."""
        import av
        import cv2

        rows, pictures = [], []
        for number in np.unique(episode):
            path, start = self.episodes[number][3][camera]
            with av.open(self.open(path)) as video:
                stream = video.streams.video[0]
                for row in np.flatnonzero(episode == number):
                    second = start + place[row] / self.fps
                    video.seek(int(second / stream.time_base), stream=stream)
                    for frame in video.decode(stream):
                        if frame.time > second - 0.5 / self.fps:
                            picture = frame.to_ndarray(format="bgr24")
                            size = 480, round(480 * frame.height / frame.width)
                            pictures.append(cv2.resize(picture, size, interpolation=cv2.INTER_AREA))
                            rows.append(row)
                            break
        return np.array(rows, int), np.array(pictures)


def moments(angles, episode, fps, count=40, fastest=30):
    """Rows in which the arm moves slowly (degrees a second) and its poses differ as much as possible."""
    reach = max(1, round(fps / 10))
    slow = np.zeros(len(angles), bool)
    speed = np.abs(angles[2 * reach :, :5] - angles[: -2 * reach, :5]).max(1) * fps / (2 * reach)
    slow[reach:-reach] = (speed <= fastest) & (episode[2 * reach :] == episode[: -2 * reach])
    rows = np.flatnonzero(slow)
    if len(rows) < count:
        return rows
    pose = angles[rows, :4]  # turning the hand hardly changes the outline
    chosen = [np.abs(pose - np.median(pose, 0)).max(1).argmin()]
    far = np.full(len(rows), np.inf)
    while len(chosen) < count:
        far = np.minimum(far, np.abs(pose - pose[chosen[-1]]).max(1))
        chosen.append(far.argmax())
    return np.sort(rows[chosen])


def watch(data, camera):
    """The unit of an arm's numbers, the angles of up to 40 moments in degrees, and the camera's pictures of them."""
    sample = data.sample()
    if sample.shape[1] != 6:
        raise ValueError("Only single arms with six joints are supported")
    joints = [describe(column.astype(np.float32), gripper=k == 5) for k, column in enumerate(sample.T)]
    numbers, episode, place = data.joints()
    if arm_unit(joints) is None:
        raise ValueError(f"The recording does not tell the unit of its joints: {[j.unit for j in joints]}")
    angles = to_degrees(numbers, joints)
    for k, reach in enumerate(USUAL):  # a joint that stands still hides its scale, but then it hardly matters
        if np.isnan(angles[:, k]).any():
            angles[:, k] = numbers[:, k] * reach * DEGREES / 200
    rows = moments(angles, episode, data.fps)
    seen, pictures = data.pictures(camera, episode[rows], place[rows])
    return arm_unit(joints), angles[rows[seen]], pictures
