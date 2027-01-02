"""t171.py: the editing desk. What is put on it comes out at its moment, as loud as it should, in the music or in an episode; nobody overwrites
   somebody else, nobody hears what they may not; an hour with twenty pieces. What it sounds like in the browser: desk/t171.mjs"""
from lib import *
import uuid, base64, math, tempfile, os
c=admin(); S="/api/stations/demo"; PW2="sample-T171-2026"; R=S+"/reels"; os.chdir(tempfile.mkdtemp())
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for u in c.get("/api/users"):
        if u["email"].startswith("t171"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T171"): c.delete(f"/api/roles/{r['id']}")
    for r in c.get(R) or []: c.delete(f"{R}/{r['id']}")
    for p in c.get(S+"/podcasts"):
        if p["title"].startswith("T171"): c.delete(f"{S}/podcasts/{p['id']}")
    l=[x["id"] for x in c.get(S+"/media?flat=1&q=T171&limit=50")["files"]]
    if l: c.post(S+"/media/batch",{"do":"delete","ids":l})
clean()
def person(name,actions):
    r=c.post("/api/roles",{"name":"T171 "+name,"stations":[{"station_id":c.get(S)["id"],"actions":actions}]})
    c.post("/api/users",{"name":name,"email":f"t171-{name.lower()}@example.test","password":PW2,"role_ids":[r["id"]]})
    v=C(); v.post("/api/auth/login",{"email":f"t171-{name.lower()}@example.test","password":PW2}); return v
code=lambda v,m,p,**k: (v.req(m,p,**k),v.status)[1]
def make(name,f,sec,*out): subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='{f}':s=44100:d={sec}",*out,name],check=True); return open(name,"rb").read()
def song(name,b): r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":""}),raw=b); return (r.get("media") or r)["id"]
key=lambda: uuid.uuid4().hex[:20]
def sound(r,b,v=c,**q):
    k=key(); up=str(uuid.uuid4()); cut=len(b)//2 # in two parts, as a browser does with what is large
    for o,x in ((0,b[:cut]),(cut,b[cut:])): a=v.req("POST",f"{R}/{r}/sounds/{k}?"+urllib.parse.urlencode({"id":up,"offset":o,"total":len(b),"name":"x",**q}),raw=x)
    return k,a
def clip(at,length,frm=0,**o): return {"key":key(),"title":o.pop("title","T171"),"at":at,"from":frm,"length":length,"level":0,**o}
def track(kind,*clips,**o): return {"key":key(),"name":kind,"kind":kind,"gain":0,"clips":list(clips),**o}
def finish(r,**o):
    a=c.post(f"{R}/{r}/make",{"goal":"library",**o})
    if c.status!=200: return a
    return wait(lambda: (x:=c.get(f"{R}/{r}"))["state"] in ("ready","failed") and x,900,1)
def fetch(path,name):
    b=c.req("GET",path); open(name,"wb").write(b if isinstance(b,bytes) else b""); return name
def db(f,hz,at,sec=.4):
    """how loud a tone is at a moment"""
    o=subprocess.run(["ffmpeg","-v","error","-ss",str(at),"-t",str(sec),"-i",f,"-ac","1","-ar","16000","-f","f32le","-"],capture_output=True).stdout
    import array; x=array.array("f"); x.frombytes(o[:len(o)//4*4]); n=len(x)
    if not n: return -99
    a=b=w=0
    for i,v in enumerate(x): h=.5-.5*math.cos(2*math.pi*i/n); p=2*math.pi*hz*i/16000; a+=v*h*math.cos(p); b+=v*h*math.sin(p); w+=h
    return round(20*math.log10(2*math.hypot(a,b)/w+1e-5),1)
def onset(f,at,sec=1.0):
    """when the loudest thing of that second begins: under it there may be music"""
    o=subprocess.run(["ffmpeg","-v","error","-i",f,"-af",f"atrim={at}:{at+sec},asetpts=PTS-STARTPTS","-ac","1","-ar","44100","-f","f32le","-"],capture_output=True).stdout
    import array; x=array.array("f"); x.frombytes(o[:len(o)//4*4]); most=max(map(abs,x),default=0); i=next((i for i,v in enumerate(x) if abs(v)>.3*most),-44100); return at+i/44100
def lufs(f): import re; return float(re.findall(r"I:\s+(-?[\d.]+) LUFS",subprocess.run(["ffmpeg","-hide_banner","-i",f,"-af","ebur128","-f","null","-"],capture_output=True,text=True).stderr)[-1])

print("== the work on the desk"); r=c.post(R,{"title":"  T171   Promo "}); check("a piece begins empty",c.status==200 and r["title"]=="T171 Promo" and r["tracks"]==[] and r["rev"]==0,r); I=r["id"]; P=f"{R}/{I}"
music=song("T171 Music.mp3",make("m.mp3","0.25*sin(2*PI*1000*t)",40,"-q:a","3")); voice,a=sound(I,make("v.flac","0.25*sin(2*PI*400*t)",12),voice="1"); check("a voice arrives in parts",a.get("done") and abs(a["length"]-12)<.05,a)
bell,a=sound(I,make("b.mp3","0.25*sin(2*PI*3000*t)",3)); check("and a file of a device",a.get("done") and abs(a["length"]-3)<.1,a); sound(I,b"this is not a sound"*50); check("   not one that is no sound",c.status==400)
l=c.get(f"{P}/look?sound={voice}"); w=base64.b64decode(l["peaks"]); target=c.get(S)["broadcast"]["loudness_target"] or -16
check("its wave: fifty points a second, and how loud it has to be",l["rate"]==50 and abs(len(w)-600)<5 and min(w[5:-5])>90 and abs(l["level"]-(target-l["loudness"]))<.05,{k:v for k,v in l.items() if k!="peaks"}); l=c.get(f"{P}/look?media={music}"); check("   also of a track of the library",39<l["until"]<=40.1 and l["from"]<.1,l["until"])
for how,kind in (("opus",b"OggS"),("flac",b"fLaC")): b=fetch(f"{P}/cut?sound={voice}&from=2.5&long=4&as={how}","cut"); d=len(subprocess.run(["ffmpeg","-v","error","-i","cut","-ac","1","-ar","8000","-f","s16le","-"],capture_output=True).stdout)/16000; check(f"some seconds of it, in {how}",open("cut","rb").read(4)==kind and abs(d-4)<.02,d) # a stream does not say how long it is: it is counted
check("nothing longer than half a minute, and no other file",code(c,"GET",f"{P}/cut?sound={voice}&from=0&long=60")==400 and code(c,"GET",f"{P}/cut?sound=../../keys&from=0&long=2")==404 and code(c,"GET",f"{P}/look?sound={'a'*20}")==404)
tracks=[track("voice",clip(10,10,1,sound=voice,title="Voice")),track("music",clip(0,30,5,media=music,title="Music",**{"in":4,"out":3}),under=True),track("effects",clip(25,1,.5,sound=bell,title="Bell",line=[{"t":1.0,"v":1},{"t":1.01,"v":.25}]))]
r=c.put(P,{"tracks":tracks,"rev":0}); check("what is on it is kept",c.status==200 and r["rev"]==1 and len(c.get(P)["tracks"])==3); c.put(P,{"tracks":[],"rev":0}); check("who had an older copy does not overwrite it",c.status==409 and len(c.get(P)["tracks"])==3,c.status); c.put(P,{"title":"T171 Promo"}); check("   a new name alone does not touch the tracks",c.status==200 and len(c.get(P)["tracks"])==3)
bad=[]
for t in ([track("voice",{**clip(0,1,sound=voice),"key":"x"})],[track("noise")],[track("voice",clip(0,1,sound="../../../etc/passwd"))],[track("voice")]*13,[track("voice",*[clip(i,1,sound=voice) for i in range(601)])]): c.put(P,{"tracks":t}); bad.append(c.status)
check("nothing that makes no sense",bad==[400]*5,bad); w=c.put(P,{"tracks":[track("voice",clip(-5,1e9,-3,sound=voice,gain=99,**{"in":50}))]}); x=w["tracks"][0]["clips"][0]; check("   numbers stay within reason",x["at"]==0 and x["from"]==0 and x["length"]<=4*3600 and x["gain"]==20,x); c.put(P,{"tracks":tracks})

print("== the finished piece"); plays=[x["id"] for x in c.get(S+"/playlists")]; t0=time.time(); r=finish(I); check("it is made",r["state"]=="ready" and abs(r["length"]-30)<.01 and r["path"]=="Editing desk/T171 Promo.mp3",r.get("error") or r.get("path")); print(f"   30 s in {time.time()-t0:.1f} s"); M=r["media_id"]; f=fetch(f"{S}/media/{M}/audio","out.mp3")
v=lufs(f); check(f"as loud as the station",abs(v-target)<1,(v,target)); m=c.get(f"{S}/media/{M}"); check("   in the music, in no playlist",m["length"]>29.9 and not m.get("playlists"),m.get("playlists"))
full=db(f,1000,22.5); check("the music comes up",db(f,1000,.1)<full-12 and db(f,1000,1.8)<full-1.5 and abs(db(f,1000,5)-full)<1,[db(f,1000,x) for x in (.1,1.8,5)]+[full]); u=db(f,1000,14); check("   goes down 14 dB under the voice, and comes back",abs(full-u-14)<1.2 and db(f,1000,9)>full-1,(full,u)); check("   and ends softly",db(f,1000,29.4)<full-5,db(f,1000,29.4))
check("the voice is there when it should, and only then",db(f,400,10.1)>full-8 and db(f,400,19.5)>full-8 and db(f,400,9.5)<-60 and db(f,400,20.1)<-60,[db(f,400,x) for x in (9.5,10.1,19.5,20.1)]); a,b=db(f,3000,25.05,.35),db(f,3000,25.6,.35); check("the volume line is followed",abs(a-b-12)<1.2 and db(f,3000,26.1)<-60,(a,b))
tracks[2]["clips"][0]["at"]=27; r=c.put(P,{"tracks":tracks}); check("a change after that is told",r["changed"] is True and r["state"]=="ready"); tracks[1]["mute"]=True; c.put(P,{"tracks":tracks}); r=finish(I); f=fetch(f"{S}/media/{M}/audio","out.mp3"); check("made again, it is the same track of the library",r["media_id"]==M and not r["changed"] and db(f,1000,5)<-60 and db(f,3000,27.1,.3)>-40,(r["media_id"],M)); tracks[1]["mute"]=False; c.put(P,{"tracks":tracks})
check("nobody makes it twice at once",True if not (a:=c.post(P+"/make",{"goal":"library"})) else code(c,"POST",P+"/make",body={"goal":"library"})==409); wait(lambda: c.get(P)["state"]=="ready",60)

print("== in a podcast"); pod=c.post(S+"/podcasts",{"title":"T171 Podcast","description":"x"}); r=finish(I,goal="episode",podcast=pod["id"]); E=f"{S}/podcasts/{pod['id']}/episodes"; eps=c.get(E); check("a new episode, a draft",r["state"]=="ready" and r["draft"] and len(eps)==1 and not eps[0]["is_published"] and abs(eps[0]["length"]-30)<.2 and r["music"],(r.get("error"),eps))
was=eps[0]["media_path"]; c.put(P,{"tracks":[tracks[0]]}); r=finish(I,goal="episode",podcast=pod["id"],episode=eps[0]["id"]); eps=c.get(E); check("again, in the same one",len(eps)==1 and eps[0]["media_path"]!=was and abs(eps[0]["length"]-20)<.2 and not r["music"],eps); f=fetch(f"{E}/{eps[0]['id']}/audio","ep.mp3"); check("   with its sound",db(f,400,15)>-40 and db(f,1000,5)<-60)
c.post(P+"/make",{"goal":"episode","podcast":999999}); check("not in one that is not there",c.status==400)

print("== what goes wrong"); c.put(P,{"tracks":[]}); c.post(P+"/make",{"goal":"library"}); check("nothing to make",c.status==400); k2=c.post(f"{P}/copy",{"title":"T171 Copy"}); check("a copy of a piece",c.status==200 and k2["id"]!=I)
c.put(P,{"tracks":tracks}); k2=c.post(f"{P}/copy",{"title":"T171 Copy"}); Q=f"{R}/{k2['id']}"; c.delete(P); check("   keeps its sounds when the first goes away",code(c,"GET",f"{Q}/look?sound={voice}")==200 and code(c,"GET",P)==404); check("   what came out of the first stays",code(c,"GET",f"{S}/media/{M}")==200 and len(c.get(E))==1)
c.post(S+"/media/batch",{"do":"delete","ids":[music]}); r=finish(k2["id"]); check("a track that was deleted is named",r["state"]=="failed" and "Music" in r["error"],r.get("error")); c.put(Q,{"tracks":[tracks[0],track("effects",*[clip(3,2,sound=bell) for _ in range(30)])]}); a=c.post(Q+"/make",{"goal":"library"}); check("too many sounds at the same moment",c.status==400,a)

print("== who"); ann,bob,eve=person("Ann",["media"]),person("Bob",["podcasts"]),person("Eve",["studio","playlists"]); check("who only goes live does not enter",code(eve,"GET",R)==403 and code(eve,"GET",Q)==403 and code(eve,"POST",R,body={"title":"x"})==403); check("nobody from outside",code(C(),"GET",R)==401 and code(C(),"GET",f"{Q}/cut?sound={voice}&from=0&long=1")==401)
c.put(Q,{"tracks":[tracks[0]]}); check("each one sends it where they can already put things",code(ann,"POST",Q+"/make",body={"goal":"episode","podcast":pod["id"]})==403 and code(bob,"POST",Q+"/make",body={"goal":"library"})==403); check("the recordings of the shows are for who can hear them",code(ann,"GET",R+"/recordings")==403 and code(bob,"GET",R+"/recordings")==200 and code(ann,"GET",Q+"/look?recording=1")==403 and code(ann,"PUT",Q,body={"tracks":[track("voice",clip(0,1,recording=1))]})==403)
[c.delete(f"/api/stations/{x['id']}?confirm={x['short_name']}&files=1") for x in c.get("/api/stations") if x["name"]=="T171 other"]; o=c.post("/api/stations",{"name":"T171 other"}); O=f"/api/stations/{o['uuid']}/reels"; n=c.post(O,{"title":"x"}); check("another station has its own",code(c,"GET",f"{O}/{k2['id']}")==404 and code(c,"GET",f"{R}/{n['id']}")==404 and code(c,"GET",f"{O}/{n['id']}/look?media={M}")==404 and code(c,"GET",f"{O}/{n['id']}/look?sound={voice}")==404); c.delete(f"/api/stations/{o['uuid']}")

print("== an hour with twenty pieces"); knock="0.6*exp(-40*mod(t,10))*sin(2*PI*600*mod(t,10))"; k=make("long.mp3",knock+"+0.002*sin(2*PI*90*t)",3600,"-q:a","5","-ac","1"); h=c.post(R,{"title":"T171 Hour"}); H=f"{R}/{h['id']}"; t0=time.time(); long,_=sound(h["id"],k); up=time.time()-t0; bed=song("T171 Bed.mp3",make("bed.mp3","0.05*sin(2*PI*1500*t)",600,"-q:a","5")); t0=time.time(); l=c.get(f"{H}/look?sound={long}"); look=time.time()-t0; check("the wave of an hour",abs(l["length"]-3600)<1 and len(base64.b64decode(l["peaks"]))>179000,l["length"])
# ten pieces of the interview, out of order, and ten of music
talks=[clip(i*360,300+i,(9-i)*330+5,sound=long,title=f"Part {i}") for i in range(10)]; c.put(H,{"tracks":[track("voice",*talks),track("music",*[clip(i*360,360,i*10,media=bed,**{"in":2,"out":2}) for i in range(10)],under=True)]}); t0=time.time(); r=finish(h["id"]); took=time.time()-t0; check("it is made",r["state"]=="ready" and abs(r["length"]-3600)<.1,r.get("error")); print(f"   upload {up:.0f} s, wave {look:.0f} s, an hour made in {took:.0f} s"); f=fetch(f"{S}/media/{r['media_id']}/audio","hour.mp3")
off=[]
for i in (0,4,9): x=talks[i]; first=math.ceil(x["from"]/10)*10; at=x["at"]+first-x["from"]; off.append(round((onset(f,at-.3)-at)*1000,1))
check("each knock is where it was put, within five thousandths",all(abs(x)<5 for x in off),off); off=[]
for from_ in (1000,3590): a=fetch(f"{H}/cut?sound={long}&from={from_-1}&long=2&as=flac","c.flac"); off.append(round((onset(a,.5)-1)*1000,1))
check("and so are those the page plays",all(abs(x)<3 for x in off),off); clean(); check("nothing is left",c.get(R)==[]); done()
