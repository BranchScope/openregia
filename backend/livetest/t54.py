"""Going back while listening: the right moment, the right speed, the right song, and nothing when it is off."""
from lib import *
import http.client, threading
c=admin(); S="/api/stations/demo"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
st=c.get(S); old={k:st[k] for k in ("back_minutes",)}; od=st["broadcast"].get("encode_on_demand",False)
def put(**k): x=c.get(S); x.update(k); return c.put(S,x)
np=lambda: c.get("/api/public/demo/nowplaying")
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
put(back_minutes=0); check("off: the page knows nothing about it","back" not in np(),np().get("back")); check("no songs either",c.get("/api/public/demo/past")==[])
def hear(path,sec,q=""): # what arrives, and when
    h=http.client.HTTPConnection(HOST,8080,timeout=20); h.request("GET",path+q); r=h.getresponse(); t0=time.time(); b=b""; got=[]
    while time.time()-t0<sec: x=r.read1(65536); b+=x; got.append((time.time()-t0,len(b)))
    h.close(); return r,b,got
def look(b): open("/tmp/past.bin","wb").write(b); return subprocess.run(["ffmpeg","-hide_banner","-i","/tmp/past.bin","-af","volumedetect","-f","null","-"],capture_output=True,text=True).stderr
for lazy in (False,True):
    print("== encoded "+("only while somebody listens" if lazy else "all the time")); b=dict(c.get(S)["broadcast"],encode_on_demand=lazy); put(broadcast=b,back_minutes=10); c.post(S+"/restart"); wait(lambda: np()["online"],30); time.sleep(2)
    v=wait(lambda: np().get("back"),20); check("the page knows how far back one can go",v and v["minutes"]==10 and "/listen/demo/" in v["url"],v); time.sleep(22)
    path=urllib.parse.urlparse(v["url"]).path; tag=f"past{int(lazy)}"; at=int((time.time()-15)*1000); res=[]
    th=threading.Thread(target=lambda: res.append(hear(path,9,f"?from={at}&tag={tag}"))); th.start(); time.sleep(4)
    m=c.get(f"/api/public/demo/heard?tag={tag}"); check("it starts from the moment asked",abs(m.get("at",0)-at)<1500,(m,at)); check("whoever goes back is a listener",np()["listeners"]["total"]>=1); th.join()
    r,b,got=res[0]; e=look(b); sec=float(e.split("time=")[-1].split()[0].split(":")[-1]); vol=float(e.split("mean_volume: ")[1].split()[0])
    check("it is sound, at the speed of the clock",9<=sec<=13.5 and vol>-50,(sec,vol)); check("it starts at once",got[0][0]<0.5 and got[-1][1]>0,got[:2])
    s=c.get("/api/public/demo/past"); now=np()["now"]; check("the songs are there, the one on air first",s and now and s[0]["song_id"]==now["song_id"] and s[0]["started_at"][:19]==now["started_at"][:19],(s[:1],now))
    check("only the last ones",all("play" not in x or not x["play"] for x in s))
put(back_minutes=0); check("off again",wait(lambda: "back" not in np(),5)); t=f"live"; r,b,g=hear(path,3,f"?from={int((time.time()-15)*1000)}&tag=x9"); check("asking for the past gives the live",r.status==200 and len(b)>0)
put(back_minutes=999); check("never more than an hour",c.get(S)["back_minutes"]==60); put(**old,broadcast=dict(c.get(S)["broadcast"],encode_on_demand=od)); c.post(S+"/restart"); done()
