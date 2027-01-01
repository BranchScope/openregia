"""A standby server that is put on air while a copy is halfway: the copy must not take it off the air, nor delete what it recorded. Before it: spare.sh, as for t18.
The two servers talk through this program, which can hold an answer for as long as it wants."""
from lib import *
import http.server, threading, socket, re
MAIN=HOST; SPARE="openregia-ci-spare"; S="/api/stations/demo"; hold={"snapshot":False,"file":False}; waiting={"snapshot":0,"file":0}
class Middle(http.server.BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"
    def log_message(s,*a): pass
    def go(s):
        b=s.rfile.read(int(s.headers.get("Content-Length") or 0)) or None; what=s.path.split("?")[0].split("/")[-1]
        h=http.client.HTTPConnection(MAIN,8080,timeout=120); h.request(s.command,s.path,b,{k:v for k,v in s.headers.items() if k.lower() in ("x-standby-key","content-type")}); r=h.getresponse(); d=r.read()
        if what in hold:
            waiting[what]+=1
            while hold[what]: time.sleep(.1)
            waiting[what]-=1
        try: s.send_response(r.status); s.send_header("Content-Type",r.getheader("Content-Type") or ""); s.send_header("Content-Length",str(len(d))); s.end_headers(); s.wfile.write(d)
        except OSError: pass
    do_GET=do_POST=go
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",5578),Middle).serve_forever,daemon=True).start(); me=f"http://{socket.gethostbyname(socket.gethostname())}:5578"
def wait(f,t=60,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def heard():
    m=C(SPARE).get("/api/public/demo/nowplaying"); m=urllib.parse.urlparse((m.get("station") or {}).get("listen_url") or "/listen/demo/radio.mp3").path
    r=subprocess.run(["ffmpeg","-hide_banner","-t","4","-i",f"http://{SPARE}:8080{m}","-af","volumedetect","-f","null","-"],capture_output=True,text=True,timeout=40).stderr; v=re.search(r"mean_volume: (-?[\d.]+) dB",r); return bool(v and float(v[1])>-60)
c=admin(); x=C(SPARE)
if x.get("/api/status").get("standby"): sys.exit("spare.sh first: this one is already a standby server")
x.post("/api/setup",{"name":"Spare","email":"spare@example.test","password":PW}); check("the spare has an administrator of its own",x.status==200 and x.get("/api/me")["user"]["email"]=="spare@example.test",x.status)
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","sine=500:d=3","-metadata","title=t86","t86.mp3"],check=True); sound=open("t86.mp3","rb").read()
def episode(w): # somebody publishes one
    p=w.post(S+"/podcasts",{"title":"t86","source":"manual","is_enabled":True}); e=w.post(f"{S}/podcasts/{p['id']}/episodes",{"title":"Made by hand"}); w.post(f"{S}/podcasts/{p['id']}/episodes/{e['id']}/audio?name=t86.mp3&id=t86-{time.time_ns()}&offset=0&total={len(sound)}",raw=sound); return p["id"],w.status
there,_=episode(c); code=c.post("/api/standby/code",{"address":me})["code"]
print("== who was signed in on the spare"); hold["file"]=True
r=x.post("/api/standby/join",{"code":code,"address":""}); check("paired",x.status==200,r)
check("the first copy reaches the files",wait(lambda: waiting["file"],120)); r=x.get("/api/me"); check("does not become somebody else of the main server",x.status==401,(x.status,(r.get("user") or {}).get("email")))
y=admin(SPARE); st=lambda: y.get("/api/standby").get("state",{})
print("== on air while the files arrive"); r=y.post("/api/standby/on"); check("on air by hand",y.status==200 and wait(lambda: st().get("active")),(r,st()))
p,r=episode(y); check("an episode made here",r==200,r)
url=urllib.parse.urlparse(re.search(r'url="([^"]+)"',y.get(f"/demo/podcast/{p}/feed").decode(errors="replace"))[1]).path; y.get(url); check("can be listened to",y.status==200,(y.status,url))
hold["file"]=False; check("the copy ends",wait(lambda: not st().get("copying"),180),st()); y.get(url); check("and the episode is still there",y.status==200,y.status)
print("== on air while the database arrives"); y.post("/api/standby/off"); check("off the air",wait(lambda: not st().get("active"),120),st()); hold["snapshot"]=True; check("a copy begins",wait(lambda: waiting["snapshot"] or y.post("/api/standby/copy") and 0,60,2),st())
y.post("/api/standby/on"); check("on air in the meantime",wait(lambda: st().get("active")) and wait(heard,40)); hold["snapshot"]=False; check("the copy ends",wait(lambda: not st().get("copying"),180),st()); time.sleep(6)
check("it still says it is on air",st().get("active"),st()); check("and it still plays",wait(heard,15)); print("   ",st().get("error"))
y.post("/api/standby/promote"); c.delete("/api/standby/code"); c.delete(f"{S}/podcasts/{there}"); done()
