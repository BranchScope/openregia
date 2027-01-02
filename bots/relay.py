"""What a Telegram call receives: the sound of the station, a packet at a time, and its picture, through a pipe that never ends.

OpenRegia is replaced at every update, and it may crash. The sound comes from the carrier, which does not stop for that. The picture
comes from OpenRegia in pieces of a second, each with its own copy of the sound: comparing the two sounds tells which moment of the
broadcast a piece belongs to. When no pieces arrive the last picture stays, and the new ones take its place from a complete one on,
at the moment of the sound they go with. For the library, and for who watches, nothing happened: one video, one clock.
"""
import asyncio
import collections
import contextlib
import ctypes
import logging
import os
import re
import struct
import tempfile
import time

import aiohttp

log = logging.getLogger("bots")
AGENT = "OpenRegia-Bots"

STEP = 0.02  # seconds of sound in a packet
LEAD = 1.0  # how early everything goes to the library
LATE = 1.0  # how late the sound may leave: beyond this it skips to where the picture is
LOW = 2.2  # seconds of picture left when it is time to prepare for the worst
REST = 0.125  # between two pictures while the last one stays
TURN = 2**33 / 90000  # the times of MPEG-TS begin again after 26 hours and a half
BEST = 510  # kbit/s, the most that Opus can do, and the sound of the station as it arrives
SILENCE = b"\xfc\xff\xfe"  # a packet of Opus that says nothing, in stereo


# ---------------------------------------------------------------- the sound: Ogg


def samples(packet: bytes) -> int:
    """How long a packet of Opus lasts, at 48 kHz."""
    how, frames = packet[0] >> 3, (1, 2, 2, packet[1] & 63 if len(packet) > 1 else 0)[packet[0] & 3]
    return frames * ((480, 960, 1920, 2880)[how & 3] if how < 12 else (480, 960)[how & 1] if how < 16 else 120 << (how & 3))


def joined(a: bytes, b: bytes) -> bytes:
    """One packet out of two of half the length."""
    n = len(a) - 1
    return bytes([a[0] | 2]) + (bytes([n]) if n < 252 else bytes([252 + (n & 3), (n - 252 - (n & 3)) // 4])) + a[1:] + b[1:]


class Pages:
    """Takes the packets out of an endless Ogg file that arrives a bit at a time."""

    def __init__(self):
        self.buf, self.part = b"", b""

    def feed(self, data: bytes):
        """Gives each packet with the sample it begins at."""
        self.buf += data
        while True:
            at = self.buf.find(b"OggS")
            if at < 0:
                self.buf = self.buf[-3:]
                return
            b = self.buf = self.buf[at:]
            if len(b) < 27 or len(b) < (body := 27 + b[26]) or len(b) < (end := body + sum(b[27:body])):
                return
            packets, p = [], self.part if b[5] & 1 else b""
            for n in b[27:body]:
                p += b[body : body + n]
                body += n
                if n < 255:
                    packets.append(p)
                    p = b""
            self.part, self.buf = p, b[end:]
            packets = [p for p in packets if p and p[:4] != b"Opus"]
            at = struct.unpack_from("<q", b, 6)[0] - sum(map(samples, packets))
            for p in packets:
                yield at, p
                at += samples(p)


class Sound:
    """The sound of the station as it arrives: each packet with the moment of the broadcast it belongs to."""

    KEEP = 20.0  # seconds, to compare a picture with

    def __init__(self, http: aiohttp.ClientSession, url: str):
        self.http, self.url = http, url
        self.line = collections.deque()
        self.past = collections.deque(maxlen=round(self.KEEP / STEP))
        self.half: tuple[float, bytes] | None = None
        self.heard = self.behind = 0.0  # which moment comes next, and how far from the last one it was at the beginning
        self.task: asyncio.Task | None = None

    async def open(self) -> None:
        """Returns when there is something to hear. TimeoutError: there is nothing."""
        self.task = asyncio.create_task(self._run())
        try:
            async with asyncio.timeout(15):
                had = 0
                while not self.past or len(self.past) - had > 20:  # the last seconds come all together
                    had = len(self.past)
                    await asyncio.sleep(0.2)
        except BaseException:
            await self.close()
            raise
        self.begin()

    async def close(self) -> None:
        if self.task:
            self.task.cancel()
            await asyncio.gather(self.task, return_exceptions=True)

    async def _run(self) -> None:
        while True:
            try:
                # A reading that lasts as long as the call. When the carrier itself is replaced it has to be asked again, and for some
                # seconds its name leads nowhere: no time to lose on that
                async with self.http.get(self.url, params={"back": 10}, headers={"User-Agent": AGENT}, timeout=aiohttp.ClientTimeout(total=None, connect=1.5, sock_read=10)) as r:
                    r.raise_for_status()
                    pages, zero = Pages(), float(r.headers.get("X-Zero", 0)) / 1000
                    heard = {p: at for at, p in self.past if len(p) > 100}  # the silences are all the same
                    async for data in r.content.iter_any():
                        for sample, packet in pages.feed(data):
                            zero = zero or time.time() - sample / 48000
                            if packet in heard:  # after some updates, or with another carrier, the same packet may have another date
                                zero, heard = heard[packet] - sample / 48000, {}
                            self._add(zero + sample / 48000, packet)
            except (aiohttp.ClientError, OSError, asyncio.TimeoutError) as e:
                log.info("the sound of a call stopped: %s", type(e).__name__)
            await asyncio.sleep(0.3)

    def _add(self, at: float, packet: bytes) -> None:
        half, self.half = self.half, None
        if samples(packet) == 480:  # where a sound gives way to another there are two halves
            if not half or half[1][0] != packet[0]:
                self.half = at, packet
                return
            at, packet = half[0], joined(half[1], packet)
        if self.past and at < self.past[-1][0] + STEP / 2:
            return  # heard already, before asking again
        self.line.append((at, packet))
        self.past.append((at, packet))

    def begin(self, at: float = 0.0) -> None:
        """Five seconds ago, if nobody says when: what is set aside is for when the carrier itself is replaced."""
        self.heard = max(at or self.past[-1][0] - 5, self.past[0][0])
        self.behind = self.past[-1][0] - self.heard

    def next(self) -> bytes | None:
        """The packet that comes next. None: it has not arrived."""
        line = self.line
        if line and line[-1][0] - self.heard > self.behind + 10:
            self.heard = line[-1][0] - self.behind  # after a long hole: nobody stays late forever. Each update may add a little too, and a station that is back sends up to two seconds early
        while line:
            at, packet = line.popleft()
            if at > self.heard - STEP / 2:
                self.heard = (self.heard if at < self.heard + STEP / 2 else at) + STEP  # what nobody has is skipped
                return packet
        return None


# ---------------------------------------------------------------- which moment a piece of video belongs to

SLOW = 8000  # samples a second are enough to compare


def _decode(packets: list[bytes]):
    """The sound of some packets in a row, in mono."""
    import numpy as np

    opus = ctypes.CDLL("libopus.so.0")
    opus.opus_decoder_create.restype = ctypes.c_void_p
    opus.opus_decode_float.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_int32, ctypes.c_void_p, ctypes.c_int, ctypes.c_int]
    opus.opus_decoder_destroy.argtypes = [ctypes.c_void_p]
    d, size = opus.opus_decoder_create(SLOW, 1, None), round(SLOW * STEP)
    out = np.zeros(size * len(packets), np.float32)
    for i, p in enumerate(packets):
        opus.opus_decode_float(d, p, len(p), out.ctypes.data + 4 * size * i, size, 0)
    opus.opus_decoder_destroy(d)
    return out


def match(past: list[tuple[float, bytes]], piece: list[tuple[float, bytes]], about: float) -> tuple[float, float]:
    """How much has to be added to the time of a piece to have the one of the broadcast, and how alike the two sounds are (up to 1). Music
    repeats itself: it looks within two seconds of what it is told."""
    import numpy as np

    begin = len(past)  # what goes on without a hole, up to the last one
    while begin > 1 and abs(past[begin - 1][0] - past[begin - 2][0] - STEP) < STEP / 4:
        begin -= 1
    past = past[max(begin - 1, 0) :]
    if len(past) < len(piece) or len(piece) < 25:
        return 0.0, 0.0
    a, b = _decode([p for _, p in past]), _decode([p for _, p in piece])
    a[:160], b[:160] = 0, 0  # a decoder needs a moment to find its feet
    power = float(b @ b)
    if power / len(b) < 1e-7:
        return 0.0, 0.0  # silence looks like any other silence
    n = 1 << (len(a) + len(b)).bit_length()
    alike = np.fft.irfft(np.fft.rfft(a, n) * np.conj(np.fft.rfft(b, n)), n)[: len(a) - len(b) + 1]
    total = np.concatenate([[0.0], np.cumsum(a.astype(np.float64) ** 2)])
    alike /= np.sqrt(np.maximum(total[len(b) :] - total[: -len(b)], power / 100) * power)
    zero = past[0][0] - piece[0][0]
    first, last = (min(max(round((about - zero + x) * SLOW), 0), len(alike)) for x in (-2, 2))
    if first >= last:
        return 0.0, 0.0
    i = first + int(np.argmax(alike[first:last]))
    return zero + i / SLOW, float(alike[i])


# ---------------------------------------------------------------- the picture: from MPEG-TS to Matroska


class Shot:
    """One picture, as it was encoded."""

    __slots__ = ("at", "units", "whole", "run")

    def __init__(self, at: float, units: list[bytes], run: int = 0):
        self.at, self.units, self.run = at, units, run
        self.whole = any(u[0] & 31 == 5 for u in units)

    def moved(self, by: float) -> "Shot":
        s = Shot.__new__(Shot)
        s.at, s.units, s.whole, s.run = self.at + by, self.units, self.whole, self.run
        return s

    def sized(self) -> bytes:
        return b"".join(len(u).to_bytes(4, "big") + u for u in self.units)

    def marked(self) -> bytes:
        return b"".join(b"\0\0\0\1" + u for u in self.units)


def units(data: bytes) -> list[bytes]:
    """The parts of a picture, without what marks their beginning."""
    out, at = [], data.find(b"\0\0\1")
    while at >= 0:
        end = data.find(b"\0\0\1", at + 3)
        u = data[at + 3 : end] if end >= 0 else data[at + 3 :]
        if u and u[0] & 31 != 9:  # the one that only says that a picture begins is not needed
            out.append(u.rstrip(b"\0") if end >= 0 else u)
        at = end
    return out


def unpack(ts: bytes) -> tuple[list[Shot], list[tuple[float, bytes]]]:
    """The pictures and the packets of Opus of a piece, with the times written in it."""
    import numpy as np

    shots, sounds = [], []
    a = np.frombuffer(ts, np.uint8, len(ts) // 188 * 188).reshape(-1, 188)
    pid = (a[:, 1] & 31).astype(np.uint16) << 8 | a[:, 2]
    begins = a[:, 1] & 0x40 != 0
    skip = np.where(a[:, 3] & 0x20 != 0, 5 + a[:, 4].astype(np.int32), 4)
    for p in np.unique(pid):
        rows = np.flatnonzero(pid == p)
        starts = np.flatnonzero(begins[rows])
        for i, s in enumerate(starts):
            group = rows[s : starts[i + 1] if i + 1 < len(starts) else len(rows)]
            first, rest = a[group[0], skip[group[0]] :].tobytes(), group[1:]
            if first[:3] != b"\0\0\1" or not first[7] & 0x80:
                break  # not a stream with times
            if len(rest) and (skip[rest[:-1]] == 4).all():
                b = first + a[rest[:-1], 4:].tobytes() + a[rest[-1], skip[rest[-1]] :].tobytes()
            else:
                b = first + b"".join(a[r, skip[r] :].tobytes() for r in rest)
            t = ((b[9] >> 1 & 7) << 30 | b[10] << 22 | b[11] >> 1 << 15 | b[12] << 7 | b[13] >> 1) / 90000
            data = b[9 + b[8] :]
            if b[3] & 0xF0 == 0xE0:
                if u := units(data):
                    shots.append(Shot(t, u))
            elif b[3] == 0xBD:
                while len(data) > 3 and data[0] == 0x7F and data[1] & 0xE0 == 0xE0:
                    flags, n, k = data[1], 0, 2
                    while data[k] == 255:
                        n, k = n + 255, k + 1
                    n, k = n + data[k], k + 1
                    k += 2 * (flags >> 4 & 1) + 2 * (flags >> 3 & 1)
                    if flags & 4:
                        k += 1 + data[k]
                    sounds.append((t, data[k : k + n]))
                    t, data = t + STEP, data[k + n :]
    return shots, sounds


def measures(sps: bytes) -> tuple[int, int]:
    """Width and height of a video, from what comes before its complete pictures."""
    bits, at = "".join(f"{x:08b}" for x in sps[4:].replace(b"\0\0\3", b"\0\0")), 0

    def read(n: int) -> int:
        nonlocal at
        at += n
        return int(bits[at - n : at] or "0", 2)

    def number() -> int:
        zeros = 0
        while read(1) == 0 and zeros < 32:
            zeros += 1
        return (1 << zeros) - 1 + (read(zeros) if zeros else 0)

    number()
    if sps[1] in (100, 110, 122, 244):
        number(), number(), number(), read(1)
        if read(1):
            raise ValueError("a video made in an unusual way")
    number()
    if number() == 0:
        number()
    number(), read(1)
    wide, high, frames = number() + 1, number() + 1, read(1)
    if not frames:
        read(1)
    read(1)
    cut = [number() for _ in range(4)] if read(1) else [0] * 4
    return wide * 16 - 2 * (cut[0] + cut[1]), (high * 16 - 2 * (cut[2] + cut[3])) * (2 - frames)


class Matroska:
    """Writes the pictures. Each has a cluster of its own, which is complete as soon as it leaves."""

    def __init__(self):
        self.zero = 0.0

    @staticmethod
    def _tag(id: int, body: bytes | int | str, size: bytes = b"") -> bytes:
        if isinstance(body, int):
            body = body.to_bytes(max((body.bit_length() + 7) // 8, 1), "big")
        elif isinstance(body, str):
            body = body.encode()
        return id.to_bytes((id.bit_length() + 7) // 8, "big") + (size or (len(body) | 1 << 56).to_bytes(8, "big")) + body

    def opening(self, first: Shot, pace: float) -> bytes:
        t, self.zero = self._tag, first.at
        sps, pps = (next(u for u in first.units if u[0] & 31 == k) for k in (7, 8))
        wide, high = measures(sps)
        how = b"\1" + sps[1:4] + b"\xff\xe1" + len(sps).to_bytes(2, "big") + sps + b"\1" + len(pps).to_bytes(2, "big") + pps
        if sps[1] in (100, 110, 122, 244):
            how += b"\xfd\xf8\xf8\0"
        track = t(0xD7, 1) + t(0x73C5, 1) + t(0x83, 1) + t(0x9C, 0) + t(0x86, "V_MPEG4/ISO/AVC") + t(0x23E383, round(pace * 1e9)) + t(0x63A2, how) + t(0xE0, t(0xB0, wide) + t(0xBA, high))
        return (
            t(0x1A45DFA3, t(0x4286, 1) + t(0x42F7, 1) + t(0x42F2, 4) + t(0x42F3, 8) + t(0x4282, "matroska") + t(0x4287, 4) + t(0x4285, 2))
            + t(0x18538067, b"", b"\1" + b"\xff" * 7)  # it never ends
            + t(0x1549A966, t(0x2AD7B1, 1_000_000) + t(0x4D80, "OpenRegia") + t(0x5741, "OpenRegia"))
            + t(0x1654AE6B, t(0xAE, track))
        )

    def write(self, s: Shot) -> bytes:
        return self._tag(0x1F43B675, self._tag(0xE7, round((s.at - self.zero) * 1000)) + self._tag(0xA3, b"\x81\0\0" + (b"\x80" if s.whole else b"\0") + s.sized()))


class Picture:
    """The pictures of the station, in line for their moment."""

    def __init__(self, http: aiohttp.ClientSession, url: str, sound: Sound):
        self.http, self.url, self.sound = http, url, sound
        self.line: collections.deque[Shot] = collections.deque()
        self.seen: collections.deque[str] = collections.deque(maxlen=50)
        self.run, self.shift, self.fixed = "", 0.0, False  # the video that is arriving, and what brings it to the time of the broadcast
        self.reached, self.turn = 0.0, 0  # its last time, and how many came before
        self.held: list[list[Shot]] = []  # its pieces, while that is not known
        self.doubt, self.checked = None, 0.0
        self.age = 2.5  # how late the end of a piece arrives
        self.last, self.on = 0.0, -1  # the last picture that went out, and the video it was of
        self.group: list[Shot] = []  # from the last complete picture on
        self.still: list[Shot] = []  # the last one, for when there are no others
        self.shown = 0  # how many times
        self.making: asyncio.Task | None = None
        self.caught = False  # those that were there have all been taken
        self.fed = self.began = 0.0  # when the last picture got in line, and the first one of this video arrived

    # -------------------------------------------- what arrives

    async def watch(self) -> None:
        while True:
            try:
                wait = 0.4 if await self._look() else 0.2
            except (aiohttp.ClientError, OSError, asyncio.TimeoutError, ValueError, IndexError):
                wait = 0.5  # OpenRegia is away, or has not made any yet
            await asyncio.sleep(wait)

    async def _get(self, url: str, wait: float) -> bytes:
        async with self.http.get(url, headers={"User-Agent": AGENT}, timeout=aiohttp.ClientTimeout(total=wait, connect=3)) as r:
            r.raise_for_status()
            return await r.read()

    async def _look(self) -> bool:
        names = re.findall(r"^[^#\s]+\.ts", (await self._get(self.url, 35)).decode(), re.M)
        new = [n for n in names if n not in self.seen][-12 if self.seen else -6 :]
        for i, n in enumerate(new, 1 - len(new)):
            b = await self._get(self.url.rsplit("/", 1)[0] + "/" + n, 10)
            self.seen.append(n)
            shots, sounds = await asyncio.to_thread(unpack, b)
            if shots and shots[0].whole:
                await self._take(n.rsplit("_", 1)[0], shots, sounds, -i)
        self.caught = True
        return bool(new)

    async def _take(self, run: str, shots: list[Shot], sounds: list, older: float) -> None:
        now = time.time()
        shots = [s.moved(round((self.reached - s.at) / TURN) * TURN) for s in shots]
        before, self.reached = self.reached, shots[-1].at
        sounds = [(t + round((self.reached - t) / TURN) * TURN, p) for t, p in sounds]
        if run != self.run or not -0.1 < shots[0].at - before < 1.5:  # the same names may go on with the times of another encoder
            self.run, self.fixed, self.held, self.doubt = run, False, [], None
            self.turn += 1
            self.began = time.monotonic()
        for s in shots:
            s.run = self.turn
        about = now - older - self.age - shots[-1].at
        if not self.fixed:
            self.held = self.held[-7:] + [shots]
            shift, alike = await self._match(sounds, about)
            if alike > 0.85:
                self.age += about - shift
            elif time.monotonic() - self.began < 8:
                return
            else:
                shift = about  # nothing to compare: as late as it usually is
            self.shift, self.fixed, self.checked = shift, True, time.monotonic()
            log.info("the picture of a call is in time with its sound (%.2f)", alike)
            for p in self.held:
                self._line_up(p)
            self.held = []
            return
        if time.monotonic() - self.checked > 20:  # the station may have lost a moment of sound since then
            self.checked = time.monotonic()
            shift, alike = await self._match(sounds, self.shift)
            if alike > 0.85:
                self.age += (about - shift) / 4
                if abs(shift - self.shift) < 0.03:
                    self.doubt = None
                elif self.doubt is not None and abs(shift - self.doubt) < 0.03:
                    self.shift, self.doubt = shift, None
                else:
                    self.doubt, self.checked = shift, self.checked - 17
        self._line_up(shots)

    async def _match(self, sounds: list, about: float) -> tuple[float, float]:
        return await asyncio.to_thread(match, list(self.sound.past), sounds, about)

    def _line_up(self, shots: list[Shot]) -> None:
        for s in shots:
            s = s.moved(self.shift)
            if self.line and s.at <= self.line[-1].at:
                continue
            self.line.append(s)
            self.fed = time.monotonic()
            self.group = [s] if s.whole else self.group + [s]

    # -------------------------------------------- what goes out

    def due(self, until: float, played: float, late: float) -> Shot | None:
        """The next picture, if its moment comes before that one. All the times are those of the call, late on the broadcast by that much."""
        line = self.line
        while line and (line[0].at + late < self.last + 0.005 or line[0].run != self.on and not line[0].whole):
            if line.popleft().run == self.on:
                self.on = -1  # one is missing: from here on it takes a complete one
        if not (self.still or self.making) and self.group and (line[-1].at + late if line else self.last) - played < LOW and time.monotonic() - self.fed > 1.5:
            self.making = asyncio.create_task(self._rest(self.group))
        if line and line[0].at + late <= until:
            s = line.popleft()
            if self.still and s.at > self.still[0].at:
                self.still = []
            s = s.moved(late)
            self.on, self.shown = s.run, 0
        elif self.still and not (line and line[0].at + late < self.last + 1.5 * REST) and self.last + REST <= until:
            s = self.still[self.shown % len(self.still)].moved(0)
            s.at = self.last + REST
            self.on, self.shown = -1, self.shown + 1
        else:
            return None
        self.last = s.at
        return s

    async def _rest(self, group: list[Shot]) -> None:
        """Makes a couple of seconds of video out of the last picture, as heavy as those before it."""
        try:
            weight = max(sum(map(len, group[0].units)) * 8 // 1000, 200)
            p = await asyncio.create_subprocess_exec(
                "nice", "-n", "5", "ffmpeg", "-v", "error", "-threads", "2", "-f", "h264", "-i", "pipe:0", "-an",
                "-vf", f"select=gte(n\\,{len(group) - 1}),loop=15:1:0,setpts=N/({1 / REST:g}*TB),setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709", "-fps_mode", "passthrough", "-frames:v", "16",
                "-c:v", "libx264", "-threads", "2", "-preset", "veryfast", "-profile:v", "high", "-bf", "0", "-g", "16", "-sc_threshold", "0", "-crf", "20", "-maxrate", f"{weight}k", "-bufsize", f"{weight}k", "-x264-params", "aud=1",
                "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-f", "h264", "pipe:1",
                stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE)
            try:
                out, _ = await asyncio.wait_for(p.communicate(b"".join(s.marked() for s in group)), 20)
            finally:
                if p.returncode is None:
                    p.kill()
            still = [Shot(group[-1].at, u) for u in map(units, re.split(rb"\x00\x00\x00\x01\x09", out)) if u]
            if self.group is group and still and still[0].whole:  # no other has arrived meanwhile
                self.still = still
        except (OSError, asyncio.TimeoutError) as e:
            log.warning("the last picture of a call: %s", type(e).__name__)
        finally:
            self.making = None


# ---------------------------------------------------------------- one call


class Coder:
    """The sound of a call at the quality somebody chose for it. At the best one the packets of the station go out as they are.

    The encoder of the library would do it too, but it always asks Opus to repeat something of the packet before, and then, as soon as
    one packet in a hundred is lost while somebody speaks, Opus leaves the coding made for music for the one made for voices."""

    opus = None

    def __init__(self, kbps: int = 0, joined: bool = False):
        """joined: left and right together."""
        self.coder = self.decoder = None
        if not kbps or kbps >= BEST and not joined:
            return
        if not Coder.opus:
            o = Coder.opus = ctypes.CDLL("libopus.so.0")
            o.opus_encoder_create.restype = o.opus_decoder_create.restype = ctypes.c_void_p
            o.opus_encoder_ctl.argtypes = [ctypes.c_void_p, ctypes.c_int]  # the rest has no fixed type
            o.opus_encode.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_int, ctypes.c_char_p, ctypes.c_int32]
            o.opus_decode.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_int32, ctypes.c_void_p, ctypes.c_int, ctypes.c_int]
            o.opus_encoder_destroy.argtypes = o.opus_decoder_destroy.argtypes = [ctypes.c_void_p]
        n = 1 if joined else 2
        self.size = round(48000 * STEP)
        self.pcm, self.room = (ctypes.c_int16 * (n * self.size))(), ctypes.create_string_buffer(1500)
        self.decoder = self.opus.opus_decoder_create(48000, n, None)  # told one channel, it puts the two together by itself
        self.coder = self.opus.opus_encoder_create(48000, n, 2049, None)  # OPUS_APPLICATION_AUDIO
        for what, value in ((4002, kbps * 1000), (4006, 0), (4024, 3002)):  # the rate, always the same, and it is music
            self.opus.opus_encoder_ctl(self.coder, what, ctypes.c_int(value))

    def packet(self, p: bytes) -> bytes:
        if not self.coder:
            return p
        if self.opus.opus_decode(self.decoder, p, len(p), self.pcm, self.size, 0) != self.size:
            ctypes.memset(self.pcm, 0, ctypes.sizeof(self.pcm))  # it cannot be read
        n = self.opus.opus_encode(self.coder, self.pcm, self.size, self.room, len(self.room))
        return self.room.raw[:n] if n > 0 else SILENCE

    def __del__(self):
        if self.coder:
            self.opus.opus_encoder_destroy(self.coder)
            self.opus.opus_decoder_destroy(self.decoder)


class Gate:
    """Tells when the library has sent what it was given.

    It sends the packets from a thread of its own. When that one waits for the processor, as on a busy server, and wakes up with two
    packets to send, it throws the older one away, and that is heard. So the next packet is handed over only when the thread is asleep
    again: nothing is lost, it all leaves a little later. Nothing tells which thread is of which call, so all the calls share one of these."""

    LONG = 1.0  # seconds: more than this and something else is wrong
    KEEP = 0.001  # how long an answer is good for

    def __init__(self):
        self.threads, self.listed = [], -9.0
        self.answer, self.at = False, -9.0

    def look(self) -> None:
        """There is a new connection, with a thread of its own."""
        self.threads, self.listed = [t for t in os.listdir("/proc/self/task") if "AudioEncoder" in self._read(t, "comm")], time.monotonic()
        self.at = -9.0

    def busy(self, since: float) -> bool:
        """since: when the last packet was handed over. An answer from before says nothing about it."""
        now = time.monotonic()
        if now - self.listed > 1:
            self.look()
        if self.at <= since or now - self.at > self.KEEP:
            self.answer, self.at = any(self._read(t, "stat").rpartition(")")[2][1:2] not in ("S", "") for t in self.threads), now
        return self.answer

    @staticmethod
    def _read(thread: str, what: str) -> str:
        try:
            with open(f"/proc/self/task/{thread}/{what}") as f:
                return f.read()
        except OSError:  # it has just ended
            return ""

    async def free(self, since: float) -> None:
        end = time.monotonic() + self.LONG
        while self.busy(since) and time.monotonic() < end:
            await asyncio.sleep(0.001)


class Pipe(asyncio.BaseProtocol):
    """One end is here, the library reads the other one with a command."""

    def __init__(self, path: str):
        self.path, self.out, self.gone = path, None, asyncio.Event()
        os.mkfifo(path, 0o600)
        self.command = f"cat {path}"

    async def open(self) -> None:
        for _ in range(1500):
            with contextlib.suppress(OSError):  # nobody is reading yet
                fd = os.open(self.path, os.O_WRONLY | os.O_NONBLOCK)
                self.out, _ = await asyncio.get_running_loop().connect_write_pipe(lambda: self, os.fdopen(fd, "wb", 0))
                return
            await asyncio.sleep(0.01)
        raise TimeoutError

    def connection_lost(self, _) -> None:
        self.gone.set()

    def write(self, b: bytes) -> None:
        if self.out.get_write_buffer_size() > 32 << 20:  # the library no longer takes anything
            self.close()
        if not self.gone.is_set():
            self.out.write(b)

    def close(self) -> None:
        if self.out and not self.gone.is_set():
            self.gone.set()
            self.out.abort()
        with contextlib.suppress(OSError):
            os.unlink(self.path)


class Relay:
    """What goes into a call. After open() the library can read picture_command, and after start() the sound leaves too."""

    gate = Gate()

    def __init__(self, http: aiohttp.ClientSession, voice: str, video: str = "", kbps: int = 0, joined: bool = False):
        self.sound, self.coder = Sound(http, voice), Coder(kbps, joined)
        self.picture = Picture(http, video, self.sound) if video else None
        self.tasks: list[asyncio.Task] = []
        self.said: collections.deque[bytes] = collections.deque(maxlen=5)  # the last that left
        self.ready: collections.deque[bytes] = collections.deque()  # the sound of the next second
        self.pipe: Pipe | None = None
        self.folder = None
        self.first = 0.0  # the moment of the broadcast it begins from
        self.began = 0.0  # when that one left, by the clock of the program

    picture_command = property(lambda self: self.pipe.command)

    async def open(self) -> None:
        """Returns when there is enough to begin. TimeoutError: the station cannot be heard, or seen."""
        try:
            await self.sound.open()
            if self.picture:
                self.tasks.append(asyncio.create_task(self.picture.watch()))
                async with asyncio.timeout(30):
                    while not self._begin():
                        await asyncio.sleep(0.05)
                self.folder = tempfile.TemporaryDirectory(prefix="call-")
                self.pipe = Pipe(f"{self.folder.name}/picture")
        except BaseException:
            await self.close()
            raise

    def start(self, push, over) -> None:
        """The call is there: push takes a packet of sound, and over is called if nothing leaves any more. The library shows the picture as
        soon as it arrives, so the two begin together."""

        async def work(what):
            try:
                await what
            except Exception as e:
                log.warning("what goes into a call: %s", type(e).__name__)
            await asyncio.sleep(2)  # if somebody closed the call, Telegram has the time to say so
            over()

        self.gate.look()
        self.tasks += [asyncio.create_task(work(self._play())), asyncio.create_task(work(self._speak(push)))]

    def tune(self, kbps: int, joined: bool) -> None:
        """Another quality from the next packet on."""
        self.coder = Coder(kbps, joined)
        for p in self.said:  # each packet leans on those before it
            self.coder.packet(p)

    async def close(self) -> None:
        for t in self.tasks:
            t.cancel()
        if self.picture and self.picture.making:
            self.picture.making.cancel()
        await asyncio.gather(*self.tasks, self.sound.close(), return_exceptions=True)
        if self.pipe:
            self.pipe.close()
        if self.folder:
            self.folder.cleanup()

    def _begin(self) -> bool:
        """Chooses from which moment: a complete picture about four seconds before the last one. False: it is early."""
        if self.picture:
            whole = [s.at for s in self.picture.line if s.whole and s.at > self.sound.past[0][0]]
            if len(whole) < 4 or not self.picture.caught:
                return False
            self.sound.begin(whole[-4])
        else:
            self.sound.begin()
        self.first = self.sound.heard
        return True

    async def _play(self) -> None:
        try:
            if self.pipe:
                await self.pipe.open()
            loop, film = asyncio.get_running_loop(), Matroska()
            await asyncio.sleep(-loop.time() % STEP)  # all the calls send together, and one look of the gate is enough for all
            self._begin()  # joining the call took its time
            self.began, start = loop.time(), self.first
            sent = start  # when the packet that comes next leaves. It is late on its own moment if there was a hole
            if p := self.picture:
                while p.line[0].at < start:
                    p.line.popleft()
                self.pipe.write(film.opening(p.line[0], p.line[1].at - p.line[0].at))
                p.last = start - 0.01
            while not (self.pipe and self.pipe.gone.is_set()):
                played = start + loop.time() - self.began
                until = played + LEAD
                while sent <= until:
                    if not (packet := self.sound.next()):
                        if sent > played + 0.2:
                            break  # it is still in time
                        packet = SILENCE
                    self.ready.append(packet)
                    sent += STEP
                while p and (s := p.due(until, played, sent - self.sound.heard)):
                    self.pipe.write(film.write(s))
                await asyncio.sleep(0.02)
        finally:
            if self.pipe:
                self.pipe.close()

    async def _speak(self, push) -> None:
        """A packet every 20 milliseconds, by the clock. What was late catches up, unless it is too late: then all of it is skipped at
        once, because the picture did not wait."""
        loop = asyncio.get_running_loop()
        while not self.ready:
            await asyncio.sleep(0.002)
        n, given = 0, 0.0
        while True:
            await asyncio.sleep(max(self.began + n * STEP - loop.time(), 0))
            await self.gate.free(given)
            late = loop.time() - self.began - n * STEP
            skip = round(late / STEP) if late > LATE else 0
            while len(self.ready) <= skip:
                await asyncio.sleep(0.002)
            for _ in range(skip):
                self.ready.popleft()
            self.said.append(self.ready.popleft())
            await push(self.coder.packet(self.said[-1]))
            given = time.monotonic()
            n += skip + 1
