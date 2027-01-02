"""The month on one page, on a station with two months made up by t78.sql: the numbers, the version of a sponsor, the private
links, and the sending by itself, once only, also when the server was off that morning and when the mail does not work.
  t78.py new      makes the station
  t78.sql         fills it
  t78.py month    everything else. It waits for the program to send by itself: up to six minutes, then starts it again (all.sh)"""
from lib import *
from datetime import datetime, timezone, timedelta
from zoneinfo import ZoneInfo
import calendar, email, email.policy, http.server, queue, re, threading
from aiosmtpd.controller import Controller
c=admin(); step=sys.argv[1]; N="t78-month"; S=f"/api/stations/{N}"; now=datetime.now(timezone.utc)
ZONE="Pacific/Kiritimati" if now.day==1 and now.hour<8 else "Europe/Rome" if now.day>1 or now.hour>8 else "UTC" # where eight in the morning of the 1st has passed
def wait(f,t=30,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
here=datetime.now(ZoneInfo(ZONE)); back=lambda d,n=1: (d.replace(day=1)-timedelta(days=1)).replace(day=1) if n==1 else back(back(d),n-1)
LAST,BEFORE,OLD=(back(here,n) for n in (1,2,3)); name=lambda d: d.strftime("%Y-%m"); days=lambda d: calendar.monthrange(d.year,d.month)[1]
if step=="new":
    c.delete(S+"?files=1&confirm="+N) # of a try that stopped halfway
    r=c.post("/api/stations",{"name":"T78 Radio","short_name":N,"timezone":ZONE}); check("station",c.status in (200,201),r); c.put(S,{"timezone":ZONE})
    m=c.get(S+"/reports/month"); check("before anybody listens there is nothing, and it says so",c.status==200 and m["page"]["few"] and m["page"]["heard"]["seconds"]==0 and m["page"]["tips"]==[],m)
    p=c.post(S+"/playlists",{"name":"All day","type":"default"})["id"]; q=c.post(S+"/playlists",{"name":"Evening list","type":"default"})["id"]; c.post(S+"/shows",{"name":"The evening","playlists":[q],"is_enabled":True}); check("show",c.status in (200,201))
    k=[c.post(S+"/campaigns",{"name":x,"per_day":1})["id"] for x in ("Shop","Rival","Quiet")]
    print("STATION",r["id"],p,q,r["media_storage_id"],*k); done(); sys.exit()

# ------------------------------------------------ who answers in place of the mail server and of Telegram
mails=[]; broken=set()
class Post:
    async def handle_RCPT(s,server,session,env,to,opts):
        if to in broken: return "451 Try again later"
        env.rcpt_tos.append(to); return "250 OK"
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
old=c.get("/api/settings"); URL="http://radio.example.test"
c.put("/api/settings",{"smtp_host":"openregia-ci-tool","smtp_port":2525,"smtp_from":"openregia@example.test","smtp_secure":False,"smtp_user":"","base_url":URL}); check("mail server chosen",c.status==200)
c.put("/api/system/telegram",{"token":"12345:"+"a"*35}); code=c.post("/api/me/telegram")["url"].split("start=")[1]
Tg.news.put({"update_id":int(time.time()),"message":{"message_id":1,"text":"/start "+code,"from":{"id":77,"first_name":"Ann","language_code":"en"},"chat":{"id":77,"type":"private"}}})
chat=wait(lambda: c.get("/api/me/telegram")["chats"],60); check("a chat is connected",chat,chat)
ids={x["name"]:x["id"] for x in c.get(S+"/campaigns")}; text=lambda m,k: m.get_body((k,)).get_content()
month=lambda q="": c.get(S+"/reports/month"+q)

print("== the numbers"); D=days(LAST)
t0=time.time(); r=month(); m=r["page"]; print(f"   counted in {time.time()-t0:.2f} s"); h=m["heard"]; near=lambda a,b,e=.01: abs(a-b)<=e*max(abs(b),1)
check("the last month that is over comes first",m["month"]==name(LAST) and m["over"] and r["months"][:3]==[name(here),name(LAST),name(BEFORE)] and r["months"][-1]==name(OLD),(m["month"],r["months"]))
check("hours listened: thirty a day, and six on another platform",near(h["seconds"]/3600,30*D+6),h["seconds"]/3600); check("different people",h["people"]==300,h); check("how long a listen lasts",near(h["mean"],3600) and h["listens"]==30*D,h)
b=m["before"]; check("compared with the month before, by the day",b and b["month"]==name(BEFORE) and b["people"]==200 and near(b["change"],(30*D+6)/D/20-1),b); check("a year ago it was not there",m["year"] is None,m["year"])
check("every day is there",len(m["days"])==D and all(near(x["seconds"],108000) and x["people"]==30 for x in m["days"] if x["day"]!=6) and m["best_day"]["day"]==6,m["days"][:7])
check("the fullest hour",m["best_hour"]=={"day":6,"hour":20,"avg":24},m["best_hour"]); check("and the fullest moment",m["peak"]==77 and datetime.fromisoformat(m["peak_at"].replace("Z","+00:00")).astimezone(ZoneInfo(ZONE)).strftime("%d %H")=="13 20",(m["peak"],m["peak_at"]))
check("people by the hour of the day",len(m["hours"])==24 and m["hours"][20]>20 and m["hours"][3]==0,m["hours"])
x=m["shows"][0]; check("the show that brought most listening",x["kind"]=="show" and x["name"]=="The evening" and near(x["air"]/3600,4*D) and x["seconds"]>.9*h["seconds"]-21600,m["shows"]); check("the rest of the day comes after",len(m["shows"])==1 or m["shows"][1]["name"]=="All day",m["shows"])
check("the most heard tracks",len(m["tracks"])==5 and m["tracks"]==sorted(m["tracks"],key=lambda x:-x["seconds"]) and m["tracks"][0]["seconds"]>30*3600*D/34 and m["tracks"][0]["art"].startswith("/api/public/"),m["tracks"][:1])
check("the track that makes people leave",[x["name"] for x in m["loses"]]==["Song 7"] and m["loses"][0]["left"]>2*m["loses"][0]["expected"],m["loses"]); check("what to try: the evening has nobody at the microphone",any(x["kind"]=="empty_peak" and x["hour"]==20 for x in m["tips"]) and len(m["tips"])<=3 and not any(x["kind"].startswith("song") for x in m["tips"]),m["tips"])
check("where from",[x["name"] for x in m["countries"]]==["IT","CH","FR"] and {"Roma, IT","Milano, IT","Torino, IT"}<={x["name"] for x in m["cities"]},(m["countries"],m["cities"])); check("speakers are told apart",{x["name"] for x in m["devices"]}=={"mobile","speaker"},m["devices"]); check("the live with viewers",m["lives"] and m["lives"][0]["name"]=="The big live" and m["lives"][0]["peak"]==12,m["lives"])
t0=time.time(); month("?m="+name(LAST)); check("counted once, then kept",time.time()-t0<.3,time.time()-t0)
o=month("?m="+name(OLD))["page"]; check("of an old month only the hours are left, and nobody is invented",near(o["heard"]["seconds"]/3600,sum(24 if (OLD+timedelta(days=i)).weekday()==5 else 20 for i in range(days(OLD)))) and o["heard"]["people"]==0 and o["heard"]["listens"]==0 and o["countries"]==[],o["heard"])
n=month("?m="+name(here)); check("the month in progress",c.status==200 and not n["page"]["over"] and n["page"]["month"]==name(here),n.get("page",n))
for q in ("?m=2999-01","?m=x","?m=2026-13"): month(q); check("a month that cannot be: "+q,c.status==400,c.status)
a=C(); a.get(S+"/reports/month"); check("not for everybody",a.status==401,a.status)

print("== a sponsor")
here20=lambda k: k*97<=3000 if k%3 else True # still there at 20:50: whoever leaves after nine o'clock began an hour before
heard=[k for k in range(1,31) if (k%3==0 and 24*60+k*7<=50*60) or (k%3 and k*97<=50*60)]; p=c.get(f"{S}/reports/month/sponsors/{ids['Shop']}"); print("   ",{k:v for k,v in p.items() if k not in ("days","times","hours")})
people={k*10-n%10 for n in range(days(BEFORE)+1,days(BEFORE)+D+1) for k in heard}
check("how many times and when",p["plays"]==D and p["hours"][20]==D and sum(p["hours"])==D and all(x["plays"]==1 for x in p["days"]) and near(p["seconds"],30*D),p["hours"]); check("who was there from the beginning to the end",p["contacts"]==len(heard)*D and p["people"]==len(people),(p["contacts"],len(heard)*D,p["people"],len(people)))
check("where from, without the places with one or two people",[x["name"] for x in p["countries"]]==["IT","CH"] and not any("Lyon" in x["name"] for x in p["cities"]) and any("Roma" in x["name"] for x in p["cities"]),(p["countries"],p["cities"]))
check("nothing about the others or the station","ival" not in str(p) and not {"tips","heard","shows","tracks","loses"}&set(p),list(p)); q=c.get(f"{S}/reports/month/sponsors/{ids['Quiet']}?m={name(LAST)}"); check("one that did not go on air",q["plays"]==0 and q["before"] is None,q["plays"])
c.get(f"{S}/reports/month/sponsors/999999"); check("a sponsor of nobody",c.status==404,c.status)

print("== who receives it")
g=c.get(S+"/reports/month/post"); check("as it was",g["enabled"] and g["mails"]==["boss@example.test"] and g["mail_ready"] and g["bot"]=="radio_test_bot" and {x["name"] for x in g["sponsors"]}=={"Shop","Rival","Quiet"},g)
r=c.put(S+"/reports/month/post",{"mails":["not an address"]}); check("a wrong address is refused",c.status==400 and "not an address" in str(r),r)
r=c.put(S+"/reports/month/post",{"enabled":True,"telegram":True,"mails":["boss@example.test","Partner <partner@example.test>","BOSS@example.test"],"sponsors":[{"id":ids["Shop"],"mail":"shop@example.test"},{"id":ids["Quiet"],"mail":"quiet@example.test"}]}); check("addresses, once each",c.status==200 and r["mails"]==["boss@example.test","partner@example.test"] and [x["mail"] for x in r["sponsors"] if x["name"]=="Shop"]==["shop@example.test"],r)
broken.add("partner@example.test"); said=len(Tg.says); print("   waiting for it to leave by itself")
wait(lambda: len(mails)>=2 and len(Tg.says)>said,400); time.sleep(3); to=sorted(x[0] for x in mails); check("it left by itself, to who had to receive it",to==["boss@example.test","shop@example.test"],to)
if len(mails)<2: done(); sys.exit(1)
by={x[0]:x[1] for x in mails}; B=by["boss@example.test"]; print("   ",B["Subject"]); print("    | "+text(B,"plain").replace("\n","\n    | "))
check("the mail of the station","% more than in " in text(B,"plain") and "T78 Radio" in B["Subject"] and f"{round(30*D+6):,}" in text(B,"plain").replace(".",",") and "300" in text(B,"plain") and "The evening" in text(B,"html"),text(B,"plain")); check("the text says how to open the page",re.search(URL+rf"/{N}/month/[\w-]{{20,}}\?m={name(LAST)}&lang=\w+",text(B,"plain")),text(B,"plain"))
V=by["shop@example.test"]; check("the mail of the sponsor says only what is theirs","Shop" in V["Subject"] and str(D) in text(V,"plain") and "ival" not in V.as_string() and "hours" not in text(V,"plain") and "The evening" not in text(V,"plain"),text(V,"plain"))
T=[x["text"] for x in Tg.says[said:] if "📅" in x.get("text","")]; check("and on Telegram, once","300" in "".join(T) and len(T)==1,Tg.says[said:])
g=c.get(f"{S}/reports/month/post?m={name(LAST)}"); z={x["dest"]:x for x in g["sent"]}; check("what arrived and what did not is written",len(z)==4 and z["boss@example.test"]["sent_at"] and not z["partner@example.test"]["sent_at"] and "451" in z["partner@example.test"]["error"] and z["partner@example.test"]["tries"]==1,z)
def up():
    try: a=C(); a.get("/api/status"); return a.status==200
    except Exception: return False
# The program looks every five minutes, and for the first time a minute after it starts: all.sh starts it again, so we do not sit through five.
mails.clear(); said=len(Tg.says); open("/tmp/t78.go","w").close()
check("the server starts again",wait(lambda: not up(),60,.2) and wait(up,90)); os.remove("/tmp/t78.go")
time.sleep(80); more=[x["text"] for x in Tg.says[said:] if "📅" in x.get("text","")]; check("nothing leaves twice, also after a restart",not mails and not more,([x[0] for x in mails],more))

print("== the links")
link=lambda m: urllib.parse.urlparse(re.search(r"http\S+/month/\S+",text(m,"plain"))[0]); pub=lambda u,q=None: "/api/public"+u.path+("?"+(q or u.query)); u,v=link(B),link(V); a=C()
r=a.get(pub(u)); check("whoever has the link sees the month, without an account",a.status==200 and not r["sponsor"] and r["page"]["heard"]["people"]==300 and name(here) not in r["months"] and "noindex" in a.headers.get("X-Robots-Tag",""),r)
r=a.get(pub(v)); check("the sponsor sees their own",a.status==200 and r["sponsor"] and r["page"]["plays"]==D and r["months"]==[name(LAST)] and "ival" not in str(r) and "tips" not in r["page"],r)
a.get(pub(u,"m="+name(here))); check("not the month in progress",a.status==404,a.status); a.get(pub(v,"m="+name(BEFORE))); check("nor one without their ads",a.status==404,a.status); a.get(f"/api/public/{N}/month/"+"x"*24); check("a wrong key opens nothing",a.status==404,a.status); a.get("/api/public/demo/month/"+v.path.split("/")[-1]); check("nor does a good one, on another station",a.status==404,a.status)
a.req("GET",v.path); check("the page itself is there, and no search engine keeps it",a.status==200 and a.headers.get("X-Robots-Tag")=="noindex",(a.status,a.headers))
c.put(S,{"enable_public_page":False}); a.get(pub(v)); check("also when the public page is off",a.status==200,a.status)
c.post(f"{S}/reports/month/sponsors/{ids['Shop']}/link"); a.get(pub(v)); check("with a new link the one before stops working",a.status==404,a.status); l=next(x["link"] for x in c.get(S+"/reports/month/post")["sponsors"] if x["name"]=="Shop"); w=urllib.parse.urlparse(l); a.get("/api/public"+w.path); check("and the new one works",a.status==200,(l,a.status))
c.delete(f"{S}/reports/month/sponsors/{ids['Shop']}/link"); a.get("/api/public"+w.path); check("closed: nobody gets in",a.status==404,a.status); c.delete(S+"/reports/month/link"); a.get(pub(u)); check("the station's too",a.status==404,a.status)
codes=[a.get(pub(u)) and a.status for _ in range(70)]; check("whoever insists is stopped",codes[-1]==429,codes[-3:])

print("== send it now")
broken.clear(); c.post(S+"/reports/month/send",{"month":name(here)}); check("not a month that is not over",c.status==400,c.status); c.post(S+"/reports/month/send",{"month":name(LAST)}); check("now",c.status==200,c.status)
wait(lambda: len(mails)>=3,30); time.sleep(2); check("everybody has it, also who did not",sorted(x[0] for x in mails)==["boss@example.test","partner@example.test","shop@example.test"],[x[0] for x in mails]); z=c.get(f"{S}/reports/month/post?m={name(LAST)}")["sent"]; check("and it is written",len(z)==4 and all(x["sent_at"] and not x["error"] for x in z),z)
c.delete(f"{S}/campaigns/{ids['Shop']}"); z=c.get(f"{S}/reports/month/post?m={name(LAST)}"); check("a sponsor that goes away takes its months along",not any(x["campaign_id"]==ids["Shop"] for x in z["sent"]) and "Shop" not in str(z["sponsors"]),z)
mails.clear(); c.put(S+"/reports/month/post",{"enabled":False,"telegram":False,"mails":[],"sponsors":[]}); r=c.post(S+"/reports/month/send",{"month":name(LAST)}); check("nobody to send it to",c.status==400,r)
for x in chat: c.delete(f"/api/me/telegram/{x['id']}")
c.put("/api/system/telegram",{"token":""}); c.put("/api/settings",{"smtp_host":old.get("smtp_host",""),"smtp_from":old.get("smtp_from",""),"base_url":old.get("base_url","")}); ct.stop(); c.delete(S+"?files=1&confirm="+N); check("gone, with its months",c.status==200,c.status); done()
