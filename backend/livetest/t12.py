"""The audience: requests that go on air, votes, messages, listening on demand."""
from lib import *
import threading
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; a=C()
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
now=lambda: a.get(P+"/nowplaying")["now"] or {}
print("== requests")
c.put(S,{"request_threshold":0,"request_delay":0}); r=a.get(P+"/requests"); L=r["rows"]; check("list of tracks",len(L)>=6 and all("path" not in x for x in L),L[:1])
check("the jingle can't be requested",not any(x["title"]=="Jingle" for x in L)); cur=now()["title"]; q=[x["title"] for x in c.get(S+"/queue")]
w=next((x for x in L if x["title"] not in [cur]+q[:1]),L[0]); got=[]; ask=lambda: (lambda x: (x.post(P+"/requests",{"id":w["id"],"name":"Anna <b>","message":"For grandma"}),got.append(x.status)))(C()); ts=[threading.Thread(target=ask) for _ in range(6)]; [t.start() for t in ts]; [t.join() for t in ts]; check("request accepted, one of six at the same moment",sorted(got)==[200]+[400]*5,got); print("   ",w["title"])
a.post(P+"/requests",{"id":w["id"]}); check("the same one twice: no",a.status==400,a.status)
o=next(x for x in L if x["title"]!=w["title"]); a.post(P+"/requests",{"id":o["id"]}); check("too many in a row: no",a.status==400,a.status)
check("unknown: no",a.post(P+"/requests",{"id":"nothere"}) and a.status in (400,404),a.status)
check("the studio sees it","Anna <b>" in json.dumps(c.get(S+"/reports/requests")),c.get(S+"/reports/requests"))
R=lambda: next(x for x in c.get(S+"/reports/requests") if x["name"]=="Anna <b>"); time.sleep(6); check("it waits for a yes",not R()["accepted"] and not any(x["request_id"] for x in c.get(S+"/queue")),R()); check("the menu says that somebody asked",c.get(S+"/messages")["asked"]>=1)
a.post(f"{S}/reports/requests/{R()['id']}/accept",{}); check("a listener cannot say it",a.status in (401,403) and not R()["accepted"],a.status); c.post(f"{S}/reports/requests/{R()['id']}/accept",{}); check("the station says yes",c.status==200 and R()["accepted"],c.status); c.post(f"{S}/reports/requests/999999/accept",{}); check("only to what is there",c.status==404,c.status)
check("it enters the queue",wait(lambda:any(x["request_id"] for x in c.get(S+"/queue")),20),[x["title"] for x in c.get(S+"/queue")])
for i in range(8):
    if now().get("is_request"): break
    c.post(S+"/skip"); time.sleep(5)
n=now(); check("it goes on air",n.get("is_request") and n["title"]==w["title"],n); check("only once",not any(x["request_id"] for x in c.get(S+"/queue")))
print("== votes and messages")
r=a.post(P+"/vote",{"song_id":now()["song_id"],"value":1}); check("vote",a.status==200,r); wait(lambda:now().get("votes")==1,5); check("counted",now().get("votes")==1,now()); a.post(P+"/vote",{"song_id":now()["song_id"],"value":1}); time.sleep(1); check("one each",now().get("votes")==1,now().get("votes"))
r=a.post(P+"/messages",{"name":"Anna","text":"Hello!"}); check("message",a.status==200,r); check("it reaches the studio",any(x["text"]=="Hello!" for x in c.get(S+"/messages")["rows"]))
print("== on demand")
np=a.get(P)["nowplaying"]; a.get(P+"/ondemand"); check("off to begin with: past tracks are listed, none can be played",a.status in (400,403,404) and np["history"] and not any(x.get("play") for x in np["history"]),(a.status,np["history"][:1]))
c.put(S,{"enable_on_demand":True}); h=[x["play"] for x in a.get(P)["nowplaying"]["history"] if x.get("play")]; a.req("GET",P+f"/ondemand/{h[0] if h else 'x'}/audio"); x=a.status; a.req("GET",P+f"/ondemand/{h[0] if h else 'x'}/audio?download=1"); check("turned on: past tracks can be played, not downloaded",h and x==200 and a.status in (400,403,404),(h,x,a.status))
r=a.get(P+"/ondemand"); m=r["rows"][0]; check("list",len(r["rows"])==len(L)); b=a.req("GET",P+f"/ondemand/{m['id']}/audio",headers={"Range":"bytes=0-999"}); check("it can be played in parts too",a.status==206 and len(b)==1000,a.status)
c.put(S,{"enable_on_demand":False,"enable_requests":False}); a.get(P+"/ondemand"); x=a.status; a.get(P+"/requests"); check("turned off: they don't answer",x in (400,403,404) and a.status in (400,403,404),(x,a.status)); c.put(S,{"enable_on_demand":False,"enable_requests":True,"request_threshold":10}); done()
