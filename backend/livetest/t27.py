"""Shows: their page, the alerts on the phone (here a fake service that opens them as a browser does) and the recordings that become episodes."""
from lib import *
import base64, datetime, http.server, threading, zoneinfo
from cryptography.hazmat.primitives.asymmetric import ec, utils
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.kdf.hkdf import HKDF
c=admin(); S="/api/stations/demo"; P="/api/public/demo"
b64=lambda b: base64.urlsafe_b64encode(b).decode().rstrip("="); un=lambda s: base64.urlsafe_b64decode(s+"="*(-len(s)%4))
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
for k in ("shows","podcasts"):
    for x in c.get(f"{S}/{k}"): c.delete(f"{S}/{k}/{x['id']}")
for x in c.get(S+"/playlists"):
    if x["name"]=="Night": c.delete(f"{S}/playlists/{x['id']}")
for x in c.get(S+"/streamers"):
    if x["username"]=="tester27": c.delete(f"{S}/streamers/{x['id']}")
st=c.get(S); st["enable_streamers"]=st["enable_public_page"]=True; st["broadcast"]["record_streams"]=True; c.put(S,st)
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])

# a browser: its keys, and the service that receives for it
PRIV=ec.generate_private_key(ec.SECP256R1()); PUB=PRIV.public_key().public_bytes(serialization.Encoding.X962,serialization.PublicFormat.UncompressedPoint); AUTH=os.urandom(16)
got=[]; answer=[201]
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s): got.append((s.path,dict(s.headers),s.rfile.read(int(s.headers["Content-Length"])))); s.send_response(answer[0]); s.end_headers()
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9101),H).serve_forever,daemon=True).start()
def opened(m):
    b=m[2]; salt,pub,ct=b[:16],b[21:86],b[86:]; k=lambda s,i,info,n: HKDF(hashes.SHA256(),n,s,info).derive(i)
    ikm=k(AUTH,PRIV.exchange(ec.ECDH(),ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(),pub)),b"WebPush: info\0"+PUB+pub,32)
    return json.loads(AESGCM(k(salt,ikm,b"Content-Encoding: aes128gcm\0",16)).decrypt(k(salt,ikm,b"Content-Encoding: nonce\0",12),ct,None).rstrip(b"\0")[:-1])
sub={"endpoint":"http://openregia-ci-tool:9101/one","keys":{"p256dh":b64(PUB),"auth":b64(AUTH)}}

print("== a show")
now=datetime.datetime.now(zoneinfo.ZoneInfo(st["timezone"])); a=now+datetime.timedelta(minutes=2); e=a+datetime.timedelta(hours=1); hm=lambda d: d.hour*100+d.minute
pl=c.post(S+"/playlists",{"name":"Night","schedule":[{"start_time":hm(a),"end_time":hm(e),"days":[]}]}); dj=c.post(S+"/streamers",{"username":"tester27","password":"secret999","display_name":"Marta","is_active":True},want=201)
sh=c.post(S+"/shows",{"name":" The night ","text":"Music and talk","hosts":["Marta"," Marta ","Leo",""],"playlists":[pl["id"],99999],"streamers":[dj["id"]]}); check("added",c.status in (200,201) and sh["name"]=="The night" and sh["hosts"]==["Marta","Leo"] and sh["playlists"]==[pl["id"]],sh)
check("off by default: publishing the recordings",sh["auto_publish"] is False and sh["alerts"] is True,sh); c.post(S+"/shows",{"name":" "}); check("a name is needed",c.status==400,c.status)
v=C(); l=v.get(P+"/shows"); check("on the public page",len(l)==1 and l[0]["hosts"]==["Marta","Leo"] and len(l[0]["times"])>=7 and not l[0]["on_air"],l); check("the page knows there are some",v.get(P)["shows"]==1)
check("nothing private in it",not {"playlists","streamers","followers","auto_publish"}&set(l[0]),l[0].keys()); s=[x for x in v.get(P+"/schedule") if x.get("show")==sh["id"]]; check("the schedule has its name",s and all(x["title"]=="The night" for x in s),s[:1])
png=subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=red:s=300x300","-frames:v","1","-f","image2","-c:v","png","-"],capture_output=True).stdout
c.post(f"{S}/shows/{sh['id']}/art",raw=png); check("picture",c.status==200,c.status); v.get(f"{P}/shows/{sh['id']}/art.jpg"); check("the picture is public",v.status==200 and v.headers.get("Content-Type")=="image/jpeg",v.headers)
h=v.get(f"/demo/show/{sh['id']}"); h=h.decode() if isinstance(h,bytes) else str(h); check("preview of the link","The night, " in h and f"manifest.webmanifest?show={sh['id']}" in h,h[:600]); check("installed, it opens the show",v.get(f"{P}/manifest.webmanifest?show={sh['id']}")["start_url"]==f"/demo/show/{sh['id']}")

print("== alerts")
key=v.get(P+"/alerts")["key"]; check("the key is the same every time",len(un(key))==65 and v.get(P+"/alerts")["key"]==key)
v.post(P+"/alerts",{**sub,"endpoint":"https://evil.example/x","show":sh["id"],"on":True}); check("not to any address",v.status==400,v.status); v.post(P+"/alerts",{**sub,"show":99999,"on":True}); check("not to a show that isn't there",v.status==404,v.status)
r=v.post(P+"/alerts",{**sub,"show":sh["id"],"on":True}); check("follows it",r=={"shows":[sh["id"]]},r); check("remembers it",v.post(P+"/alerts",sub)=={"shows":[sh["id"]]}); check("one follower",c.get(S+"/shows")[0]["followers"]==1)
r=wait(lambda: got,200); check("arrives when the show starts",len(got)==1 and datetime.datetime.now(now.tzinfo)>=a.replace(second=0,microsecond=0),len(got)); m=opened(got[0]); check("the browser can read it",m["title"]=="The night" and m["url"]==f"/demo/show/{sh['id']}" and m["body"],m)
hd=got[0][1]; tok=hd["Authorization"].split("t=")[1].split(",")[0]; x,y,z=tok.split("."); sig=un(z)
ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(),un(key)).verify(utils.encode_dss_signature(int.from_bytes(sig[:32]),int.from_bytes(sig[32:])),f"{x}.{y}".encode(),ec.ECDSA(hashes.SHA256()))
cl=json.loads(un(y)); check("signed for that service",cl["aud"]=="http://openregia-ci-tool:9101" and time.time()<cl["exp"]<time.time()+86400,cl); check("how long it is worth it",hd.get("Ttl") or hd.get("TTL"),hd)
time.sleep(65); check("only once",len(got)==1,len(got))
if c.get(S+"/overview")["live"] is None: check("on air",v.get(f"{P}/shows/{sh['id']}")["on_air"] is True)

print("== a live show of its DJ")
c.put(f"{S}/shows/{sh['id']}",{**c.get(S+"/shows")[0],"playlists":[]})
other=c.post(S+"/shows",{"name":"Marta alone","streamers":[dj["id"]]}); v.post(P+"/alerts",{**sub,"show":other["id"],"on":True})
def live(sec):
    p=subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=440:d={sec}","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://tester27:secret999@{HOST}:8000/demo"],capture_output=True); return p
x=live(12); check("alert for the show that had none",wait(lambda: len(got)>1,20) and [opened(g)["title"] for g in got[1:]]==["Marta alone"],(x.stderr[-300:],[opened(g)["title"] for g in got[1:]]))
rec=wait(lambda: [r for r in c.get(f"{S}/shows/{other['id']}/recordings") if r["end"]],30); check("the recording is there",rec and rec[0]["host"]=="Marta" and rec[0]["size"]>50000 and not rec[0]["episode"],rec)
ep=c.post(f"{S}/shows/{other['id']}/recordings/{rec[0]['id']}"); check("becomes an episode",c.status==200 and ep["podcast"],ep); c.post(f"{S}/shows/{other['id']}/recordings/{rec[0]['id']}"); check("only once",c.status==400,c.status)
pub=v.get(f"{P}/shows/{other['id']}"); check("the page of the show has it",pub["podcast"]==ep["podcast"] and pub["episodes"]==1,pub); e1=v.get(f"{P}/podcasts/{ep['podcast']}"); check("in its podcast",e1["podcast"]["title"]=="Marta alone" and e1["episodes"][0]["title"].startswith("Marta alone, ") and e1["episodes"][0]["length"]>8,e1)
a1=v.get("/api/"+e1["episodes"][0]["audio"].split("/api/",1)[1]); check("and it can be heard",v.status==200 and len(a1)>50000,v.status)
check("the recording stays",any(r["episode"] for r in c.get(f"{S}/shows/{other['id']}/recordings")))
c.put(f"{S}/shows/{other['id']}",{**next(y for y in c.get(S+"/shows") if y["id"]==other["id"]),"auto_publish":True}); live(12); check("by itself, when asked",wait(lambda: v.get(f"{P}/shows/{other['id']}")["episodes"]==2,30)); check("no new alert after a short break",len(got)==2,len(got))

print("== leaving")
v.post(P+"/alerts",{**sub,"show":other["id"],"on":False}); check("stops following",v.post(P+"/alerts",sub)=={"shows":[sh["id"]]}); c.delete(f"{S}/shows/{sh['id']}"); check("a deleted show takes its followers away",v.post(P+"/alerts",sub)=={"shows":[]}); check("the podcast stays",any(p["id"]==ep["podcast"] for p in c.get(S+"/podcasts")))
for k in ("shows","podcasts"):
    for x in c.get(f"{S}/{k}"): c.delete(f"{S}/{k}/{x['id']}")
c.delete(f"{S}/playlists/{pl['id']}"); c.delete(f"{S}/streamers/{dj['id']}"); done()
