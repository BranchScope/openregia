"""What no other test touched: the devices that are signed in, signing out, the list of the permissions, the photo of a DJ on the
public page, a donation taken away, a storage whose move is stopped."""
from lib import *
import subprocess, uuid
c=admin(); S="/api/stations/1"; P="/api/public/demo"; MAIL="t130@example.test"; PWD="a good password 130"
for u in c.get("/api/users"):
    if u["email"]==MAIL: c.delete(f"/api/users/{u['id']}")
role=c.post("/api/roles",{"name":"t130","stations":[{"station_id":1,"actions":["view"]}]}); u=c.post("/api/users",{"name":"T130","email":MAIL,"password":PWD,"role_ids":[role["id"]]}); check("a person",c.status==200,u)
def enter():
    x=C(); x.post("/api/auth/login",{"email":MAIL,"password":PWD}); assert x.status==200,x.status; return x
a,b=enter(),enter(); l=a.get("/api/me/sessions"); check("two devices, and it says which one is this",len(l)==2 and sum(bool(s.get("current")) for s in l)==1,l)
check("nothing in the list lets anybody in",not any(len(str(v))>40 for s in l for k,v in s.items() if k not in ("user_agent","id")),l)
other=[s for s in l if not s.get("current")][0]; mine=c.get("/api/me/sessions")[0]
a.delete(f"/api/me/sessions/{mine['id']}"); c.get("/api/me"); check("the device of somebody else stays signed in",c.status==200,c.status)
a.delete(f"/api/me/sessions/{other['id']}"); b.get("/api/me"); check("the other device is out",a.status==200 and b.status==401,(a.status,b.status)); a.get("/api/me"); check("this one is not",a.status==200,a.status)
ck=dict(a.h) if hasattr(a,"h") else None; a.post("/api/auth/logout"); check("signing out",a.status==200,a.status); a.get("/api/me"); check("closes the door",a.status==401,a.status); check("one device less",len(enter().get("/api/me/sessions"))==1,0)
p=c.get("/api/permissions"); check("the permissions, for everything and for a station","view" in dict(p["station"]) and "users" in dict(p["global"]),p); r=c.post("/api/roles",{"name":"t130b","global":["nonsense"],"stations":[{"station_id":1,"actions":["fly","view"]}]}); check("one that does not exist is left out",c.status==200 and r["global"]==[] and r["stations"][0]["actions"]==["view"],(c.status,r))
if c.status<300: c.delete(f"/api/roles/{r['id']}")
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{role['id']}")
# The photo of a DJ.
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","color=red:s=1400x900:d=0.1","-frames:v","1","/tmp/t130.jpg"],check=True); J=open("/tmp/t130.jpg","rb").read()
for x in c.get(S+"/streamers"):
    if x["username"]=="t130": c.delete(f"{S}/streamers/{x['id']}")
d=c.post(S+"/streamers",{"username":"t130","display_name":"T130","password":"secret999"}); v=C(); none=v.req("GET",f"{P}/streamer-art/{d['id']}"); check("without a photo there is a drawing",v.status==200,v.status)
c.req("POST",f"{S}/streamers/{d['id']}/art",raw=J); x=v.req("GET",f"{P}/streamer-art/{d['id']}"); check("with a photo, it is a picture",v.status==200 and isinstance(x,bytes) and x[:2]==b"\xff\xd8" and x!=none,(c.status,v.status)); c.req("POST",f"{S}/streamers/{d['id']}/art",raw=b"<svg onload=alert(1)>"); check("something that is not a picture is refused",c.status==400,c.status)
check("who does not exist has the drawing",v.req("GET",f"{P}/streamer-art/999999")==none,v.status); c.delete(f"{S}/streamers/{d['id']}"); check("and so does who was deleted",v.req("GET",f"{P}/streamer-art/{d['id']}")==none,v.status)
# A donation written by mistake.
for x in c.get(S+"/goals"): c.delete(f"{S}/goals/{x['id']}")
g=c.post(S+"/goals",{"title":"T130","target":10000,"currency":"EUR","amounts":True}); c.post(S+"/gifts",{"name":"Ada","amount":700,"shown":True}); c.post(S+"/gifts",{"name":"Bea","amount":300,"shown":True}); tot=lambda: (v.get(P+"/goal") or {}).get("got")
n=tot(); check("two donations",n==1000,v.get(P+"/goal")); k=[x for x in c.get(S+"/gifts") if x["name"]=="Bea"][0]; c.delete(f"{S}/gifts/{k['id']}"); time.sleep(1); check("one goes away, and the bar goes back",c.status==200 and tot()==700,(c.status,tot())); c.delete(f"{S}/gifts/{k['id']}"); check("only once",c.status==404,c.status)
c.delete(f"{S}/goals/{g['id']}")
# A move that is stopped halfway.
old=[x for x in c.get("/api/storage") if x["id"]==c.get(S)["media_storage_id"]][0]; n=c.post("/api/storage",{"name":"t130 shelf","type":"media","adapter":"local"}); before=sorted(m["path"] for m in c.get(S+"/media?flat=1&limit=500")["files"])
r=c.post(f"/api/storage/{old['id']}/move",{"to":n["id"]}); check("a move begins",c.status==200,(c.status,r)); c.delete(f"/api/storage/{old['id']}/move"); check("and is stopped",c.status==200,c.status); time.sleep(4)
now=[x for x in c.get("/api/storage") if x["id"] in (old["id"],n["id"])]; at=c.get(S)["media_storage_id"]; after=sorted(m["path"] for m in c.get(S+"/media?flat=1&limit=500")["files"]); check("no track is lost, wherever it was",after==before,(len(before),len(after),sorted(set(after)^set(before))[:12]))
check("no move is left open",not any(x.get("move_to") for x in now),now); k=http.client.HTTPConnection(HOST,8080,timeout=15); k.request("GET","/listen/demo/radio.mp3"); q=k.getresponse(); check("the radio plays",len(q.read(40000))==40000,q.status)
if at==old["id"]: c.delete(f"/api/storage/{n['id']}"); check("the new storage can be deleted",c.status==200,c.status)
done()
