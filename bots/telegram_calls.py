"""Telegram: a bot answers the commands written in the groups, an account joins the calls (bots are not allowed to)."""
import asyncio
import contextlib
import time

from ntgcalls import Format, MediaSource
from pyrogram import Client, enums, errors, filters, raw
from pyrogram.types import BotCommand, Chat
from pytgcalls import PyTgCalls
from pytgcalls import exceptions as call_errors
from pytgcalls import filters as call_filters
from pytgcalls.types import ChatUpdate, Device, GroupCallConfig
from pytgcalls.types.raw import AudioParameters, AudioStream, Stream, VideoParameters, VideoStream

from common import Account, Problem
from relay import BEST, Relay

SOUND = AudioParameters(48000, 2, BEST * 1000)
# The picture travels as it is, but the library sets how fast it may leave from the size it is told. Up to 1080p it allows about 2.5 Mbit/s:
# the complete picture of every second is heavier than the others, so it left too slowly and those behind it waited, a small freeze every
# second. Told the largest size, it allows what the video really needs.
PICTURE = VideoParameters(3840, 2160, 60)
GONE = ChatUpdate.Status.KICKED | ChatUpdate.Status.LEFT_GROUP | ChatUpdate.Status.CLOSED_VOICE_CHAT
WRONG_APP = (errors.ApiIdInvalid, errors.ApiIdPublishedFlood)


class Library(PyTgCalls):
    """It joins a call again by itself when the connection breaks. The picture, which it reads, goes on from where it was, while the sound
    did not wait: somebody has to know."""

    back = staticmethod(lambda chat: None)

    async def _rejoin_call(self, chat_id):
        await super()._rejoin_call(chat_id)
        self.back(chat_id)


class TelegramAccount(Account):
    KEYS = ("token", "api_id", "api_hash", "session")

    def __init__(self, api, settings):
        self.bot = self.me = self.tg = None
        self.login = self.login_seq = self.step = None
        self.need, self.session, self.login_error = "", "", ""
        self.phone = self.code_hash = ""
        self.listed = -3600.0  # when the groups of the account were last read
        self.rooms = {}  # the voice chat open in each group
        self.invited = {}  # when each group was last asked to let the account in
        self.crowd = {}  # people in the voice chats we play in
        self.talk, self.linked, self.comments = {}, {}, []  # where the comments of the lives are written, and those to hand over
        super().__init__(api, settings)

    def state(self):
        news, self.comments = self.comments, []
        return super().state() | {"messages": news, "need": self.need, "session": self.session, "login_seq": self.login_seq or 0, "login_error": self.login_error}

    def update(self, settings):
        super().update(settings)
        step = settings.get("login")
        if step and step["seq"] != self.login_seq:
            self.login_seq = step["seq"]
            self.step = asyncio.create_task(self._login(step))  # kept, or Python may throw it away halfway

    def _client(self, name, **more):
        return Client(f"{name}-{self.id}", api_id=self.settings["api_id"], api_hash=self.settings["api_hash"], in_memory=True,
                      app_version="OpenRegia", device_model="OpenRegia", system_version="Radio", **more)

    # ---------------------------------------------------------------- signing in

    async def _login(self, step):
        """One step of the sign-in: the phone number, then the code, then the password if the account has one."""
        self.login_error = ""
        try:
            if step.get("phone"):
                if self.login:
                    with contextlib.suppress(Exception):
                        await self.login.disconnect()
                self.login, self.phone = self._client("login"), step["phone"]
                await self.login.connect()
                self.code_hash = (await self.login.send_code(self.phone)).phone_code_hash
                self.need = "code"
            elif not self.login:
                self.need = "phone"
            elif step.get("code"):
                try:
                    if not await self.login.sign_in(self.phone, self.code_hash, step["code"]):
                        raise errors.PhoneNumberUnoccupied()
                    await self._signed_in()
                except errors.SessionPasswordNeeded:
                    self.need = "password"
            elif step.get("password"):
                await self.login.check_password(step["password"])
                await self._signed_in()
        except WRONG_APP:
            self.need, self.login_error = "phone", "the_api_id_or_hash_is_wrong"
        except (errors.PhoneNumberInvalid, errors.PhoneNumberUnoccupied, errors.PhoneNumberBanned):
            self.need, self.login_error = "phone", "telegram_does_not_know_this_number"
        except (errors.PhoneCodeInvalid, errors.PhoneCodeEmpty):
            self.need, self.login_error = "code", "the_code_is_wrong"
        except errors.PhoneCodeExpired:
            self.need, self.login_error = "phone", "the_code_has_expired"
        except errors.PasswordHashInvalid:
            self.need, self.login_error = "password", "the_password_is_wrong"
        except errors.FloodWait as e:
            self.need, self.login_error = "phone", "too_many_attempts_try_later"
            self.detail = str(e.value)
        except Exception as e:
            self.need, self.login_error, self.detail = "phone", "the_service_answered_error", f"{type(e).__name__}: {e}"[:200]

    async def _signed_in(self):
        self.session = await self.login.export_session_string()
        with contextlib.suppress(Exception):
            await self.login.disconnect()
        self.login, self.need = None, ""

    # ---------------------------------------------------------------- connection

    async def connect(self):
        await self.disconnect()
        s = self.settings
        if not (s["api_id"] and s["api_hash"] and s["token"]):
            raise Problem("the_setup_is_not_finished")
        try:
            self.bot = self._client("bot", bot_token=s["token"])
            self._commands(self.bot)
            await self.bot.start()
        except WRONG_APP:
            raise Problem("the_api_id_or_hash_is_wrong") from None
        except (errors.AccessTokenInvalid, errors.AccessTokenExpired):
            raise Problem("the_bot_token_is_wrong") from None
        self.name = "@" + (self.bot.me.username or "")
        self.invite = f"https://t.me/{self.bot.me.username}?startgroup=openregia&admin=invite_users+manage_video_chats"
        with contextlib.suppress(errors.RPCError):
            await self.bot.set_bot_commands([BotCommand(k, v) for k, v in s["texts"]["commands"].items()])
        if not s["session"]:
            self.status, self.error = "waiting", ""
            self.need = self.need or "phone"
            await asyncio.Event().wait()
        try:
            self.me = self._client("user", session_string=s["session"], no_updates=False)
            await self.me.start()
        except (errors.AuthKeyUnregistered, errors.SessionRevoked, errors.UserDeactivated, errors.SessionExpired, errors.AuthKeyDuplicated):
            self.need = self.need or "phone"  # unless somebody is already signing in again
            raise Problem("the_account_signed_out") from None
        self.user = " ".join(x for x in (self.me.me.first_name, self.me.me.last_name) if x)
        self.need, self.session = "", ""
        self.tg = Library(self.me)
        self.tg.back = self._back

        @self.tg.on_update(call_filters.chat_update(GONE))
        async def gone(_, update):
            for c in self.calls.values():
                if str(update.chat_id) == c.settings["place"]:
                    c.gone = True
                    c.ended.set()

        @self.tg.on_update(call_filters.stream_end())
        async def silent(_, update):
            for c in self.calls.values():
                if str(update.chat_id) == c.settings["place"]:
                    c.ended.set()

        @self.me.on_message(filters.text | filters.caption)
        async def comment(_, m):  # what people write where a live is, or in the group of its channel
            chat = self.talk.get(str(m.chat.id))
            if chat and not m.outgoing and not (m.text or m.caption).startswith("/"):
                who = m.from_user or m.sender_chat
                name = (who.title if isinstance(who, Chat) else " ".join(x for x in (who.first_name, who.last_name) if x)) if who else ""
                self.comments.append({"chat": chat, "id": f"{m.chat.id}/{m.id}", "author": name or "Telegram", "text": (m.text or m.caption)[:500], "at": int(m.date.timestamp())})
                del self.comments[:-100]

        await self.tg.start()
        counter = asyncio.create_task(self._count())
        try:
            await self._list_places()
            self.status, self.error, self.detail = "ready", "", ""
            while self.me.is_connected:
                await asyncio.sleep(3)
                # Somebody has the page of the calls open: a group joined a moment ago must be in the list.
                if time.monotonic() - self.listed > (20 if self.settings.get("look") else 3600):
                    await self._list_places()
        finally:
            counter.cancel()

    async def _list_places(self):
        """The groups and channels of the account. It also teaches the library where they are."""
        found, kinds = [], (enums.ChatType.GROUP, enums.ChatType.SUPERGROUP, enums.ChatType.CHANNEL)
        async for d in self.me.get_dialogs(limit=300):
            if d.chat.type in kinds:
                found.append({"id": str(d.chat.id), "title": d.chat.title or "", "kind": "channel" if d.chat.type == enums.ChatType.CHANNEL else "group"})
        self.places, self.listed = found[:200], time.monotonic()

    # ---------------------------------------------------------------- how many people

    def people(self, call):
        n = self.crowd.get(call.settings["place"])
        return None if n is None else max(n - 1, 0)  # we are in there too

    async def _count(self):
        """Every half minute, how many people are in our calls and in the lives that OpenRegia sends by itself."""
        while True:
            await asyncio.sleep(5)
            known, wait = {p["id"] for p in self.places}, 25
            lives = {}
            for chat in self.settings.get("watch", []):  # in a small group the number has no prefix
                lives[chat] = chat if chat in known else "-" + chat.removeprefix("-100")
            calls = {c.settings["place"] for c in self.calls.values() if c.status == "on_air"}
            crowd, talk = {}, {}
            for chat in calls | (set(lives.values()) & known):
                try:
                    crowd[chat] = await self._crowd(chat)
                    for watched, place in lives.items():
                        if place == chat and crowd[chat] >= 0:
                            talk |= {place: watched} | ({self.linked[chat]: watched} if chat in self.linked else {})
                except errors.FloodWait as e:
                    wait = max(wait, int(e.value) + 5)
                    break
                except (errors.RPCError, ValueError, KeyError, OSError, asyncio.TimeoutError):
                    pass
            self.crowd = {k: v for k, v in crowd.items() if k in calls and v >= 0}
            self.watching = {k: crowd[v] for k, v in lives.items() if v in crowd}
            self.talk = talk
            await asyncio.sleep(wait)

    async def _crowd(self, chat):
        """How many people are in the voice chat of a group, -1 when there is none."""
        if room := self.rooms.get(chat):
            with contextlib.suppress(errors.BadRequest, errors.Forbidden):
                call = (await self.me.invoke(raw.functions.phone.GetGroupCall(call=room, limit=1))).call
                if (n := getattr(call, "participants_count", None)) is not None:  # a call that ended has no such number
                    return n
            del self.rooms[chat]
        peer = await self.me.resolve_peer(int(chat))
        if isinstance(peer, raw.types.InputPeerChannel):
            full = await self.me.invoke(raw.functions.channels.GetFullChannel(channel=raw.types.InputChannel(channel_id=peer.channel_id, access_hash=peer.access_hash)))
        else:
            full = await self.me.invoke(raw.functions.messages.GetFullChat(chat_id=peer.chat_id))
        if linked := getattr(full.full_chat, "linked_chat_id", None):
            self.linked[chat] = f"-100{linked}"
        if not full.full_chat.call:
            return -1
        call = (await self.me.invoke(raw.functions.phone.GetGroupCall(call=full.full_chat.call, limit=1))).call
        self.rooms[chat] = full.full_chat.call
        return getattr(call, "participants_count", -1)

    async def disconnect(self):
        self.status = "connecting"
        self.crowd, self.watching, self.talk, self.linked, self.rooms = {}, {}, {}, {}, {}
        for c in (self.me, self.bot):
            if c:
                with contextlib.suppress(Exception):
                    await asyncio.wait_for(c.stop(), 8)
        self.bot = self.me = self.tg = None

    # ---------------------------------------------------------------- commands in the groups

    def _commands(self, bot):
        names = ["start", "help", "now", "play", "video", "stop"]

        @bot.on_message(filters.command(names))
        async def command(_, m):
            name = m.command[0].lower()
            group = m.chat.type in (enums.ChatType.GROUP, enums.ChatType.SUPERGROUP)
            if name in ("play", "video", "stop"):
                if not group:
                    await m.reply(self.settings["texts"]["only_in_groups"])
                    return
                if not await self._in_charge(m):
                    await m.reply(self.settings["texts"]["only_admins"])
                    return
            text = await self.api.command(self.id, name, m.chat.id if group else "", m.chat.title or "")
            if text:
                await m.reply(text, disable_web_page_preview=True)

    async def _in_charge(self, m):
        if m.sender_chat and m.sender_chat.id == m.chat.id:
            return True  # an anonymous administrator
        if not m.from_user:
            return False
        member = await self.bot.get_chat_member(m.chat.id, m.from_user.id)
        return member.status in (enums.ChatMemberStatus.OWNER, enums.ChatMemberStatus.ADMINISTRATOR)

    async def _invite(self, chat):
        """Brings the account into the group, if the bot is allowed to invite people. Only for a call turned on in OpenRegia:
        anyone can add the bot to a group of their own, and the account must not follow it there by itself."""
        if time.monotonic() - self.invited.get(chat, -600) < 600:
            return False  # it didn't work a moment ago: Telegram isn't to be bothered at every attempt
        self.invited[chat] = time.monotonic()
        await self._list_places()  # perhaps it is in there already, since a moment ago
        if any(p["id"] == str(chat) for p in self.places):
            return True
        with contextlib.suppress(errors.RPCError, ValueError, KeyError):
            link = await self.bot.create_chat_invite_link(chat, member_limit=1)
            await self.me.join_chat(link.invite_link)
            await self._list_places()
            return True
        return False

    # ---------------------------------------------------------------- calls

    def _back(self, chat):
        for c in self.calls.values():
            if str(chat) == c.settings["place"] and c.settings["video"]:
                c.again()

    async def _listen(self, s):
        """The sound of the station, and its picture if the call shows it, ready to be sent."""
        relay = Relay(self.api.http, s["url"], s["video_url"] if s["video"] else "", s.get("sound"), bool(s.get("joined")))
        try:
            await relay.open()
        except TimeoutError:
            raise Problem("the_station_cannot_be_heard") from None
        return relay

    async def _send(self, chat, relay):
        """Joins the call, or changes what we send if we are in there already."""
        sound = AudioStream(MediaSource.EXTERNAL, "", SOUND, Format.OGG)  # we hand over the packets
        picture = VideoStream(MediaSource.SHELL, relay.picture_command, PICTURE, Format.MATROSKA) if relay.picture else None
        await self.tg.play(chat, Stream(microphone=sound, camera=picture), GroupCallConfig(auto_start=True))

    async def play(self, call):
        chat = int(call.settings["place"])
        call.gone = call.behind = False
        push = lambda packet: self.tg.send_frame(chat, Device.MICROPHONE, packet)
        s = call.settings  # they can change at any moment: what is sent and what we believe to be sending come from the same ones
        relay = await self._listen(s)
        try:
            for invited in (False, True):
                try:
                    await self._send(chat, relay)
                    break
                except (errors.ChatAdminRequired, call_errors.NoActiveGroupCall):
                    raise Problem("start_the_call_or_make_the_account_admin") from None
                except (errors.ChannelPrivate, errors.ChannelInvalid, errors.PeerIdInvalid, errors.UserNotParticipant, KeyError, ValueError):
                    if invited or not self.bot or not await self._invite(chat):
                        raise Problem("the_account_is_not_in_the_group") from None
                    await relay.close()  # it started at the first attempt
                    relay = await self._listen(s)
            relay.start(push, call.ended.set)
            call.live()
            while True:
                with contextlib.suppress(Exception):
                    await self.tg.change_volume_call(chat, max(1, min(200, call.settings["volume"])))
                if not await call.changes():
                    break
                old, s = s, call.settings
                if call.sound(s) != call.sound(old):
                    relay.tune(s.get("sound"), bool(s.get("joined")))
                if call.stream(s) == call.stream(old) and not call.behind:
                    continue
                try:
                    new = await self._listen(s)
                except Problem:  # the new sound or picture is not there yet: it goes on as it is
                    await asyncio.sleep(5)
                    call.again()
                    continue
                if call.gone:  # somebody closed it meanwhile: joining would open it again
                    await new.close()
                    break
                call.behind = False
                relay, last = new, relay
                try:
                    await self._send(chat, new)
                finally:
                    await last.close()
                if not call.gone:
                    call.ended.clear()  # that was the end of the old one
                new.start(push, call.ended.set)
        finally:
            await relay.close()
        if call.gone:
            await self.api.command(self.id, "closed", call.settings["place"])
            await asyncio.sleep(10)

    async def leave(self, call):
        if self.tg and not call.gone:
            with contextlib.suppress(call_errors.NotInCallError, call_errors.NoActiveGroupCall):
                await self.tg.leave_call(int(call.settings["place"]))
