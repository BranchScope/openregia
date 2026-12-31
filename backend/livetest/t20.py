"""Bots for Telegram and Discord: this test takes the place of their program, and checks everything OpenRegia does for it."""
from lib import *; import re
c=admin(); S="/api/stations/demo"; TOKEN=open("/bots/token").read().strip(); H={"X-Bots-Token":TOKEN}
def sync(**a): r=c2.post("/api/bots/sync",{"accounts":a},headers=H); return {x["kind"]:x for x in r["accounts"]}
c2=C(); HASH="0123456789abcdef0123456789abcdef"; BOT="1234567890:AAExampleExampleExampleExampleExample"
print("== who may ask"); c2.post("/api/bots/sync",{"accounts":{}}); check("not without the secret",c2.status==403,c2.status)
c2.post("/api/bots/sync",{"accounts":{}},headers={"X-Bots-Token":"x"}); check("nor with a wrong one",c2.status==403,c2.status)
check("off until the program shows up",c.get(S+"/bots-status")["running"] is False); check("nothing to do yet",sync()=={}); check("now it is on",c.get(S+"/bots-status")["running"] is True)

print("== setting up")
r=c.post(S+"/bots",{"kind":"telegram","token":BOT,"api_id":12345,"api_hash":"short"}); check("api_hash is checked",c.status==400,r)
b=c.post(S+"/bots",{"kind":"telegram","token":BOT,"api_id":12345,"api_hash":HASH}); check("telegram added",c.status in (200,201),b); T=str(b["id"])
check("secrets never come back",BOT not in json.dumps([b,c.get(S+"/bots")]) and HASH not in json.dumps(c.get(S+"/bots")))
d=c.post(S+"/bots",{"kind":"discord","token":"x"*40}); D=str(d["id"]); w=sync(); check("the program receives both",set(w)=={"telegram","discord"} and w["telegram"]["token"]==BOT and w["telegram"]["api_hash"]==HASH,w)
c.put(S+"/bots/"+T,{**c.get(S+"/bots/"+T)}); check("saving again keeps the secrets",sync()["telegram"]["token"]==BOT)
log=json.dumps(c.get("/api/audit?limit=100")); check("the activity log has none",BOT not in log and HASH not in log and "x"*40 not in log)

print("== the account signs in")
W=lambda **k: {"status":"waiting","name":"@demo_bot",**k}
sync(**{T:W(need="phone")}); s=c.get(S+"/bots/"+T); check("it asks for the number",s["state"]["need"]=="phone" and not s["signed_in"],s)
c.post(S+f"/bots/{T}/login",{"phone":"+1 (555) 010-0100"}); w=sync(**{T:W(need="phone")})["telegram"]["login"]; check("the number arrives clean",w["phone"]=="+15550100100",w)
check("the page waits",c.get(S+"/bots/"+T)["state"]["need"]=="wait"); w2=sync(**{T:W(need="code",login_seq=w["seq"])})["telegram"]["login"]; check("each step is handed over once",w2 is None,w2); check("then the code",c.get(S+"/bots/"+T)["state"]["need"]=="code")
c.post(S+f"/bots/{T}/login",{"code":"12 345"}); w=sync(**{T:W(need="code")})["telegram"]["login"]; check("code",w["code"]=="12345",w)
sync(**{T:W(need="code",login_seq=w["seq"],login_error="the_code_is_wrong")}); s=c.get(S+"/bots/"+T)["state"]; check("a wrong code is explained",s["error"]=="The code is wrong",s)
SESSION="S"*350; sync(**{T:W(session=SESSION)}); s=c.get(S+"/bots/"+T); check("signed in, and the session stays on the server",s["signed_in"] and SESSION not in json.dumps(s),s); check("the program gets it back",sync()["telegram"]["session"]==SESSION)

print("== calls")
cmd=lambda **k: c2.post("/api/bots/command",{"account":int(T),**k},headers=H)["text"]; G="-1001234567890"
check("/now",c.get("/api/public/demo/nowplaying")["now"]["title"] in cmd(command="now"),cmd(command="now")); check("/start explains the commands","/play" in cmd(command="start"))
t=cmd(command="play",place=G,title="Friends"); w=sync()["telegram"]["calls"]; x=c.get(S+"/calls"); check("a new place waits for a yes","isn't allowed here yet" in t and w==[] and len(x)==1 and x[0]["asked"] and not x[0]["is_enabled"],(t,w,x))
t=cmd(command="play",place=G,title="Friends"); check("asking twice doesn't help","isn't allowed here yet" in t and sync()["telegram"]["calls"]==[] and len(c.get(S+"/calls"))==1,t)
x=c.put(f"{S}/calls/{x[0]['id']}",{"is_enabled":True}); check("the yes",c.status==200 and x["is_enabled"] and not x["asked"],x); c.put(f"{S}/calls/{x['id']}",{"is_enabled":False})
for i in range(23): cmd(command="play",place=str(-1009000000000-i),title=f"Stranger {i}")
x=c.get(S+"/calls"); check("strangers can't fill the list",sum(1 for k in x if k["asked"])==20 and len(x)==21,len(x)); [c.delete(f"{S}/calls/{k['id']}") for k in x if k["asked"]]
c.put(f"{S}/bots/{T}",{"open":True}); t=cmd(command="play",place="-1008000000000",title="Open"); x=[k for k in c.get(S+"/calls") if k["title"]=="Open"]; check("open to everyone, if one wants","is coming" in t and x and x[0]["is_enabled"],t); c.delete(f"{S}/calls/{x[0]['id']}"); r=c.put(f"{S}/bots/{T}",{"open":False}); check("the secrets survive that",c.status==200 and sync()["telegram"]["token"]==BOT,r)
check("/play",cmd(command="play",place=G,title="Friends")=="Demo Radio is coming to the call."); w=sync()["telegram"]["calls"]; check("the call is there",len(w)==1 and w[0]["place"]==G and not w[0]["video"],w)
u=urllib.parse.urlparse(w[0]["fallback"]); check("the inside address leads to the station",u.hostname=="openregia" and u.path.startswith("/listen/demo/"),w)
q=urllib.parse.urlparse(w[0]["url"]).path; x=json.loads(subprocess.run(["ffprobe","-v","error","-show_streams","-of","json",f"http://{HOST}:8080{q}"],capture_output=True,text=True,timeout=40).stdout)["streams"][0]; check("the sound comes ready to be sent",x["codec_name"]=="opus" and x["sample_rate"]=="48000" and x["channels"]==2,x)
def sizes(url,sec): r=subprocess.run(["ffmpeg","-v","error","-t",str(sec),"-i",url,"-map","0:a","-c","copy","-f","framecrc","-"],capture_output=True,text=True,timeout=40).stdout.splitlines(); return [int(l.split(",")[4]) for l in r if l[:1] not in "#"]
z=sizes(f"http://{HOST}:8080{q}",4); check("at the most Opus can hold",len(z)>150 and set(z)=={1275},(len(z),set(z)))
y=C(); y.get(q.replace(TOKEN,"x"*64)); check("only with the secret",y.status==404,y.status)
K=str(w[0]["id"]); R={"status":"ready","name":"@demo_bot","user":"Radio","places":[{"id":G,"title":"Friends","kind":"group"}]}
sync(**{T:{**R,"calls":{K:{"status":"on_air","since":int(time.time())}}}}); x=c.get(S+"/calls")[0]; check("on air, seen in the panel",x["status"]=="on_air" and x["title"]=="Friends" and x["since"],x)
sync(**{T:{**R,"calls":{K:{"status":"error","error":"the_account_is_not_in_the_group"}}}}); x=c.get(S+"/calls")[0]; check("errors are explained","not in the group" in x["error"],x)
cmd(command="video",place=G); w=sync()["telegram"]["calls"][0]; check("/video turns the video on",w["video"] and "/api/bots/video/" in w["video_url"],w); p=urllib.parse.urlparse(w["video_url"]).path; v=b""
for _ in range(40):
    v=c2.get(p); 
    if c2.status==200: break
    time.sleep(1)
check("the video is there for the call",c2.status==200 and b"#EXTM3U" in v,c2.status); 
time.sleep(8); v=c2.get(p).decode(); n=int(re.search(r"SEQUENCE:(\d+)",v)[1])+v.count("#EXTINF")-4; f=c2.get(f"{p}?from={n}").decode(); check("the call can start from a fixed piece",f"SEQUENCE:{n}\n" in f and 3<=f.count("#EXTINF")<=6,f)
first=lambda k: float(subprocess.run(["ffprobe","-v","error","-live_start_index","0","-select_streams",k,"-show_entries","packet=pts_time","-read_intervals","%+#1","-of","csv=p=0",f"http://{HOST}:8080{p}?from={n}"],capture_output=True,text=True,timeout=40).stdout.split()[0].strip(","))
a=first("a:0"); time.sleep(3); b=first("v:0"); check("sound and picture start together",abs(a-b)<0.1,(a,b))
z=sizes(f"http://{HOST}:8080{p}?from={n}",4); check("the sound of the video is not encoded twice either",len(z)>150 and set(z)=={1275},(len(z),set(z)))
C().get("/hls/demo/video.m3u8"); y=C(); y.get("/hls/demo/video.m3u8"); check("but not for the public",y.status==404,y.status); y.get(p.replace(TOKEN,"x"*64)); check("nor without the secret",y.status==404,y.status)
check("somebody closes the call: we do not insist",cmd(command="closed",place=G)=="" and sync()["telegram"]["calls"]==[]); check("/stop",cmd(command="stop",place=G)!="")
r=c.post(S+"/calls",{"account_id":int(D),"place":"abc"}); check("a place must be chosen",c.status==400,r); r=c.post(S+"/calls",{"account_id":int(D),"place":"112233445566","title":"Lounge","video":True,"volume":80}); w=sync()["discord"]["calls"][0]; check("on Discord there is no video",w["video"] is False and w["volume"]==80,w)
x=json.loads(subprocess.run(["ffprobe","-v","error","-show_streams","-of","json",f"http://{HOST}:8080{urllib.parse.urlparse(w['url']).path}"],capture_output=True,text=True,timeout=40).stdout)["streams"][0]; check("Discord gets the sound as it leaves the station",x["codec_name"]=="pcm_s16le" and x["sample_rate"]=="44100" and x["channels"]==2,x)
c.post(S+"/calls",{"account_id":int(D),"place":"112233445566"}); check("the same place only once",c.status==400,c.status)
c.post(S+"/calls",{"account_id":999,"place":"1"}); check("not with the account of others",c.status>=400,c.status)

print("== cleaning up"); c.delete(S+f"/bots/{T}/login"); check("signed out",sync()["telegram"]["session"]=="")
c.delete(S+"/bots/"+T); c.delete(S+"/bots/"+D); check("the calls go with their bot",sync()=={} and c.get(S+"/calls")==[],c.get(S+"/calls")); done()
