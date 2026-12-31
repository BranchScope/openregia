"""A DJ on the air from a phone, over a line that drops: what listeners hear, and that the recording has no holes."""
import array, asyncio, json, math, random, struct
import websockets
from lib import *
a=admin(); S="/api/stations/demo"; P="/api/public/demo"; LIVE=f"ws://{HOST}:8080{P}/studio/live"; PIECE=.25
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
for x in a.get(S+"/streamers"):
    if x["username"] in ("phone-dj","other-dj"): a.delete(f"{S}/streamers/{x['id']}")
for u in ("phone-dj","other-dj"): a.post(S+"/streamers",{"username":u,"password":"phone-1-you","display_name":u[:-3].title(),"is_active":True},want=201)
DJ={"user":"phone-dj","password":"phone-1-you"}
st=a.get(S); keep=st["broadcast"].get("record_streams"); st["enable_streamers"]=True; st["broadcast"]["record_streams"]=True; a.put(S,st); wait(lambda: a.get(S+"/overview")["status"]["running"])
# every second of the show has a note of its own: 500 Hz, 520, 540…
def film(name,at,secs):
    subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='0.4*sin(2*PI*(500+20*floor(t+{at}))*(t-floor(t)))':s=48000:d={secs}","-c:a","libopus","-b:a","96k","-f","webm","-cluster_time_limit","200",name],check=True); return open(name,"rb").read()
def cut(b,secs): # as a recorder of a browser gives them
    n=max(1,int(secs/PIECE)); k=len(b)//n+1; return [b[i:i+k] for i in range(0,len(b),k)]
def notes(f,first=0):
    d=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",f,"-ac","1","-ar","8000","-f","s16le","-"],capture_output=True).stdout); out=[]
    for i in range(0,len(d)-1999,2000): # four times a second
        w=d[i:i+2000]; e=math.sqrt(sum(x*x for x in w)/2000); z=sum(1 for x,y in zip(w,w[1:]) if (x<0)!=(y<0)); out.append(round((z/2/.25-500)/20) if e>1500 else -1)
    return out
class Phone:
    def __init__(s,line,pieces,held=4,dj=DJ): s.line,s.held,s.dj=line,held,dj; s.p=pieces; s.have=0; s.sent=0; s.t0=None; s.said=[]; s.ws=None; s.stopped=False
    def made(s): return len(s.p) if s.stopped else min(len(s.p),int((time.time()-s.t0)/PIECE)) if s.t0 else 0
    async def on(s,**more):
        s.ws=await websockets.connect(LIVE,max_size=1<<24); await s.ws.send(json.dumps({"type":"hello",**s.dj,"line":s.line,"held":s.held,**more}))
        m=json.loads(await asyncio.wait_for(s.ws.recv(),10)); s.said.append(m)
        if m["type"]=="go": s.sent=s.have=m["have"]; s.t0=s.t0 or time.time(); s.task=asyncio.create_task(s.pump()); s.ear=asyncio.create_task(s.hear())
        return m
    async def hear(s):
        try:
            async for x in s.ws:
                m=json.loads(x); s.said.append(m)
                if m["type"]=="state": s.have=max(s.have,m["have"]); s.air=m["air"]
        except websockets.ConnectionClosed: pass
    async def pump(s):
        try:
            while True:
                while s.sent<s.made():
                    b,g=s.p[s.sent]; await s.ws.send(struct.pack(">IB",s.sent+1,1 if b else 0)+g); s.sent+=1
                await asyncio.sleep(.05)
        except websockets.ConnectionClosed: pass
    async def off(s): s.task.cancel(); s.ear.cancel(); s.ws.transport.abort(); await asyncio.sleep(.01)
    async def stop(s):
        if not s.stopped: s.stopped=True; s.p=s.p[:s.sent]
        await s.ws.send(json.dumps({"type":"stop","total":len(s.p)}))
ident=lambda: "".join(random.choice("abcdef0123456789") for _ in range(24))
rows=lambda: [r for r in a.get(S+"/broadcasts")["rows"] if (r.get("streamer") or {}).get("username")=="phone-dj"]
def recording(r,f="rec.mp3"):
    b=a.get(f"{S}/broadcasts/{r['id']}/audio"); open(f,"wb").write(b if isinstance(b,bytes) else b""); return f
def ear(secs,f): return subprocess.Popen(["ffmpeg","-v","error","-y","-t",str(secs),"-i",f"http://{HOST}:8080/listen/demo/radio.mp3","-c","copy",f])
live=lambda: a.get(S+"/overview").get("live") or {}
steps=lambda n: [x for i,x in enumerate(n) if x>=0 and (i==0 or n[i-1]!=x)]
def whole(n,last): # every note, in order, from the first to the last
    s=[x for x in steps(n)]; miss=[k for k in range(last) if k not in s]; return not miss and s==sorted(s),(miss,s[:80])

async def main():
    print("== short drops: nobody hears them")
    f=film("a.webm",0,70); ph=Phone(ident(),[(i==0,x) for i,x in enumerate(cut(f,70))]); n0=len(rows())
    m=await ph.on(); check("the show begins",m["type"]=="go" and m["have"]==0 and not m["fresh"],m)
    ok1=await asyncio.to_thread(wait,live,15,.2); check("on the air after the reserve",ok1 and 3<time.time()-ph.t0<8,round(time.time()-ph.t0,1))
    await asyncio.sleep(2); h=ear(28,"air.mp3"); await asyncio.sleep(4); await ph.ws.send(json.dumps({"type":"title","artist":"Phone","title":"From the train"})); await asyncio.sleep(1)
    check("the title arrives",live().get("title")=="Phone - From the train",live())
    for gap in (3,2.5): await ph.off(); await asyncio.sleep(gap); m=await ph.on(); await asyncio.sleep(6)
    check("it goes on from the piece that is missing",m["have"]>40 and not m["fresh"],m); await asyncio.to_thread(h.wait)
    n=notes("air.mp3"); n=n[next((i for i in range(len(n)-3) if n[i]>=0 and n[i]==n[i+1]==n[i+2]),0):]; s=steps(n); check("listeners heard no hole",len(s)>19 and s==list(range(s[0],s[0]+len(s))) and n.count(-1)<=2,n)
    print("== a long one: the music comes back, then the DJ")
    await ph.off(); t0=time.time(); r=await asyncio.to_thread(wait,lambda: not live(),20,.2); check("the music comes back when the reserve is over",r and 2.5<time.time()-t0<10,round(time.time()-t0,1)); await asyncio.sleep(5)
    m=await ph.on(); r=await asyncio.to_thread(wait,live,15,.2); check("and the show goes on",bool(r)); await asyncio.sleep(4); await ph.stop(); total=len(ph.p); secs=int(total*PIECE)
    r=await asyncio.to_thread(wait,lambda: ph.have>=total and not live(),25,.2); check("it ends when everything has been heard",r,(ph.have,total)); await ph.off()
    r=await asyncio.to_thread(wait,lambda: [x for x in rows()[:len(rows())-n0] if x["recording_path"]],40); check("one show, one recording",len(rows())-n0==1 and r,rows()[:3])
    if r: n=notes(recording(r[0])); g,why=whole(n,secs-1); check("without holes",g and abs(len(n)/4-secs)<2,(secs,len(n)/4,why))
    print("== the page is closed: what is missing arrives later")
    f=film("b.webm",0,20); f2=film("b2.webm",20,20); one=cut(f,20); two=cut(f2,20); ph=Phone(ident(),[(i==0,x) for i,x in enumerate(one)]+[(i==0,x) for i,x in enumerate(two)]); n0=len(rows())
    await ph.on(); await asyncio.sleep(25); check("a new recording in the middle",not [x for x in ph.said if x["type"] in ("error","fresh")],ph.said[-3:]); await ph.off(); had=ph.have; await asyncio.sleep(1)
    o=Phone(ident(),[(i==0,x) for i,x in enumerate(one)]); await o.on(); r=await asyncio.to_thread(wait,live,20,.2); check("the page opened again begins another show",bool(r) and live()["session_id"]!=rows()[-1]["id"],live())
    ph.stopped=True; m=await ph.on(late=True); check("what is left of the first goes on",m["type"]=="go" and m["have"]>=had,m); await ph.stop(); r=await asyncio.to_thread(wait,lambda: ph.have>=len(ph.p),10,.2); check("and arrives",r,(ph.have,len(ph.p))); check("the show on the air does not care",bool(live()))
    await asyncio.sleep(5); await o.stop(); await asyncio.to_thread(wait,lambda: not live(),20,.2); r=await asyncio.to_thread(wait,lambda: (x:=sorted(rows()[:len(rows())-n0],key=lambda r:r["id"])) and len(x)==2 and all(y["recording_path"] for y in x) and x,60)
    check("two recordings",bool(r),rows()[:3])
    if r: n=notes(recording(r[0])); g,why=whole(n,39); check("the first one is whole",g and abs(len(n)/4-40)<2,(len(n)/4,why))
    await ph.off(); await o.off(); await asyncio.sleep(3); m=await ph.on(late=True); check("it can be forgotten",m["type"]=="gone",m)
    print("== the server starts again during the show")
    f=film("c.webm",0,100); ph=Phone(ident(),[(i==0,x) for i,x in enumerate(cut(f,100))]); n0=len(rows()); await ph.on(); await asyncio.to_thread(wait,live,20,.2); await asyncio.sleep(3)
    byhand=os.environ.get("RESTART") # somebody outside restarts the whole server when they see this file; otherwise only its audio engine
    if byhand:
        open("/tmp/now","w").close()
        for _ in range(100):
            try: await asyncio.to_thread(C().get,"/api/status"); await asyncio.sleep(.2)
            except Exception: break
    else: await asyncio.to_thread(a.post,S+"/restart")
    await asyncio.sleep(1); m=None
    for _ in range(60):
        try: await ph.off()
        except Exception: pass
        try: m=await ph.on(); break
        except Exception: await asyncio.sleep(1)
    check("it knows what it has",m and m["type"]=="go" and m["have"]>20 and m["fresh"]==bool(byhand),m)
    k=ph.made(); f2=film("c2.webm",0,60); ph.p=ph.p[:k]+[(i==0,x) for i,x in enumerate(cut(f2,60))] # the browser begins to record again
    r=await asyncio.to_thread(wait,live,40,.2); check("on the air again",bool(r),ph.said[-3:]); await asyncio.sleep(6); await ph.stop(); total=len(ph.p); await asyncio.to_thread(wait,lambda: ph.have>=total and not live(),25,.2); await ph.off()
    r=await asyncio.to_thread(wait,lambda: [x for x in rows()[:len(rows())-n0] if x["recording_path"]],60); check("still one show",len(rows())-n0==1 and r,rows()[:2])
    if r: n=notes(recording(r[0])); first=int(k*PIECE); s=steps(n); check("with what was said meanwhile",all(x in s for x in range(first-1)) and abs(len(n)/4-total*PIECE)<2,(first,total*PIECE,len(n)/4,s[:60]))
    print("== who is not wanted")
    o=Phone("../../../etc/passwd-and-more",[]); m=await o.on(); check("a bad name is refused",m["type"]=="error",m)
    x=ident(); o=Phone(x,[(True,cut(film("d.webm",0,30),30)[0])]); await o.on(); await asyncio.sleep(1); t=Phone(x,[],dj={**DJ,"user":"other-dj"}); m=await t.on(); check("the show of another DJ is theirs",m["type"]=="error",m); await o.stop(); await asyncio.sleep(1); await o.off()
    ph=Phone(ident(),[(i==0,x) for i,x in enumerate(cut(film("e.webm",0,30),30))]); await ph.on(); await asyncio.to_thread(wait,live,15,.2); a.post(S+"/kick-dj"); await asyncio.sleep(3); check("who is sent away does not come back by themselves",not live() and any(x["type"]=="state" and x["ended"] for x in ph.said),(a.status,ph.said[-2:])); await ph.stop(); await asyncio.sleep(1); await ph.off()
asyncio.run(main())
for x in a.get(S+"/streamers"):
    if x["username"] in ("phone-dj","other-dj"): a.delete(f"{S}/streamers/{x['id']}")
st=a.get(S); st["broadcast"]["record_streams"]=keep; a.put(S,st)
done()
