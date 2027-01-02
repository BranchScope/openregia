"""Reads short texts aloud for the stations: with the simple voices of the Piper project, or with the natural ones (reader.py)."""
import asyncio
import io
import json
import logging
import os
import pathlib
import signal
import struct
import sys
import time
import wave

import aiohttp

log = logging.getLogger("bots")


class Reader:
    """The process of the natural voices. It is there only while somebody needs it."""

    IDLE = 120  # seconds

    def __init__(self):
        self.p, self.used, self.turn = None, 0.0, asyncio.Lock()

    async def ask(self, job: dict) -> bytes:
        async with self.turn:
            if self.p is None or self.p.returncode is not None:
                here = pathlib.Path(__file__).with_name("reader.py")
                self.p = await asyncio.create_subprocess_exec(sys.executable, str(here), stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE)
            self.used = time.monotonic()
            try:
                self.p.stdin.write(json.dumps(job).encode() + b"\n")
                async with asyncio.timeout(180):
                    await self.p.stdin.drain()
                    good, size = struct.unpack("<BI", await self.p.stdout.readexactly(5))
                    answer = await self.p.stdout.readexactly(size)
            except (OSError, asyncio.IncompleteReadError):  # the system stops who takes too much memory
                await self._stop()
                raise Wrong("memory") from None
            except BaseException:
                await self._stop()  # its answer would be taken for the next one
                raise
            self.used = time.monotonic()
        if not good:
            raise Wrong(answer.decode())
        return answer

    def hurry(self) -> None:
        """Somebody else is waiting: a voice that reads with care keeps the takes it has."""
        if self.turn.locked() and self.p and self.p.returncode is None:
            self.p.send_signal(signal.SIGURG)  # nothing happens to who does not expect it

    async def rest(self, soon: str) -> None:
        """soon: where its files are, when somebody is about to need it."""
        if soon:
            if self.p is None or self.p.returncode is not None:
                await self.ask({"voice": soon})
            self.used = time.monotonic()
        elif self.p and not self.turn.locked() and time.monotonic() - self.used > self.IDLE:
            await self._stop()

    async def _stop(self) -> None:
        p, self.p = self.p, None
        if p and p.returncode is None:
            p.kill()
        if p:
            await p.wait()


class Wrong(Exception):
    pass


class Voices:
    KEEP = 2  # a voice takes about 100 MB of memory

    def __init__(self, api):
        self.api, self.seen, self.loaded = api, set(), {}
        self.tasks = set()  # kept, or Python may throw them away halfway
        self.soon = set()  # who is waiting for its turn, and has little time
        self.dir = pathlib.Path(os.environ.get("TMPDIR", "/tmp")) / "voices"
        self.turn = asyncio.Lock()
        self.reader = Reader()

    def take(self, jobs: list[dict], soon: str = "") -> None:
        self._start(self._rest(soon))
        for job in jobs:
            if job["id"] not in self.seen:
                self.seen.add(job["id"])
                if job.get("soon"):
                    self.soon.add(job["id"])
                    self.reader.hurry()
                self._start(self._read(job))
        self.seen &= {j["id"] for j in jobs}  # what OpenRegia no longer asks for is done

    def _start(self, what) -> None:
        self.tasks.add(task := asyncio.create_task(what))
        task.add_done_callback(self.tasks.discard)

    async def _rest(self, soon: str) -> None:
        try:
            await self.reader.rest(soon)
        except Exception as e:
            log.warning("voice: %s", e)

    async def _read(self, job: dict) -> None:
        sound, wrong = b"", ""
        try:
            async with self.turn:  # one at a time: the processor is there for the radio first
                self.soon.discard(job["id"])
                if job.get("name"):
                    sound = await self.reader.ask({**job, "hurry": bool(self.soon)})
                else:
                    voice = await self._voice(job["key"], job["voice"])
                    sound = await asyncio.to_thread(self._speak, voice, job["text"], job["speed"])
        except Exception as e:
            log.warning("voice: %s", e)
            wrong = str(e) if isinstance(e, Wrong) else f"{type(e).__name__}: {e}"[:200]
        try:
            await self.api.send(f"/api/bots/speech/{job['id']}", sound, wrong)
        except Exception as e:
            log.warning("voice: %s", e)

    async def _voice(self, key: str, url: str):
        if key in self.loaded:
            self.loaded[key] = self.loaded.pop(key)
            return self.loaded[key]
        self.dir.mkdir(parents=True, exist_ok=True)
        for ext in (".onnx.json", ".onnx"):
            to = self.dir / (key + ext)
            if not to.exists():
                async with self.api.http.get(url + ext, timeout=aiohttp.ClientTimeout(total=120)) as r:
                    r.raise_for_status()
                    part = to.with_suffix(".part")
                    with open(part, "wb") as f:
                        async for piece in r.content.iter_chunked(1 << 20):
                            f.write(piece)
                    part.rename(to)
        self.loaded[key] = await asyncio.to_thread(self._load, str(self.dir / (key + ".onnx")))
        while len(self.loaded) > self.KEEP:
            old = next(iter(self.loaded))
            del self.loaded[old]
            for ext in (".onnx.json", ".onnx"):
                (self.dir / (old + ext)).unlink(missing_ok=True)
        return self.loaded[key]

    @staticmethod
    def _load(path: str):
        # Only when somebody needs it: it is heavy. Nobody has to know how it is used.
        os.environ["ORT_DISABLE_TELEMETRY"] = "1"
        import onnxruntime
        from piper_tts import PiperVoice

        onnxruntime.disable_telemetry_events()
        return PiperVoice.load(path)

    @staticmethod
    def _speak(voice, text: str, speed: float) -> bytes:
        from piper_tts import SynthesisConfig

        out = io.BytesIO()
        with wave.open(out, "wb") as w:
            voice.synthesize_wav(text, w, syn_config=SynthesisConfig(length_scale=1 / speed))
        return out.getvalue()
