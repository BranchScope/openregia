"""The whole chain at 48 kHz: every format and every way of playing really has sound, a tone of 23 kHz gets through, and a station at
44.1 stays as it was."""
from lib import *
import array, math, re, threading, uuid
c=admin(); NAME="t165"; P=f"/api/public/{NAME}"; U=f"http://{HOST}:8080"; T="/tmp/"
def wait(f,t=30,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
def ff(*a,**k): return subprocess.run(["ffmpeg","-v","error","-y",*a],**k)
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); st=c.post("/api/stations",{"name":NAME}); S=f"/api/stations/{st['id']}"
ff("-f","lavfi","-i","aevalsrc='0.2*sin(2*PI*1000*t)+0.1*sin(2*PI*23000*t)|0.2*sin(2*PI*1000*t)+0.1*sin(2*PI*23000*t)':s=48000:d=120","-metadata","title=Tones","-metadata","artist=Test",T+"t165.flac",check=True)
b=open(T+"t165.flac","rb").read(); m=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"tones.flac","dir":""}),raw=b,want=200)["media"]["id"]
[c.delete(f"{S}/playlists/{x['id']}") for x in c.get(S+"/playlists")]; p=c.post(S+"/playlists",{"name":"Tones"}); c.post(S+"/media/batch",{"do":"playlists","ids":[m],"add":[p["id"]]},want=200)
cast=lambda **k: c.put(S,{"broadcast":k},want=200)
cast(crossfade_type="none",loudness_enabled=False,auto_cue=False,processing="none",hls_segment=2); c.put(S,{"enable_hls":True,"enable_public_page":True,"enable_streamers":True})
KINDS=[("mp3",192),("aac",128),("aacplus",48),("opus",96),("ogg",128),("flac",0)]
for x in c.get(S+"/mounts")[1:]: c.delete(f"{S}/mounts/{x['id']}")
main=c.get(S+"/mounts")[0]
for f,k in KINDS: c.post(S+"/mounts",{"name":"m-"+f,"format":f,"bitrate":k or 192})
def level(pcm,hz,rate): # of one tone in the left channel, in dB
    x=array.array("h",pcm[:len(pcm)//4*4])[::2]; n=min(len(x),rate); x=x[:n]; w=2*math.pi*hz/rate; re_=sum(v*math.cos(w*i) for i,v in enumerate(x)); im=sum(v*math.sin(w*i) for i,v in enumerate(x))
    return 20*math.log10(max(2*math.hypot(re_,im)/max(n,1)/32768,1e-6))
def get(path,sec=5,done=lambda: False):
    h=http.client.HTTPConnection(HOST,8080,timeout=20); h.request("GET",path); r=h.getresponse(); out=b""; end=time.time()+sec
    try:
        while r.status==200 and time.time()<end and not done(): out+=r.read1(65536)
    except Exception: pass
    h.close(); return out
def heard(raw,skip=1.5): # its rate, and how loud the two tones are
    open(T+"t165.bin","wb").write(raw); r=subprocess.run(["ffprobe","-v","error","-show_entries","stream=sample_rate,codec_name","-of","csv=p=0",T+"t165.bin"],capture_output=True,text=True).stdout.split("\n")[0].split(",")
    pcm=ff("-i",T+"t165.bin","-ss",str(skip),"-t","1","-ac","2","-ar","48000","-f","s16le","-",stdout=subprocess.PIPE).stdout
    return int(r[1]) if len(r)>1 else 0,round(level(pcm,1000,48000),1),round(level(pcm,23000,48000),1)
def hls(low=False):
    l=c.req("GET",f"/hls/{NAME}/live.m3u8").decode(); q=[x for x in l.split("\n") if x and x[0]!="#"][-1]; at=f"/hls/{NAME}/"+q if q[0]!="/" else q
    def pieces():
        t=c.req("GET",at); t=(t.decode() if isinstance(t,bytes) else "").split("#EXT-X-DISCONTINUITY\n")[-1]; s=[x for x in t.split("\n") if x and x[0]!="#"]; return (t,s) if len(s)>2 else None
    t,s=wait(pieces,40); base=at.rsplit("/",1)[0]+"/"; full=lambda u: u if u[0]=="/" else base+u
    head=re.search(r'EXT-X-MAP:URI="([^"]+)"',t); return (c.req("GET",full(head[1])) if head else b"")+b"".join(c.req("GET",full(u)) for u in s[-3:])
def start(**k): # a new choice counts from here
    global HZ
    HZ=k.get("sample_rate",HZ) or 44100; cast(**k); c.post(S+"/restart"); wait(lambda: (c.get(P+"/nowplaying").get("sample_rate") or 44100)==HZ); time.sleep(3); return wait(lambda: len(get(f"/listen/{NAME}/m-mp3",1))>9000,60)
HZ=44100
def all_kinds(hz,tag):
    got={}
    def one(f): got[f]=get(f"/listen/{NAME}/m-{f}",6)
    l=[threading.Thread(target=one,args=(f,)) for f,_ in KINDS]; [x.start() for x in l]; [x.join() for x in l]
    for f,_ in KINDS:
        r,a,z=heard(got[f]); right=48000 if f=="opus" else hz; check(f"{tag}, {f}: it has sound, at {right}",abs(a+14)<1.5 and (r==right or f=="aacplus" and r in (right,right//2)),(r,a,z))
        if f=="flac": check(f"{tag}: 23 kHz {'gets through' if hz==48000 else 'does not fit'}",(z>-21) if hz==48000 else (z<-40),z)

print("== 44.1, as always")
for d in (False,True): check("on air",start(encode_on_demand=d)); all_kinds(44100,"44.1, "+("on demand" if d else "always encoded"))
check("the page does not speak of it",c.get(P+"/nowplaying").get("sample_rate") is None); r,a,z=heard(hls(),.5); check("HLS",r==44100 and abs(a+14)<1.5,(r,a,z))
cast(sample_rate=44100); check("44100 is written as nothing",c.get(S)["broadcast"]["sample_rate"]==0); cast(sample_rate=96000); check("another number is not taken",c.get(S)["broadcast"]["sample_rate"]==0)
cast(sample_rate=48000); check("the station has to start again",c.get(S)["needs_restart"]); check("it does not change under who is listening",heard(get(f"/listen/{NAME}/m-flac",4))[0]==44100)

print("== 48")
on=[]; over=[]; threading.Thread(target=lambda: on.append(get(f"/listen/{NAME}/m-mp3",120,lambda: bool(over))),daemon=True).start(); time.sleep(2)
lists=[]; going=True
def follow(): # a player of the automatic quality
    while going:
        t=c2.req("GET",f"/hls/{NAME}/"+q2); n=[int(x) for x in re.findall(r"_(\d+)\.(?:aac|m4s)\n",t.decode())] if isinstance(t,bytes) else []; n and lists.append((n,t.count(b"#EXT-X-DISCONTINUITY\n"))); time.sleep(.7)
c2=C(); q2=[x for x in c2.req("GET",f"/hls/{NAME}/live.m3u8").decode().split("\n") if x and x[0]!="#"][-1]; threading.Thread(target=follow,daemon=True).start(); time.sleep(6)
for d in (True,False): check("on air",start(sample_rate=48000,encode_on_demand=d)); all_kinds(48000,"48, "+("on demand" if d else "always encoded"))
going=False; ends=[n[-1] for n,_ in lists]; check("the pieces of the automatic quality go on from the same number",all(b>=a for a,b in zip(ends,ends[1:])) and all(n==list(range(n[0],n[0]+len(n))) for n,_ in lists) and ends[-1]-ends[0]>10,ends[::5]); check("and the list says where the new rate begins",1 in [k for _,k in lists],[k for _,k in lists][::5])
check("the page is told",c.get(P+"/nowplaying").get("sample_rate")==48000)
over.append(1); wait(lambda: on,30); tail=on[0][-60000:] if on else b""; check("who was listening goes on, at the new rate",abs(heard(tail,.5)[1]+14)<2 and heard(tail,.5)[0]==48000,heard(tail,.5) if tail else "")
r,a,z=heard(hls(),.5); check("HLS",r==48000 and abs(a+14)<1.5,(r,a,z)); start(low_delay=True); r,a,z=heard(hls(),.5); check("HLS in bits",r==48000 and abs(a+14)<1.5,(r,a,z))
for x in ("soft","radio","voice","ear"): check(f"{x}: on air",start(low_delay=False,processing=x,ear={"eq":[3,-4,2,-3,5,4],"squeeze":[6,4,8],"speed":6,"louder":2,"even":False})); r,a,z=heard(get(f"/listen/{NAME}/m-mp3",5)); check(f"{x}: it has sound",r==48000 and -40<a<0,(r,a,z))
start(processing="none",crossfade_type="smart",crossfade_seconds=3,loudness_enabled=True); r,a,z=heard(get(f"/listen/{NAME}/m-mp3",5)); check("crossfades and one volume: it has sound",r==48000 and -30<a<0,(r,a,z))

print("== live")
start(crossfade_type="none",loudness_enabled=False); c.post(S+"/streamers",{"username":"t165dj","password":"secret999","display_name":"Dj"})
for hz in (44100,48000):
    time.sleep(2); d=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=3000:d=40:r={hz}","-af","volume=4dB","-ac","2","-c:a","libmp3lame","-b:a","192k","-content_type","audio/mpeg","-f","mp3",f"icecast://t165dj:secret999@{HOST}:8000/{NAME}"],stderr=subprocess.DEVNULL)
    on=wait(lambda: c.get(P+"/nowplaying")["live"]["active"],25); time.sleep(5); raw=get(f"/listen/{NAME}/m-mp3",5); open(T+"x.bin","wb").write(raw); pcm=ff("-i",T+"x.bin","-ss","2","-t","1","-ac","2","-ar","48000","-f","s16le","-",stdout=subprocess.PIPE).stdout
    check(f"a show at {hz}: at its own pitch",on and level(pcm,3000,48000)>-30,(on,level(pcm,3000,48000))); d.kill(); wait(lambda: not c.get(P+"/nowplaying")["live"]["active"],30)

print("== and back")
check("on air",start(sample_rate=0)); all_kinds(44100,"back to 44.1"); check("the page does not speak of it",c.get(P+"/nowplaying").get("sample_rate") is None)
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); done()
