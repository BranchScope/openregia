"""Plays OpenRegia stations in the calls of Telegram and Discord, and reads the announcements aloud.

This program keeps nothing: every two seconds it tells OpenRegia how things are going and receives
what to do (accounts, calls, announcements, texts in the language of the station). OpenRegia keeps the settings.
"""
import asyncio
import logging
import os
import sys
import time

import aiohttp

from common import Api
from discord_calls import DiscordAccount
from telegram_calls import TelegramAccount
from voice import Voices

KINDS = {"telegram": TelegramAccount, "discord": DiscordAccount}
log = logging.getLogger("bots")


async def main() -> None:
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(name)s %(levelname)s %(message)s", stream=sys.stdout)
    for noisy in ("pyrogram", "discord", "pytgcalls", "ntgcalls"):
        logging.getLogger(noisy).setLevel(logging.ERROR)
    accounts: dict[str, object] = {}
    async with aiohttp.ClientSession(timeout=aiohttp.ClientTimeout(total=20, connect=5)) as http:
        api = Api(http, os.environ.get("OPENREGIA_URL", "http://carrier:8080"), os.environ.get("BOTS_DIR", "/bots") + "/token")
        voices, reachable = Voices(api), None
        while True:
            asked = time.monotonic()
            try:
                work = await api.post("/api/bots/sync", {"accounts": {k: a.state() for k, a in accounts.items()}, "wait": 2})
            except Exception as e:  # OpenRegia is restarting: calls go on as they are
                if reachable is not False:
                    log.warning("OpenRegia does not answer: %s", str(e) or type(e).__name__)
                reachable = False
                await asyncio.sleep(3)
                continue
            if not reachable:
                log.info("connected to OpenRegia")
            reachable = True
            voices.take(work.get("speech", []), work.get("natural", ""))
            wanted = {str(a["id"]): a for a in work["accounts"]}
            for key in list(accounts):
                if key not in wanted or accounts[key].outdated(wanted[key]):
                    await accounts.pop(key).close()
            for key, settings in wanted.items():
                if key not in accounts:
                    accounts[key] = KINDS[settings["kind"]](api, settings)
                accounts[key].update(settings)
            # OpenRegia has already waited, up to two seconds, and answers sooner only when there is something to read
            await asyncio.sleep(0.1 if work.get("speech") or time.monotonic() - asked > 1 else 2)


if __name__ == "__main__":
    asyncio.run(main())
