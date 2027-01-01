"""t140.py: an eye from outside. Another line, a server that goes off, Telegram and the mail are played by this test. It waits for real minutes: about 15 in all."""
from lib import *
import email, email.policy, http.server, queue, socket, threading, zoneinfo, datetime
from aiosmtpd.controller import Controller
c=admin(); S="/api/stations/demo"; EY=S+"/eyes"; ME="openregia-ci-tool"; PW2="sample-T140-2027"; TOKEN="12345:"+"a"*35; SECRET="mail-lemon-140"
def wait(f,t=20,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
mails=[]
class Post:
    async def handle_DATA(s,server,session,env): mails.append((list(env.rcpt_tos),str(email.message_from_bytes(env.content,policy=email.policy.default)["Subject"]))); return "250 OK"
ct=Controller(Post(),hostname="0.0.0.0",port=2525); ct.start()
class Tg(http.server.BaseHTTPRequestHandler):
    news=queue.Queue(); says=[]; down=False
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "null"); m=s.path.split("/")[-1]; r=True
        if m=="getMe": r={"id":1,"username":"radio_test_bot"}
        elif m=="getUpdates":
            try: r=[Tg.news.get(timeout=5)]
            except queue.Empty: r=[]
        elif m=="sendMessage":
            if Tg.down: s.send_response(502); s.send_header("Content-Length","0"); s.end_headers(); return
            Tg.says.append((time.time(),b["chat_id"],b["text"])); r={"message_id":len(Tg.says)}
        b=json.dumps({"ok":True,"result":r}).encode(); s.send_response(200); s.send_header("Content-Type","application/json"); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9103),Tg).serve_forever,daemon=True).start()
told=lambda word,t=20,who=77: wait(lambda: next((x[2] for x in Tg.says if x[1]==who and word in x[2]),None),t)

class Road: # from the other line to the server: closed, nobody answers there any more
    def __init__(s,port): s.port,s.open,s.all=port,True,[]; s.up()
    def up(s):
        s.open=True; s.l=socket.socket(); s.l.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1); s.l.bind(("",s.port)); s.l.listen(50); threading.Thread(target=s.go,args=(s.l,),daemon=True).start()
    def down(s):
        s.open=False
        try: s.l.shutdown(socket.SHUT_RDWR)
        except OSError: pass
        s.l.close()
        for x in s.all:
            try: x.shutdown(socket.SHUT_RDWR)
            except OSError: pass
        s.all=[]
    def go(s,l):
        while s.open:
            try: a,_=l.accept()
            except OSError: return
            try: b=socket.create_connection((HOST,8080),10)
            except OSError: a.close(); continue
            s.all+=[a,b]
            for x,y in ((a,b),(b,a)): threading.Thread(target=s.pipe,args=(x,y),daemon=True).start()
    def pipe(s,x,y):
        try:
            while d:=x.recv(65536): y.sendall(d)
        except OSError: pass
        for z in (x,y):
            try: z.shutdown(socket.SHUT_RDWR)
            except OSError: pass
road=Road(9140)
def sound(what): return subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i",what,"-t","4","-ac","2","-b:a","128k","-f","mp3","-"],capture_output=True,check=True).stdout
class Radio(http.server.BaseHTTPRequestHandler): # the radio of a friend, which is not made with OpenRegia
    tone,hush=sound("sine=f=440:r=44100"),sound("anoisesrc=r=44100:a=0.0002"); now="tone"; agents=set()
    def do_GET(s):
        Radio.agents.add(s.headers.get("User-Agent","")); s.send_response(200); s.send_header("Content-Type","text/html" if s.path=="/other" else "audio/mpeg"); s.send_header("icy-name","Friends FM"); s.end_headers()
        if s.path=="/other": return
        try:
            for i in range(400): b=getattr(Radio,Radio.now); k=(i*1600)%(len(b)-1600); s.wfile.write(b[k:k+1600]); s.wfile.flush(); time.sleep(.1)
        except OSError: pass
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9141),Radio).serve_forever,daemon=True).start()
def clean():
    for x in c.get(EY): c.delete(f"{EY}/{x['id']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t140"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T140"): c.delete(f"/api/roles/{r['id']}")
clean(); c.put("/api/me",{"locale":"en"}); old=c.get("/api/settings"); subprocess.run("rm -rf /tmp/eye140*",shell=True)
c.put("/api/settings",{"base_url":f"http://{ME}:9140","smtp_host":ME,"smtp_port":2525,"smtp_from":"radio@example.test","smtp_secure":False,"smtp_user":"","smtp_password":SECRET})

print("== nobody to write to yet")
m=c.get(EY+"-means"); check("no bot, but there is the mail",not m["bot"] and m["mail"] and m["computer"],m)
x=c.post(EY,{"name":"At home"}); check("an eye, off the shelf: 3 minutes, on",c.status==201 and x["minutes"]==3 and x["is_enabled"] and x["address"]=="",x)
r=c.post(f"{EY}/{x['id']}/try",{}); check("a message to nobody is refused",c.status==400 and "who it writes to" in r["error"],r); c.delete(f"{EY}/{x['id']}")
c.put("/api/system/telegram",{"token":TOKEN}); code=c.post("/api/me/telegram")["url"].split("start=")[1]
Tg.news.put({"update_id":int(time.time()),"message":{"message_id":1,"text":"/start "+code,"from":{"id":77,"first_name":"Ann","language_code":"en"},"chat":{"id":77,"type":"private"}}})
check("a person is connected to the bot",wait(lambda: c.get("/api/me/telegram")["chats"],60) and c.get(EY+"-means")["telegram"])

print("== who may do what")
rid=c.post("/api/roles",{"name":"T140 hooks","stations":[{"station_id":c.get(S)["id"],"actions":["view","webhooks"]}]})["id"]; c.post("/api/users",{"name":"Bo","email":"t140-bo@example.test","password":PW2,"role_ids":[rid]}); bo=C(); bo.post("/api/auth/login",{"email":"t140-bo@example.test","password":PW2})
r=bo.post(EY,{"name":"Mine"}); check("who does not manage the server cannot take its keys home",bo.status==400 and "manages the server" in r["error"],(bo.status,r))
for w in ("0","121"): c.post(EY,{"name":"x","minutes":int(w)}); check(f"  {w} minutes",c.status==400)
for a,why in {"http://127.0.0.1:7999/x":"inside the server",f"http://{ME}:9141/other":"no radio",f"http://{ME}:9139/":"does not answer","ftp://x.example/":""}.items(): r=c.post(EY,{"address":a}); check(f"  {a}: refused",c.status==400 and why in r["error"],(c.status,r))
c.post(EY,{"name":"x","emails":["not an address"]}); check("  an address that is not one",c.status==400)
x=c.post(EY,{"name":"At home","minutes":1,"telegram":True,"emails":["ann@example.test"]}); X=f"{EY}/{x['id']}"; key=c.get(X+"/key")["key"]
for w in ("/key","/program?system=linux-amd64"): bo.get(X+w); check(f"  {w}: not for who only looks after the station",bo.status==400,bo.status)
check("no secret in what the page reads",not any(k in json.dumps([c.get(EY),c.get(X),bo.get(EY)]) for k in (key,TOKEN,SECRET)))
raw=C(); raw.req("POST","/api/eye",raw=b"{}",headers={"X-OpenRegia-Eye":"x"*32}); check("a key that is not one",raw.status==401,raw.status)

print("== a computer on another line")
subprocess.run(["sh","-c","gzip -dc /app/programs/openregia-video-linux-*.gz > /tmp/eye140 && chmod +x /tmp/eye140"],check=True)
def program(home,key=key): return subprocess.Popen(["/tmp/eye140","-eye","-home",home,f"http://{ME}:9140",key],stdin=subprocess.DEVNULL,start_new_session=True,stdout=open(home+".log","w"),stderr=subprocess.STDOUT)
log=lambda h="/tmp/eye140-a": open(h+".log").read()
n=c.get(S+"/listeners") ; p=program("/tmp/eye140-a"); check("it writes that it is there",told("I listen to",40),log()); check("   by mail too",wait(lambda: any(a==["ann@example.test"] and "I listen to" in s for a,s in mails),20),mails)
now=lambda: c.get(X); check("the page knows that it hears the radio",wait(lambda: now()["seen_at"] and now()["what"]=="",90) is not False and now()["system"]=="Linux",now())
k=raw.req("POST","/api/eye",raw=json.dumps({"version":"x","own":"z"*26}).encode(),headers={"X-OpenRegia-Eye":key}); check("the same key on a second computer is of no use",raw.status==409 and TOKEN not in json.dumps(k),(raw.status,k))
f="/tmp/eye140-a/eye.dat"; check("what it knows is only for its owner",oct(os.stat(f).st_mode)[-3:]=="600" and TOKEN in open(f).read(),oct(os.stat(f).st_mode)); check("   and is not written in its window",TOKEN not in log() and SECRET not in log())
L=lambda: c.get(S+"/nowplaying")["listeners"]["total"] if False else c.get("/api/public/demo/nowplaying")["listeners"]["total"]; n=L(); import urllib.request
q=urllib.request.urlopen(urllib.request.Request(f"http://{HOST}:8080/listen/demo/radio.mp3",headers={"User-Agent":"OpenRegia-Eye/x"}),timeout=20); q.read(20000); check("nobody counts it among the listeners",L()==n,(L(),n)); t=time.time()
def drain():
    try:
        while q.read(4096): pass
    except Exception: pass
    drain.t=time.time()-t
threading.Thread(target=drain,daemon=True).start()
c.post(X+"/try",{}); check("a test message leaves from there",told("test message",90),log())

print("== the server goes off for a moment, then for good")
k=len(Tg.says); road.down(); time.sleep(20); road.up(); time.sleep(75); check("twenty seconds: nobody is woken up",len(Tg.says)==k,Tg.says[k:])
Tg.says.clear(); mails.clear(); t=time.time(); road.down(); r=told("does not answer",150); check(f"gone: it tells by itself, after {time.time()-t:.0f} s",r and "🔴" in r and 55<time.time()-t<130,(r,log()[-500:])); check("   by mail too",wait(lambda: any("does not answer" in s for _,s in mails),20),mails)
time.sleep(40); check("   once",sum("🔴" in x[2] for x in Tg.says)==1 and len(mails)==1,(Tg.says,mails))
p.kill(); p.wait(); p=program("/tmp/eye140-a"); time.sleep(20); check("   also when that computer starts again in the meantime",sum("🔴" in x[2] for x in Tg.says)==1 and "👂" not in str(Tg.says),Tg.says)
Tg.down=True; road.up(); time.sleep(45); Tg.down=False; r=told("heard again",120); check("back: the message waits for Telegram to work again",r and "🟢" in r,(r,log()[-500:])); check("   and says from when to when",r and re.search(r"from \d\d:\d\d to \d\d:\d\d",r) if (re:=__import__("re")) else 0,r)
check("who only looked for a moment was sent away",wait(lambda: getattr(drain,"t",None),60) and drain.t<50,getattr(drain,"t",None))

print("== the station turned off by its people is not gone")
Tg.says.clear(); c.post(S+"/stop"); check("stopped",c.status==200,c.status); time.sleep(110); check("   nobody is told",Tg.says==[],Tg.says); c.post(S+"/start"); time.sleep(5)

print("== the radio of a friend, from this server")
f=c.post(EY,{"address":f"http://{ME}:9141/radio.mp3","minutes":1,"emails":[]}); F=f"{EY}/{f['id']}"; check("it takes its name",c.status==201 and f["name"]=="Friends FM",f); check("it hears it",wait(lambda: c.get(F)["seen_at"],40) and c.get(F)["what"]=="",c.get(F)); check("   without hiding who it is",any(a.startswith("OpenRegia-Eye/") for a in Radio.agents),Radio.agents)
g=c.post(EY,{"address":f"http://{HOST}:8080/demo"}); check("one made with OpenRegia, from its page",c.status==201 and g["name"]==c.get(S)["name"],g); check("   it hears it",wait(lambda: c.get(f"{EY}/{g['id']}")["seen_at"],60) and c.get(f"{EY}/{g['id']}")["what"]=="",c.get(f"{EY}/{g['id']}")); c.delete(f"{EY}/{g['id']}")
Tg.says.clear(); c.post(F+"/try",{}); check("a test message",c.status==200 and told("Friends FM",5),Tg.says); Tg.says.clear(); Radio.now="hush"; r=told("only silence",170); check("the hiss of an open line is silence",r and "Friends FM" in r,(r,c.get(F))); y=c.get(F); check("   the page says so",y["what"]=="there is only silence" and y["told"] and y["since"],y); Radio.now="tone"; check("the sound is back",told("heard again",90),c.get(F))

print("== the end")
c.delete(X); check("deleted: the program forgets everything",wait(lambda: "does not know this computer" in log(),240) and not os.path.exists("/tmp/eye140-a/eye.dat") and not os.path.exists("/tmp/eye140-a/settings.json"),(log()[-400:],os.listdir("/tmp/eye140-a"))); p.kill()
ch=c.headers.get("X-Change"); c.delete(F); ch=c.headers.get("X-Change"); c.post(f"/api/changes/{ch}/undo",{"force":False}); check("deleting can be undone",c.status==200 and any(z["id"]==f["id"] for z in c.get(EY)),c.status)
clean(); c.put("/api/system/telegram",{"token":""}); c.put("/api/settings",{"smtp_host":"","smtp_password":"","base_url":old.get("base_url","")}); ct.stop(); done()
