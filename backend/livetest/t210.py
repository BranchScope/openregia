"""The page that says how the station is doing: closed until it is opened, what it counts and what it does not, what is planned, the feed, and nothing in it about the server."""
from lib import *
from voices import upload
import re, subprocess, xml.etree.ElementTree as X, datetime as D
c=admin(); st=c.get("/api/stations/demo"); S=f"/api/stations/{st['id']}"; G=S+"/status-page"; W=S+"/planned-works"; U="/api/public/demo/status"; v=C(); sql=Pg(); iso=lambda s: D.datetime.fromtimestamp(time.time()+s,D.timezone.utc).isoformat()
def ok(name,r,want): check(name,c.status==want,(c.status,r))
def until(f,secs=40):
    e=time.time()+secs
    while time.time()<e:
        if f(): return True
        time.sleep(1)
    return False
see=lambda: v.get(U)["view"]
alarm=lambda: "ilence on air" in json.dumps(c.get(S+"/health"))
part=lambda x,w: next((p for p in x["parts"] if p["what"]==w),None)
c.put(G,{"on":False,"line":"","hide":[]}); sql(f"DELETE FROM status_stops WHERE station_id={st['id']}"); sql(f"DELETE FROM status_works WHERE station_id={st['id']}")
c.put(S,{"timezone":"Etc/UTC","broadcast":{"silence_seconds":5}}); c.post(S+"/restart"); until(lambda: c.get(S+"/overview")["status"]["running"])
print("== closed until it is opened")
v.get(U); check("nobody finds it",v.status==404,v.status); v.get(U+"/feed"); check("   nor its feed",v.status==404,v.status); v.get(G); check("what the station writes is not for everybody",v.status==401,v.status)
r=c.get(G); check("the station sees that it is off",r["on"] is False and r["view"] is None and r["address"].endswith("/demo/status"),r)
r=c.put(G,{"on":True}); ok("it is opened",r,200); x=see(); check("and everybody reads it",v.status==200 and x["state"]=="ok" and [p["what"] for p in x["parts"]]==["air","sound","page"],x["state"])
air=part(x,"air"); check("it counts from now: before, nobody was looking",len(x["days"])==90 and air["down"][-1]==0 and set(air["down"][:-1])=={-1} and abs(time.time()-D.datetime.fromisoformat(x["from"]).timestamp())<15,(x["from"],air["down"][-3:]))
print("== what it says of the days")
add=lambda what,a,b,why="": sql(f"INSERT INTO status_stops (station_id,what,begins,ends,why,note) VALUES ({st['id']},'{what}',{a},{b},'{why}','')")
day=lambda n,h: f"(date_trunc('day',now() at time zone 'utc')-interval '{n} days'+interval '{h} hours') at time zone 'utc'"
add("watch",day(9,0),day(1,23),"off"); add("air",day(5,10),day(5,11)); add("air",day(4,1),day(4,6),"chosen"); add("page",day(3,23),day(2,1),"update"); add("sound",day(200,1),day(200,2))
c.put(G,{"line":"  We are moving the antenna.\n"}); x=see(); air,page=part(x,"air"),part(x,"page")
check("an hour of fault is in its day",air["down"][-6]==3600 and air["stopped"]==3600,air["down"][-10:]); check("a night off by choice is not a fault",air["down"][-5]==0 and air["aside"][-5]==5*3600 and x["chosen"]=={"times":1,"seconds":18000},x["chosen"]); check("across midnight, a part for each day",page["down"][-4:-2]==[3600,3600],page["down"][-5:]); check("days nobody saw are not good ones",air["down"][-11]==-1 and air["down"][-10]==0)
check("the list has the faults, from the last one",[(s["what"],s["why"]) for s in x["stops"]]==[("page","update"),("air","")],x["stops"]); check("the line of the station, with its date",x["line"]=="We are moving the antenna." and x["line_at"],x["line"])
c.put(G,{"line":"x"*501}); check("not a novel",c.status==400,c.status); c.put(G,{"hide":["air"]}); check("whether it is on air cannot be hidden",c.status==400,c.status); c.put(G,{"hide":["sound"]}); check("the sound can",part(see(),"sound") is None); c.put(G,{"hide":[]}); check("   and comes back",part(see(),"sound") is not None)
i=x["stops"][1]["id"]; c.put(f"{G}/stops/{i}",{"note":" The electricity went away. "}); check("the station writes why",see()["stops"][1]["note"]=="The electricity went away."); k=sql(f"SELECT id FROM status_stops WHERE what='watch' AND station_id={st['id']} LIMIT 1")[0][0]; c.put(f"{G}/stops/{k}",{"note":"x"}); check("   only on what stopped",c.status==404,c.status)
print("== what is planned")
ok("the end comes after the beginning",c.post(W,{"begins":iso(7200),"ends":iso(3600)}),400); ok("and not in a year",c.post(W,{"begins":iso(0),"ends":iso(86400*30)}),400)
w=c.post(W,{"begins":iso(7200),"ends":iso(10800),"parts":["page","air","moon"],"text":"A new disk"},want=201); x=see(); check("people read it before",x["state"]=="ok" and x["works"][0]["text"]=="A new disk" and x["works"][0]["parts"]==["air","page"],x["works"])
c.put(f"{W}/{w['id']}",{"begins":iso(-60),"ends":iso(3600)}); check("while it goes on, the page says so",see()["state"]=="work"); c.delete(f"{W}/{w['id']}"); check("taken away, nobody reads it",see()["works"]==[] and see()["state"]=="ok")
print("== a silence, for real, and the station turned off in the middle of it")
subprocess.run("ffmpeg -v error -y -f lavfi -i anoisesrc=a=0.00001:d=90 -ar 44100 -ac 2 /tmp/still.wav",shell=True,check=True); m=upload(c,S,"T210 still.wav",open("/tmp/still.wav","rb").read()); c.post(f"{S}/media/{m['id']}/queue?when=now")
check("nothing is heard, and the page says so",until(lambda: part(see(),"sound")["state"]=="fault"),see()["state"]); q=see()["stops"][0]; check("   from when it began, not from when it was noticed",q["what"]=="sound" and q["ends"] is None and q["why"]=="",q); check("   the alarm is on",alarm())
c.post(S+"/stop"); check("it is off by choice",until(lambda: see()["state"]=="off"),see()["state"]); x=see(); check("   and the sound goes with it",part(x,"air")["state"]=="off" and part(x,"sound")["state"]=="with" and part(x,"page")["state"]=="ok",[(p["what"],p["state"]) for p in x["parts"]]); check("   it is not among the faults",len(x["stops"])==3 and x["stops"][0]["ends"],x["stops"][0]); c.post(S+"/media/batch",{"do":"delete","ids":[m["id"]]})
c.post(S+"/start"); check("when it is back, everything works",until(lambda: see()["state"]=="ok"),see()["state"]); check("   and the alarm of before is over",not alarm(),c.get(S+"/health")); q=sql(f"SELECT why, extract(epoch FROM ends-begins)::int FROM status_stops WHERE what='air' AND station_id={st['id']} ORDER BY begins DESC LIMIT 1")[0]; check("   and how long is written",q[0]=="chosen" and 20<=int(q[1])<=60,q)
print("== the feed, and what is not in the page")
w=c.post(W,{"begins":iso(7200),"ends":iso(10800),"parts":["air"],"text":"Disk <2>"},want=201); v.req("GET",U+"/feed"); import urllib.request as R
res=R.urlopen(f"http://{HOST}:8080{U}/feed"); raw=res.read().decode(); f=X.fromstring(raw); A="{http://www.w3.org/2005/Atom}"; l=f.findall(A+"entry"); ids=[e.find(A+"id").text for e in l]
check("it is a feed",res.headers["Content-Type"].startswith("application/atom+xml") and f.find(A+"updated").text and f.find(A+"author").find(A+"name").text,res.headers["Content-Type"]); check("with what stopped, what is planned and the line",len(l)==5 and len(set(ids))==5 and "Disk <2>" in "".join(e.find(A+"content").text for e in l) and all(D.datetime.fromisoformat(e.find(A+"updated").text) for e in l),ids)
ver=v.get("/api/status").get("version","1."); pub=json.dumps(v.get(U)).lower(); found=[t for t in (ver,"liquidsoap","openregia","http://","https://","postgres","/var/") if t in pub]+re.findall(r"\b\d+\.\d+\.\d+\.\d+\b",pub); check("no version, program, machine or address in the page",not found,found)
html=R.urlopen(f"http://{HOST}:8080/demo/status").read().decode(); check("the page has its name and its feed for the browsers",'application/atom+xml' in html and "<title>How " in html,html[:300])
was=c.get(S)["enable_public_page"]; c.put(S,{"enable_public_page":False}); R.urlopen(f"http://{HOST}:8080/demo/status"); see(); check("it opens without the public page too",v.status==200,v.status); c.put(S,{"enable_public_page":True}); check("   which has a link to it",v.get("/api/public/demo")["status"] is True); c.put(S,{"enable_public_page":was})
k=c.post(S+"/clone",{"name":"t210 copy","parts":{}}); check("a copy of the station does not open one",c.get(f"/api/stations/{k['id']}/status-page")["on"] is False,k); z=f"/api/stations/{k['id']}/planned-works/{w['id']}"; c.put(z,{"text":"x"}); check("   and does not touch what is not its own",c.status==404,c.status); c.req("DELETE",f"/api/stations/{k['id']}?confirm={k['short_name']}")
print("== closed again")
c.put(G,{"on":False,"line":""}); v.get(U); check("nobody finds it any more",v.status==404,v.status); q=sql(f"SELECT why FROM status_stops WHERE what='watch' AND station_id={st['id']} ORDER BY begins DESC LIMIT 1")[0][0]; check("and from here on it does not know",q=="off",q)
time.sleep(1); c.put(G,{"on":True}); x=see(); check("open again, what it knew is still there",len(x["stops"])==3 and sql(f"SELECT count(*) FROM status_stops WHERE what='watch' AND station_id={st['id']}")[0][0] in (3,"3"),len(x["stops"]))
c.put(G,{"on":False}); sql(f"DELETE FROM status_stops WHERE station_id={st['id']}"); sql(f"DELETE FROM status_works WHERE station_id={st['id']}"); c.put(S,{"timezone":st["timezone"],"broadcast":{"silence_seconds":st["broadcast"]["silence_seconds"]}})
done()
