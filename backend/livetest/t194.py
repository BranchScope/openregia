"""An update for everybody but the lives and the calls: who listens, who opens a page, who writes in the control panel, who already has a page
   open. The container is replaced with one of another image, as an update does, a few times in moments nobody chose. Then it falls without a
   word, then it stays away for long, and at last the carrier itself is replaced. Somebody outside does it: all.sh, when /tmp/t194.go says what."""
from lib import *
import array, math, random, re, threading, uuid
c=admin(); DOOR=os.environ.get("DOOR","openregia-ci-carrier"); RATE=11025; TIMES=int(dict(a.split("=") for a in sys.argv[1:] if "=" in a).get("times",3)); ONLY=[a for a in sys.argv[1:] if "=" not in a]; NAME="update-door"; WAITING=1900; random.seed(194)
def wait(f,t=60,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
# ---- a station of tones without a moment of silence, and a waiting music that nobody can mistake for them
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); st=c.post("/api/stations",{"name":NAME}); S=f"/api/stations/{st['id']}"
def track(name,hz,secs):
    f=f"/tmp/t194-{name}.flac"; subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='0.3*sin(2*PI*{hz}*t)|0.3*sin(2*PI*{hz}*t)':s=44100:d={secs}","-metadata",f"title={name}","-metadata","artist=Test",f],check=True)
    b=open(f,"rb").read(); return c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name+".flac","dir":""}),raw=b,want=200)
for i,n in enumerate((31,37,43,34,41)): track(f"tone-{i}",300+70*i,n)
track("waiting",WAITING,40); time.sleep(2)
song=wait(lambda: next((m for m in c.get(S+"/media?flat=1&q=waiting")["files"] if "waiting" in m["path"]),None)); pl=f"{S}/playlists/{c.get(S+'/playlists')[0]['id']}/songs"; c.post(pl+"/remove",{"ids":[x["id"] for x in c.get(pl) if x["title"]=="waiting"]},want=200); check("the waiting track is not in the programming",len(c.get(pl))==5,len(c.get(pl))); c.delete(S+"/queue") # it may have been chosen already
b=c.get(S)["broadcast"]; b.update({"crossfade_type":"normal","crossfade_seconds":2,"loudness_enabled":False,"auto_cue":False,"encode_on_demand":False,"processing":"none"})
WORDS="Back after the <news>"; c.put(S,{"broadcast":b,"meanwhile":{"play":"track","media_id":song["id"],"words":WORDS}},want=200)
check("the waiting music is the track it was told",c.get(S)["meanwhile"]=={"play":"track","media_id":song["id"],"playlist_id":0,"words":WORDS},c.get(S).get("meanwhile"))
ms=c.get(S+"/mounts"); ms=ms if isinstance(ms,list) else ms["mounts"]
for m in ms[1:]: c.delete(f"{S}/mounts/{m['id']}")
for n,f,k in (("b.aac","aac",96),("c.opus","opus",64)): c.post(S+"/mounts",{"name":n,"format":f,"bitrate":k})
MOUNTS={ms[0]["name"]:"mp3","b.aac":"aac","c.opus":"ogg"}; c.post(S+"/restart"); check("on air",wait(lambda: "tone" in json.dumps(c.get(f"/api/public/{NAME}/nowplaying")["now"]),60))

class Ear(threading.Thread):
    """Somebody who listens, and connects again when the line drops, as a player does."""
    def __init__(s,path): super().__init__(daemon=True); s.path,s.lines,s.end=path,[],False; s.start()
    def run(s):
        while not s.end:
            l={"t":time.time(),"at":[],"data":b"","gone":0,"code":""}
            try:
                k=socket.create_connection((DOOR,8000),timeout=40); s.k=k; k.sendall(f"GET /listen/{NAME}/{s.path} HTTP/1.1\r\nHost: x\r\nUser-Agent: Ear194\r\n\r\n".encode()); f=k.makefile("rb"); l["code"]=f.readline().decode().strip()
                while f.readline() not in (b"\r\n",b""): pass
                s.lines.append(l)
                while not s.end and (b:=f.read1(8192)): l["data"]+=b; l["at"].append((time.time(),len(l["data"])))
            except OSError as e: l["why"]=repr(e)
            l["gone"]=time.time(); time.sleep(.2)
class Asker(threading.Thread):
    """Somebody who asks for something again and again: nothing may fail, and nobody waits for long."""
    def __init__(s,what,path,method="GET",body=None,head={}): super().__init__(daemon=True); s.what,s.path,s.method,s.body,s.head,s.rows,s.end,s.sent=what,path,method,body,head,[],False,0; s.start()
    def run(s):
        while not s.end:
            t=time.time(); n=len(s.rows)
            try:
                h=http.client.HTTPConnection(DOOR,8080,timeout=60); h.request(s.method,s.path,json.dumps(s.body(n)) if s.body else None,{"X-OpenRegia":"1","Cookie":c.ck,"Content-Type":"application/json",**s.head}); r=h.getresponse(); b=r.read(); code=r.status; h.close()
                if s.method=="PUT" and code==200: s.sent=n
            except Exception as e: code=repr(e); b=b""
            s.rows.append((t,time.time()-t,code)); time.sleep(.15)
    def tell(s,most):
        s.end=True; bad=[x for x in s.rows if x[2]!=200]; w=max(x[1] for x in s.rows); print(f"     {s.what}: {len(s.rows)} times, {len(bad)} went wrong, {w:.2f} s at most"); check(f"{s.what}: nothing fails, and nobody waits for long",not bad and w<most,(w,bad[:3]))
class Page(threading.Thread):
    """A page left open: the channel of its news."""
    def __init__(s): super().__init__(daemon=True); s.said,s.opened,s.end=[],[],False; s.start()
    def run(s):
        while not s.end:
            try:
                h=http.client.HTTPConnection(DOOR,8080,timeout=60); h.request("GET",S+"/events",headers={"Cookie":c.ck,"Accept":"text/event-stream"}); r=h.getresponse()
                if r.status!=200: s.said.append((time.time(),f"code {r.status}"))
                s.opened.append(time.time())
                while l:=r.readline():
                    if l.startswith(b"event: away"): s.said.append((time.time(),json.loads(r.readline()[6:])["state"]))
            except Exception as e: s.said.append((time.time(),repr(e)))
            time.sleep(.5)
def heard(data,kind):
    f=f"/tmp/t194.{kind}"
    if kind=="aac" and (e:=data.rfind(b"\xff\xf1",0,len(data)-7))>0: data=data[:e] # without the piece that was arriving
    if kind=="ogg" and (e:=data.rfind(b"OggS"))>0: data=data[:e]
    open(f,"wb").write(data); p=subprocess.run(["ffmpeg","-v","error","-i",f,"-f","s16le","-ar",str(RATE),"-ac","1","-"],capture_output=True); return array.array("h",p.stdout),[l for l in p.stderr.decode().splitlines() if not ("backstep" in l or "Error submitting" in l and kind=="mp3" or "create or replace stream" in l or kind=="ogg" and "non monotonically" in l)]
def pitches(x):
    """What one hears every twentieth of a second: a pitch, or 0 when there is nothing."""
    w=RATE//20; out=[]
    for i in range(0,len(x)-w-2,w):
        y=x[i:i+w+2]
        if max(map(abs,y))<300: out.append(0); continue
        out.append(math.acos(max(-1,min(1,sum((y[j]+y[j+2])*y[j+1] for j in range(w))/(2*sum(y[j+1]*y[j+1] for j in range(w)) or 1))))*RATE/2/math.pi)
    return out
def quiet(p):
    """The longest silence, not counting the first and the last tenth of a second."""
    return max(map(len,re.sub("[^0]"," ","".join("0" if v==0 else "1" for v in p[2:-2])).split()),default=0)/20
who=lambda: (lambda: (c.get("/healthz"),c.headers.get("X-Openregia") or c.headers.get("X-OpenRegia"))[1])()
def here():
    try: h=http.client.HTTPConnection(DOOR,8080,timeout=60); h.request("GET","/healthz"); r=h.getresponse(); r.read(); return r.status==200 and r.headers["X-OpenRegia"]
    except OSError: return None
def act(what,t=90):
    """Asks for it, and waits for another OpenRegia to answer. How long it took, from the request."""
    was=here(); t0=time.time(); open("/tmp/t194.go","w").write(what); new=wait(lambda: (x:=here()) and x!=was and x,t,.1); check(f"another OpenRegia answers ({what})",new); return t0,time.time()-t0
def begin():
    ears={p:Ear(p) for p in MOUNTS}; wait(lambda: all(e.lines and e.lines[0]["at"] for e in ears.values()),20); return ears
def finish(ears):
    now=time.time()
    for e in ears.values(): e.end=True
    for e in ears.values(): e.join(8)
    return now
ready=lambda: wait(lambda: NAME in c.get("/api/stations/%s/overview"%st["id"])["station"]["short_name"] and here(),60)

if not ONLY or "update" in ONLY:
    print("-- an update,",TIMES,"times"); time.sleep(8); ears=begin(); page=Page()
    askers=[Asker("a page",f"/{NAME}",head={"Accept":"text/html"}),Asker("what the panel reads",S+"/overview"),Asker("what the panel writes",S,"PUT",lambda n: {"description":f"number {n}"}),Asker("the public page",f"/api/public/{NAME}/nowplaying")]
    took=[]
    for n in range(TIMES): time.sleep(random.uniform(6,16)); took.append(act("swap")[1])
    time.sleep(12); now=finish(ears); print(f"     from the word to the new one: {min(took):.1f} to {max(took):.1f} s")
    for a in askers: a.tell(9)
    check("what was written last is there",c.get(S)["description"]==f"number {askers[2].sent}",(c.get(S)["description"],askers[2].sent))
    page.end=True; states=[s for _,s in page.said]; check("an open page is told every time, and its channel opens again",states.count("now")==TIMES and len(page.opened)>=TIMES+1 and not [s for s in states if s not in ("now","soon")],(states,len(page.opened)))
    for p,kind in MOUNTS.items():
        e=ears[p]; l=e.lines[0]; x,errors=heard(l["data"],kind); q=pitches(x); stop=max((b[0]-a[0] for a,b in zip(l["at"],l["at"][1:])),default=99)
        long=len(x)/RATE; due=l["at"][-1][0]-l["t"]; print(f"     {p}: {long:.1f} s of sound in {due:.1f} s, {stop:.2f} s at most without a byte, silence {quiet(q):.2f} s")
        check(f"{p}: one connection, which never closes",len(e.lines)==1,[(y["code"],y.get("why"),round(y["gone"]-l["t"],1)) for y in e.lines]); check(f"{p}: nothing wrong in the sound, and not a moment of silence",not errors and quiet(q)<=.1,(errors[:3],quiet(q)))
        check(f"{p}: always something aside, and never more than at the beginning",0<long-due<16 and stop<2.5,(long-due,stop)); check(f"{p}: always the station, never the waiting music",not [v for v in q if abs(v-WAITING)<40],len([v for v in q if abs(v-WAITING)<40]))

if not ONLY or "crash" in ONLY:
    print("-- it falls without a word"); check("the waiting music is ready",wait(lambda: ready(),60)); time.sleep(45); ears=begin(); asker=Asker("what the panel reads",S+"/overview"); time.sleep(6); t0,took=act("kill"); time.sleep(25); finish(ears); asker.end=True
    lost=[x for x in asker.rows if x[2]!=200]; print(f"     another one answers after {took:.1f} s; {len(lost)} of {len(asker.rows)} requests were lost, {max(x[1] for x in asker.rows):.1f} s at most"); check("only who was being answered in that moment has to ask again",len(lost)<=1 and max(x[1] for x in asker.rows)<12,lost)
    for p,kind in MOUNTS.items():
        e=ears[p]; l=e.lines; check(f"{p}: one goes back in at once, and stays",len(l)==2 and "200" in l[1]["code"] and l[1]["at"] and l[1]["at"][0][0]-l[0]["gone"]<1.5,[(y["code"],round(y["t"]-t0,1),round(y["gone"]-t0,1)) for y in l])
        if len(l)<2: continue
        x,errors=heard(l[1]["data"],kind); q=pitches(x); w=[i/20 for i,v in enumerate(q) if abs(v-WAITING)<40]; s=[i/20 for i,v in enumerate(q) if 200<v<700]
        check(f"{p}: the waiting music, then the station, on the same line",len(w)>20 and len(s)>100 and w[-1]<s[-1] and w[0]<2,(len(w),len(s),w[:1],s[-1:])); check(f"{p}: no silence, and nothing wrong",quiet(q)<=.3 and not errors,(quiet(q),errors[:3]))

if not ONLY or "away" in ONLY:
    print("-- it stays away for long"); time.sleep(20); ears=begin(); time.sleep(5); was=here(); open("/tmp/t194.go","w").write("away")
    def ask(path,lang):
        h=http.client.HTTPConnection(DOOR,8080,timeout=60); t=time.time(); h.request("GET",path,headers={"Accept":"text/html","Accept-Language":lang}); r=h.getresponse(); return r.status,r.read().decode(),time.time()-t,dict(r.getheaders())
    got=wait(lambda: (x:=ask(f"/{NAME}","it-IT,it;q=0.9"))[0]==503 and x,60,.1); check("who opens a page reads why, in the words of the station",got and "Back after the &lt;news&gt;" in got[1] and '<html lang="it">' in got[1] and f'data-listen="/listen/{NAME}"' in got[1] and 7<got[2]<10,got and (got[2],got[1][-900:])); check("nobody keeps that page",got and got[3].get("Cache-Control")=="no-store" and "Retry-After" in got[3],got and got[3])
    new=Ear(next(iter(MOUNTS))); check("another one answers",wait(lambda: (x:=here()) and x!=was,90)); time.sleep(12); new.end=True; finish(ears); new.join(8)
    for p,e in {**ears,"who came meanwhile":new}.items(): kind=MOUNTS.get(p,"mp3"); x,errors=heard(e.lines[0]["data"],kind); check(f"{p}: one line, and no silence",len(e.lines)==1 and quiet(pitches(x))<=.1 and not errors and len(x)>RATE*8,(len(e.lines),quiet(pitches(x)),errors[:3],len(x)/RATE))

if not ONLY or "carrier" in ONLY:
    print("-- the carrier itself is replaced: this happens once, with the update to 1.15.0"); time.sleep(5); ears=begin(); time.sleep(8); t0=time.time(); open("/tmp/t194.go","w").write("carrier"); wait(lambda: all(len(e.lines)>1 and e.lines[-1]["at"] for e in ears.values()),90); time.sleep(8); finish(ears)
    for p,e in ears.items():
        l=e.lines; hole=l[-1]["at"][0][0]-l[0]["gone"] if len(l)>1 and l[-1]["at"] else 99; had=len(heard(l[0]["data"],MOUNTS[p])[0])/RATE-(l[0]["gone"]-l[0]["t"]); print(f"     {p}: {hole:.1f} s without a line, with {had:.1f} s of sound aside"); check(f"{p}: who listens is told at once, and is back in a few seconds",hole<8 and had>-1,(hole,had))
    check("the waiting music is in the new one",wait(lambda: here(),30))
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); done()
