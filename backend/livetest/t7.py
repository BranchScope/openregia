"""Archivi remoti, server SFTP, podcast, integrazioni, relay, report."""
from lib import *
import threading, http.server, uuid, paramiko, xml.dom.minidom, io, email, re, base64, queue, hashlib
from datetime import datetime, timedelta, timezone
from aiosmtpd.controller import Controller
c=admin(); S="/api/stations/radio-prova"; ME=os.popen("hostname -i").read().split()[0]; os.makedirs("snd",exist_ok=True)
def mk(name,title,artist,sec=12,f=440,extra=[]):
    p=f"snd/{name}"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency={f}:sample_rate=44100:duration={sec}","-metadata",f"title={title}","-metadata",f"artist={artist}",*extra,p],check=True); return p
def chunks(url,p,size=90000,**q):
    b=open(p,"rb").read(); i=str(uuid.uuid4()); o=0; r=None
    while o<len(b):
        r=c.req("POST",url+"?"+urllib.parse.urlencode({"id":i,"offset":o,"total":len(b),"name":os.path.basename(p),**q}),raw=b[o:o+size]); o+=size
        if c.status!=200: return r
    return r
def wait(f,t=25,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
for x in c.get(S+"/sftp-users"): c.delete(S+f"/sftp-users/{x['id']}")
for x in c.get(S+"/webhooks"):
    if x["name"].startswith("t7"): c.delete(S+f"/webhooks/{x['id']}")
for x in c.get(S+"/relays"): c.delete(S+f"/relays/{x['id']}")
for x in c.get(S+"/podcasts"):
    if x["title"].startswith("t7"): c.delete(S+f"/podcasts/{x['id']}")
for x in c.get("/api/stations"):
    if x["short_name"].startswith("t7"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
for x in c.get("/api/storage"):
    if x["name"].startswith("t7"): c.delete(f"/api/storage/{x['id']}")

print("== server SFTP")
r=c.post(S+"/sftp-users",{"username":"t7-musica","password":"prova-T7-2026"}); check("utente creato",c.status==201,r); uid=r.get("id")
HOST_=HOST
def sftp(user="t7-musica",pw="prova-T7-2026",key=None):
    t=paramiko.Transport((HOST_,2022)); t.connect(username=user,password=pw if not key else None,pkey=key); return t,paramiko.SFTPClient.from_transport(t)
t,f=sftp(); ls=f.listdir("/"); check("vedo le cartelle della stazione","Dimostrazione" in ls,ls)
mk("sf.mp3","Caricato via SFTP","Gruppo T7"); f.mkdir("/T7 cartella") if "T7 cartella" not in ls else None; f.put("snd/sf.mp3","/T7 cartella/àccento.mp3")
check("il file entra in libreria da solo",wait(lambda:c.get(S+"/media?q=Caricato via SFTP")["total"]==1))
f.rename("/T7 cartella/àccento.mp3","/T7 cartella/nuovo nome.mp3"); check("rinominato",wait(lambda:[x for x in c.get(S+"/media?q=Caricato via SFTP")["files"] if x["path"].endswith("nuovo nome.mp3")]),c.get(S+"/media?q=Caricato via SFTP"))
for p in ("/../../etc/passwd","../../../etc/passwd","/../radio-prova/../../openregia.log"):
    try: f.open(p).read(10); check("fuori dalla cartella: "+p,False)
    except Exception: check("fuori dalla cartella: "+p,True)
try: f.symlink("/etc","/T7 cartella/link"); f.listdir("/T7 cartella/link"); check("niente collegamenti simbolici",False)
except Exception: check("niente collegamenti simbolici",True)
f.remove("/T7 cartella/nuovo nome.mp3"); f.rmdir("/T7 cartella"); check("cancellato: sparisce dalla libreria",wait(lambda:c.get(S+"/media?q=Caricato via SFTP")["total"]==0))
try:
    ch=t.open_session(); ch.exec_command("id"); out=ch.recv(100); check("nessun comando",out==b"",out)
except Exception: check("nessun comando",True)
t.close()
try: sftp(pw="sbagliata"); check("password errata respinta",False)
except paramiko.AuthenticationException: check("password errata respinta",True)
k=paramiko.RSAKey.generate(2048); r=c.put(S+f"/sftp-users/{uid}",{"public_keys":f"{k.get_name()} {k.get_base64()} t7"}); check("chiave pubblica salvata",c.status==200,r)
try: t,f=sftp(key=k); check("entro con la chiave","Dimostrazione" in f.listdir("/")); t.close()
except Exception as e: check("entro con la chiave",False,e)

print("== archivio S3")
srv=subprocess.Popen(["moto_server","-H","0.0.0.0","-p","5555"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(4)
import boto3; b3=boto3.client("s3",endpoint_url="http://127.0.0.1:5555",aws_access_key_id="chiave",aws_secret_access_key="segreto",region_name="eu-south-1"); b3.create_bucket(Bucket="radio",CreateBucketConfiguration={"LocationConstraint":"eu-south-1"})
s3={"type":"media","name":"t7 s3","adapter":"s3","path":"musica","s3_endpoint":f"http://{ME}:5555","s3_region":"eu-south-1","s3_bucket":"radio","s3_access_key":"chiave","secret_key":"segreto","s3_path_style":True}
r=c.post("/api/storage",{**s3,"s3_bucket":"inesistente"}); check("contenitore inesistente: errore chiaro",c.status==400,r); print("   ",r.get("error"))
r=c.post("/api/storage",s3); check("archivio S3 creato",c.status==200,r); sid=r.get("id"); check("il segreto non torna indietro","segreto" not in json.dumps(c.get("/api/storage")))
r=c.post("/api/stations",{"name":"T7 remota"}); check("stazione creata",c.status in (200,201),r); T="/api/stations/"+r["short_name"]
r=c.put(T,{"media_storage_id":sid}); check("stazione su S3",c.status==200,r)
r=chunks(T+"/media/upload",mk("su-s3.mp3","Brano in S3","Nuvola",25),dir="Alta"); check("caricato su S3",r.get("done"),r); m=r.get("media",{})
o=[x["Key"] for x in b3.list_objects_v2(Bucket="radio").get("Contents",[])]; check("il file è nel contenitore",any(x.endswith("su-s3.mp3") for x in o),o)
b3.upload_file("snd/sf.mp3","radio","musica/Alta/da fuori.mp3"); r=c.post(T+"/media/rescan"); check("file aggiunto da fuori trovato",wait(lambda:c.get(T+"/media?q=Caricato via SFTP")["total"]==1),c.get(T+"/media?dir=Alta"))
r=c.post(T+"/media/rename",{"from":"Alta","name":"Bassa"}); o=[x["Key"] for x in b3.list_objects_v2(Bucket="radio").get("Contents",[])]; check("cartella rinominata su S3",c.status==200 and "musica/Bassa/su-s3.mp3" in o,o)
r=c.get(T+f"/media/{m.get('id')}/audio"); check("ascolto dal gestionale",c.status==200 and len(r)>50000,c.status)
pls=c.get(T+"/playlists"); p=pls[0] if pls else c.post(T+"/playlists",{"name":"Tutto","is_enabled":True}); c.post(T+f"/playlists/{p['id']}/songs",{"ids":[x["id"] for x in c.get(T+"/media?q=%20")["files"]] or [m.get("id")]})
c.post(T+"/start",{}); check("la musica in S3 va in onda",wait(lambda:"Brano in S3" in json.dumps(c.get("/api/public/"+T.split("/")[-1]+"/nowplaying").get("now") or {}) or "Caricato via SFTP" in json.dumps(c.get("/api/public/"+T.split("/")[-1]+"/nowplaying").get("now") or {}),40),c.get("/api/public/"+T.split("/")[-1]+"/nowplaying"))
r=c.delete(f"/api/storage/{sid}"); check("archivio in uso non eliminabile",c.status==400,r)
bk=c.post("/api/storage",{**s3,"name":"t7 backup","type":"backup","path":"copie"}); r=c.post("/api/backups",{"storage_id":bk["id"]}); check("backup su S3",c.status==200,r); o=[x["Key"] for x in b3.list_objects_v2(Bucket="radio",Prefix="copie").get("Contents",[])]; check("copia presente",len(o)==1 and o[0].endswith(".tar.gz"),o)

print("== podcast")
r=c.post(S+"/podcasts",{"title":"t7 «Prova» & altro","description":"Riga <b>uno</b>\nRiga due","email":"podcast@example.test","categories":["Music","Technology"]}); check("creato",c.status==201,r); P=r["id"]; B=S+f"/podcasts/{P}"
r=c.post(B+"/episodes",{"title":"Primo & unico","description":"Testo","season":1,"number":1}); e1=r["id"]; check("senza audio non è pubblicato",not r["is_published"],r)
r=chunks(B+f"/episodes/{e1}/audio",mk("ep.mp3","x","y",30)); check("audio caricato",r.get("done") and 29<r["episode"]["length"]<31,r)
fut=(datetime.now(timezone.utc)+timedelta(days=2)).isoformat(); r=c.post(B+"/episodes",{"title":"Futuro","publish_at":fut}); e2=r["id"]; chunks(B+f"/episodes/{e2}/audio","snd/ep.mp3")
feed=C().get(f"/radio-prova/podcast/{P}/feed"); x=None
try: x=xml.dom.minidom.parseString(feed); check("RSS valido",True)
except Exception as e: check("RSS valido",False,(e,feed[:300]))
if x:
    it=x.getElementsByTagName("item"); check("solo l'episodio già uscito",len(it)==1,len(it)); enc=it[0].getElementsByTagName("enclosure")[0]; print("   ",enc.toxml()); check("titolo con caratteri speciali",x.getElementsByTagName("title")[0].firstChild.data=="t7 «Prova» & altro")
    check("campi per le app di podcast",all(x.getElementsByTagName(t) for t in ("itunes:author","itunes:image","itunes:category","itunes:explicit","itunes:owner","itunes:duration","guid","pubDate","atom:link")))
    u=urllib.parse.urlparse(enc.getAttribute("url")).path; a=C(); b=a.req("GET",u); check("audio scaricabile, lunghezza dichiarata giusta",a.status==200 and len(b)==int(enc.getAttribute("length")),(a.status,len(b))); a.req("GET",u,headers={"Range":"bytes=100-199"}); check("ascolto da metà (Range)",a.status==206,a.status)
c.put(S+f"/podcasts/{P}",{"is_enabled":False}); a=C(); a.get(f"/radio-prova/podcast/{P}/feed"); check("podcast spento: feed 404",a.status==404,a.status); c.put(S+f"/podcasts/{P}",{"is_enabled":True})

print("== integrazioni")
got=queue.Queue()
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s): b=s.rfile.read(int(s.headers.get("Content-Length",0))); got.put((s.path,dict(s.headers),b)); s.send_response(500 if s.path=="/rotto" else 200); s.end_headers(); s.wfile.write(b"{}")
    def do_GET(s):
        if s.path.startswith("/status-json.xsl"): b=json.dumps({"icestats":{"source":{"listenurl":"http://x/esterno","listeners":7}}}).encode(); s.send_response(200); s.end_headers(); s.wfile.write(b)
        elif s.path.startswith("/admin"): s.send_response(200); s.end_headers(); s.wfile.write(b"<icestats><source mount='/esterno'><Listeners>7</Listeners></source></icestats>")
        else: got.put((s.path,dict(s.headers),b"")); s.send_response(200); s.end_headers()
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",9099),H).serve_forever,daemon=True).start()
types={x["type"]:x for x in c.get("/api/webhook-types")["types"]}; print("   ",list(types))
print("   ",json.dumps(types["generic"],ensure_ascii=False)[:600])
r=c.post(S+"/webhooks",{"name":"t7 generico","type":"generic","is_enabled":True,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9099/ok"}}); check("creato",c.status==201,r); w=r.get("id")
r=c.post(S+f"/webhooks/{w}/test"); check("prova riuscita",c.status==200,r); g=got.get(timeout=5); check("dati ricevuti",b"now" in g[2],g[2][:200])
while not got.empty(): got.get()
c.post(S+"/skip",{}); 
try: g=got.get(timeout=30); check("parte al cambio brano",json.loads(g[2]).get("now") is not None or b"now" in g[2],g[2][:200])
except queue.Empty: check("parte al cambio brano",False,"niente in 30 s")
r=c.post(S+"/webhooks",{"name":"t7 rotto","type":"generic","is_enabled":False,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9099/rotto"}}); r=c.post(S+f"/webhooks/{r['id']}/test"); check("errore del server riportato",c.status==400,r); print("   ",r)
r=c.post(S+"/webhooks",{"name":"t7 male","type":"generic","triggers":["song_changed"],"config":{"url":"non-un-indirizzo"}}); check("indirizzo non valido rifiutato",c.status==400,r)
r=c.post(S+"/webhooks",{"name":"t7 ntfy","type":"ntfy","is_enabled":False,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9099/canale","message":"Ora: {{ now.artist }}"}}); print("   ntfy",c.status,str(r)[:200])
if c.status==201:
    r=c.post(S+f"/webhooks/{r['id']}/test"); 
    try: g=got.get(timeout=8); print("   ",g[0],g[2][:200]); check("ntfy ricevuto, segnaposto con spazi",b"{{" not in g[2],g[2])
    except queue.Empty: check("ntfy ricevuto",False,r)

print("== email")
mails=[]
class MH:
    async def handle_DATA(s,server,session,env): mails.append(env); return "250 OK"
ct=Controller(MH(),hostname="0.0.0.0",port=2525); ct.start()
st=c.get("/api/settings"); old={k:st.get(k) for k in st if "smtp" in k or "mail" in k}; print("   ",old)
c.put("/api/settings",{"smtp_host":ME,"smtp_port":2525,"smtp_from":"openregia@example.test","smtp_secure":False,"smtp_user":"","base_url":"http://radio.example.test"}); r=c.post("/api/settings/test-email",{"to":"io@example.test"}); check("email di prova",c.status==200 and len(mails)==1,(r,len(mails)))
r=c.post("/api/users",{"name":"t7","email":"t7-posta@example.test","password":"prova-T7-2026"}); a=C(); a.post("/api/auth/forgot",{"email":"t7-posta@example.test"}); wait(lambda:len(mails)>=2,8)
if len(mails)>=2:
    msg=email.message_from_bytes(mails[-1].content); body="".join((p.get_payload(decode=True) or b"").decode() for p in msg.walk() if not p.is_multipart()); l=re.search(r"http://radio\.example\.test\S*?token=([\w-]+)",body); check("link di recupero",bool(l),body[:300])
    if l:
        a.post("/api/auth/reset",{"token":l[1],"password":"cambiata-2026"}); check("password reimpostata",a.status==200,a.status); a.post("/api/auth/reset",{"token":l[1],"password":"cambiata-2027"}); check("il link vale una volta",a.status==400,a.status)
        a.post("/api/auth/login",{"email":"t7-posta@example.test","password":"cambiata-2026"}); check("entro con la nuova password",a.status==200)
else: check("email di recupero",False)
c.delete(f"/api/users/{r['id']}"); c.put("/api/settings",{"smtp_host":"","base_url":""}); ct.stop()

print("== server esterno")
r=c.post(S+"/relays",{"display_name":"t7 esterno","type":"icecast","url":f"http://{ME}:9099","mount":"/esterno","is_visible":True}); check("creato",c.status==201,r)
check("ascoltatori letti e sommati",wait(lambda:c.get("/api/public/radio-prova/nowplaying")["listeners"]["total"]>=7,75,2),(c.get(S+"/relays"),c.get("/api/public/radio-prova/nowplaying")["listeners"]))
c.delete(S+f"/relays/{r['id']}")

print("== report")
q="?from="+(datetime.now()-timedelta(days=6)).strftime("%Y-%m-%d")+"&to="+datetime.now().strftime("%Y-%m-%d")
r=c.get(S+"/reports/overview"+q); check("riepilogo",r["summary"]["sessions"]>0 and len(r["series"])>=7,r.get("summary"))
r=c.get(S+"/reports/royalties"+q); print("   ",type(r),str(r)[:200])
for f_ in ("csv",): 
    r=c.get(S+"/reports/timeline"+q+"&format=csv"); check("CSV storico",isinstance(r,bytes) and r.count(b"\n")>3,str(r)[:200]); r=c.get(S+"/reports/listeners"+q+"&format=csv"); check("CSV ascoltatori",isinstance(r,bytes) and r.count(b"\n")>3,str(r)[:200])
srv.kill()
c.delete(T+"?files=1&confirm="+T.split("/")[-1])
for x in c.get(S+"/webhooks"):
    if x["name"].startswith("t7"): c.delete(S+f"/webhooks/{x['id']}")
for x in c.get(S+"/podcasts"):
    if x["title"].startswith("t7"): c.delete(S+f"/podcasts/{x['id']}")
for x in c.get("/api/storage"):
    if x["name"].startswith("t7"): c.delete(f"/api/storage/{x['id']}")
done()
