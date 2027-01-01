"""The pretend listeners: numbers that make sense, nobody who is counted, a real listener who hears everything, and what stops them."""
from lib import *
import http.server, threading
c=admin(); S="/api/stations/demo"; R=S+"/reports"; NP="/api/public/demo/nowplaying"; W="/api/system/crowd"; ME=os.popen("hostname -i").read().split()[0]; KEY="X-OpenRegia-Crowd"
def wait(f,t=60,every=.3):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
there=lambda: (c.get(NP)["listeners"] or {}).get("total",-1)
work=lambda: c.get(W)["work"]
class Ear(threading.Thread):
    """Somebody who listens for real, and notes the longest silence."""
    def __init__(s,path="/listen/demo",headers=None):
        super().__init__(daemon=True); s.path,s.h=path,headers or {}; s.gap=s.n=0; s.on=True; s.status=0; s.start()
    def run(s):
        k=http.client.HTTPConnection(HOST,8080,timeout=20); k.request("GET",s.path,headers=s.h); r=k.getresponse(); s.status=r.status; last=time.time()
        while s.on:
            b=r.read1(4096)
            if not b: break
            now=time.time(); s.gap=max(s.gap,now-last); last=now; s.n+=len(b)
        k.close()
told=[]
class Hook(http.server.BaseHTTPRequestHandler):
    def log_message(s,*a): pass
    def do_POST(s): told.append(json.loads(s.rfile.read(int(s.headers.get("Content-Length") or 0)) or b"{}")); s.send_response(200); s.send_header("Content-Length","0"); s.end_headers()
threading.Thread(target=http.server.ThreadingHTTPServer(("",9110),Hook).serve_forever,daemon=True).start()
c.delete(W); st=c.get(S); sid=st["id"]; before=(st["max_listeners"],st["enable_hls"]); rows=lambda: len(c.get(R+"/listeners/live"))
c.put(S,{"enable_hls":True}); wait(lambda: c.get(NP).get("online"))
for w in c.get(S+"/webhooks"):
    if w["name"]=="t75": c.delete(f"{S}/webhooks/{w['id']}")

print("== who may"); a=C(); a.get(W); check("nobody without signing in",a.status==401,a.status); a.post(W,{"station":sid}); check("nor start it",a.status==401,a.status)
for x in c.get("/api/users"):
    if x["email"]=="t75@example.test": c.delete(f"/api/users/{x['id']}")
for x in c.get("/api/roles"):
    if x["name"]=="t75": c.delete(f"/api/roles/{x['id']}")
role=c.post("/api/roles",{"name":"t75","global":["logs"],"stations":[{"station_id":sid,"actions":["view"]}]}); who=c.post("/api/users",{"name":"T75","email":"t75@example.test","password":"sample-T75-2026","role_ids":[role["id"]]})
a=C(); a.post("/api/auth/login",{"email":"t75@example.test","password":"sample-T75-2026"}); a.get(W); check("who sees the server sees the result",a.status==200,a.status)
for m in ("POST","PUT","DELETE"): a.req(m,W,{"station":sid,"line":5}); check(f"but cannot touch it: {m}",a.status==403,a.status)
r=c.post(W,{"station":999999}); check("a station that is not there",c.status==400,r)
c.put(W,{"line":-1}); check("a speed that makes no sense",c.status==400,c.status); c.put(W,{"line":0})
check("nothing is running",work() is None or work()["step"]=="stopped",work())

print("== nobody can pass for one of them"); wait(lambda: there()==0,30); n=there(); e=Ear(headers={KEY:"1"}); check("who tries is counted like everybody",wait(lambda: there()==n+1,20),there()); e.on=False; wait(lambda: there()==n,20)

print("== while they listen"); hook=c.post(S+"/webhooks",{"name":"t75","type":"generic","is_enabled":True,"triggers":["listener_gained","listener_lost"],"config":{"url":f"http://{ME}:9110/"}}); check("a webhook",c.status==201,hook)
real=Ear(); check("somebody is listening",wait(lambda: there()==1,20),there()); wait(lambda: told,10); c.put(S,{"max_listeners":1}); full=Ear(); wait(lambda: full.status,10); check("the station is full",full.status==403,full.status)
told.clear(); log=c.get(R+"/listeners"); had=log["total"] if isinstance(log,dict) else len(log); real.gap=0; t=time.time(); r=c.post(W,{"station":sid}); check("it begins",c.status==200 and r["step"]=="looking",r)
check("one at a time",c.post(W,{"station":sid}) and c.status==400,c.status); c.post("/api/backups/test"); check("nor a trial of the backups meanwhile",c.status==400,c.status)
most=0; counted=set(); live=set(); api=[]; seen=set(); guess=None
while time.time()-t<330:
    t0=time.time(); w=work(); api.append(time.time()-t0)
    if not w or w["step"]=="stopped": break
    seen.add(w["step"]); most=max(most,w["people"]); counted.add(there()); live.add(rows())
    if w["people"]>=100 and not guess: guess=Ear(headers={KEY:"0"*64}); wait(lambda: guess.status,10)
    time.sleep(.5)
took=time.time()-t; g=c.get(W); run=g["run"]; V=g["verdicts"]; print(f"   {took:.0f} s, up to {most} together; the longest silence for who was listening {real.gap:.2f} s; answers up to {max(api):.2f} s")
check("it gets to the end",not g["work"] and run,g["work"]); check("in less than five minutes",took<300,took); check("both ways",{"direct","auto"}<=seen,seen)
check("there were many",most>=500,most); check("only people are in the count",counted=={1},counted); check("and in the list",live=={1},live); check("a wrong word is refused, as the station is full",guess and guess.status==403,guess and guess.status)
check("who listens for real heard everything",real.is_alive() and real.gap<1.5,real.gap); check("no webhook left",not told,told[:2])
log=c.get(R+"/listeners"); now=log["total"] if isinstance(log,dict) else len(log); check("nobody is in the history",now==had,(had,now))
c.put(S,{"max_listeners":0}); real.on=False; check("nobody is left",wait(lambda: there()==0,30) is True,there()); check("the webhook tells of the real one",wait(lambda: told,10),told)

print("== the numbers"); d,h=run["direct"],run["auto"]; main=next(q for q in run["qualities"] if not q["auto"])
check("each of them got the whole sound",abs(d["kbps"]/main["kbps"]-1)<.06,(d["kbps"],main["kbps"])); check("in pieces too",h and h["kbps"]>30,h and h["kbps"])
check("the steps go up",[x["people"] for x in d["steps"]]==sorted({x["people"] for x in d["steps"]}) and d["steps"][-1]["people"]==d["top"],d["steps"])
check("a listener costs something, and little",1e-6<=d["cpu"]<.02 and 20e3<d["bytes"]<2e6,(d["cpu"],d["bytes"])); check("the first sound is quick",d["first"]<3000,d["first"]); check("the disk is not read for them",d["disk"]*1000<2e6,d["disk"])
v=V[0]; check("there is a verdict for each quality",len(V)==len(run["qualities"]),V); check("without the speed of the line, it is not the network",v["limit"]!="network" and not v["network"],v); check("no fewer than the ones who were there",d["stop"] or v["people"]>=d["top"]*.9,(v,d["top"]))
c.put(W,{"line":100}); g=c.get(W); v=g["verdicts"][0]; want=int(max(100*1000*.9-run["used"],0)/(main["kbps"]*1.06)); check("with 100 Mbit/s it is the network",v["limit"]=="network" and v["people"]==want and 150<want<1500,(v,want)); check("what was measured stays",g["run"]==run)
auto=next((x for x in g["verdicts"] if x["auto"]),None); check("the automatic quality has its own",auto and auto["people"]>0,auto)

print("== it stops"); c.post(W,{"station":sid}); check("they come in",wait(lambda: (work() or {}).get("people",0)>50,40),work()); t=time.time(); c.delete(W); w=work(); check("at once, with the button",w and w["step"]=="stopped" and "hand" in w["error"] and time.time()-t<4,(w,time.time()-t)); check("the last result is still there",c.get(W)["run"]==run)
check("nothing to stop: no harm",c.delete(W) is not None and c.status==200,c.status)
u=next((x for x in c.get(S+"/streamers") if x["username"]=="tester75"),None) or c.post(S+"/streamers",{"username":"tester75","password":"secret999","display_name":"T75","is_active":True}); r=c.post(W,{"station":sid}); check("again",c.status==200,r); wait(lambda: (work() or {}).get("people",0)>50,40)
dj=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=90","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://tester75:secret999@{HOST}:8000/demo"],stderr=subprocess.DEVNULL)
check("a live show stops them",wait(lambda: (work() or {}).get("step")=="stopped",40),work()); check("and it says so","live" in work()["error"].lower(),work()); r=c.post(W,{"station":sid}); check("they do not come in during one",c.status==400 and "live" in str(r).lower(),r); dj.kill(); dj.wait(); wait(lambda: not c.get(NP)["live"],60)
c.post(S+"/stop"); time.sleep(3); r=c.post(W,{"station":sid}); check("nor when the station is off",c.status==400,r); c.post(S+"/start"); wait(lambda: c.get(NP).get("online"))

c.put(W,{"line":0}); c.put(S,{"max_listeners":before[0],"enable_hls":before[1]}); c.delete(f"{S}/webhooks/{hook['id']}"); c.delete(f"{S}/streamers/{u['id']}"); c.delete(f"/api/users/{who['id']}"); c.delete(f"/api/roles/{role['id']}"); done()
