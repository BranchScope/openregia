"""t174.py: the newsroom. The news are written on a page, each with its end; the headlines of other sites are only offered; at the time chosen a
voice reads on air what still holds, or a person who recorded it from the phone. A news that changed after the recording is not read from it."""
from lib import *
import voices, datetime, threading, http.server, zoneinfo
from voices import VOICE, tone, upload, wait, seconds
c=admin(); S="/api/stations/demo"; N=S+"/newsroom"; utc=datetime.timezone.utc
room=lambda: c.get(N)
line=lambda: c.get(S+"/reports/timeline?jingles=1").get("rows",[])
def iso(**k): return (datetime.datetime.now(utc)+datetime.timedelta(**k)).strftime("%Y-%m-%dT%H:%M:%SZ")
def write(text,**k): return c.post(N+"/news",{"text":text,"expires_at":None,**k})
for x in room()["news"]: c.delete(f"{N}/news/{x['id']}")
for x in c.get(S+"/newscasts"): c.delete(f"{S}/newscasts/{x['id']}")
c.put(N+"/feeds",{"feeds":[]})
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start")
wait(lambda: c.get(S+"/overview")["status"]["running"]); voices.start(c,S)

print("== the page")
r=write("  "); check("an empty one is refused",c.status==400,r); r=write("x"*601); check("and one that is too long",c.status==400,r); r=write("Late",expires_at=iso(hours=-1)); check("and one already over",c.status==400,r)
a=write("The old bridge is closed until Monday."); b=write("Concert in the square tonight at nine.",expires_at=iso(hours=3)); d=write("The library opens on Sunday too.",expires_at=iso(seconds=4))
check("the newest is read first",[x["id"] for x in room()["news"]]==[d["id"],b["id"],a["id"]],room()["news"]); check("who wrote it",a["by_name"],a)
c.put(N+"/order",{"ids":[a["id"],b["id"],d["id"]]}); check("in order",[x["id"] for x in room()["news"]]==[a["id"],b["id"],d["id"]],room()["news"])

print("== other sites")
day=datetime.datetime.now(utc).strftime("%a, %d %b %Y %H:%M:%S GMT")
THIRD=f"Third story {int(time.time())}" # one refused before is not offered again
FEED=("<?xml version='1.0'?><rss version='2.0'><channel>"+"".join(f"<item><title>{t}</title><description>{x}</description><pubDate>{day}</pubDate></item>" for t,x in (("Snow on the hills","Ten inches by night."),("A new mayor","The votes are counted."),(THIRD,"More")))+"</channel></rss>").encode()
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(s): s.send_response(200); s.end_headers(); s.wfile.write(FEED)
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9174),H).serve_forever,daemon=True).start()
r=c.put(N+"/feeds",{"feeds":["ftp://example.com/x"]}); check("not an address",c.status==400,r); c.put(N+"/feeds",{"feeds":["http://openregia-ci-tool:9174/rss"]*2}); check("one site, once",len(room()["feeds"])==1,room()["feeds"])
o=c.get(N+"/outside"); check("its headlines are offered",[x["title"] for x in o]==["Snow on the hills.","A new mayor.",THIRD+"."] and o[0]["site"]=="openregia-ci-tool",o); check("and none is news",len(room()["news"])==3)
c.post(f"{N}/outside/{o[2]['key']}/refuse"); s=write("Snow on the hills, says the weather office.",source=o[0]["site"],origin=o[0]["key"]); left=c.get(N+"/outside"); check("those dealt with are not offered again",[x["title"] for x in left]==["A new mayor."],left); c.delete(f"{N}/news/{s['id']}")

print("== the newscast")
tz=zoneinfo.ZoneInfo(c.get(S)["timezone"]); K={"name":"T174 news","voice":VOICE,"opening":"{time}. The news of {station}.","closing":"That was the news.","most":5,"days":[]}
r=c.post(S+"/newscasts",{**K,"times":[]}); check("without a time",c.status==400,r); r=c.post(S+"/newscasts",{**K,"times":[2460]}); check("with one that does not exist",c.status==400,r); r=c.post(S+"/newscasts",{**K,"times":[700],"opening":"{weather}"}); check("with a word it does not know",c.status==400,r)
def soon(least=70): # a whole minute that is not too close
    t=datetime.datetime.now(tz)+datetime.timedelta(seconds=least); t=(t+datetime.timedelta(minutes=1)).replace(second=0,microsecond=0) if t.second else t; return t,t.hour*100+t.minute
t,h=soon(); k=c.post(S+"/newscasts",{**K,"times":[h]}); check("added",c.status==201,k); wait(lambda: len(c.get(N)["casts"][0]["news"])==2,8); v=room()["casts"][0]; check("it says what it will read: not the one that is over by then",[x["id"] for x in v["news"]]==[a["id"],b["id"]] and "{" not in v["opening_now"] and datetime.datetime.fromisoformat(v["next"].replace("Z","+00:00"))==t,v)
w=c.get(f"{S}/newscasts/{k['id']}/listen"); long=seconds(w)[0] if isinstance(w,bytes) else 0; check("heard before",c.status==200 and long>6,(c.status,long,str(w)[:200])); check("with the words of the page",len(voices.said)<3 or any("bridge" in x for x in voices.said) and any("square" in x for x in voices.said) and not any("library" in x for x in voices.said),voices.said[-6:])
aired=lambda: next((x for x in line() if x["title"]=="T174 news"),None); print("   it waits for",t.strftime("%H:%M")); wait(lambda: room()["casts"][0]["last_note"],240,2); v=room()["casts"][0]; check("sent on air at its time",": 2" in v["last_note"] and "i18n" not in v["last_note"],v["last_note"])
c.post(S+"/skip"); x=wait(aired,90,1); check("and heard after the track",x,[y["title"] for y in line()[:5]]); check("the listeners do not see it among the tracks",not any("T174" in y["title"] for y in C().get("/api/public/demo")["nowplaying"]["history"]))
time.sleep(62); check("once",sum(y["title"]=="T174 news" for y in line())==1)

print("== a person, from the phone")
c.put(f"{S}/newscasts/{k['id']}",{"times":[(h+1200)%2400],"only_people":True}); v=room()["casts"][0]; r=c.post(f"{S}/newscasts/{k['id']}/play"); check("nobody recorded it",c.status==400,r)
subprocess.run(["espeak-ng","-v","en-us","-w","/tmp/me.wav","Good evening from me. The old bridge is closed. There is a concert tonight."],check=True); me=open("/tmp/me.wav","rb").read(); ref=lambda v: ",".join(f"{x['id']}@{x['updated_at']}" for x in v["news"])
T=f"{S}/newscasts/{k['id']}/take"; q=lambda v,**k: "?"+urllib.parse.urlencode({"for":v["next"],"news":ref(v),**k})
def send(v,raw=me,**k):
    x=http.client.HTTPConnection(HOST,8080,timeout=60); x.request("POST",T+q(v,**k),raw,{"X-OpenRegia":"1","Cookie":c.ck}); r=x.getresponse(); c.status=r.status; return json.loads(r.read())
r=send(v,**{"for":iso(hours=-2)}); check("not for a time that is over",c.status==400,r); r=send(v,b"nothing"*50); check("not a sound",c.status==400,r)
r=send(v); check("recorded",c.status==200 and r["taken"]=="ok" and 3<r["take"]["length"]<9,r); w=c.get(f"{S}/newscasts/{k['id']}/listen"); check("it is that voice that goes on air",isinstance(w,bytes) and abs(seconds(w)[0]-r["take"]["length"])<1.5,(c.status,r["take"]))
n=write("The bus line 4 is late."); v=room()["casts"][0]; check("one that comes later does not spoil it",v["taken"]=="ok" and v["missing"]==1,v); c.delete(f"{N}/news/{n['id']}")
r=c.post(f"{S}/newscasts/{k['id']}/play"); check("on air now",c.status==200,r); wait(lambda: sum(y["title"]=="T174 news" for y in line())==2,40); check("the person was on air",sum(y["title"]=="T174 news" for y in line())==2,[y["title"] for y in line()[:5]])
c.put(f"{N}/news/{a['id']}",{"text":"The old bridge is open again.","expires_at":None}); v=room()["casts"][0]; check("a news that was corrected takes the recording away",v["taken"]=="changed",v); r=c.get(f"{S}/newscasts/{k['id']}/listen"); check("it is not read from it",c.status==400,str(r)[:200])
r=send(v,news=f"{a['id']}@{a['updated_at']}"); check("nor recorded from an old page",c.status==400,r)
c.put(f"{S}/newscasts/{k['id']}",{"only_people":False}); w=c.get(f"{S}/newscasts/{k['id']}/listen"); check("the voice reads the new words",isinstance(w,bytes) and any("open again" in x for x in voices.said),voices.said[-4:])

print("== nothing to read, and who can")
for x in room()["news"]: c.delete(f"{N}/news/{x['id']}")
r=c.post(f"{S}/newscasts/{k['id']}/play"); check("without news nothing goes on air",c.status==400,r)
x=C(); x.get(N); check("who is not signed in",x.status==401,x.status); c.put(f"{N}/news/999999",{"text":"x"}); check("one that is not there",c.status==404,c.status); c.delete(f"{S}/newscasts/{k['id']}"); check("deleted",c.status==200 and not c.get(S+"/newscasts"))
c.put(N+"/feeds",{"feeds":[]}); done()
