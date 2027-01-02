"""The notifications of who manages a station, on their phones and computers: who is told what, where they lead, and when they stop."""
from lib import *
import http.server, threading
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.kdf.hkdf import HKDF
from websockets.sync.client import connect
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; D="/api/me/devices"; W=f"ws://{HOST}:8080"; PW2="sample-T189-2027"
b64=lambda b: base64.urlsafe_b64encode(b).decode().rstrip("=")
def wait(f,t=15,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for u in c.get("/api/users"):
        if u["email"].startswith("t189"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T189"): c.delete(f"/api/roles/{r['id']}")
    for x in c.get(D)["devices"]: c.delete(f"{D}/{x['id']}")
clean(); st=c.get(S); sid=st["id"]; uid=st["uuid"]; c.put(D+"/choice",{"off":[],"silent":[]})
c.put(S,{"enable_public_page":True,"enable_requests":True,"enable_messages":True,"request_delay":0,"request_threshold":0})
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"],60)

# the browsers: their keys, and the service that receives for them
PRIV=ec.generate_private_key(ec.SECP256R1()); PUB=PRIV.public_key().public_bytes(serialization.Encoding.X962,serialization.PublicFormat.UncompressedPoint); AUTH=os.urandom(16)
got=[]; answer={}
def opened(b):
    salt,pub,ct=b[:16],b[21:86],b[86:]; k=lambda s,i,info,n: HKDF(hashes.SHA256(),n,s,info).derive(i)
    ikm=k(AUTH,PRIV.exchange(ec.ECDH(),ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(),pub)),b"WebPush: info\0"+PUB+pub,32)
    return json.loads(AESGCM(k(salt,ikm,b"Content-Encoding: aes128gcm\0",16)).decrypt(k(salt,ikm,b"Content-Encoding: nonce\0",12),ct,None).rstrip(b"\0")[:-1])
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s):
        n=s.path[1:]; a=answer.get(n,201); b=s.rfile.read(int(s.headers["Content-Length"]))
        if a==201: got.append((n,opened(b)))
        s.send_response(a); s.end_headers()
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9101),H).serve_forever,daemon=True).start()
sub=lambda n: {"endpoint":"http://openregia-ci-tool:9101/"+n,"keys":{"p256dh":b64(PUB),"auth":b64(AUTH)}}
of=lambda n,word="": [m for x,m in list(got) if x==n and word in m["body"]]
def person(name,actions):
    r=c.post("/api/roles",{"name":"T189 "+name,"stations":[{"station_id":sid,"actions":actions}]})
    u=c.post("/api/users",{"name":name,"email":f"t189-{name.lower()}@example.test","password":PW2,"role_ids":[r["id"]]})
    v=C(); v.post("/api/auth/login",{"email":f"t189-{name.lower()}@example.test","password":PW2}); check(f"{name} signs in",v.status==200,v.status); return v,u["id"],r["id"]
ann,annid,annrole=person("Ann",["studio","broadcast"]); ben,benid,_=person("Ben",["reports"])

print("== a device")
C().get(D); v=C(); v.get(D); check("only for who signs in",v.status==401,v.status)
x=ann.get(D); check("nothing to begin with",x["devices"]==[] and x["off"]==[] and len(x["key"])>80,x); check("only what they may manage",x["kinds"]==["air","guests","requests","messages","station","team"],x["kinds"])
check("who sees the numbers sees others",ben.get(D)["kinds"]==["station","team","numbers"],ben.get(D)["kinds"]); check("the administrator has them all",len(c.get(D)["kinds"])==9)
ann.post(D,{**sub("x"),"endpoint":"https://evil.example/x"}); check("not to any address",ann.status==400,ann.status)
k=c.post("/api/me/keys",{"comment":"t189"}); v=C(); v.req("POST",D,sub("key"),headers={"Authorization":"Bearer "+str(k.get("key") or k.get("token") or "")}); check("not with a key of the API",v.status in (401,403),v.status)
for q in c.get("/api/me/keys"):
    if q["comment"]=="t189": c.delete("/api/me/keys/"+q["id"])
a=ann.post(D,sub("ann")); check("added, and it is this one",a["here"] and a["rang_at"] is None,a); ann.post(D,sub("ann")); check("twice is once",len(ann.get(D)["devices"])==1)
b=ben.post(D,sub("ben")); ben.post(f"{D}/{a['id']}/try"); check("not the devices of somebody else",ben.status==404,ben.status); ben.delete(f"{D}/{a['id']}"); check("   nor to take away",len(ann.get(D)["devices"])==1)
ann.post(f"{D}/{a['id']}/try"); m=wait(lambda: of("ann")); check("one to try",ann.status==200 and m and m[0]["url"]=="/account/notifications" and m[0]["again"],(ann.status,m)); check("it says when the last one arrived",ann.get(D)["devices"][0]["rang_at"]); got.clear()

print("== requests, messages, guests")
v=C(); songs=v.get(P+"/requests")["rows"]
def ask(i,name): w=C(); w.req("POST",P+"/requests",{"id":songs[i]["id"],"name":name,"message":"for my sister"}); return w.status
for r in c.get(S+"/reports/requests"): c.delete(f"{S}/reports/requests/{r['id']}")
if songs:
    ask(0,"Ada"); m=wait(lambda: of("ann","Ada")); check("a request rings, with the dedication",m and m[0]["title"]==st["name"] and "for my sister" in m[0]["body"] and m[0]["url"]==f"/station/{uid}/inbox",(m,got)); check("not for who may not decide",not of("ben"),of("ben"))
    for r in c.get(S+"/reports/requests"): c.delete(f"{S}/reports/requests/{r['id']}")
v.post(P+"/messages",{"name":"Leo","text":"hello from the sea"}); m=wait(lambda: of("ann","hello from the sea")); check("a message too",m and "Leo" in m[0]["body"],(v.status,got[-2:]))
class Line:
    def __init__(s,path,who=None,**hello):
        h={"Cookie":who.ck} if who and isinstance(who.ck,str) else {}
        s.got=[]; s.k=connect(W+path,origin=f"http://{HOST}:8080",max_size=None,additional_headers=h).__enter__(); s.k.send(json.dumps({"type":"hello",**hello})); threading.Thread(target=s.hear,daemon=True).start()
    def hear(s):
        try:
            for m in s.k:
                if isinstance(m,str): s.got.append(json.loads(m))
        except Exception: pass
    def wait(s,kind,t=6): return wait(lambda: next((x for x in s.got if x["type"]==kind),None),t,.05)
for x in c.get(S+"/streamers"):
    if x["username"]=="tester189": c.delete(f"{S}/streamers/{x['id']}")
c.put(S,{"enable_streamers":True}); dj=c.post(S+"/streamers",{"username":"tester189","password":"secret999","display_name":"Nina","is_active":True})
h=Line(P+"/studio/room",user="tester189",password="secret999",on=True); T=h.wait("room")["token"]; g=Line(P+"/guest",token=T,name="Early"); g.wait("in"); time.sleep(2); check("with the host there nobody is told",not of("ann","Early"),of("ann")); g.k.close()
h.k.close(); time.sleep(1); g=Line(P+"/guest",token=T,name="Marco"); i=g.wait("in"); m=wait(lambda: of("ann","Marco"),20); check("a guest who waits rings",i and m and m[0]["url"]==f"/station/{uid}/studio",(i,m,got[-2:])); g.k.close()

print("== what each one chooses")
ann.put(D+"/choice",{"off":["messages","nonsense"],"silent":[sid,99999]}); x=ann.get(D); check("kept, without what is not there",x["off"]==["messages"] and x["silent"]==[sid],x)
ann.put(D+"/choice",{"off":["messages"],"silent":[]}); time.sleep(31); n=len(of("ann")); C().post(P+"/messages",{"name":"Leo","text":"second hello"}); time.sleep(3); check("a kind that is off does not ring",len(of("ann"))==n,of("ann")[n:]); ann.put(D+"/choice",{"off":[],"silent":[]})

print("== off the air and back")
c.post(S+"/restart"); time.sleep(4); wait(lambda: c.get(S+"/overview")["status"]["running"],60); time.sleep(22); check("starting again is not news",not [m for m in of("ann") if "📴" in m["body"]],of("ann")[-1:])
c.post(S+"/stop"); m=wait(lambda: of("ann","📴"),35); check("a station that stops is",m and m[0]["alarm"] and m[0]["url"]==f"/station/{uid}",m); c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"],60); m=wait(lambda: of("ann","✅"),80); check("and when it is back",m and m[0]["tag"]==of("ann","📴")[0]["tag"],m)

print("== when they stop")
c.put(f"/api/roles/{annrole}",{"name":"T189 Ann","stations":[{"station_id":sid,"actions":["reports"]}]}); time.sleep(1); got.clear(); C().post(P+"/messages",{"name":"Leo","text":"third hello"}); time.sleep(4); check("without the permission nothing arrives",not of("ann"),of("ann"))
c.put(f"/api/roles/{annrole}",{"name":"T189 Ann","stations":[{"station_id":sid,"actions":["studio"]}]}); answer["ann"]=410; time.sleep(30); C().post(P+"/messages",{"name":"Leo","text":"fourth hello"}); check("a browser that is gone is taken away",wait(lambda: ann.get(D)["devices"]==[],20),ann.get(D)["devices"]); answer.clear()
ann.post(D,sub("ann")); two=C(); two.post("/api/auth/login",{"email":"t189-ann@example.test","password":PW2}); two.post(D,sub("ann2")); check("two devices",len(ann.get(D)["devices"])==2)
two.post("/api/auth/logout"); check("who signs out gets nothing there",[x["here"] for x in ann.get(D)["devices"]]==[True],ann.get(D)["devices"])
two.post("/api/auth/login",{"email":"t189-ann@example.test","password":PW2}); two.post(D,sub("ann2")); ann.post("/api/me/password",{"current":PW2,"password":PW2+"x"}); check("a new password leaves only this one",ann.status==200 and [x["here"] for x in ann.get(D)["devices"]]==[True],ann.get(D)["devices"])
ben.post(D,sub("ann")); check("a phone that changes hands",ann.get(D)["devices"]==[] and len(ben.get(D)["devices"])==2)
c.delete(f"/api/users/{benid}"); q=Pg()("SELECT count(*) FROM devices WHERE user_id="+str(benid)); check("with the account they go too",q==[["0"]],q)

print("== the panel as an app")
m=C().get("/api/manifest.webmanifest"); check("it can be installed",m["display"]=="standalone" and m["start_url"]=="/stations" and len(m["icons"])==2,m)
for i in m["icons"]: v=C(); v.get(i["src"]); check("   "+i["sizes"],v.status==200 and "png" in (v.headers.get("Content-Type") or ""),v.status)
p=C().get("/login"); p=p.decode() if isinstance(p,bytes) else str(p); check("the page says so",'href="/api/manifest.webmanifest"' in p and "apple-touch-icon" in p); p=C().get("/demo"); p=p.decode() if isinstance(p,bytes) else str(p); check("the public page keeps its own","/api/public/demo/manifest.webmanifest" in p and "/api/manifest.webmanifest" not in p)
for x in c.get(S+"/streamers"):
    if x["username"]=="tester189": c.delete(f"{S}/streamers/{x['id']}")
clean(); done()
