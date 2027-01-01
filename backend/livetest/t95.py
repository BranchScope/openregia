"""A DJ on a line that drops, while each voice is recorded on its own: the voices go on to the end of the show."""
import asyncio, io, random, re, struct, zipfile
import websockets
from lib import *
a=admin(); S="/api/stations/demo"; P="/api/public/demo"; W=f"ws://{HOST}:8080{P}"; PIECE=.25; SECS=28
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
st=a.get(S); was=dict(st["broadcast"]); st["broadcast"].update(record_streams=True,record_voices=True); a.put(S,{"enable_streamers":True,"broadcast":st["broadcast"]}); wait(lambda: a.get(S+"/overview")["status"]["running"])
def ff(*x): subprocess.run(["ffmpeg","-v","error","-y",*x],check=True)
ff("-f","lavfi","-i","sine=440:d=60","-c:a","libopus","-b:a","64k","-page_duration","20000","mic.ogg"); ff("-f","lavfi","-i",f"anoisesrc=a=.2:d={SECS}","-c:a","libopus","-b:a","96k","-f","webm","-cluster_time_limit","200","desk.webm")
b=open("desk.webm","rb").read(); k=len(b)//int(SECS/PIECE)+1; pieces=[b[i:i+k] for i in range(0,len(b),k)]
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
async def main():
    w=await websockets.connect(W+"/studio/room",origin=f"http://{HOST}:8080",close_timeout=1); await w.send(json.dumps({"type":"hello",**ME})); room=await hear(w,"room"); check("each voice is kept",room.get("voices") and room.get("hall"),room)
    p=await asyncio.create_subprocess_exec("/app/caller","talk","mic.ogg",stdin=asyncio.subprocess.PIPE,stdout=asyncio.subprocess.PIPE); sdp=json.loads(await p.stdout.readline())
    await w.send(json.dumps({"type":"line","data":{"sdp":sdp,"layout":{"mic":re.search(r"a=mid:(\S+)",sdp)[1]}}})); m=await hear(w,"line"); p.stdin.write(json.dumps(m["data"]["sdp"]).encode()+b"\n"); await p.stdin.drain(); check("the microphone is connected",(await asyncio.wait_for(p.stdout.readline(),20)).strip()==b"up"); p.stdin.write(b'"go"\n'); await p.stdin.drain()
    line="".join(random.choice("abcdef0123456789") for _ in range(24)); t0=time.time(); n=0
    async def on():
        l=await websockets.connect(W+"/studio/live",max_size=1<<24,close_timeout=1); await l.send(json.dumps({"type":"hello",**ME,"line":line,"held":3})); m=await hear(l,"go"); ears.append(asyncio.create_task(listen(l))); return l,m
    l,m=await on()
    for stop in (36,70,len(pieces)):
        while n<stop:
            if time.time()-t0<n*PIECE: await asyncio.sleep(.05); continue
            await l.send(struct.pack(">IB",n+1,1 if n==0 else 0)+pieces[n]); n+=1
        if stop<len(pieces): l.transport.abort(); await asyncio.sleep(1); l,m=await on(); n=m["have"]; print("     dropped and back after",round(time.time()-t0),"s")
    await l.send(json.dumps({"type":"stop","total":len(pieces)})); await asyncio.sleep(6); p.stdin.close(); await w.close(); await l.close()
asyncio.run(main())
rows=lambda: [r for r in a.get(S+"/broadcasts")["rows"] if (r.get("streamer") or {}).get("username")=="t95"]
r=wait(lambda: next((x for x in rows() if x["ended_at"] and x["recording_path"] and x["voices_path"]),None),60); check("the show is recorded, and its voices too",r,rows())
if r:
    z=zipfile.ZipFile(io.BytesIO(a.get(f"{S}/broadcasts/{r['id']}/voices"))); print("    ",z.namelist()); open("v","wb").write(z.read(z.namelist()[0])); d=float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0","v"],capture_output=True,text=True).stdout or 0); check("the voice lasts as long as the show",d>SECS-2,d)
a.put(S,{"broadcast":was}); a.delete(f"{S}/streamers/{next(x['id'] for x in a.get(S+'/streamers') if x['username']=='t95')}"); done()
