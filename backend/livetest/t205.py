"""The seasons of a show: the numbers of its episodes, the break with something else at its times, and whoever follows it told that it starts again."""
from lib import *
import datetime, http.server, re, threading, zoneinfo
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.kdf.hkdf import HKDF
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; v=C(); db=Pg()
b64=lambda b: base64.urlsafe_b64encode(b).decode().rstrip("=")
def wait(f,t=30,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for k,names in (("shows",("T205 night","T205 other")),("podcasts",("T205 night",)),("playlists",("T205 night","T205 instead"))):
        for x in c.get(f"{S}/{k}"):
            if (x.get("name") or x.get("title")) in names: c.delete(f"{S}/{k}/{x['id']}")
    for x in c.get(S+"/streamers"):
        if x["username"]=="t205": c.delete(f"{S}/streamers/{x['id']}")
clean(); old=c.get(S); off=14-datetime.datetime.now(datetime.timezone.utc).hour; zone=f"Etc/GMT{-off:+d}" if off else "UTC"; Z=zoneinfo.ZoneInfo(zone) # where it is two in the afternoon
c.put(S,{"timezone":zone,"enable_streamers":True,"enable_public_page":True,"broadcast":{**old["broadcast"],"record_streams":True}},want=200)
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
now=datetime.datetime.now(Z); day=lambda n: str((now+datetime.timedelta(days=n)).date()); hm=lambda h: (now.hour+h)%24*100
ms=[m["id"] for m in c.get(S+"/media?flat=1&limit=6")["files"]]
def pl(name,**o):
    p=c.post(S+"/playlists",{"name":name,"type":"default","order":"shuffle",**o}); c.post(f"{S}/playlists/{p['id']}/songs",{"ids":ms},want=200); return p
when=[{"start_time":hm(-1),"end_time":hm(2),"days":[]}]; night=pl("T205 night",schedule=when); other=pl("T205 instead",is_enabled=False)
dj=c.post(S+"/streamers",{"username":"t205","password":"secret999","display_name":"Ada","is_active":True},want=201)
sh=c.post(S+"/shows",{"name":"T205 night","playlists":[night["id"]],"streamers":[dj["id"]]}); X=f"{S}/shows/{sh['id']}"
put=lambda **o: c.put(X,{**c.get(X),**o})
def heard(h=0,d=0): # which playlists would play, from some hours and days away
    a=((now+datetime.timedelta(days=d)).replace(minute=0,second=0,microsecond=0)+datetime.timedelta(hours=h)).astimezone(datetime.timezone.utc); r=c.get(S+"/rehearsal?hours=1&from="+urllib.parse.quote(a.isoformat(),safe="")); return {x["playlist"] for x in r["items"] if x["at"][:19]>=a.isoformat()[:19] and x["kind"]=="track"} if c.status==200 else r
def week(n=0): return [x for x in c.get(f"{S}/calendar?from={day(n)}&to={day(n)}") if x["title"]=="T205 night"]

print("== without seasons nothing changes"); check("no seasons",sh["seasons"]==[] and not sh["break"],sh); check("it is in the calendar",[x["kind"] for x in week()]==["playlist"],week()); check("and it plays",heard(1)=={"T205 night"},heard(1))
print("== what cannot be")
for what,l in (("two that overlap",[{"number":1,"from":day(-9),"to":day(1)},{"number":2,"from":day(1)}]),("the same number twice",[{"number":1,"from":day(-9),"to":day(-5)},{"number":1,"from":day(1)}]),("the end before the beginning",[{"number":1,"from":day(9),"to":day(1)}]),("no day",[{"number":1}])):
    r=put(seasons=l); check("   "+what,c.status==400 and r.get("error"),(c.status,r))
print("== a break"); rest=[{"number":3,"from":day(-90),"to":day(-1),"first":1},{"number":4,"from":day(10),"to":"","first":21}]
r=put(seasons=rest); check("saved",c.status==200,r); b=c.get(X)["break"]; check("on a break, with the day it starts again",b and b["season"]==4 and b["back"][:10]==day(10) and b["timed"],b)
w=week(); check("the calendar says it in its place",[x["kind"] for x in w]==["break"] and w[0]["back"][:10]==day(10),w); check("its times go to the usual music","T205 night" not in heard(1),heard(1)); check("and when it is back it plays again",heard(1,10)=={"T205 night"},heard(1,10))
q=v.get(f"{P}/shows/{sh['id']}"); check("its page says so",q["break"]["back"][:10]==day(10) and not q["times"] and not q["on_air"],q); q=[x for x in v.get(P+"/schedule") if x["title"]=="T205 night"]; check("and the schedule of everybody",q and all(x["kind"]=="break" and x["show"]==sh["id"] for x in q),q[:2])
r=put(break_playlist=other["id"]); check("another playlist at its times",heard(1)=={"T205 instead"},heard(1)); check("only then",heard(4).isdisjoint({"T205 instead","T205 night"}),heard(4))
q=wait(lambda: [x for x in c.get(S+"/queue") if x["playlist_id"]==other["id"]],20); check("for real, in the queue",q,c.get(S+"/queue")); check("   and it says why",q and "T205 night" in " ".join(q[0].get("log") or []),q and q[0].get("log"))
two=c.post(S+"/shows",{"name":"T205 other","playlists":[night["id"]]}); put(break_playlist=0); check("what another show needs goes on",heard(1)=={"T205 night"},heard(1)); c.delete(f"{S}/shows/{two['id']}"); put(break_playlist=0)
c.put(f"{S}/streamers/{dj['id']}",{"enforce_schedule":True,"schedule":when}); T=lambda: [x for x in v.post(P+"/studio/shifts",{"user":"t205","password":"secret999"})["turns"]]; t=wait(lambda: T(),5); check("the first turn of its DJ is after the break",t and t[0]["start"][:10]==day(10) if t else True,t)
c.put(f"{S}/streamers/{dj['id']}",{"enforce_schedule":False,"schedule":[]})
a=next(x for x in c.get(S+"/activity?limit=30")["rows"] if x["target"]=="T205 night" and x["operation"]=="update"); put(seasons=[]); check("without seasons it is as before",[x["kind"] for x in week()]==["playlist"] and heard(1)=={"T205 night"} and not c.get(X)["break"],(week(),heard(1)))
a=next(x for x in c.get(S+"/activity?limit=5")["rows"] if x["target"]=="T205 night"); c.post(f"/api/changes/{a['change']}/undo",{}); check("and Undo brings the break back",c.status==200 and len(c.get(X)["seasons"])==2 and [x["kind"] for x in week()][:1]==["break"],(c.status,week()))

print("== the numbers of the episodes"); put(seasons=[{"number":3,"from":day(-90),"to":"","first":7}])
def live(sec=5,ago="1 hour"):
    subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=440:d={sec}","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://t205:secret999@{HOST}:8000/demo"],capture_output=True)
    r=wait(lambda: [x for x in c.get(X+"/recordings") if x["end"] and x["id"] not in seen])[0]; seen.add(r["id"]); db(f"UPDATE live_sessions SET started_at=started_at-interval '{ago}', ended_at=ended_at-interval '{ago}'+interval '30 minutes' WHERE id={r['id']}"); return r
seen=set(); one=live(ago="9 hours"); check("a test of a few seconds has no number",one["number"]==0,one); two=live(ago="1 hour")
e1=c.post(f"{X}/recordings/{one['id']}"); e2=c.post(f"{X}/recordings/{two['id']}"); l={x["id"]:(x["season"],x["number"]) for x in c.get(X+"/recordings")}; check("from the one it was told, one after the other",l=={one["id"]:(3,7),two["id"]:(3,8)},l)
feed=lambda: v.get(f"/demo/podcast/{e1['podcast']}/feed").decode(); f=feed(); check("they are in the feed","<itunes:season>3</itunes:season>" in f and {"<itunes:episode>7</itunes:episode>","<itunes:episode>8</itunes:episode>"}<=set(re.findall("<itunes:episode>.*?</itunes:episode>",f)),f[:800])
c.put(f"{X}/recordings/{two['id']}",{"season":3,"number":12},want=200); f=feed(); check("one put right is right there too","<itunes:episode>12</itunes:episode>" in f and "<itunes:episode>8</itunes:episode>" not in f); c.put(f"{X}/recordings/{two['id']}",{"season":-1,"number":12}); check("   not with any number",c.status==400,c.status)
three=live(ago="5 minutes"); c.post(f"{X}/recordings/{three['id']}"); l={x["id"]:x["number"] for x in c.get(X+"/recordings")}; check("who comes back a little later is still in the same episode",l[three["id"]]==12,l)

print("== it starts again")
PRIV=ec.generate_private_key(ec.SECP256R1()); PUB=PRIV.public_key().public_bytes(serialization.Encoding.X962,serialization.PublicFormat.UncompressedPoint); AUTH=os.urandom(16); got=[]
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s): got.append(s.rfile.read(int(s.headers["Content-Length"]))); s.send_response(201); s.end_headers()
    def log_message(s,*a): pass
http.server.ThreadingHTTPServer.allow_reuse_address=True; threading.Thread(target=http.server.ThreadingHTTPServer(("",9101),H).serve_forever,daemon=True).start()
def opened(b):
    salt,pub,ct=b[:16],b[21:86],b[86:]; k=lambda s,i,info,n: HKDF(hashes.SHA256(),n,s,info).derive(i)
    ikm=k(AUTH,PRIV.exchange(ec.ECDH(),ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(),pub)),b"WebPush: info\0"+PUB+pub,32); return json.loads(AESGCM(k(salt,ikm,b"Content-Encoding: aes128gcm\0",16)).decrypt(k(salt,ikm,b"Content-Encoding: nonce\0",12),ct,None).rstrip(b"\0")[:-1])
v.post(P+"/alerts",{"endpoint":"http://openregia-ci-tool:9101/t205","keys":{"p256dh":b64(PUB),"auth":b64(AUTH)},"show":sh["id"],"on":True},want=200)
c.put(f"{S}/playlists/{night['id']}",{"schedule":[{"start_time":hm(2),"end_time":hm(3),"days":[]}]}); put(seasons=[{"number":3,"from":day(-90),"to":day(-10),"first":7},{"number":4,"from":day(0),"to":"","first":1}])
check("whoever follows it is told that day",wait(lambda: got,75),got); m=opened(got[0]) if got else {}; check("   with the time",m.get("title")=="T205 night" and m.get("url")==f"/demo/show/{sh['id']}" and ("again" in m.get("body","") or "Ricomincia" in m.get("body","")),m)
check("   and it is written down, so nobody is told twice",db(f"SELECT returned_for FROM shows WHERE id={sh['id']}")==[[day(0)]] and len(got)==1,len(got)); check("and it is on the schedule",[x["kind"] for x in week()]==["playlist"],week())
v.post(P+"/alerts",{"endpoint":"http://openregia-ci-tool:9101/t205","keys":{"p256dh":b64(PUB),"auth":b64(AUTH)},"show":sh["id"],"on":False})
clean(); db("DELETE FROM live_sessions WHERE id IN (%s)"%",".join(map(str,[0,*seen]))); c.put(S,{"timezone":old["timezone"],"broadcast":old["broadcast"],"enable_streamers":old["enable_streamers"],"enable_public_page":old["enable_public_page"]},want=200); done()
