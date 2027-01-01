"""t122.py: the practice studio. What a browser records is made here: a voice that is right, too low, over the singing, and a hole in the music."""
from lib import *
import uuid, urllib.parse
c=admin(); S="/api/stations/demo"; P=S+"/practice"; PW2="sample-T122-2026"
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for u in c.get("/api/users"):
        if u["email"].startswith("t122"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T122"): c.delete(f"/api/roles/{r['id']}")
    for x in c.get(S+"/media?flat=1&q=T122&limit=50")["files"]: c.post(S+"/media/batch",{"do":"delete","ids":[x["id"]]})
clean(); st=c.get(S); sid=st["id"]
def person(name,actions):
    r=c.post("/api/roles",{"name":"T122 "+name,"stations":[{"station_id":sid,"actions":actions}]})
    c.post("/api/users",{"name":name,"email":f"t122-{name.lower()}@example.test","password":PW2,"role_ids":[r["id"]]})
    v=C(); v.post("/api/auth/login",{"email":f"t122-{name.lower()}@example.test","password":PW2}); check(f"{name} signs in",v.status==200,v.status); return v
ann=person("Ann",["practice"]); ben=person("Ben",["practice"]); kim=person("Kim",["view","streamers"]); dan=person("Dan",["studio"])

# who may only practice
me=ann.get("/api/me")["stations"][0]["permissions"]; check("who may only practice sees the station and the practice studio",sorted(me)==["practice","view"],me)
def code(v,p,m="GET",**k): v.req(m,p,**k); return v.status
WS={"Connection":"Upgrade","Upgrade":"websocket","Sec-WebSocket-Version":"13","Sec-WebSocket-Key":"dGhlIHNhbXBsZSBub25jZQ=="}
shut=[code(ann,S+"/studio/live",headers=WS),code(ann,S+"/studio/feed"),code(ann,S+"/studio/room",headers=WS),code(ann,S+"/studio/camera",headers=WS),code(ann,S+"/messages"),code(ann,S+"/queue/skip","POST"),code(ann,S+"/pads","POST",body={"media_id":1})]
check("   and can neither go live nor touch what is on air",all(x in (403,404,405) for x in shut) and shut[0]==403,shut)
check("   but has the music and the jingles",code(ann,S+"/media?flat=1&limit=1")==200 and code(ann,S+"/studio/pads")==200)
check("who may go live may practice too",code(dan,P)==200 and "practice" in dan.get("/api/me")["stations"][0]["permissions"])
check("nobody else may look",code(C(),P)==401)

# the sound of a browser: the music and the voice are two notes, of which only how loud they are counts
def db(v): return f"{10**((v+3)/20):.5f}"
def rec(name,expr,codec="libopus",t=60): subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='{expr}':s=48000:d={t}","-c:a",codec,"-b:a","96k","-f","webm",name],check=True); return open(name,"rb").read()
v=f"sin(2*PI*300*t)*({db(-19)}*between(t,5,10)+{db(-36)}*between(t,15,20)+{db(-19)}*between(t,28,36)+{db(-7)}*between(t,45,49))"
m=f"sin(2*PI*700*t)*({db(-30)}*(lt(t,38)+gt(t,42)))"
voice=rec("v.webm",v); sound=rec("s.webm",f"{v}+{m}|{v}+{m}")
flac=subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","sine=440:d=200","-metadata","title=T122 Sung","-f","flac","t.flac"],check=True) and open("t.flac","rb").read()
def song(name): return ((r:=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(flac),"name":name,"dir":""}),raw=flac)).get("media") or r)["id"]
sung,plain=song("T122 Sung.flac"),song("T122 Plain.flac"); c.put(f"{S}/media/{sung}/singing",{"vocals":12}); check("the track says where the singing starts",c.get(f"{S}/media/{sung}/singing")["at"]==12)
def up(v,b,part=300000):
    i=str(uuid.uuid4())
    for k in range(0,len(b),part): r=v.req("POST",f"{P}/upload?id={i}&offset={k}&total={len(b)}",raw=b[k:k+part])
    return r.get("file") if v.status==200 and r.get("done") else (v.status,r)
was=c.get(S+"/broadcasts")["total"] if "total" in c.get(S+"/broadcasts") else len(c.get(S+"/broadcasts")["rows"])
tracks=[{"media_id":sung,"title":"T122 Sung","artist":"","from":20,"to":38,"at":0},{"media_id":plain,"title":"T122 Plain","artist":"","from":42,"to":60,"at":0},{"media_id":0,"title":"<b>mine</b>","artist":"","from":0,"to":20,"at":0},{"media_id":0,"title":"upside down","artist":"","from":9,"to":3,"at":0}]
a,b=up(ann,sound),up(ann,voice); t0=time.time(); p=ann.post(P,{"sound":a,"voice":b,"tracks":tracks}); check("a practice is handed in",ann.status==200 and p["state"]=="measuring" and len(p["tracks"])==3,(ann.status,p))
one=f"{P}/{p['id']}"; r=wait(lambda: (x:=ann.get(one))["state"]!="measuring" and x); print(f"     measured in {time.time()-t0:.1f} s"); check("   and measured",r and r["state"]=="ready" and abs(r["length"]-60)<.3,r)
got=[(x["kind"],x["at"],x["for"],x["db"],x["title"]) for x in r["report"]["points"]]; near=lambda kind,at,long: any(k==kind and abs(t-at)<.4 and abs(f-long)<.5 for k,t,f,_,_ in got)
check("   the low voice is found",near("low",15,5),got); check("   the one over the singing, from the second it starts",near("sung",32.2,3.8),got); check("   the one that is too loud",near("loud",45,4),got); check("   the silence",near("silence",38,4),got)
check("   and nothing else",len(got)==4,got); check("   the good voice is the measure of the rest",abs(r["report"]["talk"]-22)<.6 and -15<r["report"]["voice"]<-12,(r["report"]["talk"],r["report"]["voice"]))
check("   one track, and the file of the computer, have no known singing",r["report"]["unknown"]==2,r["report"]["unknown"]); check("   the picture is there",len(r["report"]["voices"])>=500 and len(r["report"]["music"])==len(r["report"]["voices"]))
mp3=ann.get(one+"/audio"); check("   the recording plays again, and can be taken from the middle",mp3[:3] in (b"ID3",b"\xff\xfb\x90",b"\xff\xfb\x94") and ann.headers.get("Cache-Control")=="private, no-store" and code(ann,one+"/audio",headers={"Range":"bytes=5000-5999"})==206,(mp3[:4],ann.headers))

# it never was on air, and it is only of who made it and who teaches
o=c.get(S+"/overview"); now=c.get(S+"/broadcasts"); check("nothing went on air",not o.get("live") and (now.get("total") or len(now["rows"]))==was,o.get("live"))
check("another beginner does not see it",ben.get(P)["rows"]==[] and [code(ben,one),code(ben,one+"/audio"),code(ben,one,"DELETE"),code(ben,one,"PUT",body={"note":"x"})]==[404,404,404,403],ben.get(P))
check("who uses the real studio, and does not teach, neither",dan.get(P)["rows"]==[] and code(dan,one+"/audio")==404)
l=kim.get(P); check("who teaches does",[x["name"] for x in l["rows"] if x["id"]==p["id"]]==["Ann"] and l["teaches"] and l["rows"][0]["report"]["voices"] is None,l)
kim.put(one,{"note":"Good start.\nCloser to the microphone."}); n=ann.get(one); check("   and writes a note, which Ann reads",kim.status==200 and n["note"].startswith("Good start.\n") and n["note_by"]=="Kim",n["note"]); check("   Ann cannot write it",code(ann,one,"PUT",body={"note":"x"})==403)
other=next((x for x in c.get("/api/stations") if x["id"]!=sid),None) or c.post("/api/stations",{"name":"T122 other"}); check("   another station does not have it",code(c,f"/api/stations/{other['uuid']}/practice/{p['id']}")==404)
if other["name"]=="T122 other": c.delete(f"/api/stations/{other['uuid']}")

# what goes wrong
junk=up(ann,b"not a sound at all"*50); r=ann.post(P,{"sound":junk,"voice":up(ann,voice),"tracks":[]}); check("a file that is not a sound is refused, in words",ann.status==400 and "recording" in r["error"],r)
mine=up(ben,voice); r=ann.post(P,{"sound":mine,"voice":mine,"tracks":[]}); a=ann.status; ann.post(P,{"sound":mine,"voice":up(ann,voice),"tracks":[]}); check("nobody hands in the upload of somebody else",a==400 and ann.status==400,(a,ann.status))
ann.post(P,{"sound":"../../secret","voice":"x"*9,"tracks":[]}); check("no path from outside",ann.status==400); ann.req("POST",f"{P}/upload?id={uuid.uuid4()}&offset=0&total={400<<20}",raw=b"x"); check("nor something enormous",ann.status==400,ann.status)
check("none of these left anything",len(ann.get(P)["rows"])==1)
w=rec("w.webm",v,t=3); again=ann.post(P,{"sound":up(ann,w),"voice":up(ann,w),"tracks":[]}); ann.delete(f"{P}/{again['id']}"); check("one that is deleted while it is measured stays deleted",ann.status==200 and not wait(lambda: [x for x in ann.get(P)["rows"] if x["id"]==again["id"]],4))
check("there is no way back for a voice: the log does not offer it",not any(x.get("change") and x.get("class")=="practice" and x.get("undo") for x in c.get("/api/audit?limit=20").get("rows",[])))
u=next(x for x in c.get("/api/users") if x["email"]=="t122-ann@example.test"); c.delete(f"/api/users/{u['id']}"); check("who leaves takes their practices with them",code(kim,one)==404 and code(kim,one+"/audio")==404)
clean(); done()
