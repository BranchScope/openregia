"""Storages that answer badly: nothing gets lost, nothing waits forever, and somebody is told.
   python3 t101.py [same unsaid used backup]: only these parts"""
from lib import *
import http.server, io, struct, threading, uuid, wave, boto3
c=admin(); S="/api/stations/demo"; only=sys.argv[1:]
def part(name):
    if only and name not in only: return False
    print("==",name); return True
def wait(f,t=25,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
def sound(n,sec=1.0,rate=8000):
    b=io.BytesIO(); w=wave.open(b,"wb"); w.setnchannels(1); w.setsampwidth(2); w.setframerate(rate)
    w.writeframes(b"".join(struct.pack("<h",(i*(n+7))%4000-2000) for i in range(int(sec*rate)))); w.close(); return b.getvalue()
def up(b,name,dir="",S=S):
    q=urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":dir})
    r=c.req("POST",S+"/media/upload?"+q,raw=b); return r.get("media") or r
ME=os.popen("hostname -i").read().split()[0]
class Between(http.server.BaseHTTPRequestHandler):
    """Sits between the program and the storage, and refuses what `no` says."""
    protocol_version="HTTP/1.1"; no=staticmethod(lambda m,p: False)
    def log_message(s,*a): pass
    def go(s):
        n=int(s.headers.get("Content-Length",0)); b=s.rfile.read(n)
        if Between.no(s.command,s.path): s.send_response(403); s.send_header("Content-Length","0"); s.end_headers(); return
        x=http.client.HTTPConnection("127.0.0.1",5591,timeout=60); x.request(s.command,s.path,b,dict(s.headers)); r=x.getresponse(); d=r.read()
        s.send_response(r.status)
        for k,v in r.getheaders():
            if k.lower() not in ("transfer-encoding","connection","content-length","date","server"): s.send_header(k,v)
        s.send_header("Content-Length",r.getheader("Content-Length") if s.command=="HEAD" and r.getheader("Content-Length") else str(len(d))); s.end_headers()
        if s.command!="HEAD": s.wfile.write(d)
    do_GET=do_PUT=do_POST=do_HEAD=do_DELETE=go
def clean():
    c.put("/api/settings",{"backup_enabled":False,"backup_storage_id":0})
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t101"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for x in c.get("/api/storage"):
        if x["name"].lower().startswith("t101"): c.delete(f"/api/storage/{x['id']}")
clean()
srv=subprocess.Popen(["moto_server","-H","127.0.0.1","-p","5591"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(4)
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",5592),Between).serve_forever,daemon=True).start()
b3=boto3.client("s3",endpoint_url="http://127.0.0.1:5591",aws_access_key_id="k",aws_secret_access_key="s",region_name="us-east-1"); b3.create_bucket(Bucket="radio"); b3.create_bucket(Bucket="copies")
def store(kind,bucket): return c.post("/api/storage",{"type":kind,"name":"t101 "+kind,"adapter":"s3","s3_endpoint":f"http://{ME}:5592","s3_region":"us-east-1","s3_bucket":bucket,"s3_access_key":"k","secret_key":"s","s3_path_style":True},want=200)["id"]

if part("same"):
    a,b=sound(1),sound(2); check("two files of the same length",len(a)==len(b) and a!=b)
    x=up(a,"t101 spot.wav"); y=up(b,"t101 spot.wav"); check("the second keeps the first",x["id"]!=y["id"] and y["path"]=="t101 spot (2).wav",(x["path"],y.get("path")))
    z=up(a,"t101 spot.wav"); check("the same file again is not kept twice",z["id"]==x["id"],z.get("path"))
    c.post(S+"/media/batch",{"do":"delete","ids":[x["id"],y["id"],z["id"]]})
if part("unsaid"):
    sid=store("media","radio"); T="/api/stations/"+c.post("/api/stations",{"name":"T101 far"})["short_name"]; c.put(T,{"media_storage_id":sid},want=200)
    b3.put_object(Bucket="radio",Key="song.wav",Body=b"the good one")
    Between.no=staticmethod(lambda m,p: m=="HEAD" and "song.wav" in p); r=up(sound(3),"song.wav",S=T); Between.no=staticmethod(lambda m,p: False)
    check("a file is refused when the storage does not say what it has",c.status==400,(c.status,r)); check("the one that was there is still there",b3.get_object(Bucket="radio",Key="song.wav")["Body"].read()==b"the good one")
    r=up(sound(3),"song.wav",S=T); check("once it answers the new one gets another name",r.get("path")=="song (2).wav",r)
if part("used"):
    sid=store("backup","copies"); c.put("/api/settings",{"backup_enabled":True,"backup_storage_id":sid},want=200)
    r=c.delete(f"/api/storage/{sid}"); check("the storage of the backups cannot go away under them",c.status==400,(c.status,r))
    c.put("/api/settings",{"backup_enabled":False,"backup_storage_id":0},want=200); c.delete(f"/api/storage/{sid}"); check("once they go elsewhere it can",c.status==200,c.status)
if part("backup"):
    from datetime import datetime
    sid=store("backup","copies"); Between.no=staticmethod(lambda m,p: m in ("PUT","POST")); warned=lambda: [w for w in c.get("/api/system")["warnings"] or [] if w["id"]=="backup"]
    t=datetime.now(); c.put("/api/settings",{"backup_enabled":True,"backup_storage_id":sid,"backup_time":t.hour*100+t.minute},want=200)
    check("who looks after the server is told that the backup failed",wait(warned,260,5),c.get("/api/settings").get("backup_last_error")); print("   ",warned())
clean(); srv.kill(); done()
