import http.client, json, sys, time, subprocess, urllib.parse, os, base64, hashlib, hmac, socket, struct
HOST=os.environ.get("H","openregia-ci-app")
import socketserver
socketserver.BaseServer.handle_error=lambda *a: print("     a pretend server:",repr(sys.exc_info()[1])) # who hangs up on it is not an error of the test
class C:
    def __init__(s,host=HOST): s.ck=None; s.host=host
    def req(s, m, p, body=None, raw=None, headers=None, want=None):
        c=http.client.HTTPConnection(s.host,8080,timeout=120)
        h={"X-OpenRegia":"1"}
        if s.ck: h["Cookie"]=s.ck
        if headers: h.update(headers)
        d=None
        if body is not None: d=json.dumps(body); h["Content-Type"]="application/json"
        if raw is not None: d=raw
        c.request(m,urllib.parse.quote(p,safe="/?&=%:+,()"),d,h); r=c.getresponse(); b=r.read()
        for k,v in r.getheaders():
            if k.lower()=="set-cookie": s.ck=v.split(";")[0]
        s.status=r.status; s.headers=dict(r.getheaders())
        try: j=json.loads(b)
        except Exception: j=b
        if want and r.status!=want: print("!! ",m,p,r.status,str(j)[:300])
        return j
    def get(s,p,**k): return s.req("GET",p,**k)
    def post(s,p,b=None,**k): return s.req("POST",p,b if b is not None or 'raw' in k else {},**k)
    def put(s,p,b=None,**k): return s.req("PUT",p,b,**k)
    def delete(s,p,**k): return s.req("DELETE",p,**k)
PW=os.environ["ADMIN_PASS"] # random: ci.sh writes it to the .pass file
def admin(host=HOST):
    c=C(host); st=c.get("/api/status")
    r=c.post("/api/auth/login",{"email":"admin@example.test","password":PW})
    if c.status!=200: print("login",c.status,r)
    return c
ok=0; failed=0
def check(name, cond, info=""):
    global ok,failed
    if cond: ok+=1; print("  ok ",name)
    else: failed+=1; print("  FAIL ",name, str(info)[:400])
def done(): print(f"--- {ok} ok, {failed} failed")
class Pg:
    """Just enough of PostgreSQL to look at it from outside."""
    def __init__(s):
        s.k=socket.create_connection(("openregia-ci-db",5432)); b=b"\0\3\0\0user\0openregia\0database\0openregia\0\0"; s.k.sendall(struct.pack(">I",len(b)+4)+b); s.f=s.k.makefile("rb")
        t,b=s.msg(); n=base64.b64encode(os.urandom(18)).decode(); first="n=,r="+n; m=b"SCRAM-SHA-256\0"+struct.pack(">I",len(first)+3)+b"n,,"+first.encode(); s.put(b"p",m)
        t,b=s.msg(); server=b[4:].decode(); v=dict(x.split("=",1) for x in server.split(",")); key=hashlib.pbkdf2_hmac("sha256",b"openregia",base64.b64decode(v["s"]),int(v["i"]))
        h=lambda k,d: hmac.new(k,d.encode() if isinstance(d,str) else d,hashlib.sha256).digest(); last="c=biws,r="+v["r"]; ck=h(key,"Client Key"); sig=h(hashlib.sha256(ck).digest(),f"{first},{server},{last}")
        s.put(b"p",(last+",p="+base64.b64encode(bytes(x^y for x,y in zip(ck,sig))).decode()).encode())
        while t!=b"Z": t,b=s.msg()
    def put(s,t,b): s.k.sendall(t+struct.pack(">I",len(b)+4)+b)
    def msg(s): t=s.f.read(1); n,=struct.unpack(">I",s.f.read(4)); return t,s.f.read(n-4)
    def __call__(s,q):
        s.put(b"Q",q.encode()+b"\0"); rows=[]; bad=None
        while True:
            t,b=s.msg()
            if t==b"Z": break
            if t==b"E": bad=b
            if t==b"D":
                n,=struct.unpack(">H",b[:2]); at=2; row=[]
                for _ in range(n):
                    l,=struct.unpack(">i",b[at:at+4]); at+=4
                    row.append(None if l<0 else b[at:at+l].decode()); at+=max(l,0)
                rows.append(row)
        if bad: raise Exception(bad)
        return rows
class Computer:
    """A computer that makes the live videos in place of the server: "t59.py far" checks that they are the same."""
    def __init__(s,c,S,codecs="libx264"):
        s.c,s.S=c,S
        for x in c.get(S+"/computers"): c.delete(f"{S}/computers/{x['id']}")
        s.id=c.post(S+"/computers",{"name":"Far"})["id"]; key=c.get(f"{S}/computers/{s.id}/key")["key"]
        subprocess.run(["sh","-c","gzip -dc /app/programs/openregia-video-linux-*.gz > /tmp/far && chmod +x /tmp/far"],check=True)
        s.p=subprocess.Popen(["/tmp/far","-home","/tmp/far-home","-with",codecs,f"http://{HOST}:8080",key],stdin=subprocess.DEVNULL,start_new_session=True,stdout=open("/tmp/far.log","w"),stderr=subprocess.STDOUT)
        e=time.time()+20
        while time.time()<e and not s.now()["online"]: time.sleep(.5)
        check("a computer is ready",s.now()["online"],open("/tmp/far.log").read()[-300:])
    def now(s): return next(x for x in s.c.get(s.S+"/computers") if x["id"]==s.id)
    def works(s): m=s.now(); check("  the computer makes the video",m["works"]>0,(m,open("/tmp/far.log").read()[-400:]))
    def end(s): s.p.kill(); s.p.wait(); s.c.delete(f"{s.S}/computers/{s.id}")
def far(c,S): return Computer(c,S) if "far" in sys.argv else None
