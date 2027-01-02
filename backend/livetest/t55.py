"""What people take part in: the weekly chart and its show, the quizzes, the dedications, the page of each day."""
from lib import *
import threading, http.client, datetime, zoneinfo, base64
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; v=C(); st=c.get(S); old={k:st[k] for k in("enable_requests","enable_votes","request_delay","request_threshold","dedications","hide_days","history_items","chart","video")}
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
np=lambda: c.get(P+"/nowplaying"); rows=lambda: (lambda r: (r.get("items") if isinstance(r,dict) else r) or [])(c.get(S+"/queue"))
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: np()["online"])
c.put(S,{"enable_requests":True,"enable_votes":True,"request_delay":0,"request_threshold":0,"dedications":True,"history_items":10,"hide_days":False})
ev={}
def follow():
    k=http.client.HTTPConnection(HOST,8080,timeout=600); k.request("GET",P+"/events"); r=k.getresponse(); e=""
    try:
        for x in r:
            x=x.decode().strip()
            if x.startswith("event:"): e=x[6:].strip()
            elif x.startswith("data:"): ev.setdefault(e,[]).append(json.loads(x[5:]))
    except Exception: pass
threading.Thread(target=follow,daemon=True).start()
check("a page that comes back hears that there is no quiz, no vote and no goal too",wait(lambda: all(ev.get(k)==[None] for k in ("quiz","next-vote","goal")),8),ev)

print("== dedications")
free=[r for r in v.get(P+"/requests?limit=50")["rows"] if r["length"]>20]; ask=free[0]; r=v.post(P+"/requests",{"id":ask["id"],"name":"Marco","message":"To Anna, who is driving home"}); check("asked, with a few words",v.status==200,(v.status,r))
w=[x for x in c.get(S+"/reports/requests") if x["message"]]; check("somebody has to decide",len(w)==1 and w[0]["approved"] is None,w); I=w[0]["id"]
v.put(f"{S}/reports/requests/{I}",{"approved":True}); check("not anybody",v.status in(401,403),v.status)
c.put(f"{S}/reports/requests/{I}",{"approved":True}); check("approved",c.status==200 and c.get(S+"/reports/requests")[0]["approved"] is True)
c.put(f"{S}/reports/requests/999999",{"approved":True}); check("only what is there",c.status==400,c.status)
c.post(f"{S}/reports/requests/{I}/accept",{}); check("it is in the queue",wait(lambda: any(x["request_id"]==I for x in rows()),30),[x["title"] for x in rows()])
for _ in range(4):
    n=np()["now"]
    if n and n["title"]==ask["title"] and n["is_request"]: break
    c.post(S+"/skip"); time.sleep(5)
n=wait(lambda: (lambda x: x if x and x["is_request"] else None)(np()["now"]),30); check("everybody reads it while the track plays",n and n.get("dedication")=={"from":"Marco","text":"To Anna, who is driving home"},n)
c.put(f"{S}/reports/requests/{I}",{"approved":False}); check("a change of mind takes it away at once","dedication" not in np()["now"],np()["now"])

print("== the quiz")
Q=S+"/quizzes"; bad=lambda **k: (c.post(Q,k),c.status)[1]
check("it needs a question",bad(question=" ")==400); check("one choice is no choice",bad(question="Q",choices=["a"])==400); check("the first who guesses what?",bad(question="Q",mode="first")==400); check("the right one is among the choices",bad(question="Q",choices=["a","b"],answers=["c"])==400)
q=c.post(Q,{"question":"Who sings Caruso?","answers":["Lucio Dalla"],"prize":"Two tickets","mode":"first","minutes":5,"status":"open","winner_id":3}); check("ready, not open",c.status==201 and q["status"]=="draft" and q["winner"] is None,q); check("nobody sees it yet",v.get(P+"/quiz") is None)
v.post(f"{P}/quiz/{q['id']}",{"name":"Eve","text":"Lucio Dalla"}); check("nor answers it",v.status==400,v.status)
o=c.post(f"{Q}/{q['id']}/open"); check("asked",o["status"]=="open" and o["closes_at"],o); x=v.get(P+"/quiz"); check("everybody sees it, without the answer",x["open"] and x["question"]=="Who sings Caruso?" and x["answer"]=="" and "answers" not in x,x); check("at once",wait(lambda: any(e and e["open"] for e in ev.get("quiz",[])),5),ev.get("quiz"))
c.put(f"{Q}/{q['id']}",{"question":"Other"}); check("no changes while it is open",c.status==400,c.status); q2=c.post(Q,{"question":"Second?","mode":"draw","answers":[],"minutes":0,"video":True}); c.post(f"{Q}/{q2['id']}/open"); check("one at a time",c.status==400,c.status)
v.post(f"{P}/quiz/{q['id']}",{"name":"","text":"x"}); check("a name is needed",v.status==400,v.status)
r=v.post(f"{P}/quiz/{q['id']}",{"name":"Eve","contact":"eve@example.test","text":"it must be LUCIO DALA!"}); check("the first right one wins, slips forgiven",r=={"won":True},r)
x=v.get(P+"/quiz"); check("closed, with the answer and who won",not x["open"] and x["answer"]=="Lucio Dalla" and x["winner"]=="Eve" and "eve@" not in json.dumps(x),x); y=c.get(f"{Q}/{q['id']}"); check("the station knows how to reach them",y["winner"]["contact"]=="eve@example.test" and y["right"]==1,y)
r=c.post(f"{Q}/{q['id']}/again"); check("nobody else guessed it",c.status==400,r)
c.post(f"{Q}/{q2['id']}/open"); r=v.post(f"{P}/quiz/{q2['id']}",{"name":"Eve","text":"whatever"}); check("in a draw one waits",r=={"won":False},r); v.post(f"{P}/quiz/{q2['id']}",{"name":"Eve","text":"again"}); check("one answer each",v.status==400,v.status)
check("the answers, for the station only",[a["text"] for a in c.get(f"{Q}/{q2['id']}/answers")]==["whatever"] and (v.get(f"{Q}/{q2['id']}/answers"),v.status)[1] in(401,403))
z=c.post(f"{Q}/{q2['id']}/close"); check("closed: a name",z["status"]=="closed" and z["winner"]["name"]=="Eve",z)
q3=c.post(Q,{"question":"Which one?","choices":["Red","Blue"],"answers":["Blue"],"mode":"draw","minutes":1}); c.put(f"{Q}/{q3['id']}",{"minutes":1}); c.post(f"{Q}/{q3['id']}/open"); t0=time.time(); v.post(f"{P}/quiz/{q3['id']}",{"name":"Eve","text":"Red"}); z=wait(lambda: (lambda y: y if y["status"]=="closed" else None)(c.get(f"{Q}/{q3['id']}")),75,1); check("it closes by itself, and nobody won",z["status"]=="closed" and z["winner"] is None and 55<time.time()-t0<70,(round(time.time()-t0),z))
A=(v.get(P+"/quiz") or {}).get("asked"); c.post(f"{Q}/{q3['id']}/open"); check("asked again, it starts over",c.get(f"{Q}/{q3['id']}/answers")==[]); B=v.get(P+"/quiz").get("asked"); check("and the page of who had answered can tell",A and B and B>A,(A,B))
for x in (q,q2,q3): c.delete(f"{Q}/{x['id']}"); check("the quiz goes away",c.status==200,c.status)
check("deleted, even while open",c.get(Q)==[] and wait(lambda: v.get(P+"/quiz") is None or not v.get(P+"/quiz")["open"],5))

print("== the weekly chart")
n=np()["now"]; r=v.post(P+"/vote",{"song_id":n["song_id"],"value":1}); check("voted",v.status==200,r)
k=c.get(S+"/chart"); check("how it stands",k["now"] and k["now"][0]["place"]==1 and any(x["votes"]==1 for x in k["now"]) and any(x["requests"]>=1 for x in k["now"]) and [x["score"] for x in k["now"]]==sorted((x["score"] for x in k["now"]),reverse=True),k["now"][:3])
check("off: nothing on the page",v.get(P)["chart"] is False and v.get(P+"/chart") is None); tz=zoneinfo.ZoneInfo(st["timezone"]); t=datetime.datetime.now(tz)+datetime.timedelta(minutes=2 if datetime.datetime.now().second>40 else 1)
r=c.put(S,{"chart":{"enabled":True,"air":True,"size":4,"day":t.isoweekday(),"time":t.hour*100+t.minute,"votes":5,"requests":3,"plays":1}})["chart"]; check("saved",r["enabled"] and r["size"]==4,r); r=c.get(S+"/chart"); check("it closes when asked",abs((datetime.datetime.fromisoformat(r["next"])-t.replace(second=0,microsecond=0)).total_seconds())<61,(r["next"],t)); check("nothing is made up for the week before",r["weeks"]==[] and v.get(P+"/chart")["rows"]==[])
w=wait(lambda: c.get(S+"/chart")["weeks"],200,2); check("closed at its time",len(w)==1 and 1<=len(w[0]["rows"])<=4,w[:1]); L=w[0]["rows"]
x=wait(lambda: v.get(P+"/chart")["rows"],5); check("on the page, without the numbers",[y["title"] for y in x]==[y["title"] for y in L] and "score" not in x[0],x)
items=wait(lambda: [y for y in rows() if y["block"].startswith("chart-")],30); order=[y["title"] for y in items]; print("   ",order); check("on air from the last to the first",c.get(S+"/chart")["weeks"][0]["aired_at"] and order==[y["title"] for y in reversed(L)][-len(order):] and len(order)>=len(L)-1,(order,[y["title"] for y in L]))
time.sleep(65); check("once",len(c.get(S+"/chart")["weeks"])==1)
r=c.put(S,{"chart":{"enabled":True,"size":999,"votes":-3,"requests":0,"plays":0,"day":9,"time":2599,"voice":"nobody"}})["chart"]; check("within reason",r["size"]==40 and r["day"]==7 and r["time"]==1800 and r["votes"]==3 and r["voice"]=="",r)

print("== what song was that")
d=v.get(P+"/day"); today=datetime.datetime.now(tz).strftime("%Y-%m-%d"); check("today",d["date"]==today==d["today"] and d["rows"] and d["first"]<=today,(d["date"],len(d["rows"]))); ts=[y["started_at"] for y in d["rows"]]; check("in order",ts==sorted(ts)); check("no jingles, no numbers",all(y["title"] for y in d["rows"]))
check("a day is a day",v.get(P+"/day?date=1999-01-01")["date"]==today and v.get(P+"/day?date=nonsense")["date"]==today)
word=ask["title"].split()[0]; f=v.get(P+"/day?find="+word); check("by title",f["rows"] and all(word.lower() in (y["title"]+y["artist"]+y["album"]).lower() for y in f["rows"]),f); check("signs mean nothing",v.get(P+"/day?find=%25")["rows"]==[] or all("%" in y["title"] for y in v.get(P+"/day?find=%25")["rows"]))
c.put(S,{"hide_days":True}); v.get(P+"/day"); check("off: not there",v.status==404 and v.get(P)["days"] is False,v.status)

print("== as before"); c.delete(f"{S}/reports/requests/{I}"); c.put(S,old); c.post(S+"/skip"); check("settings back",c.get(S)["dedications"]==old["dedications"]); done()
