import http.client, json, sys, time, subprocess, urllib.parse, os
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
