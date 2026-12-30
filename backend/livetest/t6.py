"""Access: roles, permissions, API keys, two-step verification, sessions."""
from lib import *
import pyotp
c=admin(); S="/api/stations/demo"
def login(email,pw):
    k=C(); k.post("/api/auth/login",{"email":email,"password":pw}); return k
print("== roles and users")
for u in c.get("/api/users"):
    if u["email"].startswith("t6-"): c.delete(f"/api/users/{u['id']}")
for r in c.get("/api/roles"):
    if r["name"].startswith("t6 "): c.delete(f"/api/roles/{r['id']}")
sid=c.get(S)["id"]
def role(name,acts,glob=[]): return c.post("/api/roles",{"name":"t6 "+name,"global":glob,"stations":[{"station_id":sid,"actions":acts}] if acts else []})
rm=role("music",["media","playlists"]); rs=role("studio only",["studio"]); ru=role("user manager",["media"],["users"]); rl=role("log",["logs"],["logs"])
def user(name,roles): return c.post("/api/users",{"name":name,"email":f"t6-{name}@example.test","password":"sample-T6-2026","role_ids":roles})
um=user("music",[rm["id"]]); us=user("studio",[rs["id"]]); uu=user("users",[ru["id"]]); un=user("nobody",[]); ul=user("log",[rl["id"]])
r=c.post("/api/users",{"name":"x","email":"T6-Music@example.test","password":"sample-T6-2026"}); check("same email in capitals refused",c.status==400,(c.status,r)); print("   ",r)
r=c.post("/api/users",{"name":"x","email":"t6-short@example.test","password":"abc"}); check("short password refused",c.status==400,r)
m=login("t6-music@example.test","sample-T6-2026"); s=login("t6-studio@example.test","sample-T6-2026"); u=login("t6-users@example.test","sample-T6-2026"); n=login("t6-nobody@example.test","sample-T6-2026"); l=login("t6-log@example.test","sample-T6-2026")
def st(k,meth,p,b=None): k.req(meth,p,b); return k.status
check("music: sees the files",st(m,"GET",S+"/media")==200); check("music: sees the station",st(m,"GET",S+"/overview")==200)
check("music: can't skip, stop or restart",all(st(m,"POST",S+x,{})==403 for x in ("/skip","/stop","/restart")),m.status)
for p in ("/reports/overview","/logs","/config","/messages"): check(f"music: no {p}",st(m,"GET",S+p)==403,m.status)
for p in ("/mounts","/webhooks","/streamers","/podcasts","/relays"): check(f"music: can't create in {p}",st(m,"POST",S+p,{"name":"x"})==403,m.status)
check("music: can't change the station",st(m,"PUT",S,{"name":"X"})==403)
check("music: no system settings",st(m,"GET","/api/settings")==403 and st(m,"GET","/api/users")==403 and st(m,"GET","/api/backups")==403 and st(m,"GET","/api/storage")==403 and st(m,"GET","/api/audit")==403)
check("studio: reads the messages",st(s,"GET",S+"/messages")==200); check("studio: can't upload music",st(s,"POST",S+"/media/folders",{"path":"x"})==403)
check("studio: can't see the passwords of external servers","password" not in json.dumps(s.get(S+"/relays")).replace('"admin_password": ""','').replace('"source_password": ""',''),s.get(S+"/relays"))
check("no role: no station",n.get("/api/stations")==[],n.get("/api/stations")); check("no role: station denied",st(n,"GET",S+"/overview") in (403,404),n.status)
a=C(); a.get(S+"/media"); check("anonymous: 401",a.status==401,a.status)
check("log: sees the activity log",st(l,"GET","/api/audit")==200 and st(l,"GET",S+"/logs")==200)
print("== nobody can give themselves more power")
me=[x for x in c.get("/api/users") if x["email"]=="admin@example.test"][0]; sup=[x for x in c.get("/api/roles") if x["is_super"]][0]
check("manager: can't change the administrator's password",st(u,"PUT",f"/api/users/{me['id']}",{"password":"stolen-12345"})==403,u.status)
check("manager: can't delete the administrator",st(u,"DELETE",f"/api/users/{me['id']}")==403)
check("manager: can't take the administrator role",st(u,"PUT",f"/api/users/{uu['id']}",{"role_ids":[sup["id"]]})==400,u.status)
check("manager: can't take a stronger role",st(u,"PUT",f"/api/users/{uu['id']}",{"role_ids":[rl["id"]]})==400,u.status)
check("manager: can't take over the account of someone who can do more",st(u,"PUT",f"/api/users/{ul['id']}",{"password":"stolen-12345"})==403,u.status)
check("manager: can't edit a stronger role",st(u,"PUT",f"/api/roles/{rl['id']}",{"name":"x"})==403,u.status)
check("manager: can't create roles with permissions they lack",st(u,"POST","/api/roles",{"name":"t6 x","stations":[{"station_id":sid,"actions":["logs"]}]})==400,u.status)
r=u.post("/api/users",{"name":"New","email":"t6-new@example.test","password":"sample-T6-2026","role_ids":[ru["id"]]}); check("manager: creates a peer",u.status==200,r)
check("last administrator protected",st(c,"PUT",f"/api/users/{me['id']}",{"role_ids":[]})==400); check("I can't delete myself",st(c,"DELETE",f"/api/users/{me['id']}")==400)
check("role removed: effective immediately",(c.put(f"/api/users/{um['id']}",{"role_ids":[]}),st(m,"GET",S+"/media"))[1] in (403,404),m.status); c.put(f"/api/users/{um['id']}",{"role_ids":[rm["id"]]})
print("== API keys")
k=m.post("/api/me/keys",{"comment":"test"}); key=k["secret"]
b=C(); b.req("GET","/api/me",headers={"Authorization":"Bearer "+key}); check("key with Bearer",b.status==200,b.status)
b.req("GET",S+"/media",headers={"X-API-Key":key}); check("key with X-API-Key",b.status==200)
b.req("GET","/api/settings",headers={"X-API-Key":key}); check("the key only has the person's permissions",b.status==403)
b.req("GET","/api/me",headers={"X-API-Key":key[:-1]+"x"}); check("wrong key: 401",b.status==401)
check("the secret can't be read again",not any(x.get("secret") for x in m.get("/api/me/keys")))
r=b.req("POST","/api/me/keys",{"comment":"another"},headers={"X-API-Key":key}); check("a key can't make another key",b.status==403,(b.status,r)); r=b.req("POST","/api/me/password",{"current":"x","password":"newone-T6-2026"},headers={"X-API-Key":key}); check("nor change the password",b.status==403,(b.status,r))
m.delete("/api/me/keys/"+k["id"]); b.req("GET","/api/me",headers={"X-API-Key":key}); check("deleted key: 401",b.status==401)
print("== requests from other sites")
x=C(); x.ck=m.ck; x.req("POST",S+"/media/folders",{"path":"csrf"},headers={"X-OpenRegia":""}); check("without the header: refused",x.status==403,x.status)
print("== two-step verification")
r=m.post("/api/me/2fa/begin"); t=pyotp.TOTP(r["secret"]); check("QR ready",r["qr"].startswith("data:image/png"))
m.post("/api/me/2fa/enable",{"secret":r["secret"],"code":"000000"}); check("wrong code refused",m.status==400)
b.req("POST","/api/me/2fa/disable",{},headers={"X-API-Key":"x:y"}); check("not without signing in",b.status==401,b.status)
r=m.post("/api/me/2fa/enable",{"secret":r["secret"],"code":t.now()}); check("turned on with 8 recovery codes",len(r.get("recovery_codes",[]))==8,r); rc=r["recovery_codes"][0]
x=C(); r=x.post("/api/auth/login",{"email":"t6-music@example.test","password":"sample-T6-2026"}); check("sign-in asks for the code",r.get("two_factor") is True,r)
check("no access before the code",st(x,"GET","/api/me")==401 and st(x,"GET",S+"/media")==401,x.status)
x.post("/api/auth/2fa",{"code":"123456"}); check("wrong code",x.status==401)
x.post("/api/auth/2fa",{"code":t.now()}); check("a code works once",x.status==401,x.status)
import time as clock; x.post("/api/auth/2fa",{"code":t.at(int(clock.time())+30)}); check("right code",x.status==200 and st(x,"GET","/api/me")==200,x.status)
y=C(); y.post("/api/auth/login",{"email":"t6-music@example.test","password":"sample-T6-2026"}); y.post("/api/auth/2fa",{"code":rc.upper()}); check("recovery code",y.status==200)
z=C(); z.post("/api/auth/login",{"email":"t6-music@example.test","password":"sample-T6-2026"}); z.post("/api/auth/2fa",{"code":rc}); check("a recovery code works once",z.status==401)
print("== sessions and passwords")
ss=m.get("/api/me/sessions"); check("list of devices",len(ss)>=3 and sum(1 for q in ss if q["current"])==1,ss)
m.post("/api/me/password",{"current":"wrong","password":"newone-T6-2026"}); check("the current password is needed",m.status==400,m.status)
r=m.post("/api/me/password",{"current":"sample-T6-2026","password":"newone-T6-2026"}); check("password changed",m.status==200,r); check("I stay signed in, the others don't",st(m,"GET","/api/me")==200 and st(x,"GET","/api/me")==401 and st(y,"GET","/api/me")==401,(m.status,x.status,y.status))
r=c.put(f"/api/users/{um['id']}",{"disable_2fa":True}); z=login("t6-music@example.test","newone-T6-2026"); check("the administrator turns verification off",st(z,"GET","/api/me")==200)
z=C(); codes=[]
for i in range(12): z.post("/api/auth/login",{"email":"t6-studio@example.test","password":"mistake"}); codes.append(z.status)
check("too many attempts: blocked",429 in codes,codes)
z=C(); r1=z.post("/api/auth/forgot",{"email":"t6-studio@example.test"}); s1=z.status; r2=z.post("/api/auth/forgot",{"email":"never-seen@example.test"}); check("password recovery doesn't reveal the users",s1==z.status and r1==r2,(s1,r1,z.status,r2))
print("== activity log"); r=c.get("/api/audit"); rows=r["rows"] if isinstance(r,dict) else r; check("no secrets in the log","sample-T6" not in json.dumps(rows) and "newone-T6" not in json.dumps(rows)); check("the log has the changes",any("t6-" in (x.get("target") or "") for x in rows))
for q in c.get("/api/users"):
    if q["email"].startswith("t6-"): c.delete(f"/api/users/{q['id']}")
for q in c.get("/api/roles"):
    if q["name"].startswith("t6 "): c.delete(f"/api/roles/{q['id']}")
done()
