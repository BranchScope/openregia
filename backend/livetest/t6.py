"""Accessi: ruoli, permessi, chiavi API, verifica in due passaggi, sessioni."""
from lib import *
import pyotp
c=admin(); S="/api/stations/radio-prova"
def login(email,pw):
    k=C(); k.post("/api/auth/login",{"email":email,"password":pw}); return k
print("== ruoli e utenti")
for u in c.get("/api/users"):
    if u["email"].startswith("t6-"): c.delete(f"/api/users/{u['id']}")
for r in c.get("/api/roles"):
    if r["name"].startswith("t6 "): c.delete(f"/api/roles/{r['id']}")
sid=c.get(S)["id"]
def role(name,acts,glob=[]): return c.post("/api/roles",{"name":"t6 "+name,"global":glob,"stations":[{"station_id":sid,"actions":acts}] if acts else []})
rm=role("musica",["media","playlists"]); rs=role("solo studio",["studio"]); ru=role("gestore utenti",["media"],["users"]); rl=role("log",["logs"],["logs"])
def user(name,roles): return c.post("/api/users",{"name":name,"email":f"t6-{name}@example.test","password":"prova-T6-2026","role_ids":roles})
um=user("musica",[rm["id"]]); us=user("studio",[rs["id"]]); uu=user("utenti",[ru["id"]]); un=user("nessuno",[]); ul=user("log",[rl["id"]])
r=c.post("/api/users",{"name":"x","email":"T6-Musica@example.test","password":"prova-T6-2026"}); check("stessa email con maiuscole rifiutata",c.status==400,(c.status,r)); print("   ",r)
r=c.post("/api/users",{"name":"x","email":"t6-corta@example.test","password":"abc"}); check("password corta rifiutata",c.status==400,r)
m=login("t6-musica@example.test","prova-T6-2026"); s=login("t6-studio@example.test","prova-T6-2026"); u=login("t6-utenti@example.test","prova-T6-2026"); n=login("t6-nessuno@example.test","prova-T6-2026"); l=login("t6-log@example.test","prova-T6-2026")
def st(k,meth,p,b=None): k.req(meth,p,b); return k.status
check("musica: vede i file",st(m,"GET",S+"/media")==200); check("musica: vede la stazione",st(m,"GET",S+"/overview")==200)
check("musica: non salta, ferma o riavvia",all(st(m,"POST",S+x,{})==403 for x in ("/skip","/stop","/restart")),m.status)
for p in ("/reports/overview","/logs","/config","/messages"): check(f"musica: niente {p}",st(m,"GET",S+p)==403,m.status)
for p in ("/mounts","/webhooks","/streamers","/podcasts","/relays"): check(f"musica: non crea in {p}",st(m,"POST",S+p,{"name":"x"})==403,m.status)
check("musica: non cambia la stazione",st(m,"PUT",S,{"name":"X"})==403)
check("musica: niente impostazioni di sistema",st(m,"GET","/api/settings")==403 and st(m,"GET","/api/users")==403 and st(m,"GET","/api/backups")==403 and st(m,"GET","/api/storage")==403 and st(m,"GET","/api/audit")==403)
check("studio: legge i messaggi",st(s,"GET",S+"/messages")==200); check("studio: non carica musica",st(s,"POST",S+"/media/folders",{"path":"x"})==403)
check("studio: non vede password dei server esterni","password" not in json.dumps(s.get(S+"/relays")).replace('"admin_password": ""','').replace('"source_password": ""',''),s.get(S+"/relays"))
check("nessun ruolo: nessuna stazione",n.get("/api/stations")==[],n.get("/api/stations")); check("nessun ruolo: stazione negata",st(n,"GET",S+"/overview") in (403,404),n.status)
a=C(); a.get(S+"/media"); check("anonimo: 401",a.status==401,a.status)
check("log: vede il registro",st(l,"GET","/api/audit")==200 and st(l,"GET",S+"/logs")==200)
print("== nessuno può darsi più poteri")
me=[x for x in c.get("/api/users") if x["email"]=="admin@example.test"][0]; sup=[x for x in c.get("/api/roles") if x["is_super"]][0]
check("gestore: non cambia la password dell'amministratore",st(u,"PUT",f"/api/users/{me['id']}",{"password":"rubata-12345"})==403,u.status)
check("gestore: non elimina l'amministratore",st(u,"DELETE",f"/api/users/{me['id']}")==403)
check("gestore: non si dà il ruolo amministratore",st(u,"PUT",f"/api/users/{uu['id']}",{"role_ids":[sup["id"]]})==400,u.status)
check("gestore: non si dà un ruolo più forte",st(u,"PUT",f"/api/users/{uu['id']}",{"role_ids":[rl["id"]]})==400,u.status)
check("gestore: non prende l'account di chi può di più",st(u,"PUT",f"/api/users/{ul['id']}",{"password":"rubata-12345"})==403,u.status)
check("gestore: non modifica un ruolo più forte",st(u,"PUT",f"/api/roles/{rl['id']}",{"name":"x"})==403,u.status)
check("gestore: non crea ruoli con permessi che non ha",st(u,"POST","/api/roles",{"name":"t6 x","stations":[{"station_id":sid,"actions":["logs"]}]})==400,u.status)
r=u.post("/api/users",{"name":"Nuovo","email":"t6-nuovo@example.test","password":"prova-T6-2026","role_ids":[ru["id"]]}); check("gestore: crea un pari grado",u.status==200,r)
check("ultimo amministratore protetto",st(c,"PUT",f"/api/users/{me['id']}",{"role_ids":[]})==400); check("non elimino me stesso",st(c,"DELETE",f"/api/users/{me['id']}")==400)
check("ruolo tolto: effetto immediato",(c.put(f"/api/users/{um['id']}",{"role_ids":[]}),st(m,"GET",S+"/media"))[1] in (403,404),m.status); c.put(f"/api/users/{um['id']}",{"role_ids":[rm["id"]]})
print("== chiavi API")
k=m.post("/api/me/keys",{"comment":"prova"}); key=k["secret"]
b=C(); b.req("GET","/api/me",headers={"Authorization":"Bearer "+key}); check("chiave con Bearer",b.status==200,b.status)
b.req("GET",S+"/media",headers={"X-API-Key":key}); check("chiave con X-API-Key",b.status==200)
b.req("GET","/api/settings",headers={"X-API-Key":key}); check("la chiave ha solo i permessi della persona",b.status==403)
b.req("GET","/api/me",headers={"X-API-Key":key[:-1]+"x"}); check("chiave sbagliata: 401",b.status==401)
check("il segreto non si rilegge",not any(x.get("secret") for x in m.get("/api/me/keys")))
m.delete("/api/me/keys/"+k["id"]); b.req("GET","/api/me",headers={"X-API-Key":key}); check("chiave eliminata: 401",b.status==401)
print("== richieste da altri siti")
x=C(); x.ck=m.ck; x.req("POST",S+"/media/folders",{"path":"csrf"},headers={"X-OpenRegia":""}); check("senza intestazione: rifiutata",x.status==403,x.status)
print("== verifica in due passaggi")
r=m.post("/api/me/2fa/begin"); t=pyotp.TOTP(r["secret"]); check("QR pronto",r["qr"].startswith("data:image/png"))
m.post("/api/me/2fa/enable",{"secret":r["secret"],"code":"000000"}); check("codice sbagliato rifiutato",m.status==400)
r=m.post("/api/me/2fa/enable",{"secret":r["secret"],"code":t.now()}); check("attivata con 8 codici di riserva",len(r.get("recovery_codes",[]))==8,r); rc=r["recovery_codes"][0]
x=C(); r=x.post("/api/auth/login",{"email":"t6-musica@example.test","password":"prova-T6-2026"}); check("il login chiede il codice",r.get("two_factor") is True,r)
check("prima del codice niente accesso",st(x,"GET","/api/me")==401 and st(x,"GET",S+"/media")==401,x.status)
x.post("/api/auth/2fa",{"code":"123456"}); check("codice errato",x.status==401)
x.post("/api/auth/2fa",{"code":t.now()}); check("codice giusto",x.status==200 and st(x,"GET","/api/me")==200,x.status)
y=C(); y.post("/api/auth/login",{"email":"t6-musica@example.test","password":"prova-T6-2026"}); y.post("/api/auth/2fa",{"code":rc.upper()}); check("codice di riserva",y.status==200)
z=C(); z.post("/api/auth/login",{"email":"t6-musica@example.test","password":"prova-T6-2026"}); z.post("/api/auth/2fa",{"code":rc}); check("il codice di riserva vale una volta",z.status==401)
print("== sessioni e password")
ss=m.get("/api/me/sessions"); check("elenco dispositivi",len(ss)>=3 and sum(1 for q in ss if q["current"])==1,ss)
m.post("/api/me/password",{"current":"sbagliata","password":"nuova-T6-2026"}); check("serve la password attuale",m.status==400,m.status)
r=m.post("/api/me/password",{"current":"prova-T6-2026","password":"nuova-T6-2026"}); check("password cambiata",m.status==200,r); check("resto collegato, gli altri no",st(m,"GET","/api/me")==200 and st(x,"GET","/api/me")==401 and st(y,"GET","/api/me")==401,(m.status,x.status,y.status))
r=c.put(f"/api/users/{um['id']}",{"disable_2fa":True}); z=login("t6-musica@example.test","nuova-T6-2026"); check("l'amministratore spegne la verifica",st(z,"GET","/api/me")==200)
z=C(); codes=[]
for i in range(12): z.post("/api/auth/login",{"email":"t6-studio@example.test","password":"sbaglio"}); codes.append(z.status)
check("troppi tentativi: bloccati",429 in codes,codes)
z=C(); r1=z.post("/api/auth/forgot",{"email":"t6-studio@example.test"}); s1=z.status; r2=z.post("/api/auth/forgot",{"email":"mai-visto@example.test"}); check("recupero password non rivela gli utenti",s1==z.status and r1==r2,(s1,r1,z.status,r2))
print("== registro"); r=c.get("/api/audit"); rows=r["rows"] if isinstance(r,dict) else r; check("registro senza segreti","prova-T6" not in json.dumps(rows) and "nuova-T6" not in json.dumps(rows)); check("registro con le modifiche",any("t6-" in (x.get("target") or "") for x in rows))
for q in c.get("/api/users"):
    if q["email"].startswith("t6-"): c.delete(f"/api/users/{q['id']}")
for q in c.get("/api/roles"):
    if q["name"].startswith("t6 "): c.delete(f"/api/roles/{q['id']}")
done()
