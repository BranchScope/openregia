"""What is left of a track that is deleted after it was on air: its episode is no longer published without a sound, and the report for the
collecting societies still says who wrote it. Undo puts everything back. And the feed is not sent again to who already has it."""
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
c.delete(B); done()
