"""An update that who watches a live does not notice: the same connection, one clock, pictures that are always new, a sound that goes on.
Somebody outside replaces the container of OpenRegia when /tmp/t196.go appears, as an update does ("crash": without a word).
  t196.py update|crash|long [far] [with=h264_nvenc,hevc_nvenc] [times=10] [quality=720] [codec=hevc] [frames=60]"""
from lib import *
import array, hashlib, itertools, math, threading, urllib.parse, uuid
c=admin(); MODE=sys.argv[1]; FAR="far" in sys.argv; opt=dict(a.split("=") for a in sys.argv[1:] if "=" in a); TIMES=int(opt.get("times",1)); QUALITY=opt.get("quality","720"); CODEC=opt.get("codec",""); GO="/tmp/t196.go"; RATE=11025; HW=["-hwaccel","cuda"] if "nvenc" in opt.get("with","") else [] # a card that makes the video can read it too
def wait(f,t=60,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
# ---- a station whose tracks are tones that climb: the pitch tells which moment of the broadcast is on, a sample too many makes a click
name="live-update"; LONG=[61,67,58,71,64,69]
def tone(i): return 300+110*i,20 # Hz at the beginning, and how many more every second
st=next((x for x in c.get("/api/stations") if x["short_name"]==name),None)
if not st:
    st=c.post("/api/stations",{"name":name}); S=f"/api/stations/{st['id']}"
    for i,n in enumerate(LONG):
        a,k=tone(i); f=f"/tmp/t196-{i}.flac"
        subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='0.35*sin(2*PI*({a}*t+{k}/2*t*t))|0.35*sin(2*PI*({a}*t+{k}/2*t*t))':s=44100:d={n}","-metadata",f"title=Tone {i}","-metadata","artist=Test",f],check=True)
        b=open(f,"rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"tone-{i}.flac","dir":""}),raw=b,want=200)
    b=c.get(S)["broadcast"]; b.update({"crossfade_type":"normal","crossfade_seconds":2,"loudness_enabled":False,"auto_cue":False,"processing":"none"}); c.put(S,{"broadcast":b})
S=f"/api/stations/{st['id']}"
for l in c.get(S+"/lives"): c.delete(f"{S}/lives/{l['id']}")
c.put(S+"/video",{"one_video":False}); c.post(S+"/restart"); check("on air",wait(lambda: "Tone" in json.dumps(c.get(f"/api/public/{name}/nowplaying")["now"]),60),"")

class Platform(threading.Thread):
    """A pretend platform. It writes down every piece of the stream, and the moment it arrived."""
    def __init__(s,port,name):
        super().__init__(daemon=True); s.name2,s.seen,s.f,s.end,s.log=name,[],f"/tmp/t196-{name}.flv",0,f"/tmp/t196-{name}.err"
        s.p=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{port}/live/x","-c","copy","-copyts","-flush_packets","1","-f","flv","pipe:1"],stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=open(s.log,"w")); s.start()
    def run(s):
        r=s.p.stdout; o=open(s.f,"wb"); o.write(r.read(13))
        while True:
            h=r.read(11)
            if len(h)<11: break
            n=int.from_bytes(h[1:4],"big"); b=r.read(n+4); o.write(h+b)
            if h[0] in (8,9) and b[1]==1 or h[0]==9 and b[0]&0x80 and b[0]&15 in (1,3): s.seen.append((h[0],int.from_bytes(h[4:7],"big")|h[7]<<24,time.time(),hashlib.md5(b[1:n]).digest() if n>60 else None,b[0]>>4&7==1))
        o.close(); s.end=time.time()
computer=Computer(c,S,opt.get("with","libx264,libx265")) if FAR else None
ps=[Platform(1961,"telegram")]+([Platform(1962,"big")] if QUALITY!="720" or CODEC else []); time.sleep(1); H="openregia-ci-tool"
if len(ps)>1: c.post(S+"/lives",{"platform":"custom","name":"big","address":f"rtmp://{H}:1962/live","key":"x","quality":QUALITY,"codec":CODEC,"frames":opt.get("frames","")})
else: c.post(S+"/lives",{"platform":"telegram","name":"telegram","address":f"rtmp://{H}:1961/live","key":"x","quality":"720"})
if len(ps)>1: ps.pop(0).p.kill()
on=lambda: all(x["status"]=="on_air" for x in c.get(S+"/lives"))
check("on air",wait(on,90),c.get(S+"/lives"))
if computer: check("the computer makes it",wait(lambda: computer.now()["works"],60),open("/tmp/far.log").read()[-400:])
time.sleep(25)
up=lambda: C().get("/api/status") is not None
def alive():
    try: k=C(); r=k.get("/api/status"); return k.status==200 and "setup_done" in r
    except Exception: return False
def stale(p,since):
    """When the pictures begin to be ones already seen, and when they are new again."""
    first,last=stale_in(p,since,time.time()); return (first,last) if time.time()-last>3 else (first,0)
def stale_in(p,since,till):
    old,first,last,n,far,run={},0,0,0,0,0 # the same pictures in the same order: one alone may be the same because nothing moves
    for k,_,t,h,_ in list(p.seen):
        if k!=9: continue
        n+=1
        if not h or t>till: continue
        back=n-old[h] if h in old else 0; run=run+1 if back and back==far else 1; far=back; old[h]=n
        if t>since and back>5 and run>3: first,last=first or t,t
    return first,last
events=[]
for n in range(TIMES):
    e={"go":time.time()}; open(GO,"w").write("kill" if MODE=="crash" else "stop")
    wait(lambda: not alive(),100,.05); e["down"]=time.time(); wait(alive,200,.05); e["up"]=time.time(); events.append(e); c=admin()
    wait(lambda: time.time()-e["up"]>8 and all(p.end or not stale(p,e["go"])[0] or stale(p,e["go"])[1] for p in ps),60); wait(on,60)
    if computer: wait(lambda: computer.now()["works"],60)
    time.sleep(float(opt.get("pause",15))+(n*7.3)%11) # every time at another point of a track, and of a group of pictures
for l in c.get(S+"/lives"): c.delete(f"{S}/lives/{l['id']}")
wait(lambda: all(p.end for p in ps),15)
if computer: computer.end()
# ---- what each platform received
for p in ps:
    print("==",p.name2); check("nothing strange came in",not [l for l in open(p.log) if "Connection" not in l and "nput/output" not in l],open(p.log).read()[:400])
    zero=min(t-at/1000 for _,at,t,_,_ in p.seen[200:])
    for kind,what,most in ((8,"sound",60),(9,"pictures",200)):
        x=[(at,t) for k,at,t,_,_ in p.seen if k==kind]; d=[(b[0]-a[0],round(a[1]-events[0]["go"],1)) for a,b in zip(x,x[1:])]
        check(f"{what}: one clock that never stops and never goes back, for {(x[-1][0]-x[0][0])/1000:.0f} seconds",min(d)[0]>0 and max(d)[0]<=most,(min(d),max(d)))
        late=[(t-at/1000-zero,t) for at,t in x]; print(f"    {what}: a player needs {max(v for v,t in late if t>events[0]['go']-5)-min(v for v,t in late if t>events[0]['go']-5):.2f} s of reserve; before the first update {(lambda l: max(l)-min(l))([v for v,t in late if events[0]['go']-15<t<events[0]['go']]):.2f}")
    by={}
    for at,t in x: by.setdefault(int(t-events[0]["go"]),[]).append(t-at/1000-zero)
    mids={s:sorted(v)[len(v)//2] for s,v in by.items()}; moves=[(s,round(mids[s],2)) for s in sorted(mids) if s-1 in mids and abs(mids[s]-mids[s-1])>.08]
    if moves: print(f"    how late the pictures arrive changes (after s, s): {moves[:24]}")
    r=subprocess.run(["ffmpeg","-v","warning",*HW,"-i",p.f,"-map","0","-f","null","-"],capture_output=True,text=True).stderr.strip(); check("a player has nothing to complain about",not r,r[:600])
    # the pictures, very small: how far each is from the one that was on when the update began
    W,HH=64,36; v=subprocess.run(["ffmpeg","-v","error",*HW,"-i",p.f,"-vf",f"scale={W}:{HH}:flags=area,format=gray","-fps_mode","passthrough","-f","rawvideo","-"],capture_output=True).stdout; N=W*HH; shots=[v[i:i+N] for i in range(0,len(v)-N+1,N)]; at=[t for k,_,t,_,_ in p.seen if k==9]
    far=lambda a,b: sum(abs(x-y) for x,y in zip(a,b))/N
    for n,e in enumerate(events):
        first,last=stale_in(p,e["go"],events[n+1]["go"] if n+1<len(events) else time.time()); i=max(j for j,t in enumerate(at) if t<e["go"]); before=shots[i]
        away=[t for j,t in enumerate(at[i:len(shots)],i) if t<(events[n+1]["go"] if n+1<len(events) else e["go"]+120) and far(shots[j],before)>float(opt.get("card",9))]
        e["card"]=(away[-1]-away[0]) if away else 0; e["old"]=(last-first) if first and last else 0
        print(f"    change {n+1}: OpenRegia stops after {e['down']-e['go']:.1f} s and is away for {e['up']-e['down']:.1f}; pictures already seen for {e['old']:.1f} s, until {last-e['go'] if last else 0:.1f} s from the beginning; another picture for {e['card']:.1f} s")
    check("people never see anything else",MODE=="long" or all(e["card"]==0 for e in events),[e["card"] for e in events])
    if MODE=="update": check("nor something they have already seen",all(e["old"]==0 for e in events),[round(e["old"],1) for e in events])
    x=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",p.f,"-vn","-f","s16le","-ar",str(RATE),"-ac","1","-"],capture_output=True).stdout); w=RATE//20; zero=next(t for k,_,t,_,_ in p.seen if k==8)
    pitch=[]
    for i in range(0,len(x)-w-2,w):
        y=x[i:i+w+2]
        if max(y)<400: pitch.append((i/RATE,0,0)); continue
        k=max(-1,min(1,sum((y[j]+y[j+2])*y[j+1] for j in range(w))/(2*sum(y[j+1]*y[j+1] for j in range(w)) or 1))); pitch.append((i/RATE,math.acos(k)*RATE/2/math.pi,max(abs(y[j]-2*k*y[j+1]+y[j+2]) for j in range(w))/max(y)))
    mid=lambda l: sorted(l)[len(l)//2]; turns=[5.5*(j-i)-(n-x) for x in (0,2) for i,n in enumerate(LONG) for j in range(len(LONG)) if j!=i] # with the crossfade, or without: see liq.Stock
    for n,e in enumerate(events):
        a,b=e["go"]-zero-3,e["up"]-zero+45; l=[q for q in pitch if a<q[0]<b]; quiet=sum(1 for q in l if not q[1])*.05; l=[q for q in l if q[1]]; base=mid([q[2] for q in l]) if l else 0; jumps,tracks=[],[]; where=lambda q: q[1]/20-q[0]
        for j in range(60,len(l)-60): # a second of sound, two seconds before and two after: in between two tracks may be on together
            d=mid([where(q) for q in l[j+40:j+60]])-mid([where(q) for q in l[j-60:j-40]]); t=l[j][0]-e["go"]+zero
            if abs(d)<.012: continue
            if any(abs(d-k)<.06 for k in turns): tracks.append(t)
            else: jumps.append((t,d))
        jumps=[(round(t,1),round(d*1000)) for t,d in jumps if not any(abs(t-u)<1.2 for u in tracks)][::20]
        clicks=[(round(q[0]-e["go"]+zero,1),round(q[2],3)) for q in l if q[2]>max(3*base,.02) and not any(abs(q[0]-e["go"]+zero-u)<2.5 for u in tracks)]
        print(f"    change {n+1}: silent for {quiet:.2f} s, jumps (after s, ms) {jumps[:8]}, clicks (usually {base:.3f}) {clicks[:12]}, a new track after {[round(u) for u in tracks[::40]]}"); e["quiet"],e["jumps"]=quiet,jumps
    if MODE=="update": check("the music goes on, and never jumps",all(e["quiet"]<.1 and not e["jumps"] for e in events),[(round(e["quiet"],2),e["jumps"][:4]) for e in events])
c.delete(f"/api/stations/{name}?confirm={name}&files=1") if "keep" not in sys.argv else None
done()
