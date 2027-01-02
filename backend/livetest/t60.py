"""The clock of the radio, the dress rehearsal and the rundown with its prompter."""
from lib import *
import datetime as D, re, threading
c=admin(); S="/api/stations/demo"; P="/api/public/demo"
now=lambda: D.datetime.now(D.timezone.utc)
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
for x in c.get(S+"/clocks"): c.delete(f"{S}/clocks/{x['id']}")
media=c.get(S+"/media?flat=1&limit=200&sort=title")["files"]; check("there is music to try with",len(media)>5,len(media))
for x in c.get(S+"/playlists"):
    if x["name"].startswith("t60 "): c.delete(f"{S}/playlists/{x['id']}")
def playlist(name,ids,**o):
    r=c.post(S+"/playlists",{"name":"t60 "+name,"type":"advanced","source":"songs","order":"sequential","is_enabled":True,"is_jingle":False,"weight":3,**o})
    if c.status!=201: print("!!",r)
    c.post(f"{S}/playlists/{r['id']}/songs",{"ids":ids}); return r["id"]
hit=playlist("hit",[media[0]["id"]]); idp=playlist("station id",[media[1]["id"]],is_jingle=True)
others=[p for p in c.get(S+"/playlists") if not p["name"].startswith("t60 ")]

print("== a clock")
r=c.post(S+"/clocks",{"name":" ","slots":[]}); check("it wants a name",c.status==400,r)
r=c.post(S+"/clocks",{"name":"Bad","slots":[{"at":75,"do":"rotation"}]}); check("a minute is a minute",c.status==400,r)
r=c.post(S+"/clocks",{"name":"Bad","slots":[{"at":5,"do":"playlist","playlist_id":999999}]}); check("only playlists of this station",c.status==400,r)
week=list(range(168))
k=c.post(S+"/clocks",{"name":"Hour","hours":week+[500,-1,3],"slots":[{"at":30,"do":"playlist","playlist_id":hit,"count":1},{"at":0,"do":"playlist","playlist_id":idp,"count":1},{"at":2,"do":"playlist","playlist_id":hit,"count":1}]})
check("made, in order",c.status==201 and [x["at"] for x in k["slots"]]==[0,2,30] and k["hours"]==week,k)
k2=c.post(S+"/clocks",{"name":"Night","hours":[0,1,2],"slots":[]}); l={x["name"]:x for x in c.get(S+"/clocks")}
check("an hour has one clock",l["Hour"]["hours"]==week[3:] and l["Night"]["hours"]==[0,1,2],[(n,x["hours"][:4]) for n,x in l.items()])
c.delete(f"{S}/clocks/{k2['id']}"); c.put(f"{S}/clocks/{k['id']}",{"hours":week})

print("== the rehearsal")
before={p["id"]:p.get("remaining",p.get("pending")) for p in c.get(S+"/playlists")}; queue=[q["id"] for q in c.get(S+"/queue")]
start=(now()+D.timedelta(hours=2)).replace(minute=0,second=0,microsecond=0); t0=time.time()
r=c.get(f"{S}/rehearsal?from={start.strftime('%Y-%m-%dT%H:%M:%SZ')}&hours=3"); took=time.time()-t0
check("three hours, worked out",c.status==200 and len(r["items"])>10,(c.status,str(r)[:200])); print("     seconds:",round(took,2),"items:",len(r["items"]))
when=lambda x: D.datetime.fromisoformat(x["at"]).astimezone(D.timezone.utc)
gap=max((when(b)-when(a)).total_seconds()-a["seconds"] for a,b in zip(r["items"],r["items"][1:])); check("no holes in the list",gap<2,gap)
zone=D.timedelta(0)
def minutes(name): return sorted({round((when(x)-start).total_seconds()/60)%60 for x in r["items"] if x["playlist"]=="t60 "+name})
check("the station ID near the hour",minutes("station id") and max(minutes("station id"))<=10,minutes("station id"))
check("the hit after it, and at half past",len([x for x in r["items"] if x["playlist"]=="t60 hit"])>=5 and all(m<=15 or 30<=m<=45 for m in minutes("hit")),minutes("hit"))
check("a hit that comes back is noticed",any(x["kind"]=="repeat" and media[0]["title"] in x["text"] for x in r["remarks"]),r["remarks"])
check("nothing was used up",before=={p["id"]:p.get("remaining",p.get("pending")) for p in c.get(S+"/playlists")})
check("and the queue is the same",[q for q in queue if q not in [x["id"] for x in c.get(S+"/queue")]] in ([],queue[:1]))
c.get(f"{S}/rehearsal?from={(now()+D.timedelta(days=40)).strftime('%Y-%m-%dT%H:%M:%SZ')}"); check("not further than two weeks",c.status==400,c.status)
t0=time.time(); r=c.get(f"{S}/rehearsal?from={(now()+D.timedelta(days=6)).strftime('%Y-%m-%dT%H:%M:%SZ')}&hours=6"); print("     six days ahead, seconds:",round(time.time()-t0,1)); check("next week too",c.status==200 and r["items"],str(r)[:200])
e=playlist("empty",[],schedule=[{"start_time":0,"end_time":2359,"days":[]}]); r=c.get(f"{S}/rehearsal?hours=1"); check("an empty playlist in the schedule is told",any(x["kind"]=="empty" for x in r["remarks"]),r["remarks"]); c.delete(f"{S}/playlists/{e}")

print("== the clock on air")
c.delete(S+"/queue"); m=now().minute
c.put(f"{S}/clocks/{k['id']}",{"slots":[{"at":max(0,m-1),"do":"playlist","playlist_id":hit,"count":1}]})
q=wait(lambda: next((x for x in c.get(S+"/queue") if x["playlist_id"]==hit),None),20); check("the due moment is in the queue",q,[(x["title"],x["playlist_id"]) for x in c.get(S+"/queue")])
check("and it says why",q and "minute" in " ".join(q.get("log") or []),q and q.get("log"))
old={k:v for k,v in c.get(S).items() if k in ("enable_requests","request_delay","request_threshold")}; c.put(S,{"enable_requests":True,"request_delay":0,"request_threshold":0})
g=C(); free=[x for x in g.get(P+"/requests?limit=50")["rows"] if x["title"] not in (media[0]["title"],media[1]["title"])]
for ask in free[:8]: # one that is on air or already asked for is refused
    g.post(P+"/requests",{"id":ask["id"],"name":"t60"})
    if g.status==200: break
check("a listener asks for a song",g.status==200,g.status)
w=next(x for x in c.get(S+"/reports/requests") if x["name"]=="t60"); c.post(S+"/skip"); time.sleep(3); m=now().minute
c.put(f"{S}/clocks/{k['id']}",{"slots":[{"at":m,"do":"playlist","playlist_id":hit,"count":2}]}); c.post(f"{S}/reports/requests/{w['id']}/accept",{}); c.delete(S+"/queue")
def lined():
    q=c.get(S+"/queue"); i=next((n for n,x in enumerate(q) if x["request_id"]==w["id"]),None)
    return None if i is None else [x["playlist_id"]==hit for x in q[:i]]
for _ in range(4):
    q=wait(lined,8)
    if q is not None: break
    c.post(S+"/skip") # a queue of one or two shows only what comes first
check("the clock comes first, then the request",q is not None and all(q),(q,[(x["title"],x["playlist_id"],x["request_id"]) for x in c.get(S+"/queue")])); c.put(S,old)
c.post(S+"/skip"); time.sleep(4); c.post(S+"/skip"); soon=now()+D.timedelta(seconds=75); at=soon.minute
if at==0: time.sleep(60); soon+=D.timedelta(minutes=1); at=1
c.put(f"{S}/clocks/{k['id']}",{"slots":[{"at":at,"do":"playlist","playlist_id":hit,"count":1,"sharp":True}]})
due=soon.replace(second=0,microsecond=0)
def struck():
    n=c.get(P+"/nowplaying").get("now") or {}
    t=n.get("started_at") and D.datetime.fromisoformat(re.sub(r"\.\d+","",n["started_at"]))
    return n if n.get("title")==media[0]["title"] and t and -2<=(t-due).total_seconds() else None
np=wait(struck,110); late=np and (D.datetime.fromisoformat(re.sub(r"\.\d+","",np["started_at"]))-due).total_seconds()
check("on the dot it does not wait for the end of the track",np and late<8,(late,np)); print("     seconds after the minute:",late)
for x in c.get(S+"/clocks"): c.delete(f"{S}/clocks/{x['id']}")

print("== the rundown")
for x in c.get(S+"/rundowns"): c.delete(f"{S}/rundowns/{x['id']}")
r=c.post(S+"/rundowns",{"name":"Morning","items":[{"kind":"talk","title":"Hello","text":"Good morning","seconds":60},{"kind":"track","title":"Song","seconds":200,"media_id":media[0]["id"]},{"kind":"nonsense","title":"End","seconds":10}],"key":"mine-mine-mine-mine","index":2})
check("made",c.status==201 and len(r["items"])==3 and r["items"][2]["kind"]=="talk" and r["key"]!="mine-mine-mine-mine",r); I=f"{S}/rundowns/{r['id']}"; key=r["key"]
g=C(); K=f"{P}/prompter/{key}"; x=g.get(K); check("the phone reads it with the link",g.status==200 and x["items"][0]["text"]=="Good morning",x)
g.get(f"{P}/prompter/{'x'*24}"); check("not with another one",g.status==404,g.status)
heard=[]
def ear():
    h=http.client.HTTPConnection(HOST,8080,timeout=30); h.request("GET",K+"/events"); s=h.getresponse(); name=""
    try:
        while True:
            line=s.readline().decode().strip()
            if line.startswith("event:"): name=line[6:].strip()
            if line.startswith("data:"): heard.append((name,json.loads(line[5:])))
    except Exception: pass
threading.Thread(target=ear,daemon=True).start(); wait(lambda: any(n=="rundown" for n,_ in heard),10)
x=c.post(I+"/go",{"index":0}); check("started from the studio",x["started_at"] and x["index"]==0,x); time.sleep(2.2)
x=g.post(K+"/go",{"index":1}); check("moved on from the phone",g.status==200 and x["index"]==1 and 2<=x["items"][0]["took"]<5,x)
check("the phone is told at once",wait(lambda: any(n=="rundown" and v["index"]==1 for n,v in heard),5),[n for n,_ in heard]); check("and only of its rundown",{n for n,_ in heard}<={"rundown","build","ping"},{n for n,_ in heard})
g.post(K+"/go",{"index":9}); check("not past the end",g.status==400,g.status)
x=c.put(I,{"name":"Morning 2","key":"other","index":0,"started_at":None}); check("writing does not move it",x["name"]=="Morning 2" and x["index"]==1 and x["started_at"] and x["key"]==key,x)
x=g.post(K+"/go",{"index":None}); check("the end",x["started_at"] is None and x["items"][1]["took"]>0,x)
x=c.post(I+"/key"); g.get(K); check("a new link closes the old one",x["key"]!=key and g.status==404,g.status)
r=c.post("/api/qr",{"text":"https://example.org/x"}); check("the code for the camera",r["image"].startswith("data:image/png;base64,"),str(r)[:80])
d=C(); d.post("/api/qr",{"text":"x"}); check("only for who is signed in",d.status==401,d.status)
c.delete(I)
for p in (hit,idp): c.delete(f"{S}/playlists/{p}")
done()
