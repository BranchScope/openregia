"""Who may only look at a station, or has nothing to do with it: every address that answers, and the secrets that must not be in there."""
from lib import *
import http.client, re, threading
c=admin(); S="/api/stations/demo"; was=c.get(S); sid=was["id"]; PWD="sample-T81-2026"; X="Sekret81"; ME="openregia-ci-tool"
def clean():
    for u in c.get("/api/users"):
        if u["email"].startswith("t81-"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("t81"): c.delete(f"/api/roles/{r['id']}")
    for p,k in (("webhooks","name"),("lives","name"),("relays","display_name"),("mounts","name"),("playlists","name"),("streamers","username"),("rundowns","name"),("quizzes","prize")):
        for x in c.get(f"{S}/{p}"):
            if str(x[k]).startswith("t81"): c.delete(f"{S}/{p}/{x['id']}")
def person(name,*acts):
    ro=c.post("/api/roles",{"name":"t81 "+name,"stations":[{"station_id":sid,"actions":list(acts)}] if acts else []}); c.post("/api/users",{"name":name,"email":f"t81-{name}@example.test","password":PWD,"role_ids":[ro["id"]]})
    m=C(); m.post("/api/auth/login",{"email":f"t81-{name}@example.test","password":PWD}); check(name+" signs in",m.status==200,m.status); return m
def make(path,body):
    r=c.post(S+"/"+path,body); check("made: "+path,c.status in (200,201),(c.status,r)); return r
clean()
c.put(S,{"enable_messages":True,"broadcast":{"stereo_tool_key":X+"stereo","custom_bottom":"# "+X+"code"}})
make("webhooks",{"name":"t81 discord","type":"discord","is_enabled":False,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9/{X}hook","message":"x"}})
make("webhooks",{"name":"t81 mail","type":"email","is_enabled":False,"triggers":["song_changed"],"config":{"to":X+"to@example.test","subject":"x","message":"x"}})
make("lives",{"name":"t81","platform":"custom","address":f"rtmp://{ME}:1946/live","key":X+"live","is_enabled":False})
make("relays",{"display_name":"t81","type":"icecast","url":f"http://{ME}:9/","mount":"/x","admin_password":X+"relay","enable_autodj":True,"source_host":ME,"source_port":9,"source_password":X+"source\"q"})
make("mounts",{"name":"t81","format":"mp3","bitrate":64,"relay_url":f"http://user:{X}mount@{ME}:9/live","is_visible":False})
make("playlists",{"name":"t81","source":"remote","remote_url":f"http://user:{X}list@{ME}:9/live","remote_type":"stream","is_enabled":False})
make("streamers",{"username":"t81","password":X+"dj","display_name":"T81"})
ru=make("rundowns",{"name":"t81","items":[{"kind":"talk","title":"Hi","text":"Hello"}]})
q=make("quizzes",{"question":"Who?","prize":"t81","answers":[X+"answer"],"mode":"first","minutes":0,"contact":True}); c.post(f"{S}/quizzes/{q['id']}/open")
make("quizzes",{"question":"And who?","prize":"t81 next","answers":[X+"next"]})
v=C(); v.post("/api/public/demo/messages",{"name":"Anna","text":X+"message"}); r=v.post(f"/api/public/demo/quiz/{q['id']}",{"name":"Bea","text":X+"answer","contact":X+"contact"}); check("somebody won",r=={"won":True},r)

paths=c.get("/api/openapi.json")["paths"]; ids={}
def real(p):
    """The same address, with things that exist in place of the names."""
    p=p.replace("{station}","demo")
    while (m:=re.search(r"\{(\w+)\}",p)):
        base=p[:m.start()].rstrip("/")
        if base not in ids:
            l=c.get(base) if base.startswith(S) else []
            if isinstance(l,dict): l=next((x for x in l.values() if isinstance(x,list) and x),[])
            ids[base]=[x["id"] for x in l if isinstance(x,dict) and x.get("id")] if isinstance(l,list) else []
        p=p[:m.start()]+str(ids[base][-1] if ids[base] else 1)+p[m.end():]
    return p
def sweep(m):
    for p,ops in sorted(paths.items()):
        if not p.startswith("/api/") or "get" not in ops: continue
        need=ops["get"]["description"][8:]; u=real(p); k=http.client.HTTPConnection(HOST,8080,timeout=10); b=b""
        if need=="public": continue
        k.request("GET",u,headers={"Cookie":m.ck}); r=k.getresponse()
        if "event-stream" not in r.headers.get("Content-Type",""):
            b=r.read()
        k.close(); yield u,need,r.status,b.decode("latin1")
def secrets(m): # what each address gives away
    seen={}
    for u,need,s,b in sweep(m):
        for x in re.findall(X+r"\w+",b): seen.setdefault(x,set()).add(u)
    return seen
print("== who may only look")
m=person("looks","view"); all_=list(sweep(m)); may=("station:view","user")
bad=[(u,need,s) for u,need,s,_ in all_ if need not in may and s not in (401,403)]; check(f"{len(all_)} addresses, only those to look at answer",len(all_)>100 and not bad,bad)
bad=[(u,s,b[:200]) for u,_,s,b in all_ if s>=500]; check("none breaks",not bad,bad)
seen=secrets(m); seen.pop(X+"answer",0); check("no secret in there" # the answer of a quiz that is over is on the page too
     ,not seen,seen)
check("nor the link of the prompter",not any(x["key"] for x in m.get(S+"/rundowns")) and ru["key"] not in json.dumps(m.get(f"{S}/rundowns/{ru['id']}")))
l=m.get(S+"/mounts"); check("the address of a stream, without who opens it",any(x["relay_url"]==f"http://{ME}:9/live" for x in l),l)
def told(m,do):
    k=http.client.HTTPConnection(HOST,8080,timeout=3); k.request("GET",S+"/events",headers={"Cookie":m.ck}); r=k.getresponse(); threading.Timer(.5,do).start(); b=b""; e=time.time()+4
    try:
        while time.time()<e: b+=r.read1(65536)
    except OSError: pass
    k.close(); return b.decode()
def news(): C().post("/api/public/demo/messages",{"name":"Anna","text":X+"news"}); c.post(f"{S}/rundowns/{ru['id']}/go",{"index":0})
b=told(m,news); check("the news say that there is a message, not what it says","event: message\n" in b and "event: rundown\n" in b and X not in b and ru["key"] not in b,b[-600:])
w=person("studio","studio"); b=told(w,news); check("the studio reads it at once",X+"news" in b,b[-600:])
def closed(m,kinds):
    """Every address that changes something, asked by who may not: it answers no before looking at anything."""
    for p,ops in sorted(paths.items()):
        for how in ("post","put","delete"):
            if how in ops and p.startswith("/api/") and (need:=ops[how]["description"][8:]).startswith(kinds):
                m.req(how.upper(),re.sub(r"\{\w+\}","1",p.replace("{station}","demo")),{}); yield p,how,need,m.status
l=list(closed(m,("station:","global:","super"))); bad=[x for x in l if x[2]!="station:view" and x[3]!=403]; check(f"{len(l)} addresses that change things, all closed",len(l)>150 and not bad,bad); print("   open to who looks:",[x for x in l if x[2]=="station:view"])
print("== who can change things sees them")
w=person("works","view","webhooks","studio","mounts","playlists"); seen=secrets(w); check("integrations, streams, playlists and answers",all(X+x in seen for x in ("hook","to","mount","list","next","contact","message")),seen); check("never a password",not any(X+x in seen for x in ("live","relay","source","dj","stereo")),seen)
print("== another station, and nobody")
m=person("other"); bad=[(u,need,s) for u,need,s,_ in sweep(m) if need!="user" and s not in (401,403,404)]; check("nothing for who has no station",not bad,bad)
m=C(); m.ck="x=1"; bad=[(u,need,s) for u,need,s,_ in sweep(m) if s!=401]; check("nothing for who did not sign in",not bad,bad)
l=list(closed(m,("station:","global:","super","user"))); bad=[x for x in l if x[3]!=401]; check("nor can they change anything",not bad,bad)
print("== the configuration of the audio engine")
c.post(S+"/restart"); time.sleep(3); t=c.get(S+"/config")["text"]; check("without the passwords of the other servers","relay_" in t and X+"source" not in t,re.findall(r".*relay_.*",t)[:1])
c.post(f"{S}/quizzes/{q['id']}/close")
for x in c.get(S+"/messages")["rows"]:
    if X in x["text"]: c.delete(f"{S}/messages/{x['id']}")
clean(); c.put(S,{"enable_messages":was["enable_messages"],"broadcast":{"stereo_tool_key":was["broadcast"]["stereo_tool_key"],"custom_bottom":was["broadcast"]["custom_bottom"]}}); c.post(S+"/restart")
done()
