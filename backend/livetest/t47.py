"""What came with 1.7.0, apart from the voice: messages with a voice, the vote for the next track, playlists with rules, mixes, jingle buttons, automations, shifts, alarms, the video of the shows."""
from lib import *
import base64, datetime, http.server, threading, queue, zoneinfo
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; T="/tmp/t47"; os.makedirs(T,exist_ok=True)
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def ff(*a,**k): return subprocess.run(["ffmpeg","-y","-v","error",*a],capture_output=True,timeout=120,**k)
def probe(f,what="duration"): return subprocess.run(["ffprobe","-v","error","-show_entries","format="+what,"-of","csv=p=0",f],capture_output=True,text=True).stdout.strip()
def streams(f): return subprocess.run(["ffprobe","-v","error","-show_entries","stream=codec_name,width,height","-of","csv=p=0",f],capture_output=True,text=True).stdout.split()
def upload(name,b,d="T47"):
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":"t47-"+"".join(x for x in name if x.isalnum()),"offset":0,"total":len(b),"name":name,"dir":d}),raw=b); 
    if c.status!=200: print("upload",name,c.status,r)
    return r
files=lambda d="T47": c.get(S+"/media?per_page=100&dir="+d)["files"]
for k in ("automations","shows","pads","webhooks"):
    for x in c.get(f"{S}/{k}"): c.delete(f"{S}/{k}/{x['id']}")
for x in c.get(S+"/playlists"):
    if x["name"].startswith("t47"): c.delete(f"{S}/playlists/{x['id']}")
for x in c.get(S+"/streamers"): c.delete(f"{S}/streamers/{x['id']}")
c.put(S,{"enable_streamers":True,"enable_public_page":True,"enable_messages":True,"enable_voice_messages":False,"enable_requests":True})
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])

print("== voice messages")
ff("-f","lavfi","-i","sine=440:d=3","-af","volume=0.05","-c:a","libopus",T+"/m.webm"); ff("-f","lavfi","-i","sine=440:d=80","-c:a","aac",T+"/long.mp4"); ff("-f","lavfi","-i","sine=440:d=0.2","-c:a","libopus",T+"/tiny.webm")
b=lambda n: open(f"{T}/{n}","rb").read(); v=C(); say=lambda f,n="Ada": v.req("POST",P+"/voice-message?"+urllib.parse.urlencode({"name":n}),raw=b(f) if isinstance(f,str) else f)
r=say("m.webm"); check("off to begin with",v.status==400 and v.get(P)["voice_messages"] is False,(v.status,r))
c.put(S,{"enable_voice_messages":True}); check("the page knows",v.get(P)["voice_messages"] is True)
r=say(b"this is not a sound at all"*50); check("what is not a sound",v.status==400,(v.status,r)); r=say("tiny.webm"); check("nothing in it",v.status==400,(v.status,r))
n0=len(c.get(S+"/messages")["rows"]); r=say("m.webm"); check("sent",v.status==200,(v.status,r)); l=c.get(S+"/messages")["rows"]; m=l[0]; check("in the studio",len(l)==n0+1 and m["name"]=="Ada" and 2.5<m["length"]<3.6 and not m["is_read"],m)
w=c.get(f"{S}/messages/{m['id']}/audio"); open(T+"/got.mp3","wb").write(w if isinstance(w,bytes) else b""); s=ff("-i",T+"/got.mp3","-af","volumedetect","-f","null","-"); s=subprocess.run(["ffmpeg","-hide_banner","-i",T+"/got.mp3","-af","volumedetect","-f","null","-"],capture_output=True,text=True).stderr; vol=float(s.split("mean_volume:")[1].split()[0]); check("always the same format, loud enough",streams(T+"/got.mp3")==["mp3"] and vol>-24,(streams(T+"/got.mp3"),vol))
v.get(f"{S}/messages/{m['id']}/audio"); check("only for the studio",v.status in (401,403),v.status)
time.sleep(1); g=C(); g.req("POST",P+"/voice-message",raw=b("long.mp4")); r=c.get(S+"/messages")["rows"][0]; check("no longer than a minute",g.status==200 and 59<r["length"]<63,(g.status,r["length"]))
r=c.post(f"{S}/messages/{m['id']}/air?when=now"); check("on air",c.status==200,(c.status,r)); seen=lambda: next((h for h in c.get(S+"/reports/timeline?jingles=1").get("rows",[]) if "Ada" in h["title"]),None); check("and in the history of the studio",wait(seen,25),[h["title"] for h in c.get(S+"/reports/timeline?jingles=1").get("rows",[])[:5]]); check("not on the public one",not any("Ada" in h["title"] for h in v.get(P)["nowplaying"]["history"])); check("it says it was aired",wait(lambda: next(x for x in c.get(S+"/messages")["rows"] if x["id"]==m["id"])["aired_at"],10))
codes=[]
for _ in range(8): say("m.webm"); codes.append(v.status)
check("not too many from the same person",429 in codes,codes)
c.delete(f"{S}/messages/{m['id']}"); c.get(f"{S}/messages/{m['id']}/audio"); check("deleted with its file",c.status==404,c.status)

print("== tracks with a beat")
import wave, struct, math
def beat(bpm,sec,root,name,artist,genre,year):
    sr=22050; n=int(sr*sec); per=60/bpm; x=[0.0]*n
    chord=[root*k for k in (1,1.1892,1.4983)] # a minor chord
    for i in range(0,n,1): x[i]=0.05*sum(math.sin(2*math.pi*f*i/sr) for f in chord)
    k=0
    while k*per<sec-0.3:
        a=int(k*per*sr)
        for j in range(int(.12*sr)): x[a+j]+=0.8*math.exp(-j/(0.03*sr))*math.sin(2*math.pi*(55+90*math.exp(-j/(0.012*sr)))*j/sr)
        k+=1
    w=wave.open(f"{T}/{name}.wav","wb"); w.setnchannels(1); w.setsampwidth(2); w.setframerate(sr); w.writeframes(b"".join(struct.pack("<h",int(max(-1,min(1,s))*32000)) for s in x)); w.close()
    ff("-i",f"{T}/{name}.wav","-metadata","title="+name,"-metadata","artist="+artist,"-metadata","genre="+genre,"-metadata",f"date={year}","-ar","44100","-b:a","128k",f"{T}/{name}.mp3"); upload(name+".mp3",b(name+".mp3"))
TR=[("Beat one",124,220.0,"Alfa","House",2001),("Beat two",125,220.0,"Beta","House",2012),("Beat three",123,329.63,"Gamma","House",2020),("Slow song",84,261.63,"Delta","Ballad",2015)]
for n,bpm,root,a,g_,y in TR: beat(bpm,75,root,n,a,g_,y)
F=wait(lambda: len(files())==4 and all(x["length"]>70 for x in files()) and files(),60); check("uploaded",F,files())
ID={x["title"]:x["id"] for x in F or []}

print("== playlists with rules")
R=lambda **k: c.post(S+"/playlists/rules",k)
r=R(rules=[{"field":"genre","op":"is","value":"house"}]); check("by genre, however it is written",c.status==200 and r["count"]==3 and len(r["some"])>0,r)
r=R(rules=[{"field":"genre","op":"is","value":"house"},{"field":"year","op":"at_least","value":"2010"}]); check("two rules",r.get("count")==2,r)
r=R(any=True,rules=[{"field":"title","op":"contains","value":"slow"},{"field":"year","op":"at_most","value":"2005"},]); check("one of the two",r.get("count")>=2,r)
r=R(rules=[{"field":"title","op":"contains","value":"100%_"}]); check("signs are signs",r.get("count")==0,r)
r=R(rules=[{"field":"title","op":"contains","value":"' OR 1=1 --"}]); check("nor is it a way in",r.get("count")==0,(c.status,r))
R(rules=[{"field":"password","op":"is","value":"x"}]); check("unknown field",c.status==400); R(rules=[]); check("no rules",c.status==400)
for f in ("plays","likes","played","added","minutes","bpm","has_video","folder","label","album","artist"):
    r=R(rules=[{"field":f,"op":"yes" if f=="has_video" else "contains" if f in("folder","label","album","artist") else "at_most","value":"3"}],limit=5,sort="liked"); check("  "+f,c.status==200 and "count" in r,(c.status,r))
sm={"enabled":True,"any":False,"rules":[{"field":"genre","op":"is","value":"House"},{"field":"folder","op":"contains","value":"T47"}],"limit":0,"sort":"newest"}
p=c.post(S+"/playlists",{"name":"t47 rules","smart":sm,"is_enabled":False}); check("a playlist",c.status==201,(c.status,p)); pid=p["id"]
songs=lambda: {x["title"]:x for x in c.get(f"{S}/playlists/{pid}/songs")}
check("it fills by itself",wait(lambda: set(songs())=={"Beat one","Beat two","Beat three"},15) and all(x["from_rules"] for x in songs().values()),songs())
c.post(f"{S}/playlists/{pid}/songs",{"ids":[ID["Slow song"]]}); c.put(f"{S}/playlists/{pid}",{**c.get(f"{S}/playlists/{pid}"),"smart":{**sm,"rules":sm["rules"]+[{"field":"year","op":"at_least","value":"2010"}]}}); check("the rules change, what was added by hand stays",wait(lambda: set(songs())=={"Beat two","Beat three","Slow song"},15),songs())
c.put(f"{S}/playlists/{pid}",{**c.get(f"{S}/playlists/{pid}"),"smart":{**sm,"enabled":False}}); check("without rules only that one is left",wait(lambda: set(songs())=={"Slow song"},15),songs())

print("== mixes")
c.put(f"{S}/playlists/{pid}",{**c.get(f"{S}/playlists/{pid}"),"smart":sm,"mix":True,"is_enabled":True,"weight":25}); c.post(f"{S}/playlists/{pid}/songs/remove",{"ids":[songs()['Slow song']['id']]})
others=[x for x in c.get(S+"/playlists") if x["id"]!=pid and x["is_enabled"]]
for x in others: c.put(f"{S}/playlists/{x['id']}",{"is_enabled":False})
q=lambda: wait(lambda: len(songs())==3 and all(x["bpm"]>0 for x in songs().values()) and songs(),120,2); s=q(); check("the beat is measured",s and all(abs(s[n]["bpm"]-b_)<0.3 for n,b_,*_ in TR[:3]),{k:(x["bpm"],x["key"]) for k,x in songs().items()}); print("  ",{k:(x["bpm"],x["key"]) for k,x in songs().items()})
c.put(S,{"broadcast":{**c.get(S)["broadcast"],"crossfade_type":"normal","crossfade_seconds":4,"duplicate_window":0}}); time.sleep(2)
def rows():
    r=c.get(S+"/queue"); return (r.get("items") if isinstance(r,dict) else r) or []
c.post(S+"/skip"); time.sleep(4); c.post(S+"/skip"); check("they are on air",wait(lambda: c.get(S+"/overview")["nowplaying"]["now"]["title"].startswith("Beat"),40),c.get(S+"/overview")["nowplaying"]["now"])
check("the next one goes with it",wait(lambda: any("BPM" in " ".join(x.get("log") or []) for x in rows()),20),[(x["title"],x.get("log")) for x in rows()])

print("== the vote for the next track")
c.put(S,{"next_vote":{"enabled":True,"playlist_id":pid,"every":1,"choices":9,"chat":True,"video":True}}); r=c.get(S)["next_vote"]; check("saved, within reason",r["choices"]==4 and r["every"]==1,r); check("the page knows",v.get(P)["next_vote"] is True,v.get(P).get("next_vote"))
for x in others[:1]: c.put(f"{S}/playlists/{x['id']}",{"is_enabled":True})
ev=[]
def follow():
    k=http.client.HTTPConnection(HOST,8080,timeout=200); k.request("GET",P+"/events"); r=k.getresponse(); e=""
    try:
        for x in r:
            x=x.decode().strip()
            if x.startswith("event:"): e=x[6:].strip()
            elif x.startswith("data:") and e=="next-vote": ev.append(json.loads(x[5:]))
    except Exception: pass
threading.Thread(target=follow,daemon=True).start()
c.put(S,{"next_vote":{"enabled":True,"playlist_id":0,"every":1,"choices":3,"chat":True,"video":True}})
long_=max((m for d in ("","Demo","T47") for m in files(d) if m["length"]>70),key=lambda m:m["length"]); c.post(f"{S}/queue",{"media_id":long_["id"],"when":"now"}) 
B=wait(lambda: v.get(P+"/next-vote"),90); 
if not B: c.post(S+"/skip"); B=wait(lambda: v.get(P+"/next-vote"),90)
check("a vote opens",B and len(B["choices"])>=2 and B["open"] and B["winner"]==-1,B)
if B:
    want=len(B["choices"])-1; r=v.post(P+"/next-vote",{"id":B["id"],"choice":0}); check("voted",v.status==200 and r["choices"][0]["votes"]==1,(v.status,r))
    r=v.post(P+"/next-vote",{"id":B["id"],"choice":want}); check("changing one's mind is not a second vote",r["total"]==1 and r["choices"][want]["votes"]==1,r)
    v.post(P+"/next-vote",{"id":B["id"],"choice":77}); check("only what is there",v.status==400,v.status); v.post(P+"/next-vote",{"id":"other","choice":0}); check("nor in another vote",v.status==400,v.status)
    check("everybody sees it change",wait(lambda: any(e and e["total"]==1 for e in ev),8),ev[-2:])
    title=B["choices"][want]["title"]; left=(datetime.datetime.fromisoformat(B["ends"])-datetime.datetime.now(datetime.timezone.utc)).total_seconds(); print("   it closes in",round(left),"s")
    end=wait(lambda: next((e for e in ev if e and not e["open"]),None),left+15); check("the winner",end and end["winner"]==want,end)
    check("it is next",wait(lambda: rows() and [x for x in rows() if x["title"]==title and any(l.endswith(": 1") and "_" not in l for l in x.get("log") or [])],12),[(x["title"],x.get("log")) for x in rows()])
    check("and it plays",wait(lambda: c.get(S+"/overview")["nowplaying"]["now"]["title"]==title,40),c.get(S+"/overview")["nowplaying"]["now"]["title"])
c.put(S,{"next_vote":{"enabled":False}}); check("off: no vote",wait(lambda: not v.get(P+"/next-vote"),6))

print("== jingle buttons")
r=c.post(S+"/pads",{"media_id":ID["Beat one"],"label":"Horn","color":"#e4572e","mode":"once"}); check("added",c.status==201,(c.status,r)); l=c.get(S+"/studio/pads"); check("ready to play",len(l)==1 and l[0]["label"]=="Horn" and l[0]["length"]>70,l)
r=v.post(P+"/studio/pads",{"user":"t47dj","password":"wrong"}); check("a DJ needs the password",v.status==403,(v.status,r)); d=c.post(S+"/streamers",{"username":"t47dj","password":"secret999","display_name":"Dj","is_active":True}); l=v.post(P+"/studio/pads",{"user":"t47dj","password":"secret999"}); c.delete(f"{S}/streamers/{d['id']}"); check("the DJ has them too",v.status==200 and len(l)==1,(v.status,l))
w=v.get(l[0]["audio"]); check("its sound, with a signed address",v.status==200 and len(w)>100000,(v.status,l[0]["audio"])); v.get(l[0]["audio"][:-3]+"abc"); check("not with another signature",v.status==404,v.status)
c.post(S+"/pads",{"media_id":999999,"label":"x"}); check("a track that is not there",c.status==400,c.status)

print("== automations")
got=[]
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s): got.append((s.path,dict(s.headers),s.rfile.read(int(s.headers.get("Content-Length") or 0)))); s.send_response(201 if s.path=="/one" else 200); s.end_headers()
    do_GET=do_POST
    def log_message(s,*a): pass
for port in (9101,9147): threading.Thread(target=http.server.ThreadingHTTPServer(("",port),H).serve_forever,daemon=True).start()
hook=c.post(S+"/webhooks",{"name":"t47","type":"generic","is_enabled":True,"triggers":[],"config":{"url":"http://openregia-ci-tool:9147/hook"}}); check("an integration",c.status==201,hook)
pod=c.post(S+"/podcasts",{"title":"t47 replays","source":"manual"}); check("a podcast",c.status in (200,201),pod)
A=lambda **k: c.post(S+"/automations",{"name":"t47",**k})
for why,x in {"no name":{"name":" ","when":"clock","then":[{"do":"wait","wait":1}]},"unknown moment":{"when":"x","then":[{"do":"wait","wait":1}]},"nothing to do":{"when":"clock","then":[]},"unknown thing":{"when":"clock","then":[{"do":"rm"}]},"of another station":{"when":"clock","then":[{"do":"integration","id":99999}]},"a podcast without a recording":{"when":"clock","then":[{"do":"podcast","id":pod["id"]}]},"no text":{"when":"clock","then":[{"do":"telegram"}]},"25 o'clock":{"when":"clock","clock":2500,"then":[{"do":"wait","wait":1}]}}.items(): A(**x); check("refused: "+why,c.status==400,c.status)
r=A(when="request",then=[{"do":"integration","id":hook["id"]},{"do":"playlist_off","id":pid},{"do":"wait","wait":1},{"do":"playlist_on","id":pid}]); check("saved",c.status==201,(c.status,r)); aid=r["id"]
r=c.post(f"{S}/automations/{aid}/run"); check("tried by hand",c.status==200 and got and got[-1][0]=="/hook",(c.status,r,got[-1:])); check("what it turned off is on again",next(x for x in c.get(S+"/playlists") if x["id"]==pid)["is_enabled"])
r=c.get(S+"/automations")[0]; check("it says when it ran",r["last_run"] and not r["last_error"],r)
now=datetime.datetime.now(zoneinfo.ZoneInfo(c.get(S)["timezone"]))+datetime.timedelta(minutes=1); n=len(got); k=A(when="clock",clock=now.hour*100+now.minute,then=[{"do":"integration","id":hook["id"]}]); check("by the clock",wait(lambda: len(got)>n,130),len(got)); c.delete(f"{S}/automations/{k['id']}")
c.delete(f"{S}/webhooks/{hook['id']}"); r=c.post(f"{S}/automations/{aid}/run"); check("what it needed is gone: it says so",c.status==400 and c.get(S+"/automations")[0]["last_error"],r); check("and the rest was done",next(x for x in c.get(S+"/playlists") if x["id"]==pid)["is_enabled"]); c.delete(f"{S}/automations/{aid}")

print("== a live show: its video, and what happens after")
djs=[c.post(S+"/streamers",{"username":f"t47{n}","password":"secret999","display_name":n.capitalize(),"is_active":True}) for n in ("ada","bea","cleo")]; check("DJs",all(x.get("id") for x in djs) and djs[0]["remind_minutes"]==60,djs)
c.put(S,{"broadcast":{**c.get(S)["broadcast"],"record_streams":True}}); r=c.put(S+"/video",{"keep_shows":True,"show_quality":"999"}); check("the video of the shows",r["keep_shows"] and r["show_quality"]=="720",r); c.put(S+"/video",{"show_quality":"480"})
r=A(when="recording",then=[{"do":"podcast","id":pod["id"]}]); check("an automation for the recordings",c.status==201,r)
def live(sec,who="ada"): return subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=440:d={sec}","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://t47{who}:secret999@{HOST}:8000/demo"],capture_output=True,text=True)
x=live(45); check("live",x.returncode==0,x.stderr[-300:]); L=wait(lambda: next((y for y in c.get(S+"/broadcasts?limit=5")["rows"] if y["recording_path"] and y["video_path"]),None),60); check("the sound and the video are there",L and L["video_size"]>1e5,c.get(S+"/broadcasts?limit=2")["rows"])
if L:
    w=c.get(f"{S}/broadcasts/{L['id']}/video"); open(T+"/show.mp4","wb").write(w if isinstance(w,bytes) else b""); z=streams(T+"/show.mp4"); d=float(probe(T+"/show.mp4") or 0); print("  ",z,round(d),"s",round(len(w)/1e6,1),"MB"); check("a video of the right length",any("h264" in y for y in z) and any("aac" in y for y in z) and 38<d<62,(z,d))
    y=ff("-ss","20","-i",T+"/show.mp4","-t","5","-vn","-af","aresample=8000","-ac","1","-f","s16le","-").stdout; a=[abs(int.from_bytes(y[i:i+2],"little",signed=True)) for i in range(0,len(y)-1,2)]; check("with the show in it",len(a)>20000 and max(a)>1500,(len(a),max(a or [0]))); v.get(f"{S}/broadcasts/{L['id']}/video"); check("only for who runs the station",v.status in (401,403),v.status)
    check("the recording became an episode by itself",wait(lambda: c.get(f"{S}/podcasts/{pod['id']}/episodes"),20),c.get(S+"/automations"))
    c.delete(f"{S}/broadcasts/{L['id']}/video"); y=next(z for z in c.get(S+"/broadcasts?limit=5")["rows"] if z["id"]==L["id"]); check("the video alone can go",not y["video_path"] and y["recording_path"],y)
c.put(S+"/video",{"keep_shows":False})

print("== shifts")
tz=zoneinfo.ZoneInfo(c.get(S)["timezone"]); now=datetime.datetime.now(tz); a=(now+datetime.timedelta(days=2)).replace(hour=21,minute=0,second=0,microsecond=0)
c.put(f"{S}/streamers/{djs[0]['id']}",{"enforce_schedule":True,"schedule":[{"start_time":2100,"end_time":2300,"days":[a.isoweekday()]},{"start_time":(now-datetime.timedelta(minutes=5)).hour*100+(now-datetime.timedelta(minutes=5)).minute,"end_time":(now+datetime.timedelta(hours=1)).hour*100+(now+datetime.timedelta(hours=1)).minute,"days":[]}]})
c.put(f"{S}/streamers/{djs[1]['id']}",{"enforce_schedule":True,"schedule":[]})
me=lambda who,what="",**k: v.post(P+"/studio/shifts"+(what and "/"+what),{"user":"t47"+who,"password":"secret999",**k})
v.post(P+"/studio/shifts",{"user":"t47ada","password":"wrong"}); check("only with the password",v.status==403,v.status)
r=me("ada"); check("mine",v.status==200 and r["name"]=="Ada" and any(datetime.datetime.fromisoformat(t["start"])==a for t in r["turns"]),(v.status,r)); at=next(t["start"] for t in r["turns"] if datetime.datetime.fromisoformat(t["start"])==a)
r=me("ada","ask",start=at,note="Away"); t=next(x for x in r["turns"] if x["start"]==at); check("looking for somebody",t["asking"] and t["note"]=="Away",r); r=me("ada","ask",start=at); check("once is enough",v.status==400,(v.status,r))
r=me("bea"); check("the others see it",[x["asking"] for x in r["open"]]==[t["asking"]],r); check("and who runs the station",any(x["asking"]==t["asking"] for x in c.get(S+"/shifts")))
r=me("bea","take",id=t["asking"]); check("taken",any(x["start"]==at and x["for"]=="Ada" for x in r["turns"]) and not r["open"],r); me("cleo","take",id=t["asking"]); check("too late for a third one",v.status==400,v.status); check("no longer mine",not any(x["start"]==at for x in me("ada")["turns"]))
i=v.get(me("bea")["calendar"]); i=i.decode() if isinstance(i,bytes) else str(i); print("   ",i.count("VEVENT")//2,"events"); check("in the calendar of the phone",i.startswith("BEGIN:VCALENDAR\r\n") and a.astimezone(datetime.timezone.utc).strftime("DTSTART:%Y%m%dT%H%M%SZ") in i and "Ada" in i and all(len(x.encode())<=75 for x in i.split("\r\n")),i[:600])
cal=me("ada")["calendar"]; v.get(cal.replace(cal[-10:-4],"000000")); check("not with a wrong key",v.status==404,v.status); c.put(f"{S}/streamers/{djs[0]['id']}",{"password":"secret999b"}); v.get(cal); check("nor with the one of the old password",v.status==404,v.status); c.put(f"{S}/streamers/{djs[0]['id']}",{"password":"secret999"})
days=(a+datetime.timedelta(days=1)).astimezone(datetime.timezone.utc); r=c.get(f"{S}/calendar?from={now.date()}&to={days.date()}"); r=r if isinstance(r,list) else r.get("items",[]); check("the program shows who will really be there",any(x["kind"]=="streamer" and x["title"]=="Bea" for x in r),[x for x in r if x["kind"]=="streamer"])
mine=next(x for x in me("ada")["turns"] if datetime.datetime.fromisoformat(x["start"])<now+datetime.timedelta(minutes=1)) if any(datetime.datetime.fromisoformat(x["start"])<now+datetime.timedelta(minutes=1) for x in me("ada")["turns"]) else None
check("the shift in progress is there",mine,me("ada")["turns"][:2]); x=live(3,"bea"); check("somebody without a shift can't go live",x.returncode!=0,x.returncode); x=live(3,"ada"); check("the one with the shift can",x.returncode==0,x.stderr[-200:])
r=me("ada","ask",start=at); check("a shift already given away can't be asked again",v.status==400,(v.status,r))

print("== alarms")
now=datetime.datetime.now(datetime.timezone.utc); soon=now+datetime.timedelta(minutes=1); PUB=b"\x04"+os.urandom(64)
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives import serialization
PUB=ec.generate_private_key(ec.SECP256R1()).public_key().public_bytes(serialization.Encoding.X962,serialization.PublicFormat.UncompressedPoint); b64=lambda x: base64.urlsafe_b64encode(x).decode().rstrip("=")
sub={"endpoint":"http://openregia-ci-tool:9101/one","keys":{"p256dh":b64(PUB),"auth":b64(os.urandom(16))}}; al=lambda **k: v.post(P+"/alarms",{**sub,**k})
check("none at first",al()==[]); r=al(set={"clock":700,"days":[1,2,3,3,9],"timezone":"Europe/Rome"}); check("set",v.status==200 and len(r)==1 and r[0]["days"]==[1,2,3] and datetime.datetime.fromisoformat(r[0]["next"]).astimezone(zoneinfo.ZoneInfo("Europe/Rome")).hour==7,(v.status,r))
al(set={"clock":2561,"days":[],"timezone":"UTC"}); check("not at 25:61",v.status==400,v.status); al(set={"clock":700,"days":[],"timezone":"Mars/Base"}); check("nor on Mars",v.status==400,v.status); v.post(P+"/alarms",{**sub,"endpoint":"https://collector.example.test/x"}); check("only to the services of the browsers",v.status==400,v.status)
got.clear(); r=al(set={"clock":soon.hour*100+soon.minute,"days":[],"timezone":"UTC"}); check("it rings",wait(lambda: any(p_=="/one" for p_,_,_ in got),130),(v.status,r)); check("once, and it is gone",wait(lambda: len(al())==1,5) and sum(p_=="/one" for p_,_,_ in got)==1,(al(),len(got)))
r=al(delete=al()[0]["id"]); check("deleted",r==[],r)
for _ in range(7): r=al(set={"clock":700,"days":[],"timezone":"UTC"})
check("five at most",v.status==400 and len(al())==5,(v.status,r))
for x in al(): al(delete=x["id"])

print("== cleaning up")
for x in c.get(S+"/automations"): c.delete(f"{S}/automations/{x['id']}")
for x in others: c.put(f"{S}/playlists/{x['id']}",{"is_enabled":True})
c.put(S,{"broadcast":{**c.get(S)["broadcast"],"duplicate_window":120}}); c.delete(f"{S}/playlists/{pid}"); c.delete(f"{S}/podcasts/{pod['id']}")
for x in c.get(S+"/pads"): c.delete(f"{S}/pads/{x['id']}")
done()
