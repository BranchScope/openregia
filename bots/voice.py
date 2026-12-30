"""Reads short texts aloud with the voices of the Piper project, for the announcements of the stations."""
import asyncio
import io
import logging
import os
import pathlib
import wave

import aiohttp

log = logging.getLogger("bots")


class Voices:
    KEEP = 2  # a voice takes about 100 MB of memory

    def __init__(self, api):
        self.api, self.seen, self.loaded = api, set(), {}
        self.tasks = set()  # kept, or Python may throw them away halfway
        self.dir = pathlib.Path(os.environ.get("TMPDIR", "/tmp")) / "voices"
        self.turn = asyncio.Lock()

    def take(self, jobs: list[dict]) -> None:
        for job in jobs:
            if job["id"] not in self.seen:
                self.seen.add(job["id"])
                self.tasks.add(task := asyncio.create_task(self._read(job)))
                task.add_done_callback(self.tasks.discard)
        self.seen &= {j["id"] for j in jobs}  # what OpenRegia no longer asks for is done

    async def _read(self, job: dict) -> None:
        sound, wrong = b"", ""
        try:
            async with self.turn:  # one at a time: the processor is there for the radio first
                voice = await self._voice(job["key"], job["voice"])
                sound = await asyncio.to_thread(self._speak, voice, job["text"], job["speed"])
        except Exception as e:
            log.warning("voice: %s", e)
            wrong = f"{type(e).__name__}: {e}"[:200]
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
