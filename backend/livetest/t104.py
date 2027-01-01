"""What is left of a track that is deleted after it was on air: its episode is no longer published without a sound, and the report for the
collecting societies still says who wrote it. Undo puts everything back. And the feed is not sent again to who already has it.
The same for a playlist: its podcast keeps the episodes, the clock goes back to the usual rotation, the vote for the next track stops."""
from lib import *
import html, http.client, re, urllib.parse, uuid
c=admin(); S="/api/stations/demo"; R=S+"/reports/royalties"
def wait(f,t=40,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
text=lambda r: r if isinstance(r,str) else r.decode("utf-8-sig")
for p in c.get(S+"/podcasts"):
    if p["title"].startswith("T104"): c.delete(S+f"/podcasts/{p['id']}")
def new(name,secs=7,**tags):
    args=["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=600:d={secs}","-b:a","128k"]
    for k,v in tags.items(): args+=["-metadata",f"{k}={v}"]
    subprocess.run(args+["/tmp/"+name],check=True); b=open("/tmp/"+name,"rb").read()
    r=c.req("POST",S+f"/media/upload?id={uuid.uuid4()}&offset=0&total={len(b)}&name={name}&dir=",raw=b); check("uploaded",c.status==200,(c.status,r))
    return wait(lambda: next((m for m in c.get(S+"/media?q="+urllib.parse.quote(tags["title"]))["files"] if m["title"]==tags["title"]),None),30)
m=new("t104.mp3",title="T104 gone",artist="The Leavers",composer="Ada Writer",publisher="Small Label")
check("the library has it, with who wrote it",m and m["composer"]=="Ada Writer",m)
c.post(S+f"/media/{m['id']}/queue?when=now"); check("sent on air",c.status<300,c.status)
row=lambda: next((l for l in text(c.get(R+"?format=csv")).splitlines() if "T104 gone" in l),"")
check("it was on air",wait(row,60),row()); check("the report says who wrote it","Ada Writer" in row() and "Small Label" in row(),row())
P=c.post(S+"/podcasts",{"title":"T104 talks"})["id"]; B=S+f"/podcasts/{P}"; c.post(B+"/episodes/from-media",{"ids":[m["id"]]}); check("an episode made from it",c.status==200,c.status)
feed=lambda: text(C().get(f"/demo/podcast/{P}/feed")); page=lambda: C().get(f"/api/public/demo/podcasts/{P}")["episodes"]
check("published","T104 gone" in feed() and len(page())==1,feed()[-400:])
h=http.client.HTTPConnection(HOST,8080); h.request("GET",f"/demo/podcast/{P}/feed"); r=h.getresponse(); n=len(r.read()); tag=r.getheader("ETag"); h.request("GET",f"/demo/podcast/{P}/feed",headers={"If-None-Match":tag or "-"}); r=h.getresponse(); m2=len(r.read())
check("who already has the feed is not sent it again",r.status==304 and m2==0 and n>300,(r.status,tag,n,m2))
c.post(S+"/media/batch",{"ids":[m["id"]],"do":"delete"}); print("    ",c.status)
if c.status>=400: c.delete(S+f"/media/{m['id']}")
check("deleted",c.status==200 and not c.get(S+"/media?q=T104%20gone")["files"],c.status)
e=c.get(B+"/episodes")[0]; check("the episode is not published any more","T104 gone" not in feed() and not page() and not e["is_published"],(e,page()))
check("and the panel says that its sound is missing",not e["media_id"] and not e["media_path"],e)
check("the report still says who wrote the track","Ada Writer" in row() and "Small Label" in row(),row())
a=next(x for x in c.get(S+"/activity?limit=10")["rows"] if x["operation"]=="delete"); c.post(f"/api/changes/{a['change']}/undo",{}); check("undo",c.status==200,c.status)
e=wait(lambda: next((x for x in c.get(B+"/episodes") if x["is_published"]),None),20); check("track and episode are back",e and "T104 gone" in feed() and c.get(S+"/media?q=T104%20gone")["files"],e); check("once in the report",text(c.get(R+"?format=csv")).count("T104 gone")==1)
c.delete(B)
print("== a playlist that others use"); m=c.get(S+"/media?q=T104%20gone")["files"][0]
for x in c.get(S+"/clocks"):
    if x["name"].startswith("T104"): c.delete(f"{S}/clocks/{x['id']}")
L=c.post(S+"/playlists",{"name":"T104 list"})["id"]; c.post(S+"/media/batch",{"ids":[m["id"]],"do":"playlists","add":[L]}); print("     in the playlist",c.status)
P=c.post(S+"/podcasts",{"title":"T104 from a playlist","source":"playlist","playlist_id":L,"auto_publish":True})["id"]; B=S+f"/podcasts/{P}"; check("the podcast takes it from there",len(c.get(B+"/episodes"))==1,c.get(B+"/episodes"))
N=c.post(S+"/announcements",{"name":"T104 says","text":"Hello","is_enabled":False,"voice":c.get(S+"/voices")["voices"][0]["key"]}); K=c.post(S+"/clocks",{"name":"T104 clock","hours":[],"slots":[{"at":0,"do":"playlist","playlist_id":L,"count":2},{"at":20,"do":"announcement","announce_id":N.get("id",0),"count":1},{"at":30,"do":"rotation"}]}); check("a clock with both",c.status==201,(c.status,K,N))
was=c.get(S)["next_vote"]; c.put(S,{"next_vote":{"enabled":True,"playlist_id":L,"every":1,"choices":3}}); check("and a vote",c.get(S)["next_vote"]["playlist_id"]==L)
c.delete(f"{S}/announcements/{N['id']}"); c.delete(f"{S}/playlists/{L}"); check("deleted",c.status==200,c.status); a=next(x for x in c.get(S+"/activity?limit=10")["rows"] if x["operation"]=="delete" and x["target"]=="T104 list")
k=next(x for x in c.get(S+"/clocks") if x["id"]==K["id"]); check("the clock goes back to the usual rotation at those minutes",[(x["at"],x["do"],x["playlist_id"],x["announce_id"]) for x in k["slots"]]==[(0,"rotation",0,0),(20,"rotation",0,0),(30,"rotation",0,0)],k["slots"])
c.put(f"{S}/clocks/{K['id']}",k); check("and can be saved",c.status==200,c.status); x=c.get(S)["next_vote"]; check("the vote stops",not x["enabled"] and x["playlist_id"]==0,x)
p=next(x for x in c.get(S+"/podcasts") if x["id"]==P); check("the podcast is by hand now, with its episodes",p["source"]=="manual" and p["playlist_id"] is None and len(c.get(B+"/episodes"))==1,(p["source"],p["playlist_id"],c.get(B+"/episodes")))
c.put(B,{"description":"still here"}); check("and can be saved too",c.status==200,c.status)
c.post(f"/api/changes/{a['change']}/undo",{"force":True}); p=next(x for x in c.get(S+"/podcasts") if x["id"]==P); check("undo: everything is tied again",c.status==200 and p["playlist_id"]==L and c.get(S)["next_vote"]["playlist_id"]==L,(c.status,p["playlist_id"]))
c.delete(B); c.delete(f"{S}/clocks/{K['id']}"); c.delete(f"{S}/playlists/{L}"); c.put(S,{"next_vote":was}); c.post(S+"/media/batch",{"ids":[m["id"]],"do":"delete"}); done()
