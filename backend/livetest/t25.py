"""Sponsors, announcements read by a synthetic voice, votes in the rotation. Needs the container of the bots for the voice."""
import subprocess,time,datetime
from lib import *
c=admin(); S="/api/stations/1"; bad=[0,0]
def check(name,ok,info=""):
    bad[0 if ok else 1]+=1; print("  ok" if ok else "  FAILED",name,"" if ok else str(info)[:500])
def wait(f,s=30):
    for _ in range(s*2):
        r=f()
        if r: return r
        time.sleep(.5)
songs=[m for d in ("","Demo") for m in c.get(S+"/media?per_page=100&dir="+d)["files"] if m["length"]>5]

print("== sponsors")
r=c.post(S+"/campaigns",{"name":""}); check("a name is needed",c.status==400,r)
a=c.post(S+"/campaigns",{"name":"Bar Centrale","sector":"Bars","per_day":200,"spots":[songs[0]["id"],999999,songs[1]["id"]]}); check("added, without what does not exist",c.status==201 and a["spots"]==[songs[0]["id"],songs[1]["id"]] and len(a["files"])==2,a)
r=c.post(S+"/campaigns",{"name":"X","per_day":0}); check("too few plays",c.status==400,r)
r=c.post(S+"/campaigns",{"name":"X","start_date":"2026-05-02","end_date":"2026-05-01"}); check("the end before the start",c.status==400,r)
q=lambda: c.get(S+"/queue")
rows=lambda: (q().get("items") if isinstance(q(),dict) else q()) or []
got=wait(lambda: next((x for x in rows() if x.get("campaign_id")==a["id"]),None),20); check("in the queue",got and got["is_jingle"] and "Bar Centrale" in str(got["log"]),got or rows())
wait(lambda: [c.post(S+"/skip",{}),time.sleep(3),c.get(f"{S}/campaigns/{a['id']}")["total"]][-1],10)
x=c.get(f"{S}/campaigns/{a['id']}"); check("on air and counted",x["total"]>=1 and x["today"]>=1,x)
r=c.get(f"{S}/campaigns/{a['id']}/report"); check("report",r["total"]>=1 and r["plays"][0]["title"] in (songs[0]["title"],songs[1]["title"]) and len(r["days"])==1,r)
c.get(f"{S}/campaigns/{a['id']}/report?format=csv"); check("report as a file",c.status==200)
c.put(f"{S}/campaigns/{a['id']}",{**a,"is_enabled":False}); check("off: no longer in the queue",wait(lambda: not any(x.get("campaign_id")==a["id"] and not x["sent"] for x in rows()),20),rows())

print("== the voice")
v=c.get(S+"/voices"); check("voices",len(v["voices"])>30 and v["on"],[v["on"],len(v["voices"])])
now=datetime.datetime.now(datetime.timezone.utc)
n={"name":"Time","minute":now.minute,"voice":"it_IT-paola-medium","text":"{station}. {time} A {city} {degrees} gradi, {sky}.","city":"Roma","lat":41.9,"lon":12.5,"speed":1}
t=time.time(); w=c.req("POST",S+"/announcements/listen",n); print("   first time, with the download:",round(time.time()-t,1),"s"); check("heard",c.status==200 and len(w if isinstance(w,(bytes,str)) else str(w))>20000,str(w)[:200])
t=time.time(); c.req("POST",S+"/announcements/listen",{**n,"text":"Un altro testo."}); print("   after that:",round(time.time()-t,1),"s"); check("another one",c.status==200)
r=c.post(S+"/announcements",{**n,"city":"","cities":[]}); check("no city, no weather",c.status==400,r)
r=c.post(S+"/announcements",{**n,"text":"Ciao {weather}"}); check("unknown code",c.status==400 and "{weather}" in str(r),r)
r=c.post(S+"/announcements",{**n,"voice":"nobody"}); check("unknown voice",c.status==400,r)
m=c.post(S+"/announcements",n); check("added",c.status==201,m)
got=wait(lambda: next((x for x in rows() if x.get("announce_id")==m["id"]),None),20); check("in the queue",got and got["is_jingle"],got or rows())
np=lambda: c.get(S+"/status")
def spoken(): return next((h for h in c.get(S+"/reports/timeline?jingles=1").get("rows",[]) if h["title"]=="Time"),None)
def go():
    c.post(S+"/skip",{}); time.sleep(3); return spoken()
heard=wait(go,10); check("on air",heard,[(h["title"]) for h in c.get(S+"/reports/timeline?jingles=1").get("rows",[])[:6]]); print("  ",{k:heard.get(k) for k in("title","duration","started_at","ended_at")} if heard else "")
check("the city of before is in the list",[x["name"] for x in m["cities"]]==["Roma"],m); m=c.put(f"{S}/announcements/{m['id']}",{"cities":[{"name":"Bari","lat":41.1,"lon":16.9},{"name":"Oslo","lat":59.9,"lon":10.7}]}); check("two cities",m["city"]=="Bari" and len(m["cities"])==2,m)
w=c.get(S+"/announcements/now")[str(m["id"])]; print("  ",w); check("what it would say now","{" not in w and w.count("gradi")==2 and w.index("Bari")<w.index("Oslo") and w.count("Sono le")+w.count("l'una")<=1,w)
before=lambda: sum(h["title"]=="Time" for h in c.get(S+"/reports/timeline?jingles=1").get("rows",[])); b0=before(); c.put(f"{S}/announcements/{m['id']}",{"is_enabled":False}); t=time.time(); r=c.post(f"{S}/announcements/{m['id']}/play"); check("on air out of its time, even turned off",c.status==200 and wait(lambda: before()>b0,20),r); print("   after",round(time.time()-t,1),"s")
c.post(f"{S}/announcements/99999/play"); check("one that is not there",c.status==404,c.status)
c.delete(f"{S}/announcements/{m['id']}"); c.delete(f"{S}/campaigns/{a['id']}")
print(f"--- {bad[0]} ok, {bad[1]} failed")
