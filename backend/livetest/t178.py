"""The posters: they make themselves for shows, episodes, events and guests, follow what they announce, and are corrected by hand."""
from lib import *
import datetime, io, struct as _s, zipfile
c=admin(); NAME="t178"; sql=Pg(); SIZES={"square":(1080,1080),"portrait":(1080,1350),"story":(1080,1920),"screen":(1920,1080),"wide":(1200,630)}
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); st=c.post("/api/stations",{"name":NAME}); I=st["id"]; S=f"/api/stations/{I}"; P=S+"/posters"; c.put(S,{"timezone":"Europe/Rome"}); base=c.get("/api/settings")["base_url"]
c.put("/api/settings",{"base_url":"https://radio.example.com"})
def size(b): # of a JPEG
    i=2
    while i<len(b):
        k,n=b[i+1],_s.unpack(">H",b[i+2:i+4])[0]
        if 0xC0<=k<=0xC3: h,w=_s.unpack(">HH",b[i+5:i+9]); return w,h
        i+=2+n
def png(w,h,rgb):
    import zlib
    part=lambda k,d: _s.pack(">I",len(d))+k+d+_s.pack(">I",zlib.crc32(k+d))
    return b"\x89PNG\r\n\x1a\n"+part(b"IHDR",_s.pack(">IIBBBBB",w,h,8,2,0,0,0))+part(b"IDAT",zlib.compress((b"\0"+bytes(rgb)*w)*h))+part(b"IEND",b"")
draw=lambda k,f="square.jpg",q="": c.get(f"{P}/{k}/{f}{q}")
say=lambda k: c.get(f"{P}/{k}",want=200)
print("== by themselves")
check("nothing to announce, no posters",c.get(P)["posters"]==[])
pl=c.post(S+"/playlists",{"name":"Night","source":"songs","schedule":[{"start_time":2100,"end_time":2200,"days":[]}]}); sh=c.post(S+"/shows",{"name":"Late Shift","hosts":["Anna","Marco"],"playlists":[pl["id"]]}); SH=f"show-{sh['id']}"
before=draw(SH); old=c.get(f"{S}/shows/{sh['id']}/poster?shape=square"); check("the one of a show is the one of always",isinstance(old,bytes) and old==before,(c.status,len(before)))
at=(datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(days=3)).replace(hour=19,minute=0,second=0,microsecond=0); ev=c.post(S+"/agenda",{"title":"Summer night","place":"The square","starts_at":at.isoformat(),"ends_at":(at+datetime.timedelta(hours=3)).isoformat(),"is_enabled":True}); EV=f"event-{ev['id']}"
po=c.post(S+"/podcasts",{"title":"Talks","is_enabled":True}); EP="episode-"+str(sql(f"INSERT INTO episodes (podcast_id,title,created_at) VALUES ({po['id']},'The first one',now()) RETURNING id")[0][0])
l={x["key"]:x for x in c.get(P,want=200)["posters"]}; check("a show, an event and an episode",set(l)=={SH,EV,EP},list(l)); check("the show says its next time",l[SH]["when"].endswith("9:00 PM") and l[SH]["line"]=="Anna, Marco",l[SH])
check("the event says its date",l[EV]["when"].startswith(at.strftime("%A, %B ")) and str(at.day) in l[EV]["when"] and l[EV]["line"]=="The square",l[EV]["when"]); check("the episode its podcast",l[EP]["when"]=="New episode" and l[EP]["line"]=="Talks",l[EP])
check("with the words to go with it",l[EV]["caption"].split("\n")==["Summer night",l[EV]["when"],"The square",f"https://radio.example.com/{NAME}/event/{ev['id']}"],l[EV]["caption"])
for k in (SH,EV,EP): check(f"every size of {k.split('-')[0]}",all(size(draw(k,f"{z}.jpg"))==w for z,w in SIZES.items()))
check("a small one for the list",size(draw(EV,"square.jpg","?small=1"))==(540,540)); z=zipfile.ZipFile(io.BytesIO(draw(EV,"all.zip"))); check("all of them in one file",sorted(z.namelist())==sorted(x+".jpg" for x in SIZES) and z.testzip() is None,z.namelist())
for f in ("huge.jpg","square.png","square","../x"): draw(EV,f); check("there is no "+f,c.status in (404,301,307),c.status)
print("== corrected by hand")
one=draw(EV); c.put(f"{P}/{EV}",{"title":"Summer night, again","line":"The square","when":"","style":"full","logo":None},want=200); x=say(EV); check("what was written",x["title"]=="Summer night, again" and x["style"]=="full" and x["when"]==l[EV]["when"],x); check("only what is different is kept",x["own"]["line"]=="" and x["own"]["when"]=="",x["own"]); check("the picture is another",draw(EV)!=one)
c.put(f"{S}/agenda/{ev['id']}",{**ev,"place":"The theater"}); check("the rest goes on following the event",say(EV)["line"]=="The theater",say(EV)["line"]); c.put(f"{P}/{EV}",{"style":"upside down"}); check("refused: a look that does not exist",c.status==400,c.status)
a=say(EV); r=c.req("POST",f"{P}/{EV}/photo",raw=png(64,64,(0,0,255)),want=200); check("a photo of its own",r["photo"] and r["version"]!=a["version"],r); blue=draw(EV); c.req("POST",f"{P}/{EV}/photo",raw=b"not a picture"); check("refused: not a picture",c.status==400 and draw(EV)==blue,c.status)
try_=draw(EV,"square.jpg",'?as='+urllib.parse.quote(json.dumps({"title":"Only a trial"}),safe="")); check("seen before it is saved",try_[:2]==b"\xff\xd8" and try_!=blue and say(EV)["title"]=="Summer night, again")
c.delete(f"{P}/{EV}"); x=say(EV); check("back to automatic",x["own"] is None and x["title"]=="Summer night" and not x["photo"],x)
c.put(P,{"style":"words","logo":None},want=200); check("the look of all of them",{x["style"] for x in c.get(P)["posters"]}=={"words"}); check("the show that is sent before it starts has it too",c.get(f"{S}/shows/{sh['id']}/poster?shape=square")!=before); c.put(P,{"style":"split","logo":None}); check("and back: the same picture as before",draw(SH)==before)
print("== a guest")
c.post(P,{"title":" "}); check("refused: without a name",c.status==400); g=c.post(P,{"title":"Giulia Verdi","show_id":sh["id"]},want=200); check("the day comes from the show",g["when"]==l[SH]["when"] and g["line"]=="Guest on Late Shift",g); c.req("POST",f"{P}/{g['key']}/photo",raw=png(90,60,(200,30,30)),want=200); check("with a photo",say(g["key"])["photo"])
c.put(f"{P}/{g['key']}",{"title":"Giulia Verdi","line":"Her new record","when":g["when"],"style":"split","show_id":None},want=200); x=say(g["key"]); check("another line",x["line"]=="Her new record" and x["starts"] is None,x); n=c.post(S+"/people/find",{"q":"Giulia Verdi"}); check("found when they ask for their data","posters" in json.dumps(n),n); c.delete(f"{P}/{g['key']}"); c.get(f"{P}/{g['key']}"); check("gone",c.status==404,c.status)
print("== who can"); o=c.post("/api/stations",{"name":"t178b"}); O=f"/api/stations/{o['id']}/posters"; c.get(f"{O}/{EV}"); check("another station does not see it",c.status==404,c.status); c.put(f"{O}/{EV}",{"title":"x"}); check("nor change it",c.status==404,c.status); c.post(O,{"title":"Guest","show_id":sh["id"]}); check("nor use its shows",c.status==404,c.status); C().get(f"{P}/{EV}"); n=C(); n.get(P); check("nor who is not signed in",n.status==401,n.status)
print("== it goes away with the station"); c.put(f"{P}/{SH}",{"title":"Mine"},want=200); copy=c.post(f"{S}/clone",{"name":"t178c","parts":{}}); check("a copy has the look, not the corrections",c.status<300 and c.get(f"/api/stations/{copy['id']}/posters")["posters"]==[] and sql(f"SELECT count(*) FROM posters WHERE station_id={copy['id']} AND kind<>'usual'")[0][0] in (0,"0"),(c.status,copy))
for n in (NAME,"t178b","t178c"): c.delete(f"/api/stations/{n}?confirm={n}&files=1")
check("nothing left",str(sql(f"SELECT count(*) FROM posters WHERE station_id={I}")[0][0])=="0"); c.put("/api/settings",{"base_url":base}); done()
