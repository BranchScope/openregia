"""A few words live, over a track: the camera is seen from the first to the last, on the platforms and on the devices that draw the video by themselves. Then the track goes on from where it was, unless somebody wants a new one."""
from lib import *
import array, asyncio, struct, threading, uuid, websockets
c=admin(); S="/api/stations/demo"; PORT=1971
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
# The track says how far it is with its pitch: 400 Hz at the beginning, 4 Hz more every second. In the studio there are a voice and a white wall.
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","aevalsrc='0.3*sin(2*PI*(400*t+2*t*t))':d=170:s=44100","-metadata","title=Rising","-metadata","artist=T44","-b:a","192k","/tmp/rising.mp3"],check=True)
subprocess.run(["espeak-ng","-v","en-us","-s","150","-w","/tmp/word.wav","Hello, this is just a word from the studio, and then the music goes on from where it was. It takes a few seconds, no more than that."],check=True)
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","color=white:s=640x360:r=30:d=30","-i","/tmp/word.wav","-filter_complex","[1]apad[a]","-map","0:v","-map","[a]","-t","30","-c:v","libx264","-preset","ultrafast","-g","1","-c:a","pcm_s16le","/tmp/word.mkv"],check=True)
b=open("/tmp/rising.mp3","rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"rising.mp3","dir":""}),raw=b)
m=wait(lambda: next((m for m in (c.get(S+"/media?q=Rising") or {}).get("files",[]) if m["title"]=="Rising"),None),40); check("the track",m,m)
st=c.get(S); st["enable_streamers"]=True; st["broadcast"]["after_live"]=""; c.put(S,st); c.put(S+"/video",{"page":True,"page_server":False}); wait(lambda: c.get(S+"/overview")["status"]["running"])
np=lambda: c.get("/api/public/demo/nowplaying"); now=lambda: (np().get("now") or {})

class Device: # a phone that draws the video: it follows the events, and downloads the camera when there is one
    def __init__(s):
        s.film=[]; s.scripts=[]; s.ids=[]; s.con=http.client.HTTPConnection(HOST,8080,timeout=90); s.con.request("GET","/api/public/demo/stage?shape=tall",headers={"Accept":"text/event-stream"}); s.r=s.con.getresponse(); threading.Thread(target=s.run,daemon=True).start()
    def run(s):
        kind=""
        try:
            while l:=s.r.readline().decode():
                if l.startswith("event: "): kind=l[7:].strip()
                elif l.startswith("data: ") and kind=="camera": s.ids.append(json.loads(l[6:])["id"]); threading.Thread(target=s.watch,args=(s.ids[-1],),daemon=True).start()
        except Exception: pass
    def watch(s,i):
        k=http.client.HTTPConnection(HOST,8080,timeout=60); k.request("GET",f"/api/public/demo/camera?id={i}&from={int(time.time()*1000)-3000}"); r=k.getresponse(); s.code=r.status
        while len(h:=r.read(4))==4:
            b=r.read(struct.unpack(">I",h)[0]); t=time.time()
            if b[:1]==b"S": s.scripts.append((t,json.loads(b[1:])))
            else: s.film.append((t,b[:1].decode(),struct.unpack(">d",b[1:9])[0],b[9:]))
        s.end=time.time()

async def webm(ws,at,video,stop):
    p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-ss",str(at),"-i","/tmp/word.mkv",*(["-c:v","libvpx","-deadline","realtime","-b:v","1M","-g","60"] if video else ["-vn"]),"-c:a","libopus","-b:a","128k","-f","webm","-live","1","-cluster_time_limit","100","-flush_packets","1","pipe:1",stdout=asyncio.subprocess.PIPE)
    try:
        while not stop.is_set() and (b:=await p.stdout.read(1<<15)): await ws.send(b)
    finally:
        if p.returncode is None: p.kill()
        await p.wait()
async def word(long,after=None,camera=True,change=None):
    ck={"Cookie":c.ck}; url=f"ws://{HOST}:8080/api/stations/demo/studio/"; said=None
    async with websockets.connect(url+"live",additional_headers=ck,max_size=None) as air:
        await air.send(json.dumps({"type":"hello",**({"after":after} if after else {})})); r=json.loads(await air.recv()); end=asyncio.Event(); t0=time.time(); sound=asyncio.create_task(webm(air,0,False,end))
        if camera:
            async with websockets.connect(url+"camera",additional_headers=ck,max_size=None) as cam:
                await cam.send(json.dumps({"type":"hello"})); at=round(time.time()-t0,3); await cam.send(json.dumps({"type":"start","at":at})); film=asyncio.create_task(webm(cam,at,True,end)); await cam.send(json.dumps({"type":"show","on":True,"at":at}))
                await asyncio.sleep(long-(time.time()-t0)); end.set(); await film
        else:
            await asyncio.sleep(long/2)
            if change: await air.send(json.dumps({"type":"after","after":change})); said=json.loads(await asyncio.wait_for(air.recv(),3))
            await asyncio.sleep(long/2); end.set()
        await sound; await air.send(json.dumps({"type":"stop"}))
        return r,said,t0,time.time()

class Ear: # what a listener hears, with its pitch
    def __init__(s): s.p=subprocess.Popen(["ffmpeg","-v","error","-y","-i",f"http://{HOST}:8080/listen/demo/radio.mp3","-ac","1","-ar","8000","-f","s16le","/tmp/ear.raw"])
    def stop(s):
        s.p.terminate(); s.p.wait(); v=array.array("h",open("/tmp/ear.raw","rb").read()[:-1 if os.path.getsize("/tmp/ear.raw")%2 else None]); out=[]
        for i in range(0,len(v)-2000,2000):
            w=v[i:i+2000]; up=[k for k in range(1,2000) if w[k-1]<0<=w[k]]; gaps=[y-x for x,y in zip(up,up[1:])]
            pure=max(map(abs,w))>1500 and gaps and max(gaps)-min(gaps)<=2; out.append((i/8000,((len(up)-1)*8000/(up[-1]-up[0])-400)/4 if pure else None)) # seconds of the track
        return out
def play(): c.post(f"{S}/media/{m['id']}/queue?when=now"); return wait(lambda: now().get("title")=="Rising",30)

print("== a word of six seconds, with the camera")
l=c.post(S+"/lives",{"name":"Word","platform":"custom","address":f"rtmp://openregia-ci-tool:{PORT}/live","key":"x","quality":"720","shape":"horizontal","is_enabled":False}); check("a live video",c.status==201,l)
r=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{PORT}/live/x","-c","copy","/tmp/word.flv"]); time.sleep(1)
check("playing",play()); was=now(); c.put(f"{S}/lives/{l['id']}",{**l,"is_enabled":True}); d=Device(); ear=Ear(); time.sleep(20)
hello,_,on,off=asyncio.run(word(6)); long=off-on; check("on air",hello["type"]=="ready" and hello["after"]=="resume",hello); print("    live for",round(long,1),"s"); back=wait(lambda: now().get("title")=="Rising",15); time.sleep(12); is_=now(); song=ear.stop()
c.put(f"{S}/lives/{l['id']}",{**l,"is_enabled":False}); time.sleep(2); r.terminate(); r.wait(10)
K=[x for x in song if x[1] is not None and 0<=x[1]<175]; gap=max(range(1,len(K)),key=lambda i: K[i][0]-K[i-1][0]); a,z=K[gap-1],K[gap]; print("    the track stopped at",round(a[1],1),"s and went on from",round(z[1],1),"s after",round(z[0]-a[0],1),"s")
check("the track goes on from where it was",z[0]-a[0]>long-2.5 and -2.5<z[1]-a[1]<4,(a,z)); check("and does not stop again",all(y[0]-x[0]<1 for x,y in zip(K[gap:],K[gap+1:])),K[gap:gap+20])
import datetime as D
p=lambda x: D.datetime.fromisoformat(x["started_at"].replace("Z","+00:00")).timestamp(); check("the page knows it: same track, with the pause taken away",back and is_.get("title")=="Rising" and long-3<p(is_)-p(was)<long+5,(was,is_)); h=[x for x in c.get(f"{S}/reports/timeline?from={D.date.today()-D.timedelta(1)}&to={D.date.today()+D.timedelta(1)}")["rows"] if x.get("title")=="Rising"]; check("once in the history",len(h)==1,h)
check("the live show does not count for the track",bool(h) and p(h[0])-p(was)>long-3,(h[0]["started_at"],was["started_at"]))
v=subprocess.run(["ffmpeg","-v","error","-i","/tmp/word.flv","-vf","fps=10:start_time=0,scale=16:9","-pix_fmt","gray","-f","rawvideo","-"],capture_output=True).stdout; white=[sum(y>225 for y in v[i:i+144])>100 for i in range(0,len(v)-143,144)]; seen=sum(white)/10; check("on the platform the camera is seen for the whole time",long-1<seen<long+1.5,(seen,len(white)/10)); print("    seen for",seen,"s on the platform")
check("a device was told, once",len(d.ids)==1,d.ids); check("the camera reached it",d.film and [x[1] for x in d.film[:2]]==["C","K"],[x[:3] for x in d.film[:4]]); pics=[x for x in d.film if x[1] in "KP"]; s=d.scripts[-1][1]; zero=next(((t,x["zero"]) for t,x in d.scripts if x["zero"]),None)
if pics and zero:
    turn=next(x["at"] for x in s["turns"] if x["on"]); shown=[x for x in pics if turn<=x[2]<s["over"]]; print("    pictures",len(pics),"to be shown",len(shown),"script",s,"first after",round(pics[0][0]-on,1),"s, clock known after",round(zero[0]-on,1),"s")
    check("whole, at 30 pictures per second",len(shown)>(s["over"]-turn)*30*.85 and s["over"]-turn>long-1.5,(len(shown),s)); check("in order",all(y[2]>x[2] for x,y in zip(pics,pics[1:]))); check("each second can be the first one",all(y[2]-x[2]<1.3 for x,y in zip([q for q in pics if q[1]=="K"],[q for q in pics if q[1]=="K"][1:])))
    start=s["zero"]/1000+turn; check("before its sound is heard",zero[0]<start+2.5 and pics[0][0]<start+2.5,(zero[0]-start,pics[0][0]-start)); check("the moments are right",abs(start-on)<4,start-on); size=sum(len(x[3]) for x in pics)*8/1000/max(1,pics[-1][2]-pics[0][2]); check("not heavier than it says",size<2300,size)
else: check("the camera has a clock",False,d.scripts)
check("then it ends",wait(lambda: hasattr(d,"end"),15))

print("== a new track afterwards")
play(); time.sleep(5); hello,_,on,off=asyncio.run(word(6,"next",False)); check("chosen before going live",hello["after"]=="next",hello); t=wait(lambda: (lambda x: x if x.get("title") and x["title"]!="Rising" and not np()["live"]["active"] else None)(now()),12); check("another track is on",t,now())
play(); time.sleep(5); _,said,on,off=asyncio.run(word(6,None,False,"next")); check("chosen while live",said=={"type":"after","back":False},said); t=wait(lambda: (lambda x: x if x.get("title") and x["title"]!="Rising" and not np()["live"]["active"] else None)(now()),12); check("another track is on",t,now())
st=c.get(S); st["broadcast"]["after_live"]="next"; c.put(S,st); check("as the station prefers",c.get(S)["broadcast"]["after_live"]=="next"); wait(lambda: c.get(S+"/overview")["status"]["running"]); hello,*_=asyncio.run(word(4,None,False)); check("the studio follows it",hello["after"]=="next",hello)
st["broadcast"]["after_live"]=""; c.put(S,st); c.put(S+"/video",{"page":False}); c.delete(f"{S}/lives/{l['id']}"); c.delete(f"{S}/media/{m['id']}"); done()
