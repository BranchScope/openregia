"""Music on another server: guided move, second copy, and the station that keeps playing when the storage is down.
Phases: move, down (the SFTP server is off), up, back."""
from lib import *
c=admin(); S="/api/stations/demo"; phase=sys.argv[1] if len(sys.argv)>1 else "move"
stores=lambda: c.get("/api/storage"); by=lambda n: next((x for x in stores() if x["name"]==n),None)
def wait(f,t=90):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(1)
    return f()
media=lambda: {m["path"]:m for m in c.get(S+"/media?flat=1&limit=500")["files"]}
now=lambda: C().get("/api/public/demo/nowplaying")
sftp={"adapter":"sftp","sftp_host":"openregia-ci-sftp","sftp_port":22,"sftp_user":"tester","password":os.environ.get("SFTP_PASS","")}
def add(name,**k):
    b={"type":"media","name":name,**k}; r=c.post("/api/storage",b)
    if c.status==409: r=c.post("/api/storage",{**b,"sftp_host_key":r["code"][9:]})
    check(f"storage {name} created",c.status==200,(c.status,r)); return r
if phase=="move":
    print("== move to SFTP")
    st=c.get(S); old=next(x for x in stores() if x["id"]==st["media_storage_id"]); before=media(); check("there is music",len(before)>5,len(before))
    pls=c.get(S+"/playlists"); far=add("t17 far",**sftp,path="music/t17")
    c.post(f"/api/storage/{old['id']}/move",{"to":old["id"]}); check("not onto itself",c.status==400,c.status)
    c.post(f"/api/storage/{old['id']}/move",{"to":999999}); check("unknown destination",c.status==400,c.status)
    C().post(f"/api/storage/{old['id']}/move",{"to":far["id"]}); r=c.post(f"/api/storage/{old['id']}/move",{"to":far["id"]}); check("started",c.status==200,r)
    r=wait(lambda: c.get(S)["media_storage_id"]==far["id"]); check("the station switched",r,stores())
    after=media(); check("same tracks",sorted(after)==sorted(before),(len(before),len(after)))
    check("same details and same ids",all(after[p]["id"]==m["id"] and after[p]["unique_id"]==m["unique_id"] for p,m in before.items() if p in after))
    check("playlists untouched",[(p["id"],p.get("songs")) for p in c.get(S+"/playlists")]==[(p["id"],p.get("songs")) for p in pls])
    r=c.post(S+"/media/rescan"); check("a scan finds nothing to do",c.status==200 and all(not r.get(k) for k in ("Added","Updated","Removed","Failed","added","updated","removed","failed")),r)
    o=next(x for x in stores() if x["id"]==old["id"]); check("the old one is free, originals kept",o["stations"]==0 and o["used_bytes"]>0 and not o["move_to"],o)
    c.delete(f"/api/storage/{far['id']}?files=true"); check("the one in use can't be deleted",c.status==400,c.status)
    print("== it plays from the other server")
    c.post(S+"/skip"); time.sleep(4); np=now(); check("on air",bool(np["now"] if "now" in np else np),str(np)[:300]); print("   ",str(np)[:300])
    print("== second copy")
    near=add("t17 near",adapter="local"); r=c.post(f"/api/storage/{far['id']}/mirror",{"to":near["id"]}); check("second copy set",c.status==200,r)
    r=wait(lambda: (by("t17 far") or {}).get("mirror_at")); check("copied",r,by("t17 far")); n=by("t17 near"); check("same size",n["used_bytes"]==by("t17 far")["used_bytes"],(n["used_bytes"],by("t17 far")["used_bytes"]))
    c.put(S,{"media_storage_id":near["id"]}); check("a second copy can't be used by a station",c.status==400,c.status)
    c.delete(f"/api/storage/{near['id']}"); check("nor deleted",c.status==400,c.status)
if phase=="down":
    print("== the storage is off")
    m=list(media().values()); check("tracks still listed",len(m)>5,len(m))
    got=0
    for x in m[:6]:
        b=c.get(f"{S}/media/{x['id']}/audio"); got+=c.status in (200,206) and len(b)>10000
    check("every track can still be read",got==6,got)
    seen=set()
    for _ in range(4):
        c.post(S+"/skip"); time.sleep(5); seen.add(c.get(S)and c.get(S+"/overview")["on_air"]["title"])
    check("the program goes on",len(seen)>1,seen)
    h=c.get(S+"/health"); check("the notice says so",any("second copy" in str(x.get("title")) for x in h),h)
    r=c.post(S+"/media/rescan"); check("a scan deletes nothing",len(media())==len(m),(c.status,r))
if phase=="up":
    print("== the storage is back")
    far=by("t17 far"); near=by("t17 near"); c.post(f"/api/storage/{far['id']}/mirror",{"to":near["id"]}); t=far["mirror_at"]
    check("the second copy updates again",wait(lambda: by("t17 far")["mirror_at"]!=t and not by("t17 far")["mirror_error"],60),by("t17 far"))
    print("== the second copy becomes the main one")
    n=len(media()); r=c.post(f"/api/storage/{far['id']}/move",{"to":near["id"]}); check("started",c.status==200,r)
    check("switched",wait(lambda: c.get(S)["media_storage_id"]==near["id"]),stores()); check("same tracks",len(media())==n); check("no second copy left",by("t17 far")["mirror_id"]==0)
    c.delete(f"/api/storage/{far['id']}?files=true"); check("remote files are never deleted",c.status==400,c.status); c.delete(f"/api/storage/{far['id']}"); check("remote storage forgotten",c.status==200,c.status)
    print("== freeing the space of the originals")
    o=next(x for x in stores() if x["type"]=="media" and not x["stations"] and x["used_bytes"]>0); r=c.delete(f"/api/storage/{o['id']}?files=true"); check("old storage deleted with its files",c.status==200,r)
    x=next(iter(media().values())); b=c.get(f"{S}/media/{x['id']}/audio"); check("the station still has its music",c.status in (200,206) and len(b)>10000,c.status)
    c.put("/api/settings",{"cache_gb":0}); check("the cache is never zero",c.get("/api/settings")["cache_gb"]==1); c.put("/api/settings",{"cache_gb":5})
done()
