"""What the server is doing: who uses the processor, holes in the sound, the history, and the address for Prometheus."""
from lib import *
import re
c=admin(); S="/api/stations/demo"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start")
s=wait(lambda: (x:=c.get("/api/system"))["work"]["radio"]>0 and x,40) or c.get("/api/system"); w=s["work"]; check("the radio works, and who works is known",w["radio"]>0 and w["program"]>0 and w["other"]>=0,w); check("nothing to worry about",len(sys.argv)>1 or not [x for x in s["warnings"] or [] if x["id"]=="holes"],s["warnings"])
check("it adds up to what the machine does",abs(sum(w.values())-s["cpu"]*s["cpus"])<s["cpus"]*60,(sum(w.values()),s["cpu"]*s["cpus"]))
h=lambda: c.get("/api/system/history?days=1"); count=lambda: sum(x["holes"] for x in h())
if len(sys.argv)>1: # the sound has just stopped three times for two seconds and a half
    r=wait(lambda: count()>=3 and h(),30) or h(); check("three holes, counted",count()>=3 and sum(x["silent"] for x in r)>=7,r[-3:]) # more, on a computer that is busy with other tests
    v=wait(lambda: [x for x in c.get("/api/system")["warnings"] or [] if x["id"]=="holes"],15); check("three in ten minutes are a warning, in words",v and re.search(r"stopped \d+ times",v[0]["text"]) and v[0]["advice"],v)
    m=c.get("/api/metrics"); m=m.decode() if isinstance(m,bytes) else str(m); check("the same for Prometheus",int((re.search(r"^openregia_sound_holes_total (\d+)$",m,re.M) or [0,0])[1])>=3); done(); sys.exit()
r=h(); check("the last five minutes are there already",len(r)>=1 and 0<r[-1]["cpu"]<=100 and 0<r[-1]["memory"]<100,r[-1:])
check("a week is by the hour",len(c.get("/api/system/history?days=7"))<=len(r)+1)
print("== Prometheus"); m=c.get("/api/metrics"); m=m.decode() if isinstance(m,bytes) else str(m); check("it is text",c.headers.get("Content-Type","").startswith("text/plain"),c.headers)
bad=[l for l in m.splitlines() if not re.fullmatch(r'# (HELP|TYPE) openregia_\w+ .+|openregia_\w+(\{\w+="[^"]*"(,\w+="[^"]*")*\})? -?[\d.e+-]+',l)]; check("every line can be read",not bad,bad[:3])
val=lambda k: float(re.search(r"^"+re.escape(k)+r" (\S+)$",m,re.M)[1]); check("the station is on air",val('openregia_station_on_air{station="demo"}')==1)
k=c.post("/api/me/keys",{"comment":"prometheus"}); key=k.get("secret") or k.get("key") or ""; x=C(); x.req("GET","/api/metrics",headers={"Authorization":"Bearer "+key}); check("an API key is enough",x.status==200 and key,(x.status,k)); y=C(); y.get("/api/metrics"); check("without one, nothing",y.status==401,y.status); y.get("/api/system/history"); check("the history neither",y.status==401,y.status)
if k.get("id"): c.delete(f"/api/me/keys/{k['id']}")
done()
