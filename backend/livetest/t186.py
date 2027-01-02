"""Templates: a playlist, a clock, a show, a theme or a period goes to another station, or is kept ready for the next one. What is there already never changes, nothing goes on air by itself, and only who may can take and bring."""
from lib import *
import uuid, zlib
c=admin(); T="/tmp/t186"; os.makedirs(T,exist_ok=True)
def png(n=24):
    d=b"".join(b"\0"+b"".join(bytes((x*9%256,y*7%256,120)) for x in range(n)) for y in range(n)); k=lambda t,b: struct.pack(">I",len(b))+t+b+struct.pack(">I",zlib.crc32(t+b))
    return b"\x89PNG\r\n\x1a\n"+k(b"IHDR",struct.pack(">IIBBBBB",n,n,8,2,0,0,0))+k(b"IDAT",zlib.compress(d))+k(b"IEND",b"")
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t186"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for x in c.get("/api/templates"):
        if x["from"].startswith("T186"): c.delete(f"/api/templates/{x['id']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t186"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T186"): c.delete(f"/api/roles/{r['id']}")
clean(); a,b,far=[c.post("/api/stations",{"name":"T186 "+n}) for n in ("one","two","far")]; A,B,F=["/api/stations/"+x["short_name"] for x in (a,b,far)]; c.put(B,{"media_storage_id":c.get(A)["media_storage_id"]},want=200)
def up(i,title,sec=8,S=A):
    f=f"{T}/{i}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine={200+i*23}:d={sec}","-ar","22050","-b:a","32k","-metadata",f"title={title}","-metadata",f"artist=Artist {i}",f],check=True)
    d=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(d),"name":f"{i}.mp3","dir":"T186"}),raw=d); return (r.get("media") or r)["id"]
def playlist(name,ids=(),S=A,**x):
    p=c.post(S+"/playlists",{"name":name,"type":"default","source":"songs","is_enabled":True,**x})["id"]
    if ids: c.post(f"{S}/playlists/{p}/songs",{"ids":list(ids)},want=200)
    return p
M=[up(i,f"Song {i}") for i in range(5)]; same=up(1,"Song 1",S=F)
hits=playlist("Hits",M[:3]); jing=playlist("Jingles",M[3:4],type="per_songs",per_songs=3,is_jingle=True); smart=playlist("Fresh",smart={"enabled":True,"rules":[{"field":"artist","op":"contains","value":"Artist"}]}); eve=playlist("Evening songs",M[3:],schedule=[{"start_time":2000,"end_time":2200,"days":[5]}])
mix=c.post(A+"/playlists",{"name":"Mix","type":"default","source":"group","is_enabled":True,"members":[{"playlist_id":hits,"count":2},{"playlist_id":jing,"count":1}]})["id"]
clock=c.post(A+"/clocks",{"name":"Morning","is_enabled":True,"hours":[7,8,9],"slots":[{"at":0,"do":"playlist","playlist_id":hits,"count":0},{"at":30,"do":"playlist","playlist_id":jing,"count":1}]},want=201)["id"]
dj=c.post(A+"/streamers",{"username":"ada","password":"correct horse battery","display_name":"Ada","is_active":True},want=201)["id"]
show=c.post(A+"/shows",{"name":"Evening","text":"Slow songs","hosts":["Ada"],"playlists":[eve],"streamers":[dj]},want=201)["id"]; c.post(f"{A}/shows/{show}/art",raw=png(300)); check("a show with a picture",c.status==200,c.status)
pic=c.post(A+"/pictures",raw=png(200))["id"]; theme={"id":"mine01","name":"Sunset","look":"poster","accent":"#aa3300","page":"","font":"forum","corners":"round","blocks":[{"id":"blok1","kind":"picture","half":False,"title":"","text":"","image":pic,"link":""},{"id":"blok2","kind":"text","half":False,"title":"Hello","text":"From the radio","image":"","link":""}]}
c.put(A,{"branding":{**c.get(A)["branding"],"themes":[theme]}},want=200)
names=lambda S,w="playlists": sorted(x["name"] for x in c.get(f"{S}/{w}")); one=lambda S,w,n: next((x for x in c.get(f"{S}/{w}") if x["name"]==n),None)
use=lambda S,apply=False,**k: c.post(S+"/templates/use"+("?apply=1" if apply else ""),{"from":a["id"],**k}); parts=lambda l: sorted((x["part"],x["name"]) for x in l)
start={S:names(S) for S in (B,F)}
print("== a clock, with what it is made of")
r=use(B,kind="clock",id=str(clock)); check("first it says what would come",parts(r["made"])==[("clocks","Morning"),("playlists","Hits"),("playlists","Jingles")] and r["there"]==[] and (r["tracks"],r["found"])==(4,4) and not r["applied"],r); check("and nothing has happened",names(B)==start[B] and names(B,"clocks")==[])
r=use(B,True,kind="clock",id=str(clock)); k=one(B,"clocks","Morning"); p={x["name"]:x for x in c.get(B+"/playlists")}; check("then it is there, turned off",k and not k["is_enabled"] and k["hours"]==[7,8,9] and not p["Hits"]["is_enabled"] and not p["Jingles"]["is_enabled"],(r,k)); check("its slots are about the playlists of that station",[x["playlist_id"] for x in k["slots"]]==[p["Hits"]["id"],p["Jingles"]["id"]],k)
songs=lambda S,i: [x["title"] for x in c.get(f"{S}/playlists/{i}/songs")]; check("with the tracks, in order",songs(B,p["Hits"]["id"])==["Song 0","Song 1","Song 2"],songs(B,p["Hits"]["id"])); check("the jingle rules too",p["Jingles"]["per_songs"]==3 and p["Jingles"]["is_jingle"],p["Jingles"])
c.put(f"{B}/playlists/{p['Hits']['id']}",{"weight":9,"is_enabled":True}); r=use(B,True,kind="clock",id=str(clock),on=True); check("again: another clock, the same playlists",parts(r["made"])==[("clocks","Morning (2)")] and parts(r["there"])==[("playlists","Hits"),("playlists","Jingles")] and r["name"]=="Morning (2)",r); h=one(B,"playlists","Hits"); check("what was there did not change",h["weight"]==9 and h["is_enabled"] and not one(B,"playlists","Jingles")["is_enabled"],h); check("and it is on, as asked",one(B,"clocks","Morning (2)")["is_enabled"])
def undo(S,name): x=next(x for x in c.get(S+"/activity?limit=30")["rows"] if x["operation"]=="create" and x["target"]==name and not x["undone_at"]); c.post(f"/api/changes/{x['change']}/undo",{}); return c.status
check("it can be undone, all together",undo(B,"Morning (2)")==200 and names(B,"clocks")==["Morning"],names(B,"clocks"))
print("== playlists")
r=use(B,True,kind="playlist",id=str(smart)); s=one(B,"playlists","Fresh"); check("with its rules",s and s["smart"]["enabled"] and s["smart"]["rules"][0]["value"]=="Artist" and r["tracks"]==0,(r,s))
r=use(F,True,kind="playlist",id=str(mix)); g=one(F,"playlists","Mix"); p={x["name"]:x["id"] for x in c.get(F+"/playlists")}; check("a lineup brings its playlists",g and [(m["playlist_id"],m["count"]) for m in g["members"]]==[(p["Hits"],2),(p["Jingles"],1)],(r,g)); check("with another library: only the same song",(r["tracks"],r["found"])==(4,1) and songs(F,p["Hits"])==["Song 1"],r); check("and what is empty is told",any(n["name"]=="Jingles" for n in r["notes"]) and not any(n["name"]=="Hits" for n in r["notes"]),r["notes"])
print("== a show and a theme")
r=use(B,True,kind="show",id=str(show)); w=one(B,"shows","Evening"); e=one(B,"playlists","Evening songs"); check("the show, hidden, with its hours",w and not w["is_enabled"] and w["playlists"]==[e["id"]] and e["schedule"][0]["start_time"]==2000 and w["text"]=="Slow songs",(r,w)); check("people don't come along, and it says so",w["streamers"]==[] and any("ada" in n["text"] for n in r["notes"]),r["notes"]); v=C(); v.get(w["art"].replace("http://localhost","")) if w["art"].startswith("/") else None; check("its picture comes too",w["art_updated_at"]>0 and v.status==200 if w["art"].startswith("/") else w["art_updated_at"]>0,w["art"])
r=use(B,kind="theme",id="mine01"); check("a theme, only looked at",parts(r["made"])==[("themes","Sunset")] and not c.get(B)["branding"]["themes"],r); r=use(B,True,kind="theme",id="mine01"); br=c.get(B)["branding"]; x=(br["themes"] or [{}])[0]; check("it is one more theme, and the page keeps its own",x.get("name")=="Sunset" and x["id"]!="mine01" and not br["theme"] and x["font"]=="forum",br); im=x["blocks"][0]["image"]; v.get(f"/api/public/{b['short_name']}/picture/{im}"); check("with its own copy of the picture",im not in ("",pic) and v.status==200,(im,v.status))
use(B,True,kind="theme",id="mine01"); check("twice: another name",[x["name"] for x in c.get(B)["branding"]["themes"]]==["Sunset","Sunset (2)"])
print("== kept ready")
q=c.post(A+"/templates",{"kind":"clock","id":str(clock),"name":"A good morning"}); check("kept",c.status==200 and q["name"]=="A good morning" and parts(q["with"])==[("playlists","Hits"),("playlists","Jingles")],q); q2=c.post(A+"/templates",{"kind":"theme","id":"mine01"}); q3=c.post(A+"/templates",{"kind":"show","id":str(show)}); mine=lambda: {x["name"]:x for x in c.get("/api/templates") if x["from"]=="T186 one"}; check("they are in the list, without their insides",set(mine())=={"A good morning","Sunset","Evening"} and "data" not in str(mine()),mine())
c.post(A+"/templates",{"kind":"clock","id":"999999"}); z=c.status; c.post(A+"/templates",{"kind":"station","id":"1"}); check("what does not exist can't be kept",(z,c.status)==(404,404),(z,c.status)); c.put(f"/api/templates/{q['id']}",{"name":" "}); z=c.status; c.put(f"/api/templates/{q['id']}",{"name":"Good morning"},want=200); check("renamed, but not to nothing",z==400 and "Good morning" in mine(),z)
print("== who may")
def person(n,grants): r=c.post("/api/roles",{"name":"T186 "+n,"global":[],"stations":grants}); u=c.post("/api/users",{"name":n,"email":f"t186-{n}@example.test","password":"t186-long-enough","role_ids":[r["id"]]}); k=C(); k.post("/api/auth/login",{"email":u["email"],"password":"t186-long-enough"}); return k
two=person("two",[{"station_id":b["id"],"actions":["playlists"]}]); both=person("both",[{"station_id":a["id"],"actions":["playlists"]},{"station_id":b["id"],"actions":["view"]}]); body={"from":a["id"],"kind":"clock","id":str(clock)}
two.post(B+"/templates/use",body); check("nothing is taken from a station where I may not",two.status==403,two.status); two.post(A+"/templates",{"kind":"clock","id":str(clock)}); check("nor kept",two.status in (403,404),two.status); check("nor seen",two.get("/api/templates")==[]); two.post(B+"/templates/use",{"template":q["id"]}); check("nor used",two.status==404,two.status)
l=both.get("/api/templates"); check("who works there sees what it is about",{x["name"] for x in l}=={"Good morning"} and not l[0]["mine"],l); both.delete(f"/api/templates/{q['id']}"); check("but can't delete what others keep",both.status==403,both.status); both.post(B+"/templates/use",body); check("nor bring it where they only look",both.status==403,both.status); g=C(); g.get("/api/templates"); check("nobody without signing in",g.status==401,g.status)
print("== after the station is gone")
c.delete(f"{A}?files=1&confirm={a['short_name']}"); check("what is kept stays",set(mine())=={"Good morning","Sunset","Evening"},mine()); r=c.post(F+"/templates/use?apply=1",{"template":q["id"]}); check("and can be used",c.status==200 and one(F,"clocks","Good morning"),r); r=c.post(F+"/templates/use?apply=1",{"template":q2["id"]}); im=c.get(F)["branding"]["themes"][0]["blocks"][0]["image"]; v.get(f"/api/public/{far['short_name']}/picture/{im}"); check("with its pictures",im and v.status==200,(im,v.status)); r=c.post(F+"/templates/use?apply=1",{"template":q3["id"]}); check("the show too",one(F,"shows","Evening")["art_updated_at"]>0,r)
for x in (q,q2,q3): c.delete(f"/api/templates/{x['id']}",want=200)
check("deleted, and what was made with them stays",not mine() and one(F,"clocks","Good morning") and one(F,"shows","Evening"))
if "keep" not in sys.argv: clean()
done()
