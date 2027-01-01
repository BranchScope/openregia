"""Events: on the public page and off it by themselves, "I'll be there" without signing up, the file for the calendar, the reminder on the phone (here a fake service that opens it as a browser does), the schedule when they go on air, what search engines read."""
from lib import *
import datetime, http.server, random, re, threading, zoneinfo
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.kdf.hkdf import HKDF
c=admin(); c.put("/api/settings",{"trust_proxy":True}); IP=lambda: {"X-Forwarded-For":f"198.18.{random.randrange(256)}.{random.randrange(1,255)}"} # a new address each time: there are limits for each connection
def wait(f,t=10,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t121"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t121"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T121"): c.delete(f"/api/roles/{r['id']}")
clean(); st=c.post("/api/stations",{"name":"T121 Blue Radio","timezone":"Europe/Rome"}); SH=st["short_name"]; S="/api/stations/"+SH; P="/api/public/"+SH; A=S+"/agenda"; c.put(S,{"enable_public_page":True,"enable_streamers":True})
dj=c.post(S+"/streamers",{"username":"t121marta","password":"sample-T121-2026","display_name":"Marta","is_active":True,"enforce_schedule":True,"schedule":[{"start_time":700,"end_time":800,"days":[1]}]},want=201)
tz=zoneinfo.ZoneInfo("Europe/Rome"); now=lambda: datetime.datetime.now(tz).replace(microsecond=0); at=lambda **k: (now()+datetime.timedelta(**k)).isoformat()
v=C(); coming=lambda: [x["title"] for x in v.get(P+"/agenda")]; mine=lambda id: next(x for x in c.get(A) if x["id"]==id)
def new(**k): return c.post(A,{"title":"A night","starts_at":at(days=5),"ends_at":at(days=5,hours=3),**k})
def bad(name,**k): r=new(**k); check(name,c.status==400 and len(str(r.get("error",r)))>10,(c.status,r))

print("== nothing until there is one")
check("the page knows there are none",v.get(P)["events"]==0 and coming()==[]); v.get(P+"/agenda/1"); check("no page either",v.status==404,v.status)
bad("a title is needed",title=" \n "); bad("a day is needed",starts_at="0001-01-01T00:00:00Z"); bad("it cannot end before it starts",ends_at=at(days=4)); bad("not for two months",ends_at=at(days=66)); bad("on air not for more than a day",on_air=True,ends_at=at(days=7)); bad("the tickets are an address",tickets="javascript:alert(1)")
bad("a DJ of this station",on_air=True,streamer_id=99999)

print("== on the public page")
e=new(title=" Jazz in the yard ",text="Three sets.\n</script><script>alert(1)</script>",place="Blue Room",address="12 Example Street, Springfield",tickets="https://tickets.example.com/jazz",counted=True,remind=60); E=e["id"]; check("added",c.status==201 and e["title"]=="Jazz in the yard" and e["is_enabled"] and not e["on_air"],e)
l=v.get(P+"/agenda"); check("there it is",len(l)==1 and l[0]["place"]=="Blue Room" and l[0]["tickets"]=="https://tickets.example.com/jazz" and l[0]["remind"]==60 and not l[0]["over"],l); check("the page knows there is one",v.get(P)["events"]==1)
check("nothing private in it",not {"followers","streamer_id","station_id","is_enabled"}&set(l[0]),l[0].keys())
new(title="Tomorrow",starts_at=at(days=1),ends_at=at(days=1,hours=1)); hid=new(title="A secret",is_enabled=False); check("the nearest first, and not the hidden one",coming()==["Tomorrow","Jazz in the yard"],coming()); v.get(f"{P}/agenda/{hid['id']}"); check("the hidden one has no page",v.status==404,v.status)
png=subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=red:s=300x300","-frames:v","1","-f","image2","-c:v","png","-"],capture_output=True).stdout
check("without a picture, the one of the station",v.get(l[0]["art"]) and v.status==200 and not l[0]["picture"]); c.post(f"{A}/{E}/art",raw=png); check("picture",c.status==200,c.status); x=v.get(f"{P}/agenda/{E}"); v.get(x["art"]); check("the picture is public",x["picture"] and v.status==200 and v.headers.get("Content-Type")=="image/jpeg",v.headers); c.post(f"{A}/{E}/art",raw=b"no"); check("not any file",c.status==400,c.status)

print("== what search engines and who shares it read")
h=v.get(f"/{SH}/event/{E}").decode(); d=re.findall(r'<script type="application/ld\+json">(.*?)</script>',h,re.S); check("one description",len(d)==1,len(d)); d=json.loads(d[0])
check("when, where, which",d["@type"]=="Event" and d["name"]=="Jazz in the yard" and datetime.datetime.fromisoformat(d["startDate"])==datetime.datetime.fromisoformat(x["starts_at"]) and d["location"]["name"]=="Blue Room" and d["location"]["address"]=="12 Example Street, Springfield" and d["offers"]["url"]=="https://tickets.example.com/jazz" and d["eventAttendanceMode"].endswith("OfflineEventAttendanceMode") and d["eventStatus"].endswith("EventScheduled"),d)
check("the text cannot leave its place",d["description"].endswith("</script>") and "alert(1)</script>" not in h,h[:1500]); check("the preview of the link","Jazz in the yard, T121 Blue Radio" in h and f"/agenda/{E}/art.jpg" in h and "Blue Room" in h)
check("not on the other pages","ld+json" not in v.get(f"/{SH}").decode() and "ld+json" not in v.get(f"/{SH}/event/{hid['id']}").decode())

print("== I'll be there")
G=f"{P}/agenda/{E}/going"
def go(key="",on=True,net=None,w=None): w=w or C(); r=w.post(G,{"key":key,"on":on},headers=net or IP()); return w.status,r
s,a=go(); check("one tap",s==200 and a["on"] and len(a["key"])>=20 and a["going"]==1,(s,a)); s,b=go(); check("another person",b["going"]==2 and b["key"]!=a["key"],b); check("twice is still once",go(a["key"])[1]["going"]==2); check("they can take it back",go(a["key"],False)[1]["going"]==1); check("only with their own key",go("x"*30,False)[1]["going"]==1)
check("the page says how many, not who",v.get(f"{P}/agenda/{E}")["going"]==1 and b["key"] not in json.dumps(c.get(A))); check("the key is not kept as it is",Pg()(f"SELECT count(*) FROM event_goings WHERE key_hash='{b['key']}'")[0][0]=="0")
net=IP(); codes=[go(net=net)[0] for _ in range(32)]; check("one connection cannot fill the yard",codes[0]==200 and codes[-1]==429,codes); n=v.get(f"{P}/agenda/{E}")["going"]; check("at most 30 in an hour",n==31,n)
t=new(title="No count",counted=False); w=C(); w.post(f"{P}/agenda/{t['id']}/going",{"on":True},headers=IP()); check("only where the station wants it",w.status==404,w.status); c.delete(f"{A}/{t['id']}")

print("== the calendar")
i=v.get(f"{P}/agenda/{E}/event.ics"); i=i.decode() if isinstance(i,bytes) else str(i); u=i.replace("\r\n ",""); z=datetime.datetime.fromisoformat(x["starts_at"]).astimezone(datetime.timezone.utc)
check("a file that calendars open",v.headers.get("Content-Type","").startswith("text/calendar") and i.startswith("BEGIN:VCALENDAR\r\n") and i.endswith("END:VCALENDAR\r\n") and "jazz-in-the-yard.ics" in v.headers.get("Content-Disposition",""),v.headers); check("with its time and its place",f"DTSTART:{z:%Y%m%dT%H%M%SZ}" in u.replace(z.strftime("%S")+"Z","00Z") or f"DTSTART:{z:%Y%m%dT%H%M}00Z" in u,u); check("and the address of its page",f"/{SH}/event/{E}" in u and "LOCATION:Blue Room\\, 12 Example Street\\, Springfield" in u,u)

print("== on air")
m=(now()+datetime.timedelta(days=2)).replace(hour=22,minute=30,second=0); f=m+datetime.timedelta(hours=3); o=new(title="The long night",starts_at=m.isoformat(),ends_at=f.isoformat(),on_air=True,streamer_id=dj["id"])
s=[y for y in v.get(P+"/schedule") if y["kind"]=="event"]; check("the public schedule has it",len(s)==1 and s[0]["title"]=="The long night" and s[0]["id"]==o["id"] and datetime.datetime.fromisoformat(s[0]["start"])==m and datetime.datetime.fromisoformat(s[0]["end"])==f,s)
w=c.get(f"{S}/calendar?from={now():%Y-%m-%d}&to={now()+datetime.timedelta(days=6):%Y-%m-%d}"); check("the one of the station too, once",[y["kind"] for y in w if y["title"] in ("The long night","Marta") and datetime.datetime.fromisoformat(y["start"])==m]==["event"],w)
slots=lambda: Pg()(f"SELECT start_time,end_time,start_date FROM schedule_items WHERE event_id={o['id']}")
check("it is a shift of the DJ",[tuple(y) for y in slots()]==[("2230","130",f"{m:%Y-%m-%d}")],slots()); d=c.get(f"{S}/streamers/{dj['id']}"); check("which is not among the fixed times",len(d["schedule"])==1 and d["schedule"][0]["start_time"]==700,d["schedule"])
d["display_name"]="Marta B"; c.put(f"{S}/streamers/{dj['id']}",d); check("saving the DJ leaves it there",len(slots())==1,slots()); c.put(f"{A}/{o['id']}",{"starts_at":(m+datetime.timedelta(days=1)).isoformat(),"ends_at":(f+datetime.timedelta(days=1)).isoformat()}); check("it moves with the event",[y[2] for y in slots()]==[f"{m+datetime.timedelta(days=1):%Y-%m-%d}"],slots())
c.put(f"{A}/{o['id']}",{"canceled":True}); check("canceled, it leaves the schedule",not slots() and not [y for y in v.get(P+"/schedule") if y["kind"]=="event"]); check("but not the page","The long night" in coming()); w=C(); w.post(f"{P}/agenda/{o['id']}/going",{"on":True},headers=IP()); check("nobody goes to it",w.status in (400,404),w.status); h=v.get(f"/{SH}/event/{o['id']}").decode(); check("search engines know","schema.org/EventCancelled" in h)
c.put(f"{A}/{o['id']}",{"canceled":False}); check("and back",len(slots())==1); z=st["timezone"]; t=slots()[0][0]; c.put(S,{"timezone":"Asia/Tokyo" if z!="Asia/Tokyo" else "UTC"}); check("with another time zone the DJ has the same instant, at another hour",c.status==200 and len(slots())==1 and slots()[0][0]!=t,(c.status,slots(),t)); c.put(S,{"timezone":z}); check("and back again",slots()[0][0]==t,slots())

print("== live, at the time of the event")
c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"],60); air=lambda sec: subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=440:d={sec}","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://t121marta:sample-T121-2026@{HOST}:8000/{SH}"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); live=lambda: c.get(S+"/overview")["live"]
k=air(8); check("outside their times a DJ stays out",not wait(live,6)); k.wait(); n=new(title="Right now",starts_at=at(minutes=-5),ends_at=at(minutes=30),on_air=True,streamer_id=dj["id"]); k=air(20); check("during the event they go live",wait(live,15),live()); k.kill(); c.delete(f"{A}/{n['id']}")
o2=new(title="The last night",starts_at=at(hours=5),ends_at=at(hours=7),on_air=True,streamer_id=dj["id"]); tu=c.get(f"{S}/shifts") ; check("it is among the next shifts","Marta" in json.dumps(tu) and datetime.datetime.fromisoformat(o2["starts_at"]).astimezone(datetime.timezone.utc).strftime("%H:%M") in json.dumps(tu) or datetime.datetime.fromisoformat(o2["starts_at"]).strftime("%H:%M") in json.dumps(tu),tu); c.delete(f"{A}/{o2['id']}"); c.post(S+"/stop")

print("== who may")
role=c.post("/api/roles",{"name":"T121 shows","stations":[{"station_id":st["id"],"actions":["view","podcasts"]}]}); c.post("/api/users",{"email":"t121@example.test","name":"Lia","password":"sample-T121-2026","role_ids":[role["id"]]}); U=C(); U.post("/api/auth/login",{"email":"t121@example.test","password":"sample-T121-2026"})
U.get(A); check("who looks after the shows sees them",U.status==200,U.status); U.put(f"{A}/{E}",{"text":"Three sets."}); check("and changes them",U.status==200,U.status); U.put(f"{A}/{o['id']}",{"text":"Bring a blanket"}); check("also the one of a DJ",U.status==200,U.status)
U.put(f"{A}/{o['id']}",{"starts_at":at(hours=1),"ends_at":at(hours=2)}); check("but cannot move the time of a DJ",U.status==400,U.status); U.put(f"{A}/{E}",{"on_air":True,"streamer_id":dj["id"]}); check("nor give one",U.status==400,U.status); w=C(); w.get(A); check("not for everybody",w.status==401,w.status); w.post(A,{"title":"x"}); check("who is outside adds nothing",w.status==401,w.status)

print("== the reminder")
PRIV=ec.generate_private_key(ec.SECP256R1()); PUB=PRIV.public_key().public_bytes(serialization.Encoding.X962,serialization.PublicFormat.UncompressedPoint); AUTH=os.urandom(16); got=[]; b64=lambda b: base64.urlsafe_b64encode(b).decode().rstrip("=")
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s): got.append((dict(s.headers),s.rfile.read(int(s.headers["Content-Length"])))); s.send_response(201); s.end_headers()
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9101),H).serve_forever,daemon=True).start()
def opened(m):
    b=m[1]; salt,pub,ct=b[:16],b[21:86],b[86:]; k=lambda s,i,info,n: HKDF(hashes.SHA256(),n,s,info).derive(i); ikm=k(AUTH,PRIV.exchange(ec.ECDH(),ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(),pub)),b"WebPush: info\0"+PUB+pub,32)
    return json.loads(AESGCM(k(salt,ikm,b"Content-Encoding: aes128gcm\0",16)).decrypt(k(salt,ikm,b"Content-Encoding: nonce\0",12),ct,None).rstrip(b"\0")[:-1])
sub={"endpoint":"http://openregia-ci-tool:9101/one","keys":{"p256dh":b64(PUB),"auth":b64(AUTH)}}; ask=lambda **k: v.post(P+"/alerts",{**sub,**k},headers=IP())
r=new(title="Soon",place="Blue Room",starts_at=at(minutes=4),ends_at=at(minutes=5),remind=2,counted=True); R=r["id"]; check("asks for it",ask(event=R,on=True)["events"]==[R]); check("and for another one",ask(event=E,on=True)["events"]==[R,E]); check("the station sees how many",mine(R)["followers"]==1,mine(R)); q=new(title="Quiet",remind=0); ask(event=q["id"],on=True); check("not where there is none",v.status==404,v.status)
sh=c.post(S+"/shows",{"name":"A show"}); ask(show=sh["id"],on=True); check("shows and events stand together",ask()["shows"]==[sh["id"]] and ask()["events"]==[R,E]); c.delete(f"{S}/shows/{sh['id']}"); check("a deleted show leaves the events",ask()["shows"]==[] and ask()["events"]==[R,E],ask())
w=C(); w.post(f"{P}/agenda/{R}/going",{"on":True},headers=IP()); wait(lambda: got,220,1); check("it arrives before the start",len(got)==1 and now()<datetime.datetime.fromisoformat(r["starts_at"]),len(got)); m=opened(got[0]); check("it says what, when and where",m["title"]=="Soon" and "Today" in m["body"] and "Blue Room" in m["body"] and m["url"]==f"/{SH}/event/{R}",m); check("too late to ask again",v.get(f"{P}/agenda/{R}")["remind"]==0 and not ask(event=R,on=True).get("events"),v.status)
c.put(f"{A}/{R}",{"canceled":True}); check("canceled after the reminder, they are still told",wait(lambda: len(got)==2) and opened(got[1])["body"].startswith("Canceled. It was: Today"),[opened(g) for g in got]); c.put(f"{A}/{R}",{"canceled":False}); check("on again: they know that too",wait(lambda: len(got)==3) and opened(got[2])["body"].startswith("Changed. Now it is: Today"),[opened(g) for g in got])
c.put(f"{A}/{E}",{"canceled":True}); check("canceled before it, too",wait(lambda: len(got)==4) and opened(got[3])["title"]=="Jazz in the yard",[opened(g) for g in got]); c.put(f"{A}/{E}",{"text":"Sorry"}); time.sleep(2); check("once",len(got)==4,len(got)); c.put(f"{A}/{E}",{"canceled":False}); wait(lambda: len(got)==5)
c.put(f"{A}/{E}",{"place":"Green Room"}); check("in another place, they are told",wait(lambda: len(got)==6) and "Green Room" in opened(got[5])["body"],[opened(g) for g in got]); c.put(f"{A}/{E}",{"text":"Three sets, outside"}); time.sleep(2); check("not for a word in the text",len(got)==6,len(got))

print("== when it is over")
check("it leaves the page by itself",wait(lambda: "Soon" not in coming(),200,2),coming()); x=v.get(f"{P}/agenda/{R}"); check("its page says so",x["over"] and x["going"]==1,x); w.post(f"{P}/agenda/{R}/going",{"on":True},headers=IP()); check("nobody says yes any more",w.status==400,w.status); check("the station still has it",mine(R)["going"]==1); check("only one reminder",len(got)==6,len(got))

print("== deleted, and put back")
c.post(f"{A}/{o['id']}/art",raw=png); c.delete(f"{A}/{o['id']}"); check("deleted",c.status==200 and "The long night" not in coming() and not slots())
c.post(f"/api/changes/{c.get(S+'/activity?limit=5')['rows'][0]['change']}/undo",{"force":False}); check("put back, with its place in the schedule",c.status==200 and "The long night" in coming() and len(slots())==1,(c.status,coming(),slots())); z=v.get(f"{P}/agenda/{o['id']}"); red=v.get(z["art"]); check("and its picture",z["picture"] and v.status==200 and len(red)<9000,(z,len(red)))
c.delete(f"{A}/{E}"); check("its reminders go with it",ask()["events"]==[],ask()); v.get(f"{P}/agenda/{E}"); check("and its page",v.status==404,v.status); check("and who was coming",Pg()(f"SELECT count(*) FROM event_goings WHERE event_id={E}")[0][0]=="0")
cp=c.post(S+"/clone",{"name":"T121 copy","parts":{"streamers":True}}); k=Pg()(f"SELECT count(*) FROM schedule_items s JOIN streamers d ON d.id=s.streamer_id WHERE d.station_id={cp['id']} AND (s.event_id IS NOT NULL OR s.start_date<>'')") if "id" in cp else [[cp]]; check("a copy of the station has the DJs and not the nights",k[0][0]=="0",k)
clean(); c.put("/api/settings",{"trust_proxy":False}); check("a deleted station leaves nothing",Pg()(f"SELECT (SELECT count(*) FROM events WHERE station_id={st['id']})+(SELECT count(*) FROM push_subs WHERE station_id={st['id']})")[0][0]=="0")
done()
