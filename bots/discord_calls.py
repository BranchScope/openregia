"""Discord: a bot joins the voice channels. Discord lets bots send sound only, no video."""
import asyncio
import contextlib
import time

import discord
from discord import app_commands

from common import Account, Problem
from relay import SILENCE, Sound

PERMISSIONS = discord.Permissions(view_channel=True, send_messages=True, connect=True, speak=True, request_to_speak=True)


if not discord.opus.is_loaded():
    discord.opus.load_opus("libopus.so.0")


class Radio(discord.AudioSource):
    """The sound of the station, which never ends, at the quality of the channel. Discord asks for a packet at a time, from a thread of its own."""

    def __init__(self, sound: Sound, quality: int):
        self.sound = sound
        self.ears = discord.opus.Decoder()
        self.voice = discord.opus.Encoder(bitrate=max(64, min(384, quality // 1000)), fec=False, signal_type="music")

    def volume(self, percent: int) -> None:
        self.ears.set_volume(max(1, min(200, percent)) / 100)

    def is_opus(self) -> bool:
        return True

    def read(self) -> bytes:
        sound = self.ears.decode(self.sound.next() or SILENCE)
        return self.voice.encode(sound, len(sound) // 4)


class DiscordAccount(Account):
    def __init__(self, api, settings):
        self.client = None
        self.shown = ""
        self.shaky = 0.0  # last time the connection to Discord was in trouble
        super().__init__(api, settings)

    async def connect(self):
        await self.disconnect()
        if not self.settings["token"]:
            raise Problem("the_setup_is_not_finished")
        client = self.client = discord.Client(intents=discord.Intents(guilds=True, voice_states=True))
        tree = app_commands.CommandTree(client)
        self._commands(tree)

        @client.event
        async def on_ready():
            self.name = str(client.user)
            self.invite = discord.utils.oauth_url(client.application_id, permissions=PERMISSIONS, scopes=("bot", "applications.commands"))
            with contextlib.suppress(discord.HTTPException):
                await tree.sync()
            self.status, self.error, self.detail = "ready", "", ""

        @client.event
        async def on_disconnect():
            self.status, self.shaky = "connecting", time.monotonic()

        @client.event
        async def on_resumed():
            self.status, self.shaky = "ready", time.monotonic()

        @client.event
        async def on_voice_state_update(member, before, after):
            if member.id == client.user.id and before.channel and not after.channel:
                await self._sent_away(str(before.channel.id))

        shower = asyncio.create_task(self._show_track(client))
        try:
            await client.start(self.settings["token"])
        except discord.LoginFailure:
            raise Problem("the_bot_token_is_wrong") from None
        finally:
            shower.cancel()

    async def disconnect(self):
        self.status = "connecting"
        if self.client and not self.client.is_closed():
            await self.client.close()
        self.client = None

    async def _sent_away(self, place):
        """The bot is out of a channel and did not leave by itself: unless the network is to blame, somebody wanted it so."""
        if time.monotonic() - self.shaky < 20:
            return
        for c in list(self.calls.values()):
            if c.settings["place"] == place and c.status == "on_air":
                await self._give_up(c)

    async def _give_up(self, call):
        call.gone = True
        call.ended.set()
        await self.api.command(self.id, "closed", call.settings["place"])

    async def _show_track(self, client):
        """Keeps the list of channels fresh, and the track on air next to the name of the bot."""
        while True:
            await asyncio.sleep(4)
            if not client.is_ready():
                continue
            self.places = [
                {"id": str(c.id), "title": f"{g.name}: {c.name}", "kind": "stage" if isinstance(c, discord.StageChannel) else "voice"}
                for g in client.guilds for c in (*g.voice_channels, *g.stage_channels) if c.permissions_for(g.me).connect
            ][:300]
            now = self.settings["now"] if any(c.status == "on_air" for c in self.calls.values()) else ""
            if now != self.shown:
                self.shown = now
                with contextlib.suppress(Exception):
                    await client.change_presence(activity=discord.Activity(type=discord.ActivityType.listening, name=now[:120]) if now else None)

    # ---------------------------------------------------------------- commands

    def _commands(self, tree):
        texts = self.settings["texts"]
        admin = discord.Permissions(manage_guild=True)

        async def answer(i, name, place="", title=""):
            await i.response.defer(ephemeral=name != "now")
            await i.followup.send(await self.api.command(self.id, name, place, title) or "OK")

        async def play(i: discord.Interaction):
            where = i.user.voice.channel if isinstance(i.user, discord.Member) and i.user.voice else None
            if not where:
                await i.response.send_message(texts["join_a_channel_first"], ephemeral=True)
                return
            await answer(i, "play", where.id, f"{i.guild.name}: {where.name}")

        async def stop(i: discord.Interaction):
            here = [c.settings["place"] for c in self.calls.values() if i.guild and i.guild.get_channel(int(c.settings["place"]))]
            for place in here[1:]:
                await self.api.command(self.id, "stop", place)
            await answer(i, "stop", here[0] if here else "")

        async def now(i: discord.Interaction):
            await answer(i, "now")

        for name, run, perms in (("play", play, admin), ("stop", stop, admin), ("now", now, None)):
            c = app_commands.Command(name=name, description=texts["commands"][name][:100], callback=run)
            c.default_permissions, c.guild_only = perms, name != "now"
            tree.add_command(c)

    # ---------------------------------------------------------------- calls

    def people(self, call):
        channel = self.client and self.client.get_channel(int(call.settings["place"]))
        if not channel:
            return None
        members = (channel.guild.get_member(x) for x in channel.voice_states if x != self.client.user.id)
        return sum(1 for m in members if not (m and m.bot))  # who is not known yet is a person: bots are known from their status

    async def play(self, call):
        s, client = call.settings, self.client
        if call.gone:  # OpenRegia is about to turn it off
            await asyncio.sleep(10)
        call.gone = False
        channel = client.get_channel(int(s["place"]))
        if not channel:
            raise Problem("the_bot_cannot_see_the_channel")
        may = channel.permissions_for(channel.guild.me)
        if not may.connect or not (may.speak or isinstance(channel, discord.StageChannel)):
            raise Problem("the_bot_may_not_speak_there")
        for other in list(self.calls.values()):  # one channel per server, Discord does not allow more: the last one asked for wins
            if other is not call and other.status == "on_air" and channel.guild.get_channel(int(other.settings["place"])):
                await self._give_up(other)
        if channel.guild.voice_client:
            await channel.guild.voice_client.disconnect(force=True)
        sound = await self._listen(call)
        try:
            try:
                voice = await channel.connect(timeout=20, self_deaf=True)
            except asyncio.TimeoutError:
                raise Problem("discord_does_not_answer") from None
            if isinstance(channel, discord.StageChannel):
                with contextlib.suppress(discord.HTTPException):
                    await channel.guild.me.edit(suppress=False)
            radio, loop = Radio(sound, channel.bitrate), asyncio.get_running_loop()
            radio.volume(s["volume"])
            voice.play(radio, after=lambda _: loop.call_soon_threadsafe(call.ended.set))
            call.live()
            while await call.changes():  # it does not leave the channel for that
                radio.volume(call.settings["volume"])
                if call.settings["url"] != sound.url:
                    with contextlib.suppress(Problem):
                        old, sound = sound, await self._listen(call)
                        radio.sound = sound
                        await old.close()
        finally:
            await sound.close()
        if voice.is_connected():
            return
        await asyncio.sleep(1)  # the news that somebody sent us away may come a moment later
        if not call.gone:
            raise Problem("the_bot_was_sent_away")

    async def _listen(self, call):
        sound = Sound(self.api.http, call.settings["url"])
        try:
            await sound.open()
        except TimeoutError:
            raise Problem("the_station_cannot_be_heard") from None
        return sound

    async def leave(self, call):
        channel = self.client and self.client.get_channel(int(call.settings["place"]))
        voice = channel and channel.guild.voice_client
        if voice and voice.channel.id == channel.id:
            voice.stop()
            await voice.disconnect(force=True)
