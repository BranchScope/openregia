"""My tracks: a heart next to a track, the list found again with a private link, two lists put together, everything deleted; the station sees what stays in people's hearts, what does not, and makes a playlist of it."""
from lib import *
import uuid, random
c=admin(); c.put("/api/settings",{"trust_proxy":True}); IP=lambda: f"198.18.{random.randrange(256)}.{random.randrange(1,255)}"; MINE={"X-Forwarded-For":IP()} # a new address each time: new lists have a limit
T="/tmp/t119"; os.makedirs(T,exist_ok=True)
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t119"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t119"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T119"): c.delete(f"/api/roles/{r['id']}")
clean(); st=c.post("/api/stations",{"name":"T119 hearts"}); S="/api/stations/"+st["short_name"]; P="/api/public/"+st["short_name"]
def up(i,title,artist):
    f=f"{T}/{i}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine={250+i*40}:d=8","-ar","22050","-b:a","32k","-metadata",f"title={title}","-metadata",f"artist={artist}",f],check=True)
    b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"{i}.mp3","dir":"T119"}),raw=b); assert c.status==200,(c.status,r); return (r.get("media") or r)["id"]
M=[up(i,f"Song {i}",f"Artist {i}") for i in range(5)]; c.put(S,{"enable_public_page":True,"history_items":20,"broadcast":{**c.get(S)["broadcast"],"duplicate_window":0}})
p=c.post(S+"/playlists",{"name":"Everything","type":"default","is_enabled":True}); c.post(S+f"/playlists/{p['id']}/songs",{"ids":M})
c.post(S+"/start"); songs=lambda: {x["title"]:x["song_id"] for x in c.get(P+"/nowplaying")["history"]}
check("the tracks go on air",len(wait(lambda: (lambda h: h if len(h)>=5 else None)(songs()),120) or {})>=5,songs()); ID=songs()

print("== off to begin with")
me=C(); page=me.get(P); check("no heart on the page",page["hearts"] is False); me.post(P+"/hearts",{"song_id":ID["Song 0"],"on":True}); check("and nobody can leave one",me.status==404,me.status)
r=c.get(S+"/reports/hearts"); check("the statistics say that it is off",r["enabled"] is False and r["total"]["hearts"]==0 and r["rows"]==[],r)

print("== a heart, and the list")
c.put(S,{"enable_hearts":True}); check("turned on, the page knows",me.get(P)["hearts"] is True)
heart=lambda n,key="",on=True: me.post(P+"/hearts",{"song_id":ID.get(n,n),"on":on,"key":key},headers=MINE); rows=lambda key: me.post(P+"/hearts/list",{"key":key})
k=heart("Song 0")["key"]; check("the first heart makes a list, with a long random key",me.status==200 and len(k)>=32,(me.status,k)); k2=heart("Song 1",k)["key"]; k3=heart("Song 1",k)["key"]
check("the others go in the same one, each once",k==k2==k3 and [x["title"] for x in rows(k)]==["Song 1","Song 0"],rows(k)); x=rows(k)[0]; check("with artist, cover and day",x["artist"]=="Artist 1" and "/art/" in x["art"] and x["at"][:2]=="20" and "play" not in x,x)
c.put(S,{"enable_on_demand":True}); check("it can be heard again only where the station allows it",rows(k)[0].get("play"),rows(k)[0]); c.put(S,{"enable_on_demand":False})
heart("no-such-song",k); check("only what was on air here",me.status==400,me.status); heart("",k); check("not nothing",me.status==400,me.status); heart("Song 0",on="yes"); check("nor nonsense",me.status==400,me.status)
for bad in ("x"*32,"","' OR 1=1 --"): rows(bad); check(f"no list opens with {bad[:12]!r}",me.status==404,me.status)
l=me.post(P+"/hearts/link",{"key":k}); check("the private link, with its square",l["url"].endswith(f"/{st['short_name']}/my-tracks#{k}") and l["image"].startswith("data:image/png"),l); me.post(P+"/hearts/link",{"key":"https://example.com"}); check("no square for other addresses",me.status==404,me.status)
me.post("/api/public/demo/hearts/list",{"key":k}); check("another station does not know it",me.status==404,me.status)
w=C(); w.get("/"+st["short_name"]+"/my-tracks"); check("the page opens",w.status==200,w.status)

print("== two devices")
pc=heart("Song 2")["key"]; heart("Song 0",pc); me.post(P+"/hearts/join",{"from":pc,"into":k}); check("put together, each track once",me.status==200 and sorted(x["title"] for x in rows(k))==["Song 0","Song 1","Song 2"],rows(k)); rows(pc); check("the other list is gone",me.status==404,me.status)
me.post(P+"/hearts/join",{"from":k,"into":"x"*32}); check("nothing is lost with a wrong link",len(rows(k))==3)
heart("Song 2",k,False); check("a heart can be taken back",[x["title"] for x in rows(k)]==["Song 1","Song 0"],rows(k)); one=heart("Song 3")["key"]; r=heart("Song 3",one,False); rows(one); check("with the last track the list goes too",r["key"]=="" and me.status==404,(r,me.status))

print("== the station sees it")
keys=[heart("Song 1")["key"] for _ in range(4)]; heart("Song 4",keys[0]); r=c.get(S+"/reports/hearts"); n={x["title"]:x["hearts"] for x in r["rows"]}; check("how many people keep each track",n=={"Song 1":5,"Song 0":1,"Song 4":1} and r["rows"][0]["title"]=="Song 1" and r["total"]=={"people":5,"hearts":7,"fresh":7},(n,r["total"]))
check("nobody's list is in there",not any(y[:10] in json.dumps(r) for y in [k]+keys))
r=c.req("GET",S+"/reports/hearts?by=period&from=2020-01-01&to=2020-01-31"); check("nothing in an old period",r["rows"]==[] and r["total"]["fresh"]==0 and r["total"]["hearts"]==7,r); b=c.req("GET",S+"/reports/hearts?format=csv"); check("a file for a spreadsheet",b"Song 1" in b and b.count(b"\n")>=4,b[:200])
check("few hearts: too early to say anything",c.get(S+"/reports/hearts?by=few")["rows"]==[])
v=C(); v.get(S+"/reports/hearts"); check("not without signing in",v.status==401,v.status); ro=c.post("/api/roles",{"name":"T119 eyes","stations":[{"station_id":st["id"],"actions":["view"]}]}); c.post("/api/users",{"name":"Eyes","email":"t119-eyes@example.test","password":"sample-T119-2026","role_ids":[ro["id"]]}); v.post("/api/auth/login",{"email":"t119-eyes@example.test","password":"sample-T119-2026"}); v.get(S+"/reports/hearts"); check("nor without the permission for statistics",v.status==403,v.status)

print("== a playlist of them")
rule={"enabled":True,"any":False,"limit":0,"sort":"loved","rules":[{"field":"hearts","op":"at_least","value":"2"}]}; r=c.post(S+"/playlists/rules",rule); check("how many there would be",r["count"]==1 and r["some"]==["Artist 1 - Song 1"],r)
q=c.post(S+"/playlists",{"name":"In people's hearts","is_enabled":False,"smart":rule}); inside=lambda: [x["title"] for x in c.get(f"{S}/playlists/{q['id']}/songs")]; check("it fills by itself",wait(lambda: inside()==["Song 1"],30),inside())
heart("Song 0",keys[1]); c.put(f"{S}/playlists/{q['id']}",{"smart":rule}); check("and follows the hearts",wait(lambda: sorted(inside())==["Song 0","Song 1"],30),inside())

print("== two files of the same track become one")
a=up(20,"Song 1 (copy)","Artist 1"); c.post(f"{S}/media/{a}/queue?when=next",want=200); ID=wait(lambda: (lambda h: h if "Song 1 (copy)" in h else None)({**ID,**songs()}),150) or ID; check("the copy goes on air","Song 1 (copy)" in ID,ID)
both=heart("Song 1 (copy)",heart("Song 1")["key"])["key"]; dup=heart("Song 1 (copy)")["key"]; before=c.get(S+"/reports/hearts")["rows"][0]["hearts"]; r=c.post(f"{S}/media/{M[1]}/replace",{"with":a}); check("one file is kept",c.status==200,(c.status,r))
n={x["title"]:x["hearts"] for x in c.get(S+"/reports/hearts")["rows"]}; check("its hearts go to the other one, and nobody has it twice","Song 1 (copy)" not in n and n["Song 1"]==before+1 and [x["title"] for x in rows(both)]==["Song 1"]==[x["title"] for x in rows(dup)],(n,before,rows(both),rows(dup))); [me.post(P+"/hearts/delete",{"key":y}) for y in (both,dup)]

print("== deleted for good")
me.post(P+"/hearts/delete",{"key":k}); check("deleted",me.status==200,me.status); rows(k); check("the link opens nothing",me.status==404,me.status); r=c.get(S+"/reports/hearts"); check("and the station does not count it any more",r["total"]["people"]==4,r["total"])
new=heart("Song 0",k)["key"]; check("a heart with the old key begins a new list",new and new!=k and len(rows(new))==1,new)
c.put(S,{"enable_hearts":False}); heart("Song 2",new); off=me.status; check("turned off: no new hearts, the list can still be read and deleted",off==404 and len(rows(new))==1 and me.post(P+"/hearts/delete",{"key":new}) is not None and me.status==200,(off,me.status)); c.put(S,{"enable_hearts":True})

print("== not too many")
z=C(); codes=[]; crowd={"X-Forwarded-For":IP()}
for i in range(75): z.post(P+"/hearts",{"song_id":ID["Song 0"],"on":True},headers=crowd); codes.append(z.status)
check("new lists from one connection have a limit",codes[0]==200 and codes[-1]==429,(codes[0],codes[-1],codes.index(429) if 429 in codes else None)); r=me.post(P+"/hearts",{"song_id":ID["Song 0"],"on":True},headers={"X-Forwarded-For":IP()}); check("the others go on",me.status==200,me.status)
c.put("/api/settings",{"trust_proxy":False}); clean(); done()
