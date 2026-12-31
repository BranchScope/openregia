# Statistics: three people listen for a known time, and the numbers must add up by track and by playlist.
from lib import *
import threading, re
from datetime import datetime
c=admin(); S="/api/stations/demo"; R=S+"/reports"
q="from="+datetime.now().strftime("%Y-%m-%d")+"&to="+datetime.now().strftime("%Y-%m-%d")
songs=lambda x="": c.get(f"{R}/songs?{q}&limit=500{x}")["rows"]
total=lambda l: sum(x["seconds"] for x in l)
def close(): # closes the track on air: only finished ones count
    c.post(S+"/skip"); time.sleep(9)
def listen(sec,name):
    h=http.client.HTTPConnection(HOST,8080,timeout=20); h.request("GET","/listen/demo/radio.mp3",headers={"User-Agent":"t13-"+name}); r=h.getresponse(); t=time.time()
    while time.time()-t<sec: r.read1(8192)
    h.close()
close(); a=songs(); pa=c.get(f"{R}/playlists?{q}")["rows"]
ts=[threading.Thread(target=listen,args=(n,s)) for n,s in ((40,"one"),(25,"two"),(10,"three"))]
for t in ts: t.start()
for t in ts: t.join()
close(); b=songs(); p=c.get(f"{R}/playlists?{q}")["rows"]
d=total(b)-total(a); check("listening time of the tracks (75 s)",68<=d<=82,d)
d=total(p)-total(pa); check("listening time of the playlists (75 s)",68<=d<=82,d)
check("tracks sorted by listening",[x["seconds"] for x in b]==sorted([x["seconds"] for x in b],reverse=True) and b[0]["pos"]==1,b[:2])
check("playlists sorted by listening",[x["seconds"] for x in p]==sorted([x["seconds"] for x in p],reverse=True),p)
was={x["key"]:x["seconds"] for x in pa}; top=max(p,key=lambda x: x["seconds"]-was.get(x["key"],0)) # what other tests played before does not count
check("the demo music comes from the General rotation",top["name"]=="General rotation" and top["people"]>=3,top)
k=next(x["key"] for x in p if x["name"]=="General rotation"); f=songs("&playlist="+k); check("filter by playlist",abs(total(f)-next(x["seconds"] for x in p if x["key"]==k))<1,(total(f),p))
o=c.get(f"{R}/overview?{q}")["summary"]; check("consistent summary",o["seconds"]>=total(b)-1 and o["unique"]>=3,(o,total(b)))
for s in ("people","plays","gain","loss","votes"):
    r=c.get(f"{R}/songs?{q}&sort={s}"); check("chart "+s,c.status==200 and isinstance(r["rows"],list),r)
r=c.get(f"{R}/songs/{b[0]['song_id']}?{q}"); check("track details",c.status==200,r)
r=c.get(f"{R}/audience?{q}"); check("audience",c.status==200,r)
for w in ("songs","playlists"):
    r=c.get(f"{R}/{w}?{q}&format=csv"); check("CSV "+w,isinstance(r,bytes) and r.count(b"\n")>=2,str(r)[:200])
    b=c.req("GET",f"{R}/{w}?{q}&format=csv",headers={"X-Language":"it"}).decode("utf-8-sig"); e=r.decode("utf-8-sig"); check("numbers in each language",re.search(r"\d,\d\d;",b) and re.search(r",-?\d+\.\d\d,",e),(b[:200],e[:200]))
done()
