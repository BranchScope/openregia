"""1.11: the same recording more than once in the library, found by its sound; one copy stays and takes the places of the others."""
from lib import *
import array, math, random, uuid
c=admin(); S="/api/stations/1"; P="/api/public/demo"; R=22050
def wait(f,most=60,every=.5):
    end=time.time()+most
    while time.time()<end:
        x=f()
        if x: return x
        time.sleep(every)
def ff(*a): subprocess.run(["ffmpeg","-v","error","-y",*a],check=True)
def tune(seed,name,long=42):
    """A little song: chords, a melody, something that beats."""
    r=random.Random(seed); beat=.3+r.random()*.3; n=int(long*R); y=[0.]*n; root=r.randint(45,56); steps=[0,2,3,5,7,8,10]
    def note(at,dur,midi,vol,harm):
        f=440*2**((midi-69)/12); a=int(at*R); m=min(int(dur*R),n-a)
        for k,h in enumerate(harm,1):
            w=2*math.pi*f*k/R
            for i in range(m): y[a+i]+=vol*h*math.sin(w*i)*math.exp(-2.5*i/R)
    lead=[r.random() for _ in range(3)]; at=0.
    while at<long-1:
        d=r.choice([0,3,4,5]); 
        for x in (0,3 if r.random()<.5 else 4,7): note(at,beat*4,root+d+x,.16,[1,.4])
        t=at
        while t<at+beat*4: z=beat*r.choice([.5,1,1]); note(t,z,root+12+r.choice(steps)+12*r.randint(0,1),.2,lead); t+=z
        at+=beat*4
    for k in range(int(long/beat)):
        a=int(k*beat*R)
        for i in range(min(1500,n-a)): y[a+i]+=(r.random()-.5)*.5*math.exp(-i/250)
    top=max(map(abs,y)); b=array.array("h",(int(v/top*26000) for v in y)).tobytes()
    subprocess.run(["ffmpeg","-v","error","-y","-f","s16le","-ar",str(R),"-ac","1","-i","-","-f","lavfi","-i",f"anoisesrc=r=44100:a=.004:d={long}:seed={seed}","-filter_complex","[0]aresample=44100[a];[a][1]amix=normalize=0","-ac","2",name],input=b,check=True)
def up(path,to,d="Doubles"):
    b=open(path,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":to,"dir":d}),raw=b); assert c.status==200,(c.status,r)
lib=lambda: {x["path"].split("/")[-1]:x for x in c.get(S+"/media?flat=1&limit=500&q=&dir=Doubles")["files"]}
D=lambda kind="same": c.get(f"{S}/media/doubles?kind={kind}&limit=50")
mine=lambda g: any(x["path"].startswith("Doubles/") for x in g["copies"])
groups=lambda kind="same": [g for g in D(kind)["groups"] if mine(g)]
names=lambda g: [x["path"].split("/")[-1] for x in g["copies"]]
def search(mode="once"):
    r=c.post(S+"/media/doubles/search",{"mode":mode}); check("the search starts",c.status==200,r)
    return wait(lambda: (lambda d: d["search"]["done"]>=d["search"]["total"] and (mode=="always" or not d["search"]["mode"]) and d)(D()),240,1)
c.post(S+"/media/batch",{"do":"delete","dirs":["Doubles","Other"]})
for p in c.get(S+"/playlists"):
    if p["name"].startswith("t76"): c.delete(f"{S}/playlists/{p['id']}")

print("== the music")
with_=lambda t,a,*more: ["-metadata","title="+t,"-metadata","artist="+a,*more]
tune(1,"/tmp/a.wav"); tune(2,"/tmp/b.wav"); tune(3,"/tmp/c.wav",60); tune(4,"/tmp/d.wav"); ff("-f","lavfi","-i","color=red:s=300x300:d=1","-frames:v","1","/tmp/cover.jpg")
ff("-i","/tmp/a.wav","-map_metadata","-1","-af","adelay=2000:all=1","/tmp/a1.flac")                                    # the best, with two seconds of silence and no name
ff("-i","/tmp/a.wav","-i","/tmp/cover.jpg","-map","0:a","-map","1:v","-c:v","copy","-disposition:v","attached_pic",*with_("Blue Window","The Made Up"),"-metadata","album=First Album","-metadata","genre=Pop","-b:a","128k","/tmp/a2.mp3")
ff("-i","/tmp/a2.mp3","-map_metadata","-1",*with_("blue window (hq)","Made Up, The"),"-b:a","320k","/tmp/a3.mp3")                            # it only looks good
ff("-ss","3","-i","/tmp/a.wav","-af","volume=-9dB",*with_("Blue window","the made up"),"-c:a","aac","-b:a","160k","/tmp/a4.m4a")
ff("-i","/tmp/b.wav",*with_("Green Door","Somebody"),"-b:a","192k","/tmp/b1.mp3"); ff("-i","/tmp/b.wav",*with_("Green Door (Live)","Somebody"),"-c:a","libvorbis","-q:a","4","/tmp/b2.ogg")
ff("-i","/tmp/c.wav",*with_("Red Road","Nobody"),"-b:a","192k","/tmp/c1.mp3"); ff("-i","/tmp/c.wav","-af","aselect='not(between(t,20,35))',asetpts=N/SR/TB",*with_("Red Road (Radio Edit)","Nobody"),"-b:a","192k","/tmp/c2.mp3")
ff("-i","/tmp/d.wav",*with_("Blue Window","The Made Up"),"-b:a","192k","/tmp/d1.mp3")                                     # the same name, another song
ff("-f","lavfi","-i","anullsrc=r=44100:cl=stereo:d=30","-b:a","128k","/tmp/s1.mp3"); ff("-f","lavfi","-i","anullsrc=r=44100:cl=stereo:d=31","-b:a","128k","/tmp/s2.mp3")
c.post(S+"/media/folders",{"path":"Doubles"})
for f,n in (("a1.flac","Track 01.flac"),("a2.mp3","blue.mp3"),("a3.mp3","blue hq.mp3"),("a4.m4a","window.m4a"),("b1.mp3","green.mp3"),("b2.ogg","green live.ogg"),("c1.mp3","red.mp3"),("c2.mp3","red edit.mp3"),("d1.mp3","other.mp3"),("s1.mp3","silence 1.mp3"),("s2.mp3","silence 2.mp3")): up("/tmp/"+f,n)
L=wait(lambda: (lambda l: len(l)==11 and all(x["analyzed"] for x in l.values()) and l)(lib()),90,1); check("uploaded and measured",bool(L),lib().keys())
I={k:v["id"] for k,v in L.items()}

print("== nobody asked yet")
d=D(); check("nothing was listened to",not d["search"]["mode"] and not groups() and d["search"]["done"]<d["search"]["total"],d["search"])
role=c.post("/api/roles",{"name":"t76","stations":[{"station_id":1,"actions":["view","playlists"]}]}); u=c.post("/api/users",{"name":"Look","email":"look76@example.test","password":PW,"role_ids":[role["id"]]})
v=C(); v.post("/api/auth/login",{"email":"look76@example.test","password":PW})
for m,p,b in (("GET","/media/doubles",None),("POST","/media/doubles/search",{"mode":"once"}),("POST","/media/doubles/keep",{"groups":[{"keep":1,"drop":[2]}]}),("POST","/media/doubles/apart",{"one":1,"others":[2],"apart":True})):
    v.req(m,S+p,b); check("without the permission of the music: no "+m+" "+p,v.status==403,v.status)
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{role['id']}")

print("== the search")
t0=time.time(); d=search(); check("finished",bool(d),D()["search"]); print("   %.0f s for %d tracks"%(time.time()-t0,d["search"]["total"] if d else 0))
g=groups(); A=next((x for x in g if "blue.mp3" in names(x)),None); B=next((x for x in g if "green.mp3" in names(x)),None)
check("four copies under four names",A and sorted(names(A))==["Track 01.flac","blue hq.mp3","blue.mp3","window.m4a"],[names(x) for x in g])
check("two more, with a doubt about the names",B and len(B["copies"])==2 and B["doubt"] and not A["doubt"],B and (names(B),B["doubt"]))
check("nothing else",len(g)==2,[names(x) for x in g])
x={n:k for n,k in zip(names(A),A["copies"])}
check("the one without loss first",names(A)[0]=="Track 01.flac" and A["copies"][0]["lossless"],names(A))
check("the one that only looks good says so",x["blue hq.mp3"]["was"]==128 and x["blue hq.mp3"]["kbps"]==320 and not x["Track 01.flac"]["was"],(x["blue hq.mp3"]["was"],{n:k["top"] for n,k in x.items()}))
check("the one that was cut too",2<x["window.m4a"]["lacks"]<4 and names(A)[-1]=="window.m4a" and x["Track 01.flac"]["lacks"]==0,{n:k["lacks"] for n,k in x.items()})
check("it takes the name of another copy",x["Track 01.flac"]["names"]==I["blue.mp3"] or x["Track 01.flac"]["names"]==I["blue hq.mp3"],x["Track 01.flac"]["names"])
m=groups("similar"); check("the radio edit is similar, not the same",len(m)==1 and sorted(names(m[0]))==["red edit.mp3","red.mp3"] and 18<m[0]["copies"][0]["odd"]<22,[(names(z),z["copies"][0]["odd"]) for z in m])

print("== not the same")
r=c.post(S+"/media/doubles/apart",{"one":I["green.mp3"],"others":[I["green live.ogg"]],"apart":True}); check("said",c.status==200,r)
check("they left",len(groups())==1 and [sorted(names(z)) for z in groups("apart")]==[["green live.ogg","green.mp3"]],[names(z) for z in groups()])
c.post(S+"/media/doubles/keep",{"groups":[{"keep":I["green.mp3"],"drop":[I["green live.ogg"]]}]}); check("and nobody deletes one for the other",c.status==400 and "green live.ogg" in lib(),c.status)
c.post(S+"/media/batch",{"do":"analyze","ids":[I["green.mp3"]]}); wait(lambda: lib()["green.mp3"]["analyzed"]); search(); check("a new search does not forget it",len(groups())==1 and len(groups("apart"))==1)
c.post(S+"/media/doubles/apart",{"one":I["green.mp3"],"others":[I["green live.ogg"]],"apart":False}); check("together again",len(groups())==2 and not groups("apart"))

print("== keeping one")
def playlist(name,ids,**k):
    p=c.post(S+"/playlists",{"name":"t76 "+name,"type":"default","order":"sequential","is_enabled":False,**k})["id"]
    for i in ids: c.post(S+"/media/batch",{"do":"playlists","ids":[i],"add":[p]})
    return p
ids=lambda p: [y["media_id"] for y in c.get(f"{S}/playlists/{p}/songs")]
one=playlist("one",[I["red.mp3"],I["window.m4a"],I["other.mp3"],I["blue.mp3"]]); two=playlist("two",[I["blue.mp3"],I["other.mp3"],I["Track 01.flac"],I["red.mp3"]])
c.post(S+"/media/folders",{"path":"Other"}); c.post(S+"/media/batch",{"do":"move","ids":[I["blue hq.mp3"]],"to":"Other"}); link=playlist("folder",[]); c.post(f"{S}/playlists/{link}/folders",{"path":"Other"}); wait(lambda: ids(link)==[I["blue hq.mp3"]],20)
check("the playlists are ready",len(ids(one))==4 and len(ids(two))==4 and ids(link)==[I["blue hq.mp3"]],(ids(one),ids(two),ids(link)))
m=c.get(f"{S}/media/{I['blue.mp3']}"); c.put(f"{S}/media/{I['blue.mp3']}",{"cue_in":1.5,"cue_out":30,"fade_out":2,"amplify":3}); check("cue points on another copy",c.status==200)
pad=c.post(S+"/pads",{"media_id":I["blue.mp3"],"label":"t76","color":"#e4572e","mode":"once"}); run=c.post(S+"/rundowns",{"name":"t76","items":[{"kind":"track","title":"x","seconds":9,"media_id":I["window.m4a"]}]})
auto=c.post(S+"/automations",{"name":"t76","when":"clock","clock":359,"then":[{"do":"track","id":I["blue hq.mp3"]}]}); check("a button, a rundown, an automation",pad.get("id") and run.get("id") and auto.get("id"),(pad,run,auto))
ad=c.post(S+"/campaigns",{"name":"t76","per_day":1,"spots":[I["blue.mp3"],I["red.mp3"]],"versions":[{"name":"IT","countries":["IT"],"spots":[I["window.m4a"]]}]}); check("a sponsor",bool(ad.get("id")) and ad["versions"],ad); ads=lambda: next([z["spots"],[v["spots"] for v in z["versions"]]] for z in c.get(S+"/campaigns") if z["id"]==ad["id"])
was=c.get(S); c.put(S,{"enable_requests":True,"request_threshold":0,"request_delay":0})
hq=lib().get("blue hq.mp3") or c.get(f"{S}/media/{I['blue hq.mp3']}"); voter=C(); now=lambda: voter.get(P+"/nowplaying")["now"] or {}
c.post(f"{S}/media/{hq['id']}/queue?when=now"); check("one of them goes on air",bool(wait(lambda: now().get("title")==hq["title"],40)),now()); voter.post(P+"/vote",{"song_id":hq["song_id"],"value":1}); check("and somebody likes it",voter.status==200,voter.status); time.sleep(3); c.post(S+"/skip"); time.sleep(3)
q=c.post(f"{S}/media/{I['window.m4a']}/queue?when=later"); inq=lambda: [z["media_id"] for z in c.get(S+"/queue")]
check("in the queue",I["window.m4a"] in inq(),inq())
K=I["Track 01.flac"]; drop=[I[n] for n in ("blue.mp3","blue hq.mp3","window.m4a")]
c.post(S+"/media/doubles/keep",{"groups":[{"keep":K,"drop":[I["other.mp3"]]}]}); check("not for a track that is another song",c.status==400 and "other.mp3" in lib(),c.status)
c.post(S+"/media/doubles/keep",{"groups":[{"keep":K,"drop":drop+[999999]}]}); check("nor for one that is not there",c.status==400 and len(lib())==10,(c.status,len(lib())))
def places(): return [ids(one),ids(two),ids(link),ads(),[z["media_id"] for z in c.get(S+"/pads") if z["id"]==pad["id"]],[z["items"][0]["media_id"] for z in c.get(S+"/rundowns") if z["id"]==run["id"]],[z["then"][0]["id"] for z in c.get(S+"/automations") if z["id"]==auto["id"]]]
before=places(); old=c.get(f"{S}/media/{K}")
r=c.post(S+"/media/doubles/keep",{"groups":[{"keep":K,"drop":drop}]}); check("kept",c.status==200 and r["done"]==1 and not r["failed"],r)
l=lib(); check("the files are gone",not {"blue.mp3","window.m4a"}&set(l) and "Track 01.flac" in l and not c.get(S+"/media?flat=1&dir=Other")["files"],l.keys())
k=c.get(f"{S}/media/{K}"); check("it has a name now",(k["title"].lower()[:11],k["album"],k["genre"])==("blue window","First Album","Pop"),(k["title"],k["artist"],k["album"],k["genre"])); check("and a cover",k["art_updated_at"]>0)
check("the cue points moved with the silence",abs(k["cue_in"]-3.5)<.15 and abs(k["cue_out"]-32)<.15 and k["fade_out"]==2,(k["cue_in"],k["cue_out"],k["fade_out"])); check("as loud as the other one was",abs(k["amplify"]-3-(m["loudness"]-k["loudness"]))<.11,(k["amplify"],m["loudness"],k["loudness"]))
check("in the place of the first one",ids(one)==[I["red.mp3"],K,I["other.mp3"]],ids(one)); check("where it was, when it was there",ids(two)==[I["other.mp3"],K,I["red.mp3"]],ids(two))
check("also for a playlist that follows a folder",ids(link)==[K],ids(link)); c.post(S+"/media/rescan"); check("  and after a scan",ids(link)==[K],ids(link))
check("the button",[z["media_id"] for z in c.get(S+"/pads") if z["id"]==pad["id"]]==[K]); check("the rundown",[z["items"][0]["media_id"] for z in c.get(S+"/rundowns") if z["id"]==run["id"]]==[K]); check("the automation",[z["then"][0]["id"] for z in c.get(S+"/automations") if z["id"]==auto["id"]]==[K])
plays=c.get(f"{S}/media/{K}")["plays"]; check("it was on air, with its new name",plays>=1,plays); likes=[z for z in c.get(S+"/reports/votes") if z["song_id"]==k["song_id"]]; check("the vote is its own",len(likes)==1 and likes[0]["up"]>=1 and not any(z["song_id"]==hq["song_id"] for z in c.get(S+"/reports/votes") if hq["song_id"]!=k["song_id"]),likes)
check("the queue",K in inq() and I["window.m4a"] not in inq(),inq())
check("the ads",ads()==[[K,I["red.mp3"]],[[K]]],ads())
last=lambda: next(x for x in c.get(S+"/activity?limit=8")["rows"] if x["can_undo"]); after=places(); a=last(); c.post(f"/api/changes/{a['change']}/undo",{}); check("it can be put back",c.status==200,a)
l=lib(); check("the files are back",{"blue.mp3","window.m4a"}<=set(l) and bool(c.get(S+"/media?flat=1&dir=Other")["files"]),l.keys()); check("each one in its places",places()==before,(before,places())); k2=c.get(f"{S}/media/{K}"); check("and the kept one is as it was",[k2[x] for x in ("title","album","cue_in","amplify")]==[old[x] for x in ("title","album","cue_in","amplify")],k2)
a=last(); r=c.post(f"/api/changes/{a['change']}/undo",{}); check("and once more the other way",c.status==200 and places()==after,(r,a,after,places()))
c.post(S+"/media/doubles/keep",{"groups":[{"keep":K,"drop":drop}]}); check("twice: the list has changed",c.status==400 and "Track 01.flac" in lib(),c.status)
check("one group less",[names(z) for z in groups()]==[["green.mp3","green live.ogg"]] or [sorted(names(z)) for z in groups()]==[["green live.ogg","green.mp3"]],[names(z) for z in groups()])

print("== a new track")
ff("-i","/tmp/d.wav",*with_("Something else","Who knows"),"-c:a","libopus","-b:a","64k","/tmp/d2.opus"); up("/tmp/d2.opus","new.opus"); wait(lambda: lib().get("new.opus",{}).get("analyzed"),30)
d=search("always"); check("recognized when it arrives",any(sorted(names(z))==["new.opus","other.mp3"] for z in groups()),[names(z) for z in groups()]); check("it goes on watching",D()["search"]["mode"]=="always")
c.post(S+"/media/doubles/search",{"mode":""}); check("off",D()["search"]["mode"]=="")
c.post(S+"/media/doubles/search",{"mode":"never"}); check("only what exists",c.status==400,c.status)
for z in ("/pads/"+str(pad["id"]),"/campaigns/"+str(ad["id"]),"/rundowns/"+str(run["id"]),"/automations/"+str(auto["id"]),*(f"/playlists/{p}" for p in (one,two,link))): c.delete(S+z)
c.put(S,{"enable_requests":was["enable_requests"],"request_threshold":was["request_threshold"],"request_delay":was["request_delay"]}); c.post(S+"/media/batch",{"do":"delete","dirs":["Doubles","Other"]}); done()
