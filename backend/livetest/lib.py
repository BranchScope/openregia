import http.client, json, sys, time, subprocess, urllib.parse, os
HOST=os.environ.get("H","openregia-ci-app")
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
