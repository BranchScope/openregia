"""Archivio S3 che smette di rispondere mentre la stazione è in onda."""
from lib import *
import uuid, boto3, signal
c=admin(); ME=os.popen("hostname -i").read().split()[0]; os.makedirs("snd",exist_ok=True)
for x in c.get("/api/stations"):
    if x["short_name"].startswith("t8"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
for x in c.get("/api/storage"):
    if x["name"].startswith("t8"): c.delete(f"/api/storage/{x['id']}")
def wait(f,t=25,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
def s3on(): 
    p=subprocess.Popen(["moto_server","-H","0.0.0.0","-p","5556"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(4); return p
srv=s3on(); b=boto3.client("s3",endpoint_url="http://127.0.0.1:5556",aws_access_key_id="k",aws_secret_access_key="s",region_name="us-east-1"); b.create_bucket(Bucket="radio")
sid=c.post("/api/storage",{"type":"media","name":"t8 s3","adapter":"s3","s3_endpoint":f"http://{ME}:5556","s3_region":"us-east-1","s3_bucket":"radio","s3_access_key":"k","secret_key":"s","s3_path_style":True})["id"]
r=c.post("/api/stations",{"name":"T8 remota"}); n=r["short_name"]; T="/api/stations/"+n; c.put(T,{"media_storage_id":sid})
ids=[]
for i in range(5):
    p=f"snd/t8-{i}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency={300+i*80}:sample_rate=44100:duration=9","-metadata",f"title=Remoto {i}","-metadata",f"artist=Nuvola {i}",p],check=True); d=open(p,"rb").read()
    r=c.req("POST",T+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(d),"name":os.path.basename(p),"dir":""}),raw=d); ids.append(r["media"]["id"])
pl=c.get(T+"/playlists"); p=pl[0] if pl else c.post(T+"/playlists",{"name":"Tutto","is_enabled":True}); c.post(T+f"/playlists/{p['id']}/songs",{"ids":ids}); c.post(T+"/start",{})
np=lambda: c.get(f"/api/public/{n}/nowplaying"); title=lambda:(np().get("now") or {}).get("title","")
check("in onda da S3",wait(lambda:"Remoto" in title(),40),np()); time.sleep(25)
# congelato, non chiuso: le connessioni restano aperte e mute, il caso peggiore
srv.send_signal(signal.SIGSTOP); print("  -- S3 congelato"); seen=set(); slow=0; bad=0; t0=time.time()
while time.time()-t0<100:
    t=time.time(); r=c.get("/api/stations"); o=c.get(T+"/overview"); slow=max(slow,time.time()-t); seen.add(title()); time.sleep(1)
check("il gestionale risponde sempre in fretta",slow<2,f"{slow:.1f}s"); check("la radio continua con i brani già scaricati",len([x for x in seen if "Remoto" in x])>=3,seen); print("   ",seen,f"attesa massima {slow:.2f}s")
h=c.get(T+"/health"); check("avviso nella panoramica","archivio" in json.dumps(h,ensure_ascii=False),h)
srv.send_signal(signal.SIGCONT); print("  -- S3 riparte"); check("avviso sparito",wait(lambda:"non risponde" not in json.dumps(c.get(T+"/health"),ensure_ascii=False),60,2)); b1=title(); check("continua a cambiare brano",wait(lambda:title()!=b1,40),b1)
srv.kill(); time.sleep(1); print("  -- S3 spento"); a=title(); t=time.time(); c.get(T+"/media"); print("    pagina musica",c.status,f"{time.time()-t:.1f}s"); check("ancora in onda",wait(lambda:title()!=a and "Remoto" in title(),60),title())
c.delete(T+"?files=1&confirm="+n); done()
