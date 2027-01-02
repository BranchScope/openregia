"""A show recorded in pieces: three tracks and what somebody says between them become one file, which goes on air at its time. Each track counts as a play. Then once more, with a live show that interrupts it."""
from lib import *
import array, io, math, random, uuid
from datetime import datetime, timedelta, timezone
c=admin(); S="/api/stations/demo"; B=S+"/prepared"; T="/tmp/t145"; os.makedirs(T,exist_ok=True); os.chdir(T)
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def ff(*a): return subprocess.run(["ffmpeg","-v","error","-y",*a],check=True,capture_output=True).stdout
def key(): return "".join(random.choice("abcdef0123456789") for _ in range(20))
def up(f,name): b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":"T145"}),raw=b); return r.get("media") or r
def tone(f,hz,at,sec): # dB
    a=array.array("h",ff("-ss",f"{at:.3f}","-t",f"{sec:.3f}","-i",f,"-vn","-ac","1","-ar","16000","-f","s16le","-")); k=2*math.cos(2*math.pi*hz/16000); n=1600; t=0
    for i in range(0,len(a)-n+1,n):
        p=q=0.
        for x in a[i:i+n]: p,q=x+k*p-q,p
        t+=max(0,p*p+q*q-k*p*q)*4/n/n/32768**2
    return 10*math.log10(t/max(1,len(a)//n)/2+1e-12)
def lufs(f,a,b): import re; return float(re.findall(r"I:\s+(-?[\d.]+) LUFS",subprocess.run(["ffmpeg","-hide_banner","-nostats","-ss",str(a),"-t",str(b-a),"-i",f,"-af","ebur128=framelog=quiet","-f","null","-"],capture_output=True,text=True).stderr)[-1])
def clean():
    for x in c.get(B) or []:
        if x["title"].startswith("T145"): c.delete(f"{B}/{x['id']}")
    for x in c.get(S+"/playlists"):
        if x["name"].startswith("T145"): c.delete(f"{S}/playlists/{x['id']}")
    for x in c.get(S+"/streamers"):
        if x["username"]=="t145": c.delete(f"{S}/streamers/{x['id']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t145"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"]=="T145": c.delete(f"/api/roles/{r['id']}")
    ids=[x["id"] for x in c.get(S+"/media?flat=1&q=T145&limit=50")["files"]]
    if ids: c.post(S+"/media/batch",{"do":"delete","ids":ids})
clean(); st=c.get(S); sid=st["id"]; was=dict(st["broadcast"]); b=dict(was); b.update(crossfade_type="normal",crossfade_seconds=3,loudness_enabled=True,loudness_target=-16,auto_cue=True); c.put(S,{"broadcast":b},want=200)
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start")
wait(lambda: c.get(S+"/overview")["status"]["running"])
print("== the material")
HZ=(523,1319,2637); SEC=(24,20,22) # a loud track, a soft one, and one in the middle
for i,(hz,s,v) in enumerate(zip(HZ,SEC,(-2,-24,-12))): ff("-f","lavfi","-i",f"sine={hz}:d={s}","-af",f"volume={v+18}dB","-ac","2","-metadata",f"title=T145 {'ABC'[i]}","-metadata","artist=Tone","-metadata",f"isrc=QZ000000{i:04d}","-c:a","libmp3lame","-b:a","192k",f"{i}.mp3")
M=[up(f"{i}.mp3",f"T145 {'ABC'[i]}.mp3") for i in range(3)]; check("three tracks",all(m.get("id") for m in M),M); wait(lambda: all(c.get(f"{S}/media/{m['id']}").get("loudness") is not None for m in M),40)
def voice(n,text,vol): # as a browser records it, with silence before and after
    subprocess.run(["espeak-ng","-v","en-us","-s","150","-w","v.wav",text],check=True); ff("-i","v.wav","-af",f"adelay=1200,apad=pad_dur=1.5,volume={vol}dB,aresample=48000","-ac","1","-c:a","libopus","-b:a","96k","-f","webm","-cluster_time_limit","1000",n)
voice("v0.webm","Good evening, and welcome to the show. Tonight we have three tracks.",-20); voice("v1.webm","This was the first one. I hope you liked it, because the next one is even better than that.",0); voice("v2.webm","And now the last one. Thank you for being with us, and good night to everybody.",-8)
open("cut.webm","wb").write(open("v1.webm","rb").read()[:-3000]) # the page was closed while somebody talked

print("== a show from a phone")
p=c.post(B,{"title":"  "}); check("it wants a name",c.status==400,p); p=c.post(B,{"title":"T145 show"}); I=f"{B}/{p['id']}"; check("begun",c.status==200 and p["pieces"]==[] and p["by"],p)
r=c.post(I+"/make",{}); check("an empty one cannot go on air",c.status==400,r)
K=[key() for _ in range(3)]; V=[]
for i,k in enumerate(K): V.append(c.req("POST",f"{I}/voice/{k}",raw=open(f"v{i}.webm","rb").read())); check(f"voice {i}: without the silence around it",c.status==200 and 1<V[i]["from"]<1.4 and 3<V[i]["length"]<8,(c.status,V[i]))
r=c.req("POST",f"{I}/voice/{key()}",raw=open("cut.webm","rb").read()); check("a voice cut in the middle is read up to there",c.status==200 and 3<r["length"]<V[1]["length"]+.1,(c.status,r,V[1]))
ff("-f","lavfi","-i","anullsrc=d=4","-c:a","libopus","mute.webm"); r=c.req("POST",f"{I}/voice/{key()}",raw=open("mute.webm","rb").read()); check("silence is refused, and why",c.status==400 and "microphone" in r["error"],r); r=c.req("POST",f"{I}/voice/{key()}",raw=b"not a sound"*100); check("so is what is not a sound",c.status==400,(c.status,r)); c.req("POST",f"{I}/voice/..%2f..%2fx",raw=b"x"); check("a strange name is refused",c.status in (400,404),c.status)
c.get(f"{I}/voice/{K[0]}"); check("it can be heard again",c.status==200 and "audio" in c.headers["Content-Type"],c.status)
L=[{**V[0],"under":2},{"key":key(),"media_id":M[0]["id"]},{**V[1],"over":4,"under":3},{"key":key(),"media_id":M[1]["id"]},{"key":key(),"media_id":M[2]["id"]},{**V[2],"over":5}]
r=c.put(I,{"pieces":L}); check("saved, with what is known of the tracks",c.status==200 and r["pieces"][1]["title"]=="T145 A" and abs(r["pieces"][1]["length"]-24)<.2,r["pieces"][1]); r=c.put(I,{"pieces":[{"key":"short"}]}); check("a wrong piece is refused",c.status==400,c.status)
r=c.post(I+"/make",{"air_at":(datetime.now(timezone.utc)-timedelta(minutes=3)).isoformat()}); check("not in the past",c.status==400,r)
t0=time.time(); c.post(I+"/make",{},want=200); q=wait(lambda: (x:=c.get(I))["state"] in ("ready","failed") and x,90); print("     ready in",round(time.time()-t0,1),"s, and it lasts",round(q["length"],1)); check("put together",q["state"]=="ready" and q["media_id"] and not q["air_at"],q)
open("show.mp3","wb").write(c.get(f"{S}/media/{q['media_id']}/audio")); i=json.loads(subprocess.run(["ffprobe","-v","error","-show_format","-show_streams","-of","json","show.mp3"],capture_output=True,text=True).stdout); check("one file, at 320 kbps",int(i["format"]["bit_rate"])>310000 and abs(float(i["format"]["duration"])-q["length"])<.2,i["format"])
v=[x["length"] for x in V]; a=v[0]-2; A1=a+24; t1=A1-4; b0=t1+v[1]-3; b1=b0+20; c0=b1-3; c1=c0+22; t2=c1-5; print("    ","A",round(a,1),"voice",round(t1,1),"B",round(b0,1),"C",round(c0,1),"voice",round(t2,1)); check("it lasts what it should",abs(t2+v[2]-q["length"])<.3,(t2+v[2],q["length"]))
full=[tone("show.mp3",HZ[0],a+8,4),tone("show.mp3",HZ[1],b0+9,4),tone("show.mp3",HZ[2],c0+8,4)]; loud=[lufs("show.mp3",a+6,a+15),lufs("show.mp3",b0+8,b0+15),lufs("show.mp3",c0+6,c0+14),lufs("show.mp3",0,a)]; print("     LUFS of A, B, C and the first voice:",loud); check("everything is as loud as the rest",max(loud)-min(loud)<2.5,loud)
low=tone("show.mp3",HZ[0],t1+1,1.5); print("     A while somebody talks:",round(low-full[0],1),"dB"); check("the track goes down under the voice",-15.5<low-full[0]<-12.5,(low,full[0])); check("B is not there before its time",tone("show.mp3",HZ[1],b0+.6,1)-tone("show.mp3",HZ[1],b0-1.5,1)>6,(tone("show.mp3",HZ[1],b0-1.5,1),tone("show.mp3",HZ[1],b0+.6,1))); check("two tracks cross where nobody talks",tone("show.mp3",HZ[1],c0+.8,.3)>-40 and tone("show.mp3",HZ[2],c0+1.5,.3)>-40 and tone("show.mp3",HZ[1],c0+3.5,1)<-60)
r=c.put(I,{"title":"T145 show two"}); check("changing it tells that the file is the old one",r["changed"],r)

print("== two people on the same show")
old=c.get(I); new=c.put(I,{"pieces":old["pieces"][:-1],"on":old["rev"]},want=200); check("each change has its own number",new["rev"]!=old["rev"] and len(new["pieces"])==len(L)-1,(old["rev"],new["rev"]))
r=c.put(I,{"pieces":old["pieces"][1:],"on":old["rev"]}); check("who started from the old pieces is told, and nothing is lost",c.status==409 and r.get("code")=="changed" and c.get(I)["pieces"]==new["pieces"],(c.status,r))
r=c.put(I,{"title":"T145 show two"}); check("a new name is not in the way",c.status==200 and r["rev"]==new["rev"] and r["pieces"]==new["pieces"],r); r=c.put(I,{"pieces":old["pieces"],"on":new["rev"]}); check("and then it is saved",c.status==200 and len(r["pieces"])==len(L),r)

print("== who may")
role=c.post("/api/roles",{"name":"T145","stations":[{"station_id":sid,"actions":["studio"]}]}); u=c.post("/api/users",{"email":"t145@example.test","name":"Eve","password":"sample-T145-2026","role_ids":[role["id"]]}); e=C(); e.post("/api/auth/login",{"email":"t145@example.test","password":"sample-T145-2026"}); e.get(I); check("who uses the studio can prepare it",e.status==200,(e.status,u)); r=e.post(I+"/make",{"air_at":(datetime.now(timezone.utc)+timedelta(hours=3)).isoformat()}); check("but not choose when it goes on air",e.status==403,(e.status,r)); o=C(); o.get(I); check("strangers see nothing",o.status==401,o.status); c.get(f"/api/stations/999/prepared/{p['id']}"); check("nor from another station",c.status==404,c.status)

print("== on air")
def go(): # at the next minute that is far enough
    at=datetime.now(timezone.utc)+timedelta(seconds=65); at=(at+timedelta(minutes=1)).replace(second=0,microsecond=0) if at.second else at; c.post(I+"/make",{"air_at":at.isoformat()},want=200); q=wait(lambda: (x:=c.get(I))["state"] in ("ready","failed") and x,60); check("it has its place in the schedule",q["state"]=="ready" and q["playlist_id"] and q["air_at"],q); return q,at
al=c.post(S+"/playlists",{"name":"T145 everything","enabled":False}); c.post(f"{S}/playlists/{al['id']}/folders",{"path":""},want=200)
q,at=go(); inside={r.get("media_id") or (r.get("media") or {}).get("id") for r in c.get(f"{S}/playlists/{al['id']}/songs")}; check("a playlist of all the music has the tracks, not the show",M[0]["id"] in inside and q["media_id"] not in inside,(q["media_id"],sorted(x for x in inside if x))); day=at.astimezone().strftime("%Y-%m-%d"); cal=c.get(f"{S}/calendar?start={(at-timedelta(days=1)).strftime('%Y-%m-%d')}&end={(at+timedelta(days=2)).strftime('%Y-%m-%d')}"); check("the calendar shows it","T145 show two" in json.dumps(cal),str(cal)[:300])
mount=c.get(S+"/overview")["nowplaying"]["mounts"][0]["url"].split("/listen/")[1]; icy=[]
def titles(stop): # those written in the stream, for the players
    k=http.client.HTTPConnection(HOST,8080,timeout=20); k.request("GET",f"/listen/{mount}",headers={"Icy-MetaData":"1"}); r=k.getresponse(); n=int(r.getheader("icy-metaint"))
    while time.time()<stop:
        r.read(n); m=r.read(r.read(1)[0]*16).split(b"StreamTitle='")
        if len(m)>1 and (t:=m[1].split(b"';")[0].decode())!=(icy[-1] if icy else ""): icy.append(t)
import threading
time.sleep(max(0,at.timestamp()-time.time()-3)); end=at.timestamp()+q["length"]+25; threading.Thread(target=titles,args=(end,),daemon=True).start(); rec=subprocess.Popen(["ffmpeg","-v","error","-y","-i",f"http://{HOST}:8080/listen/{mount}","-t",str(q["length"]+25),"-c","copy","air.mp3"]); seen=[]
def look():
    n=(c.get("/api/public/demo/nowplaying").get("now") or {}); t=n.get("title")
    if t!=(seen[-1][1] if seen else ""): seen.append((round(time.time()-at.timestamp(),1),t))
    return False
wait(look,q["length"]+14,.5); rec.wait(); print("    ",seen); print("     in the stream:",icy); names=[t for s,t in seen if -1<s<q["length"]]; icy=icy[icy.index(next(t for t in icy if "T145 show" in t)):][:5]; # the same tracks are in the rotation of the station too
check("people read what plays, piece by piece",names[:5]==["T145 show two","T145 A","T145 show two","T145 B","T145 C"],names); check("players too",[t.split(" - ")[-1] for t in icy]==["T145 show two","T145 A","T145 show two","T145 B","T145 C"],icy)
x=c.get(I); check("it knows that it went on air",x["aired_at"],x)
d=(at-timedelta(days=1)).strftime("%Y-%m-%d"),(at+timedelta(days=1)).strftime("%Y-%m-%d"); h=[r for r in c.get(f"{S}/reports/timeline?start={d[0]}&end={d[1]}&limit=100").get("rows",[]) if r["playlist_id"]==q["playlist_id"]]; h.sort(key=lambda r:r["started_at"]); print("    ",[(r["title"],r["media_id"]==q["media_id"],r["visible"],round(r["duration"],1)) for r in h]); tracks=[r for r in h if r["visible"]]; check("each track is a play of its own",[r["media_id"] for r in tracks]==[m["id"] for m in M],h); check("of the playlist with the name of the show",all(r.get("playlist_id")==q["playlist_id"] for r in tracks),tracks[:1])
off=[round((datetime.fromisoformat(tracks[i]["started_at"]).timestamp()-datetime.fromisoformat(tracks[0]["started_at"]).timestamp())-w,1) for i,w in enumerate((0,b0-a,c0-a))] if len(tracks)==3 else []; check("at the right moment",off and max(map(abs,off))<1.6,off)
r=c.get(f"{S}/reports/royalties?start={d[0]}&end={d[1]}&format=csv"); r=r.decode("utf-8","replace") if isinstance(r,bytes) else str(r); check("the report for the rights has the three tracks, and not the talk",all(f"T145 {k}" in r for k in "ABC") and "T145 show" not in r,[l for l in r.splitlines() if "T145" in l][:6])
s=lambda f: [round(tone(f,hz,0,q["length"]+20)) for hz in HZ]; print("     the three tones in what went out, dB:",s("air.mp3")); check("and all of it was heard",min(s("air.mp3"))>-45,s("air.mp3"))
print("== a live show comes in the middle")
c.post(S+"/streamers",{"username":"t145","password":"sample-t145","display_name":"Dan","is_active":True}); q,at=go(); wait(lambda: datetime.now(timezone.utc)>=at and (c.get("/api/public/demo/nowplaying").get("now") or {}).get("title")=="T145 A",150); time.sleep(8); subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=300:d=12","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://t145:sample-t145@{HOST}:8000/demo"]); seen=[]; wait(look,55,.5); print("    ",seen); names=[t for _,t in seen if t and "T145" in t]; check("then the show goes on from there",names[:4]==["T145 A","T145 show two","T145 B","T145 C"],names)
n=lambda: len([r for r in c.get(f"{S}/reports/timeline?start={d[0]}&end={d[1]}&limit=100").get("rows",[]) if r["playlist_id"]==q["playlist_id"] and r["visible"]]); check("and each track counts once more",n()==6,n())
print("== away")
c.delete(I); check("deleted",c.status==200,c.status); a=next(x for x in c.get(S+"/activity?limit=10")["rows"] if x["operation"]=="delete" and x["target"].startswith("T145")); r=c.post(f"/api/changes/{a['change']}/undo",{}); c.get(f"{I}/voice/{K[0]}"); check("it can be put back, with its voices",c.status==200,(c.status,r)); c.put(S,{"broadcast":was}); clean(); done()
