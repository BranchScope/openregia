"""What only 2.0 has, one part at a time: new.py keys|ways"""
from lib import *
c=admin(); S="/api/stations/demo"; part=sys.argv[1]
def key(limits=None,end=None,**more):
    k=c.post("/api/me/keys",{"comment":"a program","limits":limits,"expires_at":end,**more}); return c.status,k
def ask(k,method,path,body=None,whole=False):
    o=C(); r=o.req(method,path,body,headers={"X-API-Key":k}); return (o.status,r) if whole else o.status
if part=="keys":
    full=key()[1]["secret"]; check("a key without limits does what its owner does",ask(full,"GET","/api/users")==200 and ask(full,"PUT",S,{})!=403)
    look=key({"reads":True,"stations":[],"actions":["view","media"],"global":[]})[1]; k=look["secret"]
    check("one that looks at the music sees it",ask(k,"GET",S+"/media")==200,look); check("and the station",ask(k,"GET",S)==200)
    check("it does not change it",ask(k,"POST",S+"/media/folders",{"path":"x"})==403); check("nor sees the keys of the DJs, the people and the account",[ask(k,"GET",p) for p in (S+"/streamers/1/feed","/api/users","/api/me/keys","/api/audit")]==[403]*4,[ask(k,"GET",p) for p in (S+"/streamers/1/feed","/api/users","/api/me/keys","/api/audit")])
    check("nor makes other keys",ask(k,"POST","/api/me/keys",{"comment":"y"})==403); check("nor changes the password",ask(k,"POST","/api/me/password",{})==403)
    l=c.get("/api/stations"); me=l[0]["id"]
    away=key({"reads":False,"stations":[me+999],"actions":["view","playlists"],"global":[]})[1]["secret"]; check("one for another station does not enter here",ask(away,"GET",S)==403)
    here=key({"reads":False,"stations":[me],"actions":["view","playlists"],"global":[]})[1]["secret"]; check("one for this station works on its playlists, and only on them",ask(here,"GET",S+"/playlists")==200 and ask(here,"PUT",S+"/playlists/999999",{})==404 and ask(here,"POST",S+"/media/folders",{"path":"x"})==403)
    check("a key with nothing is not made",key({"reads":True,"stations":[],"actions":[],"global":[]})[0]==400); check("nor with what does not exist",key({"reads":True,"stations":[],"actions":["fly"],"global":[]})[0]==400); check("nor already over",key(None,"2020-01-01T00:00:00Z")[0]==400)
    t=time.strftime("%Y-%m-%dT%H:%M:%SZ",time.gmtime(time.time()+3)); short=key(None,t)[1]["secret"]; check("a key with an end works",ask(short,"GET","/api/users")==200); time.sleep(4)
    r=ask(short,"GET","/api/users",whole=True); check("and then no more",r[0]==401 and "expired" in json.dumps(r[1]),r)
    for x in c.get("/api/me/keys"): c.delete(f"/api/me/keys/{x['id']}")
    done()
elif part=="ways": # a make-believe service on this computer: it says whatever the test wants it to say
    import base64, hashlib, hmac, http.server, threading
    b64=lambda b: base64.urlsafe_b64encode(b if isinstance(b,bytes) else json.dumps(b).encode()).decode().rstrip("=")
    subprocess.run(["openssl","genrsa","-out","/tmp/way.pem","2048"],check=True,capture_output=True)
    n=int(subprocess.run(["openssl","rsa","-in","/tmp/way.pem","-modulus","-noout"],check=True,capture_output=True,text=True).stdout.split("=")[1],16)
    sign=lambda what: subprocess.run(["openssl","dgst","-sha256","-sign","/tmp/way.pem"],input=what,check=True,capture_output=True).stdout
    me="http://openregia-ci-tool:9500/realms/radio"; now_=dict(alg="RS256",person={},token={},more=None,spoil=False,asked={},auth="",codes={})
    class Far(http.server.BaseHTTPRequestHandler):
        def log_message(s,*a): pass
        def give(s,v,code=200): b=json.dumps(v).encode(); s.send_response(code); s.send_header("Content-Type","application/json"); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
        def do_GET(s):
            if s.path.endswith("/.well-known/openid-configuration"): return s.give({"issuer":me,"authorization_endpoint":me+"/auth","token_endpoint":me+"/token","jwks_uri":me+"/certs","userinfo_endpoint":me+"/who","token_endpoint_auth_methods_supported":["client_secret_basic"]})
            if s.path.endswith("/certs"): return s.give({"keys":[{"kty":"RSA","kid":"k1","use":"sig","n":b64(n.to_bytes(256,"big")),"e":"AQAB"}]})
            if s.path.endswith("/who"): return s.give(now_["more"] or {})
            s.give({},404)
        def do_POST(s):
            f=dict(urllib.parse.parse_qsl(s.rfile.read(int(s.headers["Content-Length"])).decode())); q=now_["asked"]; now_["auth"]=s.headers.get("Authorization","")
            good=f.get("code")=="c1" and f["redirect_uri"]==q["redirect_uri"] and b64(hashlib.sha256(f["code_verifier"].encode()).digest())==q["code_challenge"] and now_["auth"]=="Basic "+base64.b64encode(b"radio:s%2Fcret").decode()
            if not good: return s.give({"error":"invalid_grant"},400)
            v={"iss":me,"aud":"radio","exp":time.time()+300,"nonce":q["nonce"],**now_["person"],**now_["token"]}; t=b64({"alg":now_["alg"],"kid":"k1"})+"."+b64(v)
            m=sign(t.encode()) if now_["alg"]=="RS256" else hmac.new(b"s/cret",t.encode(),hashlib.sha256).digest() if now_["alg"]=="HS256" else b""
            if now_["spoil"]: m=bytes([m[0]^1])+m[1:]
            s.give({"access_token":"a","token_type":"Bearer","id_token":t+"."+b64(m)})
    srv=http.server.ThreadingHTTPServer(("",9500),Far); threading.Thread(target=srv.serve_forever,daemon=True).start()
    base=c.get("/api/settings")["base_url"]; c.put("/api/settings",{"base_url":f"http://{HOST}:8080"}); made=[]
    for x in c.get("/api/sign-ins")["list"] or []: c.delete(f"/api/sign-ins/{x['id']}")
    for x in c.get("/api/users"):
        if x["email"].endswith("@radio.example") or x["email"].endswith("@else.example"): c.delete(f"/api/users/{x['id']}")
    for x in c.get("/api/roles"):
        if x["name"]=="Arrived": c.delete(f"/api/roles/{x['id']}")
    way={"name":"Radio login","issuer":me,"client_id":"radio","new_secret":"s/cret"}
    def say(x,code=400): return c.status==code and (not isinstance(x,dict) or x)
    r=c.post("/api/sign-ins",{**way,"issuer":"http://openregia-ci-tool:9500/realms/none"}); check("an address where there is nothing is refused",c.status==400,r)
    boss=next(x["id"] for x in c.get("/api/roles") if x["is_super"]); r=c.post("/api/sign-ins",{**way,"role_id":boss}); check("nobody arrives as an administrator",c.status==400,r)
    role=c.post("/api/roles",{"name":"Arrived","global":[],"stations":[{"station_id":c.get("/api/stations")[0]["id"],"actions":["view"]}]}); w=c.post("/api/sign-ins",way); W=f"/api/sign-ins/{w['id']}"
    check("the service is saved, and its secret does not come back",c.status==200 and w["has_secret"] and "s/cret" not in json.dumps([w,c.get("/api/sign-ins")]),w); check("where to send people back",c.get("/api/sign-ins")["back"]==f"http://{HOST}:8080/api/auth/back")
    check("the page of the sign-in has its button",C().get("/api/status")["ways"]==[{"id":w["id"],"name":"Radio login"}],C().get("/api/status"))
    def jar(o,r):
        for k,v in r.getheaders():
            if k.lower()=="set-cookie":
                a,b=v.split(";")[0].split("=",1)
                if b: o.jar[a]=b
                else: o.jar.pop(a,None)
    def raw(o,m,p,body=None):
        h=http.client.HTTPConnection(HOST,8080,timeout=60); d=json.dumps(body).encode() if body is not None else None
        h.request(m,p,d,{"X-OpenRegia":"1","Cookie":"; ".join(f"{a}={b}" for a,b in o.jar.items()),"Content-Type":"application/json"}); r=h.getresponse(); b=r.read(); jar(o,r); o.status=r.status; o.to=r.getheader("Location","")
        try: return json.loads(b)
        except Exception: return b
    class B: # a browser
        def __init__(s,ck=None): s.jar=dict([ck.split("=",1)]) if ck else {}
    def go(person,start=f"/api/auth/with/{w['id']}",o=None,code="c1",state=None,more=None,**k):
        now_.update(alg="RS256",token={},more=more,spoil=False,person=person); now_.update(k); o=o or B(); r=raw(o,"POST",start,{"next":"/system/users"})
        if o.status!=200: return o,r
        q=now_["asked"]=dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(r["address"]).query)); raw(o,"GET","/api/auth/back?"+urllib.parse.urlencode({"code":code,"state":state or q["state"]})); return o,r
    who=lambda o: (raw(o,"GET","/api/me") or {}).get("user",{}).get("email") if o.jar else None
    ann={"sub":"1","email":"Ann@radio.example","email_verified":True,"name":"Ann"}
    o,r=go(ann); check("whoever is not here stays outside",o.to=="/login?problem=unknown" and not who(o),(o.to,r)); check("what it asks for",now_["asked"]["scope"]=="openid email profile" and now_["asked"]["code_challenge_method"]=="S256",now_["asked"])
    c.put(W,{"role_id":role["id"],"domain":"radio.example"}); o,r=go({**ann,"sub":"9","email":"x@else.example"}); check("nor does who is of another domain",o.to=="/login?problem=unknown",o.to)
    o,r=go(ann); check("a new person comes in, on the page they wanted",o.to=="/system/users" and who(o)=="ann@radio.example",(o.to,who(o))); u=next(x for x in c.get("/api/users") if x["email"]=="ann@radio.example"); check("with the role that was chosen",[x["name"] for x in u["roles"]]==["Arrived"] and u["name"]=="Ann",u)
    o,r=go({**ann,"email":"ann.new@else.example","email_verified":False}); check("and is still the same person with another address",who(o)=="ann@radio.example",(o.to,who(o)))
    r=C().post("/api/auth/login",{"email":"ann@radio.example","password":""}); check("an account without a password does not open with an empty one","two_factor" not in r,r)
    for name,k in {"a token signed by somebody else":dict(spoil=True),"a token without a signature":dict(alg="none"),"a token for another program":dict(token={"aud":"them"}),"a token of another service":dict(token={"iss":"http://x"}),"an old token":dict(token={"exp":time.time()-3600}),"the token of another visit":dict(token={"nonce":"x"}),"a code that is not good":dict(code="c2")}.items():
        o,r=go(ann,**k); check(name+" does not open",o.to=="/login?problem=service" and not who(o),(o.to,who(o)))
    o,r=go(ann,alg="HS256"); check("a token signed with the secret that the two share does",who(o)=="ann@radio.example",o.to)
    o,r=go(ann,state="x"*32); check("a visit that nobody began goes nowhere",o.to=="/login?problem=late" and not who(o),o.to)
    a=raw(one:=B(),"POST",f"/api/auth/with/{w['id']}",{}); q=dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(a["address"]).query)); now_.update(alg="RS256",token={},spoil=False,person=ann,asked=q); raw(two:=B(),"GET",f"/api/auth/back?code=c1&state={q['state']}"); check("nor one that another browser began",two.to=="/login?problem=late",two.to)
    o,r=go({"sub":"2","email":"bob@radio.example"}); check("an address that nobody checked is not believed",o.to=="/login?problem=unsure",o.to)
    o,r=go({"sub":"2"},more={"sub":"2","email":"bob@radio.example","email_verified":True,"name":"Bob"}); check("the address can be asked for apart",who(o)=="bob@radio.example",(o.to,who(o)))
    o,r=go({"sub":"3"},more={"sub":"2","email":"carl@radio.example","email_verified":True}); check("but not that of somebody else",o.to=="/login?problem=unsure",o.to)
    boss=c.get("/api/me")["user"]["email"]; o,r=go({"sub":"4","email":boss,"email_verified":True}); check("whoever is here already comes into their own account",who(o)==boss,(o.to,who(o)))
    mine=c.get("/api/me/identities"); check("and finds it among their own",[x["name"] for x in mine]==["Radio login"],mine); c.delete(f"/api/me/identities/{mine[0]['id']}")
    o,r=go({"sub":"5","email":"home@else.example"},start=f"/api/me/identities/{w['id']}",o=B(c.ck)); check("one can link an account with another address",o.to=="/account/security",o.to); o,r=go({"sub":"5","email":"home@else.example"}); check("and then sign in with it",who(o)==boss,(o.to,who(o)))
    o,r=go(ann,start=f"/api/me/identities/{w['id']}",o=B(c.ck)); check("not the one of somebody else",o.to=="/account/security?problem=taken",o.to)
    o,r=go(ann,start=f"/api/me/identities/{w['id']}"); check("nor without having signed in",o.status==401,(o.status,r))
    c.put(W,{"is_enabled":False}); o,r=go(ann); check("a service that is off lets nobody in",o.status==404 and C().get("/api/status")["ways"]==[],(o.status,r))
    c.put(W,{"is_enabled":True}); c.put("/api/settings",{"base_url":"https://radio.example"}); o,r=go(ann); check("from another address it says where to go",o.status==400 and "radio.example" in json.dumps(r),r)
    r=c.put(W,{"issuer":"http://openregia-ci-tool:9500/other"}); check("the secret does not go to a new address by itself",c.status==400,r)
    c.put("/api/settings",{"base_url":base}); c.delete(W); check("without the service, no links either",(c.get("/api/me/identities") or [])==[])
    for x in c.get("/api/users"):
        if x["email"].endswith("@radio.example"): c.delete(f"/api/users/{x['id']}")
    c.delete(f"/api/roles/{role['id']}"); done()
