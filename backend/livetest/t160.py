"""Privacy: the notice follows what is turned on, and who asks for their data gets all of it, and can have it deleted. Every table of
core/people.go is asked for real: a wrong column or condition shows here."""
from lib import *
import io, random, zipfile
c=admin(); c.put("/api/settings",{"trust_proxy":True}); db=Pg(); IP=f"198.18.{random.randrange(256)}.{random.randrange(1,255)}"; NET={"X-Forwarded-For":IP}
def wait(f,t=30,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t160"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t160"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T160"): c.delete(f"/api/roles/{r['id']}")
clean(); was=c.get("/api/settings"); st=c.post("/api/stations",{"name":"T160 privacy"}); S="/api/stations/"+st["short_name"]; P="/api/public/"+st["short_name"]; ID=st["id"]
far=c.post("/api/stations",{"name":"T160 another"}); F="/api/stations/"+far["short_name"]; FID=far["id"]
off={"enable_public_page":True,"enable_requests":False,"enable_votes":False,"enable_messages":False,"enable_voice_messages":False,"enable_hearts":False,"enable_streamers":False}; c.put(S,off)
view=lambda: c.get(S+"/privacy"); ids=lambda v=None: [p["id"] for p in (v or view())["notice"]["parts"]]; said=lambda p,v=None: " ".join(next((x["text"] for x in (v or view())["notice"]["parts"] if x["id"]==p),[]))
news=lambda: c.get(S+"/overview")["station"]["privacy_news"]

print("== the notice")
v=view(); check("it says what is missing",v["notice"]["missing"]==["who","email","server"],v["notice"]["missing"]); C().get(P+"/privacy",want=404); g=C(); g.get(P+"/privacy"); check("nobody reads it before it is opened",g.status==404,g.status)
g.post(P+"/privacy/code",{}); check("and there are no codes",g.status==404,g.status)
mine={"who":"Radio Example","address":"1 Sample Street","email":"privacy@example.com","server":"a server of Example Hosting, in Germany","lang":"en"}
c.put(S+"/privacy",{**mine,"server":"","on":True}); check("it does not open with a hole",c.status==400,c.status); check("and nothing was saved",view()["privacy"]["who"]=="")
c.put(S+"/privacy",{**mine,"email":"not an email"}); check("the email is an email",c.status==400,c.status)
v=c.put(S+"/privacy",{**mine,"on":True}); check("it opens",c.status==200 and not v["notice"]["missing"] and v["address"].endswith("/t160-privacy/privacy"),v)
r=g.get(P+"/privacy"); t=json.dumps(r); check("everybody reads it",g.status==200 and "Radio Example, 1 Sample Street" in t and "privacy@example.com" in t and "Example Hosting" in t,t); check("no hole and no placeholder in the words","⟦" not in t and "{" not in " ".join(x for p in r["notice"]["parts"] for x in p["text"]))
check("the page has the link",g.get(P)["branding"]["notice"] is True); check("nothing is new yet",news()==0,news())
base=ids(); check("only what is on is told",not {"requests","votes","messages","hearts","room","quizzes","events","phone","comments","gifts","alexa","bots","airlog","code"}&set(base),base)
c.put(S,{"enable_hearts":True,"enable_messages":True,"enable_voice_messages":True}); check("what is turned on is told",{"hearts","messages"}<=set(ids()) and "voice" in said("messages"),ids()); check("and the station is told that it is new",news()==2 and [p["id"] for p in view()["notice"]["parts"] if p["new"]]==["messages","hearts"],news())
c.put(S+"/privacy",{**mine,"on":True}); check("changing the words does not count as reading it",news()==2,news()); c.put(S+"/privacy",{**mine,"on":True,"seen":True}); check("read",news()==0,news())
c.put(S,{"enable_hearts":False}); check("turned off, it goes","hearts" not in ids()); c.put(S,{"enable_hearts":True}); check("turned on again, it was already read",news()==0,news())
for level,word in (("none","do not keep anything"),("anonymous","does not keep the address"),("full","IP address")): c.put("/api/settings",{"analytics_level":level}); check(f"statistics {level}: the words change",word in said("listening"),said("listening"))
c.put("/api/settings",{"listener_days":90}); check("for how long",("90 days" in said("listening")),said("listening")); c.put("/api/settings",{"listener_days":0}); check("or that it is for ever","not deleted by themselves" in said("listening")); c.put("/api/settings",{"listener_days":was["listener_days"],"analytics_level":"full"})
c.put(S+"/privacy",{**mine,"lang":"it","on":True}); v=g.get(P+"/privacy")["notice"]; check("in the language of the station",v["lang"]=="it" and v["title"].startswith("Informativa sulla privacy") and "Quando ascolti" in [p["title"] for p in v["parts"]],v["title"]); c.put(S+"/privacy",{**mine,"on":True})
c.put(S,{"branding":{**c.get(S)["branding"],"public_js":"console.log(1)"}}); v=view(); check("with code of one's own: the station has to say what it does","code" in v["notice"]["missing"] and v["has_code"] and "no cookies for ads" not in said("device",v)); c.put(S,{"branding":{**c.get(S)["branding"],"public_js":""}})
c.put(S,{"enable_requests":True,"dedications":True,"enable_votes":True,"enable_streamers":True}); c.put(S+"/room/settings",{"enabled":True,"keep":48,"free":True})
db(f"insert into quizzes(station_id,question,status,created_at) values({ID},'q','open',now()); insert into events(station_id,title,starts_at,ends_at,is_enabled,counted) values({ID},'Party',now()+interval '1 day',now()+interval '2 days',true,true)")
db(f"insert into phone_lines(station_id,is_enabled,number,blocked) values({ID},true,'line','[\"00393331234567\"]'); insert into gifts(station_id,name,text,amount,currency,service,created_at) values({ID},'Zelda Sample','for my mother',500,'EUR','kofi',now())")
want={"requests","votes","messages","hearts","room","quizzes","events","guests","phone","gifts"}; check("every thing that is on has its part",want<=set(ids()),want-set(ids())); check("the room says its hours","48 hours" in said("room") or "2 days" in said("room"),said("room"))
sql=lambda q: db(q); sql(f"insert into live_videos(station_id,name,is_enabled) values({ID},'Channel',true)"); sql(f"insert into bot_accounts(station_id,kind,is_enabled) values({ID},'telegram',true)"); check("the live videos and the bots too",{"comments","bots"}<=set(ids()),ids()); sql(f"delete from live_videos where station_id={ID}"); sql(f"delete from bot_accounts where station_id={ID}")
sql(f"insert into match_steps(station_id,kind,who,at) values({ID},'goal','Zelda Sample',now())"); check("a table that no part talks about gets its own","table_match_steps" in ids() and "Players in the matches" in [p["title"] for p in view()["notice"]["parts"]],ids())
k=c.post(f"{S}/clone",{"name":"T160 copy","parts":{}}); v=c.get(f"/api/stations/{k['short_name']}/privacy")["privacy"]; check("a copy of the station has the words, and its notice is closed",v["who"]=="Radio Example" and not v["on"] and not v["read"],v)
c.put(S+"/privacy",{**mine,"on":True,"seen":True}); c.put(S,{"enable_public_page":False}); check("it stays open without the public page",g.get(P+"/privacy") and g.status==200,g.status); c.put(S,{"enable_public_page":True})

print("== a person")
M=sql(f"insert into media(storage_id,path,title,artist) select media_storage_id,'t160.mp3','Song','Singer' from stations where id={ID} returning id")[0][0]
me=C(); me.post(P+"/messages",{"name":"Zelda Sample","text":"hello from me"},headers=NET); check("a message",me.status==200,me.status)
subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=frequency=700:duration=2","-c:a","libopus","/tmp/t160.webm"],check=True); r=me.req("POST",P+"/voice-message?name=Zelda",raw=open("/tmp/t160.webm","rb").read(),headers=NET); check("a voice message",me.status==200,(me.status,r))
room=me.post(P+"/room/enter",{"key":"","nick":"zelda_s"},headers=NET).get("key"); check("a nickname in the room",bool(room)); me.post(P+"/room/messages",{"key":room,"text":"ciao"},headers=NET); check("a message in the room",me.status==200,me.status)
other=C(); k=other.post(P+"/room/enter",{"key":"","nick":"walter"},headers={"X-Forwarded-For":"198.19.1.1"}).get("key"); other.post(P+"/room/messages",{"key":k,"text":"hi zelda"},headers={"X-Forwarded-For":"198.19.1.1"})
HK="k"*43; hh=lambda k: hashlib.sha256(k.encode()).hexdigest()
net=sql(f"select ip_hash from studio_messages where station_id={ID} limit 1")[0][0]
H=sql(f"insert into heart_lists(station_id,key_hash,created_at,opened_at) values({ID},'{hh(HK)}',now(),now()) returning id")[0][0]; sql(f"insert into hearts(station_id,list_id,song_id,title,artist,created_at) values({ID},{H},'s1','Song','Singer',now())")
EV=sql(f"select id from events where station_id={ID}")[0][0]; QZ=sql(f"select id from quizzes where station_id={ID}")[0][0]; AU=sql(f"insert into auditions(station_id,open,created_at) values({ID},true,now()) returning id")[0][0]
sql(f"insert into event_goings(event_id,key_hash,created_at) values({EV},'{hh('going-key')}',now())"); sql(f"insert into push_subs(station_id,endpoint,created_at) values({ID},'https://push.example.com/z160',now())"); sql(f"insert into alarms(station_id,endpoint,clock,timezone,created_at) values({ID},'https://push.example.com/z160',700,'UTC',now())")
for who,ip in (("me",IP),("other","198.19.1.1")): sql(f"insert into listeners(station_id,ip,hash,user_agent,country,region,city,started_at,ended_at) values({ID},'{ip}','h-{who}','UA-{who}','IT','Lazio','Rome',now()-interval '1 hour',now())")
sql(f"insert into song_requests(station_id,media_id,name,message,ip_hash,created_at,accepted) values({ID},{M},'Zelda Sample','a kiss','{net}',now(),true)"); sql(f"insert into song_votes(station_id,song_id,ip_hash,value,created_at) values({ID},'s1','{net}',1,now())"); sql(f"insert into audition_votes(audition_id,ip_hash,likes,created_at) values({AU},'{net}',true,now())")
sql(f"insert into quiz_answers(quiz_id,who,name,contact,text,created_at) values({QZ},'page {net}','Zelda','+39 333 123 4567','blue',now())"); sql(f"insert into guest_consents(station_id,name,way,code,created_at,text) values({ID},'Zelda Sample','page','x160',now(),'terms')")
for s in (ID,FID): sql(f"insert into board_items(station_id,kind,text,by_name,created_at,reminded) values({s},'note','call Zelda Sample tomorrow','Walter',now(),'')"); sql(f"insert into eyes(station_id,name,emails,key_hash,own_hash,created_at) values({s},'Eye','[\"zelda@example.com\",\"walter@example.com\"]','e{s}','o{s}',now())"); sql(f"with x as (insert into campaigns(station_id,name,is_enabled) values({s},'Bakery',false) returning id) insert into sponsor_doors(station_id,campaign_id,mail,hash) select {s},id,'Zelda@example.com','d{s}' from x")
sql(f"insert into month_posts(station_id,mails,hash) values({ID},'[\"zelda@example.com\",\"walter@example.com\"]','m160')")
find=lambda q,base=S,who=c: who.post(base+"/people/find",{"q":q}); got=lambda q,base=S,who=c: {f["table"]:f for f in find(q,base,who)["found"]}
r=got("Zelda"); names={"song_requests","studio_messages","room_people","room_messages","quiz_answers","gifts","match_steps","guest_consents","board_items","eyes","sponsor_doors","month_posts"}
check("by name: everywhere it was written",names<=set(r),names-set(r)); check("with the rows",r["gifts"]["rows"][0]["row"]["text"]=="for my mother",r["gifts"]["rows"]); check("upper or lower case is the same",set(got("zELDA"))==set(r))
check("by email",{"eyes","sponsor_doors","month_posts"}==set(got("zelda@example.com")),set(got("zelda@example.com"))); check("by phone number, however it is written",{"quiz_answers","phone_lines"}==set(got("333/1234567")) and set(got("+393331234567"))=={"quiz_answers","phone_lines"},set(got("333/1234567")))
check("the signs of LIKE are letters",not got("%%%") and not got("___"),(list(got("%%%")),list(got("___")))); find("z"); check("one letter is not enough",c.status==400,c.status); check("who is not there is not found",not got("Nobody At All"))
r=got("zelda@example.com",F); check("each station sees only its own",set(r)=={"eyes","sponsor_doors"} and all(f["count"]==1 for f in r.values()),r)
byip=got(IP); w={"listeners","song_requests","song_votes","audition_votes","studio_messages","room_people","room_messages","quiz_answers"}; check("by the address of the connection",w<=set(byip) and "hearts" not in byip,(w-set(byip),set(byip))); check("only theirs",byip["listeners"]["count"]==1,byip["listeners"]["count"])
k=me.post(P+"/privacy/code",{"hearts":HK,"room":room,"push":"https://push.example.com/z160","going":["going-key"]},headers=NET); code=k.get("code",""); check("a code from the page",me.status==200 and len(code)==14,(me.status,k))
bycode=got(code.lower()); w|={"hearts","heart_lists","event_goings","push_subs","alarms"}; check("the code finds everything that has no name",w<=set(bycode),w-set(bycode)); check("the code is good only in its station",not got(code,F))
raw=sql(f"select hash,data from person_codes where station_id={ID}")[0]; check("in the database it is sealed",code not in raw[0] and IP not in raw[1],raw)
for _ in range(5): me.post(P+"/privacy/code",{},headers=NET)
check("not too many codes",me.status==429,me.status)

print("== the file")
b=c.req("POST",S+"/people/export",{"q":"Zelda"}); z=zipfile.ZipFile(io.BytesIO(b)); n=z.namelist(); page=z.read("your-data.html").decode(); data=json.loads(z.read("your-data.json"))
check("a page, the data and the voice",{"your-data.html","your-data.json"}<set(n) and any(x.startswith("studio_messages/") and x.endswith(".mp3") for x in n),n); check("all the tables that were found",set(data["data"])==set(got("Zelda"))); check("the page is for people","Zelda Sample" in page and "Gifts with a dedication" in page and "created_at" not in page,page[:300])
sql(f"insert into song_requests(station_id,media_id,name,message,created_at,accepted) values({ID},{M},'Zelda <script>alert(1)</script>','x',now(),true)"); z=zipfile.ZipFile(io.BytesIO(c.req("POST",S+"/people/export",{"q":"Zelda"}))); check("what people wrote is never code","<script>alert" not in z.read("your-data.html").decode())
c.req("POST",S+"/people/export",{"q":"Nobody At All"}); check("no file about nobody",c.status==400,c.status)

print("== deleted")
msg=sql(f"select id from studio_messages where station_id={ID} and length>0")[0][0]; c.post(S+"/people/delete",{"q":"Zelda","pick":{}}); check("nothing chosen, nothing deleted",c.status==400 and "gifts" in got("Zelda"))
c.post(S+"/board",{"kind":"note","text":"write to Zelda Sample on Monday"}); check("a note",c.status==200,c.status); undo=lambda: int(sql(f"select count(*) from openregia_undo where tbl='board_items' and coalesce(new,old)->>'station_id'='{ID}' and (coalesce(old::text,'')||coalesce(new::text,'')) ilike '%Zelda%'")[0][0]); kept=undo()
total=sql(f"select count(*),sum(amount) from gifts where station_id={ID}")[0]
found=got("Zelda"); two=[r["key"] for r in found["song_requests"]["rows"]]; r=c.post(S+"/people/delete",{"q":"Zelda","pick":{"song_requests":two[:1]}}); check("only the chosen row",r["deleted"]=={"song_requests":1} and got("Zelda")["song_requests"]["count"]==len(two)-1,r)
r=c.post(S+"/people/delete",{"q":"Zelda","pick":{"song_requests":["999999999"],"gifts":["1 OR true"]}}); check("a row that is not theirs is not touched",not any(r["deleted"].values()),r)
auto=[t for t,f in found.items() if not f["ask"] and not f["page"]]; talk=[x["key"] for x in found["room_messages"]["rows"] if x["said"]]; check("what another person wrote about them is told apart",len(talk)==1 and not any(x["said"] for x in found["gifts"]["rows"]),found["room_messages"]["rows"]); r=c.post(S+"/people/delete",{"q":"Zelda","pick":{t:[x["key"] for x in found[t]["rows"] if not x["said"]] if t=="room_messages" else [] for t in auto}}); check("what was chosen",c.status==200 and set(r["deleted"])==set(auto),r); check("no longer found",set(got("Zelda"))&set(auto)=={"room_messages"},set(got("Zelda"))&set(auto))
check("what is a proof stays until it is chosen","guest_consents" in got("Zelda")); check("the amount of the gift stays in the totals",sql(f"select count(*),sum(amount) from gifts where station_id={ID}")[0]==total); check("the others of a list stay",sql(f"select emails from eyes where station_id={ID}")[0][0]=='["walter@example.com"]' and "walter@example.com" in sql(f"select mails from month_posts where station_id={ID}")[0][0],sql(f"select emails from eyes where station_id={ID}"))
check("the voice is not in the room or on the disk any more",c.req("GET",f"{S}/messages/{msg}/audio") and c.status==404,c.status); page=C().get(P+"/room"); check("the room shows only the others",[x["text"] for x in page["lines"]]==["hi zelda"],page["lines"])
r=c.post(S+"/people/delete",{"q":"Zelda","pick":{"board_items":[],"guest_consents":[],"match_steps":[],"room_messages":[]}}); left=undo(); check("nor in what could be put back",kept>0 and left==0,(kept,left)); check("nothing is left but what is deleted by hand",all(f["page"] for f in got("Zelda").values()),{k:f["page"] for k,f in got("Zelda").items()})
r=c.post(S+"/people/delete",{"q":code,"pick":{t:[] for t in bycode}}); check("with the code",c.status==200 and not [t for t,f in got(code).items() if not f["page"]],(c.status,r,list(got(code))))
l=sql(f"select ip,user_agent,city,country,hash from listeners where station_id={ID} order by id"); check("the time they listened stays, without them",l[0][:4]==["","","","IT"] and l[0][4]!="h-me" and l[1][0]=="198.19.1.1",l)
check("the other station is as it was",set(got("zelda@example.com",F))=={"eyes","sponsor_doors"}); rows=sql(f"select operation,target,changes from audit_logs where station_id={ID} and class like '%person%'"); check("the log says how much, not whose",len(rows)>=4 and "elda" not in json.dumps(rows),rows)
src=sql("select table_name from information_schema.tables where table_schema='public'"); every=[t for t,in src]; r=c.post(S+"/people/delete",{"q":"Nobody At All","pick":{t:[] for t in every}}); check("every table can be asked by name",c.status==200,(c.status,r)); r=c.post(S+"/people/delete",{"q":"203.0.113.77","pick":{t:[] for t in every}}); check("by address",c.status==200 and not any(r["deleted"].values()),(c.status,r)); r=c.post(S+"/people/delete",{"q":"2001:db8::7","pick":{t:[] for t in every}}); check("and with IPv6",c.status==200,(c.status,r))

print("== who may")
u=C(); role=c.post("/api/roles",{"name":"T160 people","global":[],"stations":[{"station_id":ID,"actions":["view","profile"]}]}); c.post("/api/users",{"email":"t160@example.com","name":"T160","password":"sample-T160-2026","role_ids":[role.get("id")]}); u.post("/api/auth/login",{"email":"t160@example.com","password":"sample-T160-2026"})
u.get(S+"/privacy"); a=u.status; u.post(S+"/people/find",{"q":"Zelda"}); check("who writes the notice does not read the data of people",a==200 and u.status==403,(a,u.status)); g.post(S+"/people/find",{"q":"Zelda"}); check("nor who did not sign in",g.status==401,g.status)
check("the accounts are for who manages them","users" in got("admin@example.test"),list(got("admin@example.test")))
c.put(f"/api/roles/{role['id']}",{"name":"T160 people","global":[],"stations":[{"station_id":ID,"actions":["view","privacy"]}]}); r=u.post(S+"/people/find",{"q":"admin@example.test"}); check("and not for the others",u.status==200 and "users" not in [f["table"] for f in r["found"]] and r["users"] is False,(u.status,r)); u.get(S+"/privacy"); check("who looks for people does not write the notice",u.status==403,u.status)
sql(f"delete from song_requests where media_id={M}"); sql(f"delete from media where id={M}"); clean(); c.put("/api/settings",{k:was[k] for k in ("analytics_level","listener_days","trust_proxy")}); check("a deleted station leaves no codes",sql(f"select count(*) from person_codes where station_id={ID}")[0][0]=="0"); done()
