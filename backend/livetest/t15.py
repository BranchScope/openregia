"""Languages: every message in the reader's language, names created in the language of the installation."""
from lib import *
c=admin(); S="/api/stations/demo"; IT={"Accept-Language":"it-IT,it;q=0.9,en;q=0.8"}
def ask(p,h=None,m="GET",b=None): a=C(); r=a.req(m,p,b,headers=h or {}); return a,r
print("== errors")
wrong={"email":"nobody@example.test","password":"wrong"}
a,r=ask("/api/auth/login",None,"POST",wrong); check("English by default",a.status==401 and r["error"]=="Wrong email or password",r)
a,r=ask("/api/auth/login",IT,"POST",wrong); check("the browser's language",r["error"]=="Email o password non corretti" or "password" in r["error"] and r["error"]!="Wrong email or password",r); it=r["error"]
a,r=ask("/api/auth/login",{**IT,"X-Language":"en"},"POST",wrong); check("the choice made in the interface wins",r["error"]=="Wrong email or password",r)
a,r=ask("/api/auth/login",{"Cookie":"openregia-lang=it"},"POST",wrong); check("the cookie works too",r["error"]==it,r)
a,r=ask("/api/auth/login",{"X-Language":"../../etc/passwd"},"POST",wrong); check("unknown language: English",r["error"]=="Wrong email or password",r)
print("== texts kept in the database")
h=json.dumps(c.get(S+"/health")); en=c.get(S+"/queue"); c.req("GET",S+"/queue"); q=c.req("GET",S+"/queue",headers={"X-Language":"it"})
check("reasons in English",all("Playlist “" in x["log"][0] for x in en if x["log"]),en[0]["log"]); check("the same reasons in Italian",any("Playlist «" in l for x in q for l in x["log"]),q[0]["log"])
check("nothing left to translate","i18n:" not in h+json.dumps(en)+json.dumps(q))
for p in ("/api/webhook-types","/api/permissions","/api/docs","/api/audit","/api/roles","/api/storage","/api/openapi.json"):
    r=c.get(p); check("clean output: "+p,"i18n:" not in (json.dumps(r) if not isinstance(r,bytes) else r.decode()) if c.status==200 else c.status==404,(c.status,str(r)[:200]))
check("role of the administrator",[x["name"] for x in c.get("/api/roles") if x["is_super"]]==["Administrator"]); check("in Italian too",[x["name"] for x in c.req("GET","/api/roles",headers={"X-Language":"it"}) if x["is_super"]]==["Amministratore"])
print("== files")
d=time.strftime("%Y-%m-%d"); u=S+f"/reports/timeline?from={d}&to={d}&format=csv"
b=c.get(u).decode("utf-8-sig").split("\n")[0]; check("CSV for English spreadsheets",b.startswith("Date,Time,Title"),b)
b=c.req("GET",u,headers={"X-Language":"it"}).decode("utf-8-sig").split("\n")[0]; check("CSV for Italian spreadsheets",b.startswith("Data;Ora;Titolo"),b)
print("== installation language")
c.put("/api/settings",{"locale":"it"}); check("saved",c.status==200,c.status); r=c.post("/api/stations",{"name":"T15 lingua"}); n=r["short_name"]
check("names created in that language",[p["name"] for p in c.get(f"/api/stations/{n}/playlists")]==["Rotazione generale"],c.get(f"/api/stations/{n}/playlists")); c.delete(f"/api/stations/{n}?files=1&confirm={n}")
c.put("/api/settings",{"locale":"xx"}); check("unknown language refused",c.status==400,c.status); c.put("/api/settings",{"locale":"en"})
c.put("/api/me",{"locale":"it"}); check("language of the account",c.get("/api/me")["user"]["locale"]=="it"); c.put("/api/me",{"locale":""}); check("back to the browser's",c.get("/api/me")["user"]["locale"]=="")
done()
