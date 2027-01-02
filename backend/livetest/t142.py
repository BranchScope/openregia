"""t142.py: the points of a track. Who may change them, and what they survive: new details, a file put in the place of another, undo, a track
   deleted by mistake, two copies that become one. What they do on air is tried in a browser: desk/t142.mjs"""
from lib import *
import uuid
c=admin(); S="/api/stations/demo"; PW2="sample-T142-2026"
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for u in c.get("/api/users"):
        if u["email"].startswith("t142"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T142"): c.delete(f"/api/roles/{r['id']}")
    l=[x["id"] for x in c.get(S+"/media?flat=1&q=T142&limit=50")["files"]]
    if l: c.post(S+"/media/batch",{"do":"delete","ids":l})
def setting(v): st=c.get(S); st["broadcast"]["cue_points"]=v; c.put(S,{"broadcast":st["broadcast"]}); return c.get(S)["broadcast"]["cue_points"]
clean(); setting("")
def person(name,actions):
    r=c.post("/api/roles",{"name":"T142 "+name,"stations":[{"station_id":c.get(S)["id"],"actions":actions}]})
    c.post("/api/users",{"name":name,"email":f"t142-{name.lower()}@example.test","password":PW2,"role_ids":[r["id"]]})
    v=C(); v.post("/api/auth/login",{"email":f"t142-{name.lower()}@example.test","password":PW2}); return v
def song(name,f,out=(),sec=90):
    n=name.rsplit(".",1)[1]; subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='{f}':s=44100:d={sec}",*out,"s."+n],check=True); b=open("s."+n,"rb").read()
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":""}),raw=b); return (r.get("media") or r)["id"]
beat="0.4*exp(-25*mod(t,0.5))*sin(2*PI*(200+20*mod(floor(t*2),7))*mod(t,0.5))+0.1*sin(2*PI*(300+40*mod(floor(t/4),9))*t)"
a=song("T142 One.flac",beat); P=f"{S}/media/{a}/points"; at=lambda v=c: [(x["n"],x["at"],x["name"]) for x in v.get(P)["points"]]
r=c.get(P); check("no points to begin with",r["points"]==[] and r["may"] is True,r); r=wait(lambda: (x:=c.get(P))["bpm"] and x,40); check("asking for them finds the beat",r and r["bpm"]==120 and abs(r["period"]-.5)<.001 and not r["measuring"],r)
c.put(P+"/3",{"at":31.25,"name":"Chorus"}); c.put(P+"/1",{"at":4.5}); check("two points, in order",at()==[(1,4.5,""),(3,31.25,"Chorus")],at()); c.put(P+"/3",{"at":32,"name":"Chorus"}); check("one that moves stays one",at()==[(1,4.5,""),(3,32,"Chorus")],at())
bad=[]
for n,b in ((0,{"at":1}),(9,{"at":1}),("x",{"at":1}),(2,{"at":-1}),(2,{"at":91})): c.put(f"{P}/{n}",b); bad.append(c.status)
check("nothing outside the track, and no ninth point",bad==[400]*5 and len(at())==2,bad); c.put(P+"/2",{"at":2,"name":"x"*99}); check("a name is short",len(at()[1][2])==24,at()); c.delete(P+"/2"); c.delete(P+"/2"); check("one that is not there cannot go away",c.status==404)

print("== who"); ann,dan,kim=person("Ann",["practice"]),person("Dan",["studio"]),person("Kim",["studio","media"]); code=lambda v,m,p,**k: (v.req(m,p,**k),v.status)[1]
check("who practices sees them and does not change them",at(ann)==at() and ann.get(P)["may"] is False and code(ann,"PUT",P+"/4",body={"at":5})==403 and code(ann,"DELETE",P+"/1")==403)
check("who goes live does",dan.get(P)["may"] and code(dan,"PUT",P+"/4",body={"at":5})==200); check("the station wants only who manages the music",setting("music")=="music" and dan.get(P)["may"] is False and code(dan,"PUT",P+"/4",body={"at":6})==403 and code(dan,"DELETE",P+"/4")==403)
check("   who does still can",kim.get(P)["may"] and code(kim,"DELETE",P+"/4")==200); check("   another word is no word",setting("anything")==""); check("nobody from outside",code(C(),"GET",P)==401 and code(C(),"PUT",P+"/4",body={"at":5})==401)
[c.delete(f"/api/stations/{x['uuid']}?confirm={x['short_name']}&files=1") for x in c.get("/api/stations") if x["name"]=="T142 other"]; o=c.post("/api/stations",{"name":"T142 other"}); c.get(f"/api/stations/{o['uuid']}/media/{a}/points"); check("another station does not have this track",c.status==404); c.put(f"/api/stations/{o['uuid']}/media/{a}/points/1",{"at":1}); check("   nor its points",c.status==404 and at()[0][1]==4.5); c.delete(f"/api/stations/{o['uuid']}?confirm={o['short_name']}&files=1")

print("== what they survive"); two=at(); m=c.get(f"{S}/media/{a}"); c.put(f"{S}/media/{a}",{"title":"T142 One, again","artist":"Somebody","genre":"Test"}); check("new details",c.status==200 and at()==two,at())
c.post(S+"/media/rename",{"path":m["path"],"to":"T142 Renamed.flac"}); c.post(S+"/media/rescan"); time.sleep(3); check("a new name of the file",at()==two,at())
def undo():
    r=next(x for x in c.get(S+"/activity?limit=20")["rows"] if x["can_undo"]); c.post(f"/api/changes/{r['change']}/undo",{}); return c.status==200
c.put(P+"/3",{"at":50}); check("undo puts a point back where it was",undo() and at()==two,at()); c.delete(P+"/1"); check("   and one that was taken away",len(at())==1 and undo() and at()==two,at())
c.post(S+"/media/batch",{"do":"delete","ids":[a]}); c.get(P); check("a track that is deleted takes them along",c.status==404); check("   and brings them back",undo() and at()==two,at())
b=song("T142 Copy.mp3",beat,["-b:a","192k"]); Q=f"{S}/media/{b}/points"; c.put(Q+"/3",{"at":10,"name":"Mine"}); c.put(Q+"/5",{"at":20,"name":"Only here"})
c.post(S+"/media/doubles/search",{"mode":"once"}); g=wait(lambda: [x for x in c.get(S+"/media/doubles?kind=same&limit=50").get("groups") or [] if {a,b}<={t["id"] for t in x["copies"]}],90); check("two copies of the same recording are found",g)
c.post(S+"/media/doubles/keep",{"groups":[{"keep":a,"drop":[b]}]}); check("one stays, with its points and those only the other had",c.status==200 and at()==two+[(5,20,"Only here")],(c.status,at()))
clean(); done()
