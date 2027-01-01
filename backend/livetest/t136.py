"""HTTP/3, the side of OpenRegia: the switch, who can touch it, and that nothing is said to the browsers while nobody answers. With the real containers, a taken port and a bad line: livetest/install/http3.sh"""
from lib import *
c=admin(); H="/api/system/http3"; h=c.get(H); check("off at first",not h["on"] and not h["open"] and h["port"]=="443",h)
out=C(); out.get(H); check("not for who is not signed in",out.status==401,out.status); out.post(H,{"on":True}); check("nor can they turn it on",out.status==401,out.status)
role=c.post("/api/roles",{"name":"T136","global":["settings"],"stations":[]}); u=c.post("/api/users",{"email":"t136@example.test","name":"T136","password":"Secret-t136-long","role_ids":[role["id"]]}); check("somebody who can only change the settings",c.status in (200,201),u)
p=C(); p.post("/api/auth/login",{"email":"t136@example.test","password":"Secret-t136-long"}); check("  is in",p.status==200,p.status); p.post(H,{"on":True}); check("  but not this",p.status==403,p.status)
t=time.time(); h=c.post(H,{"on":True}); check("on, and nobody answers",h["on"] and not h["here"] and not h["open"],h); check("without waiting long",time.time()-t<12,time.time()-t)
c.put("/api/settings",{**{k:v for k,v in c.get("/api/settings").items() if k in ("instance_name","locale")},"http3":False}); check("saving the page of the settings does not turn it off",c.get(H)["on"])
x=C(); x.get("/api/status",headers={"Host":"radio.example.test","X-Forwarded-Proto":"https"}); check("the browsers hear nothing about it","h3" not in str(x.headers.get("Alt-Svc","")),x.headers)
h=c.post(H,{"on":False}); check("off",not h["on"],h)
c.delete(f"/api/users/{u.get('id')}"); c.delete(f"/api/roles/{role.get('id')}"); done()
