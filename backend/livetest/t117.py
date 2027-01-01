"""Everything that pointed at something that was deleted goes on working: its page opens, it is saved again as it is, and nothing of the
server complains. A track, a playlist, a DJ, a podcast, a campaign, an announcement, a show, a live video."""
from lib import *
import re, urllib.parse, uuid
c=admin(); S="/api/stations/demo"; made=[]
def wait(f,t=40,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def old(path,key="name"):
    for x in c.get(S+path) or []:
        if str(x.get(key,"")).startswith("T117"): c.delete(S+path+f"/{x['id']}")
for p in ("/automations","/rundowns","/shows","/campaigns","/announcements","/podcasts","/playlists","/streamers","/lives","/clocks","/pads"): old(p,"title" if p=="/podcasts" else "display_name" if p=="/streamers" else "name")
def new(path,**b): r=c.post(S+path,b); check("made: "+path,c.status<300,(c.status,r)); return r
def track(t):
    f=f"/tmp/{uuid.uuid4()}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine={500+len(made)*40}:d=8","-metadata","title="+t,"-metadata","artist=T117 People","-b:a","128k",f],check=True); b=open(f,"rb").read()
    c.req("POST",S+f"/media/upload?id={uuid.uuid4()}&offset=0&total={len(b)}&name={urllib.parse.quote(t)}.mp3&dir=",raw=b); m=wait(lambda: next((m for m in c.get(S+"/media?q="+urllib.parse.quote(t))["files"] if m["title"]==t),None),30); made.append(m["id"]); return m["id"]
M=[track(f"T117 {x}") for x in "ABCDE"]
P=new("/playlists",name="T117 list",source="songs",type="default",is_enabled=True,weight=1)["id"]; c.post(S+"/media/batch",{"ids":M,"do":"playlists","add":[P]})
G=new("/playlists",name="T117 group",source="group",type="default",is_enabled=True,weight=1,members=[{"playlist_id":P}]).get("id")
D=new("/streamers",username="t117dj",password="a long password 117",display_name="T117 DJ",is_active=True)["id"]
K=new("/podcasts",title="T117 talks")["id"]; c.post(S+f"/podcasts/{K}/episodes/from-media",{"ids":[M[0]]})
H=new("/shows",name="T117 show",is_enabled=True,playlists=[P],streamers=[D],podcast_id=K,text="x",hosts=[],announce=0)["id"]
VOICE=c.get(S+"/voices")["voices"][0]["key"]
N=new("/announcements",name="T117 news",text="Hello",voice=VOICE,is_enabled=False,intro_id=M[1],bed_id=M[2])["id"]
V=new("/lives",name="T117 video",platform="custom",address="rtmp://example.com/x",key="k",is_enabled=False)["id"]
CA=new("/campaigns",name="T117 ad",spots=[M[1],M[2]],is_enabled=True,per_day=3,versions=[{"name":"T117 near","countries":["IT"],"places":[],"km":0,"spots":[M[3]]}])["id"]
R=new("/rundowns",name="T117 rundown",show_id=H,items=[{"kind":"track","title":"first","media_id":M[0]},{"kind":"talk","title":"hi","text":"hi","seconds":60}])["id"]
B=new("/pads",name="T117 pad",media_id=M[1])["id"]
U=new("/automations",name="T117 auto",when="clock",clock=300,days=[],is_enabled=False,then=[{"do":"track","id":M[0]},{"do":"announcement","id":N},{"do":"playlist_on","id":P},{"do":"live_on","id":V}])["id"]
W=new("/automations",name="T117 after",when="recording",is_enabled=False,then=[{"do":"podcast","id":K}])["id"]
c.post(S+"/given",{"show_id":H}); print("     given",c.status)
c.put(S,{"next_vote":{"enabled":True,"playlist_id":P,"every":1,"choices":3}}); c.post(S+f"/media/{M[0]}/queue?when=next"); print("     queued",c.status)
doc=c.get("/api/openapi.json")["paths"]; pages=[p.replace("{station}","demo") for p in doc if "GET" in map(str.upper,doc[p]) and "{station}" in p and p.count("{")==1 and not re.search("art|image|audio|avatar|icon|manifest|stream|events|export|download|zip|/live$|/now$|m3u|pls",p)]
THINGS={"playlists":[P,G],"streamers":[D],"podcasts":[K],"shows":[H],"announcements":[N],"lives":[V],"campaigns":[CA],"rundowns":[R],"pads":[B],"automations":[U,W]}
def look(what,gone=(),broken=()):
    """Every page opens, and everything that is left can be saved as it is. broken: what has to be completed by hand, and says so."""
    bad=[]
    for p in pages:
        try: r=c.get(p)
        except Exception as e: bad.append((p,type(e).__name__)); continue
        if c.status>=500: bad.append((p,c.status,str(r)[:120]))
    for k,ids in THINGS.items():
        l={x["id"]:x for x in c.get(S+"/"+k)}
        for i in ids:
            if i in gone.get(k,()) if gone else False: 
                if i in l: bad.append((k,i,"still there"))
                continue
            if i not in l: bad.append((k,i,"disappeared")); continue
            r=c.get(f"{S}/{k}/{i}"); r=r if c.status==200 else l[i]; a=c.put(f"{S}/{k}/{i}",r); ok=c.status<300
            if ok==((k,i) in broken): bad.append((k,i,c.status,a if not ok else "saved, and it should not"))
    for p in (f"/demo/podcast/{K}/feed",f"/api/public/demo/shows/{H}","/api/public/demo/shows","/demo/schedule","/demo"):
        C0=C(); C0.get(p)
        if C0.status>=500: bad.append((p,C0.status))
    check("after "+what+": every page opens, and everything can be saved",not bad,bad)
warn=lambda: [x["title"] for x in (c.get(S+"/health") or []) if "T117" in x["title"]]
look("nothing"); check("nothing to say about them",not warn(),warn())
if "stop" in sys.argv: done(); sys.exit()
gone={}
def drop(kind,*ids,broken=()):
    for i in ids:
        r=c.delete(f"{S}/{kind}/{i}"); check("deleted: "+kind,c.status==200,(c.status,r)); gone.setdefault(kind,[]).append(i)
    time.sleep(1); look("deleting: "+kind,gone,broken)
get=lambda k,i: next(x for x in c.get(f"{S}/{k}") if x["id"]==i)
c.post(S+"/media/batch",{"ids":M[:4],"do":"delete"}); check("deleted: the tracks",c.status==200,c.status); time.sleep(1); gone["pads"]=[B]; look("deleting the tracks",gone,[("automations",U),("campaigns",CA)])
c.put(S+f"/automations/{W}",{"is_enabled":True}); print("     on",c.status); x=get("campaigns",CA); print("    ",x["spots"],x["files"],x["versions"]); x=get("announcements",N); print("    ",x["intro_id"],x["bed_id"]); x=get("rundowns",R) ; print("    ",x.get("items"))
print("    ",[s for s in get("automations",U)["then"]])
drop("lives",V,broken=[("automations",U),("campaigns",CA)]); drop("announcements",N,broken=[("automations",U),("campaigns",CA)]); c.put(S+f"/campaigns/{CA}",{"versions":[],"spots":[]}); w=warn(); check("the overview says that the sponsor has nothing to play",len(w)==1 and "T117 ad" in w[0],w); drop("playlists",P,broken=[("automations",U),("playlists",G)])
print("    ",get("shows",H)["playlists"],get("playlists",G).get("members"),c.get(S)["next_vote"])
drop("streamers",D,broken=[("automations",U),("playlists",G)]); print("    ",get("shows",H)["streamers"])
drop("podcasts",K,broken=[("automations",U),("automations",W),("playlists",G)]); w=warn(); check("and that the automation uses something deleted",any("T117 after" in x for x in w),w); print("    ",get("shows",H)["podcast_id"])
drop("shows",H,broken=[("automations",U),("automations",W),("playlists",G)]); print("    ",get("rundowns",R)["show_id"],c.get(S+"/given"))
drop("campaigns",CA,broken=[("automations",U),("automations",W),("playlists",G)]); drop("rundowns",R,broken=[("automations",U),("automations",W),("playlists",G)]); drop("playlists",G,broken=[("automations",U),("automations",W)]); drop("automations",U,W)
c.post(S+"/media/batch",{"ids":M,"do":"delete"}); done()
