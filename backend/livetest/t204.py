"""Plan B: when the host of a show is not there, or is cut off and does not come back, what was chosen goes on air by itself, and gives way to whoever goes live."""
from lib import *
import datetime, http.server, threading
c=admin(); S="/api/stations/demo"; B=S+"/plan-b"; db=Pg()
def wait(f,t=30,every=.4):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
said=[]
class Bot(http.server.BaseHTTPRequestHandler):
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers.get("Content-Length") or 0)) or b"{}"); m=s.path.split("/")[-1]; r=True
        if m=="getMe": r={"id":1,"username":"radio_test_bot"}
        elif m=="getUpdates": time.sleep(1); r=[]
        elif m=="sendMessage": said.append((b["chat_id"],b["text"])); r={"message_id":len(said)}
        b=json.dumps({"ok":True,"result":r}).encode(); s.send_response(200); s.send_header("Content-Type","application/json"); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    do_GET=do_POST
    def log_message(s,*a): pass
http.server.ThreadingHTTPServer.allow_reuse_address=True; threading.Thread(target=http.server.ThreadingHTTPServer(("",9103),Bot).serve_forever,daemon=True).start()
def clean():
    for k,names in (("shows",("T204 show",)),("playlists",("T204 instead",))):
        for x in c.get(f"{S}/{k}"):
            if x["name"] in names: c.delete(f"{S}/{k}/{x['id']}")
    for x in c.get(S+"/streamers"):
        if x["username"] in ("t204ada","t204bob"): c.delete(f"{S}/streamers/{x['id']}")
    db("DELETE FROM live_sessions WHERE started_at>now()-interval '2 hours' AND ended_at IS NOT NULL OR ended_at>now()")
    db("DELETE FROM plan_runs"); c.put(B,{"show":0,"plan":None})
clean(); old=c.get(S); tele=c.get("/api/system/telegram")
c.put(S,{"enable_streamers":True,"broadcast":{**old["broadcast"],"record_streams":True}},want=200)
o=lambda: c.get(S+"/overview"); now=lambda: o()["plan_b"]
if not o()["status"]["running"]: c.post(S+"/start"); wait(lambda: o()["status"]["running"])
ms=[m["id"] for m in c.get(S+"/media?flat=1&limit=6")["files"]]
pl=c.post(S+"/playlists",{"name":"T204 instead","type":"default","order":"shuffle","is_enabled":False}); c.post(f"{S}/playlists/{pl['id']}/songs",{"ids":ms},want=200)
dj=lambda u,n: c.post(S+"/streamers",{"username":u,"password":"secret999","display_name":n,"is_active":True},want=201)
ada,bob=dj("t204ada","Ada"),dj("t204bob","Bob"); sh=c.post(S+"/shows",{"name":"T204 show","streamers":[ada["id"]]}); sid=db("SELECT id FROM stations WHERE short_name='demo'")[0][0]
tz=old["timezone"]; import zoneinfo; Z=zoneinfo.ZoneInfo(tz)
hm=lambda m: (lambda d: d.hour*100+d.minute)(datetime.datetime.now(Z)+datetime.timedelta(minutes=m))
def times(d,a=-10,b=60): c.put(f"{S}/streamers/{d['id']}",{"enforce_schedule":False,"schedule":[{"start_time":hm(a),"end_time":hm(b),"days":[]}] if b else []},want=200)
base={"is_enabled":True,"minutes":1,"drops":True,"what":"playlist","playlist_id":pl["id"]}
def plan(show=0,**k): return c.put(B,{"show":show,"plan":{**base,**k}})
def since(): # as if it had been chosen an hour ago, and the station had been on air for a while
    db("""UPDATE stations SET plan_b=jsonb_set(plan_b,'{since}','"2026-01-01T00:00:00Z"') WHERE plan_b->>'is_enabled'='true'"""); db("""UPDATE shows SET plan_b=jsonb_set(plan_b,'{since}','"2026-01-01T00:00:00Z"') WHERE plan_b->>'is_enabled'='true'"""); c.put(B,{"show":sh["id"],"plan":next(x for x in c.get(B)["shows"] if x["id"]==sh["id"])["plan"]},want=200)

print("== off until somebody chooses"); d=c.get(B); check("nothing is on",not d["plan"]["is_enabled"] and d["now"] is None and now() is None and [x["plan"] for x in d["shows"] if x["id"]==sh["id"]]==[None],d)
check("the playlists to choose from",any(x["id"]==pl["id"] for x in d["playlists"]))
print("== what cannot be")
for what,k in (("no playlist",{"playlist_id":0}),("the playlist of nobody",{"playlist_id":999999}),("nothing at all",{"what":""}),("a rerun without saying that it may be",{"what":"rerun"}),("a recording that is not there",{"what":"rerun","again":True,"session_id":999999}),("a show in pieces that is not there",{"what":"prepared","prepared_id":999999}),("words without a voice",{"before":"words","words":"Hello"}),("a track that is not there",{"before":"track","media_id":999999})):
    r=plan(**k); check("   "+what,c.status==400 and r.get("error"),(c.status,r))
plan(show=999999); check("   the show of somebody else",c.status in (400,404),c.status)
c.post(B+"/stop"); check("there is nothing to stop",c.status==400,c.status)

print("== nobody comes")
c.put("/api/system/telegram",{"token":"12345:"+"a"*35}); db(f"INSERT INTO dj_chats (station_id,streamer_id,chat_id,locale,created_at) VALUES ({sid},{ada['id']},71,'it',now())")
up=datetime.datetime.fromisoformat(o()["status"]["started_at"]); wait(lambda: (datetime.datetime.now(datetime.timezone.utc)-up).total_seconds()>61,65,1)
r=plan(before="track",media_id=ms[0]); check("chosen",c.status==200,r); times(ada); time.sleep(5); time.sleep(3); check("who was late before it was chosen is not late",now() is None,now())
since(); r=wait(now,15); check("after the minutes it goes on air",r and (r["host"],r["show"],r["what"],r["title"],r["session_id"])==("Ada","T204 show","playlist","T204 instead",0),r)
q=wait(lambda: [x for x in c.get(S+"/queue") if x["playlist_id"]==pl["id"]],15); check("the queue is made of that playlist, even if it is off the rest of the time",q,c.get(S+"/queue")); check("   and says why",q and "host" in " ".join(q[0]["log"] or []),q and q[0]["log"])
check("with the message before",any(x["media_id"]==ms[0] and x["is_jingle"] for x in c.get(S+"/queue")) or o()["on_air"]["is_jingle"],c.get(S+"/queue"))
t=wait(lambda: [x for i,x in said if i==71],15); check("Ada is told on Telegram, in their language",t and "non sei in onda" in t[0] and "T204 instead" in t[0],said)
def live(d,sec=600):
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=440:d={sec}","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://{d['username']}:secret999@{HOST}:8000/demo"]); wait(lambda: o()["live"],15); return p
p=live(ada); check("Ada arrives and is on air",o()["live"] and o()["live"]["name"]=="Ada",o()["live"]); check("   and what was there is gone",wait(lambda: now() is None,12),now()); r=c.get(B)["last"][0]; check("   it is written down",r["how"]=="host" and r["ended_at"],r)
check("   the queue is the usual one",wait(lambda: not [x for x in c.get(S+"/queue") if x["playlist_id"]==pl["id"]],10),c.get(S+"/queue"))

print("== cut off"); ago=lambda: db(f"UPDATE live_sessions SET ended_at=ended_at-interval '61 seconds' WHERE id=(SELECT max(id) FROM live_sessions WHERE station_id={sid})")
p.kill(); wait(lambda: not o()["live"],20); time.sleep(3); check("they have time to come back",now() is None,now()); how=db(f"SELECT ending FROM live_sessions WHERE station_id={sid} ORDER BY id DESC LIMIT 1")[0][0]; check("how it ended is known",how=="closed",how)
db(f"UPDATE live_sessions SET started_at=started_at-interval '9 minutes', ended_at=ended_at+interval '3 minutes' WHERE id=(SELECT max(id) FROM live_sessions WHERE station_id={sid})"); rec=wait(lambda: [x for x in c.get(B)["recordings"] if x["who"]=="Ada"],15); check("its recording can be chosen",rec,c.get(B)["recordings"])
r=plan(show=sh["id"],what="rerun",again=True,session_id=rec[0]["id"]); check("the show has a plan of its own",c.status==200 and next(x for x in c.get(B)["shows"] if x["id"]==sh["id"])["plan"]["what"]=="rerun",r)
db(f"UPDATE live_sessions SET started_at=started_at+interval '9 minutes', ended_at=ended_at-interval '3 minutes' WHERE id={rec[0]['id']}"); ago(); since(); r=wait(now,15); check("after the minutes, the rerun",r and r["what"]=="rerun" and r["session_id"]==rec[0]["id"] and r["of"] and r["title"]=="T204 show",r)
check("for real, on air, and it says that it is one",wait(lambda: (o()["on_air"] or {}).get("title")=="T204 show (rerun)" or any(x["title"]=="T204 show (rerun)" for x in c.get(S+"/queue")),20),(o()["on_air"],c.get(S+"/queue")))
check("when it ends the usual music goes on, and nothing starts again",wait(lambda: now() is None,60) and c.get(B)["last"][0]["how"]=="over",(now(),c.get(B)["last"][:1])); time.sleep(5); time.sleep(1); check("   not even later",now() is None,now())
print("== a person says no"); db("DELETE FROM plan_runs"); c.put(B,{"show":sh["id"],"plan":None},want=200); since(); r=wait(now,15); check("as every other show",r and r["what"]=="playlist",r); wait(lambda: [x for x in c.get(S+"/queue") if x["playlist_id"]==pl["id"]],10)
c.post(B+"/stop",want=200); check("it stops",now() is None and c.get(B)["last"][0]["how"]=="stopped",now()); check("   and it is not in the queue",wait(lambda: not [x for x in c.get(S+"/queue") if x["playlist_id"]==pl["id"]],5)); time.sleep(5); time.sleep(2); check("   and it does not start again",now() is None,now()); times(ada,b=0)
print("== what was chosen is gone"); c.post(B+"/stop"); db("DELETE FROM plan_runs"); c.delete(f"{S}/playlists/{pl['id']}"); said.clear(); times(bob); r=wait(lambda: c.get(B)["last"],15); check("it is written down, and the usual music goes on",r and r[0]["what"]=="" and r[0]["how"]=="failed" and "isn't there" in r[0]["title"] and now() is None,r)
print("== goodbye from the Studio")
def studio(sec=4):
    import asyncio, websockets
    async def go():
        async with websockets.connect(f"ws://{HOST}:8080{S}/studio/live",additional_headers={"Cookie":c.ck},max_size=None) as ws:
            await ws.send(json.dumps({"type":"hello"})); m=json.loads(await ws.recv()); assert m["type"]=="ready",m
            p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=300:d={sec}","-c:a","libopus","-f","webm","-cluster_time_limit","250","-flush_packets","1","-",stdout=-1)
            while b:=await p.stdout.read(65536): await ws.send(b)
            await ws.send(json.dumps({"type":"stop"})); await asyncio.sleep(.5)
    asyncio.run(go())
studio(); how=wait(lambda: db(f"SELECT ending FROM live_sessions WHERE station_id={sid} AND ended_at IS NOT NULL ORDER BY id DESC LIMIT 1")[0][0],10); check("who ends the show with the button was not cut off",how=="asked",how)
print("== off again"); c.put(B,{"show":0,"plan":None},want=200); db("DELETE FROM plan_runs"); time.sleep(5); time.sleep(1); check("nothing starts",now() is None and not c.get(B)["last"])
a=[x for x in c.get(S+"/activity?limit=20")["rows"] if "without the host" in x["class"] and x.get("change")]; c.post(f"/api/changes/{a[0]['change']}/undo",{}); check("and Undo brings the choice back",c.status==200 and c.get(B)["plan"]["is_enabled"],(c.status,a[:2]))
clean(); db(f"DELETE FROM dj_chats WHERE chat_id=71"); c.put("/api/system/telegram",{"token":""}); c.put(S,{"enable_streamers":old["enable_streamers"],"broadcast":old["broadcast"]}); done()
