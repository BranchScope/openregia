"""Full backup and restore. In two steps, because the server must be off in between: t11.py before, then t11.py after."""
from lib import *
c=admin(); S="/api/stations/demo"
state=lambda: {"playlist":sorted([p["name"],p["num_songs"]] for p in c.get(S+"/playlists")),"tracks":len(c.get(S+"/media?dir=Demo")["files"]),"dj":sorted(d["username"] for d in c.get(S+"/streamers"))}
if sys.argv[1:]==["before"]:
    r=c.post("/api/backups",{"media":True}); check("full backup",c.status==200,r); json.dump(state(),open("/tmp/before.json","w"))
    for p in c.get(S+"/playlists"): c.delete(S+f"/playlists/{p['id']}")
    for d in c.get(S+"/streamers"): c.delete(S+f"/streamers/{d['id']}")
    c.post(S+"/media/batch",{"do":"delete","dirs":["Demo"]}); check("data deleted",state()=={"playlist":[],"tracks":0,"dj":[]},state()); print("FILE",r["path"])
else:
    a=json.load(open("/tmp/before.json")); b=state(); check("everything as before",a==b,(a,b)); check("there was something to restore",a["tracks"]>0 and a["playlist"],a)
    time.sleep(8); o=c.get("/api/public/demo/nowplaying"); check("on air again",o["online"] and o["now"],o.get("now"))
done()
