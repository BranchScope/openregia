"""What people change can be put back: details, lists, settings, files."""
from lib import *
import urllib.parse, uuid
c=admin()
def wait_for(f,t=40):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(.5)
name="undo-test"; c.delete(f"/api/stations/{name}?confirm={name}&files=1"); st=c.post("/api/stations",{"name":name}); S=f"/api/stations/{st['id']}"
def last(): return c.get(S+"/activity?limit=5")["rows"][0]
def undo(x,force=False,want=200): return c.req("POST",f"/api/changes/{x['change'] if isinstance(x,dict) else x}/undo",{"force":force},want=want)
ids=[]
for i in range(4):
    f=f"/tmp/t80-{i}.mp3"; subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"sine=frequency={300+100*i}:duration=8","-metadata",f"title=Song {i}","-metadata",f"artist=Band {i}",f],check=True)
    b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"song-{i}.mp3","dir":"Pop"}),raw=b,want=200)
def lib():
    r=c.get(S+"/media?limit=100&q=Band"); return {m["path"]:m for m in sorted(r.get("rows") or r.get("files") or r.get("tracks") or [],key=lambda m:m["path"])}
m=lib(); check("four songs",len(m)==4,list(m))
ids=[x["id"] for x in m.values()]
p=c.post(S+"/playlists",{"name":"Morning","type":"default","weight":3}); c.post(S+"/media/batch",{"do":"playlists","ids":ids,"add":[p["id"]]},want=200)
songs=lambda: [x.get("media_id") or x["id"] for x in (lambda r:r if isinstance(r,list) else r.get("rows") or r.get("songs") or [])(c.get(f"{S}/playlists/{p['id']}/songs"))]
before=songs(); check("they are in the list",len(before)==4,before)
# ---- details
k=list(m)[0]; one=m[k]
c.put(f"{S}/media/{one['id']}",{"title":"Wrong"}); a=last(); check("the log says that it can be put back",a["can_undo"] and a["change"],a)
check("the title changed",lib()[k]["title"]=="Wrong")
undo(a); check("the title is the one of before",lib()[k]["title"]==one["title"],lib()[k]["title"])
x=last(); check("putting back is in the log too",x["operation"]=="undo" and x["can_undo"],x)
undo(x); check("and can be put back in its turn",lib()[k]["title"]=="Wrong")
# ---- a list, with the order of what is inside
c.delete(f"{S}/playlists/{p['id']}"); a=last(); check("the list is gone",all(x["id"]!=p["id"] for x in c.get(S+"/playlists")))
undo(a); q=next((x for x in c.get(S+"/playlists") if x["id"]==p["id"]),None); check("the list is back, as it was",q and q["name"]=="Morning" and q["weight"]==3,q); check("with its songs in the same order",songs()==before,songs())
# ---- files
c.post(S+"/media/batch",{"do":"delete","ids":ids[:2]}) ; check("two songs deleted",len(lib())==2,list(lib()))
a=last(); rows=c.get(S+"/activity?limit=5")["rows"]; print("   ",[(x["operation"],x["class"],x["target"],x["can_undo"]) for x in rows])
undo(a); check("the songs are back",len(lib())==4,list(lib())); check("in the list too",songs()==before,songs())
r=c.req("GET",f"{S}/media/{ids[0]}/audio",want=200); check("and they can be heard",len(r)>20000,len(r))
# ---- something else changed in the meantime
pl=f"{S}/playlists/{p['id']}"
c.put(pl,{"name":"Evening"}); a=last(); c.put(pl,{"weight":5}); undo(a); q=c.get(pl); check("only what that change did goes back",q["name"]=="Morning" and q["weight"]==5,(q["name"],q["weight"]))
c.put(pl,{"name":"Noon"}); a=last(); c.put(pl,{"name":"Night"}); r=undo(a); check("it asks when it was changed again",r["changed"]==["Night"],r); check("and touches nothing",c.get(pl)["name"]=="Night")
undo(a,True); check("with a yes it goes back all the same",c.get(pl)["name"]=="Morning",c.get(pl)["name"])
# ---- settings of the station: one at a time
b=c.get(S)["broadcast"]; c.put(S,{"broadcast":{**b,"crossfade_seconds":7}}); a=last(); b2=c.get(S)["broadcast"]; c.put(S,{"broadcast":{**b2,"listen_buffer":4}})
r=undo(a); n=c.get(S)["broadcast"]; check("a setting goes back, the others stay",r["changed"] in (None,[]) and n["crossfade_seconds"]==b["crossfade_seconds"] and n["listen_buffer"]==4,(r,n["crossfade_seconds"],n["listen_buffer"]))
# ---- general settings, with a secret inside
g=c.get("/api/settings"); c.put("/api/settings",{"instance_name":"Wrong name"}); a=c.get("/api/audit?limit=3")["rows"][0]; undo(a); check("the general settings go back",c.get("/api/settings")["instance_name"]==g["instance_name"],c.get("/api/settings")["instance_name"])
# ---- what was added goes away, and comes back
b=open("/tmp/t80-3.mp3","rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"extra.mp3","dir":"Pop"}),raw=b,want=200); a=last(); check("five songs",len(lib())==5,(len(lib()),a))
undo(a); c.post(S+"/media/rescan"); time.sleep(10); check("an upload that is undone takes its file away",len(lib())==4,list(lib()))
undo(last()); check("and brings it back",len(lib())==5,list(lib())); n=next(x["id"] for p,x in lib().items() if p.endswith("extra.mp3")); r=c.req("GET",f"{S}/media/{n}/audio",want=200); check("with the sound",len(r)>20000); c.post(S+"/media/batch",{"do":"delete","ids":[n]})
# ---- a folder that changes name
c.post(S+"/media/rename",{"from":"Pop","name":"Rock"},want=200); ok=all(x.startswith("Rock/") for x in lib()); check("the folder changed name",ok,list(lib()))
if ok: undo(last()); check("the folder has its name again",all(x.startswith("Pop/") for x in lib()),list(lib())); r=c.req("GET",f"{S}/media/{ids[1]}/audio",want=200); check("with the files inside",len(r)>20000)
# ---- who may
u=c.post("/api/users",{"name":"Reader","email":f"reader-{uuid.uuid4().hex[:6]}@example.com","password":"correct-horse-battery-1"})
d=C(); d.post("/api/auth/login",{"email":u["email"],"password":"correct-horse-battery-1"})
c.put(pl,{"name":"Only mine"}); a=last(); r=d.req("POST",f"/api/changes/{a['change']}/undo",{},want=None); check("nobody else can",c.get(pl)["name"]=="Only mine",r)
# ---- the whole station
kept=c.get(S); c.delete(f"/api/stations/{name}?confirm={name}"); a=c.get("/api/audit?limit=3")["rows"][0]; check("the station is gone",all(x["id"]!=st["id"] for x in c.get("/api/stations")))
undo(a); check("the station is back",wait_for(lambda: c.get(S+"/overview")["status"]["running"],40)); check("with its music and its lists",len(lib())==4 and songs()==before,(len(lib()),songs()))
# ---- the bin
c.post(S+"/media/batch",{"do":"delete","ids":[ids[3]]}); a=last(); sid=c.get(S)["media_storage_id"]; l=next(x for x in c.get("/api/storage") if x["id"]==sid); check("the bin says how much it weighs",l.get("bin_bytes",0)>20000,l.get("bin_bytes"))
c.post(f"/api/storage/{sid}/bin/empty"); l=next(x for x in c.get("/api/storage") if x["id"]==sid); check("the bin can be emptied",not l.get("bin_bytes"),l.get("bin_bytes")); check("then it cannot be put back",not last()["can_undo"],last())
c.put(S+"/reports/month/post",{"enabled":True,"mails":["ann@example.com"]}); c.put(S+"/reports/month/post",{"mails":["bob@example.com"]}); undo(last()); p=c.get(S+"/reports/month/post"); check("who receives the month is as before",p.get("mails")==["ann@example.com"] and p["enabled"],p)
q=c.get(S+"/alexa"); c.put(S+"/alexa",{"name":"radio river","locale":"en-US"}); undo(last()); check("the name for Alexa too",c.get(S+"/alexa")["name"]==q["name"],q)
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/stations/{name}?confirm={name}&files=1")
done()
