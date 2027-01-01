"""A DJ is deleted: their recordings stay under their name, or go away with them, and both can be undone. A recording becomes an episode without a show."""
from lib import *
c=admin(); S="/api/stations/demo"
def wait(f,t=30,every=.4):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
for d in c.get(S+"/streamers"):
    if d["username"]=="t99dj": c.delete(S+f"/streamers/{d['id']}?recordings=delete")
for p in c.get(S+"/podcasts"):
    if p["title"]=="T99 talks": c.delete(S+f"/podcasts/{p['id']}")
st=c.get(S); c.put(S,{"enable_streamers":True,"broadcast":{**st["broadcast"],"record_streams":True}}); wait(lambda: c.get(S+"/overview")["status"]["running"],40)
past=lambda q="": c.get(S+"/broadcasts?limit=200"+q)
def dj(): return c.post(S+"/streamers",{"username":"t99dj","password":"sample-t99","display_name":"Nora Nine","is_active":True})["id"]
def show(sec=8):
    was={x["id"] for x in past()["rows"]}
    subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=500:d={sec}","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://t99dj:sample-t99@{HOST}:8000/demo"],timeout=sec+30)
    return wait(lambda: next((x for x in past()["rows"] if x["id"] not in was and x["recording_path"] and x["ended_at"]),None))
def sound(i): r=c.get(S+f"/broadcasts/{i}/audio"); return len(r) if c.status==200 else 0
def undo():
    a=next(x for x in c.get(S+"/activity?limit=20")["rows"] if x["operation"]=="delete" and x["target"]=="Nora Nine"); r=c.post(f"/api/changes/{a['change']}/undo",{}); return c.status,r
d=dj(); a,b=show(),show(); check("two recordings",a and b and a["host"]=="" and a["streamer"]["display_name"]=="Nora Nine",(a,b))
n=past(f"&streamer={d}"); check("how many, and how much room they take",n["total"]==2 and n["kept"]==2 and n["size"]==a["recording_size"]+b["recording_size"],{k:n[k] for k in ("total","kept","size")})
r=c.post(S+f"/broadcasts/{a['id']}/episode",{"title":"First talk"}); check("a new podcast needs a name",c.status==400,r)
r=c.post(S+f"/broadcasts/{a['id']}/episode",{"podcast":999999,"title":"First talk"}); check("a podcast that is not there",c.status==404,(c.status,r))
r=c.post(S+f"/broadcasts/{a['id']}/episode",{"name":"T99 talks","title":"First talk"}); pod=r.get("podcast"); e=c.get(S+f"/podcasts/{pod}/episodes"); e=e if isinstance(e,list) else e["rows"]; check("the recording is an episode, without a show",c.status==200 and [x["title"] for x in e]==["First talk"] and e[0]["length"]>5,(r,e))
r=c.post(S+f"/broadcasts/{a['id']}/episode",{"podcast":pod,"title":"Again"}); check("only once",c.status==400,r)
x=next(x for x in past()["rows"] if x["id"]==a["id"]); check("the list says in which podcast",x["podcast_id"]==pod and x["episode_id"],x)
r=c.post(S+f"/broadcasts/{b['id']}/episode",{"podcast":pod,"title":"Second talk"}); check("the second goes in the same podcast",c.status==200 and r["podcast"]==pod,r)
ep=next(x for x in past()["rows"] if x["id"]==b["id"])["episode_id"]; c.delete(S+f"/podcasts/{pod}/episodes/{ep}"); check("an episode that is gone no longer counts",next(x for x in past()["rows"] if x["id"]==b["id"])["episode_id"] is None)
print("== deleted, and the recordings stay")
c.delete(S+f"/streamers/{d}"); l=[x for x in past()["rows"] if x["id"] in (a["id"],b["id"])]; check("they are still there, with the name",c.status==200 and len(l)==2 and all(x["host"]=="Nora Nine" and not x.get("streamer") for x in l),l); check("and can be heard",sound(a["id"])==a["recording_size"])
r=c.get(S+f"/broadcasts/{a['id']}/transcript"); check("and edited from the words",c.status==200 and r["recording"]["host"]=="Nora Nine",(c.status,r))
r=undo(); l=[x for x in past(f"&streamer={d}")["rows"]]; check("undone: they are of that DJ again",r[0]==200 and len(l)==2 and l[0]["streamer"]["display_name"]=="Nora Nine" and l[0]["host"]=="",(r,l))
print("== deleted with the recordings")
c.delete(S+f"/streamers/{d}?recordings=delete"); check("they are gone",c.status==200 and not [x for x in past()["rows"] if x["id"] in (a["id"],b["id"])] and not sound(a["id"]),c.status)
e=c.get(S+f"/podcasts/{pod}/episodes"); e=e if isinstance(e,list) else e["rows"]; check("the episode stays",len(e)==1,e)
r=undo(); check("undone: everything is back",r[0]==200 and past(f"&streamer={d}")["total"]==2 and sound(a["id"])==a["recording_size"] and sound(b["id"])==b["recording_size"],r)
print("== one recording deleted")
c.delete(S+f"/broadcasts/{a['id']}"); e=c.get(S+"/activity?limit=5")["rows"][0]; check("the log says whose it was, and when",e["operation"]=="delete" and e["target"].startswith("Nora Nine, 20") and e["can_undo"],e)
c.post(f"/api/changes/{e['change']}/undo",{}); check("and it comes back",c.status==200 and sound(a["id"])==a["recording_size"],c.status)
c.delete(S+f"/streamers/{d}?recordings=delete"); c.delete(S+f"/podcasts/{pod}"); c.put(S,{"broadcast":st["broadcast"]}); done()
