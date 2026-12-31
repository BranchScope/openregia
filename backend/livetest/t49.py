"""Keys and passwords are encrypted: the database and the backups never show them, and they can be recovered.
Phases: fill, raw (/tmp/dump.sql: the database as a thief would see it), lost (without the key), old (a value written by a version
before 1.8), untouched (after restores that must fail), restored (an encrypted backup, on a server that never saw its key)."""
from lib import *
import base64, gzip, http.server, io, re, tarfile, threading, pyotp
c=C(); S="/api/stations/demo"; phase=sys.argv[1]; F="/tmp/t49.json"; ME="openregia-ci-tool"
SECRETS={"live":"live-zebra-81","app":"app-zebra-82","hook":"hook-zebra-83","admin":"relay-zebra-84","source":"source-zebra-85","sftp":"sftp-zebra-86","smtp":"mail-zebra-87","turn":"turn-zebra-88"}
class H(http.server.BaseHTTPRequestHandler):
    seen=[]
    def log_message(s,*a): pass
    def do_POST(s): H.seen.append(s.headers.get("Authorization","")); s.rfile.read(int(s.headers.get("Content-Length",0))); s.send_response(200); s.send_header("Content-Length","0"); s.end_headers()
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",9111),H).serve_forever,daemon=True).start()
d=json.load(open(F)) if phase!="fill" else {}
r=c.post("/api/auth/login",{"email":"admin@example.test","password":PW})
if r.get("two_factor"): # from a run that stopped halfway
    try: d=d or json.load(open(F))
    except Exception: pass
    c.post("/api/auth/2fa",{"code":pyotp.TOTP(d["totp"]).now()})
    if phase=="fill": c.post("/api/me/2fa/disable",{"password":PW}); d={}
def save(): json.dump(d,open(F,"w"))
def hook(): # the integration sends its password: the only way to see from outside that it was opened
    H.seen.clear(); c.post(f"{S}/webhooks/{d['hook']}/test"); return base64.b64encode(f"u:{SECRETS['hook']}".encode()).decode() in "".join(H.seen)
def code(what="code"): return c.post("/api/keys/"+what,{"password":PW})
def download(p):
    l=next(b for b in c.get("/api/backups") if b["path"]==p); return l,c.req("GET",f"/api/backups/download?storage={l['storage_id']}&path={p}")

if phase=="fill":
    print("== secrets everywhere")
    r=c.post(S+"/lives",{"name":"t49","platform":"custom","address":f"rtmp://{ME}:1999/live","key":SECRETS["live"],"quality":"720","app_id":"a","app_secret":SECRETS["app"],"is_enabled":False}); check("live",c.status==201,r); d["live"]=r["id"]
    r=c.post(S+"/webhooks",{"name":"t49","type":"generic","is_enabled":False,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9111/","username":"u","password":SECRETS["hook"]}}); check("integration",c.status==201,r); d["hook"]=r["id"]
    r=c.post(S+"/relays",{"display_name":"t49","type":"icecast","url":f"http://{ME}:9112","mount":"/x","admin_password":SECRETS["admin"],"source_password":SECRETS["source"],"format":"mp3","bitrate":128}); check("relay",c.status==201,r); d["relay"]=r.get("id")
    r=c.put("/api/settings",{"smtp_host":"mail.example.test","smtp_port":587,"smtp_from":"a@example.test","smtp_user":"a","smtp_password":SECRETS["smtp"],"turn_url":"turn:turn.example.test:3478","turn_user":"radio","turn_password":SECRETS["turn"]}); check("settings",c.status==200,r)
    r=c.post("/api/me/2fa/begin"); d["totp"]=r["secret"]; r=c.post("/api/me/2fa/enable",{"secret":d["totp"],"code":pyotp.TOTP(d["totp"]).now()}); check("two-step verification",len(r.get("recovery_codes",[]))==8,r); d["rc"]=r["recovery_codes"]
    check("the integration sends its password",hook(),H.seen)
    print("== the key"); k=c.get("/api/keys"); check("there is a key, and nothing is locked",len(k["id"])==12 and k["locked"]==[],k); d["id"]=k["id"]
    c.put("/api/settings",{"backup_encrypt":False}); r=k["code_at"] or c.put("/api/settings",{"backup_encrypt":True}); check("whole backups need a way back first",k["code_at"] or c.status==400,r)
    c.post("/api/keys/code",{"password":"wrong"}); check("the password of the account is asked",c.status==400,c.status)
    a=c.post("/api/me/api-keys",{"name":"t49"}); x=C(); x.req("POST","/api/keys/code",{"password":PW},headers={"X-API-Key":a.get("key","")}); check("never with an API key",x.status in (401,403),(x.status,a if "key" not in a else ""))
    x=C(); x.get("/api/keys"); check("nor without signing in",x.status==401,x.status)
    r=code(); check("recovery code: 7 groups of 4",re.fullmatch(r"([0-9A-HJKMNP-TV-Z]{4}-){6}[0-9A-HJKMNP-TV-Z]{4}",r.get("code","")) and c.headers.get("Cache-Control")=="no-store",r); first=r["code"]
    r=code(); d["code"]=r["code"]; check("a new one every time",first!=d["code"])
    c.put("/api/keys/password",{"password":PW,"new":"short"}); check("a short backup password is refused",c.status==400)
    c.put("/api/keys/password",{"password":PW,"new":"aaaaaaaaaaaaaa"}); check("a silly one too",c.status==400)
    c.put("/api/keys/password",{"password":PW,"new":"seven quiet lighthouses"}); check("a good one is taken",c.status==200); k=c.get("/api/keys"); check("both ways are there",k["code_at"] and k["password_at"],k)
    r=c.post("/api/keys/file",{"password":PW}); check("the file of the key",c.status==200 and b"AGE-SECRET-KEY-PQ-1" in r,str(r)[:60])
    print("== backups"); p=c.post("/api/backups",{})["path"]; l,b=download(p); t=tarfile.open(fileobj=io.BytesIO(b)); sql=t.extractfile("database.sql").read().decode()
    check("an ordinary backup opens, and shows no secret",not l["encrypted"] and "enc1:" in sql and not [s for s in [*SECRETS.values(),d["totp"]] if s in sql],[s for s in SECRETS.values() if s in sql]); check("the key isn't in it",not [n for n in t.getnames() if "openregia.key" in n or n.startswith("secret")] and "AGE-SECRET" not in sql,t.getnames()[:20])
    r=c.put("/api/settings",{"backup_encrypt":True}); check("now they can be encrypted whole",c.status==200,r)
    p=c.post("/api/backups",{})["path"]; l,b=download(p); check("and then nothing can be read",l["encrypted"] and p.endswith(".tar.gz.age") and b.startswith(b"age-encryption.org/v1") and b"database.sql" not in b,(p,b[:30])); check("it is big enough to damage",len(b)>16000,len(b))
    c.put("/api/keys/password",{"password":PW,"new":""}); check("the password can go away",c.status==200 and not c.get("/api/keys")["password_at"]); save()
    print("FILE",p); print("CODE",d["code"])
if phase=="raw":
    s=open("/tmp/dump.sql").read(); check("the database shows no secret",not [x for x in [*SECRETS.values(),d["totp"]] if x in s],[x for x in SECRETS.values() if x in s])
    check("nor the code, nor the key",d["code"] not in s and "AGE-SECRET" not in s); check("they are there, sealed",s.count(f"enc1:{d['id']}:")>=10,s.count("enc1:"))
if phase=="lost":
    x=C(); x.post("/api/auth/login",{"email":"admin@example.test","password":PW}); r=x.post("/api/auth/2fa",{"code":pyotp.TOTP(d["totp"]).now()}); check("the codes of the app say why they don't work",x.status==401 and "recovery codes" in json.dumps(r),r)
    x.post("/api/auth/2fa",{"code":d["rc"][0]}); check("a saved code lets people in",x.status==200,x.status); c=x
    time.sleep(6); check("the radio is on air",c.get("/api/public/demo/nowplaying")["online"]); check("the panel knows",c.get("/api/me")["locked"] is True)
    k=c.get("/api/keys"); kinds={x["kind"] for x in k["locked"]}; check("it lists what is locked",kinds>={"live_videos","webhooks","relays","users","smtp","turn"} and k["id"]!=d["id"] and k["hint"]=="code",k)
    r=c.put(f"{S}/lives/{d['live']}",{**next(l for l in c.get(S+"/lives") if l["id"]==d["live"]),"address":f"rtmp://{ME}:1999/live","is_enabled":True}); check("a live without its key says why it doesn't start",c.status==400 and "locked" in json.dumps(r),r)
    check("the integration doesn't send the sealed text",not hook() and "enc1" not in "".join(H.seen),H.seen)
    for p in (S+"/webhooks",S+"/lives",S+"/relays",S+"/bots","/api/settings","/api/storage","/api/users","/api/me"): r=json.dumps(c.get(p)); check(f"nor does {p.split('/')[-1]} show it","enc1" not in r,r[max(0,r.find("enc1")-60):][:120])
    r=c.post("/api/keys/unlock",{"secret":"0000-0000-0000-0000-0000-0000-0000"}); check("a wrong code opens nothing",c.status==400,r)
    r=c.post("/api/keys/unlock",{"secret":d["code"].lower().replace("-"," ")}); check("the right one opens everything, even written badly",c.status==200 and r["locked"]==[] and r["id"]==d["id"],r)
    check("the integration works again",hook(),H.seen); check("the panel is quiet",c.get("/api/me")["locked"] is False)
    x=C(); x.post("/api/auth/login",{"email":"admin@example.test","password":PW}); x.post("/api/auth/2fa",{"code":pyotp.TOTP(d["totp"]).now()}); check("and so do the codes of the app",x.status==200,x.status)
    c.post("/api/me/2fa/disable",{"password":PW},want=200)
if phase=="old":
    s=open("/tmp/dump.sql").read(); check("a value written by an older version gets sealed at the start","typed-by-an-old-version" not in s and f"enc1:{d['id']}:" in s)
    k=code("change"); check("the key can be changed",c.status==200 and k["code"]!=d["code"],k); n=c.get("/api/keys"); check("everything moves to the new one",n["id"]!=d["id"] and n["locked"]==[] and hook(),n)
    c.put("/api/settings",{"instance_name":"After the backup"},want=200)
if phase=="untouched":
    r=dict(l.split(": ",1) for l in open("/tmp/restores").read().splitlines() if ": " in l); print("  ",r)
    check("without a code: refused, saying why","key that isn't on this server" in r.get("without",""),r); check("wrong code: the same","key that isn't on this server" in r.get("wrong",""),r); check("damaged: refused","damaged" in r.get("damaged",""),r)
    check("a file that wants to start a program: refused, and it didn't","restricted" in r.get("hostile","") and "broken-in" not in r.get("left","broken-in"),r)
    check("and nothing was touched",c.get("/api/settings")["instance_name"]=="After the backup"); check("the radio is on air",c.get("/api/public/demo/nowplaying")["online"])
    k=c.get("/api/keys"); check("here everything is locked again",k["locked"],k); c.post("/api/keys/give-up",{"password":PW}); k=c.get("/api/keys"); check("who has no code starts over",c.status==200 and k["locked"]==[],k)
    h=next(w for w in c.get(S+"/webhooks") if w["id"]==d["hook"]); check("what needed them is off and empty",not h["config"].get("password") and not h["is_enabled"],h); check("the rest is there",len(c.get(S+"/playlists"))>0)
if phase=="restored":
    check("the codes of the app work",c.get("/api/me").get("user"),c.status)
    check("the backup is back",c.get("/api/settings")["instance_name"]!="After the backup"); k=c.get("/api/keys"); check("with its key, and nothing locked",k["locked"]==[] and k["id"]==d["id"] and k["code_at"],k); check("the integration works",hook(),H.seen)
    time.sleep(6); check("on air",c.get("/api/public/demo/nowplaying")["online"])
    c.post("/api/me/2fa/disable",{"password":PW},want=200); c.put("/api/settings",{"backup_encrypt":False,"smtp_host":"","turn_url":""},want=200)
    for k in ("live","hook","relay"): c.delete(f"{S}/{'webhooks' if k=='hook' else k+'s'}/{d[k]}")
done()
