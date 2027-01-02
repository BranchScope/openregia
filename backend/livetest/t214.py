"""Special periods together with the rest: the settings in a file, with a theme that the other station does not have yet."""
from lib import *
c=admin(); F="/api/stations/"
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t214"): c.delete(f"{F}{x['short_name']}?files=1&confirm={x['short_name']}")
clean(); a=c.post("/api/stations",{"name":"T214 one"}); b=c.post("/api/stations",{"name":"T214 two"}); A,B=F+a["short_name"],F+b["short_name"]
print("== a period with a theme of the station, in another one")
theme={"id":"snow01","name":"Snow","look":"classic","accent":"#1d4ed8","page":"","font":"","corners":"","blocks":[]}
c.put(A,{"branding":{**c.get(A)["branding"],"themes":[theme]}},want=200)
p=c.get(A+"/playlists")[0]; s=c.post(A+"/seasons",{"name":"Winter","start_date":"2031-12-08","end_date":"2032-01-06","is_enabled":False,"theme":"snow01","playlists":[{"playlist_id":p["id"],"on":False}]},want=201); check("it has its theme",s.get("theme")=="snow01",s)
text=c.get(A+"/file"); text=text if isinstance(text,bytes) else str(text).encode(); check("the file says so",b"snow01" in text and b"Winter" in text)
r=c.req("POST",B+"/file?apply=1",raw=text); check("it is taken",c.status==200 and r["applied"],r)
there=c.get(B)["branding"]["themes"]; w=next((x for x in c.get(B+"/seasons") if x["name"]=="Winter"),{}); check("the theme is there",[x["name"] for x in there]==["Snow"],there); check("and the period wears it",there and w.get("theme")==there[0]["id"],(w.get("theme"),r["notes"]))
r=c.req("POST",B+"/file",raw=text); check("taken again there is nothing to change",not [x for x in r["changes"] if x["part"]=="special_periods"],r["changes"])
print("== taken as it is, without the settings of the station")
d=c.post("/api/stations",{"name":"T214 three"}); G=F+d["short_name"]; r=c.post(G+"/templates/use?apply=1",{"from":a["id"],"kind":"period","id":str(s["id"])}); w=next((x for x in c.get(G+"/seasons") if x["name"]=="Winter"),{})
check("without the theme that is not there",c.status==200 and w and w["theme"]=="",(c.status,r)); check("and it says so",[n for n in r["notes"] if n["part"]=="special_periods" and "theme" in n["text"].lower()],r["notes"])
c.put(A+f"/seasons/{s['id']}",{"theme":""},want=200); r=c.post(G+"/templates/use",{"from":a["id"],"kind":"period","id":str(s["id"])}); check("nothing to say when it had none",not [n for n in r["notes"] if "theme" in n["text"].lower()],r["notes"])
clean(); done()
