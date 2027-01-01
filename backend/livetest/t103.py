"""Names with every kind of character, on a storage far away: what goes in comes out, moves, plays and leaves.
   It wants an SFTP server called openregia-ci-sftp: SFTP_PASS is the password of its user tester."""
from lib import *
import io, struct, uuid, wave, boto3
c=admin(); ME=os.popen("hostname -i").read().split()[0]
def sound(n):
    b=io.BytesIO(); w=wave.open(b,"wb"); w.setnchannels(1); w.setsampwidth(2); w.setframerate(8000); w.writeframes(b"".join(struct.pack("<h",(i*(n+7))%4000-2000) for i in range(16000))); w.close(); return b.getvalue()
srv=subprocess.Popen(["moto_server","-H","0.0.0.0","-p","5591"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(4)
boto3.client("s3",endpoint_url="http://127.0.0.1:5591",aws_access_key_id="k",aws_secret_access_key="s",region_name="us-east-1").create_bucket(Bucket="odd")
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t103"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for x in c.get("/api/storage"):
        if x["name"].lower().startswith("t103"): c.delete(f"/api/storage/{x['id']}")
clean()
NAMES=["Città è già.wav","naïve & co #1 (live) 100%.wav","don't \"stop\" [x] {y}.wav","日本の歌 ☀️.wav","a+b=c; d, e@f.wav","two  spaces  .wav","%41 %2F %00.wav","-rf ~ $HOME `id`.wav"]
for kind,more in (("s3",{"s3_endpoint":f"http://{ME}:5591","s3_region":"us-east-1","s3_bucket":"odd","s3_access_key":"k","secret_key":"s","s3_path_style":True}),("sftp",{"sftp_host":"openregia-ci-sftp","sftp_port":22,"sftp_user":"tester","password":os.environ.get("SFTP_PASS",""),"path":"music/t103 è #1"})):
    print("==",kind); b={"type":"media","name":"t103 "+kind,"adapter":kind,**more}; r=c.post("/api/storage",b)
    if c.status==409: r=c.post("/api/storage",{**b,"sftp_host_key":r["code"][9:]})
    check("storage ready",c.status==200,(c.status,r)); T="/api/stations/"+c.post("/api/stations",{"name":"T103 "+kind})["short_name"]; c.put(T,{"media_storage_id":r["id"]},want=200); sid=r["id"]; got={}
    for i,n in enumerate(NAMES):
        s=sound(i); q=urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(s),"name":n,"dir":"Sì/50% & #2"}); r=c.req("POST",T+"/media/upload?"+q,raw=s)
        if c.status!=200: check("uploaded "+n,False,(c.status,r)); continue
        got[r["media"]["id"]]=(r["media"]["path"],s)
    check("all uploaded",len(got)==len(NAMES)); l={m["id"]:m["path"] for m in c.get(T+"/media?flat=1&limit=500")["files"]}; check("all in the library",all(l.get(i)==p for i,(p,_) in got.items()),l)
    def whole(): return [p for i,(p,s) in got.items() if c.req("GET",f"{T}/media/{i}/audio",headers={"Range":"bytes=100-199"})!=s[100:200] and c.req("GET",f"{T}/media/{i}/audio")!=s]
    check("they play from any point",not whole(),whole())
    c.post(T+"/media/rescan",want=200); time.sleep(6); l={m["id"]:m["path"] for m in c.get(T+"/media?flat=1&limit=500")["files"]}; check("a scan finds the same ones",l=={i:p for i,(p,_) in got.items()},l)
    r=c.post(T+"/media/batch",{"do":"move","ids":list(got),"to":"Più lontano + 1%"}); check("moved all together",c.status==200,(c.status,r)); l=[m["path"] for m in c.get(T+"/media?flat=1&limit=500")["files"]]; check("in the other folder",len(l)==len(got) and all(p.startswith("Più lontano + 1%/") for p in l),l); check("and they still play",not whole(),whole())
    r=c.post(T+"/media/batch",{"do":"delete","ids":list(got)}); check("deleted",c.status==200 and not c.get(T+"/media?flat=1&limit=500")["files"],(c.status,r))
clean(); srv.kill(); done()
