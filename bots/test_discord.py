"""The rules of the Discord calls, with a make-believe server: python test_discord.py"""
import asyncio
import types

import discord

import common
import discord_calls
from discord_calls import DiscordAccount


class Voice:
    def __init__(self, channel): self.channel, self.up, self.after = channel, True, None
    def is_connected(self): return self.up
    def play(self, source, after): self.source, self.after = source, after
    def stop(self): self.end()
    def end(self): (f := self.after) and (setattr(self, "after", None), f(None))
    async def disconnect(self, force=False): self.up, self.channel.guild.voice_client = False, None; self.end()


class Channel:
    bitrate = 96000
    def __init__(self, id, guild): self.id, self.guild = id, guild
    def permissions_for(self, _): return types.SimpleNamespace(connect=True, speak=True)
    async def connect(self, **_): self.guild.joined.append(self.id); self.guild.voice_client = v = Voice(self); return v


class Guild:
    me = voice_client = None
    def __init__(self, *ids): self.joined, self.channels = [], {i: Channel(i, self) for i in ids}
    def get_channel(self, i): return self.channels.get(i)


class Sound:
    opened = []
    def __init__(self, http, url): self.url = url
    async def open(self): self.opened.append(self.url)
    async def close(self): self.opened.remove(self.url)
    def next(self): return None


class Api:
    http = None
    def __init__(self): self.closed = []
    async def command(self, account, name, place="", title=""): self.closed.append((name, place)); return ""


def call(id, place): return {"id": id, "place": str(place), "video": False, "volume": 100, "url": "u", "video_url": ""}


async def main():
    discord_calls.Sound = Sound
    DiscordAccount._run = lambda self: asyncio.sleep(3600)
    guild, api = Guild(1, 2), Api()
    account = DiscordAccount(api, {"id": 7, "token": "x", "calls": []})
    account.client, account.status = types.SimpleNamespace(get_channel=guild.get_channel), "ready"

    account.update({"calls": [call(1, 1)]})
    await asyncio.sleep(0.1)
    first = account.calls["1"]
    assert first.status == "on_air" and guild.joined == [1], (first.status, guild.joined)

    account.update({"calls": [call(1, 1), call(2, 2)]})  # another channel of the same server
    await asyncio.sleep(0.1)
    assert api.closed == [("closed", "1")] and first.gone, api.closed
    assert account.calls["2"].status == "on_air" and guild.joined == [1, 2], guild.joined
    account.update({"calls": [call(2, 2)]})  # OpenRegia turned the first one off
    await asyncio.sleep(0.1)
    assert guild.voice_client and guild.voice_client.channel.id == 2, "stopping the old call must not touch the new one"

    source, loud = guild.voice_client.source, []
    assert len(source.read()) > 2 and Sound.opened == ["u"], Sound.opened
    source.volume = loud.append
    account.update({"calls": [call(2, 2) | {"volume": 50}]})
    await asyncio.sleep(0.1)
    account.update({"calls": [call(2, 2) | {"volume": 50, "url": "other"}]})
    await asyncio.sleep(0.1)
    assert loud == [50, 50] and source.sound.url == "other" and Sound.opened == ["other"] and guild.joined == [1, 2], (loud, Sound.opened, guild.joined)

    account.shaky = common.time.monotonic()  # the network fell: not somebody's choice
    await account._sent_away("2")
    assert len(api.closed) == 1
    account.shaky = -100.0
    voice, guild.voice_client = guild.voice_client, None
    voice.up = False
    voice.end()  # the sound ends first, the news comes right after
    await asyncio.sleep(0.2)
    await account._sent_away("2")
    assert api.closed[-1] == ("closed", "2"), api.closed
    await asyncio.sleep(5)
    assert guild.joined == [1, 2], "it must not come back uninvited"
    account.update({"calls": []})
    await account.close()
    assert not Sound.opened, Sound.opened
    print("ok")


asyncio.run(main())
