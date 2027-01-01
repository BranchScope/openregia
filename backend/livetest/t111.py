"""The rotation of a big station: new music plays often, then less, then it is a classic, never the same artist twice in a row; and the dress rehearsal, the queue and what is on air follow the same rule."""
from lib import *
import collections, datetime as D, uuid
c=admin(); T="/tmp/t111"; os.makedirs(T,exist_ok=True); now=lambda: D.datetime.now(D.timezone.utc); iso=lambda d: d.strftime("%Y-%m-%dT%H:%M:%SZ")
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t111"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t111"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T111"): c.delete(f"/api/roles/{r['id']}")
clean(); st=c.post("/api/stations",{"name":"T111 music"}); S="/api/stations/"+st["short_name"]
def up(i,title,artist,year=""):
    f=f"{T}/{i}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine={200+i*23}:d=45","-ar","22050","-b:a","32k","-metadata",f"title={title}","-metadata",f"artist={artist}","-metadata",f"date={year}",f],check=True)
    b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"{i}.mp3","dir":"T111"}),raw=b); assert c.status==200,(c.status,r); return (r.get("media") or r)["id"]
# Eight artists: six new tracks, and twenty-four of many years ago.
M={}
for i in range(30): M[("New " if i<6 else "Old ")+str(i)]=up(i,("New " if i<6 else "Old ")+str(i),f"Artist {i%8}","" if i<6 else "1985")
p=c.post(S+"/playlists",{"name":"Everything","type":"default","is_enabled":True}); c.post(S+f"/playlists/{p['id']}/songs",{"ids":list(M.values())},want=200)
R=S+"/rotation"; day=lambda h=24: [x for x in c.get(f"{S}/rehearsal?from={iso(now())}&hours={h}")["items"] if x["kind"]=="track"]
twice=lambda l: [(a["title"],b["title"]) for a,b in zip(l,l[1:]) if a["artist"]==b["artist"]]
def plays(l): n=collections.Counter(x["title"] for x in l); return n

print("== off to begin with")
r=c.get(R); check("off, with three ready ones to choose from",r["enabled"] is False and [x["style"] for x in r["styles"]]==["calm","big","hits"] and r["report"]["total"]==30,r)
q=wait(lambda: c.get(S+"/queue")); check("the queue says nothing of it",q and not any("New music" in l or "A classic" in l for x in q for l in x["log"]),q and q[0]["log"])
before=plays(day()); check("new and old play the same, a few more or less",max(before.values())-min(before.values())<=6,before)

print("== what is refused")
for name,b in (("no groups",{"enabled":True,"groups":[]}),("no weeks",{"enabled":True,"groups":[{"weeks":0,"per_day":3}]}),("too many plays",{"enabled":True,"groups":[{"weeks":3,"per_day":25}]}),("seven groups",{"enabled":True,"groups":[{"weeks":1,"per_day":1}]*7}),("a word for a number",{"enabled":True,"groups":"many"})):
    e=c.put(R,b); check(name,c.status==400 and e.get("error"),(c.status,e))
check("nothing was turned on",c.get(R)["enabled"] is False); c.post(R+"/move",{"media_ids":[M["Old 9"]],"group":0}); check("no track moves while it is off",c.status==400,c.status)
v=C(); v.get(R); check("not without signing in",v.status==401,v.status)
ro=c.post("/api/roles",{"name":"T111 eyes","stations":[{"station_id":st["id"],"actions":["view"]}]}); c.post("/api/users",{"name":"Eyes","email":"t111-eyes@example.test","password":"sample-T111-2026","role_ids":[ro["id"]]}); v.post("/api/auth/login",{"email":"t111-eyes@example.test","password":"sample-T111-2026"})
v.get(R); a=v.status; v.put(R,{"enabled":True,"groups":[{"weeks":1,"per_day":1}]}); b=v.status; v.post(R+"/move",{"media_ids":[1],"group":0}); check("who can only look looks, and changes nothing",(a,b,v.status)==(200,403,403),(a,b,v.status)); v.get("/api/stations/demo/rotation"); check("nor sees another station",v.status in (403,404),v.status)

print("== like a big station")
big=c.get(R)["styles"][1]; r=c.post(R+"/try",big); check("before choosing, it says what would happen",r["groups"][0]["tracks"]==6 and r["classics"]==24 and c.get(R)["enabled"] is False,r)
r=c.put(R,{**big,"enabled":True}); check("on",c.status==200 and r["enabled"] and r["style"]=="big" and r["report"]["groups"][0]["tracks"]==6 and r["report"]["classics"]==24,r)
q=wait(lambda: (lambda l: l if l and all(any("New music" in g or "A classic" in g for g in x["log"]) for x in l if not x["sent"]) else None)(c.get(S+"/queue")),20); check("the queue is chosen again, and says the group",bool(q),[x["log"] for x in c.get(S+"/queue")])
t0=time.time(); l=day(); took=time.time()-t0; n=plays(l); new=[n[t] for t in M if t[:3]=="New"]; old=[n[t] for t in M if t[:3]=="Old"]
print(f"     a day in {took:.1f} s: new {new}, old from {min(old)} to {max(old)}"); check("each new track plays about 5 times a day",4<=sum(new)/6<=5.5 and min(new)>=3 and max(new)<=7,new); check("the classics have the rest, all of them",min(old)>40,old); check("never the same artist twice in a row",not twice(l),twice(l)[:5])
g=[x["at"] for x in l if x["title"]=="New 0"]; g=[(D.datetime.fromisoformat(b)-D.datetime.fromisoformat(a)).total_seconds()/3600 for a,b in zip(g,g[1:])]; check("well apart during the day",min(g)>2,g)

print("== one rule for all: rehearsal, queue and air")
s=c.get(S); s["broadcast"]["queue_length"]=10; c.put(S,s,want=200); q=wait(lambda: (lambda l: l if len(l)>=10 else None)(c.get(S+"/queue")),20) or []; l=day(1)
check("the rehearsal begins with the queue",[x["title"] for x in q]==[x["title"] for x in l[:len(q)]] and len(q)>=10,([x["title"] for x in q],[x["title"] for x in l[:10]])); check("nor does the queue have the same artist twice",not twice(q),twice(q)); check("the same reasons in both",all(any("New music" in g or "A classic" in g for g in x["log"]) for x in l),[x["log"] for x in l][:3])

print("== by hand")
r=c.post(R+"/move",{"media_ids":[M["New 1"]],"group":1}); c.post(R+"/move",{"media_ids":[M["New 2"]],"group":2}); r=c.post(R+"/move",{"media_ids":[M["Old 9"],999999],"group":0}); by={x["title"]:x for x in r["report"]["tracks"]}
check("one goes on, one is a classic, one is new again",by["New 1"]["group"]==1 and "New 2" not in by and by["Old 9"]["group"]==0 and by["Old 9"]["by_hand"] and not by["New 0"]["by_hand"],by); n=plays(day()); print("    ",{k:n[k] for k in ("New 0","New 1","New 2","Old 9")}); check("and they play like the others of their group",3<=n["Old 9"]<=7 and 1<=n["New 1"]<=3 and n["New 2"]>40,n)
a=next(x for x in c.get(S+"/activity?limit=10")["rows"] if x.get("change")); c.post(f"/api/changes/{a['change']}/undo",{}); check("undone, it is a classic again",c.status==200 and "Old 9" not in {x["title"] for x in c.get(R)["report"]["tracks"]},c.status)
r=c.post(R+"/move",{"media_ids":[M["New 1"]],"group":-1}); check("back to the day it arrived",next(x for x in r["report"]["tracks"] if x["title"]=="New 1")["group"]==0)
c.post(R+"/move",{"media_ids":[M["New 3"]],"group":1}); c.post(S+"/media/batch",{"do":"delete","ids":[M["New 3"]]},want=200); r=c.get(R); check("a track that is deleted leaves its group",c.status==200 and "New 3" not in {x["title"] for x in r["report"]["tracks"]},r["report"]["tracks"])

print("== too much new music, and everything a classic")
r=c.put(R,{"enabled":True,"groups":[{"name":"Hot","weeks":2,"per_day":24}],"from":None}); check("numbers of one's own, and a name",r["style"]=="" and r["groups"][0]["name"]=="Hot" and r["report"]["slower"]>=1,r["report"]["slower"]); check("the name is in the reasons",wait(lambda: any("Hot" in g for x in c.get(S+"/queue") for g in x["log"]),25) or any("Hot" in g for x in day(3) for g in x["log"]))
r=c.put(R,{**big,"enabled":True,"from":iso(now())}); check("what was there is a classic",r["report"]["classics"]==29 and not r["report"]["tracks"],r["report"]); l=day(); n=plays(l); check("so they all play the same",max(n.values())-min(n.values())<=8 and not twice(l),(max(n.values()),min(n.values()),twice(l)[:3]))
M["Fresh"]=up(40,"Fresh","Somebody new"); c.post(S+f"/playlists/{p['id']}/songs",{"ids":[M["Fresh"]]}); r=c.get(R); check("what arrives now is new",[x["title"] for x in r["report"]["tracks"]]==["Fresh"],r["report"]["tracks"])

print("== off again")
a=c.get(S+"/activity?limit=10")["rows"]; r=c.put(R,{**big,"enabled":False}); check("off",r["enabled"] is False); q=wait(lambda: (lambda l: l if l and not any("A classic" in g or "New music" in g for x in l if not x["sent"] for g in x["log"]) else None)(c.get(S+"/queue")),20); check("the queue is as it always was",bool(q))
a=next(x for x in c.get(S+"/activity?limit=10")["rows"] if x.get("change")); c.post(f"/api/changes/{a['change']}/undo",{}); check("undone, it is on again",c.status==200 and c.get(R)["enabled"],c.status)
clean(); done()
