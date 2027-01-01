"""A sound of its own for an address: each one sounds as it was set, it is made only while somebody listens, and when it comes, goes or
changes nobody hears a jump. The level says which sound one hears, the pitch says where in the track one is."""
from lib import *
import array, math, re, threading, urllib.parse, uuid
c=admin(); R=22050; W=R//20
def wait(f,t=40,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
c.delete("/api/stations/t106?confirm=t106&files=1"); st=c.post("/api/stations",{"name":"t106"}); S=f"/api/stations/{st['id']}"
f="/tmp/t106.flac"; subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","aevalsrc='0.35*sin(2*PI*(400*t+2*t*t))|0.35*sin(2*PI*(400*t+2*t*t))':s=44100:d=280","-metadata","title=Climb","-metadata","artist=Test",f],check=True)
b=open(f,"rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"climb.flac","dir":""}),raw=b,want=200)
def ear(louder,eq=(0,0,0,0,0,0),squeeze=(0,0,0)): return {"eq":list(eq),"squeeze":list(squeeze),"speed":5,"louder":louder,"even":False}
ON=lambda: c.get(S+"/overview")["status"]["running"]
def again(): c.post(S+"/restart",want=200); wait(ON); time.sleep(6)
class Air(threading.Thread):
    """A listener."""
    def __init__(s,name): super().__init__(daemon=True); s.data,s.gone,s.name_=b"",None,name; s.start()
    def run(s):
        s.k=http.client.HTTPConnection(HOST,8000,timeout=30); s.k.request("GET",f"/listen/t106/{s.name_}"); r=s.k.getresponse(); s.sock=r
        while True:
            try: d=r.read1(4096)
            except Exception as e: s.gone=repr(e); return
            if not d: s.gone="closed"; return
            s.data+=d
    def stop(s):
        try: s.sock.close(); s.k.close()
        except Exception: pass
def decoded(b): return array.array("h",subprocess.run(["ffmpeg","-v","error","-i","pipe:0","-f","s16le","-ac","1","-ar",str(R),"-"],input=b,capture_output=True).stdout)
def moments(x):
    """Every 50 ms: when, how loud in dB, and the second of the track."""
    out=[]
    for i in range(0,len(x)-W-2,W):
        y=x[i:i+W+2]; e=sum(v*v for v in y)/len(y)
        if e<100: out.append((i/R,-99,None)); continue
        k=sum((y[j]+y[j+2])*y[j+1] for j in range(W))/(2*sum(v*v for v in y[1:-1])); out.append((i/R,10*math.log10(e*2)-90.31,(math.acos(max(-1,min(1,k)))*R/2/math.pi-400)/4-i/R))
    return out
mid=lambda l: sorted(l)[len(l)//2]
def level(m,last=3): return round(mid([v for t,v,_ in m if t>m[-1][0]-last]),1)
def whole(label,m,skip=.5):
    """One goes on from where one was."""
    p=[(t,s) for t,_,s in m if s is not None and t>skip]; bad=[]
    for n in range(10,len(p)-10):
        d=mid([s for _,s in p[n:n+10]])-mid([s for _,s in p[n-10:n]])
        if abs(d)>.012 and abs(d)<200: bad.append((round(p[n][0],2),round(d*1000)))
    check(f"{label}: no sound too many or too few",not bad,bad[:6]); hole=[round(t,2) for t,v,_ in m if v<-60 and t>skip]; check(f"{label}: no silence",not hole,hole[:6])
def log(): return c.get(S+"/logs")["text"]

print("== one station, six addresses, four sounds")
b=c.get(S)["broadcast"]; b.update({"processing":"ear","ear":ear(4),"loudness_enabled":False,"auto_cue":False,"crossfade_type":"none","encode_on_demand":True}); c.put(S,{"broadcast":b,"enable_hls":True},want=200)
ms=c.get(S+"/mounts"); main=ms[0]["name"]; ids={}
for n,k in (("car.aac","aac"),("bare.mp3","mp3"),("pure.flac","flac"),("night.ogg","ogg")): ids[n]=c.post(S+"/mounts",{"name":n,"format":k,"bitrate":128},want=201)["id"]
again(); check("all alike, nothing to do",not c.get(S)["needs_restart"],"")
c.put(f"{S}/mounts/{ids['car.aac']}",{"sound":"ear","ear":ear(-6,(0,0,1,-1,0,0))},want=200); check("a new sound waits for the station to start again",c.get(S)["needs_restart"],"")
a=Air("car.aac"); time.sleep(8); m=moments(decoded(a.data)); a.stop(); check("until then it sounds as the station",abs(level(m)+5)<1.2,level(m)); whole("until then",m)
[c.put(f"{S}/mounts/{ids[n]}",{"sound":"plain"},want=200) for n in ("pure.flac","bare.mp3")]; c.put(f"{S}/mounts/{ids['night.ogg']}",{"sound":"ear","ear":ear(-3)},want=200); b.update({"hls_sound":"ear","hls_ear":ear(-1)}); c.put(S,{"broadcast":b},want=200)
c.put(f"{S}/mounts/{ids['car.aac']}",{"sound":"loud"}); check("a sound that is not there is refused",c.status==400,c.status)
again(); check("and then it is there",not c.get(S)["needs_restart"],"")
def made(k=None): k=k or ids["car.aac"]; l=log(); return len(re.findall(rf"\[own_{k}:3\] Connection setup was succ",l))>len(re.findall(rf"\[own_{k}:3\] Closing",l))
check("two minutes after the last listener nothing is made",wait(lambda: not made() and not made("auto"),150,3),"")
ears={n:Air(n) for n in (main,"car.aac","bare.mp3","pure.flac","night.ogg")}; time.sleep(14); want={main:-5,"bare.mp3":-9,"car.aac":-15,"pure.flac":-9,"night.ogg":-12}
got={n:moments(decoded(e.data)) for n,e in ears.items()}
for n,m in got.items(): check(f"{n} sounds as it was set",abs(level(m)-want[n])<1.3,(level(m),want[n])); whole(n,m)
print("    levels",{n:level(m) for n,m in got.items()})
m=got["car.aac"]; first=next((t for t,v,_ in m if t>.3 and abs(v+15)<1.5),None); print(f"    who wakes an address hears the station for {first} s of what arrives"); check("its sound comes soon",first is not None and first<8,first)
up=[t for t,v,_ in m if first and t>first+.3 and abs(v+15)>2]; check("and stays",not up,up[:5]); check("it is made now",made(),"")

print("== by pieces"); q=re.findall(r"^(\S+)\.m3u8$",c.get("/hls/t106/live.m3u8").decode(),re.M)[-1]; got={}; init=None; e=time.time()+32
while time.time()<e:
    l=c.get(f"/hls/t106/{q}.m3u8"); l=l.decode() if isinstance(l,bytes) else ""
    k=re.search(r'MAP:URI="(.*?)"',l)
    if k and not init: init=c.get(f"/hls/t106/{k[1]}")
    for x,n in re.findall(r"^(\S+_(\d+)\.(?:aac|m4s|ts))$",l,re.M):
        if int(n) not in got: got[int(n)]=c.get(f"/hls/t106/{x}")
    time.sleep(1)
m=moments(decoded((init or b"")+b"".join(got[n] for n in sorted(got)))); check("the automatic quality has its own",abs(level(m)+10)<1.3,level(m)); whole("pieces",m)

print("== moving it while somebody listens"); c.put(f"{S}/mounts/{ids['car.aac']}",{"sound":"ear","ear":ear(0)},want=200); check("no need to start again",not c.get(S)["needs_restart"],""); time.sleep(8); m=moments(decoded(ears["car.aac"].data)); check("it is heard",abs(level(m)+9)<1.3,level(m)); whole("while it moves",m)
m=moments(decoded(ears[main].data)); check("the station stays as it was",abs(level(m)+5)<1.2,level(m))

print("== the station starts again under who listens"); c.put(f"{S}/mounts/{ids['car.aac']}",{"ear":ear(-6)},want=200); time.sleep(3); c.post(S+"/restart"); time.sleep(1); wait(ON); time.sleep(16)
for n,w in (("car.aac",-15),("pure.flac",-9),("night.ogg",-12),(main,-5)): m=moments(decoded(ears[n].data)); check(f"{n}: still there, with its sound",not ears[n].gone and abs(level(m)-w)<1.3,(ears[n].gone,level(m),w))

print("== everybody goes, somebody comes back")
for e in ears.values(): e.stop()
check("nothing is made any more",wait(lambda: not made() and not made("auto"),170,3),""); a=Air("car.aac"); time.sleep(12); m=moments(decoded(a.data)); check("it comes again",abs(level(m)+15)<1.3,level(m)); whole("again",m); check("made again",made(),"")
print("== back to the sound of the station"); c.put(f"{S}/mounts/{ids['car.aac']}",{"sound":""},want=200); check("when it starts again",c.get(S)["needs_restart"],""); again(); time.sleep(8); m=moments(decoded(a.data)); check("as the station",abs(level(m)+5)<1.2 and not a.gone,(level(m),a.gone)); a.stop()
c.delete("/api/stations/t106?confirm=t106&files=1"); done()
