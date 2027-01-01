"""The record of everything that goes on air, kept on a storage of another server: the files go there, a piece of them is heard from there, nothing
is lost while that server does not answer, and deleting the station leaves nothing behind."""
from lib import *
import atexit, datetime, uuid, zoneinfo
c=admin(); ME=os.popen("hostname -i").read().split()[0]
def wait(f,t=25,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
atexit.register(lambda: srv.kill())
def cloud():
    global srv
    srv=subprocess.Popen(["moto_server","-H","0.0.0.0","-p","5591"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(4); b3.create_bucket(Bucket="air",CreateBucketConfiguration={"LocationConstraint":"eu-south-1"})
import boto3; b3=boto3.client("s3",endpoint_url="http://127.0.0.1:5591",aws_access_key_id="key",aws_secret_access_key="sample",region_name="eu-south-1"); cloud()
keys=lambda: [x["Key"] for x in b3.list_objects_v2(Bucket="air").get("Contents",[])]
for x in c.get("/api/stations"):
    if x["short_name"]=="t191": c.delete("/api/stations/t191?confirm=t191&files=1")
for x in c.get("/api/storage"):
    if x["name"]=="t191": c.delete(f"/api/storage/{x['id']}")
r=c.post("/api/storage",{"type":"recordings","name":"t191","adapter":"s3","path":"radio","s3_endpoint":f"http://{ME}:5591","s3_region":"eu-south-1","s3_bucket":"air","s3_access_key":"key","secret_key":"sample","s3_path_style":True}); check("a storage on another server",c.status==200,r); sid=r["id"]
r=c.post("/api/stations",{"name":"T191","short_name":"t191"}); check("a station",c.status in (200,201),r); N=r["short_name"]; S="/api/stations/"+N; A=S+"/air"; TZ=zoneinfo.ZoneInfo(c.get(S)["timezone"])
b=subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","sine=f=523:d=40","-f","mp3","-"],capture_output=True).stdout; m=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"tone.mp3"}),raw=b)["media"]
p=(c.get(S+"/playlists") or [None])[0] or c.post(S+"/playlists",{"name":"All","is_enabled":True}); c.post(S+f"/playlists/{p['id']}/songs",{"ids":[m["id"]]}); c.post(S+"/start",{})
day=lambda t: datetime.datetime.fromtimestamp(t,TZ).strftime("%Y-%m-%d"); clock=lambda t: datetime.datetime.fromtimestamp(t,TZ).strftime("%H:%M:%S"); air=lambda: c.get(A+"?day="+day(time.time()))
def loud(b): r=subprocess.run(["ffmpeg","-hide_banner","-i","pipe:0","-af","volumedetect","-f","null","-"],input=b,capture_output=True).stderr.decode(); return float(r.split("mean_volume: ")[1].split()[0]) if "mean_volume" in r else -99
piece=lambda a,b: c.get(f"{A}/piece?day={day(a)}&from={clock(a)}&to={clock(b)}")
def another(f="mp3",k=64): c.put(A,{"on":True,"format":f,"kbps":k,"days":30,"storage_id":sid}); return c.status
check("turned on, on that storage",another("opus",48)==200,air()); check("it is recording",wait(lambda: air()["now"]["state"]=="on",40),air()["now"]); time.sleep(20)

print("== it goes there"); t=time.time()-8
another(); check("the file leaves by itself",wait(lambda: len(keys())==1,30),keys()); print("    ",keys()); b=piece(t,t+5); check("it is heard from there",c.status==200 and loud(b)>-40,(c.status,loud(b) if c.status==200 else b))
x=air()["parts"]; x=[y for y in x if y["ends"]<datetime.datetime.now(datetime.timezone.utc).isoformat()]; h=c.req("GET",f"{A}/{x[0]['id']}/sound",headers={"Range":"bytes=0-999"}); check("and in pieces, as a player asks",c.status==206 and len(h)==1000,(c.status,len(h)))

print("== that server does not answer"); time.sleep(10); u=time.time()-8; another("opus",64); check("another file is there",wait(lambda: len(keys())==2,30),keys()); srv.kill(); srv.wait(); time.sleep(15); t=time.time()-8; another("mp3",96); time.sleep(20); d=air(); check("it goes on recording",d["now"]["state"]=="on",d["now"])
b=piece(t,t+5); check("what waits here is heard",c.status==200 and loud(b)>-40,c.status); b=piece(u,u+5)
check("what cannot be read is an error that says so, and not silence passed off as the record",c.status>=400 and "reached" in str(b),(c.status,str(b)[:200])); print("    ",b)
cloud(); check("when it is back, what was waiting leaves",wait(lambda: len(keys())>=1,150,2),keys())

print("== nothing is left behind"); c.put(A,{"on":False}); wait(lambda: not air()["now"]["state"],15); c.delete(f"/api/storage/{sid}"); check("the storage cannot be deleted while it holds the record",c.status==400,c.status)
wait(lambda: len(keys())>=2,150,2); c.delete(S+"?confirm=t191&files=1"); check("the station is deleted",c.status in (200,204),c.status); check("and its record too",wait(lambda: not keys(),30),keys()); c.delete(f"/api/storage/{sid}"); check("now the storage can go",c.status in (200,204),c.status)
srv.kill(); done()
