"""The sound and the picture of a call while OpenRegia is replaced, or crashes, with make-believe servers: python test_relay.py [CALLS]

Each call has a station that goes away at a moment of its own, for a while of its own, and comes back with another video. What the
library would have received is then read from beginning to end, as strictly as Telegram does.
"""
import asyncio
import contextlib
import json
import math
import os
import pathlib
import random
import struct
import subprocess
import sys
import tempfile
import time
import zlib

import aiohttp
import numpy as np
from aiohttp import web

import relay

_mirror = bytes(int(f"{i:08b}"[::-1], 2) for i in range(256))


def checksum(page: bytes) -> int:
    """The one of Ogg has the same polynomial as the one of zlib, with the bits in the other order."""
    return int(f"{zlib.crc32(page.translate(_mirror), 0xFFFFFFFF) ^ 0xFFFFFFFF:032b}"[::-1], 2)


class Ogg:
    """Writes one packet on each page."""

    def __init__(self):
        self.pages = self.samples = 0

    def page(self, packet: bytes, flags: int = 0) -> bytes:
        self.samples += 0 if packet[:4] == b"Opus" else relay.samples(packet)
        laces = bytes([255] * (len(packet) // 255) + [len(packet) % 255])
        head = struct.pack("<4sBBqII", b"OggS", 0, flags, self.samples, 1, self.pages)
        tail = bytes([len(laces)]) + laces + packet
        self.pages += 1
        return head + struct.pack("<I", checksum(head + bytes(4) + tail)) + tail

    def opening(self) -> bytes:
        return self.page(b"OpusHead" + struct.pack("<BBHIhB", 1, 2, 312, 48000, 0, 0), 2) + self.page(b"OpusTags" + struct.pack("<I", 9) + b"OpenRegia" + bytes(4))


LONG, FPS, W, H = 100, 30, 640, 360
OPUS = "-c:a libopus -b:a 510k -vbr off -application audio -frame_duration 20"
HERE = pathlib.Path(tempfile.mkdtemp())


def sh(command, **more):
    return subprocess.run(command, shell=True, check=True, capture_output=True, **more).stdout


def music(dull=False):
    """A tune that never repeats."""
    r, out = np.random.default_rng(5), np.zeros(LONG * 48000)
    for i in range(LONG * 4):
        t = np.arange(12000) / 48000
        out[i * 12000 :][:12000] = sum(np.sin(2 * np.pi * f * t + r.random() * 6) for f in r.uniform(100, 2500, 3)) / 8 * np.exp(-4 * t) + r.normal(0, 0.02, 12000)
    return (np.repeat(out[:, None], 2, 1) * 32767).astype("<i2").tobytes()


def picture(i, r):
    """A picture with its number written in bars, and something heavy below."""
    y = np.full((H, W), 16, np.uint8)
    for b in range(16):
        y[: H // 2, b * W // 16 : (b + 1) * W // 16] = 200 if i >> b & 1 else 30
    y[H // 2 :] = np.roll(NOISE, i * 3, 1)
    return y.tobytes() + GRAY


NOISE = np.kron(np.random.default_rng(1).integers(60, 190, (H // 16 + 1, W // 8)), np.ones((8, 8))).astype(np.uint8)[: H // 2]
GRAY = bytes([128]) * (W * H // 2)


def film(name, begin, long, size=f"{W}:{H}", late=0.0):
    """A video of the station from a moment on, in pieces of a second."""
    (HERE / name).mkdir()
    begin = round(begin * FPS) / FPS
    (HERE / name / "s.raw").write_bytes(SOUND[round(begin * 48000) * 4 :])
    p = subprocess.Popen(
        f"ffmpeg -v error -f rawvideo -pix_fmt yuv420p -s {W}x{H} -r {FPS} -i pipe:0 -f s16le -ar 48000 -ac 2 -i {HERE}/{name}/s.raw -t {long} -map 0:v -map 1:a -vf scale={size} -c:v libx264 -preset superfast -profile:v high"
        f" -bf 0 -g {FPS} -keyint_min {FPS} -sc_threshold 0 -b:v 1500k -maxrate 1500k -bufsize 1000k {OPUS} -output_ts_offset {late} -f hls -hls_time 1 -hls_list_size 0 -hls_segment_filename {HERE}/{name}/video{name}_%d.ts {HERE}/{name}/video.m3u8",
        shell=True, stdin=subprocess.PIPE)
    for i in range(round(long * FPS)):
        p.stdin.write(picture(round(begin * FPS) + i, None))
    p.stdin.close()
    assert p.wait() == 0
    return begin


class Station:
    """Its time runs from .zero. The video goes away at a moment, and another one begins later."""

    LATE = 1.5  # how long a piece takes to be ready

    def __init__(self, n, leaves, back, how, long):
        self.n, self.leaves, self.back, self.how, self.zero = n, leaves, back, how, time.time() - 11
        self.asked = {}  # what came with the last request of the sound
        self.turn = round(leaves) if how == "ahead" else 0  # the carrier had the video too
        self.second = film(f"b{n}", self.turn or back + 1.3, math.ceil(back) + long + 2 - self.turn if self.turn else long, "960:540" if n % 4 == 0 else f"{W}:{H}", relay.TURN - 5.5 if n % 4 == 1 else 0)  # somebody changed the quality too, or it has been on for a day
        self.cut = leaves if how == "carrier" else 1e9  # the carrier is replaced with the rest, and takes two seconds

    @property
    def changes(self):
        """Where the carrier passes from a sound to another there are two packets of half the length."""
        return {round(self.leaves * 50) + 20, round(self.back * 50) + 20}

    def packet(self, i):
        return relay.joined(*HALVES[2 * i : 2 * i + 2]) if i in self.changes else PACKETS[i]

    async def voice(self, request):
        if self.cut < time.time() - self.zero < self.cut + 2:
            raise web.HTTPServiceUnavailable
        self.asked = dict(request.query)
        date = self.zero - 0.7 if time.time() - self.zero > self.cut else self.zero  # another carrier has another date for the same sound
        r = web.StreamResponse(headers={"X-Zero": str(round(date * 1000))})
        await r.prepare(request)
        ogg, now = Ogg(), time.time() - self.zero
        first = max(round((now - float(request.query.get("back", 2))) * 50), 0)
        await r.write(ogg.opening())
        ogg.samples = first * 960
        with contextlib.suppress(ConnectionError):  # the call is over
            for i in range(first, len(PACKETS)):
                early = 1.8 if i > self.back * 50 and self.n % 2 else 0  # a station that is back has some seconds ready
                await asyncio.sleep(max(self.zero + i / 50 - early - time.time(), 0))
                if self.cut < time.time() - self.zero < self.cut + 2:
                    request.transport.abort()
                for p in HALVES[2 * i : 2 * i + 2] if i in self.changes else [PACKETS[i]]:
                    await r.write(ogg.page(p))
        return r

    async def video(self, request):
        now = time.time() - self.zero
        if self.turn:
            if request.match_info["file"].endswith(".ts"):
                i = int(request.match_info["file"].rsplit("_", 1)[1][:-3])
                return web.FileResponse(HERE / (f"a/videoa_{i}.ts" if i < self.turn else f"b{self.n}/videob{self.n}_{i - self.turn}.ts"))
            there = int(now - self.LATE)
            run = lambda i: "a" if i < self.turn or self.n % 8 == 3 else f"b{self.n}"  # the names may not say that the times are others
            return web.Response(text="#EXTM3U\n" + "".join(f"#EXTINF:1.0,\nvideo{run(i)}_{i}.ts\n" for i in range(there - 12, there)))
        if self.leaves < now < self.back:
            if self.how != "crash":  # the carrier holds who knocks
                await asyncio.sleep(self.back - now)
                now = self.back
            else:
                raise web.HTTPBadGateway
        name, begin = ("a", 0) if now < self.back else (f"b{self.n}", self.second)
        file = request.match_info["file"]
        if file.endswith(".ts"):
            return web.FileResponse(HERE / name / file)
        there = min(int(now - begin - self.LATE), len(list((HERE / name).glob("*.ts"))))
        if there < 1:
            raise web.HTTPNotFound
        first = max(there - 12, 0)
        return web.Response(text=f"#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:{first}\n" + "".join(f"#EXTINF:1.0,\nvideo{name}_{i}.ts\n" for i in range(first, there)))


async def drink(command, to):
    """Reads the picture like the library: at once, and writes down when."""
    p, arrived = await asyncio.create_subprocess_shell(command, stdout=asyncio.subprocess.PIPE), []
    with open(to, "wb") as f:
        while b := await p.stdout.read(1 << 16):
            arrived.append(time.monotonic())
            f.write(b)
    return arrived


def probe(file, kind):
    r = subprocess.run(f"ffprobe -v error -select_streams {kind}:0 -show_entries packet=pts_time,flags,size:stream=width,height,profile -of json {file}", shell=True, capture_output=True, text=True)
    return json.loads(r.stdout), r.stderr


async def call(http, port, s):
    file, sound = HERE / f"{s.n}.mkv", []

    async def push(packet):
        sound.append((time.monotonic(), packet))

    r = relay.Relay(http, f"http://127.0.0.1:{port}/{s.n}/voice", f"http://127.0.0.1:{port}/{s.n}/video.m3u8")
    await r.open()
    reader = asyncio.create_task(drink(r.picture_command, file))
    r.start(push, lambda: sound.append((0, b"over")))
    await asyncio.sleep(0.2)
    first = r.first - s.zero
    await asyncio.sleep(s.back + 14 - (time.time() - s.zero))
    await r.close()
    await asyncio.to_thread(look, s, file, [p for _, p in sound], first, sound[-1][0] - sound[0][0], [max(np.diff(x)) for x in ([t for t, _ in sound], await reader)])


async def ear(http, port, s):
    """Discord takes a packet every 20 ms, and encodes it again."""
    sound, got = relay.Sound(http, f"http://127.0.0.1:{port}/{s.n}/voice"), []
    await sound.open()
    began, first = time.monotonic(), round((sound.heard - s.zero) * 50)
    while time.time() < s.zero + s.back + 5:
        got.append(sound.next())
        await asyncio.sleep(max(began + len(got) / 50 - time.monotonic(), 0))
    await sound.close()
    wrong = [i for i, p in enumerate(got) if p != s.packet(first + i)]
    assert not wrong, (s.n, "the sound for Discord", len(got), first, wrong[:5], len(wrong))


async def slow(http, port, s):
    """For six seconds each packet takes 30 ms to leave: the sound stays near its moment with a few long jumps, and then it is all there."""
    where = {s.packet(i): i for i in range(len(PACKETS))}
    got = []

    async def push(packet):
        got.append((time.monotonic(), where[packet]))
        if 2 < got[-1][0] - got[0][0] < 8:
            await asyncio.sleep(0.03)

    r = relay.Relay(http, f"http://127.0.0.1:{port}/{s.n}/voice")
    await r.open()
    r.start(push, lambda: None)
    await asyncio.sleep(11)
    await r.close()
    at, n = np.array(got).T
    late, jumps = (at - at[0]) - (n - n[0]) / 50, np.diff(n)[np.diff(n) != 1]
    print(f"slow: {len(got)} packets, at most {late.max():.2f} s late, {late[-1] * 1000:.0f} ms at the end, skipped {[int(x) - 1 for x in jumps]}")
    assert late.max() < 1.15 and abs(late[-1]) < 0.05 and 1 <= len(jumps) <= 3 and min(jumps) > 45, (late.max(), late[-1], jumps)


def look(s, file, got, first, long, holes):
    n = round(first * 50)
    wrong = [i for i, x in enumerate(got) if x != s.packet(n + i)]
    assert not wrong and abs(len(got) - long * 50) < 25, (s.n, "the sound is not the one of the station", len(got), long * 50, n, wrong[:5], len(wrong))
    film_, bad = probe(file, "v")
    at = np.array([float(p["pts_time"]) for p in film_["packets"]])
    steps = np.diff(at)
    assert not bad and film_["streams"][0]["width"] == W and film_["streams"][0]["height"] == H, (s.n, bad, film_["streams"])
    assert steps.min() > 0.005 and steps.max() < 0.2, (s.n, steps.min(), steps.max())
    d = subprocess.run(f"ffmpeg -v error -i {file} -fps_mode passthrough -vf crop=iw:ih/2:0:0,scale=16:1:flags=area,format=gray -f rawvideo pipe:1", shell=True, capture_output=True)
    assert not d.stderr, (s.n, d.stderr[-300:])
    seen = np.frombuffer(d.stdout, np.uint8).reshape(-1, 16) > 110
    assert len(seen) == len(at), (s.n, len(seen), len(at))
    shown = (seen * (1 << np.arange(16))).sum(1) / FPS  # which moment of the station each picture is of
    off = at + first - shown
    moves = np.concatenate([[True], np.diff(shown) > 0])
    assert abs(off[moves]).max() < 0.03, (s.n, "sound and picture", abs(off[moves]).max())
    assert (np.diff(shown) >= 0).all(), (s.n, "the picture went back")
    assert at[-1] > len(got) / 50 - 0.5, (s.n, "the picture stopped", at[-1], len(got) / 50)
    still = [(at[i], at[j]) for i, j in spans(~moves)]
    assert len(still) == (s.how != "ahead"), (s.n, s.how, still)
    a, b = still[0] if still else (0, 0)
    print(f"call {s.n}: {s.how}, away {s.back - s.leaves:.1f} s, picture still for {b - a:.1f} s, {steps.max() * 1000:.0f} ms at most between two; nothing arrived for {holes[0] * 1000:.0f} ms of sound, {holes[1] * 1000:.0f} ms of picture")
    assert holes[0] < 0.3 and holes[1] < 0.8, (s.n, holes)  # the picture leaves a second before its moment


def spans(x):
    e = np.flatnonzero(np.diff(np.concatenate([[False], x, [False]]).astype(int)))
    return [(a, b - 1) for a, b in zip(e[::2], e[1::2])]


async def serve(calls, seed=3, long=14):
    """The stations, and the address where they answer. long: how many seconds of video they have when they are back."""
    app, r = web.Application(), random.Random(seed)
    stations = []
    for n in range(calls):
        leaves = r.uniform(17, 20)
        stations.append(Station(n, leaves, leaves + (r.uniform(2, 9)), ("update", "crash", "carrier", "ahead")[n % 4], long))
    for s in stations:
        s.zero = time.time() - 11
        app.router.add_get(f"/{s.n}/voice", s.voice)
        app.router.add_get(f"/{s.n}/" + "{file}", s.video)
    runner = web.AppRunner(app, access_log=None)
    await runner.setup()
    site = web.TCPSite(runner, "127.0.0.1", 0)
    await site.start()
    return stations, runner.addresses[0][1]


async def main():
    stations, port = await serve(int(sys.argv[1]) if len(sys.argv) > 1 else 4)
    async with aiohttp.ClientSession() as http:
        await asyncio.gather(*(call(http, port, s) for s in stations), *(ear(http, port, s) for s in stations), slow(http, port, stations[0]))
    print("ok", flush=True)
    os._exit(0)


SOUND = music()
(HERE / "all.raw").write_bytes(SOUND)
sh(f"ffmpeg -v error -f s16le -ar 48000 -ac 2 -i {HERE}/all.raw {OPUS} -page_duration 20000 -f ogg {HERE}/all.ogg")
PACKETS = [p for _, p in relay.Pages().feed((HERE / "all.ogg").read_bytes())]
sh(f"ffmpeg -v error -f s16le -ar 48000 -ac 2 -i {HERE}/all.raw {OPUS[:-2]}10 -page_duration 10000 -f ogg {HERE}/half.ogg")
HALVES = [p for _, p in relay.Pages().feed((HERE / "half.ogg").read_bytes())]
film("a", 0, 32)
if __name__ == "__main__":
    asyncio.run(main())
