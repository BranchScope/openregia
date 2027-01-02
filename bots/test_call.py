"""A call of Telegram with the library itself but without Telegram: python test_call.py [calm]

One side is our account, and its station is updated or crashes meanwhile; the other side writes down what arrives. Then the thread that
sends the sound has to wait for the processor, as on a busy server, and the connection breaks for a while. In the end somebody changes the
volume and the sound, turns the video off and closes the call."""
import asyncio
import contextlib
import os
import pathlib
import subprocess
import sys
import time
import types

import aiohttp
import discord
import numpy as np
from ntgcalls import AudioDescription, Codec, ConnectionState, MediaDescription, MediaSource, NTgCalls, StreamDevice, StreamMode, VideoDescription
from pytgcalls import PyTgCalls
from pytgcalls.methods.stream.send_frame import SendFrame
from pytgcalls.methods.utilities.stream_params import StreamParams

import relay
from telegram_calls import Library, TelegramAccount
from test_relay import FPS, HERE, PACKETS, SOUND, serve, spans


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
        there = asyncio.Event()
        self.a.on_connection_change(lambda _, info: info.state == ConnectionState.CONNECTED and loop.call_soon_threadsafe(there.set))
        await asyncio.gather(*(x.connect_p2p(1, [], versions, True) for x in (self.a, self.b)))
        await asyncio.wait_for(there.wait(), 20)

    _is_running, _app = True, types.SimpleNamespace(is_connected=True)
    _binding = property(lambda self: self.a)
    send_frame = SendFrame.send_frame

    async def resolve_chat_id(self, chat):
        return 1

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


def listen(packets):
    """Where each packet is in the broadcast, in seconds, and which ones do not sound like it: those the other side had to make up."""
    size, decoder = 960, discord.opus.Decoder()
    got = np.frombuffer(b"".join(decoder.decode(p, fec=False) for p in packets), np.int16)[::2].astype(float)
    song = np.frombuffer(SOUND, np.int16)[::2].astype(float)
    n = 1 << 22
    at = int(np.argmax(np.fft.irfft(np.fft.rfft(song, n) * np.conj(np.fft.rfft(got[48000:72000], n)), n)[: len(song)])) - 48000  # where the second after the first is
    assert at >= 0 and at + len(got) <= len(song), at
    a, b = got[: len(got) // size * size].reshape(-1, size), song[at : at + len(got) // size * size].reshape(-1, size)
    alike = (a * b).sum(1) / np.sqrt((a * a).sum(1) * (b * b).sum(1) + 1)
    return at / 48000 + np.arange(len(packets)) / 50, np.flatnonzero(alike[5:] < 0.9) + 5


def look(s, pictures, sounds):
    places, odd = listen([x for _, x in sounds])
    heard = np.column_stack([[t for t, _ in sounds], places])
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
    print(f"{s.how}, away {s.back - s.leaves:.1f} s, still for {still}; packets of sound {len(heard)}, altered {len(odd)}; nothing arrived for {np.diff(heard[:, 0]).max() * 1000:.0f} ms of sound, {np.diff(at).max() * 1000:.0f} ms of picture")
    beside = [round(float(np.median(off[part])) * 1000) for part in np.array_split(k, 8)]
    print("sound ahead of the picture, in ms:", beside)
    assert len(odd) <= len(heard) / 50 and max(map(abs, beside)) < 60
    heavy = np.mean([len(x) for _, x in sounds])
    own = {s.packet(i) for i in range(len(PACKETS))}
    assert abs(heavy - 1275) < 5 and np.mean([x in own for _, x in sounds]) > 0.95, heavy  # as the station made it: nobody compressed it again


@contextlib.contextmanager
def busy():
    """The thread of the library that sends the sound stays behind four programs that never rest, on a processor of its own."""
    threads = [int(t) for t in os.listdir("/proc/self/task") if "AudioEncoder" in pathlib.Path(f"/proc/self/task/{t}/comm").read_text()]
    assert threads, "the library has another name for it"
    core = max(os.sched_getaffinity(0))
    for t in threads:
        os.sched_setaffinity(t, {core})
        os.setpriority(os.PRIO_PROCESS, t, 10)
    hogs = [subprocess.Popen(["taskset", "-c", str(core), sys.executable, "-c", "while True: pass"]) for _ in range(4)]
    try:
        yield
    finally:
        for h in hogs:
            h.kill()
            h.wait()


async def wait(what, long=40):
    for _ in range(long * 10):
        if what():
            return
        await asyncio.sleep(0.1)
    raise AssertionError("waited in vain")


async def main():
    (s,), port = await serve(1, long=40)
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

        for x in (tg.sounds, tg.pictures):
            x.clear()
        await asyncio.sleep(1)
        with busy():
            began = time.monotonic()
            await asyncio.sleep(10)
            end = time.monotonic()
        sounds = tg.sounds[:]
        places, odd = await asyncio.to_thread(listen, [x for _, x in sounds])
        at = np.array([t for t, _ in sounds])
        during, late = (at > began) & (at < end), at - places
        late = (late - np.median(late[at < began])) * 1000
        print(f"busy for ten seconds: packets of sound {during.sum()}, altered {len(odd)}, at most {late.max():.0f} ms late, {np.median(late[during][-25:]):.0f} at the end")
        assert len(odd) <= 5, "the sound is lost when the processor is busy"
        assert 480 < during.sum() < 510 and np.median(late[during][-25:]) < 200, "the sound is left behind when the processor is busy"

        assert hasattr(PyTgCalls, "_rejoin_call"), "the library has another name for it"
        await tg.a.pause(1)  # what it does when it has to join again: the picture stops, the sound does not
        await asyncio.sleep(3)
        await tg.a.resume(1)
        PyTgCalls._rejoin_call = lambda self, chat: asyncio.sleep(0)
        library = object.__new__(Library)
        library.back = account._back
        await library._rejoin_call(-100123)
        await wait(lambda: tg.plays == 2)
        await asyncio.sleep(2)
        tg.pictures.clear(), tg.sounds.clear()
        await asyncio.sleep(6)
        pictures, sounds = tg.pictures[:], tg.sounds[:]
        k = next(i for i, (_, x) in enumerate(pictures) if relay.Shot(0, relay.units(x)).whole)
        print("after the connection came back:")
        await asyncio.to_thread(look, s, pictures[k:], sounds)

        account.update({"calls": [call | {"volume": 50}]})
        await wait(lambda: tg.volumes[-1] == 50)
        account.update({"calls": [call | {"volume": 50, "video": False}]})
        await wait(lambda: tg.plays == 3)
        await asyncio.sleep(3)
        tg.pictures.clear(), tg.sounds.clear()
        await asyncio.sleep(2)
        assert len(tg.sounds) > 60 and not tg.pictures and account.calls["1"] is c and c.status == "on_air" and not tg.left, (len(tg.sounds), len(tg.pictures), c.status)
        call |= {"volume": 50, "video": False}
        for sound, joined, size in ((256, False, 640), (128, True, 320), (510, False, 1275)):
            tg.sounds.clear()
            account.update({"calls": [call | {"sound": sound, "joined": joined}]})
            await asyncio.sleep(3)
            sizes, hole = [len(x) for _, x in tg.sounds], max(np.diff([t for t, _ in tg.sounds]))
            print(f"at {sound} kbit/s: packets of {np.mean(sizes[-50:]):.0f} bytes, at most {hole * 1000:.0f} ms between two")
            assert abs(np.mean(sizes[-50:]) - size) < 5 and len(sizes) > 140 and hole < 0.2 and tg.plays == 3 and c.status == "on_air", (sound, len(sizes), hole, tg.plays, c.status)
        # Two changes, the second one while the first is being prepared: the last one counts
        account.update({"calls": [call | {"url": call["url"] + "?change=1"}]})
        await wait(lambda: s.asked.get("change") == "1")
        assert tg.plays == 3
        account.update({"calls": [call | {"url": call["url"] + "?change=2"}]})
        await wait(lambda: s.asked.get("change") == "2")
        await wait(lambda: tg.plays == 5)
        assert account.calls["1"] is c and c.status == "on_air" and not tg.left
        print("the volume, the sound and the video change without leaving")
        # Somebody closes the call while another sound is being prepared: joining again would open it
        account.update({"calls": [call | {"url": call["url"] + "?change=3"}]})
        await wait(lambda: s.asked.get("change") == "3")
        assert tg.plays == 5
        c.gone = True
        c.ended.set()
        await wait(lambda: api.asked == [("closed", "-100123")])
        assert tg.plays == 5, "it opened again the call that somebody closed"
        print("ok", flush=True)
    os._exit(0)


asyncio.run(main())
