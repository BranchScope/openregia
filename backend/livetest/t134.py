"""Updates by itself, at night: when it does them, what makes it wait, and what it tells when they go wrong. GitHub, the helper, Telegram and the mail are played by this test. The whole round, with real containers, is in install/night.sh."""
from lib import *
import http.server, socketserver, threading, queue, base64
from datetime import datetime, timedelta, timezone
box="/updates"; U="/api/system/updates"; told=[]; news=queue.Queue(); releases=[]
class Hub(http.server.BaseHTTPRequestHandler):
    def do_GET(s): b=json.dumps(releases).encode(); s.send_response(200); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def log_message(s,*a): pass
class Tg(http.server.BaseHTTPRequestHandler):
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "null"); m=s.path.split("/")[-1]; r={"id":1,"username":"radio_test_bot","message_id":1}
        if m=="getUpdates":
            try: r=[news.get(timeout=5)]
            except queue.Empty: r=[]
        if m=="sendMessage": told.append(b["text"])
        r=json.dumps({"ok":True,"result":r}).encode(); s.send_response(200); s.send_header("Content-Length",str(len(r))); s.end_headers(); s.wfile.write(r)
    def log_message(s,*a): pass
class Mail(socketserver.StreamRequestHandler):
    def handle(s):
        say=lambda x: s.wfile.write((x+"\r\n").encode()); say("220 here"); data=False; text=[]
        for l in s.rfile:
            l=l.decode().rstrip("\r\n")
            if data and l==".": data=False; say("250 ok"); i=text.index(""); told.append("MAIL "+" ".join(text[:i])+" "+base64.b64decode("".join(text[i:])).decode())
            elif data: text.append(l)
            elif l.startswith("DATA"): data=True; say("354 go on")
            elif l.startswith("QUIT"): say("221 bye"); return
            else: say("250 ok")
for port,h in ((9102,Hub),(9103,Tg)): threading.Thread(target=http.server.ThreadingHTTPServer(("",port),h).serve_forever,daemon=True).start()
socketserver.ThreadingTCPServer.allow_reuse_address=True # the test before may have just used the same port
threading.Thread(target=socketserver.ThreadingTCPServer(("",2525),Mail).serve_forever,daemon=True).start()
def wait(f,t=75,every=1):
    e=time.time()+t
    while time.time()<e:
        if r:=f(): return r
        time.sleep(every)
    return f()
def put(f,s): open(f"{box}/{f}","w").write(s)
def asked(): return open(box+"/request").read() if os.path.exists(box+"/request") else ""
def clear():
    for f in ("state","log","request","night.json"): os.path.exists(f"{box}/{f}") and os.remove(f"{box}/{f}")
def another_night(**k): n=json.load(open(box+"/night.json")); n["last"].update(at="2026-12-01T03:00:00Z",**k); put("night.json",json.dumps(n))
def helper(version,back): put("log","Saving a backup\nit went wrong\n"); put("state",json.dumps({"state":"failed","version":version,"back":back})); os.remove(box+"/request")
c=admin(); me=c.get("/api/status")["version"]; x,y,z=map(int,me.split(".")); S="/api/stations/demo"; fix,new,big=f"{x}.{y}.{z+1}",f"{x}.{y+1}.0",f"{x+1}.0.0"; night=lambda: c.get(U)["night"]
for v in (fix,): releases.append({"tag_name":"v"+v,"name":v,"body":"- one","html_url":"https://github.com/x/"+v,"published_at":"2027-01-01T10:00:00Z"})
clear(); alive=True
def beat():
    while True:
        if alive: put("alive","")
        time.sleep(5)
threading.Thread(target=beat,daemon=True).start()

print("== asked for, or not")
left=c.get("/api/settings"); left["auto_update"]=="" or c.put("/api/settings",{"auto_update":""}) # by a round that was stopped
s=c.get("/api/settings"); check("off at first",s["auto_update"]=="" and (s["auto_update_from"],s["auto_update_to"])==(2,6) or s["auto_update"]=="",s["auto_update"])
for bad in ({"auto_update":"yes"},{"auto_update_from":24},{"auto_update_to":-1}): r=c.put("/api/settings",bad); check("refused: "+str(bad),c.status==400 and r["error"],(c.status,r))
c.put("/api/system/telegram",{"token":"12345:"+"a"*35}); code=c.post("/api/me/telegram")["url"].split("start=")[1]; f={"id":77,"first_name":"Ann","language_code":"en"}; news.put({"update_id":1,"message":{"message_id":1,"from":f,"chat":{"id":77,"type":"private"},"text":"/start "+code}})
c.put("/api/settings",{"smtp_host":"openregia-ci-tool","smtp_port":2525,"smtp_secure":False,"smtp_user":"","smtp_from":"radio@example.test"}); check("Telegram is there",wait(lambda: told,40),told)
while not 4<=datetime.now(timezone.utc).minute<=45: time.sleep(5) # it does not begin at the turn of the hour
h=datetime.now(timezone.utc).hour
c.post(U+"/check"); far=(h+5)%24; c.put("/api/settings",{"auto_update":"fixes","auto_update_from":far,"auto_update_to":(far+2)%24}); n=night(); check("it says which version, and when",n["version"]==fix and int(n["next"][11:13]) in (far,(far+1)%24),n)
time.sleep(65); check("not outside the hours",not asked() and not night()["last"],asked())

print("== what makes it wait")
here={"auto_update_from":h,"auto_update_to":(h+1)%24}; c.put(S,{**c.get(S),"enable_streamers":True})
for d in c.get(S+"/streamers"):
    if d["username"]=="t134": c.delete(f"{S}/streamers/{d['id']}")
t=datetime.now(timezone.utc)+timedelta(minutes=40); slot=lambda a,b: [{"start_time":a.hour*100+a.minute,"end_time":b.hour*100+b.minute,"days":[]}]
dj=c.post(S+"/streamers",{"username":"t134","password":"secret999","display_name":"Marta","is_active":True,"schedule":slot(t,t+timedelta(hours=1))}); check("a DJ with a show in forty minutes",c.status==201,dj)
st=c.get(S); tz=st.get("timezone") or "UTC"; c.put(S,{**st,"timezone":"UTC"})
c.put("/api/settings",here); why=wait(lambda: night()["why"]); check("a live is near",why and "Marta was about to go live" in why and not asked(),why)
dj["schedule"]=[]; c.put(f"{S}/streamers/{dj['id']}",dj)
p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://t134:secret999@{HOST}:8000/demo"])
why=wait(lambda: (w:=night()["why"]) and "was live" in w and w); check("somebody is live",why and not asked(),(night(),asked()))
alive=False; os.remove(box+"/alive"); p.kill(); p.wait(); why=wait(lambda: (w:=night()["why"]) and "was off" in w and w,90); check("without the helper it says so",why and not asked(),night()); alive=True

print("== it asks")
a=wait(asked,90); check("the version with the fixes, and that it is by itself",a=="auto "+fix,a); n=json.load(open(box+"/night.json"))["last"]; check("it wrote who was on air",n["from"]==me and n["version"]==fix and n["stations"],n); u=c.get(U); check("the page shows it",u["state"]=="running" and u["target"]==fix,u)
told.clear(); helper(fix,True); r=wait(lambda: (l:=night()["last"]) and l["result"] and l); check("it went back",r and r["result"]=="back",night())
wait(lambda: len(told)>1,15); check("told on Telegram",any("did not work here" in x and me in x and not x.startswith("MAIL") for x in told),told); check("and by email",any(x.startswith("MAIL") and "admin@example.test" in x and "went back by itself" in x for x in told),told)
releases[:0]=[{"tag_name":"v"+v,"name":v,"body":"- one","html_url":"https://github.com/x/"+v,"published_at":"2027-01-01T10:00:00Z"} for v in (big,new)]; c.post(U+"/check"); n=night(); check("that version is not tried again, and the new ones were not asked for",n["version"]=="",n)
c.put("/api/settings",{"auto_update":"all"}); n=night(); check("with all: the next one, never a new major one",n["version"]==new,n); time.sleep(65); check("once a night",not asked(),asked())
another_night(); a=wait(asked); check("the night after",a=="auto "+new,a); told.clear(); helper(new,False); r=wait(lambda: (l:=night()["last"]) and l["version"]==new and l["result"] and l); wait(lambda: len(told)>1,15); check("it did not even arrive: it tries again",r and r["result"]=="missing" and night()["version"]==new and any("tries again tomorrow" in x for x in told),(r,told))
another_night(tries=2); wait(asked); told.clear(); helper(new,False); wait(lambda: night()["version"]==""); n=night(); wait(lambda: len(told)>1,15); check("three nights, then enough",n["version"]=="" and n["last"]["tries"]==3 and any("not try this version again" in x for x in told),(n,told))
d=c.post(U,{"version":new}); check("by hand one still can",c.status in (200,204) and asked()==new,(c.status,d))

c.put("/api/settings",{"auto_update":"","auto_update_from":2,"auto_update_to":6,"smtp_host":""}); c.put("/api/system/telegram",{"token":""}); c.delete(f"{S}/streamers/{dj['id']}"); c.put(S,{**c.get(S),"timezone":tz}); alive=False; time.sleep(6); clear(); os.path.exists(box+"/alive") and os.remove(box+"/alive"); done()
