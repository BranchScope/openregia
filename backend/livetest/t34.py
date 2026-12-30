"""The remote control on Telegram, with a fake Telegram: connecting, buttons, permissions, alerts, a recording sent on air."""
from lib import *
import http.server, threading, queue, os, subprocess

class Tg(http.server.BaseHTTPRequestHandler):
    news=queue.Queue(); calls=[]; n=0; sound=b""; sent=1000; gone=set()
    def reply(self,code,b,ct="application/json"):
        self.send_response(code); self.send_header("Content-Type",ct); self.send_header("Content-Length",str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.reply(200,Tg.sound,"audio/ogg")
    def do_POST(self):
        b=json.loads(self.rfile.read(int(self.headers["Content-Length"])) or "null"); token,m=self.path[4:].split("/"); ok=lambda r: self.reply(200,json.dumps({"ok":True,"result":r}).encode())
        if not token.startswith("12345:"): return self.reply(401,b'{"ok":false,"description":"Unauthorized"}')
        if m=="getMe": return ok({"id":1,"username":"radio_test_bot"})
        if m=="getFile": return ok({"file_path":"voice/1.oga"})
        if m=="getUpdates":
            try: return ok([Tg.news.get(timeout=5)])
            except queue.Empty: return ok([])
        Tg.calls.append((m,b))
        if m=="editMessageText" and b["message_id"] in Tg.gone: return self.reply(400,b'{"ok":false,"description":"Bad Request: message to edit not found"}')
        if m=="sendMessage": Tg.sent+=1; return ok({"message_id":Tg.sent})
        ok(True)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9103),Tg).serve_forever,daemon=True).start()
def says(text=None,press=None,who=77,kind="private",**k):
    Tg.n+=1; Tg.calls.clear(); f={"id":who,"first_name":"Ann","language_code":"it-IT"}; m={"message_id":Tg.sent if press else Tg.n,"from":f,"chat":{"id":who,"type":kind},**k}
    if text: m["text"]=text
    Tg.news.put({"update_id":Tg.n,"callback_query":{"id":"q%d"%Tg.n,"from":f,"message":m,"data":press}} if press else {"update_id":Tg.n,"message":m})
def got(want,s=12):
    for _ in range(int(s*5)):
        for m,b in list(Tg.calls):
            if want(m,b): return b
        time.sleep(.2)
texts=lambda b: b.get("text","") if b else ""
keys=lambda b: [x["callback_data"] for r in (b or {}).get("reply_markup",{}).get("inline_keyboard",[]) for x in r]
menu=lambda s=12: got(lambda m,b: "bell" in keys(b),s)

c=admin(); S="/api/stations/1"; TOKEN="12345:"+"a"*35
for x in c.get("/api/stations"): x["id"]==1 or c.delete(f"/api/stations/{x['id']}") # with more than one, the bot asks which
print("== the bot")
c.put("/api/system/telegram",{"token":""}); r=c.get("/api/me/telegram"); check("off at first",r["bot"]=="" and r["can_choose"],r)
c.post("/api/me/telegram"); check("no link without a bot",c.status==400)
for t in ("x","99999:"+"b"*35): r=c.put("/api/system/telegram",{"token":t}); check("wrong token refused",c.status==400 and t not in str(r),r)
r=c.put("/api/system/telegram",{"token":TOKEN}); check("accepted",c.status==200,r); r=c.get("/api/me/telegram"); check("its name is shown, the token never",r["bot"]=="radio_test_bot" and TOKEN not in str(r)+str(c.get("/api/system/settings")),r)
print("== connecting")
says("/start"); b=got(lambda m,b: m=="sendMessage"); check("strangers are told what to do, in their language","Non ti conosco" in texts(b) and not keys(b),b)
says("/start wrong"); b=got(lambda m,b: m=="sendMessage"); check("a wrong code opens nothing","non vale" in texts(b),b)
url=c.post("/api/me/telegram")["url"]; code=url.split("start=")[1]; check("link",url.startswith("https://t.me/radio_test_bot?start=") and len(code)>=16,url)
says("/start "+code,kind="group"); check("groups are ignored",not got(lambda m,b: True,2))
says("/start "+code); b=menu(40); check("menu",b and "skip" in keys(b) and "lives" in keys(b) and "messages" in keys(b),b); print("  ",texts(b).replace("\n"," / "))
says("/start "+code,who=78); b=got(lambda m,b: m=="sendMessage"); check("the link works once",not keys(b) and "non vale" in texts(b),b)
print("== buttons")
c.post(S+"/start",{}); time.sleep(3); before=c.get(S+"/overview")["on_air"]
says(press="skip"); b=got(lambda m,b: m=="answerCallbackQuery"); check("skip",b and "✅" in b["text"],b); time.sleep(3); after=c.get(S+"/overview")["on_air"]; check("another track is on air",before["title"]!=after["title"] or before["started_at"]!=after["started_at"],(before,after))
says(press="stop?"); b=got(lambda m,b: m=="editMessageText"); check("before stopping, it asks",keys(b)==["stop","menu"],b)
check("still on air",c.get(S+"/overview")["status"]["running"])
l=c.post(S+"/lives",{"name":"Test live","platform":"custom","address":"rtmp://openregia-ci-tool:1/live","key":"k","is_enabled":False}); check("a live video",c.status==201,l)
says(press="lives"); b=got(lambda m,b: m=="editMessageText"); check("the lives, with a button each",f"live:{l['id']}:1" in keys(b),b)
says(press=f"live:{l['id']}:1"); got(lambda m,b: m=="editMessageText"); check("turned on",[x for x in c.get(S+"/lives") if x["id"]==l["id"]][0]["is_enabled"])
says(press=f"live:{l['id']}:0"); got(lambda m,b: m=="editMessageText"); check("turned off",not [x for x in c.get(S+"/lives") if x["id"]==l["id"]][0]["is_enabled"]); c.delete(f"{S}/lives/{l['id']}")
print("== messages and alerts")
c.put(S,{"enable_messages":True}); Tg.calls.clear(); C().post("/api/public/demo/messages",{"name":"Bob","text":"play some jazz"}); b=got(lambda m,b: "jazz" in texts(b)); check("a listener writes: the phone knows",b and "Bob" in texts(b),Tg.calls)
says(press="messages"); b=got(lambda m,b: m=="editMessageText"); check("read from there",b and "play some jazz" in texts(b),b)
says(press="bell"); menu(); Tg.calls.clear(); C().post("/api/public/demo/messages",{"name":"Bob","text":"more jazz"}); check("alerts off: silence",not got(lambda m,b: "more jazz" in texts(b),3)); says(press="bell"); menu()
print("== the menu follows what is on air")
edits=lambda: [b for m,b in list(Tg.calls) if m=="editMessageText"]
says("hi"); b=menu(); time.sleep(.5); mine=Tg.sent; Tg.calls.clear(); c.post(S+"/skip"); b=got(lambda m,b: m=="editMessageText",30); o=c.get(S+"/overview")["on_air"]["title"]
check("the last menu changes by itself with the track",b and b["message_id"]==mine and o in texts(b),(b,o)); time.sleep(16); n=len(edits()); check("once for each change",n<=2,[texts(x) for x in edits()])
says(press="messages"); got(lambda m,b: m=="editMessageText"); time.sleep(.5); Tg.calls.clear(); c.post(S+"/skip"); time.sleep(20); check("not while they look at something else",not edits(),edits())
says(press="menu"); menu(); time.sleep(20); Tg.calls.clear(); Tg.gone.add(mine); c.post(S+"/skip"); time.sleep(22); n=len(edits()); c.post(S+"/skip"); time.sleep(22); check("a deleted menu: one try, then never again",n==1 and len(edits())==1,(n,edits()))
print("== a recording")
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","sine=f=440:d=6","-c:a","libopus","/tmp/v.ogg"],check=True); Tg.sound=open("/tmp/v.ogg","rb").read()
says(voice={"file_id":"f1","file_size":len(Tg.sound)}); b=got(lambda m,b: "voice:next" in keys(b)); check("what to do with it",b,Tg.calls)
says(press="voice:next"); b=got(lambda m,b: m=="editMessageText",20); check("queued",b and "✅" in texts(b),b); q=c.get(S+"/queue"); check("it is the next one",any(x["title"].startswith(("Registrazione","Voice","Voce")) or "202" in x["title"] for x in q[:2]),[x["title"] for x in q[:3]])
says(press="voice:next"); check("only once","✅" not in texts(got(lambda m,b: m=="editMessageText")))
print("== permissions")
role=c.post("/api/roles",{"name":"Phone","stations":[{"station_id":1,"actions":["view"]}]}); u=c.post("/api/users",{"name":"Eve","email":"eve@example.test","password":PW,"role_ids":[role["id"]]}); check("a person who can only look",c.status in(200,201),u)
e=C(); e.post("/api/auth/login",{"email":"eve@example.test","password":PW}); r=e.get("/api/me/telegram"); check("cannot choose the bot",not r["can_choose"] and (e.put("/api/system/telegram",{"token":""}),e.status)[1]==403,r)
says("/start "+e.post("/api/me/telegram")["url"].split("start=")[1],who=79); b=menu(40); check("their menu has no commands",b and not {"skip","stop?","messages","lives"}&set(keys(b)),keys(b))
says(press="skip",who=79); b=got(lambda m,b: m=="answerCallbackQuery"); check("a forged button is refused",b and "⚠️" in b["text"],b)
c.delete(f"/api/users/{u['id']}"); says("hi",who=79); b=got(lambda m,b: m=="sendMessage"); check("a deleted person holds nothing",b and not keys(b),b); c.delete(f"/api/roles/{role['id']}")
i=c.get("/api/me/telegram")["chats"]; check("one chat of mine",len(i)==1,i); c.delete(f"/api/me/telegram/{i[0]['id']}"); says(press="skip"); b=got(lambda m,b: m=="answerCallbackQuery"); check("disconnected: nothing works",b and b["text"]=="",b)
c.put("/api/system/telegram",{"token":""}); check("off",c.get("/api/me/telegram")["bot"]=="")
done()
