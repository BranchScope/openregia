"""t124.py: sponsors help themselves. The mail server and Telegram are played by this test."""
from lib import *
import datetime, email, email.policy, http.server, queue, re, threading, uuid
from aiosmtpd.controller import Controller
c=admin(); S="/api/stations/demo"; A=S+"/sponsor-asks"; v=C(); PW2="sample-T124-2026"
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
    news=queue.Queue(); says=[]
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "null"); m=s.path.split("/")[-1]; r=True
        if m=="getMe": r={"id":1,"username":"radio_test_bot"}
        elif m=="getUpdates":
            try: r=[Tg.news.get(timeout=5)]
            except queue.Empty: r=[]
        elif m=="sendMessage": Tg.says.append(b); r={"message_id":len(Tg.says)}
        b=json.dumps({"ok":True,"result":r}).encode(); s.send_response(200); s.send_header("Content-Type","application/json"); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9103),Tg).serve_forever,daemon=True).start()
def clean():
    for x in c.get(S+"/campaigns"):
        if x["name"].startswith("T124"): c.delete(f"{S}/campaigns/{x['id']}")
    for x in c.get(S+"/media?flat=1&q=T124&limit=50")["files"]: c.post(S+"/media/batch",{"do":"delete","ids":[x["id"]]})
    for u in c.get("/api/users"):
        if u["email"].startswith("t124"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T124"): c.delete(f"/api/roles/{r['id']}")
clean(); st=c.get(S); old=c.get("/api/settings"); c.put("/api/settings",{"smtp_host":"","base_url":""})
def sound(name,*a):
    subprocess.run(["ffmpeg","-y","-v","error",*a,"/tmp/"+name],check=True); return open("/tmp/"+name,"rb").read()
def sine(s): return ["-f","lavfi","-i",f"sine=500:d={s}"]
ad=sound("t124.wav",*sine(12),"-ac","2","-metadata","comment=a secret of who made it"); other=sound("t124b.mp3",*sine(8),"-b:a","128k")
mine=c.post(S+"/campaigns",{"name":"T124 Bakery","per_day":4,"notes":"pays late"}); rival=c.post(S+"/campaigns",{"name":"T124 Rival","per_day":2})
D=lambda x: f"{S}/campaigns/{x['id']}/page"

print("== the address")
r=c.get(D(mine)); check("closed at first",r["url"]=="" and r["seen_at"] is None,r)
r=c.post(D(mine)); key=r["url"].split("/")[-1]; check("opened: a long random code",r["url"].endswith("/demo/sponsor/"+key) and len(key)>=24,r); P="/api/public/demo/sponsor/"+key; RK=c.post(D(rival))["url"].split("/")[-1]; R="/api/public/demo/sponsor/"+RK
d=v.get(P); check("the sponsor enters without an account",v.status==200 and d["sponsor"]=="T124 Bakery" and d["plan"]["per_day"]==4,(v.status,d)); check("   and no search engine, cache or other site hears of it",v.headers.get("X-Robots-Tag")=="noindex" and v.headers.get("Cache-Control")=="no-store" and v.headers.get("Referrer-Policy")=="no-referrer",v.headers)
check("they read nothing of the others, nor what the station notes for itself",all(x not in json.dumps(d) for x in ("Rival","pays late","@",key)) and "notes" not in d,d)
w=C(); h=w.get(f"/demo/sponsor/{key}"); h=h.decode() if isinstance(h,bytes) else str(h); check("the page itself says nothing either",w.status==200 and "noindex" in h+str(w.headers) and "Bakery" not in h,(w.status,w.headers))
bad=[(v.get(x),v.status)[1] for x in ("/api/public/demo/sponsor/"+"x"*24,"/api/public/demo/sponsor/"+key[:-1],P+"/asks/1/audio")]; check("a wrong address opens nothing",bad==[404]*3,bad)
check("the station sees that it was opened",c.get(D(mine))["seen_at"])
for m,p in (("GET",D(mine)),("POST",D(mine)),("DELETE",D(mine)),("GET",A),("GET",A+"/1/audio"),("POST",A+"/1/answer")):
    v.req(m,p,{} if m!="GET" else None); check(f"   {m} {p.split('demo')[1]} is not for who has no account",v.status==401,v.status)
role=c.post("/api/roles",{"name":"T124","stations":[{"station_id":st["id"],"actions":["view","studio"]}]}); c.post("/api/users",{"name":"Dan","email":"t124-dan@example.test","password":PW2,"role_ids":[role["id"]]}); dan=C(); dan.post("/api/auth/login",{"email":"t124-dan@example.test","password":PW2})
check("nor for who does not manage the sponsors",[(dan.get(x),dan.status)[1] for x in (D(mine),A)]==[403,403],dan.status)

print("== what they upload")
def piece(b,at,total,id,name="x.mp3",p=P): return v.req("POST",f"{p}/recording?id={id}&offset={at}&total={total}&name={name}",raw=b)
def up(b,name="Christmas ad.wav",p=P,size=8<<20):
    id=uuid.uuid4().hex; r=piece(b[:size],0,len(b),id,name,p)
    for at in range(size,len(b),size): r=piece(b[at:at+size],at,len(b),id,name,p)
    return r.get("ask",r)
for what,b in {"not a sound":b"<html>hello</html>"*50,"empty":b"","too short":sound("a.mp3",*sine(1),"-b:a","128k"),"too long":sound("b.mp3",*sine(320),"-b:a","32k"),"only silence":sound("c.mp3","-f","lavfi","-i","anullsrc=d=10","-b:a","64k"),"a list of other files":b"#EXTM3U\n#EXTINF:10,\nfile:///etc/passwd\n"}.items():
    r=up(b); check("refused: "+what,v.status==400 and r.get("error"),(v.status,r)); print("      ",r.get("error"))
check("nothing of them is kept",v.get(P)["asks"]==[] and c.get(A)=={"waiting":[],"answered":c.get(A)["answered"]})
r=piece(b"x",0,(60<<20)+1,uuid.uuid4().hex); check("refused: more than 60 MB, at the first piece",v.status==400 and r.get("error"),(v.status,r)); r=v.req("POST",P+"/recording?name=a.mp3",raw=b"x"); check("   and a file that does not say how big it is",v.status==400,v.status)
one,two,three=(uuid.uuid4().hex for _ in range(3)); half=len(other)//2; r=piece(other[:half],0,len(other),one); check("half a file is only kept to one side",v.status==200 and r=={"done":False} and v.get(P)["asks"]==[] and c.get(A)["waiting"]==[],r)
piece(other[:half],0,len(other),one,p=R); piece(other[half:],half,len(other),one,p=R); a=v.status; z=v.get(R)["asks"]; check("   the same name from another sponsor is another file",a==200 and len(z)==1,(a,z)); v.delete(f"{R}/asks/{z[0]['id']}")
piece(other[half+9:],half+9,len(other),one); check("   a piece out of place is refused, and says where to go on",v.status==409 and v.headers.get("X-Upload-Offset")==str(half),(v.status,v.headers)); r=piece(other[half:],half,len(other),one,"In two pieces.mp3"); check("   and the rest completes it",v.status==200 and r.get("done") and r["ask"]["name"]=="In two pieces" and abs(r["ask"]["length"]-8)<.3,r); v.delete(f"{P}/asks/{r['ask']['id']}")
for i in (one,two,three): piece(other[:half],0,len(other),i); time.sleep(.05)
piece(other[half:],half,len(other),one); a=v.headers.get("X-Upload-Offset"); r=piece(other[half:],half,len(other),three); check("files never finished do not pile up: the oldest goes",a=="0" and r.get("done"),(a,r)); v.delete(f"{P}/asks/{r['ask']['id']}")
t0=time.time(); x=up(ad,"../../Christmas ad.wav",size=1<<20); print(f"   12 s of WAV ({len(ad)/1e6:.1f} MB) checked in {time.time()-t0:.1f} s"); check("a good one is taken",v.status==200 and x["name"]=="Christmas ad" and x["state"]=="draft" and abs(x["length"]-12)<.3,(v.status,x))
check("the station does not see it until it is sent",c.get(A)["waiting"]==[] and (c.get(f"{A}/{x['id']}/audio"),c.status)[1]==404,c.get(A)["waiting"])
b=v.get(f"{P}/asks/{x['id']}/audio"); open("/tmp/back.mp3","wb").write(b); z=json.loads(subprocess.run(["ffprobe","-v","error","-show_format","-of","json","/tmp/back.mp3"],capture_output=True,text=True).stdout)["format"]; check("they hear it again: a copy made here, without what the file carried",v.status==200 and z["format_name"]=="mp3" and "secret" not in str(z),z)
v.get(f"{R}/asks/{x['id']}/audio"); a=v.status; v.delete(f"{R}/asks/{x['id']}"); e=v.status; v.post(f"{R}/asks",{"id":x["id"]}); check("another sponsor can neither hear it, nor delete it, nor send it",(a,e,v.status)==(404,404,404),(a,e,v.status))
c.put("/api/system/telegram",{"token":"12345:"+"a"*35}); code=c.post("/api/me/telegram")["url"].split("start=")[1]; Tg.news.put({"update_id":time.time_ns()//10**6,"message":{"message_id":1,"text":"/start "+code,"from":{"id":77,"first_name":"Ann","language_code":"en"},"chat":{"id":77,"type":"private"}}}); check("somebody of the station connects Telegram",wait(lambda: c.get("/api/me/telegram")["chats"],60)); Tg.says.clear()
r=v.post(P+"/asks",{"id":x["id"],"note":"Until the 24th\x07","instead":False}); check("sent",v.status==200 and r["state"]=="waiting" and r["note"]=="Until the 24th",r); check("the station is told",wait(lambda: any("T124 Bakery sent a recording" in m["text"] for m in Tg.says)),Tg.says)
w=c.get(A)["waiting"]; check("it waits in Sponsors",[(y["sponsor"],y["name"]) for y in w]==[("T124 Bakery","Christmas ad")],w); c.get(f"{A}/{x['id']}/audio"); check("   with a preview",c.status==200 and c.headers["Content-Type"]=="audio/mpeg"); k=next(y for y in c.get(S+"/campaigns") if y["id"]==mine["id"]); check("   and nothing goes on air",k["files"]==[] and not c.get(S+"/media?flat=1&q=Christmas ad")["files"],k)

print("== the answer")
c.put("/api/settings",{"smtp_host":"openregia-ci-tool","smtp_port":2525,"smtp_from":"openregia@example.test","smtp_secure":False,"smtp_user":"","base_url":"http://radio.example.test"}); c.put(D(mine),{"mail":"not an address"}); check("an address that is not one",c.status==400,c.status); r=c.put(D(mine),{"mail":"bakery@example.test"}); check("where the answers go",r["mail"]=="bakery@example.test" and key in r["url"],r); v.req("GET",P,headers={"X-Language":"it"})
c.post(f"{A}/{x['id']}/answer",{"yes":True,"answer":"Great voice!"}); check("yes",c.status==200,c.status); k=next(y for y in c.get(S+"/campaigns") if y["id"]==mine["id"]); check("it is among the recordings of that sponsor",[f["title"] for f in k["files"]]==["Christmas ad"] and abs(k["files"][0]["length"]-12)<.3,k["files"]); check("   and of no other",next(y for y in c.get(S+"/campaigns") if y["id"]==rival["id"])["files"]==[])
m=c.get(S+"/media?flat=1&q=Christmas ad")["files"]; check("and in the music, in the folder of the sponsors",len(m)==1 and m[0]["path"].startswith("Sponsors/") and m[0]["artist"]=="T124 Bakery",m)
d=v.get(P); y=d["asks"][0]; check("the answer is on their page",y["state"]=="yes" and y["answer"]=="Great voice!" and d["recordings"][0]["title"]=="Christmas ad" and "answered_by" not in y,y); g=wait(lambda: [m for to,m in mails if to=="bakery@example.test"]); t=g[0].get_body(("plain",)).get_content() if g else ""; check("and in their mail, in their language",g and "ha detto sì" in str(g[0]["subject"]) and "Great voice!" in t and "/demo/sponsor/"+key in t,(g and g[0]["subject"],t[:300]))
c.post(f"{A}/{x['id']}/answer",{"yes":False}); check("one answer is enough",c.status==400,c.status); v.delete(f"{P}/asks/{x['id']}"); check("what has an answer can't be taken back",v.status==404,v.status); mails.clear()
up(other,"Worse.mp3"); z=v.get(P)["asks"][0]; v.post(P+"/asks",{"id":z["id"]}); c.post(f"{A}/{z['id']}/answer",{"yes":False,"answer":"Too fast"}); y=v.get(P)["asks"][0]; v.get(f"{P}/asks/{z['id']}/audio"); check("no: they read why, and the recording is deleted",y["state"]=="no" and y["answer"]=="Too fast" and v.status==404 and len(next(q for q in c.get(S+"/campaigns") if q["id"]==mine["id"])["files"])==1,(y,v.status)); check("   by mail too",wait(lambda: any("said no" in str(m["subject"]) for _,m in mails)),[str(m["subject"]) for _,m in mails])
up(other,"Newer.mp3"); z=v.get(P)["asks"][0]; v.post(P+"/asks",{"id":z["id"],"instead":True}); c.post(f"{A}/{z['id']}/answer",{"yes":True}); k=next(q for q in c.get(S+"/campaigns") if q["id"]==mine["id"]); check("in place of the one before",[f["title"] for f in k["files"]]==["Newer"],k["files"])
a=next(q for q in c.get(S+"/activity?limit=10")["rows"] if q["operation"]=="update" and q["target"]=="T124 Bakery"); c.post(f"/api/changes/{a['change']}/undo",{}); k=next(q for q in c.get(S+"/campaigns") if q["id"]==mine["id"]); check("a yes can be undone",c.status==200 and [f["title"] for f in k["files"]]==["Christmas ad"],(c.status,k["files"]))

print("== days and hours")
plan={"start_date":"2027-03-01","end_date":"2027-03-31","days":[1,2,3],"start_time":700,"end_time":1000,"per_day":8}
for what,b in {"a day that does not exist":{"days":[9]},"an hour that does not exist":{"start_time":2561},"an end before the beginning":{"end_date":"2027-02-01"},"a thousand times a day":{"per_day":1000},"not a date":{"start_date":"tomorrow"}}.items(): v.post(P+"/asks",{"plan":{**plan,**b}}); check("refused: "+what,v.status==400,v.status)
v.post(P+"/asks",{"note":"nothing"}); check("   and nothing at all",v.status==400,v.status)
r=v.post(P+"/asks",{"plan":plan,"note":"Breakfast, please"}); w=c.get(A)["waiting"]; check("asked: the station sees the days of now beside them",v.status==200 and w[0]["plan"]==plan and w[0]["now"]["per_day"]==4,w); k=lambda: next(q for q in c.get(S+"/campaigns") if q["id"]==mine["id"]); check("   and nothing changed yet",k()["per_day"]==4)
c.post(f"{A}/{r['id']}/answer",{"yes":True}); z=k(); check("yes: the sponsor follows them",all(z[f]==plan[f] for f in plan) and [f["title"] for f in z["files"]]==["Christmas ad"] and z["notes"]=="pays late",z)
r=v.post(P+"/asks",{"plan":{**plan,"per_day":20}}); v.delete(f"{P}/asks/{r['id']}"); check("they take a request back",v.status==200 and c.get(A)["waiting"]==[],c.get(A)["waiting"])
k2=[(v.post(P+"/asks",{"plan":plan}),v.status)[1] for _ in range(11)]; check("ten wait at most",k2==[200]*10+[400],k2); [v.delete(f"{P}/asks/{q['id']}") for q in v.get(P)["asks"] if q["state"]=="waiting"]

print("== how it goes")
c.put(f"{S}/campaigns/{mine['id']}",{"start_date":"","end_date":"","days":[],"start_time":0,"end_time":0,"per_day":200}); c.get(S+"/overview")["status"]["running"] or c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"],30)
wait(lambda: [c.post(S+"/skip",{}),time.sleep(3),k()["total"]][-1],120); d=v.get(P); check("it goes on air, and they see how many times",d["total"]>=1 and d["today"]>=1,(d["total"],d["today"]))
r=v.get(P+"/report"); check("their own report",v.status==200 and r["total"]==d["total"] and r["plays"][0]["title"]=="Christmas ad" and len(r["days"])==1,r); check("   the one of another sponsor is theirs alone",v.get(R+"/report")["total"]==0); b=v.get(P+"/report?format=csv"); check("   also as a table for a spreadsheet",v.status==200 and "text/csv" in v.headers["Content-Type"],v.headers)

print("== closing")
r=c.post(D(mine)); new=r["url"].split("/")[-1]; v.get(P); a=v.status; v.get("/api/public/demo/sponsor/"+new); check("a new address: the one before is dead",(a,v.status)==(404,200) and new!=key,(a,v.status)); P="/api/public/demo/sponsor/"+new
up(other,"Left behind.mp3",P); z=v.get(P)["asks"][0]; v.post(P+"/asks",{"id":z["id"]}); check("something waits",len(c.get(A)["waiting"])==1)
r=c.delete(D(mine)); v.get(P); a=v.status; up(other,"x.mp3",P); check("closed: nothing opens, nothing arrives",r["url"]=="" and (a,v.status)==(404,404) and r["mail"]=="bakery@example.test",(r,a,v.status))
c.delete(f"{S}/campaigns/{mine['id']}"); c.get(f"{A}/{z['id']}/audio"); check("a sponsor who is deleted takes with them what they sent",c.status==404 and c.get(A)["waiting"]==[] and not [q for q in c.get(A)["answered"] if q["sponsor"]=="T124 Bakery"],c.status)
n=[(v.get(R),v.status)[1] for _ in range(130)]; check("whoever tries too many addresses is stopped",429 in n,n[-3:])
c.put("/api/system/telegram",{"token":""}); c.put("/api/settings",{"smtp_host":old.get("smtp_host",""),"smtp_from":old.get("smtp_from",""),"base_url":old.get("base_url","")}); clean(); ct.stop(); done()
