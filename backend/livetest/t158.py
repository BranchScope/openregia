"""Experiments: two clocks, playlists or jingles on alternate days. What is set up never changes, the rehearsal and the queue follow the day, and the answer is honest.
With `long` it also waits for the program to end one by itself: up to eleven minutes."""
from lib import *
import datetime as D, uuid, zoneinfo
c=admin(); T="/tmp/t158"; os.makedirs(T,exist_ok=True); now=lambda: D.datetime.now(D.timezone.utc); db=Pg()
def wait(f,t=40):
    e=time.time()+t
    while time.time()<e:
        if r:=f(): return r
        time.sleep(1)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t158"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
clean(); st=c.post("/api/stations",{"name":"T158 trials"}); S="/api/stations/"+st["short_name"]; sid=st["id"]; E=S+"/reports/experiments"; tz=zoneinfo.ZoneInfo(c.get(S)["timezone"])
def up(i,title,sec=40):
    f=f"{T}/{i}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine={200+i*23}:d={sec}","-ar","22050","-b:a","32k","-metadata",f"title={title}","-metadata",f"artist=Artist {i}",f],check=True)
    b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"{i}.mp3","dir":"T158"}),raw=b); return (r.get("media") or r)["id"]
def playlist(name,ids,**x):
    p=c.post(S+"/playlists",{"name":name,"type":"default","source":"songs","is_enabled":True,**x})["id"]; c.post(f"{S}/playlists/{p}/songs",{"ids":ids},want=200); return p
one=[up(i,f"One {i}") for i in range(4)]; two=[up(i,f"Two {i}") for i in range(4,8)]; jing=[up(8,"Jingle old",5),up(9,"Jingle new",6)]
[c.put(f"{S}/playlists/{p['id']}",{"is_enabled":False}) for p in c.get(S+"/playlists")]; A=playlist("First",one); B=playlist("Second",two,is_enabled=False,weight=1); J=playlist("Jingles",jing[:1],type="per_songs",per_songs=1,is_jingle=True); playlist("Jingles to try",jing[1:],is_enabled=False,is_jingle=True)
setup=lambda: json.dumps([[{k:v for k,v in x.items() if k not in ("num_songs","total_length")} for x in c.get(S+p)] for p in ("/playlists","/clocks")],sort_keys=True)
before=setup(); today=D.datetime.now(tz).date(); noon=lambda n: D.datetime.combine(today+D.timedelta(days=n),D.time(12),tz).astimezone(D.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
plays=lambda n: [x for x in c.get(f"{S}/rehearsal?from={noon(n)}&hours=1")["items"]]
titles=lambda n: {x["title"].split()[0 if x["kind"]!="jingle" else 1] for x in plays(n)}
def start(kind,a,b,weeks=2,want=True):
    r=c.post(E,{"name":f"Trial {kind}","kind":kind,"a":a,"b":b,"weeks":weeks}); return r["rows"][0] if want else c.status
def move(x,first,bfirst): # as if it had begun that many days ago
    w={**x["swap"],"start":(today-D.timedelta(days=first)).isoformat(),"b_first":bfirst}; j=json.dumps(w); db(f"UPDATE stations SET swap='{j}' WHERE id={sid}"); db(f"UPDATE experiments SET swap='{j}' WHERE id={x['id']}"); c.put(S,{"description":str(time.time())})
print("== what can't be compared")
check("the first must be on",start("playlist",B,A,want=False)==400); check("the second must be off",start("playlist",A,J,want=False)==400); check("not with itself",start("playlist",A,A,want=False)==400); check("not with what does not exist",start("playlist",A,999999,want=False)==400); check("a jingle must be in a playlist of jingles",start("jingle",jing[0],one[0],want=False)==400); check("not for three weeks",start("playlist",A,B,3,want=False)==400); check("nothing else",start("weather",A,B,want=False)==400)
k=C(); k.get(E); a=k.status; k.post(E,{}); check("only who may",(a,k.status)==(401,401),(a,k.status)); l=c.get(E); check("nothing yet",l["rows"]==[])
print("== two playlists")
x=start("playlist",A,B); check("it starts tomorrow",x["state"]=="running" and x["swap"]["start"]==(today+D.timedelta(days=1)).isoformat() and x["answer"]["says"]=="wait",x); check("one at a time",start("jingle",*jing,want=False)==400); check("today nothing changes",titles(0)>={"One"} and "Two" not in titles(0),titles(0)) if D.datetime.now(tz).hour<12 else None
d=[titles(n) for n in range(1,8)]; b=[("Two" in t) for t in d]; check("tomorrow on, a day each",b in ([True,False]*4)[:7:1] or b==([True,False]*4)[:7] or b==([False,True]*4)[:7],d); check("never both on the same day",all(("Two" in t)!=("One" in t) for t in d),d)
check("what is set up did not change",setup()==before); move(x,3,False); check("a day of the second: the queue has its tracks",wait(lambda: [q for q in c.get(S+"/queue") if not q.get("is_jingle")] and all(q["title"].startswith("Two") for q in c.get(S+"/queue") if not q.get("is_jingle") and not q.get("sent"))),[(q["title"],q.get("sent")) for q in c.get(S+"/queue")])
move(x,2,False); check("a day of the first: its own",wait(lambda: all(q["title"].startswith("One") for q in c.get(S+"/queue") if not q.get("is_jingle") and not q.get("sent"))),[(q["title"],q.get("sent")) for q in c.get(S+"/queue")])
r=c.post(f"{E}/{x['id']}/stop"); check("stopped",r["rows"][0]["state"]=="stopped" and r["rows"][0]["answer"]["says"]=="few",r["rows"][0]); check("and everything is as before",setup()==before and "Two" not in titles(2)|titles(3),titles(2)|titles(3))
print("== two jingles")
x=start("jingle",*jing); move(x,2,False); heard=lambda n: {i["title"] for i in plays(n) if i["kind"]=="jingle"}; check("a jingle each",heard(1)=={"Jingle new"} and heard(2)=={"Jingle old"},(heard(1),heard(2))); move(x,3,False); check("the queue too",wait(lambda: {q["title"] for q in c.get(S+"/queue") if q.get("is_jingle") and not q.get("sent")} in ({"Jingle new"},set())),c.get(S+"/queue")); c.post(f"{E}/{x['id']}/stop"); check("back to the old one",heard(1)=={"Jingle old"},heard(1))
print("== two clocks")
all_=list(range(168)); K=c.post(S+"/clocks",{"name":"Old clock","hours":all_,"slots":[{"at":0,"do":"playlist","playlist_id":A,"count":0}]})["id"]; N=c.post(S+"/clocks",{"name":"New clock","hours":[],"slots":[{"at":0,"do":"playlist","playlist_id":A,"count":0},{"at":30,"do":"playlist","playlist_id":J,"count":2}],"is_enabled":False})["id"]; before=setup()
g=c.get(E+"/things"); check("what there is to compare",len(g["clock"])==2 and {x["name"] for x in g["playlist"]}>={"First","Second"} and {x["name"] for x in g["jingle"]}=={"Jingle old","Jingle new"},g)
x=start("clock",K,N); move(x,2,False); jj=lambda n: [i for i in plays(n) if i["kind"]=="jingle" and any("minute 30" in y or "30" in y for y in i["log"])]; check("the new clock has its moment at half past, on its days only",len(jj(1))>=1 and not jj(2),(jj(1)[:1],jj(2)[:1])); c.delete(f"{S}/clocks/{N}"); check("without the new one the old one goes on",len(plays(1))>5); c.delete(f"{E}/{x['id']}"); check("deleted while it runs: it ends",db(f"SELECT swap FROM stations WHERE id={sid}")[0][0] in (None,"null") and len(c.get(E)["rows"])==2)
c.post(S+"/clocks",{"name":"Later","hours":[],"slots":[]})
print("== undo")
swap=lambda: db(f"SELECT swap FROM stations WHERE id={sid}")[0][0] not in (None,"null")
def undo(op): a=next(x for x in c.get(S+"/activity?limit=20")["rows"] if x["operation"]==op and x["target"]=="Trial playlist" and not x["undone_at"]); c.post(f"/api/changes/{a['change']}/undo",{}); return c.status
n=len(c.get(E)["rows"]); x=start("playlist",A,B); check("the beginning can be undone",undo("create")==200 and not swap() and len(c.get(E)["rows"])==n)
x=start("playlist",A,B); c.post(f"{E}/{x['id']}/stop"); off=swap(); check("the end too: it goes on",not off and undo("update")==200 and swap() and c.get(E)["rows"][0]["state"]=="running"); c.delete(f"{E}/{x['id']}"); off=swap(); check("and the deletion",not off and undo("delete")==200 and swap() and c.get(E)["rows"][0]["state"]=="running"); c.delete(f"{E}/{x['id']}"); check("deleted for good",not swap())
print("== the answer")
def people(first,stay): # from ten to midday: who leaves, day after day
    db(f"DELETE FROM listeners WHERE station_id={sid}"); v=[]
    for n in range(14):
        d=D.datetime.combine(today-D.timedelta(days=first-n),D.time(10),tz); away=stay(n)
        for i in range(60): a=d-D.timedelta(minutes=5); e=d+D.timedelta(minutes=5+i*100/max(away,1)) if i<away else d+D.timedelta(hours=14-.01); v.append(f"({sid},'/a','','','t158-{n}-{i}','','','','desktop','','','','{a.isoformat()}','{e.isoformat()}',0)")
    db("INSERT INTO listeners (station_id,mount,kind,ip,hash,user_agent,client,os,device,country,region,city,started_at,ended_at,bytes) VALUES "+",".join(v))
def trial(stay):
    x=start("playlist",A,B); people(15,stay); move(x,15,False); r=c.post(f"{E}/{x['id']}/stop")["rows"][0]; return r["answer"],r
wob=[3,-2,1,0,-3,2,-1,1,-1,2,-2,0,3,-3]
v,r=trial(lambda n: (30 if n%2==0 else 15)+wob[n]); print("    ",{k:v[k] for k in ("says","p","sees","pairs","done")},[(round(z["leave"],1),z["left"],round(z["people"])) for z in v["each"]]); check("fewer leave with the second: it kept more people",v["says"]=="b" and v["p"]<.05 and v["pairs"]==7 and v["done"]==14 and v["each"][0]["left"]>1.7*v["each"][1]["left"],v)
v,r=trial(lambda n: (15 if n%2==0 else 30)+wob[n]); check("the other way round: the first",v["says"]=="a",v["says"]); v,r=trial(lambda n: 20+2*wob[n]); check("no difference: it says that it can be chance",v["says"]=="chance" and v["p"]>.05 and v["sees"]>0,v); v,r=trial(lambda n: 2); check("two people who leave say nothing",v["says"]=="few",v["says"])
check("and the programme is the one of before",json.loads(setup())[0]==json.loads(before)[0])
t=time.time(); c.get(E); print(f"     the list in {time.time()-t:.2f} s"); u=c.post("/api/stations/"+st["short_name"]+"/clone",{"name":"T158 copy","parts":{"playlists":True}}); cl=[y for y in c.get("/api/stations") if y["short_name"].startswith("t158") and y["id"]!=sid]
if cl: check("a copy of the station has no experiments",c.get(f"/api/stations/{cl[0]['short_name']}/reports/experiments")["rows"]==[])
if "long" in sys.argv:
    x=start("playlist",A,B); people(15,lambda n: 30 if n%2==0 else 15); move(x,15,False); check("not a word before the end",c.get(E)["rows"][0]["answer"]["says"]=="wait"); r=wait(lambda: (y:=c.get(E)["rows"][0])["state"]!="running" and y,11*60); check("it ends by itself",r and r["state"]=="done" and r["answer"]["says"]=="b" and db(f"SELECT swap FROM stations WHERE id={sid}")[0][0] in (None,"null"),r)
if "keep" not in sys.argv: clean()
done()
