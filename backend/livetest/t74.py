"""The trial of the backups: the last one is brought back for real in a database of its own, which is always deleted. A good one, a
damaged one, one that does not open, one that wants to do harm, one that is empty, the continuous one, and what stops a trial."""
from lib import *
import base64, gzip, hashlib, hmac, http.server, io, re, socket, struct, tarfile, threading, xml.sax.saxutils as X
c=admin(); S="/api/stations/demo"; ME=os.popen("hostname -i").read().split()[0]; B="/api/backups"
def wait(f,t=70,every=.2):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
class Pg:
    """Just enough of PostgreSQL to look at it from outside."""
    def __init__(s):
        s.k=socket.create_connection(("openregia-ci-db",5432)); b=b"\0\3\0\0user\0openregia\0database\0openregia\0\0"; s.k.sendall(struct.pack(">I",len(b)+4)+b); s.f=s.k.makefile("rb")
        t,b=s.msg(); n=base64.b64encode(os.urandom(18)).decode(); first="n=,r="+n; m=b"SCRAM-SHA-256\0"+struct.pack(">I",len(first)+3)+b"n,,"+first.encode(); s.put(b"p",m)
        t,b=s.msg(); server=b[4:].decode(); v=dict(x.split("=",1) for x in server.split(",")); key=hashlib.pbkdf2_hmac("sha256",b"openregia",base64.b64decode(v["s"]),int(v["i"]))
        h=lambda k,d: hmac.new(k,d.encode() if isinstance(d,str) else d,hashlib.sha256).digest(); last="c=biws,r="+v["r"]; ck=h(key,"Client Key"); sig=h(hashlib.sha256(ck).digest(),f"{first},{server},{last}")
        s.put(b"p",(last+",p="+base64.b64encode(bytes(x^y for x,y in zip(ck,sig))).decode()).encode())
        while t!=b"Z": t,b=s.msg()
    def put(s,t,b): s.k.sendall(t+struct.pack(">I",len(b)+4)+b)
    def msg(s): t=s.f.read(1); n,=struct.unpack(">I",s.f.read(4)); return t,s.f.read(n-4)
    def __call__(s,q):
        s.put(b"Q",q.encode()+b"\0"); rows=[]; bad=None
        while True:
            t,b=s.msg()
            if t==b"Z": break
            if t==b"E": bad=b
            if t==b"D":
                n,=struct.unpack(">H",b[:2]); at=2; row=[]
                for _ in range(n):
                    l,=struct.unpack(">i",b[at:at+4]); at+=4
                    row.append(None if l<0 else b[at:at+l].decode()); at+=max(l,0)
                rows.append(row)
        if bad: raise Exception(bad)
        return rows
pg=Pg(); left=lambda: pg("SELECT datname FROM pg_database WHERE datname LIKE 'openregia\\_trial%' UNION ALL SELECT rolname FROM pg_roles WHERE rolname LIKE 'openregia\\_trial%'")
# ---- a small S3: it can be off, slow, and give back something else
box={}; parts={}; down=False; slow=0; born={}
class S3(http.server.BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"
    def log_message(s,*a): pass
    def say(s,code,b=b"",**h):
        s.send_response(code)
        for k,v in {"Content-Length":str(len(b)),"Last-Modified":"Thu, 31 Dec 2026 10:00:00 GMT",**{k.replace("_","-"):v for k,v in h.items()}}.items(): s.send_header(k,v)
        s.end_headers()
        if s.command!="HEAD":
            if slow and len(b)>9000:
                for i in range(0,len(b),len(b)//40+1): s.wfile.write(b[i:i+len(b)//40+1]); s.wfile.flush(); time.sleep(slow/40)
            else: s.wfile.write(b)
    def any(s):
        n=int(s.headers.get("Content-Length") or 0); b=s.rfile.read(n) if n else b""; et=lambda b:'"'+hashlib.md5(b).hexdigest()+'"'
        if down: return s.say(503,b"<Error><Code>AccessDenied</Code></Error>")
        u=urllib.parse.urlsplit(s.path); k=urllib.parse.unquote(u.path).split("/",2)[2] if u.path.count("/")>1 else ""; q=dict(urllib.parse.parse_qsl(u.query,keep_blank_values=True))
        if "location" in q: return s.say(200,b'<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>')
        if s.command=="PUT":
            if "STREAMING" in s.headers.get("X-Amz-Content-Sha256","") or "chunked" in s.headers.get("X-Amz-Content-Sha256","").lower():
                o=b""
                while b:
                    h,_,b=b.partition(b"\r\n"); m=int(h.split(b";")[0],16)
                    if not m: break
                    o+=b[:m]; b=b[m+2:]
                b=o
            if "uploadId" in q: parts[(k,int(q["partNumber"]))]=b; return s.say(200,ETag=et(b))
            box[k]=b; born[k]=time.time(); return s.say(200,ETag=et(b))
        if s.command=="POST" and "uploads" in q: return s.say(200,f'<InitiateMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Bucket>radio</Bucket><Key>{X.escape(k)}</Key><UploadId>u</UploadId></InitiateMultipartUploadResult>'.encode())
        if s.command=="POST" and "uploadId" in q: # a big file comes in pieces
            mine=sorted(x for x in parts if x[0]==k); box[k]=b"".join(parts.pop(x) for x in mine); born[k]=time.time()
            return s.say(200,f'<CompleteMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Bucket>radio</Bucket><Key>{X.escape(k)}</Key><ETag>{X.escape(et(box[k]))}</ETag></CompleteMultipartUploadResult>'.encode())
        if s.command=="DELETE": box.pop(k,None); return s.say(204)
        if k in box:
            d=box[k]; r=re.match(r"bytes=(\d+)-(\d*)",s.headers.get("Range") or "")
            if r: a=int(r[1]); e=int(r[2] or len(d)-1); return s.say(206,d[a:e+1],ETag=et(d),Content_Range=f"bytes {a}-{e}/{len(d)}")
            return s.say(200,d,ETag=et(d))
        if s.command=="GET" and not k:
            p=q.get("prefix",""); de=q.get("delimiter"); out=[]; pre=set(); when=lambda x: time.strftime("%Y-%m-%dT%H:%M:%S.000Z",time.gmtime(born.get(x,0)))
            for x in sorted(x for x in box if x.startswith(p)):
                rest=x[len(p):]
                if de and de in rest: pre.add(p+rest.split(de)[0]+de)
                else: out.append(f"<Contents><Key>{X.escape(x)}</Key><LastModified>{when(x)}</LastModified><ETag>{X.escape(et(box[x]))}</ETag><Size>{len(box[x])}</Size></Contents>")
            return s.say(200,(f'<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Name>radio</Name><Prefix>{X.escape(p)}</Prefix><KeyCount>{len(out)}</KeyCount><MaxKeys>1000</MaxKeys><IsTruncated>false</IsTruncated>'+"".join(out)+"".join(f"<CommonPrefixes><Prefix>{X.escape(x)}</Prefix></CommonPrefixes>" for x in sorted(pre))+"</ListBucketResult>").encode(),Content_Type="application/xml")
        s.say(404,b"<Error><Code>NoSuchKey</Code></Error>",Content_Type="application/xml")
    do_GET=do_PUT=do_DELETE=do_HEAD=do_POST=any
srv=http.server.ThreadingHTTPServer(("",9774),S3); srv.handle_error=lambda *a: None; threading.Thread(target=srv.serve_forever,daemon=True).start()
def begin(): r=c.post(B+"/test"); return r if c.status!=200 else None
def over(t=90):
    w=wait(lambda: (lambda g: (g["work"] is None or g["work"]["step"]=="stopped") and g)(c.get(B+"/test")),t); return w
def test(): # the result of one trial, and nothing left behind
    n=len(c.get(B+"/test")["tests"]); r=begin()
    if r: return {"parts":[{"error":r}]}
    g=over(); check("  the test database is gone",not left(),left()); check("  the result is kept",len(g["tests"])==min(n+1,10),len(g["tests"])); return g["tests"][0]
def why(t): return " | ".join(p["error"] for p in t["parts"] if p["error"])
trouble=lambda: [w for w in c.get("/api/system")["warnings"] or [] if w["id"]=="trial"]
start=c.get("/api/settings"); check("once a week, unless somebody turns it off",start["backup_test"] is True,start.get("backup_test"))
for x in c.get("/api/storage"):
    if x["name"].startswith("t74"): c.delete(f"/api/storage/{x['id']}")
mine=[]; 
def backup(**k): r=c.post(B,k); check("a backup",c.status in (200,201),r); mine.append((k.get("storage_id",0),r["path"])); return r["path"]
pg("UPDATE playlists SET created_at = now() - interval '2 days' WHERE id = (SELECT min(id) FROM playlists)")
print("== a good one"); f=backup(media=False); t=test(); p=t["parts"][0]; rows=int(pg("SELECT (SELECT count(*) FROM users)+(SELECT count(*) FROM media)+(SELECT count(*) FROM playlists)+(SELECT count(*) FROM listeners)")[0][0])
check("it opens, and everything is there",p["error"]=="" and p["file"]==f and p["tables"]>50 and p["rows"]>rows and p["secrets"]>0,p); check("nobody is warned",not trouble(),trouble()); check("the radio's own database is as it was",int(pg("SELECT count(*) FROM playlists WHERE station_id=1")[0][0])==len(c.get(S+"/playlists")))
print("== with the music"); time.sleep(1.1); backup(media=True); p=test()["parts"][0]; n=int(pg("SELECT count(*) FROM media")[0][0]); check("every track is in it",p["error"]=="" and p["tracks"]==n>0,(p,n))
print("== far away"); st=c.post("/api/storage",{"name":"t74 far","type":"backup","adapter":"s3","s3_endpoint":f"http://{ME}:9774","s3_region":"us-east-1","s3_bucket":"radio","s3_access_key":"k","secret_key":"s","path":"copies","s3_path_style":True}); sid=st["id"]
c.put("/api/settings",{"backup_storage_id":sid},want=200); t=test(); check("nothing there yet: it says so","t74 far" in why(t),why(t)); check("and the server status too",trouble() and "t74 far" in trouble()[0]["text"],trouble())
f=backup(media=False,storage_id=sid); key=next(k for k in box if k.endswith(f)); good=box[key]; p=test()["parts"][0]; check("the one that was sent is the one that is tried",p["error"]=="" and p["file"]==f and p["storage"]=="t74 far",p); check("the warning goes away by itself",not trouble(),trouble())
down=True; t=test(); check("the storage does not answer",why(t) and "t74" not in left(),why(t)); down=False
print("== damaged"); box[key]=good[:len(good)//2]; t=test(); check("cut in half","damaged" in why(t),why(t)); r=c.post(S+"/checkup"); check("the check-up says it","did not pass its test" in json.dumps(r),r)
b=bytearray(good); b[len(b)//2]^=255; box[key]=bytes(b); t=test(); check("one byte is different","damaged" in why(t) or "database" in why(t),why(t)); check("the status is red",trouble(),trouble())
box[key]=b"hello"*4000; t=test(); check("something else with the same name",why(t),why(t))
def remake(change): # the same backup, with another database in it
    i=tarfile.open(fileobj=io.BytesIO(good),mode="r:gz"); o=io.BytesIO(); w=tarfile.open(fileobj=o,mode="w:gz")
    for m in i:
        d=i.extractfile(m).read()
        if m.name=="database.sql": d=change(d)
        m.size=len(d); w.addfile(m,io.BytesIO(d))
    w.close(); return o.getvalue()
print("== one that wants to do harm")
for what,sql in {"make a user":"COMMIT; CREATE ROLE hacker SUPERUSER LOGIN;","take over":"ALTER ROLE openregia PASSWORD 'x';","run a program":"COPY (SELECT 1) TO PROGRAM 'touch /tmp/t74';","delete the radio":"COMMIT; DROP DATABASE openregia WITH (FORCE);","run a command":"\\! touch /tmp/t74"}.items():
    box[key]=remake(lambda d: d+b"\n"+sql.encode()+b"\n"); t=test(); check(what+": refused",re.search("denied|permission|must be|restrict|syntax|owner",why(t)),why(t))
check("and nothing happened",not pg("SELECT 1 FROM pg_roles WHERE rolname='hacker'") and Pg() and c.get("/api/me") and c.status==200)
print("== in order, but not ours"); box[key]=remake(lambda d: re.sub(rb"(COPY public\.playlists \(.*?stdin;\n).*?(\\\.\n)",rb"\1\2",d,flags=re.S)); t=test(); check("what the radio had then is missing","playlists" in why(t).lower(),why(t))
box[key]=remake(lambda d: re.sub(rb"enc1:[0-9a-f]{12}:",b"enc1:000000000000:",d)); t=test(); check("the secrets do not open","do not open" in why(t),why(t))
box[key]=remake(lambda d: d.replace(b"public.media ",b"public.medio ")); t=test(); check("a table is missing",why(t),why(t))
e=base64.b64encode(os.urandom(32)).rstrip(b"="); box[key]=b"age-encryption.org/v1\n-> X25519 "+e+b"\n"+base64.b64encode(os.urandom(32)).rstrip(b"=")+b"\n--- "+e+b"\n"+os.urandom(60000); t=test(); check("closed with the key of somebody else","key" in why(t),why(t)); box[key]=good
print("== encrypted"); c.put("/api/settings",{"backup_encrypt":True})
if c.status!=200: c.post("/api/keys/code",{"password":PW}); c.put("/api/settings",{"backup_encrypt":True},want=200)
time.sleep(1.1); f=backup(media=False,storage_id=sid); check("nobody can read it",next(box[k] for k in box if k.endswith(f)).startswith(b"age-encryption"),f); p=test()["parts"][0]; check("it opens here",p["error"]=="" and p["encrypted"] and p["file"]==f,p); c.put("/api/settings",{"backup_encrypt":False},want=200)
print("== what stops it"); time.sleep(1.1); f=backup(media=True,storage_id=sid); slow=20; n=c.get(B+"/test")["tests"][0]["at"]; check("it begins",not begin()); wait(lambda: left(),20); check("the test database is there while it works",len(left())==2,left()); r=begin(); check("one at a time",r and c.status==400,r)
time.sleep(1); a=time.time(); c.delete(B+"/test"); g=over(); check("the button stops it at once",g["work"] and g["work"]["step"]=="stopped" and "hand" in g["work"]["error"] and time.time()-a<5,(g["work"],time.time()-a)); check("nothing is left",wait(lambda: not left(),5),left()); check("and it is not a failure",g["tests"][0]["at"]==n and not trouble())
u=next((x for x in c.get(S+"/streamers") if x["username"]=="tester74"),None) or c.post(S+"/streamers",{"username":"tester74","password":"secret999","display_name":"T74","is_active":True}); check("a DJ",u.get("id"),u); check("it begins",not begin()); wait(lambda: left(),20)
dj=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=60","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://tester74:secret999@{HOST}:8000/demo"],stderr=subprocess.DEVNULL)
g=over(40); check("a live show stops it",g and g["work"] and "live" in g["work"]["error"],g and g["work"]); check("nothing is left",wait(lambda: not left(),5),left()); r=begin(); check("and it does not begin during one",r and c.status==400 and "live" in str(r).lower(),r); dj.kill(); dj.wait(); slow=0; wait(lambda: not c.get("/api/public/demo/nowplaying")["live"],60); time.sleep(3)
print("== the continuous backup"); c.put("/api/settings",{"backup_continuous":True,"backup_continuous_storage":sid},want=200); state=lambda: c.get(B+"/continuous")["state"]
safe=lambda a: wait(lambda: (lambda s: s and not s["waiting"] and s["sent"] and not s["error"] and time.mktime(time.strptime(s["sent"][:19],"%Y-%m-%dT%H:%M:%S"))-time.timezone>a)(state()),90,.5)
check("it is on",safe(time.time())); ids=[]
for i in range(3): ids.append(c.post(S+"/playlists",{"name":f"t74 {i}","type":"default","order":"shuffle","weight":3})["id"]); check("a change has left",safe(time.time()))
t=test(); p={x["kind"]:x for x in t["parts"]}; check("both are tried",set(p)=={"backup","continuous"} and not why(t),t["parts"]); q=p.get("continuous",{}); check("with what came after the daily copy",q.get("changes",0)>=3 and q["rows"]>0 and time.time()-time.mktime(time.strptime(q["made"][:19],"%Y-%m-%dT%H:%M:%S"))+time.timezone<300,q)
l=sorted(k for k in box if "continuous" in k and "base" not in k); kept=box.pop(l[len(l)//2] if len(l)>2 else l[-1]); t=test(); check("a piece is missing: it notices","piece" in why(t),why(t)); box[l[len(l)//2] if len(l)>2 else l[-1]]=kept
last=box.pop(l[-1]); t=test(); check("also when it is the last","piece" in why(t),why(t)); box[l[-1]]=last; t=test(); check("and now they are all there",not why(t),why(t))
print("== who may"); k=C(); k.post(B+"/test"); check("not without signing in",k.status==401,k.status)
c.put("/api/settings",{"backup_continuous":False,"backup_continuous_storage":0,"backup_storage_id":start["backup_storage_id"]},want=200); wait(lambda: state() is None,60)
for i in ids: c.delete(S+f"/playlists/{i}")
for s,f in mine: c.delete(f"{B}?storage={s or next(x['id'] for x in c.get('/api/storage') if x['type']=='backup')}&path={f}")
c.delete(S+f"/streamers/{u['id']}"); c.delete(f"/api/storage/{sid}"); check("nothing is left behind",not left(),left()); done()
