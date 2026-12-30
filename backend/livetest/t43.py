"""The camera of the host in the live video. Here they are a film with a flash and a beep every two seconds: in the video that arrives at the platform the two must be together, although the sound takes seconds to go on air and the picture takes another way."""
from lib import *
import asyncio, array, math, threading, websockets
c=admin(); S="/api/stations/demo"; PORTS=(1961,1962)
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
subprocess.run(["espeak-ng","-v","en-us","-s","140","-w","talk.wav"," ".join(f"This is sentence number {i}, and I keep talking because the program needs to hear a voice that never says the same thing twice, like {w}." for i,w in enumerate("apples bridges candles donkeys elephants flowers gardens hammers islands jackets kettles lemons mirrors needles oceans pillows".split()))],check=True)
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","color=0x204060:s=640x360:r=30:d=90","-i","talk.wav","-f","lavfi","-i","sine=1000:d=90","-filter_complex","[0]drawbox=c=white:t=fill:enable='lt(mod(t,2),0.2)'[v];[1]apad,volume=0.5[a];[2]volume='2.5*lt(mod(t,2),0.2)':eval=frame[b];[a][b]amix=2:duration=shortest:normalize=0,atrim=0:90[s]","-map","[v]","-map","[s]","-c:v","libx264","-preset","ultrafast","-g","1","-c:a","pcm_s16le","film.mkv"],check=True)
take=lambda p: subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{p}/live/x","-c","copy",f"cam{p}.flv"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
st=c.get(S); st["enable_streamers"]=True; c.put(S,st); wait(lambda: c.get(S+"/overview")["status"]["running"])
r=[take(p) for p in PORTS]; time.sleep(1)
live=lambda p,q: c.post(S+"/lives",{"name":f"Cam {p}","platform":"custom","address":f"rtmp://openregia-ci-tool:{p}/live","key":"x","quality":q,"shape":"horizontal","is_enabled":True})
l1=live(PORTS[0],"720"); check("a live video",c.status==201,l1); l2=None

seen=[]; again=0; errors=[]
async def webm(ws,at,video,stop):
    p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-ss",str(at),"-i","film.mkv",*(["-c:v","libvpx","-deadline","realtime","-b:v","1M","-g","60"] if video else ["-vn"]),"-c:a","libopus","-b:a","128k","-f","webm","-live","1","-cluster_time_limit","100","-flush_packets","1","pipe:1",stdout=asyncio.subprocess.PIPE)
    try:
        while not stop.is_set() and (b:=await p.stdout.read(1<<15)): await ws.send(b)
    finally:
        if p.returncode is None: p.kill()
        await p.wait()
async def show():
    global again,l2
    ck={"Cookie":c.ck}; url=f"ws://{HOST}:8080/api/stations/demo/studio/"
    async with websockets.connect(url+"camera",additional_headers=ck) as early:
        await early.send(json.dumps({"type":"hello"})); m=json.loads(await early.recv()); check("not before going live",m["type"]=="error" and "camera" in m["message"],m)
    async with websockets.connect(url+"live",additional_headers=ck,max_size=None) as air:
        await air.send(json.dumps({"type":"hello"})); m=json.loads(await air.recv()); check("on air",m["type"]=="ready",m)
        end=asyncio.Event(); t0=time.time(); now=lambda: time.time()-t0; sound=asyncio.create_task(webm(air,0,False,end)); await asyncio.sleep(3)
        async with websockets.connect(url+"camera",additional_headers=ck,max_size=None) as cam:
            await cam.send(json.dumps({"type":"hello"})); job=None; stop=None
            async def start():
                nonlocal job,stop
                if job: stop.set(); await job
                stop=asyncio.Event(); at=round(now(),3); await cam.send(json.dumps({"type":"start","at":at})); job=asyncio.create_task(webm(cam,at,True,stop))
            await start(); await cam.send(json.dumps({"type":"show","on":True,"at":now()})); hidden=False
            while now()<54:
                try: m=json.loads(await asyncio.wait_for(cam.recv(),1))
                except asyncio.TimeoutError: m={}
                if m.get("type")=="again": again+=1; await start()
                if m.get("type")=="state": seen.append((round(now(),1),m["video"],m["found"],round(m["lag"],2),m["pictures"]))
                if now()>27 and l2 is None: l2=await asyncio.to_thread(live,PORTS[1],"480")
                if now()>44 and not hidden: hidden=True; await cam.send(json.dumps({"type":"show","on":False,"at":now()}))
            stop.set(); await job
        end.set(); await sound; await air.send(json.dumps({"type":"stop"}))
asyncio.run(show()); print("   ",seen[::4]," asked again:",again)
early=[x for x in seen if x[4]>0]; check("the camera is seen at once, before the voice is matched",early and early[0][0]<10,seen[:12])
ok1=[x for x in seen if x[2]]; check("picture and voice are matched, in a few seconds",ok1 and ok1[0][0]<14,seen[:12]); check("and stay so",all(0<x[3]<15 for x in ok1[1:]) and max(x[3] for x in ok1[1:])-min(x[3] for x in ok1[1:])<1.5 and sum(1 for x in seen if x[0]>ok1[0][0] and not x[2])==0,seen); check("a recording from the beginning for the second one",again>=1,again)
for l in (l1,l2): c.delete(f"{S}/lives/{l['id']}")
time.sleep(3)
for p in r: p.terminate(); p.wait(10)

def flashes(f):
    v=subprocess.run(["ffmpeg","-v","error","-i",f,"-vf","fps=30:start_time=0,scale=16:9","-pix_fmt","gray","-f","rawvideo","-"],capture_output=True).stdout; y=[sum(v[i:i+144])/144 for i in range(0,len(v)-143,144)]
    a=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",f,"-vn","-af","aresample=async=1:first_pts=0,highpass=950,highpass=950,lowpass=1050,lowpass=1050","-ac","1","-ar","6000","-f","s16le","-"],capture_output=True).stdout); e=[math.sqrt(sum(x*x for x in a[i:i+200])/200) for i in range(0,len(a)-199,200)]
    up=lambda s,t: [i/30 for i in range(1,len(s)) if s[i]>=t and s[i-1]<t and max(s[max(0,i-20):i])<t]
    return y,up(y,190),up(e,max(e)*.5)
for p,(name,least) in zip(PORTS,(("the first live",10),("the second one",5))):
    y,see,hear=flashes(f"cam{p}.flv"); d=[min((h-s for h in hear),key=abs) for s in see]; print("   ",name,len(see),"flashes,",len(hear),"beeps, beep minus flash:",[round(x,2) for x in d])
    good=[x for x in d if abs(x)<=.1]; check(f"{name}: the flashes are there",len(see)>=least,(see,hear))
    first=next((i for i,x in enumerate(d) if abs(x)<=.1),99); check("  together with their beeps, after the first ones at most",first<=4 and len(good)>=len(d)-first-1,d)
    after=[h for h in hear if see and h>see[-1]+1]; check("  hidden at the end, the covers are back",len(after)>=2,(see[-3:],hear[-6:]))
    if see: subprocess.run(["ffmpeg","-v","error","-y","-ss",str(see[len(see)//2]+1),"-i",f"cam{p}.flv","-frames:v","1",f"/tmp/cam{p}.png"])
done()
