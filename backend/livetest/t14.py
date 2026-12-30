"""How long it takes from an action in the management area to hearing it. It uses pure tones: they can be told apart to a tenth of a second."""
from lib import *
import socket, threading, array, math, base64, asyncio
c=admin(); S="/api/stations/demo"; RATE=40000; DJ_RATE=16000 # bytes per second: the station at 320 kbps, the DJ at 128
QUERY=os.environ.get("QUERY","") # to try the parameters of the stream
class Ear:
    """A listener that remembers when each byte arrived."""
    def __init__(s,q=QUERY):
        s.at=[]; s.buf=b""; s.t0=time.time(); s.k=socket.create_connection((HOST,8080),timeout=20)
        s.k.sendall(f"GET /listen/demo/radio.mp3{q} HTTP/1.0\r\nHost: x\r\nUser-Agent: test\r\n\r\n".encode()); h=b""
        while b"\r\n\r\n" not in h: h+=s.k.recv(1)
        s.on=True; s.th=threading.Thread(target=s.run,daemon=True); s.th.start()
    def run(s):
        while s.on:
            try: b=s.k.recv(4096)
            except OSError: break
            if not b: break
            s.buf+=b; s.at.append((len(s.buf),time.time()))
    def stop(s):
        s.on=False
        try: s.k.shutdown(2)
        except OSError: pass
        s.th.join(); s.k.close()
        e=subprocess.run(["ffmpeg","-v","quiet","-f","mp3","-i","-","-ac","1","-ar","8000","-f","s16le","-"],input=s.buf,capture_output=True).stdout
        s.pcm=array.array("h",e[:len(e)//2*2]); return s
    def arrived(s,t): # when the piece of audio heard at second t arrived
        n=t*RATE
        for k,w in s.at:
            if k>=n: return w
        return s.at[-1][1]
    def first(s,f,after=0.,share=.5,win=400):
        """First instant (in seconds of audio) in which tone f dominates."""
        run=0
        for i in range(0,len(s.pcm)-win,win):
            t=i/8000
            if s.arrived(t)<after: continue
            w=s.pcm[i:i+win]; k=2*math.cos(2*math.pi*f/8000); a=b=0.
            for x in w: a,b=x+k*a-b,a
            tot=sum(x*x for x in w)
            run=run+1 if tot>win*2500 and (a*a+b*b-k*a*b)/win*2/tot>share else 0
            if run==3: return t-2*win/8000
        return None
    def report(s,what,f,T,share=.5):
        t=s.first(f,T-.5,share)
        if t is None: print(f"    {what}: not heard"); return None,None
        srv,heard=s.arrived(t)-T,s.t0+t-T
        print(f"    {what}: leaves the server after {srv:.1f} s, someone listening with a normal player hears it after {heard:.1f} s"); return srv,heard
def onair():
    return c.get(S+"/overview")["on_air"]["title"]
def stop_wait(t=2): time.sleep(t)
# -------------------------------------------------- test tracks
TONES={f"Tone {f}":f for f in (400,600,800,1000,1200)}
usual=[p["id"] for p in c.get(S+"/playlists") if p["is_enabled"] and p["name"]!="Tones"]
if not [p for p in c.get(S+"/playlists") if p["name"]=="Tones"]:
    for p in c.get(S+"/playlists"): c.put(S+f"/playlists/{p['id']}",{"is_enabled":False})
    c.post(S+"/playlists",{"name":"Tones","type":"default","is_enabled":True},want=201)
    for n,f in TONES.items():
        subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"sine=frequency={f}:duration=170","-af","volume=2","-ac","2","-metadata",f"title={n}","-metadata","artist=Test","-b:a","128k",f"/tmp/{f}.mp3"],check=True)
        b=open(f"/tmp/{f}.mp3","rb").read()
        c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":f"tone-{f}-0000","offset":0,"total":len(b),"name":f"{f}.mp3","dir":"Tones"}),raw=b,want=200)
    p=[p for p in c.get(S+"/playlists") if p["name"]=="Tones"][0]; c.post(S+f"/playlists/{p['id']}/folders",{"path":"Tones"},want=200); time.sleep(3); c.post(S+"/skip")
    time.sleep(12)
freq=lambda: TONES.get(onair(),0)
for _ in range(12): # on a busy computer the analysis of the new tracks takes longer
    if freq(): break
    c.post(S+"/skip"); time.sleep(5)
time.sleep(1); check("the tones are playing",freq()>0,onair())
R={"skip":[],"now":[],"voice":[],"end":[]}
def dj(sec,cut,hole=None):
    """A DJ sending 300 Hz who switches to 2000 Hz at the instant `cut`: like someone who starts talking."""
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"aevalsrc='0.4*sin(2*PI*if(lt(t,{cut}),300,2000)*t)':s=44100:d={sec}","-ac","2","-c:a","libmp3lame","-b:a","128k","-flush_packets","1","-f","mp3","-"],stdout=subprocess.PIPE)
    k=socket.create_connection((HOST,8000)); k.sendall(b"SOURCE /demo HTTP/1.0\r\nAuthorization: Basic "+base64.b64encode(b"tester14:secret999")+b"\r\nContent-Type: audio/mpeg\r\nUser-Agent: test\r\n\r\n")
    r=k.recv(300); assert b"200" in r,r
    t={"on":time.time()}
    def run():
        n=0
        while True:
            b=p.stdout.read1(4096)
            if not b: break
            if n<=cut*DJ_RATE<n+len(b): t["cut"]=time.time()
            if hole and hole[0]*DJ_RATE<=n<hole[0]*DJ_RATE+len(b): time.sleep(hole[1]) # the DJ's network stalls, then sends everything at once
            n+=len(b); k.sendall(b)
        t["off"]=time.time(); k.close()
    th=threading.Thread(target=run); th.start(); return t,th
def browser(sec,cut):
    """The same from the Studio in the browser: WebM/Opus in small pieces over a WebSocket."""
    import websockets
    t={}
    async def go():
        async with websockets.connect(f"ws://{HOST}:8080/api{S[4:]}/studio/live",additional_headers={"Cookie":c.ck},max_size=None) as ws:
            await ws.send(json.dumps({"type":"hello"})); m=json.loads(await ws.recv()); assert m["type"]=="ready",m
            t["on"]=time.time(); ms=os.environ.get("CHUNK","250")
            p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-f","lavfi","-i",f"aevalsrc='0.4*sin(2*PI*if(lt(t,{cut}),300,2000)*t)':s=48000:d={sec}","-ac","2","-c:a","libopus","-b:a","128k","-f","webm","-cluster_time_limit",ms,"-flush_packets","1","-live","1","-",stdout=asyncio.subprocess.PIPE)
            t["cut"]=time.time()+cut
            while b:=await p.stdout.read(65536): await ws.send(b)
            t["off"]=time.time(); await ws.send(json.dumps({"type":"stop"})); await asyncio.sleep(.5)
    th=threading.Thread(target=lambda:asyncio.run(go())); th.start(); return t,th
for d in c.get(S+"/streamers"):
    if d["username"]=="tester14": c.delete(S+f"/streamers/{d['id']}")
c.post(S+"/streamers",{"username":"tester14","password":"secret999","display_name":"Test","is_active":True},want=201)
what=(sys.argv[1] if len(sys.argv)>1 else "skip,now,voice,browser,gap").split(",")
def nexttone(old):
    for _ in range(100):
        if freq() not in (0,old): return freq()
        time.sleep(.05)
if "skip" in what:
    print("== skip the track")
    for i in range(3):
        old=freq(); e=Ear(); time.sleep(7); T=time.time(); c.post(S+"/skip",want=200); api=time.time()-T; new=nexttone(old); shown=time.time()-T; time.sleep(9); e.stop()
        print(f"    answer in {api:.2f} s, title changed after {shown:.2f} s"); R["skip"].append(e.report("new track",new,T)); time.sleep(3)
if "now" in what:
    print("== play now")
    for i in range(2):
        old=freq(); m=[x for x in c.get(S+"/media?dir=Tones")["files"] if x["title"] in TONES and TONES[x["title"]]!=old][i]; e=Ear(); time.sleep(7); T=time.time()
        c.post(S+f"/media/{m['id']}/queue?when=now",want=200); api=time.time()-T; time.sleep(10); e.stop(); print(f"    answer in {api:.2f} s"); R["now"].append(e.report("chosen track",TONES[m["title"]],T)); time.sleep(3)
for k,f in (("voice",dj),("browser",browser)):
    if k not in what: continue
    print("== live "+("from a program" if k=="voice" else "from the Studio in the browser"))
    for i in range(2):
        e=Ear(); time.sleep(4); t,th=f(14,8); th.join(); time.sleep(11); e.stop(); R["voice"].append(e.report("goes on air",300,t["on"])); R["voice"].append(e.report("what they say changes",2000,t["cut"]))
        new=freq(); R["end"].append(e.report("the music comes back",new,t["off"])); time.sleep(2)
if "gap" in what:
    print("== the DJ's network stalls for 4 seconds")
    e=Ear(); time.sleep(4); t,th=dj(24,14,(6,4)); th.join(); time.sleep(8); e.stop(); R["gap"]=[e.report("what they say afterwards",2000,t["cut"])]
lim=lambda k,i,v: check(f"{k}: within {v} s",all(x and x[i] is not None and x[i]<v for x in R[k]),R[k]) if R.get(k) else None
lim("skip",0,.8); lim("skip",1,3); lim("now",0,1); lim("voice",0,2); lim("voice",1,4); lim("end",0,2.5); lim("gap",0,3.5)
for p in c.get(S+"/playlists"): # the tests after this one expect the usual music
    if p["id"] in usual or p["name"]=="Tones": c.put(S+f"/playlists/{p['id']}",{"is_enabled":p["name"]!="Tones"})
c.delete(S+"/queue"); done()
