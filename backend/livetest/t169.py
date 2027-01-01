"""The file to ask for help: a station full of secrets that can be recognized, and none of them in the file."""
from lib import *
import uuid
c=admin(); H="/api/system/help"; n=0; secrets=[]; old=c.get("/api/settings"); sql=Pg()
def x(kind="word"):
    """Something that nobody else would have written."""
    global n; n+=1; w=f"qzvk{n}x"; secrets.append(w); return {"word":w,"mail":f"{w}@example.com","host":f"{w}.example.com","url":f"https://{w}.example.com/{w}?key={w}","name":f"Zelda {w.capitalize()}"}[kind]
def plain(s): secrets.append(s); return s # made of words that OpenRegia uses too: being strange does not save it
for s in ("t169","t169b"): c.delete(f"/api/stations/{s}?files=1&confirm={s}")
print("== a station with everything")
ip="203.0.113.77"; secrets+=[ip,"203.0.113","198.51.100"]
for (i,) in sql("SELECT id FROM users WHERE email LIKE 'qzvk%'"): c.delete(f"/api/users/{i}")
name=plain("Silence Connection"); r=c.post("/api/stations",{"name":name,"short_name":"t169"}); I=r["id"]; S=f"/api/stations/{I}"; secrets.append(r["short_name"])
c.put(S,{"description":x("name"),"url":x("url"),"genre":x()},want=200); b=c.get(S)["broadcast"]; b.update(live_message=x(),stereotool_key=x()); c.put(S,{"broadcast":b,"access":{"banned_ips":[ip],"token_key":x()}})
c.put("/api/settings",{"instance_name":plain("Database Timeout"),"base_url":"https://"+x("host"),"spare_domain":x("host"),"smtp_host":x("host"),"smtp_user":x("mail"),"smtp_password":x(),"smtp_from":x("mail"),"turn_url":"turn:"+x("host"),"turn_user":x(),"turn_password":x(),"custom_css":"/* "+x()+" */"},want=200)
u=c.post("/api/users",{"email":x("mail"),"name":plain("Request Failed"),"password":"a long password "+x()}); dj=c.post(S+"/streamers",{"username":x(),"password":"secret "+x(),"display_name":plain("Server Error"),"comments":x(),"is_active":True})
for w in ({"type":"discord","name":x(),"config":{"url":x("url")},"events":["live_connect","song"],"is_enabled":True},{"type":"generic","name":plain("Live Connect"),"config":{"url":x("url"),"secret":x()},"events":["song"],"is_enabled":True}): c.post(S+"/webhooks",w)
c.post(S+"/mounts",{"name":x(),"display_name":x(),"format":"mp3","bitrate":96}); st=c.post("/api/storage",{"type":"backup","name":x(),"adapter":"s3","s3_endpoint":x("url"),"s3_region":"us-east-1","s3_bucket":x(),"s3_access_key":x(),"secret_key":x()})
c.put(S+"/home",{"is_enabled":True,"address":x("host"),"user":x(),"password":x(),"topic":"openregia/"+x()}); c.post(S+"/keys",{"do":"mic","name":x()}); c.post("/api/me/api-keys",{"comment":x()})
song=subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","sine=400:d=40","-metadata","title="+plain("The Engine Never Stopped"),"-metadata","artist="+plain("Running Storage"),"-metadata","album="+x(),"-b:a","96k","-f","mp3","-"],capture_output=True).stdout
up=lambda nm,f: c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(f),"name":nm,"dir":x()}),raw=f).get("media"); m=up(x()+".mp3",song); up(x()+".mp3",b"ID3"+os.urandom(4000)); p=c.post(S+"/playlists",{"name":plain("Emergency Backup")})["id"]; c.post(S+f"/playlists/{p}/songs",{"ids":[m["id"]]})
time.sleep(12); print("== and its logs")
g=C(); g.post("/api/auth/login",{"email":x("mail"),"password":x()}); subprocess.run(["timeout","4","ffmpeg","-v","error","-re","-f","lavfi","-i","sine=300","-c:a","libmp3lame","-f","mp3",f"icecast://{x()}:{x()}@{HOST}:8000/{r['short_name']}"],capture_output=True)
c.post(f"/api/storage/{st.get('id')}/test"); c.post("/api/settings/test-email",{"to":x("mail")}); c.post(S+"/skip"); time.sleep(8); print("    ",len(secrets),"secrets")
t=time.time(); f=c.get(H); txt=f["text"]; print(f"     {len(txt)} letters in {time.time()-t:.1f} s"); low=txt.lower()
found=[s for s in dict.fromkeys(secrets) if s.lower() in low]; check("none of them is in the file",not found,[(s,txt[max(0,low.index(s.lower())-80):low.index(s.lower())+60]) for s in found])
import re; bare=re.sub(r"Linux [\d.]+","",txt); check("no address of any kind",not re.search(r"\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b|[\w.-]+@[\w-]+\.\w+|://",bare),re.findall(r".{30}(?:\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b|[\w.-]+@[\w-]+\.\w+|://).{20}",txt)[:3]); check("no path",not re.search(r"/(var|home|app|tmp|keys)/",txt))
for s in ("== Versions ==","Liquidsoap","PostgreSQL: 17","smtp_password: (set)","== Station 1 ==","crossfade","What went wrong","[hidden]","Processors:"): check("it has: "+s,s in txt)
logs=c.get("/api/system/logs")["text"]; check("the real log has some of them: the test means something",sum(s.lower() in logs.lower() for s in secrets)>=3,sum(s.lower() in logs.lower() for s in secrets))
words=len(re.findall(r"\w+",txt)); print(f"     {txt.count('[hidden]')} hidden in {words} words"); open("/tmp/t169.txt","w").write(txt)
print("== who can see it"); a=C(); a.get(H); check("nobody from outside",a.status==401,a.status)
v=C(); mail=secrets and [s for s in sql(f"SELECT email FROM users WHERE id={u['id']}")][0][0]; c.put(f"/api/users/{u['id']}",{"password":"a long password t169"}); v.post("/api/auth/login",{"email":mail,"password":"a long password t169"}); v.get(H); check("nor who is not an administrator",v.status==403,v.status)
for z in range(22): c.get(H)
check("not too many times",c.status==429,c.status)
c.put("/api/settings",{k:old[k] for k in ("instance_name","base_url","smtp_host","smtp_user","smtp_from","turn_url","turn_user","custom_css") if k in old}); c.put("/api/settings",{"smtp_password":"","turn_password":""}); c.delete(f"/api/stations/t169?files=1&confirm=t169"); c.delete(S+"?files=1&confirm="+r["short_name"]); c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/storage/{st.get('id')}"); done(); sys.exit(failed)
