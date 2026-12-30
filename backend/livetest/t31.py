"""What could silence a station: wrong Liquidsoap code of its own, saved before a restart of the server."""
from lib import *

c=admin(); N=c.post("/api/stations",{"name":"T31"})["short_name"]; S=f"/api/stations/{N}"
def wait(f,t):
    e=time.time()+t
    while time.time()<e:
        if f(): return True
        time.sleep(.5)
    return False
def state(): return next(x["status"] for x in c.get("/api/system")["stations"] if x["name"]=="T31")
check("on air",wait(lambda: state()["running"],30),state())
st=c.get(S); st["broadcast"]["custom_bottom"]="this_does_not_exist("; c.put(S,st); check("the wrong code is saved",c.status==200,c.status)
r=c.post(S+"/restart"); check("but not applied: the station stays on air",c.status==400 and state()["running"],(c.status,r))
print("== the server restarts with it")
c.post(S+"/stop"); wait(lambda: not state()["running"],10); c.post(S+"/start")
t=time.time(); check("on air again, without the code",wait(lambda: state()["running"] and "code" in state()["last_error"],60),state()); print("   after",round(time.time()-t,1),"s")
time.sleep(6); check("and it stays there",state()["running"],state())
st["broadcast"]["custom_bottom"]="# only a comment"; c.put(S,st); r=c.post(S+"/restart"); check("corrected and applied",c.status==200,r)
check("no more warnings",wait(lambda: state()["running"] and not state()["last_error"],20),state())
c.delete(f"{S}?files=1&confirm={N}")
done()
