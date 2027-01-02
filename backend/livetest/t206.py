"""The log of the shift: the sheet that is already written at the end of a live show, the two lines of who hosted, and who reads it."""
from lib import *
import atexit, random
c=admin(); S="/api/stations/demo"; L=S+"/shift-log"; P="/api/public/demo"; v=C(); db=Pg(); own=c.get("/api/settings")["trust_proxy"]; c.put("/api/settings",{"trust_proxy":True}); MINE={"X-Forwarded-For":f"198.18.{random.randrange(256)}.{random.randrange(1,255)}"} # a new address: who tries twice is not slowed down
def wait(f,t=25,every=.4):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for x in c.get(S+"/streamers"):
        if x["username"] in ("t206ada","t206bob"): c.delete(f"{S}/streamers/{x['id']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t206"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"]=="T206": c.delete(f"/api/roles/{r['id']}")
    for x in c.get(S+"/shows"):
        if x["name"]=="T206 show": c.delete(f"{S}/shows/{x['id']}")
    db("DELETE FROM shift_logs"); c.put(L,{"days":0})
clean(); old=c.get(S); sid=old["id"]; o=lambda: c.get(S+"/overview")
c.put(S,{"enable_streamers":True,"enable_messages":True,"broadcast":{**old["broadcast"],"silence_seconds":5,"silence_skip":False}},want=200)
c.post(S+"/restart"); time.sleep(1); wait(lambda: o()["status"]["running"])
dj=lambda u,n: c.post(S+"/streamers",{"username":u,"password":"secret999","display_name":n,"is_active":True},want=201)
ada,bob=dj("t206ada","Ada"),dj("t206bob","Bob"); sh=c.post(S+"/shows",{"name":"T206 show","streamers":[ada["id"]]})
def live(d,f="sine=440",sec=600):
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"{f}:d={sec}","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://{d['username']}:secret999@{HOST}:8000/demo"]); atexit.register(p.kill); wait(lambda: o()["live"],15); return p
title=lambda d,x: subprocess.run(["curl","-s","-u",f"{d['username']}:secret999",f"http://{HOST}:8000/admin/metadata?mode=updinfo&mount=/demo&song="+urllib.parse.quote(x)],capture_output=True)
n=lambda q="": int(db("SELECT count(*) FROM shift_logs "+q)[0][0])
over=lambda p: (p.kill(),p.wait(),wait(lambda: not o()["live"],20))

print("== off until somebody turns it on"); d=c.get(L); check("nothing is kept",d=={"days":0,"last":[],"more":False},d)
p=live(ada); time.sleep(2); over(p); time.sleep(1); check("a show leaves nothing",n()==0,n())
m=v.post(P+"/studio/shifts",{"user":"t206bob","password":"secret999"}); check("nor to the DJs without an account",m.get("sheets")==[],m)
c.put(L,{"days":30},want=200); check("turned on",c.get(L)["days"]==30)

print("== a show"); p=live(ada); wait(lambda: db("SELECT id FROM shift_logs"),10); title(ada,"The Generators - First"); time.sleep(1.5); title(ada,"The Generators - Second"); time.sleep(1.5)
# a listener who stays, and two messages
ears=[subprocess.Popen(["curl","-sN","-o","/dev/null",f"http://{HOST}:8080/listen/demo/radio.mp3"]) for _ in range(2)]
for who,x in (("Leo","Hello from Rome"),("Mia","A word for who comes next")): v.post(P+"/messages",{"name":who,"text":x},headers=MINE); time.sleep(.3)
ms=c.get(S+"/messages")["rows"]; mia=next((x for x in ms if x["name"]=="Mia"),None); check("the messages came",mia,(v.status,ms[:2])); c.put(f"{S}/messages/{mia['id']}/mark",{"marked":True},want=200)
time.sleep(2); over(p); check("the sheet is there, and the list waits until it is worth reading",wait(lambda: n("WHERE ended_at IS NOT NULL")==1,5) and c.get(L)["last"]==[],c.get(L))
print("== cut off, and back"); p=live(ada,"aevalsrc=0"); wait(lambda: n("WHERE troubles::text LIKE '%silence%'"),30); over(p); time.sleep(1); [e.kill() for e in ears]
check("it is still one sheet",n()==1); db("UPDATE shift_logs SET started_at=started_at-interval '2 minutes'")
x=wait(lambda: c.get(L)["last"],5)[0]; check("who, and in which show",(x["host"],x["show"],x["notes"],x["mine"])==("Ada","T206 show","",False),x); check("without the tracks, in the list","tracks" not in x,x)
k=[y["kind"] for y in x["troubles"]]; check("what broke: it was cut off, and came back","cut" in k and next(y for y in x["troubles"] if y["kind"]=="cut")["end"],x["troubles"]); check("   and there was silence",wait(lambda: "silence" in [y["kind"] for y in c.get(L)["last"][0]["troubles"]],3) and all(y["end"] for y in c.get(L)["last"][0]["troubles"]),x["troubles"])
check("how many wrote",(x["messages"],x["voices"],x["calls"],x["guests"])==(2,0,0,0),x); check("how many were listening",x["peak"]>=2 and x["peak_at"],(x["peak"],x["peak_at"]))
w=c.get(f"{L}/{x['id']}"); check("what went on air, without the name of who was talking",[y["title"] for y in w["tracks"]]==["First","Second"] and w["played"]==2,w["tracks"]); check("the messages that were marked, and only those",[y["name"] for y in w["marked"]]==["Mia"],w["marked"])
c.delete(f"{S}/messages/{mia['id']}"); w=c.get(f"{L}/{x['id']}"); check("   they go away with the message",w["marked"]==[] and "Mia" not in json.dumps(w),w["marked"])

print("== two lines for who comes next")
A=lambda what="",**k: v.post(P+"/studio/shifts"+what,{"user":"t206ada","password":"secret999",**k}); B=lambda what="",**k: v.post(P+"/studio/shifts"+what,{"user":"t206bob","password":"secret999",**k})
r=A("/sheet",id=x["id"],note="The second microphone crackles."); check("Ada writes them, without an account",r["sheets"][0]["notes"]=="The second microphone crackles." and r["sheets"][0]["noted_by"]=="Ada",r)
r=B(); check("Bob reads them before going on air",r["sheets"][0]["notes"].startswith("The second") and not r["sheets"][0]["mine"] and r["sheets"][0]["marked"]==[],r["sheets"]); B("/sheet",id=x["id"],note="No"); check("   and cannot change them",v.status==404,v.status)
check("they are on the board of the team",c.get(L)["last"][0]["notes"].startswith("The second")); v.post(P+"/studio/shifts/sheet",{"user":"t206ada","password":"wrong","id":x["id"],"note":"x"}); check("a wrong password changes nothing",v.status>=400 and c.get(L)["last"][0]["noted_by"]=="Ada",v.status)
role=c.post("/api/roles",{"name":"T206","stations":[{"station_id":sid,"actions":["view"]}]}); u=c.post("/api/users",{"email":"t206@example.test","name":"Eve","password":"sample-T206-2026","role_ids":[role["id"]]}); e=C(); e.post("/api/auth/login",{"email":"t206@example.test","password":"sample-T206-2026"})
check("who may only look reads them",e.get(L)["last"][0]["host"]=="Ada"); no=[]
for how,path,b in (("PUT",f"{L}/{x['id']}",{"notes":"x"}),("DELETE",f"{L}/{x['id']}",None),("PUT",L,{"days":1})): e.req(how,path,b); no.append(e.status)
check("   and changes nothing",no==[403]*3,no)
p2=c.post("/api/stations",{"name":"T206 other","short_name":"t206"}); c.get(f"/api/stations/{p2['id']}/shift-log/{x['id']}"); check("another station does not see it",c.status==404,c.status); c.delete(f"/api/stations/{p2['id']}?files=1&confirm=t206")
c.put(f"{L}/{x['id']}",{"notes":"The second microphone is fine again."},want=200); a=next(y for y in c.get(S+"/activity?limit=5")["rows"] if "shift" in y["class"]); c.post(f"/api/changes/{a['change']}/undo",{}); check("Undo brings the words back",c.get(L)["last"][0]["notes"]=="The second microphone crackles.",(c.status,c.get(L)["last"][0]["notes"]))
print("== no longer than the station says"); db("UPDATE shift_logs SET started_at=now()-interval '31 days', ended_at=now()-interval '31 days'+interval '1 hour'"); check("still there",len(c.get(L)["last"])==1)
c.put(L,{"days":0},want=200); check("off again, the list is empty",c.get(L)["last"]==[])
c.put(L,{"days":30},want=200); c.delete(f"{L}/{x['id']}",want=200); check("and one can be deleted",c.get(L)["last"]==[])
clean(); c.put("/api/settings",{"trust_proxy":own}); c.put(S,{"enable_streamers":old["enable_streamers"],"enable_messages":old["enable_messages"],"broadcast":old["broadcast"]},want=200); time.sleep(4); c.post(S+"/restart"); done() # the alarm must hear the music before the audio engine goes
