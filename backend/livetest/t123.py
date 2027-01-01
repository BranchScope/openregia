"""t123.py: the team's board. Telegram and the mail server are played by this test. "t123.py remind" also waits for the reminder of the morning, up to 11 minutes."""
from lib import *
import datetime, email, email.policy, http.server, queue, threading, uuid, zoneinfo
from aiosmtpd.controller import Controller
c=admin(); S="/api/stations/demo"; B=S+"/board"; PW2="sample-T123-2026"; v=C(); ZONES=zoneinfo.ZoneInfo
def wait(f,t=20,every=.2):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
mails=[]
class Post:
    async def handle_DATA(s,server,session,env): mails.append((env.rcpt_tos[0],email.message_from_bytes(env.content,policy=email.policy.default))); return "250 OK"
ct=Controller(Post(),hostname="0.0.0.0",port=2525); ct.start()
class Tg(http.server.BaseHTTPRequestHandler):
    news=queue.Queue(); says=[]; down=0
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "null"); m=s.path.split("/")[-1]; r=True
        if m=="getMe": r={"id":1,"username":"radio_test_bot"}
        elif m=="getUpdates":
            try: r=[Tg.news.get(timeout=5)]
            except queue.Empty: r=[]
        elif m=="sendMessage":
            if Tg.down: Tg.down-=1; s.send_response(502); s.send_header("Content-Length","0"); s.end_headers(); return
            Tg.says.append(b); r={"message_id":len(Tg.says)}
        b=json.dumps({"ok":True,"result":r}).encode(); s.send_response(200); s.send_header("Content-Type","application/json"); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9103),Tg).serve_forever,daemon=True).start()
def start(code,who,lang="en"): Tg.news.put({"update_id":time.time_ns()//10**6,"message":{"message_id":1,"text":"/start "+code,"from":{"id":who,"first_name":"X","language_code":lang},"chat":{"id":who,"type":"private"}}})
told=lambda who,word,t=15: wait(lambda: next((x["text"] for x in Tg.says if x["chat_id"]==who and word in x["text"]),None),t)
def clean():
    b=c.get(B)
    for x in b["open"]+b["done"]: c.delete(f"{B}/{x['id']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t123"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T123"): c.delete(f"/api/roles/{r['id']}")
    for d in c.get(S+"/streamers"):
        if d["username"].startswith("t123"): c.delete(f"{S}/streamers/{d['id']}")
    for p in c.get(S+"/podcasts"):
        if p["title"]=="T123 talks": c.delete(f"{S}/podcasts/{p['id']}")
    for s in c.get("/api/stations"):
        if s["short_name"]=="t123": c.delete(f"/api/stations/{s['id']}?files=1&confirm=t123")
clean(); st=c.get(S); sid=st["id"]; old=c.get("/api/settings"); ZONE=st["timezone"]; now=datetime.datetime.now(ZONES(ZONE)); day=lambda n: str((now+datetime.timedelta(days=n)).date())
def person(name,actions,lang="en"):
    r=c.post("/api/roles",{"name":"T123 "+name,"stations":[{"station_id":sid,"actions":actions}]})
    u=c.post("/api/users",{"name":name,"email":f"t123-{name.lower()}@example.test","password":PW2,"role_ids":[r["id"]]})
    w=C(); w.post("/api/auth/login",{"email":f"t123-{name.lower()}@example.test","password":PW2}); check(f"{name} signs in",w.status==200,w.status); w.put("/api/me",{"locale":lang}); return w,u["id"]
ann,ANN=person("Ann",["playlists"]); bob,BOB=person("Bob",["media"],"it"); eve,EVE=person("Eve",["view"])

print("== what everybody can do")
r=ann.get(B); check("empty at first",r["open"]==[] and r["done"]==[] and r["me"]==ANN,r)
x=ann.post(B,{"kind":"todo","text":"  Call the \x07plumber  ","day":day(3)}); check("written",ann.status==200 and x["text"]=="Call the plumber" and x["by_name"]=="Ann" and x["day"]==day(3),x)
check("the others read it, and may not change it",[(y["text"],y["mine"]) for y in bob.get(B)["open"]]==[("Call the plumber",False)],bob.get(B)); body=lambda **k: {"kind":"todo","text":"Changed",**k}
bob.put(f"{B}/{x['id']}",body()); a=bob.status; bob.delete(f"{B}/{x['id']}"); check("   nor delete it",(a,bob.status)==(400,400),(a,bob.status))
c.put(f"{B}/{x['id']}",body(text="Call the plumber today")); check("who runs the station can",c.status==200 and ann.get(B)["open"][0]["text"]=="Call the plumber today",c.status)
bob.put(f"{B}/{x['id']}/done",{"done":True}); r=ann.get(B); check("anybody says that it is done",r["open"]==[] and r["done"][0]["done_by"]=="Bob",r); bob.put(f"{B}/{x['id']}/done",{"done":False}); check("   or that it is not",[y["id"] for y in ann.get(B)["open"]]==[x["id"]] and ann.get(B)["open"][0]["done_by"]=="")
ann.delete(f"{B}/{x['id']}"); check("who wrote it deletes it",ann.status==200 and ann.get(B)["open"]==[])
a=next(z for z in c.get(S+"/activity?limit=10")["rows"] if z["operation"]=="delete"); c.post(f"/api/changes/{a['change']}/undo",{}); check("and it can be put back",c.status==200 and [y["id"] for y in ann.get(B)["open"]]==[x["id"]],(c.status,ann.get(B)["open"])); ann.delete(f"{B}/{x['id']}")

print("== what is refused")
code=lambda w,m,p,b=None: (w.req(m,p,b),w.status)[1]
check("nobody from outside",[code(v,"GET",B),code(v,"GET",B+"/people"),code(v,"POST",B,body()),code(v,"DELETE",B+"/1")]==[401]*4)
for what,b in {"nothing written":body(text=" \n "),"a kind that is not there":body(kind="x"),"a day that is not there":body(day="2026-02-31"),"somebody who is not there":body(user_id=999999),"a DJ who is not there":body(dj_id=999999),"a track that is not there":body(media_id=999999999),"an episode that is not there":body(episode_id=999999999)}.items(): check("   "+what,code(ann,"POST",B,b) in (400,404),ann.status)
t2=c.post("/api/stations",{"name":"T123 Radio","short_name":"t123"}); S2=f"/api/stations/{t2['id']}"; far=c.post(S2+"/board",{"kind":"todo","text":"Of the other station"})
d2=c.post(S2+"/streamers",{"username":"other","password":"secret999","is_active":True}); pod2=c.post(S2+"/podcasts",{"title":"Other"}); ep2=c.post(f"{S2}/podcasts/{pod2['id']}/episodes",{"title":"Other"})
check("another station stays closed",[code(ann,"GET",S2+"/board"),code(ann,"PUT",f"{B}/{far['id']}",body()),code(ann,"DELETE",f"{B}/{far['id']}"),code(ann,"PUT",f"{B}/{far['id']}/done",{"done":True})]==[403,404,404,404])
check("   and nothing of it gets in",[code(ann,"POST",B,body(dj_id=d2["id"])),code(ann,"POST",B,body(episode_id=ep2["id"]))]==[400,404],ann.status)

print("== who has to act is told")
r={p["name"]:p for p in ann.get(B+"/people")}; check("without a mail server and Telegram nobody can be reached, and it says so",r["Bob"]["by"]=="" and "example.test" not in str(ann.get(B+"/people")),r)
c.put("/api/settings",{"smtp_host":"openregia-ci-tool","smtp_port":2525,"smtp_from":"openregia@example.test","smtp_secure":False,"smtp_user":"","base_url":"http://radio.example.test"}); c.put("/api/system/telegram",{"token":"12345:"+"a"*35}); check("mail server and bot chosen",c.status==200,c.status)
start(ann.post("/api/me/telegram")["url"].split("start=")[1],71); check("Ann connects Telegram",wait(lambda: ann.get("/api/me/telegram")["chats"],60))
dj=c.post(S+"/streamers",{"username":"t123leo","password":"secret999","display_name":"Leo","is_active":True}); P=lambda what="",**k: v.post("/api/public/demo/studio/shifts"+(what and "/"+what),{"user":"t123leo","password":"secret999",**k})
r=P("telegram"); start(r["bot"].split("start=")[1] if "start=" in str(r.get("bot")) else str(r.get("url")).split("start=")[1],72,"it"); check("and so does Leo, a DJ without an account",wait(lambda: P()["connected"],60),r)
r={p["name"]:(p["by"],p["dj"]) for p in ann.get(B+"/people")}; check("how each of them is reached",(r["Ann"],r["Bob"],r["Leo"])==(("telegram",False),("email",False),("telegram",True)),r)
m=next((m for m in c.get(S+"/media?flat=1&limit=1")["files"]),None); Tg.says.clear()
x=bob.post(B,{"kind":"todo","text":"Cut the silence at the start","user_id":ANN,"media_id":m["id"],"day":day(2)}); s=told(71,"Cut the silence"); print("   ",str(s).replace("\n"," / "))
check("on Telegram: who asks, what, which track, by when, where",s and "Bob gives you something to do" in s and m["title"] in s and "By " in s and f"/station/" in s and "/board" in s,s)
ann.post(B,{"kind":"todo","text":"Order the new microphone","user_id":BOB}); got=wait(lambda: [m for to,m in mails if to=="t123-bob@example.test"]); t=got[0].get_body(("plain",)).get_content() if got else ""; print("   ",got and got[0]["subject"],"/",t.strip().replace("\n"," / ")[:200])
check("by email to who has no Telegram, in their language",got and "Ann ti affida" in str(got[0]["subject"]) and "Order the new microphone" in t and "/board" in t,got and got[0]["subject"])
n=len(Tg.says); ann.post(B,{"kind":"todo","text":"A thing of mine","user_id":ANN}); time.sleep(2); check("nobody is told what they wrote themselves",len(Tg.says)==n,Tg.says[n:])
ann.put(f"{B}/{x['id']}",body()); check("who has to do it may not rewrite it",ann.status==400); bob.put(f"{B}/{x['id']}",{"kind":"todo","text":"Cut the silence at the start, twice","user_id":ANN,"media_id":m["id"],"day":day(2)}); time.sleep(2); check("a small change tells nobody again",len(Tg.says)==n,Tg.says[n:])
bob.put(f"{B}/{x['id']}",{"kind":"todo","text":"Now it is for Leo","dj_id":dj["id"],"media_id":m["id"]}); s=told(72,"Now it is for Leo"); check("when it passes to somebody else, they are told",s and "Bob ti affida" in s and "/demo/dj" in s,s)
check("what is waiting for a DJ is in their page",[y["text"] for y in P()["board"]]==["Now it is for Leo"] and P()["board"][0]["track"]["id"]==m["id"],P()["board"]); P("done",id=x["id"]); check("   where they say that it is done",ann.get(B)["done"][0]["done_by"]=="Leo",ann.get(B)["done"][:1])
Tg.down=1; bob.post(B,{"kind":"todo","text":"While the line was down","user_id":ANN}); check("when the line is down it arrives later",told(71,"While the line was down",40))

print("== from a shift to the next")
ann.post(B,{"kind":"shift","text":"Nobody has hours yet"}); time.sleep(2); check("without shifts it just waits on the board",not told(72,"Nobody has hours",1) and "Nobody has hours yet" in [y["text"] for y in P()["board"]])
at=now+datetime.timedelta(hours=3); h=lambda t: t.hour*100+t.minute; c.put(f"{S}/streamers/{dj['id']}",{"schedule":[{"start_time":h(at),"end_time":h(at+datetime.timedelta(hours=1)),"days":[]}]}); check("Leo has the next shift",P()["turns"],P())
ann.post(B,{"kind":"shift","text":"The left player skips"}); s=told(72,"The left player skips"); check("whoever comes next is told",s and "Ann lascia detto" in s,s)
P("hand",note="Only Leo has shifts"); check("with the only shifts nobody hands over to themselves",v.status==200 and not told(72,"Only Leo has shifts",3),Tg.says[-1:])
mia=c.post(S+"/streamers",{"username":"t123mia","password":"secret999","display_name":"Mia","is_active":True}); M=lambda what: v.post("/api/public/demo/studio/shifts/"+what,{"user":"t123mia","password":"secret999"}); start(M("telegram")["url"].split("start=")[1],73); wait(lambda: any(p["name"]=="Mia" and p["by"]=="telegram" for p in ann.get(B+"/people")),60)
at=at+datetime.timedelta(hours=1); c.put(f"{S}/streamers/{mia['id']}",{"schedule":[{"start_time":h(at),"end_time":h(at+datetime.timedelta(hours=1)),"days":[]}]}); P("hand",note="Mia comes after me"); check("   it goes to the next one who is somebody else",told(73,"Mia comes after me") and not told(72,"Mia comes after me",1),Tg.says[-2:])
P("hand",note="The window is open"); r=next(y for y in ann.get(B)["open"] if y["text"]=="The window is open"); check("a DJ leaves word too",r["by_name"]=="Leo" and r["kind"]=="shift" and r["by_id"]==0,r); P("hand",note="  "); check("   but not without words",v.status==400,v.status)
mine=ann.post(B,{"kind":"todo","text":"Only for Ann","user_id":ANN}); P("done",id=mine["id"]); a=v.status; P("done",id=far["id"]); check("a DJ can't tick what is not for them",(a,v.status)==(404,404),(a,v.status)); v.post("/api/public/demo/studio/shifts/hand",{"user":"t123leo","password":"wrong","note":"x"}); check("   nor write without the password",v.status==403,v.status)

print("== notes")
subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=500:d=6","-b:a","128k","-metadata","title=T123 song","/tmp/t123.mp3"],check=True); b=open("/tmp/t123.mp3","rb").read()
f=lambda q: next(iter(c.get(S+"/media?flat=1&limit=5&q="+q)["files"]),None); c.req("POST",f"{S}/media/upload?id={uuid.uuid4()}&offset=0&total={len(b)}&name=t123.mp3&dir=",raw=b); m=wait(lambda: f("T123 song"),30); check("a track",m,m)
x=ann.post(B,{"kind":"note","text":"It ends suddenly","media_id":m["id"],"user_id":BOB,"day":day(1)}); check("a note has no day and nobody to do it",ann.status==200 and not x["user_id"] and not x["day"],x); r=next(y for y in bob.get(B)["open"] if y["id"]==x["id"]); check("with the track it is about",r["track"]=={"id":m["id"],"title":"T123 song","artist":m["artist"]},r)
p=c.post(S+"/podcasts",{"title":"T123 talks"}); e=c.post(f"{S}/podcasts/{p['id']}/episodes",{"title":"T123 first"}); y=ann.post(B,{"kind":"note","text":"The guest wants to hear it first","episode_id":e["id"]}); r=next(z for z in bob.get(B)["open"] if z["id"]==y["id"]); check("a note on an episode",r["episode"]["title"]=="T123 first" and r["episode"]["podcast_id"]==p["id"],r)
c.delete(f"{S}/podcasts/{p['id']}"); ids=lambda: [z["id"] for z in ann.get(B)["open"]]; check("it goes away with the podcast",y["id"] not in ids())
a=next(z for z in c.get(S+"/activity?limit=10")["rows"] if z["operation"]=="delete" and z["target"]=="T123 talks"); c.post(f"/api/changes/{a['change']}/undo",{}); check("   and comes back with it",c.status==200 and y["id"] in ids(),(c.status,ids()))
c.post(S+"/media/batch",{"do":"delete","ids":[m["id"]]}); check("and the other one with its track",wait(lambda: x["id"] not in ids(),15),ids())

print("== who leaves")
c.delete(f"/api/users/{ANN}"); r=c.get(B)["open"]; z=next(z for z in r if z["id"]==mine["id"]); check("what they had to do is nobody's, and stays",z["user_id"] is None and z["who"]=="" and z["by_name"]=="Ann",z); t0=time.time(); [c.get(B) for _ in range(10)]; print(f"   the board is read in {(time.time()-t0)*100:.0f} ms")
k=[eve.post(B,{"kind":"note","text":str(i)}) and eve.status for i in range(62)]; check("not too many at once",k[:60]==[200]*60 and k[60]==429,k[55:])

if "remind" in sys.argv:
    print("== the morning of the day"); off=(12-datetime.datetime.now(datetime.timezone.utc).hour); zone=f"Etc/GMT{-off:+d}" if off else "UTC" # where it is noon now
    c.put(S,{"timezone":zone}); today=str(datetime.datetime.now(ZONES(zone)).date()); x=c.post(B,{"kind":"todo","text":"Water the plants","user_id":BOB,"day":"2099-01-01"}); wait(lambda: any("Water" in str(m) for _,m in mails)); mails.clear()
    y=c.post(B,{"kind":"todo","text":"Said today for today","user_id":BOB,"day":today}); wait(lambda: mails); mails.clear(); c.put(f"{B}/{x['id']}",{"kind":"todo","text":"Water the plants","user_id":BOB,"day":today}); check("the day is today",c.status==200,c.status)
    got=wait(lambda: [m for to,m in mails if to=="t123-bob@example.test"],660,2); check("they are reminded",got and "Oggi hai una cosa da fare" in str(got[0]["subject"]) and "Water the plants" in got[0].get_body(("plain",)).get_content(),got and got[0]["subject"]); time.sleep(5); check("   once, and not of what they were told today",len(mails)==1,len(mails))
    c.put(S,{"timezone":ZONE})
c.put("/api/system/telegram",{"token":""}); c.put("/api/settings",{"smtp_host":old.get("smtp_host",""),"smtp_from":old.get("smtp_from",""),"base_url":old.get("base_url","")}); clean(); ct.stop(); check("nothing is left",c.get(B)["open"]==[] and c.get(B)["done"]==[]); done()
