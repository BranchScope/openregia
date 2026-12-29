"""New station: uploaded music goes on air by itself; jingles and voice clips stay out of the rotation."""
from lib import *
import uuid, urllib.parse
c=admin(); st=c.post("/api/stations",{"name":"Brand new"}); S=f"/api/stations/{st['id']}"
def up(name,f=440):
    p="/tmp/"+name.replace("/","_"); subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency={f}:duration=20",p],check=True)
    b=open(p,"rb").read(); d,n=name.rsplit("/",1) if "/" in name else ("",name)
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":n,"dir":d}),raw=b); assert c.status==200,(c.status,r); return r
pls=lambda: {p["name"]:p for p in c.get(S+"/playlists")}
names=lambda n: sorted(x["title"] for x in c.get(S+f"/playlists/{pls()[n]['id']}/songs"))
check("linked to the whole storage",[f["path"] for f in pls()["General rotation"]["folders"]]==[""])
up("One - First.mp3"); up("Album/Two - Second.mp3",500); up("Jingles/Three - Jingle A.mp3",600)
check("everything in rotation",names("General rotation")==["First","Jingle A","Second"],names("General rotation"))
t=time.time(); on=None
while time.time()-t<25 and not on: on=c.get("/api/public/brand-new/nowplaying")["now"]; time.sleep(.5)
check("on air without doing anything else",bool(on),on)
j=c.post(S+"/playlists",{"name":"Jingle","is_jingle":True,"type":"per_songs","per_songs":2}); c.post(S+f"/playlists/{j['id']}/folders",{"path":"Jingles"})
check("the jingle leaves the rotation",names("General rotation")==["First","Second"],names("General rotation")); up("Jingles/Three - Jingle B.mp3",650)
check("new ones too",names("General rotation")==["First","Second"] and names("Jingle")==["Jingle A","Jingle B"],(names("General rotation"),names("Jingle")))
subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=frequency=700:duration=5","-c:a","libopus","/tmp/v.webm"],check=True); c.req("POST",S+"/voice?title=Clip",raw=open("/tmp/v.webm","rb").read()); check("the voice clip doesn't get in",names("General rotation")==["First","Second"],(c.status,names("General rotation")))
p=[x for x in c.get(S+f"/playlists/{pls()['General rotation']['id']}/songs") if x["title"]=="First"][0]; c.post(S+f"/playlists/{pls()['General rotation']['id']}/songs/remove",{"ids":[p["id"]]}); c.put(S+f"/playlists/{j['id']}",{**pls()["Jingle"],"weight":5}); check("removed by hand, it stays out",names("General rotation")==["Second"],names("General rotation"))
c.delete(S+f"/playlists/{j['id']}"); check("without the jingle playlist they become tracks again",names("General rotation")==["Jingle A","Jingle B","Second"],names("General rotation"))
c.delete(S+"?confirm=brand-new&files=1"); done()
