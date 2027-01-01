"""The weekly letter: asked for on the public page, confirmed from a message, written by itself, sent slowly, stopped with a click."""
from lib import *
import datetime, email, email.header, re
from aiosmtpd.controller import Controller
c=admin(); NAME="t154"; sql=Pg(); ME=socket.gethostbyname(socket.gethostname()); old=c.get("/api/settings"); mails=[]; mode=["ok"]; refused=[]
class Box:
    async def handle_DATA(s,server,session,env): mails.append((env.rcpt_tos[0],email.message_from_bytes(env.content),time.time(),list(env.rcpt_tos))); return "250 OK"
    async def handle_RCPT(s,server,session,env,address,opts):
        why="554 5.7.1 Relay access denied" if mode[0]=="deny" else "550 5.1.1 No such user" if "gone" in address else "450 4.2.0 Try again later" if "slow" in address and mode[0]=="grey" else ""
        if why: refused.append(address); return why
        env.rcpt_tos.append(address); return "250 OK"
ct=Controller(Box(),hostname="0.0.0.0",port=2525); ct.start()
def wait(f,secs=80):
    end=time.time()+secs
    while time.time()<end:
        if f(): return True
        time.sleep(.5)
    return bool(f())
def body(m,kind): return next(p.get_payload(decode=True).decode() for p in m.walk() if p.get_content_type()==kind)
def subject(m): return str(email.header.make_header(email.header.decode_header(m["Subject"])))
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); st=c.post("/api/stations",{"name":NAME}); I=st["id"]; S=f"/api/stations/{I}"; L=S+"/letter"; P=f"/api/public/{st['short_name']}"; c.put(S,{"timezone":"Europe/Rome"})
rome=lambda: datetime.datetime.now(datetime.timezone.utc).astimezone(datetime.timezone(datetime.timedelta(hours=int(float(sql("SELECT extract(epoch FROM (now() AT TIME ZONE 'Europe/Rome') - (now() AT TIME ZONE 'UTC'))")[0][0])//3600))))
FROM={"X-Forwarded-For":f"203.0.{time.time_ns()%200}.{time.time_ns()//1000%200}"}; pub=C(); R=lambda q="": c.get(L+"/readers"+q); now=lambda: c.get(L)["issues"][0]
print("== off, and how it is set up")
d=c.get(L); check("off until somebody turns it on",not d["plan"]["is_enabled"] and d["issues"]==[] and not pub.get(P)["letter"]); pub.post(P+"/letter",{"email":"a154@example.test"},headers=FROM); check("nobody can ask for it",pub.status==404,pub.status)
c.put("/api/settings",{"smtp_host":""}); c.put(L,{"is_enabled":True}); check("refused without a mail server",c.status==400)
c.put("/api/settings",{"smtp_host":ME,"smtp_port":2525,"smtp_secure":False,"smtp_from":"radio@example.com","base_url":""}); c.put(L,{"is_enabled":True}); check("refused without an address of OpenRegia",c.status==400)
c.put("/api/settings",{"base_url":"https://radio.example.com","trust_proxy":True})
for why,b in (("a day that does not exist",{"day":8}),("a time that does not exist",{"hour":24}),("no mails in a minute",{"pace":0}),("a thousand in a minute",{"pace":1000})): c.put(L,b); check("refused: "+why,c.status==400,c.status)
t=rome()+datetime.timedelta(days=1); plan={"is_enabled":True,"day":t.isoweekday(),"hour":t.hour,"auto":False,"pace":300,"words":"Hello from us","parts":["chart","events","nonsense","episodes","shows"]}
p=c.put(L,plan,want=200); check("the parts in their order, without what does not exist",p["parts"]==["events","episodes","shows","chart"],p["parts"]); check("now the page offers it",pub.get(P)["letter"] is True)
print("== who wants it")
pub.post(P+"/letter",{"email":"not an address"},headers=FROM); check("refused: not an address",pub.status==400)
pub.post(P+"/letter",{"email":" A154@Example.test "},headers=FROM); check("asked",pub.status==200 and wait(lambda: len(mails)==1,10),len(mails)); m=mails[0][1]; key=re.search(r"https://radio\.example\.com/t154/letter/([\w-]+)",body(m,"text/plain")).group(1)
check("one address, in small letters",[(r["email"],r["state"]) for r in R()]==[("a154@example.test","waiting")],R()); pub.post(P+"/letter",{"email":"a154@example.test"},headers=FROM); time.sleep(1); check("asking again at once sends nothing",pub.status==200 and len(mails)==1,len(mails))
K=f"{P}/letter/{key}"; d=pub.get(K); check("opening the link does not confirm",d["on"] is False and d["email"]=="a154@example.test" and R()[0]["state"]=="waiting",d); pub.get(f"{P}/letter/{'x'*24}"); check("a made-up link opens nothing",pub.status==404)
pub.post(K); check("the yes does",pub.status==200 and R()[0]["state"]=="on" and pub.get(K)["on"] is True)
for who in ("b154","slow154"): pub.post(P+"/letter",{"email":who+"@example.test"},headers=FROM); wait(lambda: mails[-1][0].startswith(who),10); pub.post(f"{P}/letter/"+re.search(r"/letter/([\w-]+)",body(mails[-1][1],"text/plain")).group(1)); check(who+" too",pub.status==200)
pub.post(P+"/letter",{"email":"c154@example.test"},headers=FROM); check("not more than five an hour from one place",pub.status==429,pub.status)
sql(f"INSERT INTO bulletin_readers (station_id,email,state,key,hash,asked_at,asked,confirmed_at,last_issue,fails,error) VALUES ({I},'gone154@example.test','on','','g154',now(),1,now(),0,0,''),({I},'never154@example.test','waiting','','n154',now(),1,NULL,0,0,'')")
d=c.get(L)["readers"]; check("counted",d=={"on":4,"waiting":1,"aside":0},d); check("found by a piece of the address",[r["email"] for r in R("?search=B154")]==["b154@example.test"]); check("found by state",len(R("?state=waiting"))==1)
print("== it writes itself")
c.post(L+"/issues"); check("nothing new, no letter",c.status==400,c.status)
pl=c.post(S+"/playlists",{"name":"Night","source":"songs","schedule":[{"start_time":2100,"end_time":2200,"days":[]}]}); sh=c.post(S+"/shows",{"name":"Night <b>show</b>","playlists":[pl["id"]],"is_enabled":True}); check("a show",c.status<300,sh)
iso=lambda n: (rome()+datetime.timedelta(days=n)).isoformat(); ev=[c.post(S+"/agenda",{"title":n,"starts_at":iso(x),"ends_at":iso(x+.1),"place":"The square","is_enabled":True,"canceled":k}) for n,x,k in (("Party",4,False),("Off",5,True),("Far away",60,False))]; check("three events",c.status<300,ev[-1])
po=c.post(S+"/podcasts",{"title":"Talks","is_enabled":True}); [sql(f"INSERT INTO episodes (podcast_id,title,created_at,publish_at) VALUES ({po['id']},'{n}',now()-interval '{a}',now()-interval '{a}')") for n,a in (("Fresh one","2 days"),("Old one","20 days"))]
c.put(S,{"chart":{"enabled":True}}); sql(f"INSERT INTO chart_weeks (station_id,made_at,rows) VALUES ({I},now(),'[{{\"place\":1,\"was\":3,\"title\":\"Song\",\"artist\":\"Band\"}},{{\"place\":2,\"was\":0,\"title\":\"Tune\",\"artist\":\"Duo\"}}]')")
b=c.post(L+"/issues",want=200); got={p["kind"]:[(x["title"],x["text"],x["link"]) for x in p["items"]] for p in b["parts"]}
check("only the event that is near and still on",[x[0] for x in got["events"]]==["Party"] and "The square" in got["events"][0][1] and got["events"][0][2]==f"/t154/event/{ev[0]['id']}",got); check("only the episode of this week",[x[0] for x in got["episodes"]]==["Fresh one"],got.get("episodes")); check("the show with its times",got["shows"][0][0]=="Night <b>show</b>" and "21:00" in got["shows"][0][1] and "6" in got["shows"][0][1],got["shows"]); check("the chart",[x[0] for x in got["chart"]]==["1. Song","2. Tune"] and "3" in got["chart"][0][1],got["chart"])
check("written once",c.post(L+"/issues")["id"]==b["id"]); X=f"{L}/issues/{b['id']}"
b["parts"][0]["items"][0]["link"]="https://elsewhere.example.com/"; b["parts"][0]["items"].append({"title":"Mine","text":"","link":"/t154/event/1"}); b["parts"][1]["items"]=[]; c.put(X,{"title":"","words":"","parts":b["parts"]}); check("refused without a title",c.status==400)
b=c.put(X,{"title":"Our week","words":"Two\n<i>lines</i>","parts":b["parts"]},want=200); check("corrected: no links to elsewhere, no empty parts",[p["kind"] for p in b["parts"]]==["events","shows","chart"] and [x["link"] for x in b["parts"][0]["items"]]==["","/t154/event/1"],b["parts"][0]); n=len(mails)
c.post(X+"/try",want=200); check("a trial to who is looking at it",wait(lambda: len(mails)==n+1,5) and mails[-1][0]=="admin@example.test" and mails[-1][1]["List-Unsubscribe"] is None)
print("== the yes"); n=len(mails); mode[0]="grey"
def due(): # as if the day and the hour had come
    t=rome(); sql(f"UPDATE bulletin_issues SET day='{t.date().isoformat()}',due_at=date_trunc('hour',now()) WHERE station_id={I} AND state IN ('draft','ready')"); c.put(L,{**plan,"day":t.isoweekday(),"hour":t.hour},want=200)
due(); time.sleep(70); check("its time has come, but nothing leaves without a yes",len(mails)==n and now()["state"]=="draft",(len(mails)-n,now()["state"]))
c.put(X+"/state",{"state":"ready"},want=200); check("with the yes it leaves",wait(lambda: len(mails)==n+2),len(mails)-n); new={x[0]:x for x in mails[n:]}; check("to who confirmed, one by one",set(new)=={"a154@example.test","b154@example.test"} and all(len(x[3])==1 for x in new.values()),list(new))
c.put(X,{"title":"Late","words":"","parts":[]}); check("too late to correct it",c.status==400,c.status)
m=new["a154@example.test"][1]; h,x=body(m,"text/html"),body(m,"text/plain"); check("from the station, with its title",m["From"].startswith('"t154"') and subject(m)=="Our week",(m["From"],subject(m))); check("nobody sees the others","b154" not in m.as_string()+h+x and "slow154" not in h+x)
check("what people write is only text","<b>show" not in h and "&lt;b&gt;show" in h and "<i>lines" not in h and "Night <b>show</b>" in x); check("every link is whole",all(u.startswith("https://radio.example.com/") for u in re.findall(r'(?:href|src)="([^"]*)"',h)),re.findall(r'href="([^"]*)"',h)); check("the way out in both",f"/letter/{key}" in h and f"/letter/{key}" in x)
out=m["List-Unsubscribe"]; check("one click to stop",out==f"<https://radio.example.com{K}/stop>" and m["List-Unsubscribe-Post"]=="List-Unsubscribe=One-Click",out)
wait(lambda: R("?search=gone")[0]["state"]=="aside",10); g=R("?search=gone")[0]; check("an address that does not exist is set aside at once",g["state"]=="aside" and "5.1.1" in g["error"],g); s=R("?search=slow")[0]; check("one that says later is tried later",s["state"]=="on" and now()["state"]=="sending" and refused.count("slow154@example.test")==1,(s,now()["state"],refused))
mode[0]="ok"; sql(f"UPDATE bulletin_readers SET retry_at=now() WHERE station_id={I} AND retry_at IS NOT NULL"); check("and it arrives",wait(lambda: now()["state"]=="sent") and len(mails)==n+3,(now()["state"],len(mails)-n)); b=now(); check("counted",(b["sent"],b["failed"],b["error"])==(3,1,""),b)
print("== when the mail does not work")
def another(k,**p): # the letter of another week, already with its yes
    sql(f"INSERT INTO bulletin_issues (station_id,day,due_at,state,title,words,parts,edited,started_at,sent,failed,error,created_at) VALUES ({I},'2020-01-0{k}',now(),'sending','Number {k}','','[]',true,now(),0,0,'',now())"); return lambda: next(x for x in c.get(L)["issues"] if x["title"]==f"Number {k}")
mode[0]="deny"; n=len(mails); b=another(1); check("the server refuses everybody: it says so",wait(lambda: "5.7.1" in b()["error"]),b()); time.sleep(3); f=[(r["state"],r["fails"]) for r in R() if r["state"]=="on"]; check("and nobody is set aside for it",f==[("on",0)]*3 and len(mails)==n,f)
ct.stop(); sql(f"UPDATE bulletin_readers SET retry_at=NULL WHERE station_id={I}"); check("the server is down: it says so",wait(lambda: b()["error"] and "5.7.1" not in b()["error"]),b()); mode[0]="ok"; ct=Controller(Box(),hostname="0.0.0.0",port=2525); ct.start(); sql(f"UPDATE bulletin_readers SET retry_at=NULL WHERE station_id={I}"); check("once it is back everybody has it, once",wait(lambda: b()["state"]=="sent",140) and sorted(x[0][:4] for x in mails[n:])==["a154","b154","slow"],[x[0] for x in mails[n:]])
c.put(L,{"pace":30}); n=len(mails); b=another(2); wait(lambda: b()["state"]=="sent"); w=[x[2] for x in mails[n:]]; check("thirty in a minute: one every two seconds",len(w)==3 and all(1.8<y-x<3.5 for x,y in zip(w,w[1:])),[round(y-x,2) for x,y in zip(w,w[1:])])
c.put(L,{"pace":6}); n=len(mails); b=another(3); wait(lambda: len(mails)==n+1); c.put(f"{L}/issues/{b()['id']}/state",{"state":"stopped"},want=200); time.sleep(12); check("stopped in the middle",len(mails)==n+1 and b()["state"]=="stopped",(len(mails)-n,b()["state"]))
print("== by itself"); c.put(L,{"pace":300}); sql(f"DELETE FROM bulletin_issues WHERE station_id={I}"); t=rome()+datetime.timedelta(days=1); c.put(L,{**plan,"day":t.isoweekday(),"hour":t.hour,"auto":True},want=200); n=len(mails)
check("it is written the day before, without asking",wait(lambda: c.get(L)["issues"]!=[],80) and now()["state"]=="draft" and len(mails)==n,c.get(L)["issues"][:1]); plan["auto"]=True; sql(f"UPDATE bulletin_readers SET last_issue=0 WHERE station_id={I}"); due(); check("and leaves without a yes, when it was chosen",wait(lambda: now()["state"]=="sent") and len(mails)==n+3,(now()["state"],len(mails)-n)); check("with the words of every week","Hello from us" in body(mails[-1][1],"text/plain"))
print("== the way out")
k2=re.search(r"/letter/([\w-]+)",body([x for x in mails if x[0].startswith("b154")][-1][1],"text/plain")).group(1); c.put(S,{"enable_public_page":False}); far=C()
r=far.get(f"{K}/stop"); check("who opens it by hand gets the page, and is not removed",far.status==303 and far.headers["Location"]==f"/t154/letter/{key}" and len(R("?search=a154"))==1,(far.status,far.headers.get("Location")))
far.req("POST",f"{K}/stop",raw="List-Unsubscribe=One-Click",headers={"Content-Type":"application/x-www-form-urlencoded","X-OpenRegia":"","Origin":"https://mail.example.com"}); check("the button of the mail program works, also with the page off",far.status==200 and R("?search=a154")==[],far.status); far.get(K); check("nothing is left of them",far.status==404 and sql(f"SELECT count(*) FROM bulletin_readers WHERE email LIKE 'a154%'")[0][0]=="0")
c.put(S,{"enable_public_page":True}); c.put(L,{"is_enabled":False},want=200); check("off: the page offers it no more",pub.get(P)["letter"] is False); check("and who never confirmed is forgotten",R("?state=waiting")==[]); far.post(f"{P}/letter/{k2}/stop"); check("but who has it can still stop it",far.status==200 and R("?search=b154")==[],far.status)
print("== who sees the addresses")
for x in c.get("/api/users"): x["email"]=="t154@example.test" and c.delete(f"/api/users/{x['id']}")
for x in c.get("/api/roles"): x["name"]=="T154" and c.delete(f"/api/roles/{x['id']}")
role=c.post("/api/roles",{"name":"T154","stations":[{"station_id":I,"actions":["view","playlists","reports","podcasts"]}]}); u=c.post("/api/users",{"email":"t154@example.test","name":"T154","password":"a long password 154","role_ids":[role["id"]]}); o=C(); o.post("/api/auth/login",{"email":"t154@example.test","password":"a long password 154"}); o.get(S+"/podcasts"); a=[o.status]
for x in ("","/readers","/readers?format=csv"): o.get(L+x); a.append(o.status)
check("not who has other permissions",a==[200,403,403,403],a); t=c.get(L+"/readers?format=csv").decode(); check("the list for who may have it: only who receives the letter","slow154@example.test" in t and "never154" not in t and "gone154" not in t,t); s=R("?search=slow")[0]["id"]; c.delete(f"/api/stations/demo/letter/readers/{s}"); check("nor another station",c.status==404,c.status)
c.delete(f"{L}/readers/{s}",want=200); check("removed by hand",R("?search=slow")==[]); check("the log does not keep the addresses","slow154" not in json.dumps(c.get("/api/audit?station="+str(I))) and sql("SELECT count(*) FROM openregia_undo u WHERE u::text LIKE '%154@example.test%' AND u::text LIKE '%bulletin%'")[0][0]=="0")
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); k=sql(f"SELECT (SELECT count(*) FROM bulletin_readers WHERE station_id={I})+(SELECT count(*) FROM bulletin_issues WHERE station_id={I})+(SELECT count(*) FROM bulletin_plans WHERE station_id={I})"); check("all goes with the station",k[0][0]=="0",k)
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{role['id']}"); c.put("/api/settings",{"trust_proxy":bool(old.get("trust_proxy")),**{k:old.get(k,"") for k in ("smtp_host","smtp_from","smtp_port","smtp_secure","base_url")}}); ct.stop(); done()
