"""A spare domain: the same server answers at both, each with its certificate; lists, podcasts and the page say both addresses, and one can sign
in at either. The two domains are the names of this container in its network, and the authority that gives the certificates is played here."""
from lib import *
import http.server, re, threading, uuid
c=admin(); NAME="t166"; P=f"/api/public/{NAME}"; was=c.get("/api/settings")
NET=socket.gethostbyaddr(socket.gethostbyname(HOST))[0].split(".",1)[1]; A,B="openregia-ci-tool."+NET,socket.gethostname()+"."+NET; asked=[]
def wait(f,t=30,every=.5):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
class Door(socketserver.BaseRequestHandler): # what nginx does on port 80
    def handle(s):
        o=socket.create_connection((HOST,8080)); s.request.settimeout(60); o.settimeout(60)
        def go(a,b):
            try:
                while x:=a.recv(65536): b.sendall(x)
                b.shutdown(socket.SHUT_WR)
            except OSError: pass
        t=threading.Thread(target=go,args=(s.request,o),daemon=True); t.start(); go(o,s.request)
class Authority(http.server.BaseHTTPRequestHandler): # ACME (RFC 8555), without looking at the signatures
    orders=[]; U="http://openregia-ci-tool:9164"
    def log_message(s,*a): pass
    def say(s,code,j=None,where="",raw=None):
        b=raw or json.dumps(j or {}).encode(); s.send_response(code); s.send_header("Replay-Nonce",uuid.uuid4().hex); s.send_header("Content-Type","application/json"); s.send_header("Content-Length",str(len(b)))
        if where: s.send_header("Location",s.U+where)
        s.end_headers(); s.command=="HEAD" or s.wfile.write(b)
    def do_HEAD(s): s.say(200)
    def do_GET(s): s.say(200,{k:f"{s.U}/{k}" for k in ("newNonce","newAccount","newOrder","revokeCert","keyChange")})
    def order(s,n): o=s.orders[n]; return {"status":"valid" if o.get("cert") else "ready" if o["ok"] else "pending","identifiers":[{"type":"dns","value":o["d"]}],"authorizations":[f"{s.U}/authz/{n}"],"finalize":f"{s.U}/finalize/{n}",**({"certificate":f"{s.U}/cert/{n}"} if o.get("cert") else {})}
    def do_POST(s):
        un=lambda x: base64.urlsafe_b64decode(x+"="*(-len(x)%4)); body=json.loads(s.rfile.read(int(s.headers["Content-Length"]))); body=json.loads(un(body["payload"]) or b"{}"); _,what,*n=s.path.split("/"); n=int(n[0]) if n else 0
        if what=="newAccount": return s.say(201,{"status":"valid"},"/account/1")
        if what=="newOrder": s.orders.append({"d":body["identifiers"][0]["value"],"ok":False,"token":uuid.uuid4().hex}); n=len(s.orders)-1; return s.say(201,s.order(n),f"/order/{n}")
        if what not in ("order","authz","challenge","finalize","cert"): return s.say(200)
        o=s.orders[n]; ch=lambda: {"type":"http-01","url":f"{s.U}/challenge/{n}","token":o["token"],"status":"valid" if o["ok"] else "pending"}
        if what=="challenge": # the real one does the same: it goes and looks there
            k=http.client.HTTPConnection(o["d"],80,timeout=10); k.request("GET","/.well-known/acme-challenge/"+o["token"]); o["ok"]=k.getresponse().read().decode().startswith(o["token"]+"."); asked.append((o["d"],o["ok"])); return s.say(200,ch())
        if what=="authz": return s.say(200,{"status":"valid" if o["ok"] else "pending","identifier":{"type":"dns","value":o["d"]},"challenges":[ch()]})
        if what=="finalize":
            r=subprocess.run(["openssl","x509","-req","-inform","DER","-CA","/tmp/t166ca.pem","-CAkey","/tmp/t166ca.key","-days","90","-copy_extensions","copy"],input=un(body["csr"]),capture_output=True); o["cert"]=r.stdout; r.stdout or print("     openssl:",r.stderr)
        return s.say(200,raw=o["cert"]) if what=="cert" else s.say(200,s.order(n),f"/order/{n}")
subprocess.run(["openssl","req","-x509","-newkey","ec","-pkeyopt","ec_paramgen_curve:prime256v1","-nodes","-keyout","/tmp/t166ca.key","-out","/tmp/t166ca.pem","-days","3650","-subj","/CN=t166"],check=True,capture_output=True)
socketserver.ThreadingTCPServer.allow_reuse_address=True; socketserver.ThreadingTCPServer.daemon_threads=True
for port,who in ((80,Door),(9164,Authority)): threading.Thread(target=socketserver.ThreadingTCPServer(("",port),who).serve_forever,daemon=True).start()
def at(host,p,secure=True,m="GET",body=None,**h): # as if it came through nginx from one of the domains
    x=http.client.HTTPConnection(HOST,8080,timeout=20); x.request(m,p,json.dumps(body) if body else None,{"Host":host,"X-Forwarded-Proto":"https" if secure else "http",**h}); r=x.getresponse(); return r.status,dict(r.getheaders()),r.read().decode(errors="replace")
put=lambda **k: c.put("/api/settings",{**{x:was[x] for x in ("base_url","https_domain","spare_domain","force_https","trust_proxy")},**k})
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); st=c.post("/api/stations",{"name":NAME}); S=f"/api/stations/{st['id']}"; c.put(S,{"enable_public_page":True,"enable_hls":True},want=200)
m=c.get(S+"/mounts")[0]["name"]; files=lambda host,x: re.findall(r"https?://\S+",at(host,f"/listen/{NAME}/{m}.{x}")[2])
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","sine=500:d=5","/tmp/t166.mp3"],check=True)

print("== one address"); put(trust_proxy=True,base_url="https://"+A,https_domain="",spare_domain=""); check("one address",c.status==200,c.status)
pod=c.post(S+"/podcasts",{"title":"T166 talks","language":"en"}); b=open("/tmp/t166.mp3","rb").read(); E=f"{S}/podcasts/{pod['id']}/episodes"; e=c.post(E,{"title":"One"})["id"]; c.req("POST",f"{E}/{e}/audio?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"one.mp3"}),raw=b,want=200)
feed=lambda host: at(host,f"/{NAME}/podcast/{pod['id']}/feed")[2]
check("the page says nothing",c.get(P).get("addresses") is None); check("the lists have one",files(A,"m3u")==[f"https://{A}/listen/{NAME}/{m}"],files(A,"m3u")); check("and the feed too",wait(lambda: "<item>" in feed(A)) and "alternateEnclosure" not in feed(A),feed(A)[-400:]); check("a name nobody chose changes nothing",files(B,"m3u")==files(A,"m3u"))

print("== what is refused")
for bad,why in (({"spare_domain":"https://"+B},"an address instead of a domain"),({"spare_domain":A},"the same as the first"),({"spare_domain":B,"base_url":"","https_domain":""},"without a first one"),({"spare_domain":"127.0.0.1"},"a number")):
    put(**{"trust_proxy":True,"base_url":"https://"+A,**bad}); check("refused: "+why,c.status==400,c.status)

print("== two addresses"); r=put(trust_proxy=True,base_url="https://"+A,https_domain=A,spare_domain=" "+B.upper()+" ",force_https=True); check("saved as it is written",c.status==200 and c.get("/api/settings")["spare_domain"]==B,c.status)
check("until the certificate comes nobody is sent there",c.get("/api/settings")["spare_cert"] or c.get(P).get("addresses") is None)
s=wait(lambda: (lambda x: x if all(x[k] and x[k]["expires"] and not x[k]["error"] for k in ("cert","spare_cert")) else None)(c.get("/api/settings")),90) or c.get("/api/settings")
check("a certificate for both",s["cert"] and s["spare_cert"] and s["cert"]["domain"]==A and s["spare_cert"]["domain"]==B and s["cert"]["expires"] and s["spare_cert"]["expires"],(s["cert"],s["spare_cert"])); check("each was asked for at its own address",all(x[1] for x in asked),asked); print("     asked now for",len(asked))
check("the page knows both",c.get(P)["addresses"]==["https://"+A,"https://"+B],c.get(P).get("addresses"))
for x in ("m3u","pls"): check(f".{x} has both, the first one first",files(A,x)==[f"https://{d}/listen/{NAME}/{m}" for d in (A,B)],files(A,x)); check(f".{x} taken from the spare one begins from there",files(B,x)==[f"https://{d}/listen/{NAME}/{m}" for d in (B,A)],files(B,x))
r=at(B,f"/{NAME}?x=1",secure=False); check("the spare one goes to HTTPS on itself",r[0]==308 and r[1]["Location"]==f"https://{B}/{NAME}?x=1",r[:2]); check("and remembers it","max-age=2592000" in at(B,f"/{NAME}")[1].get("Strict-Transport-Security",""))
f,g=feed(A),feed(B); src=lambda t: re.findall(r'podcast:source uri="(https://[^/]+)',t); check("the feed says where else the sound is",src(f)==["https://"+A,"https://"+B],src(f)); check("from the spare one every address is there",src(g)==["https://"+B,"https://"+A] and f'enclosure url="https://{B}/' in g and f"https://{B}/{NAME}/podcast/" in g,g[:600]); gid=lambda t: re.findall(r"<guid[^>]*>([^<]+)",t); check("and it is the same podcast",gid(f)==gid(g) and gid(f),gid(f))
r=at(A,P,m="OPTIONS",Origin="https://"+A,**{"Access-Control-Request-Method":"GET","Access-Control-Request-Headers":"x-openregia,x-language"}); h=r[1]; check("a page of one may ask the other",r[0]==204 and h["Access-Control-Allow-Origin"]=="*" and "x-language" in h["Access-Control-Allow-Headers"].lower(),h)
own={"X-OpenRegia":"1","Content-Type":"application/json","Origin":"https://"+B}; r=at(B,"/api/auth/login",m="POST",body={"email":"admin@example.test","password":PW},**own); k=(r[1].get("Set-Cookie") or "").split(";")[0]; check("one can sign in at the spare one",r[0]==200 and k,r[0]); r=at(B,S,m="PUT",body={"description":"from the spare one"},Cookie=k,**own); check("and work there",r[0]==200 and c.get(S)["description"]=="from the spare one",r[0])
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); put(); check("as it was",c.status==200 and c.get("/api/settings")["spare_domain"]==was["spare_domain"],c.status); done()
