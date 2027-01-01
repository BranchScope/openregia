"""Podcasts: how much room they take, and somebody who writes while the sound is still arriving."""
from lib import *
import http.client
c=admin(); S="/api/stations/demo"; MB=1<<20
for p in c.get(S+"/podcasts"):
    if p["title"].startswith("t83"): c.delete(f"{S}/podcasts/{p['id']}")
def sound(name,sec,k): subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=f=440:d={sec}","-b:a",f"{k}k",name],check=True); return open(name,"rb").read()
store=lambda: next(x for x in c.get("/api/storage") if x["type"]=="podcasts"); used=lambda: store()["used_bytes"]
print("== the room")
was=store(); base=used(); pod=c.post(S+"/podcasts",{"title":"t83"}); E=f"{S}/podcasts/{pod['id']}/episodes"; a=sound("a.mp3",60,128); b=sound("b.mp3",20,128)
def put(e,data,name="a.mp3"): r=c.post(f"{E}/{e}/audio?name={name}&id=t83-{time.time_ns()}&offset=0&total={len(data)}",raw=data); return r if c.status==200 else (c.status,r)
e=c.post(E,{"title":"t83 one"})["id"]; r=put(e,a); check("a sound",isinstance(r,dict) and r["done"],r); check("it takes room",used()==base+len(a),(used(),base,len(a)))
time.sleep(1.1); put(e,b,"b.mp3"); check("another in its place: only that one counts",used()==base+len(b),(used(),base,len(b)))
e2=c.post(E,{"title":"t83 two"})["id"]; put(e2,a); c.delete(f"{E}/{e2}"); check("deleted: its room is free",used()==base+len(b),(used(),base))
r=c.put(f"/api/storage/{was['id']}",{"quota_bytes":base+len(a)+len(b)+1000}); check("little room",c.status==200,r); ok_=[]
for i in range(4):
    e2=c.post(E,{"title":f"t83 {i}"})["id"]; ok_.append(isinstance(put(e2,a),dict)); c.delete(f"{E}/{e2}")
check("one in and one out, over and over",all(ok_),ok_); e2=c.post(E,{"title":"t83 x"})["id"]; put(e2,a); e3=c.post(E,{"title":"t83 y"})["id"]; r=put(e3,a); check("but not one more than fits",isinstance(r,tuple) and r[0]==400,r)
c.put(f"/api/storage/{was['id']}",{"quota_bytes":was["quota_bytes"]})
print("== writing while the sound arrives")
k=http.client.HTTPConnection(HOST,8080,timeout=30); k.putrequest("POST",f"{E}/{e3}/audio?name=a.mp3&id=t83-slow-one&offset=0&total={len(a)}"); [k.putheader(*h) for h in (("Cookie",c.ck),("X-OpenRegia","1"),("Content-Length",str(len(a))))]; k.endheaders(); k.send(a[:len(a)//2]); time.sleep(1)
r=c.put(f"{E}/{e3}",{"title":"t83 another title","description":"Written meanwhile"}); check("a new title",c.status==200,r); k.send(a[len(a)//2:]); x=json.loads(k.getresponse().read()); check("the sound is there",x.get("done"),x)
y=next(x for x in c.get(E) if x["id"]==e3); check("and so is what was written",y["title"]=="t83 another title" and y["description"]=="Written meanwhile" and y["size"]==len(a),y)
print("== the feed")
f=C(); x=f.get(f"/demo/podcast/{pod['id']}/feed").decode(); check("with the episodes that have a sound",x.count("<item>")==3 and "another title" in x,x[-400:])
c.delete(f"{S}/podcasts/{pod['id']}"); check("without the podcast there is nothing left",used()==base,(used(),base))
done()
