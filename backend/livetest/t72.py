"""An update that listeners do not notice: the sound goes on, frame after frame, while OpenRegia is replaced. Somebody outside stops and
starts it when /tmp/t72.go appears. With "sounds", "sounds-demand" and
"sounds-radio" every address has a sound of its own, and keeps it."""
from lib import *
import array, bisect, itertools, math, re, socket, struct, threading, urllib.parse, uuid
c=admin(); DOOR=os.environ.get("DOOR","openregia-ci-carrier"); MODE=sys.argv[1] if len(sys.argv)>1 else "plain"; RATE=11025; DEMAND=MODE in ("demand","sounds-demand","sounds-radio"); SOUNDS=MODE.startswith("sounds")
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
# ---- a station whose tracks are tones that climb: a sample too many or too few makes a click, and the pitch tells where one is
name="update-"+MODE
c.delete(f"/api/stations/{name}?confirm={name}&files=1")
st=c.post("/api/stations",{"name":name}); S=f"/api/stations/{st['id']}"
LONG=[47,53,44,58,49,51,46,55]
def tone(i): return 300+90*i,20 # Hz at the beginning, and how many more every second
for i,n in enumerate(LONG):
    a,k=tone(i); f=f"/tmp/t72-{i}.flac"
    subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='0.35*sin(2*PI*({a}*t+{k}/2*t*t))|0.35*sin(2*PI*({a}*t+{k}/2*t*t))':s=44100:d={n}","-metadata",f"title=Tone {i}","-metadata","artist=Test",f],check=True)
    b=open(f,"rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"tone-{i}.flac","dir":""}),raw=b,want=200)
b=c.get(S)["broadcast"]; b.update({"crossfade_type":"normal","crossfade_seconds":2,"loudness_enabled":False,"auto_cue":False,"encode_on_demand":DEMAND,"low_delay":DEMAND,"hls_segment":4,"processing":"radio" if MODE=="radio" else "none"})
def ear(louder,eq=(0,)*6,squeeze=(0,)*3): return {"eq":list(eq),"squeeze":list(squeeze),"speed":5,"louder":louder,"even":False}
if SOUNDS: b.update({"processing":"radio" if MODE=="sounds-radio" else "ear","ear":ear(4),"hls_sound":"ear","hls_ear":ear(-2)})
LOUD={"mp3":-5,"mp3 titles":-5,"aac":-15,"aacplus":-9,"pieces":-11,"new pieces":-11,"new mp3":-5,"new aac":-15} if SOUNDS else {} # dB, for each address. Who wakes one hears the station at first. The tones are at -9, and Opus has an equalizer and a compressor: how loud it is follows the pitch
if MODE=="sounds-radio": LOUD={k:v for k,v in LOUD.items() if "mp3" not in k}
c.put(S,{"broadcast":b,"enable_hls":True,"back_minutes":15})
ms=c.get(S+"/mounts"); ms=ms if isinstance(ms,list) else ms["mounts"]
for m in ms[1:]: c.delete(f"{S}/mounts/{m['id']}")
main=ms[0]["name"]
for n,f,k in (("high.aac","aac",96),("small.aac","aacplus",48),("open.opus","opus",64)):
    c.post(S+"/mounts",{"name":n,"format":f,"bitrate":k,**({"sound":"plain"} if f=="aacplus" else {"sound":"ear","ear":ear(-6) if f=="aac" else ear(-3,(4,-3,3,-4,2,0),(5,7,5))} if SOUNDS else {})})
print("   ",[(m["name"],m["format"],m["bitrate"]) for m in (lambda x:x if isinstance(x,list) else x["mounts"])(c.get(S+"/mounts"))])
c.post(S+"/restart"); wait(lambda: c.get(S+"/overview")["status"]["running"])
check("on air",wait(lambda: "Tone" in json.dumps(c.get(f"/api/public/{name}/nowplaying")["now"]),40),c.get(S+"/overview"))

class Ear(threading.Thread):
    """Somebody who listens, through the door of the carrier."""
    def __init__(s,path,titles=False,quiet=False):
        super().__init__(daemon=True); s.t0=time.time(); s.path,s.titles,s.data,s.said,s.gone,s.head,s.slow,s.at=path,titles,b"",[],0,{},0,[]; s.start()
    def run(s):
        k=socket.create_connection((DOOR,8000),timeout=40); s.k=k
        k.sendall(f"GET /listen/{name}/{s.path} HTTP/1.1\r\nHost: x\r\nUser-Agent: Ear/{s.path}{'t' if s.titles else ''}\r\n{'Icy-MetaData: 1' if s.titles else 'X: 1'}\r\n\r\n".encode())
        f=k.makefile("rb"); s.head={"":f.readline().decode().strip()}
        for l in iter(f.readline,b"\r\n"):
            if not l: break
            a,_,v=l.decode().partition(":"); s.head[a.lower()]=v.strip()
        step=int(s.head.get("icy-metaint",0)) or 4096; last=time.time()
        while True:
            try: b=f.read(step) if s.titles else f.read1(step)
            except Exception as e: s.gone=time.time(); s.why=repr(e); return
            if not b: s.gone=time.time(); s.why="closed"; return
            s.slow=max(s.slow,time.time()-last); last=time.time(); s.data+=b; s.at.append((last,len(s.data)))
            if s.titles:
                n=f.read(1)
                if n and n[0]: s.said.append(f.read(n[0]*16).rstrip(b"\0").decode())
    def stop(s): s.k.close()

def paged(b):
    """How long the sound in the first bytes of an Ogg lasts: what its pages say, since each weighs as it likes."""
    ends,secs,i,base,last=[0],[0],0,0,0
    while (i:=b.find(b"OggS",i))>=0 and i+27<len(b):
        k=b[i+26]; size=27+k+sum(b[i+27:i+27+k]); at=struct.unpack("<q",b[i+6:i+14])[0]
        if b[i+5]&2: base,last=base+last,0 # another track begins, and counts from zero
        if at>last: last=at
        i+=size; ends.append(i); secs.append((base+last)/48000)
    zero=next((s for s in secs if s>0),0)
    return lambda n: max(secs[bisect.bisect_right(ends,n)-1]-zero,0)

class Pieces(threading.Thread):
    """Somebody who listens by pieces, as an iPhone does."""
    def __init__(s,q):
        super().__init__(daemon=True); s.q,s.got,s.bad,s.end,s.init=q,{},[],False,None; s.start()
    def get(s,p):
        h=http.client.HTTPConnection(DOOR,8080,timeout=12)
        h.request("GET",f"/hls/{name}/{p}",headers={"User-Agent":"Pieces/"+s.q}); r=h.getresponse(); return r.status,r.read()
    def run(s):
        while not s.end:
            try:
                code,l=s.get(s.q+".m3u8"); l=l.decode() if code==200 else ""
                if code!=200: s.bad.append((time.time(),code))
                m=re.search(r'MAP:URI="(.*?)"',l)
                if m and not s.init: s.init=s.get(m[1])[1]
                for x in re.findall(r"^\S+_(\d+)\.(?:aac|m4s)$",l,re.M):
                    if int(x) not in s.got:
                        f=next(y for y in l.splitlines() if y.endswith((f"_{x}.aac",f"_{x}.m4s"))); code,b=s.get(f)
                        if code==200: s.got[int(x)]=b
                        else: s.bad.append((f,code))
            except Exception as e: s.bad.append((time.time(),repr(e)))
            time.sleep(1)

files=0
def whole(b):
    """Without the frame that was arriving when the test hung up."""
    e=b.rfind(b"\xff\xf1",0,len(b)-7) if b.rfind(b"\xff\xf1")>0 else -1
    return b[:e] if e>0 else b
def heard(data,kind):
    if kind=="aac": data=whole(data)
    global files; files+=1; f=f"/tmp/t72-{files}.{kind}"; open(f,"wb").write(data)
    p=subprocess.run(["ffmpeg","-v","error","-i",f,"-f","s16le","-ar",str(RATE),"-ac","1","-"],capture_output=True)
    return array.array("h",p.stdout),[l for l in p.stderr.decode().splitlines() if "create or replace stream" not in l and not ("backstep" in l or "Error submitting" in l and kind=="mp3")] # a new MP3 encoder begins with frames that count on others
def listen(x,label,clicks=0,skip=1.5):
    """What one hears: which tracks, and where the sound is not that of a tone that climbs."""
    w=RATE//20; spots=[]; pitch=[]
    for i in range(int(skip*RATE),len(x)-w-2,w):
        y=x[i:i+w+2]
        if max(y)<400: pitch.append((i/RATE,0,0)); continue
        num=sum((y[j]+y[j+2])*y[j+1] for j in range(w)); den=2*sum(y[j+1]*y[j+1] for j in range(w)) or 1
        k=max(-1,min(1,num/den)); hz=math.acos(k)*RATE/2/math.pi; off=max(abs(y[j]-2*k*y[j+1]+y[j+2]) for j in range(w))
        pitch.append((i/RATE,hz,off/max(y)))
    return pitch
def loud(x,label,s,skip=1.5):
    """Whether one always hears the sound of that address, and never a step from one to another."""
    if DEMAND and label[:3]!="new": skip=18
    w=RATE//20; l=[(i/RATE,10*math.log10(max(sum(v*v for v in x[i:i+w])/w*2,1))-90.31) for i in range(int(skip*RATE),len(x)-w,w)]; alone=lambda t: any(a+2.6<t<b-2.6 for a,_,b,_ in s); mid=lambda y: sorted(v for _,v in y)[len(y)//2]
    steps=[(round(l[n][0],2),round(mid(l[n:n+6])-mid(l[n-6:n]),1)) for n in range(6,len(l)-6) if alone(l[n-6][0]) and alone(l[n+5][0]) and abs(mid(l[n:n+6])-mid(l[n-6:n]))>1]
    check("no step in the level",not steps,steps[:8])
    if label in LOUD: # a slow computer may have no time to prepare every sound: then an address goes over to that of the station, little by little
        most=LOUD["mp3"] if "mp3" in LOUD and os.environ.get("CI") else LOUD[label]
        off=[(round(t,2),round(v,1)) for t,v in l if alone(t) and not LOUD[label]-1.3<=v<=max(LOUD[label],most)+1.3]; check(f"always its own sound, {LOUD[label]} dB",not off,(len(off),off[:4],off[-2:]))
def story(p):
    """The tracks in order, from when to when, with the jumps inside each."""
    out=[]; here=None; odd=0
    for t,hz,off in p:
        if not hz: continue
        # the same pitch may belong to several tracks: who goes on from before wins
        if here:
            i,t0=here; a,k=tone(i); want=a+k*(t-t0)
            if abs(hz-want)<6: out[-1][2]=t; out[-1][3].append((t,(hz-want)/k)); odd=0; continue
            odd+=1
            if odd<3: continue # one moment is not another track
            odd=0
        for i in range(len(LONG)):
            a,k=tone(i); s=(hz-a)/k
            if -0.3<s<LONG[i]+.3 and (not here or s<4):
                here=(i,t-s); out.append([t,i,t,[]]); break
    return [x for x in out if x[2]-x[0]>3] # where two tracks fade one into the other there are two pitches at once
def jumps(s):
    """Where the tone is earlier or later than it was a moment before, and stays so."""
    out=[]; mid=lambda l: sorted(l)[len(l)//2]
    for a,i,b,l in s:
        for n in range(10,len(l)-10):
            t=l[n][0]
            if t-a<1 or b-t<2.5: continue
            d=mid([v for _,v in l[n:n+10]])-mid([v for _,v in l[n-10:n]])
            if abs(d)>.012 and not (out and t-out[-1][0]<1): out.append((round(t,2),round(d*1000)))
    return out

time.sleep(15) # so that there is something to give to who arrives
ears={"mp3":Ear(main),"mp3 titles":Ear(main,True),"aac":Ear("high.aac"),"aacplus":Ear("small.aac"),"opus":Ear("open.opus")}
qs=re.findall(r"^(\S+)\.m3u8$",c.get(f"/hls/{name}/live.m3u8").decode(),re.M); hls=Pieces(qs[-1])
time.sleep(25)
live=lambda: c.get(S+"/reports/listeners/live")
before=live(); check("everybody is here",len(before)>=6,len(before))
djs=[]
def dj():
    """A DJ whose program connects again every time it falls, as they all do."""
    while djs is not None and len(djs)<60:
        p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","aevalsrc='0.35*sin(2*PI*2600*t)|0.35*sin(2*PI*2600*t)':s=44100","-c:a","libmp3lame","-b:a","128k","-f","mp3","-content_type","audio/mpeg",f"icecast://mary:secret999@{DOOR}:8000/{name}"],stderr=subprocess.DEVNULL); djs.append(p); p.wait(); time.sleep(3)
on=lambda: (c.get(S+"/overview").get("live") or {}).get("name")
if MODE=="live":
    c.post(S+"/streamers",{"username":"mary","password":"secret999","display_name":"Mary Rivers","is_active":True},want=201); threading.Thread(target=dj,daemon=True).start(); check("the DJ is on air",wait(on,30),""); time.sleep(8)
open("/tmp/t72.go","w").write("now"); t0=time.time(); print("    waiting for somebody to stop OpenRegia")
def up():
    try: k=C(); r=k.get("/api/status"); return k.status==200 and "setup_done" in r
    except Exception: return False
while up() and time.time()-t0<100: time.sleep(.2)
off=time.time(); check("it went away",time.time()-t0<100); print(f"    gone after {off-t0:.1f} s")
time.sleep(1); late={"mp3":Ear(main),"aac":Ear("high.aac",True)}; lateh=Pieces(qs[0])
check("it is back",wait(lambda: (not up()) or None,1,.1) is None or wait(up,90 if MODE not in ("long","twice") else 420),"")
def steady(n):
    """Up, and still up after some seconds: a version that goes back to the one before starts twice."""
    return up() and all(not time.sleep(1) and up() for _ in range(n))
wait(lambda: steady(1 if MODE not in ("long","twice") else 25 if MODE=="long" else 45),300,.2); back=time.time(); print(f"    away for {back-off:.1f} s"); c=admin()
n=wait(lambda: len(live())>=8 and not any(e.gone for e in ears.values()) and len(live()),70); check("the listeners are still counted",n,len(live()))
time.sleep(75 if MODE not in ("long","twice") else 200)
after=live(); now=time.time()
old={(x["user_agent"],x["started_at"][:19]) for x in before}; new={(x["user_agent"],x["started_at"][:19]) for x in after}
check("the same people, since the same moment",old<=new,(old-new,new))
hls.end=lateh.end=True
if MODE=="live":
    check("the DJ is on air again",on(),"")
    for k,x in [(k,heard(e.data,{"aacplus":"aac"}.get(k.split()[-1],k.split()[-1]) if "titles" not in k else "mp3")[0]) for k,e in ears.items()]+[("pieces",heard((hls.init or b"")+b"".join(hls.got[n] for n in sorted(hls.got)),"mp4" if hls.init else "aac")[0])]:
        p=listen(x,k); w=[]
        for t,hz,_ in p:
            v="DJ" if abs(hz-2600)<15 else "music" if hz else "-"
            if w and w[-1][0]==v: w[-1][2]=t
            else: w.append([v,t,t])
        w=[[v,round(a,1),round(b-a,1)] for v,a,b in w if b-a>.4]; print("==",k,w); check("the DJ, the music meanwhile, and the DJ again",[v for v,_ in itertools.groupby(x[0] for x in w if x[0]!="-")][-3:]==["DJ","music","DJ"],w); check("no hole",all(d<2.6 for v,_,d in w if v=="-"),w)
    for k,e in ears.items(): check(f"{k}: connected all the time",not e.gone,e.gone)
    djs=None; done(); sys.exit()
for k,e in list(ears.items())+[("new "+k,e) for k,e in late.items()]:
    print("==",k); gone=e.gone; e.stop(); kind=k.split()[-1] if "titles" not in k else "mp3"; kind={"aacplus":"aac"}.get(kind,kind)
    check("connected all the time",not gone,(gone and gone-off,getattr(e,"why","")))
    open(f"/tmp/t72-{k.replace(chr(32),chr(45))}.bin","wb").write(e.data)
    x,err=heard(e.data,kind); p=listen(x,k); s=story(p); tot=len(x)/RATE
    a=e.at; each=1/float(e.head["icy-br"])/125 if kind=="mp3" else len(x)/RATE/a[-1][1]; long=paged(e.data) if kind=="opus" else lambda n: n*each
    left=[(a[n][0],long(a[n-1][1])-(a[n][0]-a[0][0])) for n in range(1,len(a))]; aside=min([v for t,v in left if t-a[0][0]>1],default=9) # what a player that began at once still has, before more arrives
    check("the player always has some sound aside",aside>(.2 if kind=="opus" else .8),(round(aside,2),round(e.slow,2))); print(f"    at least {aside:.1f} s aside, {e.slow:.1f} s the longest wait")
    if "-v" in sys.argv: # how it goes up and down
        left=[(t-off,v) for t,v in left]; print("    aside, second by second from the cut:"," ".join(f"{s}:{min((v for x,v in left if s<=x<s+1),default=-99):.1f}" for s in range(int(left[0][0]),int(left[-1][0]),1)))
    print(f"    {tot:.1f} s heard, tracks {[(i,round(a,1),round(b,1)) for a,i,b,_ in s]}")
    check("nothing wrong inside",not err,err[:3])
    inside=jumps(s); check("no sound too many or too few",not inside,inside[:8])
    if SOUNDS: loud(x,k,s)
    quiet=[round(t,2) for t,hz,_ in p if not hz]; check("no silence",len(quiet)<=(3 if MODE!="twice" else 5),quiet[:20]); print("    silence:",quiet)
    near=lambda t: any(x-e.t0-6<t<x-e.t0+16 for x in (off,back)) or MODE=="twice" and e.t0+t<back+16 # where the sound changes hands
    clicks=[(round(t,2),round(o,2)) for (t,hz,o) in p if hz and o>.25 and not any(abs(t-a)<2.6 or abs(t-b)<2.6 for a,_,b,_ in s)]; check("no clicks",not clicks,clicks[:8])
    order=[i for _,i,_,_ in s][1:]; check("no track twice in a row",all(a!=b for a,b in zip(order,order[1:])),order)
    if e.titles: print("   ",e.said); check("the titles go on",len(e.said)>=2 and all("Tone" in t for t in e.said if "=" in t and "''" not in t),e.said)
for k,h in (("pieces",hls),("new pieces",lateh)):
    print("==",k); ns=sorted(h.got); check("every number, none missing",ns and ns==list(range(ns[0],ns[-1]+1)),ns); check("nobody is told to go away",len(h.bad)<=(0 if k=="pieces" else 2),h.bad[:6])
    x,err=heard((h.init or b"")+b"".join(h.got[n] for n in ns),"mp4" if h.init else "aac"); p=listen(x,k); s=story(p); print(f"    {len(x)/RATE:.1f} s, tracks {[(i,round(a,1),round(b,1)) for a,i,b,_ in s]}")
    inside=jumps(s); check("no sound too many or too few",not inside,inside[:8])
    if SOUNDS: loud(x,k,s)
h=c.get(S+"/reports/timeline?limit=12"); h=h if isinstance(h,list) else h["rows"]; t=[(x["title"],x["started_at"][11:19],round(x.get("duration") or 0)) for x in h]; print("   ",t[:8])
check("every track is in the history once",all(a[0]!=b[0] for a,b in zip(t,t[1:])),t[:8])
done()
