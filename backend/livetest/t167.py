"""The fire drill: everything breaks in a copy, and in the meantime the real station does not miss a beat.
   python3 t167.py        a whole drill, with the music on an S3
   python3 t167.py half   starts one and waits for the disk to be full: drill.sh then pulls the plug, and t167.py after looks at what is left"""
from lib import *
import boto3, hashlib, threading, uuid
c=admin(); W="/api/system/drill"; D="/api/stations/demo"; T="/api/stations/t167"; sql=Pg(); ME=os.popen("hostname -i").read().split()[0]
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
step=lambda: (c.get(W)["work"] or {}).get("step")
trials=lambda: [r[0] for r in sql("SELECT datname FROM pg_database WHERE datname LIKE '%trial%'")+sql("SELECT rolname FROM pg_roles WHERE rolname LIKE '%trial%'")]
def up(S,name,f): return c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(f),"name":name,"dir":""}),raw=f).get("media")
def tone(hz,sec): return subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i",f"sine={hz}:d={sec},volume=.5","-metadata",f"title=T167 {hz}","-metadata",f"artist=A{hz}","-b:a","96k","-f","mp3","-"],capture_output=True).stdout
if sys.argv[1:]==["half"]:
    c.post(W,{"station":c.get(D)["id"]},want=200); check("the disk of the copy is full",wait(lambda: step()=="disk",200)); time.sleep(20); check("and the copy is there",len(trials())==2,trials()); done(); sys.exit(failed)
if sys.argv[1:]==["after"]:
    check("after a power cut, no database and no user is left",wait(lambda: not trials(),30),trials()); check("the station is on air",wait(lambda: c.get("/api/public/demo/nowplaying").get("online"),60)); check("nothing is going on",step() is None,step()); done(); sys.exit(failed)
class Ear(threading.Thread):
    """Somebody who listens to the real station, and notes the longest wait and how much sound they had left at the worst moment."""
    def __init__(s): super().__init__(daemon=True); s.gap=s.n=s.left=0; s.long=[]; s.spare=99; s.rate=next(m["bitrate"] for m in c.get("/api/public/demo/nowplaying")["mounts"] if m["is_default"])*125; s.on=True; s.start()
    def run(s):
        while s.on:
            k=http.client.HTTPConnection(HOST,8080,timeout=30); k.request("GET","/listen/demo"); r=k.getresponse(); t0=last=time.time(); got=0
            while s.on:
                b=r.read1(4096)
                if not b: s.left+=1; break
                now=time.time(); s.spare=min(s.spare,got/s.rate-(now-t0)) if now-t0>2 else 99; got+=len(b); s.gap=max(s.gap,now-last); s.long+=[(now,round(now-last,2))]*(now-last>.9); last=now; s.n+=len(b)
            k.close()
# what a station has, whoever looks at it: it must not change by a letter
def real(): return {t:sql(f"SELECT count(*), md5(coalesce(string_agg(x, '' ORDER BY x), '')) FROM (SELECT (to_jsonb({t}) - 'used_bytes' - 'last_login_at' - 'updated_at')::text AS x FROM {t}) q")[0] for t in ("stations","mounts","hls_streams","users","roles","storage_locations","streamers","webhooks","podcasts")}
print("== a station with its music far away")
for S in [T]: c.delete(f"{S}?files=1&confirm=t167")
for x in c.get("/api/storage"):
    if x["name"]=="t167": c.delete(f"/api/storage/{x['id']}")
srv=subprocess.Popen(["moto_server","-H","0.0.0.0","-p","5567"],stdout=subprocess.DEVNULL,stderr=open("/tmp/t167.s3","w")); time.sleep(4)
b=boto3.client("s3",endpoint_url="http://127.0.0.1:5567",aws_access_key_id="k",aws_secret_access_key="s",region_name="us-east-1"); b.create_bucket(Bucket="radio")
sid=c.post("/api/storage",{"type":"media","name":"t167","adapter":"s3","s3_endpoint":f"http://{ME}:5567","s3_region":"us-east-1","s3_bucket":"radio","s3_access_key":"k","secret_key":"s","s3_path_style":True},want=200)["id"]
I=c.post("/api/stations",{"name":"t167"})["id"]; c.put(T,{"media_storage_id":sid},want=200)
c.post(W,{"station":I}); check("without music it says what it needs",wait(lambda: step()=="stopped",20) and "three tracks" in c.get(W)["work"]["error"],c.get(W)["work"])
for i in range(8): up(T,f"t{i}.mp3",tone(300+i*40,45))
files=lambda: sorted((x["Key"],x["ETag"]) for x in b.list_objects_v2(Bucket="radio").get("Contents",[]))
LISTS="SELECT id, name, is_enabled, type, source, weight FROM playlists ORDER BY id"; far,before,lists=files(),real(),sql(LISTS); check("eight tracks on the S3",len(far)==8,far); ear=Ear(); played=lambda: int(sql("SELECT count(*) FROM song_histories WHERE station_id=(SELECT id FROM stations WHERE short_name='demo')")[0][0]); live=played()
print("== the drill"); t=time.time(); went=len(c.get(W)["drills"]); c.post(W,{"station":I},want=200); c.post(W,{"station":I}); check("one at a time",c.status==400,c.status)
guest=C(); guest.get(W); check("nobody else can look",guest.status==401,guest.status)
seen=[]; worked={}
while (s:=step()) and s!="stopped" and time.time()-t<900:
    if s not in seen: print("    ",round(time.time()-t),"s:",s); seen.append(s); at=time.time()
    if s in ("database","disk","storage") and s not in worked and time.time()-at>25: # in the middle of it
        x=up(D,f"during-{s}.mp3",tone(500,31)); p=c.post(D+"/playlists",{"name":"t167 "+s}); worked[s]=bool(x and x.get("id") and p.get("id")); c.post(D+"/media/batch",{"do":"delete","ids":[x["id"]]}); c.delete(f"{D}/playlists/{p['id']}")
    time.sleep(1)
r=c.get(W); d=r["drills"][0] if len(r["drills"])>went or r["drills"] else {}; print("     it took",round(time.time()-t),"s"); [print("    ",json.dumps(p)) for p in d.get("parts",[])]
P={p["kind"]:p for p in d.get("parts",[])}
check("it got to the end",r["work"] is None and list(P)==["engine","database","disk","storage"],r["work"]); check("step by step",seen==["copying","starting","engine","database","disk","storage"],seen)
check("everything was tried",not any(p["skipped"] for p in P.values())); check("the copy was well again each time",all(p["back"]>=0 for p in P.values()))
check("an engine that crashes is back in a few seconds",P["engine"]["quiet"]<10 and P["engine"]["left"]==0,P["engine"]); check("the tracks are counted",P["storage"]["tracks"]>=1,P)
print("== and the real one"); ear.on=False; time.sleep(.3); after=real()
check("who was listening did not hear a thing",ear.left==0 and ear.spare>0 and ear.n>1e6,(ear.left,round(ear.spare,2),ear.n)); print("     sound left at the worst moment",round(ear.spare,1),"s; longest wait",round(ear.gap,2),"s; over 0.9 s:",[(round(a-t),g) for a,g in ear.long])
check("while the copy had no database, no disk and no storage, the real one wrote",worked=={"database":True,"disk":True,"storage":True},worked)
check("its playlists too",lists==sql(LISTS)); check("its settings are the same, letter by letter",before==after,[k for k in before if before[k]!=after[k]]); check("its music too",files()==far)
check("its history went on",played()>live,(live,played()))
check("nobody called drill ever was here",sql("SELECT count(*) FROM stations WHERE short_name='drill'")==[["0"]]); check("no database and no user is left",not trials(),trials())
print("== stopped halfway"); c.post(W,{"station":I},want=200); check("it starts",wait(lambda: step()=="starting",60)); time.sleep(3); c.delete(W,want=200); check("it stops, and says so",wait(lambda: step()=="stopped",20),step()); check("nothing is left",wait(lambda: not trials(),20),trials())
c.delete(T+"?files=1&confirm=t167"); c.delete(f"/api/storage/{sid}"); srv.kill(); done(); sys.exit(failed)
