"""1.12: the files with something wrong inside: found in the background, explained, left alone, put right or replaced."""
from lib import *
import random, uuid
c=admin(); S="/api/stations/1"; X=S+"/media/xray"
def wait(f,most=60,every=.5):
    end=time.time()+most
    while time.time()<end:
        x=f()
        if x: return x
        time.sleep(every)
def ff(*a): subprocess.run(["ffmpeg","-v","error","-y",*a],check=True)
def up(path,to,d="Xray",**more):
    b=open(path,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":to,"dir":d,**more}),raw=b); assert c.status==200,(c.status,r); return r["media"]
def undo(at=0):
    r=[x for x in c.get(S+"/activity?limit=20")["rows"] if x["can_undo"]][at]; a=c.post(f"/api/changes/{r['change']}/undo",{}); return c.status==200 or (r,a)
def search(mode="once"):
    r=c.post(X+"/search",{"mode":mode}); check("the search starts",c.status==200,r)
    return wait(lambda: (lambda d: d["search"]["done"]>=d["search"]["total"] and (mode=="always" or not d["search"]["mode"]) and d)(c.get(X+"?limit=100")),300,1)
one=lambda id: c.get(f"{S}/media/{id}/xray")
kinds=lambda id: sorted({f["kind"] for f in (one(id)["xray"] or {}).get("faults") or []})
track=lambda id: (lambda m: m.get("media",m))(c.get(f"{S}/media/{id}"))
for s in c.get("/api/stations"):
    if s["short_name"]=="t108-other": c.delete(f"/api/stations/{s['id']}?confirm={s['short_name']}&files=1")
c.post(X+"/search",{"mode":""}); c.post(S+"/media/batch",{"do":"delete","dirs":["Xray"]})
for p in c.get(S+"/playlists"):
    if p["name"].startswith("t108"): c.delete(f"{S}/playlists/{p['id']}")

print("== the music")
# Something that fills all the frequencies, beats and dies away at the end
ff("-f","lavfi","-i","anoisesrc=c=pink:a=.5:d=60:r=44100:seed=1","-f","lavfi","-i","anoisesrc=c=pink:a=.5:d=60:r=44100:seed=2","-f","lavfi","-i","aevalsrc='.16*sin(2*PI*220*t)*(1+sin(2*PI*.5*t))+.1*sin(2*PI*330*t)':d=60:s=44100","-filter_complex","[0][1]join=inputs=2:channel_layout=stereo,tremolo=f=2:d=.7[n];[2]pan=stereo|c0=c0|c1=c0[s];[n][s]amix=normalize=0,highshelf=g=4:f=6000,volume=.7,afade=t=in:d=1,afade=t=out:st=54:d=6","/tmp/x.wav")
T=lambda t: ["-metadata","title="+t,"-metadata","artist=The X Rays"]
ff("-i","/tmp/x.wav",*T("Good"),"-b:a","320k","/tmp/good.mp3"); ff("-i","/tmp/x.wav",*T("Good lossless"),"/tmp/good.flac"); ff("-i","/tmp/x.wav",*T("Good old one"),"-b:a","128k","/tmp/good128.mp3")
ff("-i","/tmp/good128.mp3",*T("Fake"),"-b:a","320k","/tmp/fake.mp3"); ff("-i","/tmp/good128.mp3",*T("Fake lossless"),"/tmp/fake.flac")
b=open("/tmp/good.mp3","rb").read(); open("/tmp/short.mp3","wb").write(b[:int(len(b)*.55)])
z=bytearray(b); r=random.Random(1); at=int(len(b)*.5); z[at:at+9000]=bytes(r.randrange(256) for _ in range(9000)); open("/tmp/damaged.mp3","wb").write(z)
ff("-i","/tmp/x.wav","-af","pan=stereo|c0=0*c0|c1=c1",*T("One side"),"-b:a","192k","/tmp/side.mp3"); ff("-i","/tmp/x.wav","-af","pan=mono|c0=c0,pan=stereo|c0=c0|c1=-1*c0",*T("Opposite"),"-b:a","192k","/tmp/opposite.mp3")
ff("-i","/tmp/x.wav","-af","volume=14dB",*T("Loud"),"-c:a","flac","-sample_fmt","s16","/tmp/loud.flac")
ff("-i","/tmp/x.wav","-filter_complex","[0]atrim=0:40,asetpts=PTS-STARTPTS[a];aevalsrc=0|0:d=20:s=44100[b];[0]atrim=45:60,asetpts=PTS-STARTPTS[c];[a][b][c]concat=n=3:v=0:a=1",*T("Hole"),"/tmp/hole.flac")
ff("-t","42","-i","/tmp/x.wav",*T("Sudden"),"-b:a","192k","/tmp/sudden.mp3"); ff("-i","/tmp/x.wav","-ac","1",*T("Mono"),"-b:a","96k","/tmp/mono.mp3")
I={n:up("/tmp/"+f,n+"."+f.split(".")[-1])["id"] for n,f in dict(good="good.mp3",lossless="good.flac",old="good128.mp3",fake="fake.mp3",fakeflac="fake.flac",short="short.mp3",damaged="damaged.mp3",side="side.mp3",opposite="opposite.mp3",loud="loud.flac",hole="hole.flac",sudden="sudden.mp3",mono="mono.mp3").items()}
check("uploaded and measured",wait(lambda: all(track(i)["analyzed"] for i in I.values()),120,1)); check("nobody looks until it is asked",one(I["fake"])["xray"] is None and c.get(X)["search"]["mode"]=="")

print("== what is wrong")
d=search(); check("it ends",bool(d),c.get(X)["search"]); got={n:kinds(i) for n,i in I.items()}; print("  ",got)
for n in ("good","lossless","old","mono"): check("nothing wrong: "+n,got[n]==[],one(I[n]))
for n,k in dict(fake="fake",fakeflac="fake",short="short",damaged="damaged",side="one_side",opposite="opposite",loud="clipped",hole="silence",sudden="abrupt").items(): check(n+": "+k,got[n]==[k],one(I[n]))
F=lambda n: one(I[n])["xray"]["faults"][0]
check("from about 128 kbit/s",F("fake")["value"]==128 and F("fakeflac")["value"]==128,F("fake")); check("cut at 33 s of 60",abs(F("short")["at"]-33)<2 and abs(F("short")["value"]-60)<1.5,F("short")); check("damaged around 30 s",abs(F("damaged")["at"]-30)<2.5,F("damaged"))
check("the left channel",F("side")["value"]==1 and F("side")["at"]==0,F("side")); check("20 seconds of silence",abs(F("hole")["at"]-40)<.6 and abs(F("hole")["to"]-60)<1,F("hole")); check("it stops at 42 s",abs(F("sudden")["at"]-42)<.6,F("sudden"))
mine=[t for t in d["tracks"] if t["path"].startswith("Xray/")]; check("in the list, the worst first",len(mine)==9 and mine[0]["id"]==I["short"] and mine[-1]["id"]==I["sudden"],[t["path"] for t in mine]); n=d["counts"]
check("how many of each",n["fake"]>=2 and n["all"]>=9,n); check("only one kind",{t["id"] for t in c.get(X+"?kind=fake")["tracks"]}>={I["fake"],I["fakeflac"]} and all("fake" in [f["kind"] for f in t["xray"]["faults"]] for t in c.get(X+"?kind=fake")["tracks"]))
check("odd kinds find nothing",c.get(X+'?kind=x"}]')["total"]==0 and c.status==200)
b=c.get(S+"/media?filter=faulty&limit=500"); check("as a filter in Music",{I["fake"],I["loud"]}<={x["id"] for x in b["files"]} and I["good"] not in {x["id"] for x in b["files"]} and next(x for x in b["files"] if x["id"]==I["loud"])["faults"]==["clipped"],b["total"])
check("the waveform came with it",len(c.get(f"{S}/media/{I['good']}/waveform"))==1600)

print("== leave it, put it right")
c.post(X+"/leave",{"ids":[I["loud"]],"as_is":True}); check("left as it is",I["loud"] not in [t["id"] for t in c.get(X+"?limit=100")["tracks"]] and I["loud"] in [t["id"] for t in c.get(X+"?as_is=1&limit=100")["tracks"]])
check("undo shows it again",undo() is True and I["loud"] in [t["id"] for t in c.get(X+"?limit=100")["tracks"]])
p=one(I["hole"])["play"]; check("what to play of the one with the hole",p and p[0]==0 and abs(p[1]-40.4)<.6,p); r=c.post(f"{S}/media/{I['hole']}/mend",{"kind":"silence"}); m=track(I["hole"]); check("it ends before the silence",c.status==200 and m["cue_out"]==p[1] and m["cue_in"] is None,(r,m["cue_out"]))
check("and it is no longer in the list",I["hole"] not in [t["id"] for t in c.get(X+"?limit=100")["tracks"]]); check("undo",undo() is True and track(I["hole"])["cue_out"] is None and I["hole"] in [t["id"] for t in c.get(X+"?limit=100")["tracks"]],track(I["hole"])["cue_out"])
c.post(f"{S}/media/{I['sudden']}/mend",{"kind":"abrupt"}); check("a fade at the end",track(I["sudden"])["fade_out"]==4); r=c.post(f"{S}/media/{I['fake']}/mend",{"kind":"fake"}); check("a fake can't be put right",c.status==400 and "replace" in r["error"],r); c.post(f"{S}/media/{I['good']}/mend",{"kind":"silence"}); check("nor what isn't there",c.status==400)

print("== another copy in its place")
pl=c.post(S+"/playlists",{"name":"t108","source":"songs","type":"default","order":"sequential","is_enabled":False})["id"]; c.post(S+"/media/batch",{"do":"playlists","ids":[I["short"]],"add":[pl]}); c.put(f"{S}/media/{I['short']}",{"title":"Long Road","artist":"My Name","year":"1988","cue_in":2})
ff("-i","/tmp/x.wav","-metadata","title=wrong","-metadata","artist=nobody","-metadata","genre=Pop","/tmp/whole.flac"); w=up("/tmp/whole.flac","short.flac"); r=c.post(f"{S}/media/{w['id']}/xray"); check("the new copy is looked at on the spot",c.status==200 and r["xray"]["faults"] in (None,[]),r)
r=c.post(f"{S}/media/{I['short']}/replace",{"with":w["id"]}); m=track(w["id"]); check("it takes the place",c.status==200 and not r["failed"],r); check("with the details of the other",[m["title"],m["artist"],m["year"],m["genre"]]==["Long Road","My Name","1988","Pop"],m); check("where it began too",m["cue_in"] is not None and abs(m["cue_in"]-2)<.15,m["cue_in"])
ids=lambda: [x["id"] for x in c.get(f"{S}/media?playlist={pl}")["files"]]; check("in the playlist",ids()==[w["id"]],ids()); c.get(f"{S}/media/{I['short']}"); check("the old one is gone",c.status==404)
check("undo brings it back",undo() is True and ids()==[I["short"]] and track(I["short"])["title"]=="Long Road" and kinds(I["short"])==["short"],(ids(),one(I["short"])))
r=c.post(f"{S}/media/{w['id']}/replace",{"with":w["id"]}); check("not with itself",c.status==400 and "same file" in r["error"],r); c.post(f"{S}/media/{w['id']}/replace",{"with":99999999}); check("nor with what isn't there",c.status==400)

print("== new files, deleted files, who may")
c.post(X+"/search",{"mode":"always"}); n=up("/tmp/fake.mp3","new fake.mp3")["id"]; check("a new file is looked at when it is measured",wait(lambda: kinds(n)==["fake"],300,1),one(n)); c.post(X+"/search",{"mode":""})
c.post(S+"/media/batch",{"do":"delete","ids":[n]}); check("deleted",n not in [t["id"] for t in c.get(X+"?limit=100")["tracks"]]); check("and back with what was found",undo() is True and kinds(n)==["fake"],one(n))
for m_,p_,b_ in (("GET",X,None),("POST",X+"/search",{"mode":"once"}),("POST",X+"/leave",{"ids":[1],"as_is":True}),("GET",f"{S}/media/{n}/xray",None),("POST",f"{S}/media/{n}/xray",{}),("POST",f"{S}/media/{n}/mend",{"kind":"abrupt"}),("POST",f"{S}/media/{n}/replace",{"with":1})):
    v=C(); v.req(m_,p_,b_); check("strangers can't: "+m_+" "+p_.replace(S,""),v.status in (401,403),v.status)
for x in c.get("/api/roles"):
    if x["name"]=="t108": c.delete(f"/api/roles/{x['id']}")
role=c.post("/api/roles",{"name":"t108","stations":[{"station_id":1,"actions":["view","playlists"]}]}); u=c.post("/api/users",{"name":"Look","email":"look108@example.test","password":PW,"role_ids":[role["id"]]})
v=C(); v.post("/api/auth/login",{"email":"look108@example.test","password":PW}); v.get(S+"/media"); check("who may only look sees the music",v.status==200,v.status); v.get(X); a=v.status; v.post(X+"/search",{"mode":"once"}); b=v.status; v.post(f"{S}/media/{n}/replace",{"with":I["good"]}); check("but not this",(a,b,v.status)==(403,403,403),(a,b,v.status)); c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{role['id']}")
o=c.post("/api/stations",{"name":"t108-other"}); O=f"/api/stations/{o['id']}"; c.get(f"{O}/media/{n}/xray"); a=c.status; c.post(f"{O}/media/{n}/replace",{"with":n}); b=c.status; r=c.post(O+"/media/xray/leave",{"ids":[n],"as_is":True}); check("another station does not reach these files",(a,b)==(404,404) and r["done"]==0 and one(n)["xray"]["as_is"] is False,(a,b,r)); c.delete(f"{O}?confirm={o['short_name']}&files=1")
c.post(X+"/search",{"mode":"sometimes"}); check("an odd mode is refused",c.status==400); c.post(X+"/leave",{"ids":[]}); check("nothing chosen is refused",c.status==400)
c.delete(f"{S}/playlists/{pl}"); c.post(S+"/media/batch",{"do":"delete","dirs":["Xray"]})
done()
