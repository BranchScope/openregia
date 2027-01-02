"""A show from the browser over a line that drops, in the moments when it is easy to lose: its first words are heard at once, it goes on
while the station starts again, and one cut by a restart before anybody heard it is in the list with its recording. For the last part
somebody outside restarts OpenRegia when /tmp/t217.go appears; the DJ with another program has to be back on air by themselves too."""
import array, asyncio, base64, math, random, struct, threading, urllib.request
import websockets
from lib import *
a=admin(); S="/api/stations/demo"; W=f"ws://{HOST}:8080/api/public/demo"; DOOR=os.environ.get("DOOR","openregia-ci-carrier"); PIECE=.25; U="t217"; RATE=8000
def wait(f,t=40,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
def drop(): [a.delete(f"{S}/streamers/{x['id']}") for x in a.get(S+"/streamers") if x["username"]==U]
drop(); a.post(S+"/streamers",{"username":U,"password":"sample-t217","display_name":"Ada","is_active":True},want=201)
st=a.get(S); was={"enable_streamers":st["enable_streamers"],"broadcast":st["broadcast"]}; a.put(S,{"enable_streamers":True,"broadcast":{**st["broadcast"],"record_streams":True,"safety_seconds":0}}); a.post(S+"/start"); wait(lambda: a.get(S+"/overview")["status"]["running"]); time.sleep(4)
rows=lambda: [r for r in a.get(S+"/broadcasts")["rows"] if (r.get("streamer") or {}).get("username")==U]
def alive():
    try: return urllib.request.urlopen(f"http://{HOST}:8080/healthz",timeout=2).status==200
    except Exception: return False
def ff(*x): subprocess.run(["ffmpeg","-v","error","-y",*x],check=True)
def desk(secs):
    """What the browser records: a tone that no music has, in pieces of a quarter of a second."""
    ff("-f","lavfi","-i",f"aevalsrc=.5*sin(2*PI*3000*t):s=48000:d={secs}","-c:a","libopus","-b:a","96k","-vbr","off","-f","webm","-cluster_time_limit","200","t217.webm"); b=open("t217.webm","rb").read(); k=len(b)//round(secs/PIECE)+1; return [b[i:i+k] for i in range(0,len(b),k)]
class Ear(threading.Thread):
    """Somebody who listens, and the moment each byte arrived."""
    def __init__(s): super().__init__(daemon=True); s.data,s.at,s.end=bytearray(),[],False; s.start()
    def run(s):
        m=next(x for x in a.get(S+"/mounts") if x["format"]=="mp3"); s.kbps=m["bitrate"]; h=http.client.HTTPConnection(DOOR,8000,timeout=40); h.request("GET","/listen/demo/"+m["name"]); r=h.getresponse()
        while not s.end:
            b=r.read1(4096)
            if not b: return
            s.data+=b; s.at.append((time.time(),len(s.data)))
    def tone(s):
        """When the tone of the show is there, in the time of who listens: every twentieth of a second."""
        p=subprocess.run(["ffmpeg","-v","quiet","-f","mp3","-i","pipe:0","-ac","1","-ar",str(RATE),"-f","s16le","-"],input=bytes(s.data),capture_output=True).stdout; x=array.array("h",p[:len(p)//2*2]); w=RATE//20; k=2*math.cos(2*math.pi*3000/RATE); out=[]
        for i in range(0,len(x)-w,w):
            y=x[i:i+w]; u=v=0.; e=sum(q*q for q in y)
            for q in y: u,v=q+k*u-v,u
            if e/w>100**2 and (u*u+v*v-k*u*v)/w*2/e>.3:
                n=i/RATE*s.kbps*125; out.append(next((t for t,z in s.at if z>=n),s.at[-1][0])) # the moment it arrived
        return out
class Show:
    """The Studio: pieces with a number, and the same show after every drop."""
    def __init__(s): s.id="".join(random.choice("abcdef0123456789") for _ in range(24)); s.n=0; s.said=[]
    async def join(s,t=60):
        e=time.time()+t
        while True:
            try:
                s.w=await websockets.connect(W+"/studio/live",max_size=1<<24,close_timeout=1); await s.w.send(json.dumps({"type":"hello","user":U,"password":"sample-t217","line":s.id,"held":3})); m=json.loads(await asyncio.wait_for(s.w.recv(),10))
                s.said.append(m); s.n=m["have"]; s.ears=asyncio.create_task(s.hear(s.w)); return m
            except Exception:
                if time.time()>e: raise
                await asyncio.sleep(.3)
    async def hear(s,w):
        try:
            async for m in w: s.said.append(json.loads(m))
        except websockets.ConnectionClosed: pass
    async def talk(s,secs):
        t=time.time()
        for i,b in enumerate(desk(secs)):
            await asyncio.sleep(max(0,t+i*PIECE-time.time())); await s.w.send(struct.pack(">IB",s.n+1,1 if i==0 else 0)+b); s.n+=1
    async def stop(s): await s.w.send(json.dumps({"type":"stop","total":s.n})); await asyncio.sleep(2); await s.w.close()
    refused=property(lambda s: [m for m in s.said if m["type"]=="error"])

async def first():
    print("== the first words"); e=Ear(); await asyncio.sleep(5); s=Show(); await s.join(); t=asyncio.create_task(s.talk(24)); began=time.time(); await asyncio.sleep(12)
    print("== the station starts again under a show"); r=asyncio.create_task(asyncio.to_thread(a.post,S+"/restart")); await t; await r; await s.stop(); await asyncio.sleep(4); e.end=True; l=await asyncio.to_thread(e.tone)
    d=l[0]-began if l else 99; print(f"     heard {d:.1f} s after they were said, three of them are the reserve"); check("the first words do not wait",d<5.5,d) # 1.20.0: more than 7
    check("nobody tells the host that the show is over",not s.refused,s.refused); late=[t for t in l if t>began+16]; check("the show is heard again after the restart",len(late)>40,len(late)) # two seconds of it, at least
    r=await asyncio.to_thread(wait,lambda: [x for x in rows() if x["ended_at"] and x["recording_path"]]); check("one show, with its recording",r and len(rows())==1,rows())

def program():
    """Another program, that tries again as soon as the connection falls and gives up at the first no."""
    def go():
        k=socket.create_connection((DOOR,8000),timeout=60); k.sendall(b"SOURCE /demo HTTP/1.0\r\nAuthorization: Basic "+base64.b64encode(f"{U}:sample-t217".encode())+b"\r\nUser-Agent: T217\r\nContent-Type: audio/mpeg\r\n\r\n"); return k,k.recv(200).split(b"\r\n")[0].decode()
    ff("-f","lavfi","-i","aevalsrc=.5*sin(2*PI*3000*t):s=44100:d=14","-b:a","128k","t217.mp3"); b=open("t217.mp3","rb").read(); k,m=go(); told=[m]; t=time.time(); n=0
    while n<len(b):
        try: k.sendall(b[n:n+1600]); n+=1600
        except OSError:
            try: k,m=go(); told.append(m)
            except OSError as e: told.append(repr(e)); time.sleep(.2)
            if " 200 " not in told[-1]+" " and "HTTP" in told[-1]: break
        if n>32000 and not program.gone: program.gone=True; open("/tmp/t217.go","w").close()
        time.sleep(max(0,t+n/16000-time.time()))
    k.close(); return told
program.gone=False

async def cut():
    print("== a restart two seconds after the beginning"); before={x["id"] for x in rows()}; s=Show(); await s.join(); await s.talk(2); open("/tmp/t217.go","w").close()
    while await asyncio.to_thread(alive): await asyncio.sleep(.05)
    while not await asyncio.to_thread(alive): await asyncio.sleep(.1)
    m=await s.join(); check("what was said before is here",m["have"]==8,m); s.n=8; await s.w.send(json.dumps({"type":"stop","total":8})); await asyncio.sleep(2); await s.w.close()
    r=await asyncio.to_thread(wait,lambda: [x for x in rows() if x["id"] not in before and x["ended_at"] and x["recording_path"]]); check("the show is in the list, with its recording",r and r[0]["ending"]=="asked",rows())
asyncio.run(first())
if "restart" in sys.argv:
    wait(lambda: a.get(S+"/overview")["status"]["running"]); time.sleep(4); asyncio.run(cut())
if "program" in sys.argv:
    wait(lambda: a.get(S+"/overview")["status"]["running"]); time.sleep(4); print("== another program, and a restart two seconds after the beginning"); told=program(); print("    ",told); check("it is taken every time",len(told)>1 and all("200" in x for x in told if "HTTP" in x),told)
drop(); a.put(S,was); done()
