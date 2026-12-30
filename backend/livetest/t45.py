"""Where the cameras go: two faces, cut out of one picture, each in its place in the horizontal and in the vertical video, then on the cover, then everywhere. The rest of the video stays as it was."""
from lib import *
import asyncio, struct, threading, websockets
c=admin(); S="/api/stations/demo"; PORTS={"horizontal":1972,"vertical":1973}
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
# The first face is white and the second one is black: there is nothing else like them in the picture of the station.
subprocess.run(["espeak-ng","-v","en-us","-s","150","-w","/tmp/two.wav","There are two of us in the studio today, and each one of us has a place in the video. First we are in two corners, then we go where the cover is, and in the end we take the whole picture for ourselves. That is all there is to say about it, so we keep talking until the test is over, and then we go home."],check=True)
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","color=black:s=1280x720:r=30:d=40,drawbox=w=636:h=720:color=white:t=fill","-i","/tmp/two.wav","-filter_complex","[1]apad[a]","-map","0:v","-map","[a]","-t","40","-c:v","libx264","-preset","ultrafast","-g","1","-c:a","pcm_s16le","/tmp/two.mkv"],check=True)
st=c.get(S); st["enable_streamers"]=True; st["branding"]["accent"]="#c03020"; c.put(S,st); c.put(S+"/video",{"page":True,"page_server":False}); wait(lambda: c.get(S+"/overview")["status"]["running"])
look=c.get("/api/public/demo/look"); check("the preview knows the look",look and look["on"] and {"wide","tall"}<=set(look["look"]["layouts"]) and look["branding"]["accent"]=="#c03020",look)

async def webm(ws,at,video,stop):
    p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-ss",str(at),"-i","/tmp/two.mkv",*(["-c:v","libvpx","-deadline","realtime","-b:v","1M","-g","60"] if video else ["-vn"]),"-c:a","libopus","-b:a","128k","-f","webm","-live","1","-cluster_time_limit","100","-flush_packets","1","pipe:1",stdout=asyncio.subprocess.PIPE)
    try:
        while not stop.is_set() and (b:=await p.stdout.read(1<<15)): await ws.send(b)
    finally:
        if p.returncode is None: p.kill()
        await p.wait()
A,B=[0,0,.496,1],[.504,0,.496,1]; again=0
STEPS=[(0,"free",[{"src":A,"wide":[.7,.05,.25,.25],"tall":[.05,.2,.4,.12]},{"src":B,"wide":[.7,.4,.25,.25],"tall":[.55,.2,.4,.12]}]),
       (8,"cover",[{"src":A,"wide":[0,0,1,.5],"tall":[0,0,1,.5]},{"src":B,"wide":[0,.5,1,.5],"tall":[0,.5,1,.5]}]),(16,"",[])]
async def show(long):
    global again
    ck={"Cookie":c.ck}; url=f"ws://{HOST}:8080/api/stations/demo/studio/"
    async with websockets.connect(url+"live",additional_headers=ck,max_size=None) as air:
        await air.send(json.dumps({"type":"hello"})); await air.recv(); end=asyncio.Event(); t0=time.time(); sound=asyncio.create_task(webm(air,0,False,end))
        async with websockets.connect(url+"camera",additional_headers=ck,max_size=None) as cam:
            now=lambda: round(time.time()-t0,3); stop=None; film=None
            async def begin():
                nonlocal stop,film
                if stop: stop.set(); await film
                stop=asyncio.Event(); at=now(); await cam.send(json.dumps({"type":"start","at":at})); film=asyncio.create_task(webm(cam,at,True,stop))
            async def listen(): # the browser begins a new recording when it is asked to
                global again
                async for m in cam:
                    if json.loads(m)["type"]=="again": again+=1; await begin()
            await cam.send(json.dumps({"type":"hello"})); await cam.send(json.dumps({"type":"show","on":False,"at":0,"spot":STEPS[0][1],"cuts":STEPS[0][2]})); await begin(); ear=asyncio.create_task(listen())
            await cam.send(json.dumps({"type":"show","on":True,"at":now(),"spot":"free","cuts":[{"src":[0,0,9,9],"wide":[-1,0,1,1],"tall":[0,0,1,1]}]*99})) # nonsense: it must not break anything
            for at,spot,cuts in STEPS:
                await asyncio.sleep(max(0,at-now())); await cam.send(json.dumps({"type":"show","on":True,"at":now(),"spot":spot,"cuts":cuts}))
            await asyncio.sleep(long-now()); ear.cancel(); end.set(); stop.set(); await film
        await sound; await air.send(json.dumps({"type":"stop"}))

lives={}; recs={}
for shape,port in PORTS.items():
    lives[shape]=c.post(S+"/lives",{"name":shape,"platform":"custom","address":f"rtmp://openregia-ci-tool:{port}/live","key":"x","quality":"720","shape":shape,"is_enabled":False})
    recs[shape]=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{port}/live/x","-c","copy",f"/tmp/two-{shape}.flv"])
time.sleep(1)
for x in lives.values(): c.put(f"{S}/lives/{x['id']}",{**x,"is_enabled":True})
turns=[]; go=threading.Event()
def device():
    con=http.client.HTTPConnection(HOST,8080,timeout=90); con.request("GET","/api/public/demo/stage?shape=wide"); r=con.getresponse(); kind=""
    try:
        while l:=r.readline().decode():
            if l.startswith("event: "): kind=l[7:].strip()
            elif l.startswith("data: ") and kind=="camera":
                k=http.client.HTTPConnection(HOST,8080,timeout=60); k.request("GET",f"/api/public/demo/camera?id={json.loads(l[6:])['id']}&from={int(time.time()*1000)-3000}"); f=k.getresponse()
                while len(h:=f.read(4))==4:
                    b=f.read(struct.unpack(">I",h)[0])
                    if b[:1]==b"S": turns[:]=json.loads(b[1:])["turns"]
                return
    except Exception: pass
threading.Thread(target=device,daemon=True).start(); time.sleep(12); asyncio.run(show(24)); time.sleep(12)
for x in lives.values(): c.put(f"{S}/lives/{x['id']}",{**x,"is_enabled":False})
time.sleep(2)
for r in recs.values(): r.terminate(); r.wait(10)

spots=[t.get("spot","") for t in turns if t["on"]]; check("the devices know where they go",spots==["","free","cover",""],turns); check("each face has its place",len(turns)>2 and len(turns[2].get("cuts",[]))==2 and turns[2]["cuts"][0]["wide"]==STEPS[0][2][0]["wide"],turns[2:3]); check("a new recording only when the size changes",1<=again<=3,again)
usual=look["look"]["layouts"]
for shape,(W,H) in {"horizontal":(320,180),"vertical":(180,320)}.items():
    v=subprocess.run(["ffmpeg","-v","error","-i",f"/tmp/two-{shape}.flv","-vf",f"fps=5:start_time=0,scale={W}:{H}","-pix_fmt","gray","-f","rawvideo","-"],capture_output=True).stdout; F=[v[i:i+W*H] for i in range(0,len(v)-W*H+1,W*H)]
    k="wide" if shape=="horizontal" else "tall"; cv=next(p for p in usual[k] if p["id"]=="cover"); full=(1280,720) if k=="wide" else (720,1280); cover=[cv["x"]/full[0],cv["y"]/full[1],cv["w"]/full[0],cv["h"]/full[1]]
    def mean(f,r): # the brightness inside of an area, away from its edges
        x0,x1,y0,y1=int((r[0]+r[2]*.15)*W),int((r[0]+r[2]*.85)*W),int((r[1]+r[3]*.15)*H),int((r[1]+r[3]*.85)*H); return sum(sum(f[y*W+x0:y*W+x1]) for y in range(y0,y1))/max(1,(x1-x0)*(y1-y0))
    into=lambda r: [cover[0]+r[0]*cover[2],cover[1]+r[1]*cover[3],r[2]*cover[2],r[3]*cover[3]]
    band=[0,0,1,1] if k=="wide" else [0,(cv["y"]+cv["h"]/2-202)/1280,1,405/1280]; half=lambda i: [band[0]+(.5*i)*band[2],band[1],band[2]*.5,band[3]]
    want={"free":[x[k] for x in STEPS[0][2]],"cover":[into(x[k]) for x in STEPS[1][2]],"everywhere":[half(0),half(1)]}
    seen={n:[i/5 for i,f in enumerate(F) if mean(f,r[0])>235 and mean(f,r[1])<30] for n,r in want.items()}
    seen["free"]=[t for t in seen["free"] if t not in seen["cover"]+seen["everywhere"]] # the large picture covers those places too
    for n,x in seen.items(): check(f"{shape}: {n}",len(x)/5>6,(len(x)/5,x[:3])); print("   ",shape,n,"for",len(x)/5,"s, from",x[:1])
    if all(seen.values()):
        check(f"{shape}: one after the other",seen["free"][0]<seen["cover"][0]<seen["everywhere"][0] and seen["free"][-1]<=seen["cover"][0]+1 and seen["cover"][-1]<=seen["everywhere"][0]+1,{n:(x[0],x[-1]) for n,x in seen.items()})
        # around them there is the video of always: the same before, during and after
        before=F[int(seen["free"][0]*5)-10]; during=F[int((seen["free"][0]+4)*5)]; name=next(p for p in usual[k] if p["id"]=="station"); r=[name["x"]/full[0],name["y"]/full[1],name["w"]/full[0],name["h"]/full[1]]; check(f"{shape}: the rest of the video is still there",abs(mean(before,r)-mean(during,r))<6,(mean(before,r),mean(during,r)))
        after=F[min(len(F)-1,int((seen["everywhere"][-1]+2)*5))]; check(f"{shape}: then nothing of them is left",all(abs(mean(after,x)-mean(before,x))<25 for x in want["free"]),[(mean(after,x),mean(before,x)) for x in want["free"]])
for x in lives.values(): c.delete(f"{S}/lives/{x['id']}")
c.put(S+"/video",{"page":False}); done()
