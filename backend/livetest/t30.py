"""Wrong requests to every address of the API: each one must get a clear answer, never an internal error."""
import re
from lib import *

c=admin(); paths=c.get("/api/openapi.json")["paths"]
here={x["id"] for x in c.get("/api/stations")}; N=c.post("/api/stations",{"name":"T30 wrong requests"})["short_name"]
# These would lock out the test, stop the program, or talk to other servers.
SKIP=re.compile(r"/auth/|/setup|/me\b|standby|restore|/system/(restart|update)|/users/\{|/roles/\{|/events|/listen/|stream|/logout")
BODIES=[None,[],"x",7,{"name":7},{"name":None},{"id":-1,"name":"x"*70000},{"name":"\u0000","text":["a"],"days":"no","start_time":"25:99","minutes":{},"ids":["x"],"url":":::"},{"ids":[1<<62],"limit":-5,"from":"tomorrow","to":[]}]
bad=[]; n=0
def go(m,p,b,raw=None):
    global n; n+=1
    try: r=c.req(m,p,b) if raw is None else c.req(m,p,raw=raw)
    except Exception as e: bad.append((m,p,str(b)[:60],repr(e)[:120])); return
    if c.status>=500 and c.status not in (501,502,503,504): bad.append((m,p,str(b)[:60],c.status,str(r)[:160]))
check("a created row is described too, not only the plain answer",c.req("POST","/api/stations/"+N+"/streamers",{"username":"t30","password":"t30-secret-1"}) and c.status==201 and "2XX" in paths["/api/stations/{station}/streamers"]["post"]["responses"],(c.status,paths["/api/stations/{station}/streamers"]["post"]["responses"]))
print("== every address")
for p,ms in sorted(paths.items()):
    if SKIP.search(p): continue
    base=p.replace("{station}",N)
    for i in ("999999","x","-1","1%00"):
        q=re.sub(r"\{[^}]+\}",i,base)
        for m in ms:
            if m=="get":
                for tail in ("","?limit=-1&offset=-5&from=x&to=y&q=%25%27&id=abc&days=1e9&lat=nan","?limit=99999999999999999999&format=../../x&from=2026-13-45"): go("GET",q+tail,None)
            elif m=="delete": go("DELETE",q,None)
            else:
                for b in BODIES: go(m.upper(),q,b)
                go(m.upper(),q,None,b"{not json"); go(m.upper(),q,None,b"\xff\xfe\x00")
        if q==base: break
check("no internal errors",not bad,"")
for x in bad[:60]: print("    ",*x)
print("== every setting, with the wrong kind of value")
S=f"/api/stations/{N}"; before=len(bad)
WRONG=[None,-1,1<<40,1.5,"","x"*5000,"\u0000",True,[],{},[None],["x",-1],{"a":{"b":[]}}]
def twist(path,good):
    def walk(o,where):
        if isinstance(o,dict):
            for k,v in o.items(): yield where+[k]; yield from walk(v,where+[k])
    for where in list(walk(good,[])):
        for w in WRONG:
            b=json.loads(json.dumps(good)); t=b
            for k in where[:-1]: t=t[k]
            t[where[-1]]=w; go("PUT",path,b)
        c.put(path,good)
me=c.get(S); twist(S,{k:v for k,v in me.items() if k not in ("id","uuid","short_name","storage","media_storage_id","recordings_storage_id","podcasts_storage_id")})
for kind,new in (("playlists",{"name":"P"}),("streamers",{"username":"tt","password":"secret999"}),("mounts",{"name":"m","path":"/z.mp3","format":"mp3","bitrate":128}),("webhooks",{"name":"w","type":"generic","config":{"webhook_url":"http://127.0.0.1:9/"}}),("shows",{"name":"S"}),("campaigns",{"name":"C"}),("podcasts",{"title":"P"}),("relays",{"name":"r","host":"127.0.0.1"})):
    r=c.post(f"{S}/{kind}",new)
    if c.status>=300: print("   ",kind,c.status,str(r)[:120]); continue
    good=c.get(f"{S}/{kind}/{r['id']}"); good=good if c.status==200 and isinstance(good,dict) else r
    twist(f"{S}/{kind}/{r['id']}",good)
check("no internal errors",len(bad)==before,"")
for x in bad[before:before+60]: print("    ",*x)
print("   ",n,"requests")
check("still alive",c.get("/api/status") and c.status==200); check("the station still answers",c.get(S)["name"] is not None and c.status==200,c.status)
for x in c.get("/api/stations"):
    if x["id"] not in here: c.delete(f"/api/stations/{x['id']}?files=1&confirm={x['short_name']}")
done()
