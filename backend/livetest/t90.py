"""The library and what goes on air, looked at again: what went wrong with many tracks, in other languages and with files that come and go.
   python3 t90.py [csv …]: only these parts"""
from lib import *
import csv, hashlib, io, struct, uuid, wave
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
    """A short file, different for each number."""
    b=io.BytesIO(); w=wave.open(b,"wb"); w.setnchannels(1); w.setsampwidth(2); w.setframerate(rate)
    w.writeframes(b"".join(struct.pack("<h",(i*(n+7))%4000-2000) for i in range(int(sec*rate)))); w.close(); return b.getvalue()
def up(b,name,dir="",S=S):
    q=urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":dir})
    r=c.req("POST",S+"/media/upload?"+q,raw=b)
    if c.status!=200: print("upload",c.status,r)
    return r.get("media")
def table(lang="en"):
    t=c.req("GET",S+"/media/export",headers={"X-Language":lang}).decode("utf-8-sig"); d=";" if t.split("\n")[0].count(";")>t.split("\n")[0].count(",") else ","
    return list(csv.reader(io.StringIO(t,newline=""),delimiter=d)),d

def away():
    """A station with its music in an S3 of our own: here files can vanish as they do with a disk that is not connected."""
    import boto3
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t90"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for x in c.get("/api/storage"):
        if x["name"].startswith("t90"): c.delete(f"/api/storage/{x['id']}")
    srv=subprocess.Popen(["moto_server","-H","0.0.0.0","-p","5590"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(4)
    b=boto3.client("s3",endpoint_url="http://127.0.0.1:5590",aws_access_key_id="k",aws_secret_access_key="s",region_name="us-east-1"); b.create_bucket(Bucket="radio")
    me=os.popen("hostname -i").read().split()[0]
    sid=c.post("/api/storage",{"type":"media","name":"t90 s3","adapter":"s3","s3_endpoint":f"http://{me}:5590","s3_region":"us-east-1","s3_bucket":"radio","s3_access_key":"k","secret_key":"s","s3_path_style":True},want=200)["id"]
    n=c.post("/api/stations",{"name":"T90 away"})["short_name"]; T="/api/stations/"+n; c.put(T,{"media_storage_id":sid},want=200); return srv,b,T
def gone(srv,T): c.delete(T+"?files=1&confirm="+T.split("/")[-1]); srv.kill()

if part("csv"):
    for i in range(520): up(sound(i),hashlib.md5(str(i).encode()).hexdigest()+".wav","Many")
    n=c.get(S+"/media?flat=1&per_page=1")["total"]; rows,_=table(); ids=[r[0] for r in rows[1:]]
    check("every track is in the file, once",n>520 and len(ids)==n==len(set(ids)),(n,len(ids),len(set(ids))))
    c.post(S+"/media/batch",{"do":"delete","dirs":["Many"]},want=200)
    m=up(sound(1,20),"Back.wav")
    for lang,title,fade in (("en","New English",1.5),("it","Nuovo Italiano",2.5),("de","Neues Deutsch",3.5),("ja","新しい",0.5)):
        rows,d=table(lang); head=rows[0]; row=next(r for r in rows if r[0]==m["unique_id"]); row[2],row[3],row[15]=title,"Artist "+lang,str(fade)
        o=io.StringIO(); csv.writer(o,delimiter=d).writerows([head,row]); r=c.req("POST",S+"/media/import",raw=o.getvalue().encode())
        x=c.get(S+f"/media/{m['id']}"); check(f"the file comes back as it was exported: {lang}",(x["title"],x["artist"],x["fade_in"])==(title,"Artist "+lang,fade),(x["title"],x["artist"],x["fade_in"],r))
    last=lambda: c.get("/api/audit")["rows"][0]; was=last()["id"]; o=io.StringIO(); csv.writer(o).writerows([["id","album","cue_in"],[m["unique_id"],"Halfway",""],[m["unique_id"],"","99999"]])
    c.req("POST",S+"/media/import",raw=o.getvalue().encode()); s=c.status; x=last(); check("a file that stops at a wrong row leaves a trace of the rows before",s==400 and c.get(S+f"/media/{m['id']}")["album"]=="Halfway" and x["id"]!=was and "CSV" in x["target"],(s,x))
    c.post(S+"/media/batch",{"do":"delete","ids":[m["id"]]})
    p=next(x for x in c.get(S+"/playlists") if x["source"]=="songs" and x["num_songs"]); r=c.post("/api/stations",{"name":"T90 next door"}); T="/api/stations/"+r["short_name"]; c.put(T,{"media_storage_id":c.get(S)["media_storage_id"]},want=200)
    check("a station on the same storage does not see the playlists of the other",c.get(S+f"/media?playlist={p['id']}")["total"]>0==c.get(T+f"/media?playlist={p['id']}")["total"]); c.delete(T+"?confirm="+r["short_name"])
if part("disk"):
    srv,b,T=away(); ms=[up(sound(i,20),f"d{i}.wav",S=T) for i in range(6)]; ids=sorted(m["id"] for m in ms); c.put(T+f"/media/{ids[0]}",{"cue_in":2.5},want=200)
    p=c.post(T+"/playlists",{"name":"Mine"},want=201)["id"]; c.post(T+f"/playlists/{p}/songs",{"ids":ids},want=200)
    now=lambda: (sorted(x["id"] for x in c.get(T+"/media?flat=1&per_page=50")["files"]),sorted(x["media_id"] for x in c.get(T+f"/playlists/{p}/songs")))
    files={x["Key"]:b.get_object(Bucket="radio",Key=x["Key"])["Body"].read() for x in b.list_objects_v2(Bucket="radio")["Contents"]}
    for k in files: b.delete_object(Bucket="radio",Key=k)
    r=c.post(T+"/media/rescan"); s=c.status; check("an empty disk takes no track away",now()==(ids,ids) and s==400,(s,r,now())); print("   ",r)
    for k,v in files.items(): b.put_object(Bucket="radio",Key=k,Body=v)
    r=c.post(T+"/media/rescan",want=200); check("the disk is back: same tracks, same playlists, same points",now()==(ids,ids) and c.get(T+f"/media/{ids[0]}")["cue_in"]==2.5,(r,now()))
    b.delete_object(Bucket="radio",Key=ms[0]["path"]); r=c.post(T+"/media/rescan",want=200); check("a file that was really deleted takes its track away",r["removed"]==1 and ms[0]["id"] not in now()[0]+now()[1],(r,now()))
    gone(srv,T)
if part("rules"):
    a,b=up(sound(21,20),"r1.wav","Rules"),up(sound(22,20),"r2.wav","Rules")
    for m in (a,b): c.put(S+f"/media/{m['id']}",{"genre":"Polka"},want=200)
    p=c.post(S+"/playlists",{"name":"Polka","smart":{"enabled":True,"rules":[{"field":"genre","op":"is","value":"Polka"}]}},want=201); songs=lambda i: {x["media_id"] for x in c.get(S+f"/playlists/{i}/songs")}
    check("the rules fill it",wait(lambda: songs(p["id"])=={a["id"],b["id"]},20),songs(p["id"]))
    n=c.post(S+f"/playlists/{p['id']}/clone",want=200); c.put(S+f"/playlists/{n['id']}",{"is_enabled":True},want=200); c.put(S+f"/media/{b['id']}",{"genre":"Waltz"},want=200)
    check("a track that no longer fits leaves it",wait(lambda: songs(p["id"])=={a["id"]},20),songs(p["id"])); check("and it leaves the copy too",wait(lambda: songs(n["id"])=={a["id"]},20),songs(n["id"]))
    for x in (p,n): c.delete(S+f"/playlists/{x['id']}")
    c.post(S+"/media/batch",{"do":"delete","dirs":["Rules"]})
if part("files"):
    srv,b,T=away(); st=c.get(T)["broadcast"]; c.put(T,{"broadcast":{**st,"write_tags":False}},want=200)
    ms=[up(sound(i+30,20),f"f{i}.wav","Old",S=T) for i in range(3)]; m=ms[0]; c.put(T+f"/media/{m['id']}",{"title":"By hand","artist":"Me"},want=200)
    time.sleep(2) # S3 gives the copies a new date
    c.post(T+"/media/rename",{"from":"Old","name":"New"},want=200); r=c.post(T+"/media/rescan",want=200); x=c.get(T+f"/media/{m['id']}"); check("a renamed folder keeps what was written by hand",(x["path"],x["title"],x["artist"])==("New/f0.wav","By hand","Me"),(x["path"],x["title"],x["artist"],r))
    check("and its files are not read again",r["updated"]==0,r)
    b.put_object(Bucket="radio",Key="New/f1.wav",Body=b"broken"*900); r=c.post(T+"/media/rescan",want=200); check("a file that got damaged is noticed",r["failed"]==1,r)
    r=c.post(T+"/media/rescan",want=200); check("once",r["updated"]==r["failed"]==0,r)
    time.sleep(2); b.put_object(Bucket="radio",Key="New/f1.wav",Body=sound(77,25)); r=c.post(T+"/media/rescan",want=200); check("when it is mended it is read again",r["updated"]==1 and r["failed"]==0 and c.get(T+f"/media/{ms[1]['id']}")["length"]==25,r)
    gone(srv,T)
if part("top"):
    m=up(sound(31,3),"deep.wav","Deep/Down"); c.post(S+"/media/batch",{"do":"move","ids":[m["id"]],"to":""},want=200); check("no destination is the top folder",c.get(S+f"/media/{m['id']}")["path"]=="deep.wav",c.get(S+f"/media/{m['id']}")["path"])
    c.post(S+"/media/batch",{"do":"move","dirs":["Deep/Down"],"to":"/"},want=200); d=c.get(S+"/media/folders"); check("also for a folder","Down" in d and not any(x.startswith("untitled") for x in d),d)
    c.post(S+"/media/folders",{"path":" "}); check("a folder needs a name",c.status==400,c.status); c.post(S+"/media/batch",{"do":"delete","dirs":["Deep","Down"],"ids":[m["id"]]})
if part("uploads"):
    import threading
    got=[]; l=[threading.Thread(target=lambda i=i: got.append((i,(lambda q: C.req(w[i],"POST",S+"/media/upload?"+q,raw=sound(40+i,3+i)))(urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(sound(40+i,3+i)),"name":"01.wav","dir":"Twins"}))))) for i in range(6)]; w=[admin() for _ in l]
    for x in l: x.start()
    for x in l: x.join()
    fs=c.get(S+"/media?dir=Twins")["files"]; check("six files with the same name at the same moment: six tracks",len(fs)==6 and len({round(f["length"]) for f in fs})==6,[(f["path"],f["length"]) for f in fs]); print("   ",sorted(f["path"] for f in fs))
    c.post(S+"/media/batch",{"do":"delete","dirs":["Twins"]})
    loud=lambda lead: (lambda b: b[:44]+b"\0\0"*int(lead*8000)+b[44+int(lead*8000)*2:])(sound(3,20))
    srv,b,T=away(); m=up(loud(5),"News.wav",S=T); cue=lambda: c.get(T+f"/media/{m['id']}"); check("the silence at the beginning is found",wait(lambda: (cue()["auto_cue_in"] or 0)>4,30),cue()["auto_cue_in"])
    time.sleep(2); b.put_object(Bucket="radio",Key="News.wav",Body=loud(1)); c.post(T+"/media/rescan",want=200); check("the news of today, as long as yesterday's, are measured again",wait(lambda: .5<(cue()["auto_cue_in"] or 0)<2,30),cue()["auto_cue_in"])
    gone(srv,T)
done()
