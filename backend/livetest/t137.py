"""t137.py: the settings of a station in a file. A full station is written down without any of its secrets, compared, changed, copied to another one, and put back with one undo."""
from lib import *
import re
c=admin(); S="/api/stations/demo"; RUN=str(int(time.time()))[-6:]
def take(text,to=S,who=None,**q): return (who or c).req("POST",to+"/file?"+urllib.parse.urlencode(q),raw=text.encode(),headers={"Content-Type":"application/yaml"})
def text(of=S,who=None): b=(who or c).get(of+"/file"); return b.decode() if isinstance(b,bytes) else b
def said(r): return [(x["part"],x["name"],x["how"]) for x in r["changes"]]
made=[]
def new(p,b): r=c.post(S+p,b); made.append((p,r.get("id"))); check("  made "+p[1:],c.status in (200,201),r); return r
was=c.get(S)
for p in ("/relays","/webhooks","/lives","/streamers","/playlists","/clocks","/shows","/automations","/announcements","/sftp-users","/bots"):
    for x in c.get(S+p) if isinstance(c.get(S+p),list) else []:
        if "T137" in json.dumps(x): c.delete(f"{S}{p}/{x['id']}")

# a station with everything that must stay private
K={k:f"zq{k}{RUN}wordSecret" for k in ("relayadmin","relaysource","bottoken","mailpass","stream","url","app","dj","sftp","phone","login","apihash","hookurl","pasted")}
new("/relays",{"display_name":"T137 Relay","type":"icecast","url":"http://203.0.113.9:8000/","admin_password":K["relayadmin"],"source_host":"203.0.113.10","source_port":8001,"source_password":K["relaysource"]})
new("/webhooks",{"name":"T137 Telegram","type":"telegram","triggers":["live_start"],"config":{"token":K["bottoken"],"chat_id":"-100137137","message":"T137"}})
new("/webhooks",{"name":"T137 Discord","type":"discord","triggers":["live_start"],"config":{"url":f"https://203.0.113.11/api/webhooks/1/{K['hookurl']}","message":"T137"}})
new("/lives",{"name":"T137 Live","platform":"custom","address":f"rtmp://203.0.113.12:1935/{K['app']}","key":K["stream"],"is_enabled":False})
dj=new("/streamers",{"username":"t137.dj","password":K["dj"],"display_name":"Ann T137","comments":"T137 her phone is 555 0137","schedule":[{"start_time":2100,"end_time":2230,"days":[5]}]})
p1=new("/playlists",{"name":"T137 Rock","schedule":[{"start_time":1800,"end_time":2000,"days":[1,2,3]}]}); p2=new("/playlists",{"name":"T137 Rock","weight":5}); g=new("/playlists",{"name":"T137 Lineup","source":"group","members":[{"playlist_id":p2["id"],"count":2},{"playlist_id":p1["id"],"count":1}]})
new("/playlists",{"name":"T137 Far","source":"remote","remote_type":"stream","remote_url":f"http://me:{K['url']}@203.0.113.13/live.mp3"}); c.post(f"{S}/playlists/{p1['id']}/folders",{"path":"T137 folder"})
k=new("/clocks",{"name":"T137 Morning","hours":[7,8,9,31],"slots":[{"at":0,"do":"playlist","playlist_id":p1["id"],"count":2},{"at":30,"do":"playlist","playlist_id":p2["id"]}]})
new("/shows",{"name":"T137 Show","playlists":[p1["id"]],"streamers":[dj["id"]],"hosts":["Ann"]}); new("/automations",{"name":"T137 Auto","when":"live_connect","then":[{"do":"playlist_off","id":p2["id"]}]})
new("/sftp-users",{"username":"t137sftp"+RUN,"password":K["sftp"]})
c.put(S+"/phone",{"is_enabled":False,"number":"T137","server":"203.0.113.14","transport":"udp","user":"t137","login":K["login"],"password":K["phone"]}); print("     phone",c.status)
c.put(S,{"description":f"T137 our admin wrote the key here: {K['stream']}","access":{"banned_ips":["203.0.113.77"],"banned_agents":["T137Bot"]},"broadcast":{"stereo_tool_key":"T137"+K["pasted"],"custom_top":"# "+K["pasted"]}}); check("  the station is full",c.status==200)
a=text(); open("/tmp/a.yaml","w").write(a); print(f"     {len(a)} bytes, {a.count(chr(10))} lines")
check("the file is a text with the name of the station",c.headers.get("Content-Type","").startswith("application/yaml") and 'filename="demo.yaml"' in c.headers.get("Content-Disposition",""),c.headers)
leak=[k for k,v in K.items() if v in a]; check("no key and no password is in it",leak==[],leak)
leak=[x for x in ("203.0.113.77","203.0.113.10","555 0137","-100137137","t137sftp","203.0.113.14","example.test","/var/openregia") if x in a]; check("no private address, no note about a person",leak==[],leak)
check("   what is missing says so","description: # " in a and "remote_url: # " in a,a[:900])
check("names and no numbers",re.search(r"- playlist: T137 Rock \(2\)\n\s+count: 2",a) and "djs:" in a and not re.search(r"\b(station_id|playlist_id|media_id)\b",a),a[a.find("T137 Lineup"):][:400])
check("times and days as people write them",'start_time: "21:00"' in a and "days: [fri]" in a and "mon: 7-9\n" in a and "tue: \"7\"" in a)
check("written twice, it is the same text",text()==a)
r=take(a); check("compared with itself nothing changes",c.status==200 and r["changes"]==[] and not r["applied"] and r["notes"]==[],r)

# a change, looked at and then made
b=a.replace("mon: 7-9","mon: 7-10").replace("weight: 5","weight: 9").replace('start_time: "21:00"','start_time: "20:30"').replace("banned_agents: [T137Bot]","banned_agents: [T137Bot, Other]").replace("history_items: ","history_items: 1").replace("- T137 folder","- T137 other")
b=b.replace("folders: [T137 folder]","folders: [T137 other]")
r=take(b); print("    ",said(r)); want={("general","","changed"),("access","","changed"),("playlists","T137 Rock","changed"),("playlists","T137 Rock (2)","changed"),("djs","t137.dj","changed"),("clocks","T137 Morning","changed")}
check("first it shows what would change",set(said(r))==want and not r["applied"],said(r)); f=next(x for x in r["changes"] if x["part"]=="clocks")["fields"]; check("   from what to what",f==[{"name":"hours.mon","from":"7-9","to":"7-10"}],f)
check("   and nothing was touched",text()==a and c.headers.get("X-Change") is None)
r=take(b,apply=1); ch=c.headers.get("X-Change"); check("then it changes it",r["applied"] and set(said(r))==want and take(b)["changes"]==[],r)
x=c.get(f"{S}/playlists/{p1['id']}"); check("   the folder too",[f["path"] for f in x["folders"]]==["T137 other"],x["folders"]); check("   the keys are still there",c.get(S+"/relays")[-1]["admin_password"]=="••••••••" and K["stream"] in c.get(S)["description"])
z=c.post(f"/api/changes/{ch}/undo",{"force":False}); check("one undo puts everything back",c.status==200 and text()==a,(c.status,z,ch)) 

# what the file says wrong
bad=a.replace("weight: 5","weight: lots").replace("- playlist: T137 Rock (2)","- playlist: Nobody").replace("  genre:","  gerne:")
r=take(bad); print("    ",[(n["line"],n["text"]) for n in r["notes"]]); check("mistakes are told one by one, with their line",len(r["notes"])>=3 and all(n["line"]>1 for n in r["notes"]) and not any(x["part"]=="playlists" for x in r["changes"]),r)
for t,why in (("{","broken"),("hello: 1","another file"),("openregia: 99","a newer one"),("","empty"),("openregia: 1\nplaylists: &a\n  - *a\n","a loop")):
    r=take(t); check("   "+why,c.status==400 or r["changes"]==[],(c.status,r))
r=take("openregia: 1\nplaylists:\n  - name: T137 Solo\n    weight: 7\n"); check("a piece of a file is enough, and it can be written by hand",said(r)==[("playlists","T137 Solo","added")],r)
r=take("openregia: 1\nclocks: []\n"); check("what is not in the file stays",r["changes"]==[],said(r)); r=take("openregia: 1\nclocks: []\nsponsors: []\n",remove=1); check("   unless somebody asks to take it away",("clocks","T137 Morning","removed") in said(r) and all(h=="removed" and p=="clocks" for p,_,h in said(r)),said(r))

# to another station
for s in c.get("/api/stations"):
    if s["short_name"]=="t137": c.delete(f"/api/stations/{s['id']}?confirm=t137&files=1")
n=c.post("/api/stations",{"name":"T137 Other","short_name":"t137"}); N=f"/api/stations/{n['id']}"
r=take(a,N); how={(p,x):h for p,x,h in said(r)}; print("    ",len(r["changes"]),"changes,",[(n["part"],n["name"],n["text"]) for n in r["notes"]])
check("another station gets the same things",all(how.get(k)=="added" for k in (("playlists","T137 Rock"),("playlists","T137 Rock (2)"),("playlists","T137 Lineup"),("djs","t137.dj"),("clocks","T137 Morning"),("shows","T137 Show"),("automations","T137 Auto"))),how)
t=[n["name"] for n in r["notes"]]; check("   and says what is missing: passwords, keys, tracks","t137.dj" in t and "T137 Telegram" in t and "T137 Live" in t and "T137 Rock (2)" in t,t)
r=take(a,N,apply=1,remove=1); st=c.get(N); check("   it is done, and it keeps its own name",r["applied"] and st["name"]=="T137 Other" and st["short_name"]=="t137" and "T137Bot" in st["access"]["banned_agents"],st["name"])
pl={p["name"]:p for p in c.get(N+"/playlists")}; l=pl["T137 Lineup"]; check("   the names lead to its own things",[m["playlist_id"] for m in l["members"]]==[pl["T137 Rock (2)"]["id"],pl["T137 Rock"]["id"]] and c.get(N+"/clocks")[-1]["slots"][0]["playlist_id"]==pl["T137 Rock"]["id"],l["members"])
d=c.get(N+"/streamers"); r=c.post("/api/public/t137/studio/pads",{"username":"t137.dj","password":""}); check("   nobody gets in as the DJ without a new password",c.status in (400,401,403) and [x["username"] for x in d].count("t137.dj")==1,(c.status,r))
r=take(a,N); left={(p,x) for p,x,h in said(r)}; check("   compared again, only what could not come is different",all(p in ("relays","integrations","live_videos","automations","playlists","studio_buttons","sponsors","branding") for p,_ in left),left)

# who may
rid=c.post("/api/roles",{"name":"T137 look","stations":[{"station_id":was["id"],"actions":["view"]}]})["id"]; r2=c.post("/api/roles",{"name":"T137 profile","stations":[{"station_id":was["id"],"actions":["view","profile"]}]})["id"]
def person(n,r): u=c.post("/api/users",{"name":n,"email":f"t137-{n}@example.test","password":"sample-T137-2027","role_ids":[r]}); v=C(); v.post("/api/auth/login",{"email":f"t137-{n}@example.test","password":"sample-T137-2027"}); return v,u["id"]
v,u1=person("eve",rid); text(who=v); check("who only looks cannot have the file",v.status==403); w,u2=person("pat",r2); r=take(b,who=w); check("who takes care of the profile changes only that",w.status==200 and {p for p,_,_ in said(r)}<={"general","access"} and any(n["part"]=="playlists" for n in r["notes"]),said(r))
text(who=C()); 
# everything as it was
for u in (u1,u2): c.delete(f"/api/users/{u}")
for r in (rid,r2): c.delete(f"/api/roles/{r}")
c.delete(f"{N}?confirm=t137&files=1"); c.delete(S+"/phone")
for p,i in reversed(made): c.delete(f"{S}{p}/{i}")
c.put(S,{"description":was["description"],"access":was["access"],"broadcast":{"stereo_tool_key":was["broadcast"]["stereo_tool_key"],"custom_top":was["broadcast"]["custom_top"]}})
check("the station is as it was","T137" not in text(),[l for l in text().split("\n") if "T137" in l])
done()
