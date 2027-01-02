"""A station deleted while somebody listens does not answer any more: a new one with the same name is heard, and has its own page."""
from lib import *
import threading, uuid
c=admin(); a=C(); N="t197"
subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=440:d=60","-b:a","96k","/tmp/t197.mp3"],check=True); B=open("/tmp/t197.mp3","rb").read()
def make():
    s=c.post("/api/stations",{"name":N}); S=f"/api/stations/{s['id']}"; r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(B),"name":"g.mp3","dir":""}),raw=B)
    for p in c.get(S+"/playlists"): c.delete(f"{S}/playlists/{p['id']}")
    p=c.post(S+"/playlists",{"name":"P","is_enabled":True,"type":"default"}); c.post(f"{S}/playlists/{p['id']}/songs",{"ids":[(r.get("media") or r)["id"]]},want=200); c.put(S,{"enable_public_page":True},want=200); c.post(S+"/restart"); return s["id"]
def heard(t=40): # somebody who listens, as soon as there is something to hear
    e=time.time()+t
    while time.time()<e:
        k=http.client.HTTPConnection(HOST,8080,timeout=20); k.request("GET","/listen/"+N); r=k.getresponse()
        if r.status==200 and r.read(8000): return k,r
        k.close(); time.sleep(.2)
def hear(r):
    try:
        while r.read1(4096): pass
    except Exception: pass
for s in c.get("/api/stations"):
    if s["name"]==N: c.delete(f"/api/stations/{s['id']}?files=1&confirm={N}")
one=make(); l=[heard() for _ in range(3)]; check("three people hear it",all(l))
for _,r in filter(None,l): threading.Thread(target=hear,args=(r,),daemon=True).start()
c.delete(f"/api/stations/{one}?files=1&confirm={N}"); check("deleted",c.status<300,c.status); two=make(); got=set()
for _ in range(40): got.add((a.get("/api/public/"+N+"/nowplaying") or {}).get("station",{}).get("id"))
check("the new one answers for its name",got=={two},(one,two,got)); k=heard(); check("and is heard",bool(k))
c.delete(f"/api/stations/{two}?files=1&confirm={N}"); done()
