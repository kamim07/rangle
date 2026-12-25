"""A published file that is read in pieces."""

import http.client
import io
import time
import urllib.error
import urllib.request


class Remote(io.RawIOBase):
    def __init__(self, url):
        self.url, self.position = url, 0
        data, where = self.piece(0, 1)
        self.length = int(where.split("/")[1])

    def piece(self, first, count):
        for attempt in range(8):
            request = urllib.request.Request(self.url, headers={"Range": f"bytes={first}-{first + count - 1}"})
            try:
                with urllib.request.urlopen(request, timeout=60) as response:
                    # Where the file really is; asking there again does not count against the hub's limit.
                    self.url = response.url
                    return response.read(), response.headers["Content-Range"]
            except (OSError, http.client.HTTPException) as error:
                if attempt == 7 or getattr(error, "code", 500) in (400, 401, 403, 404, 410):
                    raise
                time.sleep(4 if getattr(error, "code", 0) == 429 else 0.5)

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
