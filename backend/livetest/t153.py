"""The ad breaks that can be sold: counted from the sponsors, the live shows and the clock; prices from who listens; quotes as a PDF."""
from lib import *
import datetime, email, re, zlib
from aiosmtpd.controller import Controller
c=admin(); NAME="t153"; sql=Pg(); ME=socket.gethostbyname(socket.gethostname()); old=c.get("/api/settings"); mails=[]
class Box:
    async def handle_DATA(s,server,session,env): mails.append((env.rcpt_tos[0],email.message_from_bytes(env.content))); return "250 OK"
    async def handle_RCPT(s,server,session,env,address,opts):
        if "gone" in address: return "550 5.1.1 No such user"
        env.rcpt_tos.append(address); return "250 OK"
ct=Controller(Box(),hostname="0.0.0.0",port=2525); ct.start()
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); st=c.post("/api/stations",{"name":NAME}); I=st["id"]; S=f"/api/stations/{I}"; A=S+"/ad-sales"; Q=S+"/quotes"; c.put(S,{"timezone":"Europe/Rome"})
today=datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=1))).date(); D=lambda n: (today+datetime.timedelta(days=n)).isoformat()
print("== prices")
d=c.get(A); check("nothing to sell until there are prices",d["sales"]["bands"]==[] and d["room"]["bands"]==[] and len(d["room"]["days"])==28,d["sales"])
for why,b in (("the end before the beginning",[{"from":10,"to":7,"days":[],"price":1}]),("two at the same time",[{"from":7,"to":10,"days":[],"price":1},{"from":9,"to":12,"days":[3],"price":1}]),("a day that does not exist",[{"from":7,"to":10,"days":[9],"price":1}])):
    c.put(A,{"bands":b}); check("refused: "+why,c.status==400,c.status)
c.put(A,{"per_hour":30}); check("refused: thirty ads an hour",c.status==400); c.put(A,{"currency":"euro"}); check("refused: no such currency",c.status==400)
W=[1,2,3,4,5]; sales={"per_hour":4,"currency":"EUR","bands":[{"from":7,"to":10,"days":W,"price":500},{"from":20,"to":24,"days":[],"price":250}],"issuer":"Radio Example\nVia Roma 1, Milano\nP.IVA 01234567890","mail":"ads@example.com","tax":2200,"tax_name":"IVA","valid":30,"terms":"Payment within 30 days.","per_thousand":1000}
d=c.put(A,sales,want=200); R=lambda: c.get(A)["room"]; B=lambda i=0: R()["bands"][i]
check("four weeks from tomorrow",d["room"]["from"]==D(1) and d["room"]["to"]==D(28),(d["room"]["from"],d["room"]["to"])); check("20 mornings of 3 hours with 4 ads, all free",B()["all"]==240 and B()["free"]==240,B()); check("28 evenings of 4 hours",B(1)["all"]==448,B(1))
check("with no listeners it does not guess",B()["people"]==0 and B()["based"]==0)
sql(f"INSERT INTO analytics (station_id,period,moment,min,max,avg,unique_listeners,samples) SELECT {I},'hour',date_trunc('hour',now())-interval '1 hour'*k,0,50,CASE WHEN extract(hour FROM (date_trunc('hour',now())-interval '1 hour'*k) AT TIME ZONE 'Europe/Rome') BETWEEN 7 AND 9 THEN 40 ELSE 5 END,0,60 FROM generate_series(1,24*20) k")
b=B(); check("with twenty days it knows who listens at those hours",b["people"]==40 and 12<=b["based"]<=16,b); check("and at the others",B(1)["people"]==5,B(1))
print("== what is taken")
ad=c.post(S+"/campaigns",{"name":"Booked","spots":[],"start_time":700,"end_time":1000,"days":W,"per_day":3,"start_date":D(1),"end_date":D(28)}); b=B(); check("a sponsor takes its places",b["taken"]==60 and b["free"]==180,b)
c.put(f"{S}/campaigns/{ad['id']}",{"is_enabled":False}); check("turned off, it frees them",B()["free"]==240)
dj=c.post(S+"/streamers",{"username":"t153dj","password":"a long password 153","display_name":"Jo","is_active":True,"schedule":[{"start_time":800,"end_time":900,"days":W}]}); b=B(); check("a live show takes its hour",b["other"]==80 and b["free"]==160 and b["all"]==240,b)
rel=c.post(S+"/playlists",{"name":"Network","source":"remote","remote_type":"stream","remote_url":"http://example.com/a.mp3","schedule":[{"start_time":2000,"end_time":2200,"days":[]}]}); b=B(1); check("another station too",b["other"]==224 and b["free"]==224,(c.status,b))
c.delete(f"{S}/streamers/{dj['id']}"); c.delete(f"{S}/playlists/{rel['id']}"); check("day by day",all((x["cells"][0] is None)==(datetime.date.fromisoformat(x["day"]).isoweekday()>5) for x in R()["days"]))
print("== a quote")
new={"customer":"Joe's Pizza & Città","address":"Via Verdi 2, Milano","email":"joe@example.com","start":D(1),"end":D(28),"lines":[{"from":7,"to":10,"days":W,"price":500,"per_day":2},{"text":"Making the recording","count":1,"price":8000,"per_day":0}],"discount":10,"people":True,"locale":"it","notes":"Thanks – grazie"}
for why,x in (("no customer",{"customer":" "}),("nothing to sell",{"lines":[]}),("the end before the beginning",{"end":D(-3)}),("an email that is not one",{"email":"joe"})): c.post(Q,{**new,**x}); check("refused: "+why,c.status==400,c.status)
q=c.post(Q,new); y=today.year; check("it has a number and a date",q.get("number")==f"{y}-001" and q["day"]==D(0) and q["until"]==D(30) and q["state"]=="draft",q)
check("the sums",q["lines"][0]["count"]==40 and q["sums"]=={"lines":28000,"discount":2800,"tax":5544,"total":30744},q["sums"]); check("it says how many listen",q["lines"][0]["people"]==40)
def pdf(i):
    b=c.req("GET",f"{Q}/{i}/pdf"); text=""; cmap={}
    streams=[zlib.decompress(m[1]) for m in re.finditer(rb"stream\n(.*?)\nendstream",b,re.S)]
    fonts=dict(re.findall(rb"/(F\d\d) (\d+) 0 R",b)); objs=dict((int(n),x) for n,x in re.findall(rb"(\d+) 0 obj\n(.*?)\nendobj",b,re.S))
    for f,n in fonts.items(): u=int(re.search(rb"/ToUnicode (\d+)",objs[int(n)])[1]); z=zlib.decompress(re.search(rb"stream\n(.*?)\nendstream",objs[u],re.S)[1]).decode(); cmap[f.decode()]={a:bytes.fromhex(t).decode("utf-16-be") for a,t in re.findall(r"<(\w{4})> <(\w+)>",z)}
    for s in streams:
        if s.startswith(b"BT") or b" Tj" in s:
            for l in s.decode("latin-1").split("\n"):
                row="".join("".join(cmap[f].get(h[i:i+4],"?") for i in range(0,len(h),4)) for f,h in re.findall(r"/(F\d\d) [\d.]+ Tf <(\w+)> Tj",l)); text+=row+"\n" if row else ""
    return b,text
b,text=pdf(q["id"]); print(f"     {len(b)} bytes"); open("/tmp/t153.pdf","wb").write(b)
check("a PDF, small",b[:5]==b"%PDF-" and len(b)<300_000,len(b)); want=[f"Preventivo {y}-001","Radio Example","P.IVA 01234567890","Joe's Pizza & Città","Via Verdi 2, Milano","Da lunedì a venerdì" if "Da lunedì" in text else "Lunedì – venerdì","2 spot al giorno","40 persone","Making the recording","280\u00a0€","−28\u00a0€","IVA 22%","307,44\u00a0€","Payment within 30 days.","Thanks – grazie"]
check("with the data of both, the sums and the language of the customer",all(w in text for w in want),([w for w in want if w not in text],text))
n=c.post(Q,{**new,"customer":"Second","locale":"ja"}); check("the next number",n["number"]==f"{y}-002"); _,t=pdf(n["id"]); check("in Japanese too","Second" in t and "?" not in t,t[:200])
c.delete(f"{Q}/{n['id']}"); n=c.post(Q,{**new,"customer":"Third"}); check("a number is never used twice",n["number"]==f"{y}-003",n["number"])
n=c.put(f"{Q}/{n['id']}",{"discount":0,"number":"9","state":"yes"}); check("until it leaves it can be changed, but not its number",n["sums"]["discount"]==0 and n["number"]==f"{y}-003" and n["state"]=="draft",n)
print("== on its way")
c.put("/api/settings",{"smtp_host":"","smtp_from":""}); c.post(f"{Q}/{q['id']}/mail",{}); check("without an email server it says what to do",c.status==400,c.status)
c.put("/api/settings",{"smtp_host":ME,"smtp_port":2525,"smtp_from":"radio@example.test","smtp_secure":False,"smtp_user":"","smtp_password":""},want=200)
x=c.post(f"{Q}/{q['id']}/mail",{}); m=mails[-1][1] if mails else None; check("it leaves by email",x.get("state")=="sent" and m and mails[-1][0]=="joe@example.com",x)
f=[p for p in m.walk() if p.get_content_type()=="application/pdf"]; check("with its PDF, and the answers go to who sells",len(f)==1 and f[0].get_payload(decode=True)[:5]==b"%PDF-" and f[0].get_filename()==f"Preventivo {y}-001.pdf" and "ads@example.com" in m["Reply-To"],(m.as_string()[:600]))
check("the words are in the language of the customer","preventivo" in [p for p in m.walk() if p.get_content_type()=="text/plain"][0].get_payload(decode=True).decode())
c.put(f"{Q}/{q['id']}",{"discount":50}); check("from then on it stays as it is",c.status==400,c.status); b=B(); check("its places are asked for, not taken",b["asked"]==40 and b["free"]==240,b)
n=c.put(f"{Q}/{n['id']}",{"email":"gone@example.com"}); c.post(f"{Q}/{n['id']}/mail",{}); check("an address that is refused: it says so, and the quote has not left",c.status==400 and next(z for z in c.get(Q) if z["id"]==n["id"])["state"]=="draft",c.status)
c.post(f"{Q}/{q['id']}/sponsors"); check("no sponsor before a yes",c.status==400); c.put(f"{Q}/{q['id']}/state",{"state":"yes"},want=200); b=B(); check("a yes takes its places",b["taken"]==40 and b["asked"]==0 and b["free"]==200,b)
c.post(f"{Q}/{q['id']}/sponsors",want=200); k=[z for z in c.get(S+"/campaigns") if z["name"].startswith("Joe")]; check("it becomes a sponsor with those days and hours",len(k)==1 and (k[0]["start_time"],k[0]["end_time"],k[0]["per_day"],k[0]["days"],k[0]["start_date"],k[0]["spots"])==(700,1000,2,W,D(1),[]),k)
b=B(); check("and counts once",b["taken"]==40,b); c.post(f"{Q}/{q['id']}/sponsors"); check("only once",c.status==400); c.put(f"{Q}/{q['id']}/state",{"state":"no"}); check("and it cannot go back",c.status==400)
print("== who")
for x in c.get("/api/users"): x["email"]=="t153@example.test" and c.delete(f"/api/users/{x['id']}")
for x in c.get("/api/roles"): x["name"]=="T153" and c.delete(f"/api/roles/{x['id']}")
role=c.post("/api/roles",{"name":"T153","stations":[{"station_id":I,"actions":["view","playlists"]}]}); u=c.post("/api/users",{"email":"t153@example.test","name":"T153","password":"a long password 153","role_ids":[role["id"]]}); o=C(); o.post("/api/auth/login",{"email":"t153@example.test","password":"a long password 153"})
o.get(Q); a=o.status; o.get(f"{Q}/{q['id']}/pdf"); check("who only makes the playlists does not see the customers",a in (403,404) and o.status in (403,404),(a,o.status)); o.get(S+"/campaigns"); check("but the sponsors, yes",o.status==200)
c.get(f"/api/stations/demo/quotes/{q['id']}/pdf"); check("nor does another station",c.status==404,c.status)
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); k=sql(f"SELECT (SELECT count(*) FROM quotes WHERE station_id={I})+(SELECT count(*) FROM ad_sales WHERE station_id={I})"); check("all goes with the station",k[0][0]=="0",k)
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{role['id']}"); c.put("/api/settings",{k:old.get(k,"") for k in ("smtp_host","smtp_from","smtp_port","smtp_secure")}); ct.stop(); done()
