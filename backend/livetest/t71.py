# 1.10.2: when the storage of the recordings does not answer at the end of a show, what the show leaves behind waits, and leaves later.
from lib import *
import hashlib, http.server, re, socket, threading, time
c=admin(); S="/api/stations/1"; ME=socket.gethostbyname(socket.gethostname())
box={}; down=False
class S3(http.server.BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"
    def log_message(s,*a): pass
    def say(s,code,b=b"",**h):
        s.send_response(code)
        for k,v in {"Content-Length":str(len(b)),"Last-Modified":"Thu, 31 Dec 2026 10:00:00 GMT",**h}.items(): s.send_header(k.replace("_","-"),v)
        s.end_headers()
        if s.command!="HEAD": s.wfile.write(b)
    def any(s):
        n=int(s.headers.get("Content-Length") or 0); b=s.rfile.read(n) if n else b""
        if down: return s.say(503,b"<Error><Code>AccessDenied</Code></Error>")
        u=urllib.parse.urlsplit(s.path); k=urllib.parse.unquote(u.path).split("/",2)[2] if u.path.count("/")>1 else ""
        if "location" in u.query: return s.say(200,b'<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></LocationConstraint>')
        if s.command=="PUT": box[k]=b; return s.say(200,ETag='"'+hashlib.md5(b).hexdigest()+'"')
        if s.command=="DELETE": box.pop(k,None); return s.say(204)
        if s.command=="GET" and not k: return s.say(200,b'<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Name>radio</Name><KeyCount>0</KeyCount><IsTruncated>false</IsTruncated></ListBucketResult>')
        if k in box:
            d=box[k]; m=re.match(r"bytes=(\d+)-(\d*)",s.headers.get("Range") or ""); tag='"'+hashlib.md5(d).hexdigest()+'"'
            if m: a=int(m[1]); e=int(m[2] or len(d)-1); return s.say(206,d[a:e+1],ETag=tag,Content_Range=f"bytes {a}-{e}/{len(d)}")
            return s.say(200,d,ETag=tag)
        s.say(404,b"<Error><Code>NoSuchKey</Code></Error>")
    do_GET=do_PUT=do_DELETE=do_HEAD=do_POST=any
threading.Thread(target=http.server.ThreadingHTTPServer(("",9771),S3).serve_forever,daemon=True).start()
def wait(f,most=20,every=.5):
    end=time.time()+most
    while time.time()<end:
        x=f()
        if x: return x
        time.sleep(every)
for d in c.get(S+"/streamers"):
    if d["username"]=="tester71": c.delete(S+f"/streamers/{d['id']}")
c.post(S+"/streamers",{"username":"tester71","password":"secret999","display_name":"Seventyone","is_active":True})
far=c.post("/api/storage",{"name":"t71 far","type":"recordings","adapter":"s3","s3_endpoint":f"http://{ME}:9771","s3_region":"us-east-1","s3_bucket":"radio","s3_access_key":"k","secret_key":"s","path":"shows","s3_path_style":True}); check("the storage answers",c.status in (200,201),far)
st=c.get(S); was=json.loads(json.dumps(st)); st["enable_streamers"]=True; st["broadcast"]["record_streams"]=True; st["recordings_storage_id"]=far["id"]; r=c.put(S,st); check("the recordings go there",c.status==200,r)
def show(): subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=8","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://tester71:secret999@{HOST}:8000/demo"],capture_output=True)
last=lambda: c.get(S+"/broadcasts")["rows"][0]
show(); r=wait(lambda: last()["recording_path"] and last()); check("a show is recorded",bool(r) and any(k.endswith(r["recording_path"]) for k in box),(r,list(box)))
down=True; n=len(box); show(); time.sleep(12); r=last()
check("with the storage off nothing arrives",r["recording_path"]=="" and len(box)==n,r)
down=False; r=wait(lambda: last()["recording_path"] and last(),150,3)
check("and it leaves when the storage is back",bool(r) and len(box)==n+1 and r["recording_size"]>90000,(r,list(box)))
c.put(S,was); check("as before",c.status==200); c.delete(f"/api/storage/{far['id']}")
done()
