"""An episode and a whole podcast that were deleted come back with their sound: what the page says before deleting is true."""
from lib import *
import html,re,uuid
c=admin(); S="/api/stations/demo"
for p in c.get(S+"/podcasts"):
    if p["title"]=="T100 talks": c.delete(S+f"/podcasts/{p['id']}")
subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=500:d=6","-b:a","128k","/tmp/t100.mp3"],check=True); b=open("/tmp/t100.mp3","rb").read()
P=c.post(S+"/podcasts",{"title":"T100 talks"})["id"]; B=S+f"/podcasts/{P}"; e=c.post(B+"/episodes",{"title":"T100 first"})["id"]
r=c.req("POST",B+f"/episodes/{e}/audio?id={uuid.uuid4()}&offset=0&total={len(b)}&name=t100.mp3",raw=b); check("an episode with its sound",r.get("done"),r)
def sound():
    l=c.get(B+"/episodes"); x=next((x for x in (l if isinstance(l,list) else []) if x["title"]=="T100 first"),None)
    if not x: return 0
    f=C().get(f"/demo/podcast/{P}/feed"); f=f if isinstance(f,str) else f.decode(); u=re.search(r'<enclosure url="https?://[^/]+([^"]+)"',f); x=C(); r=x.get(html.unescape(u[1])) if u else b""; return len(r) if x.status==200 else 0
def undo(name):
    a=next(x for x in c.get(S+"/activity?limit=10")["rows"] if x["operation"]=="delete" and x["target"]==name); r=c.post(f"/api/changes/{a['change']}/undo",{}); return c.status,r
n=sound(); check("it can be heard",n>=len(b)*.9,(n,len(b)))
c.delete(B+f"/episodes/{e}"); check("deleted",c.status==200 and not sound()); r=undo("T100 first"); check("the episode is back, and can be heard",r[0]==200 and sound()==n,(r,sound(),n))
c.delete(B); check("the podcast is deleted",c.status==200 and not sound()); r=undo("T100 talks"); check("the podcast is back, with an episode to hear",r[0]==200 and sound()==n,(r,sound(),n))
c.delete(B); done()
