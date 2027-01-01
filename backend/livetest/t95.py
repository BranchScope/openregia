"""A DJ on a line that drops, while each voice is recorded on its own: the voices go on to the end of the show.
   t95.py restart: OpenRegia starts again in the middle, by docker restart when /tmp/t95.go is there. The voices and the video have both halves.
   t95.py twice: without the reserve, and the same DJ tries to go on air from a second page."""
import asyncio, io, os, random, re, struct, urllib.request, zipfile
import websockets
from lib import *
a=admin(); S="/api/stations/demo"; P="/api/public/demo"; W=f"ws://{HOST}:8080{P}"; PIECE=.25; RE="restart" in sys.argv; SECS=70 if RE else 28
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
for x in a.get(S+"/streamers"):
    if x["username"]=="t95": a.delete(f"{S}/streamers/{x['id']}")
a.post(S+"/streamers",{"username":"t95","password":"sample-t95","display_name":"Ada","is_active":True},want=201); ME={"user":"t95","password":"sample-t95"}
st=a.get(S); was=dict(st["broadcast"]); st["broadcast"].update(record_streams=True,record_voices=True); a.put(S,{"enable_streamers":True,"broadcast":st["broadcast"]}); a.put(S+"/video",{"keep_shows":RE,"show_quality":"360"}); wait(lambda: a.get(S+"/overview")["status"]["running"])
def ff(*x): subprocess.run(["ffmpeg","-v","error","-y",*x],check=True)
ff("-f","lavfi","-i","sine=440:d=60","-c:a","libopus","-b:a","64k","-page_duration","20000","mic.ogg")
def desk(secs):
    ff("-f","lavfi","-i",f"anoisesrc=a=.2:d={secs}","-c:a","libopus","-b:a","96k","-f","webm","-cluster_time_limit","200","desk.webm"); b=open("desk.webm","rb").read(); k=len(b)//int(secs/PIECE)+1; return [b[i:i+k] for i in range(0,len(b),k)]
pieces=desk(SECS); begins={0}
async def hear(w,kind,t=15):
    async with asyncio.timeout(t):
        while True:
            m=json.loads(await w.recv())
            if m["type"]==kind: return m
async def listen(l): # what nobody reads stops the rest
    try:
        async for _ in l: pass
    except websockets.ConnectionClosed: pass
ears=[]
def alive():
    try: return urllib.request.urlopen(f"http://{HOST}:8080/healthz",timeout=3).status==200
    except Exception: return False
async def main():
    async def sit():
        w=await websockets.connect(W+"/studio/room",origin=f"http://{HOST}:8080",close_timeout=1); await w.send(json.dumps({"type":"hello",**ME})); room=await hear(w,"room"); check("each voice is kept",room.get("voices") and room.get("hall"),room)
        p=await asyncio.create_subprocess_exec("/app/caller","talk","mic.ogg",stdin=asyncio.subprocess.PIPE,stdout=asyncio.subprocess.PIPE); sdp=json.loads(await p.stdout.readline())
        await w.send(json.dumps({"type":"line","data":{"sdp":sdp,"layout":{"mic":re.search(r"a=mid:(\S+)",sdp)[1]}}})); m=await hear(w,"line"); p.stdin.write(json.dumps(m["data"]["sdp"]).encode()+b"\n"); await p.stdin.drain(); check("the microphone is connected",(await asyncio.wait_for(p.stdout.readline(),20)).strip()==b"up"); p.stdin.write(b'"go"\n'); await p.stdin.drain(); return w,p
    w,p=await sit()
    if "twice" in sys.argv:
        t0=time.time(); l=await websockets.connect(W+"/studio/live",max_size=1<<24,close_timeout=1); await l.send(json.dumps({"type":"hello",**ME}))
        for n,b in enumerate(pieces):
            await asyncio.sleep(max(0,t0+n*PIECE-time.time())); await l.send(b)
            if n==50: x=await websockets.connect(W+"/studio/live",close_timeout=1); await x.send(json.dumps({"type":"hello",**ME})); m=await hear(x,"error"); print("     the second page:",m["message"]); await x.close()
        await l.send(json.dumps({"type":"stop"})); await asyncio.sleep(6); p.stdin.close(); await w.close(); await l.close(); return
    line="".join(random.choice("abcdef0123456789") for _ in range(24)); t0=time.time(); n=0
    async def on():
        l=await websockets.connect(W+"/studio/live",max_size=1<<24,close_timeout=1); await l.send(json.dumps({"type":"hello",**ME,"line":line,"held":3})); m=await hear(l,"go"); ears.append(asyncio.create_task(listen(l))); return l,m
    l,m=await on()
    for stop in (36,140 if RE else 70,None):
        while n<(stop or len(pieces)):
            if time.time()-t0<n*PIECE: await asyncio.sleep(.05); continue
            await l.send(struct.pack(">IB",n+1,1 if n in begins else 0)+pieces[n]); n+=1
        if stop:
            if RE and n>100:
                open("/tmp/t95.go","w").close()
                while (await asyncio.to_thread(alive)): await asyncio.sleep(.1)
                while not (await asyncio.to_thread(alive)): await asyncio.sleep(.5)
                os.remove("/tmp/t95.go"); p.kill(); w,p=await sit(); t0+=8
            else: l.transport.abort(); await asyncio.sleep(1)
            l,m=await on(); n=m["have"]
            if m["fresh"]: pieces[n:]=desk(SECS-n*PIECE); begins.add(n)
            print("     dropped and back after",round(time.time()-t0),"s")
    await l.send(json.dumps({"type":"stop","total":len(pieces)})); await asyncio.sleep(6); p.stdin.close(); await w.close(); await l.close()
asyncio.run(main())
rows=lambda: [r for r in a.get(S+"/broadcasts")["rows"] if (r.get("streamer") or {}).get("username")=="t95"]
r=wait(lambda: next((x for x in rows() if x["ended_at"] and x["recording_path"] and x["voices_path"]),None),60); check("the show is recorded, and its voices too",r,rows())
if r:
    def long(b): open("v","wb").write(b); return float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0","v"],capture_output=True,text=True).stdout.strip() or 0)
    z=zipfile.ZipFile(io.BytesIO(a.get(f"{S}/broadcasts/{r['id']}/voices"))); d=[(x,round(long(z.read(x)),1)) for x in z.namelist()]; print("    ",d); check("the voice lasts as long as the show",max(x[1] for x in d)>SECS-2,d); check("both halves are there",len(d)==(2 if RE else 1),d)
    d=long(a.get(f"{S}/broadcasts/{r['id']}/audio")); check("the recording too",d>SECS-2,d)
    if RE:
        k=wait(lambda: next(x for x in rows() if x["id"]==r["id"])["video_path"],60); check("there is the video",k)
        if k: d=long(a.get(f"{S}/broadcasts/{r['id']}/video")); check("with both halves",d>SECS-15,d)
        a.put(S+"/video",{"keep_shows":False})
a.put(S,{"broadcast":was}); a.delete(f"{S}/streamers/{next(x['id'] for x in a.get(S+'/streamers') if x['username']=='t95')}"); done()
