import asyncio
import logging
import time

import aiohttp

log = logging.getLogger("bots")


class Api:
    def __init__(self, http: aiohttp.ClientSession, base: str, token_file: str):
        self.http, self.base, self.token_file = http, base, token_file

    def _headers(self) -> dict:
        with open(self.token_file) as f:  # OpenRegia may write a new one at any time
            return {"X-Bots-Token": f.read().strip(), "X-OpenRegia": "1"}

    async def post(self, path: str, body: dict) -> dict:
        async with self.http.post(self.base + path, json=body, headers=self._headers()) as r:
            if r.status != 200:
                raise RuntimeError(f"answer {r.status}")
            return await r.json()

    async def send(self, path: str, data: bytes, wrong: str = "") -> None:
        async with self.http.post(self.base + path, params={"error": wrong} if wrong else {}, data=data, headers=self._headers()) as r:
            r.raise_for_status()

    async def command(self, account: int, name: str, place="", title: str = "") -> str:
        """Hands a command written in a chat to OpenRegia, which decides and answers with the text to show."""
        r = await self.post("/api/bots/command", {"account": account, "command": name, "place": str(place), "title": title})
        return r.get("text", "")


class Problem(Exception):
    """Something the administrator can fix. OpenRegia knows how to explain it from its id."""

    def __init__(self, id: str, detail: str = ""):
        super().__init__(id)
        self.id, self.detail = id, detail


class Account:
    """What Telegram and Discord have in common: a connection, and calls to keep going."""

    KEYS = ("token",)  # changing one of these means starting over

    def __init__(self, api: Api, settings: dict):
        self.api, self.settings = api, settings
        self.id = settings["id"]
        self.status, self.error, self.detail = "connecting", "", ""
        self.name = self.user = self.invite = ""
        self.places: list[dict] = []
        self.watching: dict[str, int] = {}  # people in the lives of these chats, -1 without a live
        self.calls: dict[str, Call] = {}
        self.task = asyncio.create_task(self._run())

    def outdated(self, new: dict) -> bool:
        return any(new.get(k) != self.settings.get(k) for k in self.KEYS)

    def update(self, settings: dict) -> None:
        self.settings = settings
        wanted = {str(c["id"]): c for c in settings["calls"]}
        for key in list(self.calls):
            if key not in wanted or self.calls[key].outdated(wanted[key]):
                self.calls.pop(key).stop()
        for key, c in wanted.items():
            if key in self.calls:
                self.calls[key].update(c)
            else:
                self.calls[key] = Call(self, c)

    def state(self) -> dict:
        return {
            "status": self.status, "error": self.error, "detail": self.detail,
            "name": self.name, "user": self.user, "invite": self.invite, "places": self.places,
            "calls": {k: {"status": c.status, "error": c.error, "detail": c.detail, "since": c.since, "people": self.people(c) if c.status == "on_air" else None} for k, c in self.calls.items()},
            "watching": self.watching,
        }

    def people(self, call: "Call") -> int | None:
        """How many people are in the call, without us. None when it is not known."""
        return None

    async def _run(self) -> None:
        wait = 5
        while True:
            started = time.monotonic()
            try:
                await self.connect()
            except asyncio.CancelledError:
                raise
            except Problem as e:
                self.status, self.error, self.detail = "error", e.id, e.detail
            except Exception as e:
                log.warning("account %s: %s", self.id, type(e).__name__)
                self.status, self.error, self.detail = "error", "the_service_answered_error", f"{type(e).__name__}: {e}"[:200]
            wait = 5 if time.monotonic() - started > 120 else min(wait * 2, 300)
            await asyncio.sleep(wait)

    async def close(self) -> None:
        for c in self.calls.values():
            c.stop()
        await asyncio.gather(*(c.task for c in self.calls.values()), return_exceptions=True)
        self.task.cancel()
        await asyncio.gather(self.task, return_exceptions=True)
        try:
            await asyncio.wait_for(self.disconnect(), 10)
        except Exception:
            pass

    async def connect(self) -> None:
        """Connects, sets status to ready, and returns only when the connection is lost."""
        raise NotImplementedError

    async def disconnect(self) -> None:
        raise NotImplementedError

    async def play(self, call: "Call") -> None:
        """Joins the call and returns when the sound stops. Sets call.live() once people can hear."""
        raise NotImplementedError

    async def leave(self, call: "Call") -> None:
        raise NotImplementedError


class Call:
    STREAM = ("url", "video", "video_url")  # what it takes another sound or picture for, without leaving
    SOUND = ("sound", "joined")  # the quality of the sound

    def __init__(self, account: Account, settings: dict):
        self.account, self.settings = account, settings
        self.status, self.error, self.detail, self.since = "connecting", "", "", 0
        self.behind = False  # the sound and the picture are to be sent from the beginning, with the same settings
        self.gone = False  # somebody closed it or sent us away: it is not up to us to insist
        self.ended, self.changed = asyncio.Event(), asyncio.Event()
        self.task = asyncio.create_task(self._run())

    def stream(self, s: dict) -> tuple:
        """What the call plays, whatever the volume and the quality."""
        return tuple(s.get(k) for k in self.STREAM)

    def sound(self, s: dict) -> tuple:
        return tuple(s.get(k) for k in self.SOUND)

    def outdated(self, new: dict) -> bool:
        """Changing the place means leaving. So does anything else before we are in there: it tries again at once."""
        return new["place"] != self.settings["place"] or self.status != "on_air" and self._differs(new)

    def _differs(self, new: dict) -> bool:
        return any(new.get(k) != self.settings.get(k) for k in (*self.STREAM, *self.SOUND, "volume"))

    def update(self, new: dict) -> None:
        changed, self.settings = self._differs(new), new
        if changed:
            self.changed.set()

    def again(self) -> None:
        self.behind = True
        self.changed.set()

    async def changes(self) -> bool:
        """Waits for new settings. False: the call ended."""
        waiting = [asyncio.create_task(e.wait()) for e in (self.ended, self.changed)]
        try:
            await asyncio.wait(waiting, return_when=asyncio.FIRST_COMPLETED)
        finally:
            for t in waiting:
                t.cancel()
        self.changed.clear()
        return not self.ended.is_set()

    def live(self) -> None:
        self.status, self.error, self.detail, self.since = "on_air", "", "", int(time.time())

    def stop(self) -> None:
        self.task.cancel()

    async def _run(self) -> None:
        wait = 3
        try:
            while True:
                while self.account.status != "ready":
                    self.status = "connecting"
                    await asyncio.sleep(1)
                started = time.monotonic()
                self.ended.clear()
                self.changed.clear()
                try:
                    await self.account.play(self)
                    self.status = "connecting"
                except Problem as e:
                    self.status, self.error, self.detail = "error", e.id, e.detail
                except Exception as e:
                    log.warning("call %s: %s", self.settings["id"], type(e).__name__)
                    self.status, self.error, self.detail = "error", "the_service_answered_error", f"{type(e).__name__}: {e}"[:200]
                wait = 3 if time.monotonic() - started > 60 else min(wait * 2, 120)
                await asyncio.sleep(wait)
        finally:
            try:
                await asyncio.wait_for(self.account.leave(self), 8)
            except Exception:
                pass
