"""Special periods: programming that begins on a date and goes away by itself. What is set up never changes, the rehearsal and the calendar see the future, the queue follows, and when it is over everything is as before."""
from lib import *
import datetime as D, uuid, zoneinfo
c=admin(); T="/tmp/t185"; os.makedirs(T,exist_ok=True); db=Pg()
def wait(f,t=90):
    e=time.time()+t
    while time.time()<e:
        if r:=f(): return r
        time.sleep(1)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t185"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
clean(); st=c.post("/api/stations",{"name":"T185 periods"}); S="/api/stations/"+st["short_name"]; sid=st["id"]; P=S+"/seasons"; tz=zoneinfo.ZoneInfo(c.get(S)["timezone"]); now=lambda: D.datetime.now(tz)
def up(i,title,sec=40):
    f=f"{T}/{i}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine={200+i*23}:d={sec}","-ar","22050","-b:a","32k","-metadata",f"title={title}","-metadata",f"artist=Artist {i}",f],check=True)
    b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"{i}.mp3","dir":"T185"}),raw=b); return (r.get("media") or r)["id"]
def playlist(name,ids,**x):
    p=c.post(S+"/playlists",{"name":name,"type":"default","source":"songs","is_enabled":True,**x})["id"]; c.post(f"{S}/playlists/{p}/songs",{"ids":ids},want=200); return p
[c.put(f"{S}/playlists/{p['id']}",{"is_enabled":False}) for p in c.get(S+"/playlists")]
usual=[up(i,f"Usual {i}") for i in range(4)]; xmas=[up(i,f"Xmas {i}") for i in range(4,8)]; jing=up(8,"Jingle",5)
A=playlist("Usual",usual); E=playlist("Evening",usual[:2],schedule=[{"start_time":2000,"end_time":2200,"days":[]}]); X=playlist("Christmas songs",xmas,is_enabled=False); J=playlist("Jingles",[jing],type="per_songs",per_songs=1,is_jingle=True)
K=c.post(S+"/clocks",{"name":"Christmas hour","is_enabled":False,"hours":list(range(168)),"slots":[{"at":0,"do":"playlist","playlist_id":X,"count":0},{"at":30,"do":"playlist","playlist_id":J,"count":2}]},want=201)["id"]
dj=c.post(S+"/streamers",{"username":"ada","password":"correct horse battery","display_name":"Ada","is_active":True,"schedule":[{"start_time":1500,"end_time":1600,"days":[]}]},want=201)["id"]
setup=lambda: json.dumps([[{k:v for k,v in x.items() if k not in ("num_songs","total_length")} for x in c.get(S+p)] for p in ("/playlists","/clocks","/streamers")],sort_keys=True)
before=setup(); today=now().date(); day=lambda n: (today+D.timedelta(days=n)).isoformat()
at=lambda n,h: D.datetime.combine(today+D.timedelta(days=n),D.time(h),tz).astimezone(D.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
def plays(n,h=12,season=None): r=c.get(f"{S}/rehearsal?from={at(n,h)}&hours=1"+(f"&season={season}" if season else "")); return r["items"] if c.status==200 else r
music=lambda n,h=12,season=None: {x["title"].split()[0] for x in plays(n,h,season) if x["kind"]=="track"}
cal=lambda a,b: c.get(f"{S}/calendar?from={day(a)}&to={day(b)}")
def titles(): return {q["title"].split()[0] for q in c.get(S+"/queue") if not q.get("is_jingle") and not q.get("sent")}
base=lambda **k: {"name":"Christmas","start_date":day(3),"end_date":day(5),"playlists":[{"playlist_id":X,"on":True}],"quiet":True,**k}
print("== what can't be")
def no(**k): c.post(P,base(**k)); return c.status==400
check("no name",no(name=" ")); check("no dates",no(start_date="")); check("it ends before it begins",no(end_date=day(1))); check("more than a year",no(end_date=day(400))); check("silence: no music turned on",no(playlists=[]) and no(playlists=[{"playlist_id":J,"on":True}])); check("a time that does not exist",no(start_time=2560)); check("a turn on the eighth day",no(djs=[{"streamer_id":dj,"on":True,"times":[{"start_time":900,"end_time":1000,"days":[8]}]}]))
k=C(); k.get(P); a=k.status; k.post(P,base()); check("only who may",(a,k.status)==(401,401),(a,k.status))
print("== in some days")
s=c.post(P,base(is_enabled=False,clocks=[{"clock_id":K,"on":True},{"clock_id":999999,"on":True}],djs=[{"streamer_id":dj,"on":True,"times":[{"start_time":900,"end_time":1000,"days":[]}]}]),want=201); I=s["id"]
check("being prepared, with what does not exist left out",s["state"]=="draft" and len(s["clocks"])==1,s); check("a draft does nothing",music(4)=={"Usual"},music(4)); check("but it can be tried",music(4,season=I)=={"Xmas"},music(4,season=I)); check("with its clock: two jingles at half past",len([x for x in plays(4,season=I) if x["kind"]=="jingle"])>=2)
s=c.put(f"{P}/{I}",{"is_enabled":True}); check("ready",s["state"]=="coming",s); check("before, during and after",(music(2),music(3),music(5),music(6))==({"Usual"},{"Xmas"},{"Xmas"},{"Usual"}),(music(2),music(3),music(5),music(6))); check("the usual evening is off too",music(4,20)=={"Xmas"},music(4,20))
l=cal(2,6); ev={x["start"][:10] for x in l if x["id"]==E and x["kind"]=="playlist"}; tu={x["start"][11:13] for x in l if x["kind"]=="streamer" and x["start"][:10]==day(4)}; check("the calendar knows: no evening in those days",ev=={day(2),day(6)},ev); check("and the other turn of the DJ",tu=={"09"},tu)
check("what is set up did not change",setup()==before)
w=c.post(P,base(name="Other times",start_date=day(4),end_date=day(4),quiet=False,playlists=[{"playlist_id":E,"on":True,"own":True,"times":[{"start_time":1000,"end_time":1100,"days":[]}]}]),want=201); l=[x for x in cal(4,4) if x["id"]==E and x["kind"]=="playlist"]; check("one inside the other: the last to begin decides",[x["start"][11:13] for x in l]==["10"] and l[0]["season"]==w["id"],l); c.delete(f"{P}/{w['id']}"); check("without it, the first again",not [x for x in cal(4,4) if x["id"]==E and x["kind"]=="playlist"])
f=c.post(P,base(name="Far away",start_date=day(100),end_date=day(110),is_enabled=False),want=201); check("one of the next months can be tried",music(102,season=f["id"])=={"Xmas"},plays(102,season=f["id"])); plays(102); check("without it, two weeks at most",c.status==400,c.status)
print("== now")
t=now()+D.timedelta(minutes=1); hm=lambda x: x.hour*100+x.minute
check("it is on air with the usual music",wait(lambda: c.get(S+"/overview")["nowplaying"].get("now")) and titles()=={"Usual"},titles())
page=lambda: json.dumps(c.get("/api/public/"+st["short_name"]).get("theme"))
was=page(); n=c.post(P,base(name="Right now",start_date=t.date().isoformat(),start_time=hm(t),end_date=day(2),theme="cassette"),want=201); N=n["id"]; check("it waits for its minute",n["state"]=="coming" and page()==was,(n["state"],page()))
check("then the queue is the one of the period",wait(lambda: titles()=={"Xmas"},100),titles()); check("the panel says it",wait(lambda: [x["name"] for x in c.get(S+"/overview")["seasons"]]==["Right now"]),c.get(S+"/overview")["seasons"]); check("the public page wears its theme",wait(lambda: page()!=was),(was,page()))
c.put(S,{"enable_requests":True}); on=lambda: db(f"SELECT name,season_on FROM playlists WHERE station_id={sid} ORDER BY name"); wait(lambda: dict(on())["Christmas songs"]=="t",70); marks=dict(on()); check("people can ask for its music, and not for the usual one",marks["Christmas songs"]=="t" and marks["Usual"]=="f" and marks["Jingles"] is None,marks)
log=lambda: [x["target"] for x in c.get(S+"/activity?limit=40")["rows"]]; check("it is written that it began",wait(lambda: any("Right now" in str(x) and "began" in str(x) for x in log())),log()[:5]); check("what is set up did not change",setup()==before)
t=now()+D.timedelta(minutes=1); c.put(f"{P}/{N}",{"end_date":t.date().isoformat(),"end_time":hm(t) or 1}); check("its end, in a minute",c.status==200); check("the usual music comes back by itself",wait(lambda: titles()=={"Usual"},110),titles()); check("the page too, and nobody has marks",wait(lambda: page()==was and all(m is None for _,m in on())),(page(),on())); check("over",next(x for x in c.get(P) if x["id"]==N)["state"]=="over"); check("everything is as before",setup()==before)
c.put(f"{P}/{N}",{"end_date":day(2),"end_time":0}); check("with later dates it is on again",wait(lambda: titles()=={"Xmas"}),titles()); c.put(f"{P}/{N}",{"is_enabled":False}); check("stopped: back at once",wait(lambda: titles()=={"Usual"}),titles())
print("== undo, the file, the copy")
def undo(op,name): a=next(x for x in c.get(S+"/activity?limit=30")["rows"] if x["operation"]==op and x["target"]==name and not x["undone_at"]); c.post(f"/api/changes/{a['change']}/undo",{}); return c.status
c.put(f"{P}/{N}",{"is_enabled":True}); wait(lambda: titles()=={"Xmas"}); c.delete(f"{P}/{N}"); check("deleted while it is on: as before",wait(lambda: titles()=={"Usual"}),titles()); check("the deletion can be undone, and it is on again",undo("delete","Right now")==200 and wait(lambda: titles()=={"Xmas"}),titles()); c.delete(f"{P}/{N}")
y=c.get(S+"/file"); y=y if isinstance(y,bytes) else str(y).encode(); check("it is in the file of the station","special_periods:" in y.decode() and "Christmas songs" in y.decode().split("special_periods:")[1]); u=c.post("/api/stations",{"name":"T185 other"}); U="/api/stations/"+u["short_name"]; r=c.req("POST",U+"/file?apply=1",raw=y); o=c.get(U+"/seasons"); pl={p["id"]:p["name"] for p in c.get(U+"/playlists")}; z=next((x for x in o if x["name"]=="Christmas"),None); check("and another station takes it, with its own playlists",z and [pl.get(p["playlist_id"]) for p in z["playlists"]]==["Christmas songs"] and len(z["clocks"])==1 and len(z["djs"])==1,(r.get("notes") if isinstance(r,dict) else r,o))
c.post(S+"/clone",{"name":"T185 copy","parts":{"playlists":True}}); k2=next((x for x in c.get("/api/stations") if x["name"]=="T185 copy"),None); l=c.get(f"/api/stations/{k2['short_name']}/seasons") if k2 else []; pl={p["id"] for p in c.get(f"/api/stations/{k2['short_name']}/playlists")} if k2 else set(); check("a copy of the station has them as drafts",len(l)==2 and all(x["state"]=="draft" and all(p["playlist_id"] in pl for p in x["playlists"]) for x in l),l)
n=len(c.get(P)); c.delete(f"{S}/playlists/{X}"); c.get(f"{S}/rehearsal?from={at(4,12)}&hours=1"); check("without its playlist it does not break",c.status==200 and len(c.get(P))==n,c.status)
if "keep" not in sys.argv: clean()
done()
