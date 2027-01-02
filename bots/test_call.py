"""A call of Telegram with the library itself but without Telegram: python test_call.py [calm]

One side is our account, and its station is updated or crashes meanwhile; the other side writes down what arrives. Then somebody
changes the volume, turns the video off and closes the call."""
import asyncio
import os
import subprocess
import sys
import time

import aiohttp
import numpy as np
from ntgcalls import AudioDescription, Codec, MediaDescription, MediaSource, NTgCalls, StreamDevice, StreamMode, VideoDescription
from pytgcalls.methods.utilities.stream_params import StreamParams

import relay
from telegram_calls import TelegramAccount
from test_relay import FPS, HERE, serve, spans


class Tg:
    """What the account knows of the library, with the other side of the call in place of Telegram."""

    def __init__(self):
        self.a, self.b, self.pictures, self.sounds, self.plays, self.volumes, self.left, self.ended = NTgCalls(), NTgCalls(), [], [], 0, [], False, []

    async def play(self, chat, stream, _):
        self.plays += 1
        media = await StreamParams.get_stream_params(stream)
        if self.plays > 1:
            await self.a.set_stream_sources(1, StreamMode.CAPTURE, media)
            return
        loop, key, versions = asyncio.get_running_loop(), os.urandom(256), NTgCalls.get_protocol().library_versions
        for x, y in ((self.a, self.b), (self.b, self.a)):
            x.on_signaling_data(lambda _, d, y=y: asyncio.run_coroutine_threadsafe(self._tell(y, d), loop))
            await x.create_p2p_call(1)
        self.b.on_frames(self._arrived)
        self.a.on_stream_end(lambda *x: self.ended.append(x))
        await self.a.set_stream_sources(1, StreamMode.CAPTURE, media)
        await self.b.set_stream_sources(1, StreamMode.PLAYBACK, MediaDescription(
            microphone=AudioDescription(MediaSource.EXTERNAL, 48000, 2, "", False), camera=VideoDescription(MediaSource.EXTERNAL, 0, 0, 60, "", False)))
        await self.a.skip_exchange(1, key, True)
        await self.b.skip_exchange(1, key, False)
        await asyncio.gather(*(x.connect_p2p(1, [], versions, True) for x in (self.a, self.b)))

    async def change_volume_call(self, chat, volume):
        self.volumes.append(volume)

    async def leave_call(self, chat):
        self.left = True

    @staticmethod
    async def _tell(side, what):
        await side.send_signaling_data(1, what)

    def _arrived(self, chat, mode, device, frames):
        now = time.monotonic()
        for f in frames:
            if device == StreamDevice.CAMERA:
                assert f.frame_data.codec == Codec.H264
            (self.pictures if device == StreamDevice.CAMERA else self.sounds).append((now, bytes(f.data)))


class Api:
    def __init__(self, http): self.http, self.asked = http, []
    async def command(self, account, name, place="", title=""): self.asked.append((name, place)); return ""


def look(s, pictures, sounds):
    places = {s.packet(i): i for i in range(3000)}
    heard = [(t, places.get(x)) for t, x in sounds]
    odd = [len(x) for _, x in sounds if x not in places]
    heard = np.array([(t, i / 50) for t, i in heard if i is not None])
    lost = int(round((np.diff(heard[:, 1]) * 50 - 1).sum()))
    film, got = relay.Matroska(), [relay.Shot(i / 30, relay.units(x)) for i, (_, x) in enumerate(pictures)]
    (HERE / "got.mkv").write_bytes(film.opening(got[0], 1 / 30) + b"".join(map(film.write, got)))
    d = subprocess.run(f"ffmpeg -v error -i {HERE}/got.mkv -fps_mode passthrough -vf crop=iw:ih/2:0:0,scale=16:1:flags=area,format=gray -f rawvideo pipe:1", shell=True, capture_output=True)
    seen = np.frombuffer(d.stdout, np.uint8).reshape(-1, 16) > 110
    shown, at = (seen * (1 << np.arange(16))).sum(1) / FPS, np.array([t for t, _ in pictures])
    assert len(shown) == len(at) and not d.stderr, (len(shown), len(at), d.stderr[-300:])
    moves = np.concatenate([[True], np.diff(shown) > 0])
    off = np.interp(at, heard[:, 0], heard[:, 1]) - shown  # when each picture arrived, which moment of the sound was arriving?
    k = np.flatnonzero(moves)
    still = [round(float(at[b] - at[a]), 1) for a, b in spans(~moves) if b - a > 3]
    print(f"{s.how}, away {s.back - s.leaves:.1f} s, still for {still}; packets of sound {len(heard)}, missing {lost}, altered {len(odd)} {set(odd)}; nothing arrived for {np.diff(heard[:, 0]).max() * 1000:.0f} ms of sound, {np.diff(at).max() * 1000:.0f} ms of picture")
    beside = [round(float(np.median(off[part])) * 1000) for part in np.array_split(k, 8)]
    print("sound ahead of the picture, in ms:", beside)
    assert (np.diff(heard[:, 1]) > 0).all() and lost <= len(heard) / 50 and max(map(abs, beside)) < 60


async def wait(what, long=40):
    for _ in range(long * 10):
        if what():
            return
        await asyncio.sleep(0.1)
    raise AssertionError("waited in vain")


async def main():
    (s,), port = await serve(1)
    if "calm" in sys.argv:
        s.leaves = 1e9
    TelegramAccount._run = lambda self: asyncio.sleep(3600)
    async with aiohttp.ClientSession() as http:
        tg, api = Tg(), Api(http)
        account = TelegramAccount(api, {"id": 7, "calls": []})
        account.tg, account.status = tg, "ready"
        call = {"id": 1, "place": "-100123", "video": True, "volume": 100, "url": f"http://127.0.0.1:{port}/0/voice", "video_url": f"http://127.0.0.1:{port}/0/video.m3u8"}
        account.update({"calls": [call]})
        c = account.calls["1"]
        await wait(lambda: c.status == "on_air")
        await asyncio.sleep(s.back + 14 - (time.time() - s.zero))
        assert account.calls["1"] is c and c.status == "on_air" and not tg.ended and tg.plays == 1, (c.status, c.error, tg.ended, tg.plays)
        await asyncio.to_thread(look, s, tg.pictures[:], tg.sounds[:])

        account.update({"calls": [call | {"volume": 50}]})
        await wait(lambda: tg.volumes == [100, 50])
        account.update({"calls": [call | {"volume": 50, "video": False}]})
        await wait(lambda: tg.plays == 2)
        await asyncio.sleep(3)
        tg.pictures.clear(), tg.sounds.clear()
        await asyncio.sleep(2)
        assert len(tg.sounds) > 60 and not tg.pictures and account.calls["1"] is c and c.status == "on_air" and not tg.left, (len(tg.sounds), len(tg.pictures), c.status)
        print("the volume and the video change without leaving")
        c.gone = True
        c.ended.set()
        await wait(lambda: api.asked == [("closed", "-100123")])
        print("ok", flush=True)
    os._exit(0)


asyncio.run(main())
