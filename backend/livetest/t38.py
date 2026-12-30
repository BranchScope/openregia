"""Posters: drawn for each show, and sent with the picture before the show starts."""
from lib import *
import http.server, threading, datetime
class Post(http.server.BaseHTTPRequestHandler):
    got=[]
    def do_POST(self):
        b=self.rfile.read(int(self.headers["Content-Length"])); Post.got.append((self.path,self.headers["Content-Type"],b))
        r=b'{"ok":true,"id":"77","result":{}}'; self.send_response(200); self.send_header("Content-Length",str(len(r))); self.end_headers(); self.wfile.write(r)
    def log_message(self,*a): pass
for p in (9103,9107): threading.Thread(target=http.server.ThreadingHTTPServer(("",p),Post).serve_forever,daemon=True).start()
def size(b): r=subprocess.run(["ffprobe","-v","error","-show_entries","stream=width,height","-of","csv=p=0","-i","-"],input=b,capture_output=True,text=False).stdout.decode().strip(); return r
c=admin(); S="/api/stations/1"; st=c.get(S); st["enable_public_page"]=True; c.put(S,st)
tz=c.get(S)["timezone"] if "timezone" in (c.get(S) or {}) else c.get(S+"/overview")["station"]["timezone"]
from zoneinfo import ZoneInfo
at=datetime.datetime.now(ZoneInfo(tz))+datetime.timedelta(minutes=6); end=at+datetime.timedelta(hours=1); hm=lambda t:t.hour*100+t.minute
pl=c.post(S+"/playlists",{"name":"Poster night","type":"default","source":"songs","is_enabled":True,"weight":3,"schedule":[{"start_time":hm(at),"end_time":hm(end),"days":[]}]}); check("a playlist with its time",c.status==201,pl)
sh=c.post(S+"/shows",{"name":"Late “Shift” & friends","hosts":["Anna","Marco"],"playlists":[pl["id"]],"announce":-1}); check("a show",c.status==201,sh)
for k,v in {"square":"1080,1080","story":"1080,1920","wide":"1200,630","":"1080,1080"}.items(): b=c.get(f"{S}/shows/{sh['id']}/poster?shape={k}"); check("poster "+(k or "usual"),size(b)==v,size(b) if isinstance(b,bytes) else b)
n=c.get(S+"/overview")["station"]["short_name"]; t=time.time(); b=C().get(f"/api/public/{n}/shows/{sh['id']}/poster.jpg"); C().get(f"/api/public/{n}/shows/{sh['id']}/poster.jpg"); check("the public has it too",size(b)=="1080,1080")
h=C(); page=h.req("GET",f"/{n}/show/{sh['id']}"); check("whoever shares the page sees it",b"poster.jpg?shape=wide" in page,page[:300])
tool="openregia-ci-tool"
tg=c.post(S+"/webhooks",{"name":"TG","type":"telegram","is_enabled":True,"triggers":["show_soon"],"config":{"token":"1:x","chat_id":"@radio","message":"Now {{now.text}}"}}); check("Telegram",c.status==201,tg)
dc=c.post(S+"/webhooks",{"name":"DC","type":"discord","is_enabled":True,"triggers":["show_soon"],"config":{"url":f"http://{tool}:9107/dc","message":"{{show.name}} | {{show.time}} | {{show.hosts}} | {{show.url}}"}})
ma=c.post(S+"/webhooks",{"name":"MA","type":"mastodon","is_enabled":True,"triggers":["show_soon","song_changed"],"config":{"instance":f"http://{tool}:9107/ma","token":"t","visibility":"public","message":"Now {{now.text}}"}})
time.sleep(65); check("not when it must not be announced",not any(b"photo" in x[2][:300] or b"files[0]" in x[2] for x in Post.got),[x[0] for x in Post.got])
sh["announce"]=0; c.put(f"{S}/shows/{sh['id']}",sh); check("announced, 30 minutes before",c.status==200)
def wait(f,s=80):
    for _ in range(s):
        if f(): return True
        time.sleep(1)
seen=lambda p:[x for x in Post.got if p in x[0]]
check("Telegram gets the picture",wait(lambda:seen("/sendPhoto")),[x[0] for x in Post.got]); x=seen("/sendPhoto")
if x: check("with name, time and hosts, not the track",all(w.encode() in x[0][2] for w in("Late “Shift” & friends","Today, ","Anna, Marco",f"/{n}/show/{sh['id']}")) and b"\xff\xd8\xff" in x[0][2] and b"Now " not in x[0][2],x[0][2][:500])
check("Discord too",wait(lambda:seen("/dc"),20)); x=seen("/dc")
if x: check("with the text chosen",b"friends | Today, " in x[0][2] or b"friends | Today, " in x[0][2].replace(b"\\u0026",b"&"),x[0][2][:500])
check("Mastodon: the picture, then the post",wait(lambda:seen("/ma/api/v1/statuses"),20) and seen("/ma/api/v2/media") and any(b'"media_ids":["77"]' in x[2] for x in seen("/ma/api/v1/statuses")),[x[0] for x in Post.got])
k=len(seen("/sendPhoto")); time.sleep(65); check("only once",len(seen("/sendPhoto"))==k==1,k)
r=c.post(f"{S}/webhooks/{tg['id']}/test"); check("the test sends a poster",c.status==200 and len(seen("/sendPhoto"))==2,r)
for w in (tg,dc,ma): c.delete(f"{S}/webhooks/{w['id']}")
c.delete(f"{S}/shows/{sh['id']}"); c.delete(f"{S}/playlists/{pl['id']}"); done()
