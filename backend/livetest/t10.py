"""Stazione nuova: la musica caricata va in onda da sola; sigle e voci restano fuori dalla rotazione."""
from lib import *
import uuid, urllib.parse
c=admin(); st=c.post("/api/stations",{"name":"Appena nata"}); S=f"/api/stations/{st['id']}"
def up(name,f=440):
    p="/tmp/"+name.replace("/","_"); subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency={f}:duration=20",p],check=True)
    b=open(p,"rb").read(); d,n=name.rsplit("/",1) if "/" in name else ("",name)
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":n,"dir":d}),raw=b); assert c.status==200,(c.status,r); return r
pls=lambda: {p["name"]:p for p in c.get(S+"/playlists")}
names=lambda n: sorted(x["title"] for x in c.get(S+f"/playlists/{pls()[n]['id']}/songs"))
check("collegata a tutto l'archivio",[f["path"] for f in pls()["Rotazione generale"]["folders"]]==[""])
up("Uno - Primo.mp3"); up("Album/Due - Secondo.mp3",500); up("Sigle/Tre - Sigla A.mp3",600)
check("tutto in rotazione",names("Rotazione generale")==["Primo","Secondo","Sigla A"],names("Rotazione generale"))
t=time.time(); on=None
while time.time()-t<25 and not on: on=c.get("/api/public/appena-nata/nowplaying")["now"]; time.sleep(.5)
check("in onda senza fare altro",bool(on),on)
j=c.post(S+"/playlists",{"name":"Jingle","is_jingle":True,"type":"per_songs","per_songs":2}); c.post(S+f"/playlists/{j['id']}/folders",{"path":"Sigle"})
check("la sigla esce dalla rotazione",names("Rotazione generale")==["Primo","Secondo"],names("Rotazione generale")); up("Sigle/Tre - Sigla B.mp3",650)
check("anche quelle nuove",names("Rotazione generale")==["Primo","Secondo"] and names("Jingle")==["Sigla A","Sigla B"],(names("Rotazione generale"),names("Jingle")))
subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=frequency=700:duration=5","-c:a","libopus","/tmp/v.webm"],check=True); c.req("POST",S+"/voice?title=Voce",raw=open("/tmp/v.webm","rb").read()); check("la voce registrata non entra",names("Rotazione generale")==["Primo","Secondo"],(c.status,names("Rotazione generale")))
p=[x for x in c.get(S+f"/playlists/{pls()['Rotazione generale']['id']}/songs") if x["title"]=="Primo"][0]; c.post(S+f"/playlists/{pls()['Rotazione generale']['id']}/songs/remove",{"ids":[p["id"]]}); c.put(S+f"/playlists/{j['id']}",{**pls()["Jingle"],"weight":5}); check("tolto a mano resta fuori",names("Rotazione generale")==["Secondo"],names("Rotazione generale"))
c.delete(S+f"/playlists/{j['id']}"); check("senza playlist di sigle tornano brani",names("Rotazione generale")==["Secondo","Sigla A","Sigla B"],names("Rotazione generale"))
c.delete(S+"?confirm=appena-nata&files=1"); done()
