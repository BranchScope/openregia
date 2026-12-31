"""The continuous backup: every change leaves by itself, and everything can go back to a moment. The server starts again by itself."""
from lib import *
import hashlib, re, http.server, threading, urllib.parse, xml.sax.saxutils as X
from datetime import datetime, timezone, timedelta
c=admin(); S="/api/stations/demo"; ME=os.popen("hostname -i").read().split()[0]; B="/api/backups"
def wait(f,t=70,every=.5):
    e=time.time()+t
    while time.time()<e:
        try:
            v=f()
            if v: return v
        except Exception: pass
        time.sleep(every)
now=lambda: datetime.now(timezone.utc)
# ---- a small S3, that can be turned off
box={}; down=False
class S3(http.server.BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"
    def log_message(s,*a): pass
    def say(s,code,b=b"",**h):
        s.send_response(code); h={"Content-Length":str(len(b)),"Last-Modified":"Thu, 31 Dec 2026 10:00:00 GMT",**{k.replace("_","-"):v for k,v in h.items()}}
        for k,v in h.items(): s.send_header(k,v)
        s.end_headers()
        if s.command!="HEAD": s.wfile.write(b)
    def key(s): u=urllib.parse.urlsplit(s.path); return urllib.parse.unquote(u.path).split("/",2)[2] if u.path.count("/")>1 else "",dict(urllib.parse.parse_qsl(u.query,keep_blank_values=True))
    def any(s):
        n=int(s.headers.get("Content-Length") or 0); b=s.rfile.read(n) if n else b""
        if down: return s.say(503,b"<Error><Code>AccessDenied</Code></Error>")
        k,q=s.key(); et=lambda b:'"'+hashlib.md5(b).hexdigest()+'"'
        if "location" in q: return s.say(200,b'<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>')
        if s.command=="PUT":
            if "chunked" in s.headers.get("X-Amz-Content-Sha256","").lower() or "STREAMING" in s.headers.get("X-Amz-Content-Sha256",""):
                o=b""; 
                while b:
                    h,_,b=b.partition(b"\r\n"); m=int(h.split(b";")[0],16)
                    if not m: break
                    o+=b[:m]; b=b[m+2:]
                b=o
            box[k]=b; return s.say(200,ETag=et(b))
        if s.command=="DELETE": box.pop(k,None); return s.say(204)
        if k in box: 
            d=box[k]; r=re.match(r"bytes=(\d+)-(\d*)",s.headers.get("Range") or "")
            if r: a=int(r[1]); e=int(r[2] or len(d)-1); return s.say(206,d[a:e+1],ETag=et(d),Content_Range=f"bytes {a}-{e}/{len(d)}")
            return s.say(200,d,ETag=et(d))
        if s.command=="GET" and not k:
            p=q.get("prefix",""); de=q.get("delimiter"); l=sorted(x for x in box if x.startswith(p)); out=[]; pre=set()
            for x in l:
                rest=x[len(p):]
                if de and de in rest: pre.add(p+rest.split(de)[0]+de)
                else: out.append(f"<Contents><Key>{X.escape(x)}</Key><LastModified>2026-12-31T10:00:00.000Z</LastModified><ETag>{X.escape(et(box[x]))}</ETag><Size>{len(box[x])}</Size></Contents>")
            return s.say(200,(f'<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Name>radio</Name><Prefix>{X.escape(p)}</Prefix><KeyCount>{len(out)}</KeyCount><MaxKeys>1000</MaxKeys><IsTruncated>false</IsTruncated>'+"".join(out)+"".join(f"<CommonPrefixes><Prefix>{X.escape(x)}</Prefix></CommonPrefixes>" for x in sorted(pre))+"</ListBucketResult>").encode(),Content_Type="application/xml")
        s.say(404,b"<Error><Code>NoSuchKey</Code></Error>",Content_Type="application/xml")
    do_GET=do_PUT=do_DELETE=do_HEAD=do_POST=any
srv=http.server.ThreadingHTTPServer(("",9764),S3); threading.Thread(target=srv.serve_forever,daemon=True).start()
def state(): return c.get(B+"/continuous")["state"]
def sent(after): # everything up to a moment is in the storage
    return wait(lambda: (lambda s: s and not s["waiting"] and s["sent"] and datetime.fromisoformat(s["sent"].replace("Z","+00:00")).timestamp()>after and s)(state()))
def back(**w):
    r=c.post(B+"/moments",w)
    if c.status!=200: return r
    def look():
        g=c.get(B+"/continuous")
        g=g.get("work") if isinstance(g,dict) else None
        return g if g and g["step"] in ("done","failed") else None
    g=wait(look,90,.2)
    if g and g["step"]=="done" and not w.get("file"):
        time.sleep(4); wait(lambda: C().get("/api/status") and C().status==200 or c.get("/api/me") and c.status==200,60); wait(lambda: c.get("/api/me") and c.status==200,60)
    return g
names=lambda: sorted(p["name"] for p in c.get(S+"/playlists"))
for x in c.get("/api/storage"):
    if x["name"].startswith("t64"): c.delete(f"/api/storage/{x['id']}")
for p in c.get(S+"/playlists"):
    if p["name"].startswith("t64"): c.delete(S+f"/playlists/{p['id']}")
start=c.get("/api/settings"); check("off, unless somebody wants it",not start["backup_continuous"] and state() is None)
st=c.post("/api/storage",{"name":"t64 far","type":"backup","adapter":"s3","s3_endpoint":f"http://{ME}:9764","s3_region":"us-east-1","s3_bucket":"radio","s3_access_key":"k","secret_key":"s","path":"copies","s3_path_style":True}); check("the storage answers",c.status in (200,201),st); sid=st["id"]
print("== on"); t=time.time(); c.put("/api/settings",{"backup_continuous":True,"backup_continuous_storage":sid,"backup_continuous_days":3},want=200); s=sent(t); check("the first copy leaves by itself",s and not s["error"],state()); check("it is a whole backup",[k for k in box if k.endswith("/base.tar.gz")],list(box))
check("and it is not among the daily ones",not [b for b in c.get(B) if "continuous" in b["path"]])
def pl(n): r=c.post(S+"/playlists",{"name":n,"type":"default","order":"shuffle","weight":3}); check(n+" made",c.status in (200,201),r); return r
one=pl("t64 one"); t=time.time(); ms=c.get(S+"/media?flat=1")["files"][:3]
c.post(S+f"/playlists/{one['id']}/songs",{"ids":[m["id"] for m in ms]},want=200); in_one=lambda: next(p for p in c.get(S+"/playlists") if p["name"]=="t64 one")["num_songs"]; had=in_one(); check("with music in it",had==3,had)
s=sent(t); check("a change is away within half a minute",s and time.time()-t<30,(time.time()-t,state())); time.sleep(1.5); A=now(); time.sleep(1.5)
two=pl("t64 two"); c.delete(S+f"/playlists/{one['id']}"); c.put(S+f"/playlists/{two['id']}",{**two,"name":"t64 two again","weight":7}); t=time.time(); sent(t); time.sleep(1.5); Bt=now(); time.sleep(1.5)
print("== the storage is off"); down=True; three=pl("t64 three"); s=wait(lambda: (lambda s: s["waiting"]>0 and s["error"] and s)(state())); check("the changes wait here, and it says so",s,state()); down=False; t=time.time(); s=sent(t-1); check("and they leave when it is back",s and not s["error"],state())
l=c.get(B+f"/moments?storage={sid}"); check("the moments one can go back to",len(l)==1 and l[0]["mine"] and not l[0]["encrypted"] and len(l[0]["spans"])>=1 and l[0]["spans"][0]["from"]<A.isoformat()<l[0]["spans"][-1]["to"],l); me=l[0]["server"]
r=back(storage=sid,server=me,at="2020-01-01T10:00:00Z"); check("nothing is that old",r["step"]=="failed" and r["error"],r); check("and nothing was touched",names()==["t64 three","t64 two again"] or set(names())>={"t64 three","t64 two again"})
print("== a backup of a moment"); r=back(storage=sid,server=me,at=A.isoformat(),file=True); check("a file with everything as it was",r["step"]=="done" and r["file"] in box or "copies/"+str(r["file"]) in box,(r,[k for k in box if "openregia-" in k])); check("among the others",[b for b in c.get(B) if b["path"]==r["file"]],r)
print("== back to a moment"); r=back(storage=sid,server=me,at=A.isoformat()); check("done",r and r["step"]=="done",r)
check("the server is on again, with who was signed in",c.get("/api/me") and c.status==200,c.status); n=names(); check("what was deleted is there, what came later is not","t64 one" in n and not [x for x in n if x[4:7]=="two" or x=="t64 three"],n); check("with its music",in_one()==had,(in_one(),had))
check("the radio is on air",wait(lambda: C().get("/api/public/demo/nowplaying")["online"],90)); r=pl("t64 four"); check("new things find their place",r["id"]>max(one["id"],0),r)
r=c.get("/api/audit"); r=r["rows"] if isinstance(r,dict) else r; check("it is written in the log",[x for x in r if x["operation"]=="go_back"],r[:3])
print("== and forward again"); t=time.time(); s=sent(t); check("it goes on by itself, from a new copy",s and not s["error"] and len({k.split("/")[3] if k.startswith("copies/") else k.split("/")[2] for k in box if k.endswith("base.tar.gz")})>=2,(state(),[k for k in box if "base" in k]))
r=back(storage=sid,server=me,at=Bt.isoformat()); n=names(); check("a later moment is still there",r and r["step"]=="done" and "t64 two again" in n and "t64 one" not in n and "t64 four" not in n,(r,n)); w=next((p for p in c.get(S+"/playlists") if p["name"]=="t64 two again"),{}); check("as it was then",w.get("weight")==7,w)
print("== encrypted"); c.put("/api/settings",{"backup_encrypt":True}); 
if c.status!=200: code=c.post("/api/keys/code",{"password":PW}); c.put("/api/settings",{"backup_encrypt":True},want=200)
t=time.time(); five=pl("t64 five"); sent(t); k=[x for x in box if x.endswith(".age") and "continuous" in x]; check("what leaves cannot be read",k and all(box[x].startswith(b"age-encryption.org") for x in k),k)
time.sleep(1.5); E=now(); time.sleep(1.5); c.delete(S+f"/playlists/{five['id']}"); t=time.time(); sent(t); r=back(storage=sid,server=me,at=E.isoformat()); check("and it opens here",r and r["step"]=="done" and "t64 five" in names(),(r,names()))
print("== off"); c.put("/api/settings",{"backup_encrypt":False,"backup_continuous":False,"backup_continuous_storage":0},want=200); check("it stops",wait(lambda: state() is None),state())
for p in c.get(S+"/playlists"):
    if p["name"].startswith("t64"): c.delete(S+f"/playlists/{p['id']}")
for b in c.get(B):
    if b["storage_id"]==sid: c.delete(f"{B}?storage={sid}&path="+b["path"])
c.delete(f"/api/storage/{sid}"); done()
