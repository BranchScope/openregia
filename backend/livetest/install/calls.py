"""The program of the calls, with a Telegram and a Discord that are not there: for update.sh, which starts this in place of main.py.
Everything up to the door of the two services is the real thing: the program, its library that looks at the address and builds the
commands, their ffmpeg, the player of Discord. What would leave for the people in a call is written in /out with the moment it left."""
import asyncio, json, os, signal, sys, threading, time, types
sys.path.insert(0, "/app")
import discord, discord.player, discord.opus
import discord_calls, main, telegram_calls
from ntgcalls import AudioDescription, MediaDescription, MediaSource, NTgCalls, StreamDevice, StreamMode, VideoDescription
from pyrogram import enums
from pytgcalls.methods.utilities.stream_params import StreamParams

OUT, lock = os.environ.get("OUT", "/out"), threading.Lock()
TURN = f"{time.time():.0f}"  # each container has files of its own


def note(**x):
    with lock, open(f"{OUT}/calls.jsonl", "a") as f:
        f.write(json.dumps({"t": round(time.time(), 4)} | x) + "\n")


def one_ear(decoder, b):
    """Twelve thousand samples a second are enough to follow a tone."""
    try: x = memoryview(decoder.decode(b))
    except discord.opus.OpusError: note(what="a packet that is not sound", size=len(b)); return b""
    return b"".join(x[i:i + 2] for i in range(0, len(x), 16))


class Log:
    """One line for each packet. Written every now and then: a slow disk must not look like a hole."""
    def __init__(self, name): self.f, self.last = open(f"{OUT}/{name}", "w"), time.time()
    def __call__(self, *x):
        self.f.write(" ".join(map(str, x)) + "\n")
        if time.time() - self.last > 2: self.f.flush(); self.last = time.time()


# ---------------------------------------------------------------- Telegram

class Client:
    """Knows one group, where nobody writes."""
    def __init__(self, name, **_): self.name, self.is_connected, self.me = name, False, types.SimpleNamespace(username="pretend_bot", first_name="Pretend", last_name="")
    async def start(self): self.is_connected = True
    async def stop(self): self.is_connected = False
    async def set_bot_commands(self, _): pass
    def on_message(self, _): return lambda f: f
    async def get_dialogs(self, limit=0): yield types.SimpleNamespace(chat=types.SimpleNamespace(type=enums.ChatType.SUPERGROUP, id=-1001234567890, title="The group"))
    async def resolve_peer(self, _): raise ValueError("nobody")
    async def invoke(self, _): raise ValueError("nobody")


class Calls:
    """The library itself, in a call between two: on our side the account, on the other somebody who writes down what arrives."""
    turn = 0
    def __init__(self, _): self.told, self.on = [], {}
    def on_update(self, _): return lambda f: self.told.append(f) or f  # first who closed the call, then the end of the sound
    async def start(self): self.loop = asyncio.get_running_loop()
    async def play(self, chat, stream, _):
        media = await StreamParams.get_stream_params(stream); again = chat in self.on
        note(what="plays again" if again else "joins", who="telegram", sound=media.microphone and media.microphone.input, picture=media.camera and media.camera.input)
        if again: return await self.on[chat][0].set_stream_sources(1, StreamMode.CAPTURE, media)
        Calls.turn += 1; name = f"telegram-{TURN}-{Calls.turn}"; us, them = NTgCalls(), NTgCalls(); key, versions = os.urandom(256), NTgCalls.get_protocol().library_versions
        sound, picture = Log(name + "-sound.txt"), Log(name + "-picture.txt"); ears, heard, film = discord.opus.Decoder(), open(f"{OUT}/{name}-sound.raw", "wb"), open(f"{OUT}/{name}-picture.h264", "wb")
        def arrived(_, mode, device, frames):
            for f in frames:
                b = bytes(f.data)
                if device == StreamDevice.CAMERA: picture(f"{time.time():.4f} {len(b)}"); film.write(b)
                else: sound(f"{time.time():.4f} {len(b)}"); heard.write(one_ear(ears, b))
        async def tell(side, what): await side.send_signaling_data(1, what)
        for x, y in ((us, them), (them, us)):
            x.on_signaling_data(lambda _, d, y=y: asyncio.run_coroutine_threadsafe(tell(y, d), self.loop)); await x.create_p2p_call(1)
        over = lambda *x: (note(what="ended", who="telegram", of=str(x[1:])), asyncio.run_coroutine_threadsafe(self.told[1](None, types.SimpleNamespace(chat_id=chat)), self.loop))
        them.on_frames(arrived); us.on_stream_end(over); await us.set_stream_sources(1, StreamMode.CAPTURE, media)
        await them.set_stream_sources(1, StreamMode.PLAYBACK, MediaDescription(microphone=AudioDescription(MediaSource.EXTERNAL, 48000, 2, "", False), camera=VideoDescription(MediaSource.EXTERNAL, 0, 0, 60, "", False)))
        await us.skip_exchange(1, key, True); await them.skip_exchange(1, key, False); await asyncio.gather(*(x.connect_p2p(1, [], versions, True) for x in (us, them))); self.on[chat] = (us, them)
    async def change_volume_call(self, *_): pass
    async def leave_call(self, chat):
        note(what="leaves", who="telegram")
        for x in self.on.pop(chat, ()): await x.stop(1)


telegram_calls.Client, telegram_calls.PyTgCalls = Client, Calls
state = telegram_calls.TelegramAccount.state
telegram_calls.TelegramAccount.state = lambda self: state(self) | {"session": "pretend"}  # somebody already signed in


# ---------------------------------------------------------------- Discord

class Voice:
    turn = 0
    def __init__(self, channel, loop):
        Voice.turn += 1; self.channel, self.client, self.up, self.player, self.timeout = channel, types.SimpleNamespace(loop=loop), True, None, 20
        self.log, self.out, self.ears = Log(f"discord-{TURN}-{Voice.turn}-sound.txt"), open(f"{OUT}/discord-{TURN}-{Voice.turn}-sound.raw", "wb"), discord.opus.Decoder()
        async def speak(*_): pass
        self.ws = types.SimpleNamespace(speak=speak); note(what="joins", who="discord")
    def is_connected(self): return self.up
    source = property(lambda self: self.player.source, lambda self, x: self.player.set_source(x))
    def play(self, source, after): self.player = discord.player.AudioPlayer(source, self, after=lambda e: (e and note(what="error", who="discord", why=repr(e)), after(e))); self.player.start()
    def send_audio_packet(self, b, encode=False):
        if b[:4] == b"Opus": return  # the library sends the two headers too, and nobody hears them
        self.log(f"{time.time():.4f} {len(b)}"); self.out.write(one_ear(self.ears, b))
    def stop(self): self.player and self.player.stop()
    async def disconnect(self, force=False):
        if self.up: self.up = False; self.stop(); self.channel.guild.voice_client = None; note(what="leaves", who="discord")


class Channel:
    id, name, bitrate, voice_states = 112233445566, "Lounge", 96000, {}
    def __init__(self, guild): self.guild = guild
    def permissions_for(self, _): return types.SimpleNamespace(connect=True, speak=True)
    async def connect(self, **_): await asyncio.sleep(0.3); self.guild.voice_client = v = Voice(self, asyncio.get_running_loop()); return v


class Discord:
    """One server with one channel."""
    def __init__(self, **_):
        self.user, self.application_id, self.told, self.up = types.SimpleNamespace(id=1), 1, {}, False
        g = types.SimpleNamespace(name="The server", me=None, voice_client=None, stage_channels=[], get_member=lambda _: None); c = Channel(g); g.voice_channels = [c]; g.get_channel = self.get_channel; self.guilds = [g]
    def event(self, f): self.told[f.__name__] = f; return f
    def get_channel(self, i): c = self.guilds[0].voice_channels[0]; return c if i == c.id else None
    def is_ready(self): return self.up
    def is_closed(self): return not self.up
    async def start(self, _): self.up = True; await self.told["on_ready"](); await asyncio.Event().wait()
    async def close(self): self.up = False
    async def change_presence(self, **_): pass


class Tree:
    def __init__(self, _): pass
    def add_command(self, _): pass
    async def sync(self): pass


discord.opus.load_opus("libopus.so.0")
discord_calls.discord.Client, discord_calls.app_commands.CommandTree = Discord, Tree
note(what="the program starts"); signal.signal(signal.SIGTERM, lambda *_: (note(what="the program ends"), os._exit(0)))
asyncio.run(main.main())
