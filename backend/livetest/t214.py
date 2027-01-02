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
clean(); done()
