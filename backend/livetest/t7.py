"""Remote storage, SFTP server, podcasts, integrations, relays, reports."""
from lib import *
import threading, http.server, uuid, paramiko, xml.dom.minidom, io, email, re, base64, queue, hashlib
from datetime import datetime, timedelta, timezone
from aiosmtpd.controller import Controller
c=admin(); S="/api/stations/demo"; ME=os.popen("hostname -i").read().split()[0]; os.makedirs("snd",exist_ok=True)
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

print("== SFTP server")
r=c.post(S+"/sftp-users",{"username":"t7-music","password":"sample-T7-2026"}); check("user created",c.status==201,r); uid=r.get("id")
HOST_=HOST
def sftp(user="t7-music",pw="sample-T7-2026",key=None):
    t=paramiko.Transport((HOST_,2022)); t.connect(username=user,password=pw if not key else None,pkey=key); return t,paramiko.SFTPClient.from_transport(t)
t,f=sftp(); ls=f.listdir("/"); check("I see the station's folders","Demo" in ls,ls)
mk("sf.mp3","Uploaded over SFTP","T7 Band"); f.mkdir("/T7 folder") if "T7 folder" not in ls else None; f.put("snd/sf.mp3","/T7 folder/àccent.mp3")
check("the file enters the library by itself",wait(lambda:c.get(S+"/media?q=Uploaded over SFTP")["total"]==1))
f.rename("/T7 folder/àccent.mp3","/T7 folder/new name.mp3"); check("renamed",wait(lambda:[x for x in c.get(S+"/media?q=Uploaded over SFTP")["files"] if x["path"].endswith("new name.mp3")]),c.get(S+"/media?q=Uploaded over SFTP"))
for p in ("/../../etc/passwd","../../../etc/passwd","/../demo/../../openregia.log"):
    try: f.open(p).read(10); check("outside the folder: "+p,False)
    except Exception: check("outside the folder: "+p,True)
try: f.symlink("/etc","/T7 folder/link"); f.listdir("/T7 folder/link"); check("no symbolic links",False)
except Exception: check("no symbolic links",True)
f.remove("/T7 folder/new name.mp3"); f.rmdir("/T7 folder"); check("deleted: it disappears from the library",wait(lambda:c.get(S+"/media?q=Uploaded over SFTP")["total"]==0))
try:
    ch=t.open_session(); ch.exec_command("id"); out=ch.recv(100); check("no commands",out==b"",out)
except Exception: check("no commands",True)
t.close()
try: sftp(pw="wrong"); check("wrong password rejected",False)
except paramiko.AuthenticationException: check("wrong password rejected",True)
k=paramiko.RSAKey.generate(2048); r=c.put(S+f"/sftp-users/{uid}",{"public_keys":f"{k.get_name()} {k.get_base64()} t7"}); check("public key saved",c.status==200,r)
try: t,f=sftp(key=k); check("I get in with the key","Demo" in f.listdir("/")); t.close()
except Exception as e: check("I get in with the key",False,e)

print("== S3 storage")
srv=subprocess.Popen(["moto_server","-H","0.0.0.0","-p","5555"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(4)
import boto3; b3=boto3.client("s3",endpoint_url="http://127.0.0.1:5555",aws_access_key_id="key",aws_secret_access_key="s3cret",region_name="eu-south-1"); b3.create_bucket(Bucket="radio",CreateBucketConfiguration={"LocationConstraint":"eu-south-1"})
s3={"type":"media","name":"t7 s3","adapter":"s3","path":"music","s3_endpoint":f"http://{ME}:5555","s3_region":"eu-south-1","s3_bucket":"radio","s3_access_key":"key","secret_key":"s3cret","s3_path_style":True}
r=c.post("/api/storage",{**s3,"s3_bucket":"nothere"}); check("missing bucket: clear error",c.status==400,r); print("   ",r.get("error"))
r=c.post("/api/storage",s3); check("S3 storage created",c.status==200,r); sid=r.get("id"); check("the secret never comes back","s3cret" not in json.dumps(c.get("/api/storage")))
r=c.post("/api/stations",{"name":"T7 remote"}); check("station created",c.status in (200,201),r); T="/api/stations/"+r["short_name"]
r=c.put(T,{"media_storage_id":sid}); check("station on S3",c.status==200,r)
r=chunks(T+"/media/upload",mk("on-s3.mp3","Track in S3","Cloud",25),dir="High"); check("uploaded to S3",r.get("done"),r); m=r.get("media",{})
o=[x["Key"] for x in b3.list_objects_v2(Bucket="radio").get("Contents",[])]; check("the file is in the bucket",any(x.endswith("on-s3.mp3") for x in o),o)
b3.upload_file("snd/sf.mp3","radio","music/High/from outside.mp3"); r=c.post(T+"/media/rescan"); check("file added from outside found",wait(lambda:c.get(T+"/media?q=Uploaded over SFTP")["total"]==1),c.get(T+"/media?dir=High"))
r=c.post(T+"/media/rename",{"from":"High","name":"Low"}); o=[x["Key"] for x in b3.list_objects_v2(Bucket="radio").get("Contents",[])]; check("folder renamed on S3",c.status==200 and "music/Low/on-s3.mp3" in o,o)
r=c.get(T+f"/media/{m.get('id')}/audio"); check("listening from the management area",c.status==200 and len(r)>50000,c.status)
pls=c.get(T+"/playlists"); p=pls[0] if pls else c.post(T+"/playlists",{"name":"Everything","is_enabled":True}); c.post(T+f"/playlists/{p['id']}/songs",{"ids":[x["id"] for x in c.get(T+"/media?q=%20")["files"]] or [m.get("id")]})
c.post(T+"/start",{}); check("the music on S3 goes on air",wait(lambda:"Track in S3" in json.dumps(c.get("/api/public/"+T.split("/")[-1]+"/nowplaying").get("now") or {}) or "Uploaded over SFTP" in json.dumps(c.get("/api/public/"+T.split("/")[-1]+"/nowplaying").get("now") or {}),40),c.get("/api/public/"+T.split("/")[-1]+"/nowplaying"))
r=c.delete(f"/api/storage/{sid}"); check("storage in use can't be deleted",c.status==400,r)
bk=c.post("/api/storage",{**s3,"name":"t7 backup","type":"backup","path":"copies"}); r=c.post("/api/backups",{"storage_id":bk["id"]}); check("backup on S3",c.status==200,r); o=[x["Key"] for x in b3.list_objects_v2(Bucket="radio",Prefix="copies").get("Contents",[])]; check("copy found",len(o)==1 and o[0].endswith(".tar.gz"),o)

print("== podcast")
r=c.post(S+"/podcasts",{"title":"t7 “Test” & more","description":"Line <b>one</b>\nLine two","email":"podcast@example.test","categories":["Music","Technology"]}); check("created",c.status==201,r); P=r["id"]; B=S+f"/podcasts/{P}"
r=c.post(B+"/episodes",{"title":"First & only","description":"Text","season":1,"number":1}); e1=r["id"]; check("without audio it isn't published",not r["is_published"],r)
r=chunks(B+f"/episodes/{e1}/audio",mk("ep.mp3","x","y",30)); check("audio uploaded",r.get("done") and 29<r["episode"]["length"]<31,r)
fut=(datetime.now(timezone.utc)+timedelta(days=2)).isoformat(); r=c.post(B+"/episodes",{"title":"Future","publish_at":fut}); e2=r["id"]; chunks(B+f"/episodes/{e2}/audio","snd/ep.mp3")
feed=C().get(f"/demo/podcast/{P}/feed"); x=None
try: x=xml.dom.minidom.parseString(feed); check("valid RSS",True)
except Exception as e: check("valid RSS",False,(e,feed[:300]))
if x:
    it=x.getElementsByTagName("item"); check("only the episode already out",len(it)==1,len(it)); enc=it[0].getElementsByTagName("enclosure")[0]; print("   ",enc.toxml()); check("title with special characters",x.getElementsByTagName("title")[0].firstChild.data=="t7 “Test” & more")
    check("fields for podcast apps",all(x.getElementsByTagName(t) for t in ("itunes:author","itunes:image","itunes:category","itunes:explicit","itunes:owner","itunes:duration","guid","pubDate","atom:link")))
    u=urllib.parse.urlparse(enc.getAttribute("url")).path; a=C(); b=a.req("GET",u); check("audio can be downloaded, declared length is right",a.status==200 and len(b)==int(enc.getAttribute("length")),(a.status,len(b))); a.req("GET",u,headers={"Range":"bytes=100-199"}); check("listening from the middle (Range)",a.status==206,a.status)
    w=C().get(f"/api/public/demo/podcasts/{P}")["podcast"]["download"]; c.put(S+f"/podcasts/{P}",{"allow_download":True}); check("the download button is off until asked for",w is False and C().get(f"/api/public/demo/podcasts/{P}")["podcast"]["download"] is True,w)
c.put(S+f"/podcasts/{P}",{"is_enabled":False}); a=C(); a.get(f"/demo/podcast/{P}/feed"); check("podcast turned off: feed 404",a.status==404,a.status); c.put(S+f"/podcasts/{P}",{"is_enabled":True})

print("== integrations")
got=queue.Queue()
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s): b=s.rfile.read(int(s.headers.get("Content-Length",0))); got.put((s.path,dict(s.headers),b)); s.send_response(500 if s.path=="/broken" else 200); s.end_headers(); s.wfile.write(b"{}")
    def do_GET(s):
        if s.path.startswith("/status-json.xsl"): b=json.dumps({"icestats":{"source":{"listenurl":"http://x/external","listeners":7}}}).encode(); s.send_response(200); s.end_headers(); s.wfile.write(b)
        elif s.path.startswith("/admin"): s.send_response(200); s.end_headers(); s.wfile.write(b"<icestats><source mount='/external'><Listeners>7</Listeners></source></icestats>")
        else: got.put((s.path,dict(s.headers),b"")); s.send_response(200); s.end_headers()
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",9099),H).serve_forever,daemon=True).start()
types={x["type"]:x for x in c.get("/api/webhook-types")["types"]}; print("   ",list(types))
print("   ",json.dumps(types["generic"],ensure_ascii=False)[:600])
r=c.post(S+"/webhooks",{"name":"t7 generic","type":"generic","is_enabled":True,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9099/ok"}}); check("created",c.status==201,r); w=r.get("id")
r=c.post(S+f"/webhooks/{w}/test"); check("test passed",c.status==200,r); g=got.get(timeout=5); check("data received",b"now" in g[2],g[2][:200])
while not got.empty(): got.get()
c.post(S+"/skip",{}); 
try: g=got.get(timeout=30); check("fires when the track changes",json.loads(g[2]).get("now") is not None or b"now" in g[2],g[2][:200])
except queue.Empty: check("fires when the track changes",False,"nothing in 30 s")
r=c.post(S+"/webhooks",{"name":"t7 broken","type":"generic","is_enabled":False,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9099/broken"}}); r=c.post(S+f"/webhooks/{r['id']}/test"); check("server error reported",c.status==400,r); print("   ",r)
r=c.post(S+"/webhooks",{"name":"t7 bad","type":"generic","triggers":["song_changed"],"config":{"url":"not-an-address"}}); check("invalid address refused",c.status==400,r)
r=c.post(S+"/webhooks",{"name":"t7 ntfy","type":"ntfy","is_enabled":False,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9099/channel","message":"Now: {{ now.artist }}"}}); print("   ntfy",c.status,str(r)[:200])
if c.status==201:
    r=c.post(S+f"/webhooks/{r['id']}/test"); 
    try: g=got.get(timeout=8); print("   ",g[0],g[2][:200]); check("ntfy received, placeholders with spaces",b"{{" not in g[2],g[2])
    except queue.Empty: check("ntfy received",False,r)

print("== email")
mails=[]
class MH:
    async def handle_DATA(s,server,session,env): mails.append(env); return "250 OK"
ct=Controller(MH(),hostname="0.0.0.0",port=2525); ct.start()
st=c.get("/api/settings"); old={k:st.get(k) for k in st if "smtp" in k or "mail" in k}; print("   ",old)
c.put("/api/settings",{"smtp_host":ME,"smtp_port":2525,"smtp_from":"openregia@example.test","smtp_secure":False,"smtp_user":"","base_url":"http://radio.example.test"}); r=c.post("/api/settings/test-email",{"to":"me@example.test"}); check("test email",c.status==200 and len(mails)==1,(r,len(mails)))
r=c.post("/api/users",{"name":"t7","email":"t7-mail@example.test","password":"sample-T7-2026"}); a=C(); a.post("/api/auth/forgot",{"email":"t7-mail@example.test"}); wait(lambda:len(mails)>=2,8)
if len(mails)>=2:
    msg=email.message_from_bytes(mails[-1].content); body="".join((p.get_payload(decode=True) or b"").decode() for p in msg.walk() if not p.is_multipart()); l=re.search(r"http://radio\.example\.test\S*?token=([\w-]+)",body); check("recovery link",bool(l),body[:300])
    if l:
        a.post("/api/auth/reset",{"token":l[1],"password":"changed-2026"}); check("password reset",a.status==200,a.status); a.post("/api/auth/reset",{"token":l[1],"password":"changed-2027"}); check("the link works once",a.status==400,a.status)
        a.post("/api/auth/login",{"email":"t7-mail@example.test","password":"changed-2026"}); check("I get in with the new password",a.status==200)
else: check("recovery email",False)
c.delete(f"/api/users/{r['id']}"); c.put("/api/settings",{"smtp_host":"","base_url":""}); ct.stop()

print("== external server")
r=c.post(S+"/relays",{"display_name":"t7 external","type":"icecast","url":f"http://{ME}:9099","mount":"/external","is_visible":True}); check("created",c.status==201,r)
check("listeners read and added up",wait(lambda:c.get("/api/public/demo/nowplaying")["listeners"]["total"]>=7,75,2),(c.get(S+"/relays"),c.get("/api/public/demo/nowplaying")["listeners"]))
c.delete(S+f"/relays/{r['id']}")

print("== reports")
q="?from="+(datetime.now()-timedelta(days=6)).strftime("%Y-%m-%d")+"&to="+datetime.now().strftime("%Y-%m-%d")
r=c.get(S+"/reports/overview"+q); check("summary",r["summary"]["sessions"]>0 and len(r["series"])>=7,r.get("summary"))
r=c.get(S+"/reports/royalties"+q); print("   ",type(r),str(r)[:200])
for f_ in ("csv",): 
    r=c.get(S+"/reports/timeline"+q+"&format=csv"); check("history CSV",isinstance(r,bytes) and r.count(b"\n")>3,str(r)[:200]); r=c.get(S+"/reports/listeners"+q+"&format=csv"); check("listeners CSV",isinstance(r,bytes) and r.count(b"\n")>3,str(r)[:200])
srv.kill()
c.delete(T+"?files=1&confirm="+T.split("/")[-1])
for x in c.get(S+"/webhooks"):
    if x["name"].startswith("t7"): c.delete(S+f"/webhooks/{x['id']}")
for x in c.get(S+"/podcasts"):
    if x["title"].startswith("t7"): c.delete(S+f"/podcasts/{x['id']}")
for x in c.get("/api/storage"):
    if x["name"].startswith("t7"): c.delete(f"/api/storage/{x['id']}")
done()
