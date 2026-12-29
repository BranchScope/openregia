"""First setup: administrator account and demo station on air."""
from lib import *
c=C(); st=c.get("/api/status"); check("empty instance",st["setup_done"] is False,st)
c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":"short","demo":True}); check("short password refused",c.status==400,c.status)
r=c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":PW,"timezone":"Europe/Rome","demo":True}); check("set up",c.status==200 and r["station"]=="demo",r)
x=C(); x.post("/api/setup",{"name":"Other","email":"other@example.test","password":PW}); check("it can't be done twice",x.status in (400,403,409),x.status)
t=time.time(); n=None
while time.time()-t<25 and not n: n=c.get("/api/public/demo/nowplaying")["now"]; time.sleep(.5)
check("on air",bool(n),n); print(f"    after {time.time()-t:.0f} s:",n and n["text"])
S="/api/stations/demo"; time.sleep(4); q=c.get(S+"/queue"); check("queue ready, with the reason for each choice",len(q)>=3 and all(x["log"] for x in q),q)
p={x["name"]:x["num_songs"] for x in c.get(S+"/playlists")}; check("tracks and jingle in place",p=={"General rotation":6,"Jingles":1},p)
check("no error to report",not [x for x in c.get(S+"/health") if x["level"]=="error"],c.get(S+"/health")); done()
