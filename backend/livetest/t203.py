"""A week in ten minutes: the draft made from a few answers, tried track by track while it is nowhere, put on air in one change, and taken back. On a station of its own, with a library that exists only in the database."""
from lib import *
import datetime
c=admin(); db=Pg(); N="t203"
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"]==N: c.delete(f"/api/stations/{x['id']}?files=1&confirm={N}")
    for u in c.get("/api/users"):
        if u["email"].startswith(N): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T203"): c.delete(f"/api/roles/{r['id']}")
clean(); st=c.post("/api/stations",{"name":"T203 radio","short_name":N,"timezone":"Europe/Rome"}); S="/api/stations/"+N; W=S+"/week"; sid=int(st["id"]); store=int(db(f"SELECT media_storage_id FROM stations WHERE id={sid}")[0][0])
def tracks(genre,n,year="1985",folder="",days=400,secs=240):
    db(f"""INSERT INTO media (storage_id,unique_id,song_id,path,title,artist,artists,genre,year,length,uploaded_at,analyzed,custom)
      SELECT {store},md5('{genre}{folder}'||i||random()),md5('{genre}{folder}'||i),'{folder or genre}/'||i||'.mp3','{genre} '||i,'Band '||(i%40)||' of {genre}',('["Band '||(i%40)||' of {genre}"]')::jsonb,'{genre}','{year}',{secs},now()-interval '{days} days',true,'{{}}'::jsonb FROM generate_series(1,{n}) i""")
plan=lambda want=200,**k: c.post(W+"/plan",{"kind":"company","for":"all","talk":"some","new":"some","skip":[],"own":{},"turns":[],"keep":[],**k},want=want)
def at(w,day,h): return w["lists"][w["hours"][day*24+h]]
genres=lambda x: {r["value"] for r in x["smart"]["rules"]}

print("== an empty library says so"); d=c.get(W); check("nothing is there",d["music"]["tracks"]==0 and not any(x["keep"] for x in d["today"]),d); r=c.post(W+"/plan",{"kind":"company","for":"all","talk":"some","new":"some"}); check("   and no week comes out of it",c.status==400 and "Music" in str(r),(c.status,r))
for g,y in (("Jazz","1965"),("Pop","1985"),("Rock","1975"),("Dance","1995")): tracks(g,300,y)
tracks("Pop",60,"2026",folder="Italiane",days=5)
print("== what is there today"); rule=lambda v: {"enabled":True,"rules":[{"field":"genre","op":"is","value":v}]}
old=c.post(S+"/playlists",{"name":"T203 old","smart":rule("Rock")}); mine=c.post(S+"/playlists",{"name":"T203 show list","smart":rule("Jazz"),"schedule":[{"start_time":830,"end_time":930,"days":[1]}]}); sh=c.post(S+"/shows",{"name":"T203 show","playlists":[mine["id"]]})
ck=c.post(S+"/clocks",{"name":"T203 clock","slots":[{"at":10,"do":"playlist","playlist_id":old["id"],"count":1}],"hours":list(range(168))}); dj=c.post(S+"/streamers",{"username":"t203ada","password":"secret999","display_name":"Ada","is_active":True})
d=c.get(W); m=d["music"]; check("how much music, and which",m["tracks"]==1260 and 83<m["hours"]<85 and m["genres"][0]["name"]=="Pop" and m["genres"][0]["tracks"]==360 and m["fresh"]==60,m); t={x["name"]:x for x in d["today"]}; check("what belongs to a show is better if it stays",t["T203 show list"]["keep"] and t["T203 show list"]["show"]=="T203 show" and not t["T203 old"]["keep"],t)

print("== the draft"); w=plan(keep=[mine["id"]],own={"field":"folder","value":"Italiane","every":3}); names=[x["name"] for x in w["lists"]]; check("a week of 168 hours",len(w["hours"])==168 and len(w["lists"])>=5,names)
check("the night is calm",genres(at(w,1,3))=={"Jazz"},at(w,1,3)); check("the morning is not","Jazz" not in genres(at(w,1,8)) and "Pop" in genres(at(w,1,8)),at(w,1,8)); check("Friday night is for dancing",genres(at(w,4,23))=={"Rock","Dance"},at(w,4,23))
ours=next(x for x in w["lists"] if x["role"]=="own"); check("the songs in our language, one out of three",ours["every"]==2 and ours["tracks"]==60,ours); check("new music has its hour",any(x["role"]=="new" and x["tracks"]==60 for x in w["lists"]),names)
check("honest: no jingles, nothing spoken",sum("jingle" in x or "spoken" in x for x in w["notes"])==2,w["notes"]); check("the energy of the day",len(w["energy"])==7 and w["energy"][1][3]<w["energy"][1][8],w["energy"][1])
w2=plan(skip=["Dance","Jazz"]); check("genres left out play nowhere",w2["lists"][0]["tracks"]==660 and not any({"Dance","Jazz"}&{r["value"] for r in x["smart"]["rules"] if r["op"]=="is"} for x in w2["lists"]),w2["lists"][0]); w3=plan(kind="past"); check("the songs of the past, by decades",{"The 60s","The 70s","The 80s","The 90s"}<={x["name"] for x in w3["lists"]},[x["name"] for x in w3["lists"]])
plan(400,skip=["Dance","Jazz","Pop","Rock"]); check("leaving everything out is refused",c.status==400); r=c.post("/api/stations/demo/week/plan",{"kind":"company","for":"all","talk":"some","new":"few"}); check("with little music it says how little","hours of music" in r["notes"][0],r["notes"])

print("== tried while it is nowhere"); count=lambda: db("SELECT (SELECT count(*) FROM playlists),(SELECT count(*) FROM playlist_media),(SELECT count(*) FROM clocks)")[0]; n=count(); w["turns"]=[{"dj":dj["id"],"days":[1,2,3,4,5,6,7],"from":1800,"to":1900}]
rome=datetime.timezone(datetime.timedelta(hours=1)); day=datetime.datetime.now(rome)+datetime.timedelta(days=1)
while day.weekday()!=1: day+=datetime.timedelta(days=1)
when=lambda h: day.replace(hour=h,minute=0,second=0,microsecond=0).isoformat(); t0=time.time(); r=c.post(W+"/rehearsal",{"week":w,"from":when(2)},want=200); took=time.time()-t0
on=[x for x in r["items"] if x["kind"]=="track"]; night=at(w,1,3)["name"]; check("three hours of Tuesday night, track by track",len(on)>40 and sum(x["playlist"]==night for x in on)>len(on)/2 and all("Jazz" in x["title"] for x in on if x["playlist"]==night),[(x["title"],x["playlist"]) for x in on[:6]]); gaps=[i for i,x in enumerate(on) if x["playlist"]==ours["name"]]; check("   with our songs every three",len(gaps)>10 and set(b-a for a,b in zip(gaps,gaps[1:]))=={3},gaps); check("   without holes",not any(x["kind"]=="silence" for x in r["items"]))
r=c.post(W+"/rehearsal",{"week":w,"from":when(17)},want=200); check("whoever goes live is there",any(x["kind"]=="live" and x["title"]=="Ada" for x in r["items"]),[x["kind"] for x in r["items"]]); check("nothing was written",count()==n,(n,count())); check("   and it is quick",took<5,took)
h=w["hours"][24+3]; w["hours"][24+3]=0; r=c.post(W+"/rehearsal",{"week":w,"from":when(3)}); check("an hour painted again plays something else",any(x["playlist"]==names[0] for x in r["items"]),{x["playlist"] for x in r["items"]}); w["hours"][24+3]=h

print("== drafts that mean nothing, and who may not")
def bad(o,n=400): c.post(W+"/air",{**w,**o}); return c.status==n
check("they are refused",bad({"hours":[0]*10}) and bad({"hours":[99]*168}) and bad({"lists":[]}) and bad({"energy":[[1]]}) and bad({"turns":[{"dj":999999,"days":[1],"from":900,"to":1000}]}) and bad({"lists":[{**w["lists"][0],"smart":{"rules":[{"field":"x; DROP","op":"is","value":"1"}]}}]+w["lists"][1:]}),c.status); check("   and leave nothing behind",count()==n,count())
def user(name,acts):
    r=c.post("/api/roles",{"name":"T203 "+name,"stations":[{"station_id":sid,"actions":acts}]}); c.post("/api/users",{"email":f"t203{name}@example.test","name":name,"password":"sample-T203-2026","role_ids":[r["id"]]}); u=C(); u.post("/api/auth/login",{"email":f"t203{name}@example.test","password":"sample-T203-2026"}); return u
e=user("eve",["view"]); e.post(W+"/air",w); a=e.status; e.get(W); check("who only looks cannot",(a,e.status)==(403,403),(a,e.status)); e=user("max",["view","playlists"]); e.post(W+"/air",w); check("who cannot touch the DJs cannot give them hours",e.status==403 and count()==n,e.status)

print("== on air, in one change"); snap=lambda: {"playlists":[(x["id"],x["is_enabled"],len(x["schedule"]),x["num_songs"]) for x in c.get(S+"/playlists")],"clocks":[(x["id"],x["is_enabled"],len(x["hours"])) for x in c.get(S+"/clocks")],"energy":c.get(S+"/energy")["enabled"],"rotation":c.get(S+"/rotation")["enabled"],"dj":[x["schedule"] for x in c.get(S+"/streamers") if x["id"]==dj["id"]]}
wait_=lambda f: [time.sleep(.3) for _ in range(30) if not f()]; wait_(lambda: all(x["num_songs"] for x in c.get(S+"/playlists"))); before=snap(); r=c.post(W+"/air",w,want=200); made=r["playlists"]; l={x["id"]:x for x in c.get(S+"/playlists")}
check("the playlists are there, full",len(made)==len(w["lists"]) and all(l[i]["is_enabled"] and l[i]["num_songs"]==x["tracks"] for i,x in zip(made,w["lists"])),[(l[i]["name"],l[i]["num_songs"]) for i in made]); check("the old one is off, and still there",not l[old["id"]]["is_enabled"] and l[old["id"]]["num_songs"]==300); check("the one of the show stays",l[mine["id"]]["is_enabled"])
mon=[s for i in made for s in l[i]["schedule"] if 1 in s["days"]]; check("   and nobody takes its minutes",any(s["end_time"]==830 for s in mon) and any(s["start_time"]==930 for s in mon) and not any(s["start_time"]<=840<s["end_time"] for s in mon),mon); check("the old clock is off",not next(x for x in c.get(S+"/clocks") if x["id"]==ck["id"])["is_enabled"]); check("Ada has her hour",[x["schedule"] for x in c.get(S+"/streamers") if x["id"]==dj["id"]][0][0]["start_time"]==1800); check("energy and rotation follow",c.get(S+"/energy")["enabled"] and c.get(S+"/rotation")["style"]=="calm")
r=c.get(S+"/rehearsal?hours=3&from="+urllib.parse.quote(when(2))); check("now the real rehearsal plays it",sum(x["playlist"]==night for x in r["items"])>20,{x["playlist"] for x in r["items"]})
a=next(x for x in c.get(S+"/activity?limit=5")["rows"] if "week" in x["class"]); c.post(f"/api/changes/{a['change']}/undo",{},want=200); now=snap(); check("Undo takes all of it back",now==before,(before,now))

print("== with jingles and words"); tracks("Podcast",5,secs=300); db(f"INSERT INTO media (storage_id,unique_id,song_id,path,title,artist,genre,year,length,uploaded_at,analyzed,custom) SELECT {store},md5('j'||i||random()),md5('j'||i),'Jingles/'||i||'.mp3','Jingle '||i,'','','',6,now()-interval '1 year',true,'{{}}'::jsonb FROM generate_series(1,4) i")
j=c.post(S+"/playlists",{"name":"T203 jingles","is_jingle":True,"type":"per_songs","per_songs":4}); ids=[int(x[0]) for x in db(f"SELECT id FROM media WHERE storage_id={store} AND path LIKE 'Jingles/%'")]; c.post(f"{S}/playlists/{j['id']}/songs",{"ids":ids}); w=plan(talk="lot"); roles=[x["role"] for x in w["lists"]]; check("jingles and the spoken part have their minutes","jingles" in roles and "spoken" in roles and len(w["clocks"])==2 and len(w["clocks"][0]["moments"])==6,(roles,w["clocks"]))
r=c.post(W+"/rehearsal",{"week":w,"from":when(9)},want=200); ks=[x for x in r["items"] if x["kind"]=="jingle"]; check("   and they play there",len(ks)>=10 and sum("Podcast" in x["title"] for x in r["items"])>=4,(len(ks),[x["title"] for x in r["items"] if "Podcast" in x["title"]])); c.post(W+"/air",w,want=200); l=c.get(S+"/playlists"); check("the old jingles do not double the new ones",not next(x for x in l if x["id"]==j["id"])["is_enabled"] and next(x for x in l if x["name"]==w["lists"][roles.index("jingles")]["name"])["num_songs"]==4)
clean(); done()
