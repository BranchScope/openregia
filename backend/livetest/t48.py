"""The voice of 1.7.0: the automatic host between the tracks, and the news. Needs the container of the bots."""
from lib import *
import datetime, http.server, threading
c=admin(); S="/api/stations/demo"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def rows():
    r=c.get(S+"/queue"); return (r.get("items") if isinstance(r,dict) else r) or []
line=lambda: c.get(S+"/reports/timeline?jingles=1").get("rows",[])
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
wait(lambda: c.get(S+"/voices")["on"],40); check("the voice is on",c.get(S+"/voices")["on"])
V="it_IT-paola-medium"; base={"enabled":True,"voice":V,"speed":1,"every":2,"days":[],"start_time":0,"end_time":0,"before":True,"after":True,"requests":True,"station":True,"clock":True,"lines":["{time} Scriveteci, qui su {station}."],"over":3}

print("== what the host says")
says=lambda t=0,**k: c.get(S+"/host/words?host="+urllib.parse.quote(json.dumps({**base,**k}))+f"&turn={t}")
w=[says(t).get("text","") for t in range(8)]; [print("   ",x) for x in w]; check("always something, in the language of the voice",all(w) and all("{" not in x for x in w) and any("Avete" in x or "Abbiamo" in x for x in w),w); check("not always the same",len(set(w))>5,len(set(w)))
r=says(before=False,after=False,requests=False,station=False,clock=False,lines=[]); check("nothing to say",c.status==400,(c.status,r)); check("only the station",c.get(S)["name"] in says(before=False,after=False,clock=False,lines=[])["text"])
r=c.put(S,{"host":{**base,"voice":"nobody"}}); check("unknown voice",c.status==400,(c.status,r)); r=c.put(S,{"host":base}); check("saved",c.status==200 and c.get(S)["host"]["every"]==2,(c.status,r))
got=wait(lambda: next((x for x in rows() if x.get("host") or "speaker" in x["title"].lower() or "host" in x["title"].lower()),None),20); check("it takes its place among the tracks",got,[(x["title"]) for x in rows()]); check("and says why, in words",got and any(": 2" in l for l in got["log"]) and not any("_" in l for l in got["log"]),got and got["log"])

print("== on air")
r=c.post(S+"/host/play"); check("now",c.status==200,(c.status,r)); c.post(S+"/skip")
h=lambda: next((x for x in line() if x.get("host") or "host" in x["title"].lower()),None); x=wait(h,60,2); check("it talked",x,[y["title"] for y in line()[:6]]); print("  ",{k:x.get(k) for k in ("title","duration")} if x else "")
before=len([1 for y in line() if "host" in y["title"].lower()])
for _ in range(5): c.post(S+"/skip"); time.sleep(7)
n=len([1 for y in line() if "host" in y["title"].lower()]); check("again after two tracks, not after every one",before<n<=before+3,(before,n)); check("not on the public page",not any("host" in y["title"].lower() for y in C().get("/api/public/demo")["nowplaying"]["history"]))
c.put(S,{"host":{**base,"enabled":False}}); check("off",wait(lambda: not any("host" in x["title"].lower() and not x["sent"] for x in rows()),20),[x["title"] for x in rows()])

print("== the news")
now=datetime.datetime.now(datetime.timezone.utc).strftime("%a, %d %b %Y %H:%M:%S GMT"); hits=[]
FEED=("<?xml version='1.0' encoding='UTF-8'?><rss version='2.0'><channel><title>S</title>"+"".join(f"<item><title>{t}</title><description><![CDATA[<p>{d}</p>]]></description><pubDate>{now}</pubDate></item>" for t,d in (("Apre il nuovo ponte","Il ponte apre domani. Lo ha detto il sindaco."),("Piove su tutta la costa","Fino a sera."),("Terza","x"),("Quarta","y")))+"</channel></rss>").encode()
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(s):
        hits.append(s.path); s.send_response(200 if s.path!="/none" else 404); s.end_headers(); s.wfile.write(FEED if s.path=="/rss" else b"<html>nothing</html>")
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9148),H).serve_forever,daemon=True).start(); U="http://openregia-ci-tool:9148"
r=c.get(S+"/feed?url="+urllib.parse.quote(U+"/rss")); check("the headlines of a site",c.status==200 and len(r)>=3,(c.status,r))
for u in ("/none","/page"): c.get(S+"/feed?url="+urllib.parse.quote(U+u)); check("not a feed: "+u,c.status==400,c.status)
c.get(S+"/feed?url="+urllib.parse.quote("http://127.0.0.1:7999/x")); check("nor inside the server",c.status==400,c.status)
songs=[m for d in ("","Demo") for m in c.get(S+"/media?per_page=100&dir="+d)["files"] if m["length"]>5]
N={"name":"News","minute":(datetime.datetime.now().minute+30)%60,"voice":V,"text":"Le notizie di {station}. {news} Buon ascolto.","news_count":2,"news_more":True,"speed":1}
r=c.post(S+"/announcements",N); check("without a site",c.status==400,(c.status,r)); a=c.post(S+"/announcements",{**N,"feeds":[U+"/rss",U+"/rss"],"intro_id":songs[0]["id"],"bed_id":songs[1]["id"]}); check("added",c.status==201 and len(a["feeds"])==1,(c.status,a))
w=c.get(S+"/announcements/now")[str(a["id"])]; print("  ",w); check("what it would say","ponte" in w and "Piove" in w and "Terza" not in w and "sindaco" in w and "<" not in w,w); check("the site is not asked every time",sum(h_=="/rss" for h_ in hits)<=2,hits)
b=c.req("POST",S+"/announcements/listen",{**N,"feeds":[U+"/rss"],"intro_id":songs[0]["id"],"bed_id":songs[1]["id"]}); check("heard before it goes on air",c.status==200 and isinstance(b,bytes) and len(b)>50000,(c.status,str(b)[:200]))
r=c.post(f"{S}/announcements/{a['id']}/play"); check("on air",c.status==200 and wait(lambda: any(x["title"]=="News" for x in line()),30),(c.status,r)); x=next((x for x in line() if x["title"]=="News"),{}); print("  ",{k:x.get(k) for k in("title","duration")})
c.delete(f"{S}/announcements/{a['id']}")

print("== the weekly chart, presented")
c.put(S,{"chart":{"enabled":True,"air":False,"size":3,"voice":V,"day":1,"time":0}}); r=c.post(S+"/chart/air"); check("asked",c.status==200,(c.status,r))
q=wait(lambda: [x for x in rows() if x["block"].startswith("chart-")],60) or []; print("  ",[(x["title"],(x["says"] or {}).get("text")) for x in q]); W=c.get(S+"/chart")["weeks"][0]["rows"]
check("a few words, then the track, down to the first",len(q)>=2*len(W)-1 and [bool(x["says"]) for x in q[-2*len(W):]]==[True,False]*len(W) and q[-1]["title"]==W[0]["title"] and W[0]["title"] in q[-2]["says"]["text"] and "numero uno" in q[-2]["says"]["text"],q)
c.post(S+"/skip"); check("the voice goes on air",wait(lambda: any(x["title"].startswith(q[0]["title"].split(",")[0]) for x in line()[:4]),40),[x["title"] for x in line()[:4]]); c.put(S,{"chart":{"enabled":False}}); done()
