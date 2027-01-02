"""The database goes away for a while, and who listens does not notice: the music, the page, a show, and afterwards the history.
   It cannot stop the database by itself: dbgap.sh does, when it asks.   t198.py [stop|pause] [seconds…]"""
from lib import *
import array, http.server, threading, uuid
c=admin(); a=C(); T="/tmp/t198"; os.makedirs(T,exist_ok=True); NAME=f"t198-{int(time.time())%100000}"; S="/api/stations/"+NAME; P="/api/public/"+NAME; HOW="pause" if "pause" in sys.argv else "stop"; LONG=[int(x) for x in sys.argv[1:] if x.isdigit()] or [60]
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        try: v=f()
        except (OSError,struct.error): v=None
        if v: return v
        time.sleep(every)
ff=lambda *x: subprocess.run(["ffmpeg","-y","-v","error",*x],check=True,capture_output=True).stdout
print("== a station where each track is a note"); [c.delete(f"/api/stations/{s['id']}?files=1&confirm={s['short_name']}") for s in c.get("/api/stations") if s["short_name"].startswith("t198")]; ME=c.post("/api/stations",{"name":NAME})["id"]
HZ={f"N{i:02}":300+50*i for i in range(28)}; SEC={n:17+i*5%13 for i,n in enumerate(HZ)}; HZ["Jingle"]=2500; SEC["Jingle"]=4
def up(n):
    ff("-f","lavfi","-i",f"sine={HZ[n]}:d={SEC[n]}:r=44100,volume=3","-b:a","96k","-metadata",f"title={n}","-metadata",f"artist=By {n}",f"{T}/{n}.mp3"); b=open(f"{T}/{n}.mp3","rb").read()
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":n+".mp3","dir":""}),raw=b); return (r.get("media") or r)["id"]
M={n:up(n) for n in HZ}
for p in c.get(S+"/playlists"): c.delete(f"{S}/playlists/{p['id']}")
for name,x,l in (("Notes",{"type":"default","order":"shuffle","in_requests":True},[M[n] for n in HZ if n!="Jingle"]),("Jingles",{"type":"per_songs","per_songs":4,"is_jingle":True},[M["Jingle"]])):
    p=c.post(S+"/playlists",{"name":name,"is_enabled":True,**x}); c.post(f"{S}/playlists/{p['id']}/songs",{"ids":l},want=200)
b=c.get(S)["broadcast"]; b.update(crossfade_type="none",processing="none",auto_cue=False,loudness_enabled=False,record_streams=True,after_live="next")
c.put(S,{"broadcast":b,"enable_streamers":True,"enable_public_page":True,"enable_requests":True,"enable_votes":True,"request_delay":0,"request_threshold":0},want=200)
c.post(S+"/streamers",{"username":"dj198","password":"secret999","display_name":"Dee","is_active":True})
told=[]
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s): told.append((time.time(),json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "{}"))); s.send_response(200); s.end_headers()
    def log_message(s,*x): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",9198),H).serve_forever,daemon=True).start()
c.post(S+"/webhooks",{"name":"w","type":"generic","is_enabled":True,"triggers":["song_changed","live_connect","live_disconnect"],"config":{"url":"http://openregia-ci-tool:9198/"}})
c.put(S+"/air",{"on":True,"format":"mp3","kbps":64,"days":2},want=200); c.post(S+"/restart"); now=lambda: a.get(P+"/nowplaying"); check("it is on air",wait(lambda: now().get("now"),60)); wait(lambda: len(c.get(S+"/queue"))>=3)
class Ear(threading.Thread):
    """Somebody who listens, and keeps what they hear."""
    def __init__(s,ua="t198"): super().__init__(daemon=True); s.ua=ua; s.on=True; s.left=s.n=0; s.gap=0; s.f=open(f"{T}/{ua}.mp3","wb"); s.start()
    def run(s):
        while s.on:
            k=http.client.HTTPConnection(HOST,8080,timeout=40); k.request("GET","/listen/"+NAME,headers={"User-Agent":s.ua}); r=k.getresponse(); last=time.time()
            if r.status!=200: k.close(); s.left+=1; time.sleep(.5); continue
            s.t0=s.__dict__.get("t0",last)
            while s.on and (b:=r.read1(4096)): t=time.time(); s.gap=max(s.gap,t-last); last=t; s.n+=len(b); s.f.write(b)
            k.close(); s.left+=s.on
        s.f.close()
    def end(s): s.on=False; s.join(45)
STEP=.1
def notes(f):
    """What was heard: (when, how long, track) from the beginning. None is silence."""
    x=array.array("h",ff("-i",f,"-ac","1","-ar","16000","-f","s16le","-")); k=int(16000*STEP); out=[]
    for i in range(0,len(x)-k,k):
        w=x[i:i+k]; hz=sum((p<0)!=(q<0) for p,q in zip(w,w[1:]))/2/STEP; n=min(HZ,key=lambda n: abs(HZ[n]-hz)) if max(w)>1500 else None
        if n and abs(HZ[n]-hz)>20: n="?"
        if out and out[-1][2]==n: out[-1][1]+=STEP
        else: out.append([i/16000,STEP,n])
    return out
def songs(l): # a window that falls across two tracks is neither
    l=[x for x in l if x[2]!="?"]; out=[]
    for x in l:
        if out and out[-1][2]==x[2]: out[-1][1]=x[0]+x[1]-out[-1][0]
        elif x[1]>=.8: out.append(list(x))
    return out
def trial(secs):
    print(f"== {HOW}, for {secs} seconds"); ear=Ear("t198 main"); goes=Ear("t198 goes"); time.sleep(20); told.clear(); page=[]; n0=len(c.get(S+"/queue"))
    cmd={"stop":("stop","start"),"pause":("pause","unpause")}[HOW]; print("@",cmd[0],flush=True); t0=time.time(); comes=None; live=None; err={}
    while time.time()-t0<secs:
        t=time.time()-t0; time.sleep(1)
        try: v=now(); page.append((time.time(),v["now"] and v["now"]["title"],[x["title"] for x in v["history"]]))
        except Exception as e: page.append((time.time(),None,repr(e)))
        if t>12 and goes: goes.end(); goes=None; comes=Ear("t198 comes"); came=time.time()
        if t>16 and not err:
            err=dict(song=a.post(P+"/vote",{"song_id":"x","value":1}) and a.status, ask=a.post(P+"/requests",{"id":"x","name":"A"}) and a.status); r=C(); r.post("/api/auth/login",{"email":"admin@example.test","password":PW}); err["login"]=r.status
        if t>20 and secs>=60 and not live:
            live=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=6000:d=16","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://dj198:secret999@{HOST}:8000/{NAME}"],stderr=subprocess.PIPE); on=time.time()
    print("@",cmd[1],flush=True); back=time.time(); db=wait(lambda: Pg(),60); check("the database is back",db)
    wait(lambda: int(db(f"SELECT count(*) FROM song_histories WHERE station_id={ME} AND started_at > to_timestamp({back+5})")[0][0])>=3,120); ear.end(); comes and comes.end()
    wait(lambda: db(f"SELECT count(*) FROM song_histories WHERE station_id={ME} AND ended_at IS NOT NULL AND listen_seconds IS NULL")==[["0"]],90) # once a minute
    heard=notes(f"{T}/t198 main.mp3"); quiet=[(round(x[0],1),round(x[1],1)) for x in heard if x[2] is None and x[1]>=.6 and x[0]>1]; l=songs([x for x in heard if x[2]])
    print("     heard:"," ".join(f"{x[2]}@{x[0]:.0f}" for x in l)); check("nobody was cut off",ear.left==0,ear.left); check("no hole in the music",not [q for q in quiet if q[1]>(2.5 if secs>=60 else 1)],quiet)
    rows=db(f"SELECT title, extract(epoch FROM started_at), extract(epoch FROM ended_at), coalesce(listen_seconds,-1), streamer_id IS NOT NULL, id, listeners_start FROM song_histories WHERE station_id={ME} AND started_at > to_timestamp({ear.t0-30}) ORDER BY started_at"); H=[(r[0],float(r[1]),float(r[2] or 0),float(r[3]),r[4]=="t") for r in rows]
    every=l
    for cut in (2.5,4): # one that a show cuts in its first two seconds is not in the history, and is heard for a moment more while it fades
        l=[x for x in every if x[1]>=cut]; want=[x[2] for x in l if x[2] in HZ][1:-1]; have=[h[0] for h in H if not h[4] and not 0<h[2]-h[1]<cut]; k=next((i for i in range(len(have)) if have[i:i+len(want)]==want),None)
        if k is not None: break
    check("the history has what was heard, in order, once each",k is not None and len(want)>=secs/25,(want,have))
    check("none twice",len({(h[0],round(h[1])) for h in H})==len(H),H)
    if k is not None:
        h=[x for x in H if not x[4] and not 0<x[2]-x[1]<cut][k:k+len(want)]; off=[x[1]-ear.t0-y[0] for x,y in zip(h,[y for y in l if y[2] in HZ][1:-1])]; mid=sorted(off)[len(off)//2]; check("at the right time",max(abs(o-mid) for o in off)<1.5,[round(o-mid,1) for o in off])
        check("each ends where the next begins",all(abs(x[2]-y[1])<(2.5 if x[4] else .5) for x,y in zip(H,H[1:]) if not y[4] and x[1]>ear.t0),[(x[0],round(y[1]-x[2],1)) for x,y in zip(H,H[1:])])
        full=[x for x in h[1:-1] if x[2]-x[1]>10]; check("who listened is in the statistics",all(x[3]>=(x[2]-x[1])*.97 for x in full),[(x[0],round(x[2]-x[1]),round(x[3])) for x in full])
    near=[(x,i) for i,x in enumerate(want) if x!="Jingle" and x in want[max(0,i-12):i]]; check("no track comes back soon",not near,near)
    L=db(f"SELECT user_agent, extract(epoch FROM started_at), extract(epoch FROM ended_at) FROM listeners WHERE station_id={ME} AND started_at > to_timestamp({ear.t0-5}) ORDER BY started_at"); U={r[0]:(float(r[1]),float(r[2] or 0)) for r in L}; print("     listeners:",[(r[0],round(float(r[1])-t0,1),round(float(r[2] or 0)-t0,1)) for r in L])
    check("the listeners are there, once each",len(L)==3 and len(U)==3); check("who left meanwhile left then",abs(U.get("t198 goes",(0,0))[1]-came)<5); check("who came meanwhile came then",abs(U.get("t198 comes",(0,0))[0]-came)<5)
    # Who did a show is on air until they hang up, and is heard for a moment more; a track cut in its first two seconds is not in the history.
    seen=[p for p in page if p[0]-t0>6]; quiet=[p for p in seen if not p[1]]; check("the page says what is on air",all(p[2][:1]==["Live"] for p in quiet) and len(quiet)<(10 if os.environ.get("CI") else 5),(len(quiet),quiet[:5])); check("and what was",all(isinstance(p[2],list) and len(p[2])>=min(3,len(page[0][2])) for p in seen),[p for p in seen if len(p[2])<3][:2])
    titles={p[1] for p in seen}; check("track by track",len(titles)>=secs/45,titles)
    if err: check("who asks for something is told to try again",set(err.values())=={503},err)
    during=[x for t,x in told if t<back]; check("the integrations knew of the new tracks",len(during)>=secs/45,len(during))
    if live:
        live.wait(); ses=db(f"SELECT extract(epoch FROM started_at), extract(epoch FROM ended_at), recording_path, recording_size FROM live_sessions WHERE station_id={ME} AND started_at > to_timestamp({t0})"); print("     show:",[(round(float(s[0])-t0,1),round(float(s[1] or 0)-t0,1),*s[2:]) for s in ses])
        check("a DJ went on air",live.returncode==0 and len(ses)==1,(live.returncode,live.stderr.read()[-200:],ses)); check("the show is in the list, with its times",ses and abs(float(ses[0][0])-on)<5 and 12<float(ses[0][1])-float(ses[0][0])<25)
        check("and its recording",wait(lambda: int(db(f"SELECT recording_size FROM live_sessions WHERE station_id={ME} ORDER BY started_at DESC")[0][0])>100000,150)); check("in the history too",any(h[4] for h in H),H)
    parts=db(f"SELECT extract(epoch FROM begins), extract(epoch FROM ends), holes::text FROM air_parts WHERE station_id={ME} AND ends > to_timestamp({t0-5}) ORDER BY begins"); check("all of it was recorded",parts and float(parts[0][0])<t0 and float(parts[-1][1])>back and all(p[2] in ("[]","null",None) for p in parts) and all(float(q[0])-float(p[1])<1 for p,q in zip(parts,parts[1:])),[(round(float(p[0])-t0),round(float(p[1])-t0),p[2]) for p in parts])
    check("nothing is left open",db(f"SELECT count(*) FROM song_histories WHERE station_id={ME} AND ended_at IS NULL")[0][0]<="1"); q=c.get(S+"/queue"); check("the queue is well",len(q)>=min(n0,2),q)
for s in LONG: trial(s)
c.delete(S+"?files=1&confirm=t198"); done(); sys.exit(failed)
