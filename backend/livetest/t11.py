"""Backup completo e ripristino. In due tempi, perché in mezzo il gestionale va spento: t11.py prima, poi t11.py dopo."""
from lib import *
c=admin(); S="/api/stations/radio-prova"
state=lambda: {"playlist":sorted([p["name"],p["num_songs"]] for p in c.get(S+"/playlists")),"brani":len(c.get(S+"/media?dir=Dimostrazione")["files"]),"dj":sorted(d["username"] for d in c.get(S+"/streamers"))}
if sys.argv[1:]==["prima"]:
    r=c.post("/api/backups",{"media":True}); check("backup completo",c.status==200,r); json.dump(state(),open("/tmp/prima.json","w"))
    for p in c.get(S+"/playlists"): c.delete(S+f"/playlists/{p['id']}")
    for d in c.get(S+"/streamers"): c.delete(S+f"/streamers/{d['id']}")
    c.post(S+"/media/batch",{"do":"delete","dirs":["Dimostrazione"]}); check("dati cancellati",state()=={"playlist":[],"brani":0,"dj":[]},state()); print("FILE",r["path"])
else:
    a=json.load(open("/tmp/prima.json")); b=state(); check("tutto come prima",a==b,(a,b)); check("c'era qualcosa da ripristinare",a["brani"]>0 and a["playlist"],a)
    time.sleep(8); o=c.get("/api/public/radio-prova/nowplaying"); check("di nuovo in onda",o["online"] and o["now"],o.get("now"))
done()
