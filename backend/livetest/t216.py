"""The cues of who directs are answered by who is on air, and nobody else: a DJ who only reads that page, or somebody of the team with the page open, neither answers
in their place nor calls who directs. Who is on air with another program does it from there, also when they signed in to the control panel."""
from lib import *
import asyncio, threading, random, websockets
c=admin(); NAME="t216"; PW2="sample-T216-2027"
for u in c.get("/api/users"):
    if u["email"].endswith("@t216.example"): c.delete(f"/api/users/{u['id']}")
for r in c.get("/api/roles"):
    if r["name"].startswith("t216"): c.delete(f"/api/roles/{r['id']}")
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1")
st=c.post("/api/stations",{"name":NAME}); I=st["id"]; S=f"/api/stations/{I}"; P=f"/api/public/{NAME}"; c.put(S,{"enable_streamers":True}); c.post(S+"/start")
def wait(f,t=20,every=.2):
    e=time.time()+t
    while time.time()<e:
        if r:=f(): return r
        time.sleep(every)
    return f()
wait(lambda: c.get(S+"/overview")["status"]["running"],60)
for n in ("dora","rex"): c.post(S+"/streamers",{"username":n,"password":"secret216","display_name":n.title(),"is_active":True})
R=c.post("/api/roles",{"name":"t216 studio","global":[],"stations":[{"station_id":I,"actions":["view","studio","broadcast"]}]})["id"]
def enter(who): c.post("/api/users",{"name":who,"email":who+"@t216.example","password":PW2,"role_ids":[R]}); x=C(HOST); x.post("/api/auth/login",{"email":who+"@t216.example","password":PW2},headers={"X-Forwarded-For":f"198.18.9.{random.randrange(1,255)}"}); return x
ann,ben=enter("ann"),enter("ben"); live=lambda: c.get(S+"/overview")["live"]

class Seat:
    """One place in the booth, and the last thing it was told."""
    async def sit(s,path,hello,who=None):
        s.ws=await websockets.connect(f"ws://{HOST}:8080{path}/studio/booth",additional_headers={"Cookie":who.ck} if who else {}); s.view={"cues":[]}; s.voice=None
        await s.ws.send(json.dumps({"type":"hello",**hello})); m=json.loads(await asyncio.wait_for(s.ws.recv(),10)); s.said=m; s.task=asyncio.create_task(s.hear()); return s
    async def hear(s):
        async for b in s.ws:
            if isinstance(b,str):
                m=json.loads(b)
                if m["type"]=="booth": s.view=m["data"]
                if m["type"]=="voice": s.voice=m["data"]
    async def send(s,**m): await s.ws.send(json.dumps(m))
    async def until(s,f,t=5):
        e=time.time()+t
        while time.time()<e and not f(s.view): await asyncio.sleep(.05)
        return f(s.view)
async def cue(d,text):
    await d.send(type="cue",name="",message=text); await d.until(lambda v: any(x["text"]==text for x in v["cues"])); return next(x["id"] for x in d.view["cues"] if x["text"]==text)
answer=lambda v,i: next((x["answer"] for x in v["cues"] if x["id"]==i),None)
async def tries(d,x,text):
    """What somebody gets by answering and by calling. A cue sent afterwards says that all of it has been looked at."""
    i=await cue(d,text); await d.send(type="seen"); await d.until(lambda v: not v["called"]); await x.send(type="answer",id=str(i),on=True); await x.send(type="call")
    await d.until(lambda v: answer(v,i)=="yes" and v["called"],2); r=(answer(d.view,i),d.view["called"]); await d.send(type="undo",id=str(i)); return r

async def main():
    d=await Seat().sit(S,{"as":"direct"},c); dora=await Seat().sit(P,{"user":"dora","password":"secret216","as":"read"}); rex=await Seat().sit(P,{"user":"rex","password":"secret216","as":"read"}); a=await Seat().sit(P,{"as":"read"},ann); b=await Seat().sit(P,{"as":"read"},ben)
    check("everybody has a place",all(x.said["type"]=="in" for x in (d,dora,rex,a,b)),[x.said for x in (d,dora,rex,a,b)])
    print("== on air with another program")
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=500:d=120","-c:a","libmp3lame","-content_type","audio/mpeg","-f","mp3",f"icecast://dora:secret216@{HOST}:8000/{NAME}"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    check("dora is on air",await asyncio.to_thread(wait,live,20)); await d.until(lambda v: v["host"]=="Dora")
    r=await tries(d,rex,"one"); check("another DJ who reads does not answer for her, and does not call",r==("",False),r)
    r=await tries(d,dora,"two"); check("she does",r==("yes",True),r)
    r=await tries(d,a,"three"); check("who signed in to the control panel may be her",r==("yes",True),r)
    v=[x.voice for x in (dora,rex,a,b)]; check("each page knows whether it can answer",v==[{"can":x,"studio":False} for x in (True,False,True,True)],v)
    p.kill(); p.wait(); await asyncio.to_thread(wait,lambda: not live(),20)
    print("== on air from the Studio"); stop=asyncio.Event()
    async def studio():
        async with websockets.connect(f"ws://{HOST}:8080{S}/studio/live",additional_headers={"Cookie":ann.ck},max_size=None) as ws:
            await ws.send(json.dumps({"type":"hello"})); await ws.recv()
            p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=120","-ac","2","-c:a","libopus","-f","webm","-cluster_time_limit","250","-flush_packets","1","-live","1","-",stdout=asyncio.subprocess.PIPE)
            while not stop.is_set() and (x:=await p.stdout.read(65536)): await ws.send(x)
            p.kill(); await ws.send(json.dumps({"type":"stop"})); await asyncio.sleep(.5)
    t=asyncio.create_task(studio()); check("ann is on air",await asyncio.to_thread(wait,live,20)); await d.until(lambda v: v["host"]=="ann")
    r=await tries(d,b,"four"); check("a colleague with the page open does not answer for her",r==("",False),r)
    r=await tries(d,rex,"five"); check("nor does a DJ",r==("",False),r)
    r=await tries(d,a,"six"); check("she does, from her phone too",r==("yes",True),r)
    v=[x.voice for x in (dora,rex,a,b)]; check("and the pages know that only her account can",v==[{"can":x,"studio":True} for x in (False,False,True,False)],v)
    stop.set(); await asyncio.wait_for(t,15)
    for x in (d,dora,rex,a,b): x.task.cancel(); await x.ws.close()
asyncio.run(main())
for u in c.get("/api/users"):
    if u["email"].endswith("@t216.example"): c.delete(f"/api/users/{u['id']}")
c.delete(f"/api/roles/{R}"); c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); done()
