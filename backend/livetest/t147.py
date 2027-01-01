"""t147.py: phones as the cameras of a show. Who may open the cameras, what a link gives and what it does not, how many there can be, who comes
back after their line dropped, and that the numbers and the lights go to the right person. The pictures themselves are tried in a browser."""
from lib import *
import warnings
from websockets.sync.client import connect
warnings.simplefilter("ignore")
c=admin(); S="/api/stations/demo"; PW2="sample-T147-2026"
class W:
    """One side of the line: it keeps what arrives."""
    def __init__(s,path,hello,who=None):
        h={"Cookie":who.ck} if who else {}
        s.got=[]; s.shut=False
        try: s.w=connect(f"ws://{HOST}:8080{path}",additional_headers=h,origin=f"http://{HOST}:8080",open_timeout=8)
        except Exception as e: s.w=None; s.shut=True; s.why=str(e); return
        s.send({"type":"hello",**hello})
    def send(s,m): s.w.send(json.dumps(m))
    def until(s,kind,t=6,**k):
        """The first message of a kind, among those not read yet."""
        end=time.time()+t
        while True:
            for i,m in enumerate(s.got):
                if m["type"]==kind and all(m.get(a)==b for a,b in k.items()): return s.got.pop(i)
            if time.time()>end or s.shut: return None
            try: m=s.w.recv(timeout=.3)
            except TimeoutError: continue
            except Exception: s.shut=True; continue
            if isinstance(m,str): s.got.append(json.loads(m))
    def close(s):
        if s.w: s.w.close()
HOSTS=S+"/studio/cameras"; FILM="/api/public/demo/film"
def clean():
    for u in c.get("/api/users"):
        if u["email"].startswith("t147"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T147"): c.delete(f"/api/roles/{r['id']}")
clean(); sid=c.get(S)["id"]
r=c.post("/api/roles",{"name":"T147 look","stations":[{"station_id":sid,"actions":["view"]}]})
c.post("/api/users",{"name":"Kim","email":"t147-kim@example.test","password":PW2,"role_ids":[r["id"]]}); kim=C(); kim.post("/api/auth/login",{"email":"t147-kim@example.test","password":PW2})

w=W(HOSTS,{}); check("without signing in there are no cameras",w.shut or w.until("room",2) is None)
w=W(HOSTS,{},kim); check("who may only look does not open them",w.shut or w.until("room",2) is None)
W(HOSTS,{"on":True},c).until("room"); h=W(HOSTS,{},c); room=h.until("room"); check("the host gets a link",bool(room and len(room["token"])>=16)); tok=room["token"]
w=W(FILM,{"token":"wrong"}); e=w.until("error",3); check("a wrong link gives nothing",bool(e) and w.until("in",1) is None,e)
w=W(FILM,{"token":""}); e=w.until("error",3); check("   nor an empty one",bool(e))
a=W(FILM,{"token":tok,"name":"  the guest\non the left "+"x"*60}); i=a.until("in"); g=h.until("guest")
check("a phone comes in with the link",bool(i and g and i["id"]==g["id"] and i["on"]),(i,g)); check("   its name is clean and short",len(g["name"])<=31 and "\n" not in g["name"],g["name"])
check("   it is told neither who hosts nor the link of anybody",set(i)<={"type","id","key","station","on"},i); check("   the host is not told its key","key" not in g,g)
a.send({"type":"level","n":420,"data":{"late":30}}); l=h.until("level"); check("how loud it is there reaches the host",l and l["id"]==i["id"] and l["n"]==420 and l["data"]["late"]==30,l)
a.send({"type":"level","n":99999}); l=h.until("level"); check("   a number that makes no sense is kept within limits",l and l["n"]==1000,l)
a.send({"type":"level","n":1,"data":{"x":"y"*400}}); check("   and nothing long goes through",h.until("level",1.5) is None)
b=W(FILM,{"token":tok}); j=b.until("in"); check("a second phone comes in without a name",bool(j and h.until("guest",id=j["id"])))
h.send({"type":"air","id":i["id"],"on":True}); x=a.until("air"); check("the light goes on, on the phone that is seen",x and x["on"],x); check("   and not on the other",b.until("air",1) is None)
a.send({"type":"air","id":j["id"],"on":True}); a.send({"type":"out","id":j["id"]}); check("a phone can do nothing to another",b.until("air",1) is None and b.until("out",1) is None and not b.shut)
a.close(); time.sleep(.5); z=W(FILM,{"token":tok,"id":i["id"],"key":"not the key"}); k=z.until("in"); check("without its key nobody takes its place",k and k["id"]!=i["id"],k); z.close()
a=W(FILM,{"token":tok,"id":i["id"],"key":i["key"]}); k=a.until("in"); check("a phone whose line dropped is the same one again",k and k["id"]==i["id"],k); check("   and the host did not see it leave",h.until("gone",1,id=i["id"]) is None)
q=W(FILM,{"token":tok,"name":"short"}); u=q.until("in"); q.send({"type":"leave"}); check("a phone that stops filming is gone at once",h.until("gone",3,id=u["id"]) is not None)
more=[W(FILM,{"token":tok,"name":f"n{n}"}) for n in range(5)]; res=[(m.until("in",3) is not None) for m in more]
check("there are six at most",sum(res)==3 and res[3:]==[False,False],res); check("   and who is too many reads why","6" in str((more[3].until("error",1) or {}).get("message","")) or any(m["type"]=="error" and "6" in m.get("message","") for m in more[3].got),more[3].got)
h2=W(HOSTS,{},c); r2=h2.until("room"); check("another window of the same host takes the cameras",r2 and r2["token"]==tok and h.until("moved") is not None); check("   and finds the phones there",h2.until("guest",id=i["id"]) is not None)
h2.send({"type":"out","id":j["id"]}); check("the host sends one away",b.until("out") is not None and h2.until("gone",id=j["id"]) is not None)
w=W(FILM,{"token":tok,"id":j["id"],"key":j["key"]}); k=w.until("in"); check("   it does not come back as the same one",k is None or k["id"]!=j["id"],k); w.close()
h2.close(); time.sleep(.5); h3=W(HOSTS,{"on":True},c); r3=h3.until("room"); check("with a new link",r3 and r3["token"]!=tok); check("   who had the old one is out",a.until("out") is not None)
w=W(FILM,{"token":tok}); check("   and the old one is worth nothing",w.until("error",3) is not None and w.until("in",1) is None)
o=C(); o.get("/api/public/demo/nowplaying"); check("the page of the station says nothing of the cameras",tok not in json.dumps(c.get("/api/public/demo/nowplaying")) and r3["token"] not in json.dumps(c.get("/api/public/demo/nowplaying")))
for m in [a,b,h3,*more]: m.close()
# the host opens and closes the page twice in a moment, and does not come back
for _ in range(2): h4=W(HOSTS,{},c); r4=h4.until("room"); h4.close(); time.sleep(.3)
a=W(FILM,{"token":r4["token"]}); i=a.until("in"); check("a phone waits for a host who is away",bool(i) and not i.get("on")); x=a.until("host",32); check("   and is told when they do not come back",x is not None and not x.get("on"),x)
h4=W(HOSTS,{},c); check("   the host finds it there later",h4.until("guest",id=i["id"]) is not None); x=a.until("host",3); check("   and it knows",x and x["on"],x); a.close(); h4.close()
# a DJ without an account
d=c.post(S+"/streamers",{"username":"t147dj","password":PW2,"display_name":"Dj","is_active":True}); DJ="/api/public/demo/studio/cameras"
w=W(DJ,{"user":"t147dj","password":"no"}); check("a DJ with the wrong password has no cameras",w.until("error",4) is not None and w.until("room",1) is None)
w=W(DJ,{"user":"t147dj","password":PW2}); k=w.until("room"); check("a DJ has cameras of their own",k and k["token"] not in (tok,r3["token"]),k); w.close()
c.delete(f"{S}/streamers/{d['id']}"); clean(); done()
