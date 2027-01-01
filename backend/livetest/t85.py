"""The remote control on Telegram with a Telegram that counts as the real one does: every bot on its own, what was confirmed never comes back, long messages are refused."""
from lib import *
import http.server, threading
c=admin(); S="/api/stations/demo"
class Tg(http.server.BaseHTTPRequestHandler):
    bots={"11111":["first_bot",[]],"22222":["second_bot",[]]}; calls=[]; n=0; lock=threading.Lock()
    def log_message(s,*a): pass
    def reply(s,code,x): b=json.dumps(x).encode(); s.send_response(code); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "null"); token,m=s.path[4:].split("/"); bot=Tg.bots[token.split(":")[0]]; ok=lambda r: s.reply(200,{"ok":True,"result":r})
        if m=="getMe": return ok({"id":1,"username":bot[0]})
        if m=="getUpdates":
            e=time.time()+2
            while time.time()<e:
                with Tg.lock: bot[1][:]=[u for u in bot[1] if u["update_id"]>=b["offset"]]; l=list(bot[1])
                if l: return ok(l)
                time.sleep(.1)
            return ok([])
        Tg.calls.append((bot[0],m,b))
        if len(b.get("text","").encode("utf-16-le"))>8192: return s.reply(400,{"ok":False,"description":"Bad Request: message is too long"})
        if m=="sendMessage": Tg.n+=1; return ok({"message_id":Tg.n})
        ok(True)
threading.Thread(target=http.server.ThreadingHTTPServer(("",9103),Tg).serve_forever,daemon=True).start()
def says(bot,uid,text=None,press=None):
    Tg.calls.clear(); f={"id":77,"first_name":"Ann","language_code":"en"}; m={"message_id":5,"from":f,"chat":{"id":77,"type":"private"}}
    if text: m["text"]=text
    with Tg.lock: Tg.bots[bot][1].append({"update_id":uid,"callback_query":{"id":str(uid),"from":f,"message":m,"data":press}} if press else {"update_id":uid,"message":m})
def got(bot,want=lambda b: "text" in b,t=15):
    e=time.time()+t
    while time.time()<e:
        for n,m,b in list(Tg.calls):
            if n==bot and m in ("sendMessage","editMessageText") and want(b): return b
        time.sleep(.1)
def use(bot): r=c.put("/api/system/telegram",{"token":bot+":"+"a"*35}); check("bot "+bot,c.status==200,r)
use("11111"); says("11111",900001,"/start"); check("the first bot answers",got("first_bot"))
use("22222"); says("22222",101,"/start"); check("another bot, which counts from a lower number, answers too",got("second_bot"),Tg.bots)
time.sleep(5); says("22222",42,"/start"); check("and still does when its numbers begin again",got("second_bot"),Tg.bots)
code=c.post("/api/me/telegram")["url"].split("start=")[1]; says("22222",43,"/start "+code); check("connected",got("second_bot",lambda b: "reply_markup" in b,30))
was=c.get(S)["enable_messages"]; c.put(S,{"enable_messages":True}); ids=set(x["id"] for x in c.get(S+"/messages")["rows"])
for i in range(8):
    v=C(); v.req("POST","/api/public/demo/messages",{"name":"Ada","text":f"{i} "+"🎧"*398},headers={"X-Forwarded-For":f"203.0.113.{i}"}); 
    if v.status!=200: print("   message",i,v.status)
new=[x for x in c.get(S+"/messages")["rows"] if x["id"] not in ids]; print("   messages",len(new)); says("22222",44,press="messages"); b=got("second_bot",lambda b: "🎧" in b["text"]); check("many long messages still fit in one",b and len(b["text"].encode("utf-16-le"))<=8192 and f"{len(new)-1} 🎧" in b["text"],b and len(b["text"]))
for x in new: c.delete(f"{S}/messages/{x['id']}")
c.put("/api/system/telegram",{"token":""}); c.put(S,{"enable_messages":was}); done()
