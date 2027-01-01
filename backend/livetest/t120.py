"""The listeners' room: off by default, a yes before anything appears, nicknames nobody can steal, links and words kept out, slow mode, mute, ban, an empty room; somebody who only keeps order; messages that go away by themselves."""
from lib import *
import random, threading
c=admin(); c.put("/api/settings",{"trust_proxy":True}); IP=lambda: {"X-Forwarded-For":f"198.18.{random.randrange(256)}.{random.randrange(1,255)}"} # a new address each time: there are limits for each connection
def wait(f,t=8,every=.2):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t120"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t120"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T120"): c.delete(f"/api/roles/{r['id']}")
clean(); st=c.post("/api/stations",{"name":"T120 Blue Radio"}); S="/api/stations/"+st["short_name"]; P="/api/public/"+st["short_name"]; R=S+"/room"; c.put(S,{"enable_public_page":True})
c.post(S+"/streamers",{"username":"t120anna","display_name":"DJ Anna","password":"sample-T120-2026","is_active":True})
class Ear(threading.Thread):
    """Hears what the server tells the pages that are open."""
    def __init__(s,path,who=None): super().__init__(daemon=True); s.path,s.who,s.got,s.code=path,who,[],0; s.start(); wait(lambda: s.code)
    def run(s):
        k=http.client.HTTPConnection(HOST,8080,timeout=60); k.request("GET",s.path,headers={"Cookie":s.who.ck} if s.who else {}); r=k.getresponse(); s.code=r.status; typ=""
        try:
            for l in r:
                l=l.decode().strip()
                if l.startswith("event:"): typ=l[7:]
                elif l.startswith("data:") and typ.startswith("room"): s.got.append((typ,json.loads(l[5:])))
        except Exception: pass
    def has(s,f): return wait(lambda: any(f(x) for t,x in s.got if t=="room"))
class Person(C):
    def __init__(s,nick,net=None): super().__init__(); s.net=net or IP(); s.key=""; s.nick=nick; s.r=s.enter(nick)
    def enter(s,nick,key=None): r=s.post(P+"/room/enter",{"key":s.key if key is None else key,"nick":nick},headers=s.net); s.key=r.get("key") or s.key; return r
    def say(s,text): return s.post(P+"/room/messages",{"key":s.key,"text":text},headers=s.net)
page=lambda: [x["text"] for x in C().get(P+"/room").get("lines",[])]; desk=lambda: c.get(R); rule=lambda **k: c.put(R+"/settings",k)
def yes(*ids,ok=True,who=c): who.post(R+"/messages",{"ids":list(ids),"yes":ok}); return who.status

print("== off to begin with")
v=C(); check("the page says there is no room",v.get(P)["room"] is False); v.get(P+"/room"); check("nothing to read",v.status==404,v.status); x=Person("Marco"); check("nobody comes in",x.status==404,x.status)
s=c.get(R+"/settings"); check("it starts off, with a yes before every message, without links, 24 hours",s["settings"]=={"enabled":False,"free":False,"links":False,"paused":False,"slow":10,"keep":24,"words":[],"welcome":""},s); check("and says who keeps order",len(s["keepers"])>=1,s["keepers"])

print("== a yes before anything appears")
rule(**{**s["settings"],"enabled":True,"slow":0,"welcome":"Be kind"}); check("turned on",v.get(P)["room"] is True and v.get(P+"/room")["rules"]["welcome"]=="Be kind"); ear=Ear(P+"/events"); mod=Ear(R+"/events",c)
m=Person("Marco"); check("a nickname and nothing else: a key comes back",m.status==200 and len(m.key)>=32,(m.status,m.r)); r=m.say("  Ciao \n a tutti "); check("the message waits",m.status==200 and r["shown"] is False and r["text"]=="Ciao a tutti",r)
time.sleep(1.2); check("nobody sees it",page()==[] and not any(x.get("add") for t,x in ear.got),(page(),ear.got)); d=desk(); check("who keeps order does",d["count"]==1 and d["waiting"][0]["nick"]=="Marco" and wait(lambda: mod.got),d)
check("yes",yes(r["id"])==200); check("now it is on the page",page()==["Ciao a tutti"] and ear.has(lambda x: [y["text"] for y in x.get("add",[])]==["Ciao a tutti"]),(page(),ear.got)); check("with nothing about who wrote it",set(C().get(P+"/room")["lines"][0])=={"id","nick","text","staff","at"})
b=m.say("Brutta cosa"); yes(b["id"],ok=False); check("no: it is gone, and who wrote it knows",desk()["count"]==0 and page()==["Ciao a tutti"] and ear.has(lambda x: b["id"] in x.get("gone",[])),ear.got)
for i in range(5): m.say(f"wait {i}")
m.say("one too many"); check("at most five of the same person wait",m.status==400 and desk()["count"]==5,(m.status,desk()["count"])); yes(*[x["id"] for x in desk()["waiting"]]); check("all let through together, in order",page()[-5:]==[f"wait {i}" for i in range(5)],page())

print("== nicknames")
for nick in ("T120 Blue Radio","t120 bIue radio","Anna","DJ Anna","the real 4nna","Аnnа","Admin","Staff","M0derator","marc0","MARCO","x","a"*25,"<b>x</b>","★★★","www.example.com"): z=Person(nick); check(f"nobody can be called {nick[:20]!r}",z.status==400 and not z.key,(z.status,z.r))
g=Person("Giovanna"); check("but Giovanna can",g.status==200,g.r); m.enter("Marco Blu"); check("one's own can be changed",m.status==200); z=Person("Marco"); check("and then it is free",z.status==200,z.r); z.say("x"); z.enter("Giovanna"); check("not for one that is taken",z.status==400,z.status)
C().post(P+"/room/messages",{"key":"x"*32,"text":"hi"}); f=C(); r=f.post(P+"/room/messages",{"key":"","text":"hi"}); check("without a key nobody writes",f.status==409 and r.get("code")=="enter",(f.status,r))

print("== links and words")
c.post(R+"/empty"); rule(words=["Cavolo","stup*","go away"," ",""],free=True); check("the list is tidied",c.get(R+"/settings")["settings"]["words"]==["cavolo","stup*","go away"])
for t in ("https://example.com","see example.com now","www.example.org","CAVOLO!","c a v o l o","cav0looo","stupendo","Go  away"): g.say(t); check(f"{t!r} does not pass",g.status==400,g.status)
g.say("Che bella questa"); check("the rest does, and in a free room it appears at once",g.status==200 and page()==["Che bella questa"],page()); g.say(""); check("not an empty one",g.status==400); g.say("z"*900); check("a long one is cut at 300 letters",len(page()[-1])==300)
g.say("<script>alert(1)</script>"); check("code stays text",page()[-1]=="<script>alert(1)</script>"); rule(links=True); g.say("https://example.com/x"); check("with links on, they pass",page()[-1]=="https://example.com/x")

print("== slow, stopped, muted, banned")
c.post(R+"/state",{"slow":60}); h=Person("Helga"); h.say("one"); h.say("two"); check("slow mode: the second has to wait",h.status==400 and page()[-1]=="one",page()); h.post(P+"/room/delete",{"key":h.key}); check("the pages know",ear.has(lambda x: (x.get("rules") or {}).get("slow")==60)); c.post(R+"/state",{"slow":0})
c.post(R+"/state",{"paused":True}); g.say("three"); check("stopped: nobody writes",g.status==400 and "three" not in page()); c.post(R+"/write",{"text":"Back in a minute"}); l=C().get(P+"/room")["lines"][-1]; check("but who keeps order does, as the station",l["text"]=="Back in a minute" and l["staff"] and l["nick"]=="T120 Blue Radio",l); c.post(R+"/state",{"paused":False})
who=next(x["person"] for x in desk()["lines"] if x["nick"]=="Giovanna"); c.post(f"{R}/people/{who}",{"mute":10}); r=g.say("four"); check("muted: told for how long",g.status==400 and "10" in json.dumps(r),r); check("and listed",[x["nick"] for x in desk()["people"]]==["Giovanna"]); c.post(f"{R}/people/{who}",{}); g.say("five"); check("then free again",g.status==200 and page()[-1]=="five")
z.say("mine stays"); c.post(f"{R}/people/{who}",{"ban":30}); time.sleep(1); g.say("six"); check("banned: what they wrote goes away with them",g.status==400 and page()==["Back in a minute","mine stays"],page())
g2=Person("Somebody else",g.net); r=g2.say("hello again"); d=desk(); check("with another nickname from the same place, a yes is needed even in a free room",r["shown"] is False and d["waiting"][0]["again"] is True,(r,d["waiting"]))
g.enter("Again"); check("and the old key does not come back in",g.status==400,g.status)

print("== one's own things")
r=z.say("oops"); z.post(P+"/room/delete",{"key":z.key,"id":r["id"]}); check("a message can be taken back",z.status==200 and "oops" not in page(),page()); z.post(P+"/room/delete",{"key":z.key,"id":C().get(P+"/room")["lines"][0]["id"]}); check("not the ones of others",page()[0]=="Back in a minute")
z.post(P+"/room/delete",{"key":z.key}); z.say("still me"); check("whoever leaves takes everything away",page()==["Back in a minute"] and z.status==409,(page(),z.status)); g.post(P+"/room/delete",{"key":g.key}); d=desk()["people"]; check("of who is banned the ban stays, not the nickname",len(d)==1 and d[0]["nick"]=="",d)
c.post(R+"/empty"); check("the room is emptied, for who waits too",page()==[] and desk()["count"]==0 and ear.has(lambda x: x.get("empty")))

print("== who keeps order and nothing else")
ro=c.post("/api/roles",{"name":"T120 order","stations":[{"station_id":st["id"],"actions":["room"]}]}); c.post("/api/users",{"name":"Olga","email":"t120-olga@example.test","password":"sample-T120-2026","role_ids":[ro["id"]]}); o=C(); o.post("/api/auth/login",{"email":"t120-olga@example.test","password":"sample-T120-2026"})
me=o.get("/api/me")["stations"]; check("sees the station, with one thing to do",len(me)==1 and me[0]["permissions"]==["room"] and me[0]["room"] is True,me); o.get(R); check("the room",o.status==200,o.status); ol=Ear(R+"/events",o); check("with its news",ol.code==200,ol.code)
for p in ("","/overview","/events","/media","/playlists","/messages","/room/settings"): o.get(S+p); check(f"not {p or 'the station'}",o.status==403,o.status)
o.put(R+"/settings",{"free":False}); check("does not change the rules",o.status==403,o.status); n=Person("Nina"); r=n.say("hi"); check("deletes",yes(r["id"],ok=False,who=o)==200 and page()==[]); o.post(R+"/write",{"text":"Hello from me","me":True}); check("writes with their own name",C().get(P+"/room")["lines"][-1]["nick"]=="Olga"); check("is among who keeps order","Olga" in c.get(R+"/settings")["keepers"])
v.get(R); check("nobody comes in without signing in",v.status==401,v.status); ro2=c.put(f"/api/roles/{ro['id']}",{"name":"T120 order","stations":[{"station_id":st["id"],"actions":["view","studio"]}]}); o.get(R); check("nor without the permission",o.status==403,o.status)
log=json.dumps(c.get(f"/api/audit?station={st['id']}")); check("the activity log has no nicknames and no messages","Giovanna" not in log and "hello again" not in log,log[:200])

print("== after a while")
sql=Pg(); mine=f"station_id={st['id']}"; left=lambda: int(sql(f"SELECT count(*) FROM room_messages WHERE {mine}")[0][0]); n.say("old news"); n.say("fresh news"); c.put(R+"/settings",{"keep":1})
sql(f"UPDATE room_messages SET shown_at=now()-interval '61 minutes' WHERE {mine} AND text<>'fresh news'"); had=left(); check("messages are deleted by themselves, from the database too",had>1 and wait(lambda: left()==1,630,5) and page()==["fresh news"],(had,left(),page()))

print("== off again")
rule(enabled=False); check("the pages that are open know",ear.has(lambda x: x.get("off"))); n.say("anybody?"); check("nobody writes",n.status==404,n.status); n.post(P+"/room/delete",{"key":n.key}); check("but everybody can still have their things deleted",n.status==200,n.status)
k=c.post(f"{S}/clone",{"name":"T120 copy","parts":{}}); check("a copy of the station has the rules, not the people",c.status==200 and c.get(f"/api/stations/{k.get('short_name','x')}/room/settings")["settings"]["words"]==["cavolo","stup*","go away"],(c.status,k))
c.put("/api/settings",{"trust_proxy":False}); clean(); done()
