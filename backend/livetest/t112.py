"""The energy of the day: the server measures how calm or charged each track is, somebody draws a curve, and the music follows it without breaking the other rules; the page shows what really played."""
from lib import *
import datetime as D, uuid
c=admin(); T="/tmp/t112"; os.makedirs(T,exist_ok=True); now=lambda: D.datetime.now(D.timezone.utc); iso=lambda d: d.strftime("%Y-%m-%dT%H:%M:%SZ")
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t112"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t112"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T112"): c.delete(f"/api/roles/{r['id']}")
clean(); st=c.post("/api/stations",{"name":"T112 mood","timezone":"Europe/Rome"}); S="/api/stations/"+st["short_name"]; E=S+"/energy"
# Three kinds of music: a slow pad, a soft beat, and a loud fast one. The volume says nothing: the calm ones are made the loudest.
KIND={"Calm":"(sin(2*PI*{a}*t)+sin(2*PI*{b}*t))*(0.4+0.05*sin(2*PI*0.1*t))","Beat":"0.3*sin(2*PI*{a}*t)+0.5*sin(2*PI*80*t)*exp(-9*mod(t,0.66))+0.1*(random(0)-0.5)*exp(-20*mod(t,0.33))","Loud":"0.12*(gt(sin(2*PI*{a}*t),0)-0.5)+0.5*sin(2*PI*60*t)*exp(-12*mod(t,0.46))+0.5*(random(0)-0.5)*exp(-14*mod(t,0.115))+0.1*(random(1)-0.5)"}
def up(kind,i):
    f=f"{T}/{kind}{i}.mp3"; x=KIND[kind].format(a=150+i*17,b=226+i*25)
    subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"aevalsrc='{x}':s=22050:d=60","-b:a","48k","-metadata",f"title={kind} {i}","-metadata",f"artist={kind} artist {i}","-metadata","date=1990",f],check=True)
    b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"{kind}{i}.mp3","dir":"T112"}),raw=b); assert c.status==200,(c.status,r); return (r.get("media") or r)["id"]
M={f"{k} {i}":up(k,i) for k in KIND for i in range(10)}
p=c.post(S+"/playlists",{"name":"Everything","type":"default","is_enabled":True}); c.post(S+f"/playlists/{p['id']}/songs",{"ids":list(M.values())},want=200)
day=lambda h=24: [x for x in c.get(f"{S}/rehearsal?from={iso(now())}&hours={h}")["items"] if x["kind"]=="track"]
here=lambda s: D.datetime.fromisoformat(s).astimezone(__import__("zoneinfo").ZoneInfo("Europe/Rome"))

print("== off to begin with")
time.sleep(8); r=c.get(E); check("off, and nothing was measured for nothing",r["enabled"] is False and r["saved"] is False and r["measured"]["done"]==0 and r["measured"]["total"]==30 and not r["samples"],r["measured"])
check("the reasons say nothing of it",not any("Energy" in g for x in c.get(S+"/queue") for g in x["log"]))

print("== what is refused")
flat=lambda n: [[n]*24 for _ in range(7)]
for name,b in (("six days",{"enabled":True,"days":flat(50)[:6]}),("a short day",{"enabled":True,"days":[[50]*23]*7}),("more than 100",{"enabled":True,"days":flat(101)}),("less than 0",{"enabled":True,"days":flat(-1)}),("no curve",{"enabled":True}),("words",{"enabled":True,"days":"loud"})):
    e=c.put(E,b); check(name,c.status==400 and e.get("error"),(c.status,e))
c.get(E+"/played?day=yesterday"); check("a day that is not a day",c.status==400,c.status)
v=C(); v.get(E); a=v.status; ro=c.post("/api/roles",{"name":"T112 eyes","stations":[{"station_id":st["id"],"actions":["view"]}]}); c.post("/api/users",{"name":"Eyes","email":"t112-eyes@example.test","password":"sample-T112-2026","role_ids":[ro["id"]]}); v.post("/api/auth/login",{"email":"t112-eyes@example.test","password":"sample-T112-2026"})
v.get(E); b=v.status; v.put(E,{"enabled":True,"days":flat(50)}); check("who can only look looks, and changes nothing",(a,b,v.status)==(401,200,403),(a,b,v.status))

print("== measured")
days=[[5]*12+[95]*12 for _ in range(7)]; r=c.put(E,{"enabled":True,"days":days}); check("on",c.status==200 and r["enabled"] and r["days"]==days,r)
t0=time.time(); ok=wait(lambda: c.get(E)["measured"]["done"]==30,240,2); m=c.get(E)["measured"]; print(f"     {m['done']} tracks of a minute in {time.time()-t0:.0f} s"); check("every track is measured",ok,m)
s=wait(lambda: c.get(E)["samples"],15) or []; kinds=[{x["title"].split()[0] for x in l} for l in s]; check("the calm ones are calm, and the loud ones charged, whatever the volume",kinds[0]=={"Calm"} and kinds[1]=={"Beat"} and kinds[2]=={"Loud"},[[(x["title"],round(x["energy"])) for x in l] for l in s])

print("== the music follows")
time.sleep(1); l=day(); am=[x for x in l if here(x["at"]).hour<12]; pm=[x for x in l if here(x["at"]).hour>=13]; a=sum(x["title"][:4]=="Calm" for x in am)/max(1,len(am)); b=sum(x["title"][:4]=="Loud" for x in pm)/max(1,len(pm)); print(f"     calm in the morning {a:.0%}, loud in the afternoon {b:.0%}")
check("calm until noon",a>.85,a); check("charged after one",b>.85,b); check("and it says so",all(any("Energy" in g for g in x["log"]) for x in l[5:]),l[6]["log"]); check("not always the same few",len({x["title"] for x in pm})>=9 and len({x["title"] for x in am})>=9,(len({x["title"] for x in pm}),len({x["title"] for x in am})))
check("no track twice in a row",all(x["title"]!=y["title"] for x,y in zip(l,l[1:])))
want="Calm"; c.put(E,{"enabled":True,"days":flat(5)},want=200); c.delete(S+"/queue"); # the same at any hour: near noon the curve is already on its way up
 q=wait(lambda: (lambda l: l if l and sum(x["title"][:4]==want for x in l if not x["sent"])>=max(1,.6*sum(not x["sent"] for x in l)) else None)(c.get(S+"/queue")),30); check("the queue, which is what goes on air, does the same",bool(q),[(x["title"],x["sent"]) for x in c.get(S+"/queue")])
q=c.get(S+"/queue"); check("and it is the one of the rehearsal",[x["title"] for x in q]==[x["title"] for x in day(1)][:len(q)])

print("== with the rotation")
c.put(E,{"enabled":True,"days":days},want=200)
c.put(S+"/rotation",{"enabled":True,"groups":[{"weeks":4,"per_day":5}]}); c.post(S+"/rotation/move",{"media_ids":[M["Loud 1"],M["Calm 1"]],"group":0},want=200); l=day(); new=[x for x in l if x["title"] in ("Loud 1","Calm 1")]; early=[x for x in new if here(x["at"]).hour<12 and x["title"]=="Calm 1"]; print("     ",[(x["title"],here(x["at"]).hour) for x in new])
check("new music plays more often, and mostly at its hour",6<=len(new)<=13 and sum((here(x["at"]).hour<12)==(x["title"]=="Calm 1") for x in new)>=len(new)*.7,[(x["title"],here(x["at"]).hour) for x in new]); check("nobody twice in a row",all(x["artist"]!=y["artist"] for x,y in zip(l,l[1:]))); c.put(S+"/rotation",{"enabled":False,"groups":[{"weeks":4,"per_day":5}]})

print("== what really played")
c.post(S+"/skip"); d=here(iso(now())).strftime("%Y-%m-%d"); r=wait(lambda: (lambda l: l if len(l)>=2 else None)(c.get(f"{E}/played?day={d}")),60) or []; check("the tracks of today, with their energy",len(r)>=2 and all(0<=x["energy"]<=100 and x["title"] for x in r),r[-2:]); check("none tomorrow",c.get(f"{E}/played?day={(D.date.fromisoformat(d)+D.timedelta(1)).isoformat()}")==[])

print("== a track that comes later, and off")
i=up("Loud",11); c.post(S+f"/playlists/{p['id']}/songs",{"ids":[i]}); check("measured by itself",wait(lambda: c.get(E)["measured"]=={**c.get(E)["measured"],"done":31,"total":31},120,2),c.get(E)["measured"])
c.put(E,{"enabled":True,"days":flat(50)}); a=next(x for x in c.get(S+"/activity?limit=10")["rows"] if x.get("change")); c.post(f"/api/changes/{a['change']}/undo",{}); check("undone, the curve is the one of before",c.status==200 and c.get(E)["days"]==days,c.status)
c.put(E,{"enabled":False,"days":days}); r=c.get(E); check("off, and the curve stays",r["enabled"] is False and r["days"]==days and r["saved"]); q=wait(lambda: (lambda l: l if l and not any("Energy" in g for x in l if not x["sent"] for g in x["log"]) else None)(c.get(S+"/queue")),20); check("the queue is as it always was",bool(q))
clean(); done()
