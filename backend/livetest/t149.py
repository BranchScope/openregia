"""t149.py: a show by two networks at once. Every piece arrives twice, by the connection of the page and by a second one, late and out of step:
the show has no hole and nothing twice. A second connection that comes from the same network is not taken for another."""
from lib import *
import base64, queue, struct, threading, uuid
from websockets.sync.client import connect
import warnings; warnings.simplefilter("ignore")
c=admin(); S="/api/stations/demo"; T="/tmp/t149"; os.makedirs(T,exist_ok=True); os.chdir(T); SECS=24
def wait(f,t=60,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start")
wait(lambda: c.get("/api/public/demo/nowplaying")["online"]); st=c.get(S); was=st["broadcast"]; c.put(S,{"broadcast":{**was,"record_streams":True}})
# A recording of the browser: a note that rises all the time, so that a hole or a piece taken twice is seen.
subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"aevalsrc='0.4*sin(2*PI*(300*t+20*t*t))':s=48000:d={SECS}","-c:a","libopus","-b:a","96k","-f","webm","-cluster_time_limit","250","live.webm"],check=True)
raw=open("live.webm","rb").read(); n=SECS*4; cut=[len(raw)*i//n for i in range(n+1)]; P=[struct.pack(">I",i+1)+bytes([i==0])+raw[cut[i]:cut[i+1]] for i in range(n)]
class Road:
    """The second connection of the page."""
    def __init__(s,w,k):
        s.p=subprocess.Popen(["/app/caller","road"],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,text=True,bufsize=1); s.q=queue.Queue(); s.up=False; s.have=0; s.nets=0; s.last={}
        w.send(json.dumps({"type":"road","n":k,"sdp":json.loads(s.p.stdout.readline())})); s.k=k
    def answer(s,sdp):
        s.p.stdin.write(json.dumps(sdp)+"\n"); threading.Thread(target=s.run,daemon=True).start()
    def run(s):
        for l in s.p.stdout:
            if l.strip()=="up": s.up=True
            elif l.startswith("{"): s.last=json.loads(l); s.have=s.last.get("have",s.have); s.nets=max(s.nets,s.last.get("networks",0))
    def send(s,b): s.p.stdin.write((b if isinstance(b,str) else base64.b64encode(b).decode())+"\n")
    def end(s): s.p.kill()
class Page:
    def __init__(s,line):
        s.w=connect(f"ws://{HOST}:8080{S}/studio/live",additional_headers={"Cookie":c.ck},origin=f"http://{HOST}:8080"); s.got=[]; s.have=0; s.roads={}; s.shut=False
        s.w.send(json.dumps({"type":"hello","line":line,"held":2})); threading.Thread(target=s.run,daemon=True).start()
    def run(s):
        try:
            for m in s.w:
                m=json.loads(m); s.got.append(m["type"]); s.have=max(s.have,m.get("have",0))
                if m["type"]=="road": s.roads[m["n"]]=m.get("sdp")
        except Exception: pass
        s.shut=True
line=uuid.uuid4().hex; p=Page(line); check("the show begins",bool(wait(lambda: "go" in p.got,8)),p.got)
p.w.send(json.dumps({"type":"road","n":7,"sdp":"x"})); p.w.send(json.dumps({"type":"road","n":1,"sdp":"not an offer"})); check("an offer that makes no sense gets no answer",wait(lambda: 7 in p.roads and 1 in p.roads,8) and not p.roads[7] and not p.roads[1],p.roads); p.roads.clear()
a=Road(p.w,0); check("the server answers with its address, for UDP only",bool(wait(lambda: p.roads.get(0),8)) and " udp " in p.roads[0] and " tcp " not in p.roads[0]); a.answer(p.roads[0]); check("   and the road opens",bool(wait(lambda: a.up,10)))
b=Road(p.w,1); wait(lambda: p.roads.get(1),8); b.answer(p.roads[1])
t0=time.time(); live=[]
for i in range(n): # the page sends the first ones, then it is cut off; the road is three pieces behind, and ahead at the end
    if i<30 or i>=70: p.w.send(P[i])
    for k in ([i-3] if 3<=i<60 else [i-3,i-2,i-1,i] if i==60 else [i] if i>60 else []): a.send(P[k])
    time.sleep(max(0,t0+(i+1)*.25-time.time()))
    if i>20 and i%8==0: live.append(bool(c.get(S+"/overview").get("live")))
check("a second connection from the same network is refused",not b.up and a.nets==1,(b.up,a.nets)); b.end()
check("the show never left the air",live and all(live),live); check("the road is told what has arrived",bool(wait(lambda: a.have==n,5)),(a.have,n))
a.send(json.dumps({"type":"stop","total":n})); check("the show can be closed from the road",bool(wait(lambda: not c.get(S+"/overview").get("live"),25)))
rec=wait(lambda: (x:=c.get(S+"/broadcasts")["rows"][0]) and x.get("recording_path") and x or (x.get("has_recording") and x) or (x.get("recording") and x),40,1); check("   and it is recorded",bool(rec),c.get(S+"/broadcasts")["rows"][0])
if rec:
    d=c.get(f"{S}/broadcasts/{rec["id"]}/audio"); open("rec.mp3","wb").write(d if isinstance(d,bytes) else b""); import array
    s=array.array("h",subprocess.run(["ffmpeg","-v","error","-i","rec.mp3","-ac","1","-ar","8000","-f","s16le","-"],capture_output=True).stdout); long=len(s)/8000
    tone=lambda at: (lambda x: sum(1 for u,v in zip(x,x[1:]) if (u<0)!=(v<0))/2/.5)(s[int(at*8000):int((at+.5)*8000)])
    off=[round(tone(x)-(300+40*(x+.25))) for x in [1+.5*k for k in range(int((long-2.5)*2))]]; check("   whole, with nothing missing and nothing twice",abs(long-SECS)<.5 and len(off)>35 and max(map(abs,off))<=20,(long,off and (max(off),min(off))))
    c.delete(f"{S}/broadcasts/{rec['id']}")
a.end(); p.w.close(); c.put(S,{"broadcast":was}); done()
