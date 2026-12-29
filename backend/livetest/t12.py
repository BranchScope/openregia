"""The audience: requests that go on air, votes, messages, listening on demand."""
from lib import *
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
w=next((x for x in L if x["title"] not in [cur]+q[:1]),L[0]); r=a.post(P+"/requests",{"id":w["id"],"name":"Anna <b>","message":"For grandma"}); check("request accepted",a.status==200,r); print("   ",w["title"],r)
a.post(P+"/requests",{"id":w["id"]}); check("the same one twice: no",a.status==400,a.status)
o=next(x for x in L if x["title"]!=w["title"]); a.post(P+"/requests",{"id":o["id"]}); check("too many in a row: no",a.status==400,a.status)
check("unknown: no",a.post(P+"/requests",{"id":"nothere"}) and a.status in (400,404),a.status)
check("the studio sees it","Anna <b>" in json.dumps(c.get(S+"/reports/requests")),c.get(S+"/reports/requests"))
check("it enters the queue",wait(lambda:any(x["request_id"] for x in c.get(S+"/queue")),20),[x["title"] for x in c.get(S+"/queue")])
for i in range(8):
    if now().get("is_request"): break
    c.post(S+"/skip"); time.sleep(5)
n=now(); check("it goes on air",n.get("is_request") and n["title"]==w["title"],n); check("only once",not any(x["request_id"] for x in c.get(S+"/queue")))
print("== votes and messages")
r=a.post(P+"/vote",{"song_id":now()["song_id"],"value":1}); check("vote",a.status==200,r); wait(lambda:now().get("votes")==1,5); check("counted",now().get("votes")==1,now()); a.post(P+"/vote",{"song_id":now()["song_id"],"value":1}); time.sleep(1); check("one each",now().get("votes")==1,now().get("votes"))
r=a.post(P+"/messages",{"name":"Anna","text":"Hello!"}); check("message",a.status==200,r); check("it reaches the studio",any(x["text"]=="Hello!" for x in c.get(S+"/messages")["rows"]))
print("== on demand")
r=a.get(P+"/ondemand"); m=r["rows"][0]; check("list",len(r["rows"])==len(L)); b=a.req("GET",P+f"/ondemand/{m['id']}/audio",headers={"Range":"bytes=0-999"}); check("it can be played in parts too",a.status==206 and len(b)==1000,a.status)
c.put(S,{"enable_on_demand":False,"enable_requests":False}); a.get(P+"/ondemand"); x=a.status; a.get(P+"/requests"); check("turned off: they don't answer",x in (400,403,404) and a.status in (400,403,404),(x,a.status)); c.put(S,{"enable_on_demand":True,"enable_requests":True,"request_threshold":10}); done()
