"""The same questions to two versions: what one answers, the other has to answer too. Whoever writes a program for the API must not
notice that the server is another one.
    same.py fill          a bit of everything, in a new installation
    same.py ask FILE      asks everything and writes the answers down
    same.py compare A B   what differs"""
from lib import *
import re, uuid
ME="openregia-ci-tool"
P,S="/api/public/demo","/api/stations/demo"
ROUTES=os.path.join(os.path.dirname(os.path.abspath(__file__)),".work","routes.json")
WRONG=987654 # nobody has this number

def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
    return f()
def sound(path,secs,hz,**tags):
    subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency={hz}:duration={secs}",*sum((["-metadata",f"{k}={v}"] for k,v in tags.items()),[]),path],check=True)
    return open(path,"rb").read()
def picture(w,h,color="teal"):
    subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"color=c={color}:s={w}x{h}","-frames:v","1","/tmp/p.png"],check=True); return open("/tmp/p.png","rb").read()

# One of each. {m}, {p}… are the numbers of what was made before.
def things(ids):
    m,p=ids["media"],ids["playlists"]
    day=lambda n: time.strftime("%Y-%m-%dT%H:00:00Z",time.gmtime(time.time()+86400*n))
    return [
    ("/api/roles",{"name":"Speakers","permissions":[{"station_id":1,"actions":["view","media","live"]}]}),
    ("/api/users",{"name":"Second","email":"second@example.test","password":PW+"2","role_ids":[2]}),
    ("/api/custom-fields",{"name":"Mood","short_name":"mood","is_public":True}),
    ("/api/me/keys",{"comment":"A program"}),
    ("/api/storage",{"name":"Other music","type":"media","adapter":"local","path":"/var/openregia/other","quota_bytes":1<<30}),
    (S+"/media/folders",{"name":"Jazz","dir":""}),
    (S+"/playlists",{"name":"Evening","type":"default","weight":7,"is_enabled":True,"schedule":[{"start_time":800,"end_time":930,"days":[1,3]}]}),
    (S+"/playlists",{"name":"Once","type":"per_songs","per_songs":9,"is_enabled":True}),
    (S+"/playlists",{"name":"Smart","is_enabled":True,"smart":{"on":True,"enabled":True,"rules":[{"field":"genre","op":"is","value":"House"}]}}),
    (S+"/playlists",{"name":"Far","source":"remote","remote_url":f"http://{ME}:9700/live","remote_type":"stream"}),
    (S+"/streamers",{"username":"dj","password":"secret-of-the-dj","display_name":"Môving DJ","is_active":True,"comments":"hi","enforce_schedule":True,"schedule":[{"start_time":1000,"end_time":1200,"days":[2]}]}),
    (S+"/sftp-users",{"username":"moving-files","password":"prova-T7-2026"}),
    (S+"/mounts",{"name":"low.aac","format":"aac","bitrate":48,"display_name":"Low","is_visible":True}),
    (S+"/hls",{"name":"mid","bitrate":96}),
    (S+"/webhooks",{"name":"Hook","type":"generic","is_enabled":True,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9701/x","username":"u","password":"hook-secret"}}),
    (S+"/webhooks",{"name":"Chat","type":"telegram","is_enabled":False,"triggers":["live_connect"],"config":{"token":"123:abc","chat_id":"@radio","message":"Now: {{ song }}","text":"Now"}}),
    (S+"/relays",{"display_name":"Relay","type":"icecast","url":f"http://{ME}:9700","mount":"/live","is_visible":True,"enable_autodj":True,"source_host":ME,"source_port":9700,"source_mount":"/live","source_user":"source","source_password":"relay"}),
    (S+"/podcasts",{"title":"Boxes","description":"About boxes","language":"it","author":"Me","email":"me@example.test","is_enabled":True,"categories":["Music"]}),
    (S+"/automations",{"name":"Greeting","is_enabled":True,"when":"clock","clock":900,"days":[1,2],"then":[{"do":"wait","wait":1}]}),
    (S+"/shows",{"name":"Night","description":"The night","is_visible":True,"is_enabled":True,"playlist_id":p,"schedule":[{"start_time":2200,"end_time":2359,"days":[5]}]}),
    (S+"/quizzes",{"question":"Who sings?","choices":["Me","You"],"answers":["Me"],"mode":"draw","minutes":0,"prize":"A shirt"}),
    (S+"/goals",{"title":"New mixer","target":50000,"currency":"EUR","page":True,"thanks":True,"amounts":True,"link":"https://give.example.test","is_enabled":True}),
    (S+"/gifts",{"name":"Anna","amount":500,"currency":"EUR","text":"Ciao","shown":True}),
    (S+"/campaigns",{"name":"Bakery","sector":"food","spots":[m],"is_enabled":True,"start_date":day(-1)[:10],"end_date":day(20)[:10],"per_day":4,"days":[1,2,3]}),
    (S+"/announcements",{"name":"Hour","minute":0,"is_enabled":True,"text":"It is {time}","voice":"it_IT-paola-medium","speed":1}),
    (S+"/clocks",{"name":"Morning","is_enabled":True,"slots":[{"at":0,"do":"playlist","playlist_id":p,"count":0},{"at":30,"do":"playlist","playlist_id":p,"count":1}],"hours":[30,31]}),
    (S+"/pads",{"label":"Applause","media_id":m,"color":"#aa3344"}),
    (S+"/lives",{"name":"TV","platform":"custom","address":f"rtmp://{ME}:1951/live","key":"stream-key","is_enabled":False,"quality":"720"}),
    (S+"/computers",{"name":"Far"}),
    (S+"/given",{"show_id":ids.get("shows",0)}),
    (S+"/rundowns",{"name":"Friday","items":[{"kind":"talk","title":"Hello","seconds":60,"text":"Hello everybody"}]}),
    ("/api/music-sources",{"kind":"youtube","away":True}),
    (S+"/bots",{"name":"Bot","kind":"discord","token":".".join(("MTIzNDU2Nzg5","GabcdE","not-a-real-one-"*3)),"is_enabled":False}),
    ("/api/backups",{}),
    ]

def fill():
    c=C(); wait(lambda: c.get("/api/status"))
    r=c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":PW,"timezone":"Europe/Rome","demo":True,"code":PW}); check("set up",c.status==200,r)
    c=admin()
    up=lambda b,name,dir: c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":dir}),raw=b)
    for i in range(6):
        r=up(sound("/tmp/x.mp3",20+i,300+70*i,title=f"Track {i}",artist=["The Boxes","Anna"][i%2],album="One",genre=["House","Jazz"][i%2],date="2001"),f"t{i}.mp3","T"); check(f"a track ({i})",c.status==200,r)
    m=wait(lambda: len((c.get(S+"/media?dir=T") or {}).get("files") or [])>5 and c.get(S+"/media?dir=T")["files"])
    r=c.put(f"{S}/media/{m[0]['id']}",{**m[0],"title":"Track, again","fade_in":1.5,"cue_out":18,"lyrics":"[00:01.00]La la\n[00:05.00]Lu lu","bpm":120}); check("its details",c.status==200,r)
    r=c.req("POST",f"{S}/media/{m[0]['id']}/art",raw=picture(400,400),headers={"Content-Type":"image/png"}); check("its picture",c.status==200,(c.status,r))
    ids={"media":m[0]["id"],"playlists":c.get(S+"/playlists")[0]["id"]}; made={}
    for i in range(len(things(ids))):
        path,body=things(ids)[i]; r=c.post(path,body); check("one of "+path,c.status in (200,201,202,204),(c.status,r)); made.setdefault(path,[]).append(r)
        if path==S+"/shows" and isinstance(r,dict): ids["shows"]=r.get("id",0)
    p=made[S+"/playlists"][0]; r=c.post(f"{S}/playlists/{p['id']}/songs",{"ids":[x["id"] for x in m[:4]]}); check("songs in a playlist",c.status<300,r)
    r=c.put(S,{"enable_streamers":True,"enable_requests":True,"enable_on_demand":True,"enable_hls":True,"enable_public_page":True,"description":"A radio","url":"https://radio.example.test",
               "broadcast":{**c.get(S)["broadcast"],"crossfade_seconds":3.5,"record_streams":True}}); check("settings of the station",c.status==200,r)
    for kind,w,h in (("background",1600,900),("default_art",800,800),("logo",300,300)):
        r=c.req("POST",f"{S}/branding/{kind}",raw=picture(w,h),headers={"Content-Type":"image/png"}); check("picture: "+kind,c.status==200,(c.status,r))
    pod=made[S+"/podcasts"][0]; pod=pod.get("id") if isinstance(pod,dict) else 0
    r=c.post(f"{S}/podcasts/{pod}/episodes/from-media",{"ids":[m[1]["id"]],"media_id":m[1]["id"]}); check("an episode",c.status<300,(c.status,r))
    c.post(S+"/restart"); time.sleep(4)
    on=wait(lambda: (c.get(P+"/nowplaying") or {}).get("now")); check("on air",on,on)
    g=C(); q=g.get(P+"/requests"); q=q if isinstance(q,list) else (q or {}).get("songs") or (q or {}).get("rows") or []
    for x in reversed(q):
        r=g.post(P+"/requests",{"id":x["id"],"song_id":x["id"],"name":"Ugo","message":"please"})
        if g.status<300: break
    check("somebody asks for a song",g.status<300,(g.status,r))
    r=g.post(P+"/messages",{"name":"Ugo","text":"Hello","message":"Hello"}); check("somebody writes",g.status<300,(g.status,r))
    # A show by a DJ, with its recording.
    st=c.get(S+"/streamers")[0]; c.put(f"{S}/streamers/{st['id']}",{**st,"enforce_schedule":False})
    k=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=14","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://dj:secret-of-the-dj@{HOST}:8000/demo"])
    ear=http.client.HTTPConnection(HOST,8080,timeout=40); ear.request("GET","/listen/demo/radio.mp3",headers={"User-Agent":"VLC/3.0.20 LibVLC/3.0.20"}); e=ear.getresponse()
    check("the DJ is on air",wait(lambda: (c.get(P+"/nowplaying").get("live") or {}).get("active"),14)); k.wait(25); e.read(1000); ear.close()
    check("the show was recorded",wait(lambda: [b for b in rows(c.get(S+"/broadcasts")) if b.get("recording_size") or b.get("has_recording") or b.get("recording_path")],30),c.get(S+"/broadcasts"))
    time.sleep(3); json.dump(c.get("/api/routes"),open(ROUTES,"w")); done()

def rows(x):
    if isinstance(x,list): return x
    if isinstance(x,dict):
        for k in ("rows","items","files","songs","list","shows","broadcasts"):
            if isinstance(x.get(k),list): return x[k]
    return []

# Never asked: they end the session, the station or the program, or have no end.
NEVER=re.compile(r"/events$|/auth/log|/setup$|/auth/2fa|/me/password|/me/2fa|/me/sessions/|/standby|/keys/(code|password|change|file|unlock|give-up)|/system/(updates|bots)|/api/backups$|/studio/live$|/studio/camera$|/studio/room$|/guest$|/stage$|/camera$|/heard$|/restart$|/stop$|/start$|/updates/check|/computer/|/azuracast|/opus/|/bots/sound|/prompter/.*/events|/transcript$|/voice-message|/whip|/backups/moments")

def ask(out):
    c=admin(); got=[]; routes=json.load(open(ROUTES))
    def say(who,m,p,body=None,raw=None,**k):
        try: r=who.req(m,p,body,raw,**k); st=who.status; kind=(who.headers.get("Content-Type") or "").split(";")[0]
        except Exception as e: r,st,kind=type(e).__name__,0,""
        if isinstance(r,bytes): r={"bytes":len(r),"text":r.decode("utf8","replace")[:20000] if "text" in kind or "xml" in kind or "json" in kind or "svg" in kind else ""}
        got.append([m,p,st,kind,r,{k.lower():v for k,v in who.headers.items()} if st else {}]); return r if st<300 else None
    wait(lambda: (c.get(P+"/nowplaying") or {}).get("now"))
    gets=[r["path"] for r in routes if r["method"]=="GET" and not NEVER.search(r["path"])]
    # What the numbers are, from the list above each thing.
    known={}
    def numbers(above):
        if above not in known:
            r=c.get(above); known[above]=[x["id"] for x in rows(r) if isinstance(x,dict) and "id" in x][:3] if c.status==200 else []
        return known[above]
    songs=[x["id"] for x in c.get(S+"/media?dir=T")["files"]][:2]; known[S+"/media"]=songs
    given=(rows(c.get(S+"/given")) or [{}])[0]
    def filled(p):
        """Every way to write an address with real numbers."""
        p=p.replace("{station}","demo").replace("{kind}","background").replace("{key}",str(given.get("key","none"))).replace("{service}","paypal").replace("{token}","none").replace("{station_id}","1").replace("{system}","linux-amd64")
        if p.startswith(P+"/art/") or p.startswith(P+"/ondemand/"): return [p.replace("{id}",str(x)) for x in songs+[WRONG]]
        if p.startswith(P+"/podcasts/"): above=S+"/podcasts"
        elif p.startswith(P+"/shows/"): above=S+"/shows"
        elif p.startswith(P+"/streamer-art/"): above=S+"/streamers"
        else: above=p.split("/{")[0]
        if "{" not in p: return [p]
        first=re.search(r"\{(\w+)\}",p); ids=numbers(above) if above in gets or above.replace("demo","{station}") in gets or above==S+"/media" else []
        res=[]
        for i in ids+[WRONG]:
            q=p.replace(first.group(0),str(i),1)
            if "{episode}" in q:
                eps=[x for x in rows(c.get(f"{S}/podcasts/{i}/episodes"))]
                q=[q.replace("{episode}",str(e["id"])).replace("{file}","x.mp3") for e in eps[:1]] or [q.replace("{episode}",str(WRONG)).replace("{file}","x.mp3")]; res+=q
            else: res.append(re.sub(r"\{\w+\}",str(WRONG),q))
        return res
    guest=C()
    for p in gets:
        for q in filled(p): say(c,"GET",q)
        if p.startswith("/api/public"): say(guest,"GET",filled(p)[0])
    for q in ("/listen/demo/radio.mp3.m3u","/listen/demo/radio.mp3.pls","/demo/podcasts","/demo","/demo/embed","/robots.txt","/sitemap.xml","/manifest.webmanifest","/favicon.ico","/api/nothing","/nothing","/login","/healthz","/listen/demo/nothing.mp3","/hls/demo/live.m3u8",
              f"{S}/reports/overview?from=2026-01-01&to=2027-12-31",f"{S}/reports/songs?from=2026-01-01&to=2027-12-31",f"{S}/reports/listeners?from=2026-01-01&to=2027-12-31",f"{S}/reports/timeline?from=2026-01-01&to=2027-12-31",
              f"{S}/reports/audience?from=2026-01-01&to=2027-12-31",f"{S}/reports/platforms?from=2026-01-01&to=2027-12-31",f"{S}/reports/map?from=2026-01-01&to=2027-12-31",f"{S}/reports/artists?from=2026-01-01&to=2027-12-31",
              f"{S}/reports/playlists?from=2026-01-01&to=2027-12-31",f"{S}/reports/royalties?from=2026-01-01&to=2027-12-31",f"{S}/reports/requests?from=2026-01-01&to=2027-12-31",f"{S}/reports/votes?from=2026-01-01&to=2027-12-31",
              S+"/reports/songs?format=csv",S+"/reports/listeners?format=csv",S+"/media?dir=T",S+"/media?q=track",S+"/media?dir=T&sort=-title&per_page=2&page=2",S+"/media?filter=unused",f"{S}/calendar?from=2026-12-28&to=2027-01-04",f"{P}/schedule?from=2026-12-28&to=2027-01-04",
              "/api/audit?page=2","/api/audit?q=station",S+"/rehearsal?day=2027-01-08",f"{S}/rehearsal?from=2027-01-08T00:00:00Z&hours=3"): say(c,"GET",q)
    for q in ("/api/me","/api/stations",S,S+"/media","/api/users",S+"/nothing","/api/stations/nothing"): say(guest,"GET",q)
    # What they gave goes back as it is: nothing changes, and the answer is the same.
    for r in routes:
        p=r["path"]
        if r["method"]!="PUT" or NEVER.search(p): continue
        for q in filled(p)[:3]:
            if str(WRONG) in q: continue
            x=c.get(q) if "GET "+p in {f"{r['method']} {r['path']}" for r in routes} else None
            if isinstance(x,dict) and c.status==200: say(c,"PUT",q,x); say(c,"GET",q)
    # Nothing, and nonsense: the reasons of a refusal are for people, and programs read them too.
    for r in routes:
        p=r["path"]
        if r["method"]=="GET" or NEVER.search(p): continue
        for q in filled(p):
            if r["method"]=="DELETE" and str(WRONG) not in q: continue
            if r["method"]=="DELETE" and "{" not in p: continue
            if q==S+"/clone" or q==S: continue
            if str(WRONG) not in q and r["method"]=="POST" and "{" in p: continue
            say(c,r["method"],q,{})
            if "{" not in p: say(c,r["method"],q,{"name":7,"title":[],"id":"x"}); say(c,r["method"],q,raw=b"{nonsense",headers={"Content-Type":"application/json"})
            say(guest,r["method"],q,{})
    # The same things again: names that are taken, and what the new ones look like.
    for p,b in things({"media":songs[0],"playlists":c.get(S+"/playlists")[0]["id"],"shows":(rows(c.get(S+"/shows")) or [{"id":0}])[0]["id"]}):
        if NEVER.search(p): continue
        r=say(c,"POST",p,b)
        if isinstance(r,dict) and isinstance(r.get("id"),int) and p+"/{id}" in [x["path"].replace("{station}","demo") for x in routes if x["method"]=="DELETE"]: say(c,"DELETE",f"{p}/{r['id']}")
    json.dump(got,open(out,"w")); print(len(got),"answers")

# What moves by itself, or is different in every installation.
LIVE=re.compile(r"^(now|next|current|elapsed|remaining|position|listeners|unique|total_listeners|peak|uptime|started_at|created_at|updated_at|last_\w+|at|time|played_at|play_at|version|token|key|uuid|guid|hash|secret|api_secret|load|cpu|memory|memory_\w+|used|free|disk|bytes|seconds|expires_at|etag|art_at|pos|"
    r"shuffle_pos|recorded_at|cued_at|connected_at|air_at|duration_ms|size|pid|goroutines|threads|heap|ids?_next|flow|net|history|queue|playing_next|song_history|now_playing|cues?|delay|until|since|from_at|backup_last|ready_at|expires_at|air|looked_at|checked_at|seen_at|sent_at|server_time|instance|sound_level)$")
def moment(x): return isinstance(x,str) and re.match(r"^\d{4}-\d\d-\d\dT\d\d:\d\d",x)
def kind(x): return "nothing" if x is None else "yes or no" if isinstance(x,bool) else "number" if isinstance(x,(int,float)) else "text" if isinstance(x,str) else "list" if isinstance(x,list) else "object"
def differs(a,b,at=""):
    if a is None and b in ([],{}): return
    if kind(a)!=kind(b): yield f"{at}: {kind(a)} became {kind(b)} ({str(a)[:60]} / {str(b)[:60]})"; return
    if isinstance(a,dict):
        for k in a:
            if k not in b: yield f"{at}.{k}: gone (it was {str(a[k])[:60]})"
        for k in b:
            if k not in a and not NEW.search(f"{at}.{k}"): yield f"{at}.{k}: new ({str(b[k])[:60]})"
        for k in a:
            if k in b: yield from differs(a[k],b[k],f"{at}.{k}") if not LIVE.match(k) else ([f"{at}.{k}: {kind(a[k])} became {kind(b[k])}"] if kind(a[k])!=kind(b[k]) and None not in (a[k],b[k]) else [])
    elif isinstance(a,list):
        name=lambda x: x.get("id") or (x["method"]+" "+x["path"] if "method" in x and "path" in x else None)
        by=lambda l: {name(x):x for x in l} if l and all(isinstance(x,dict) and name(x) for x in l) else None
        x,y=by(a),by(b)
        if x is not None and y is not None:
            for k in x:
                if k not in y: yield f"{at}[{k}]: gone"
                else: yield from differs(x[k],y[k],f"{at}[]")
            for k in y:
                if k not in x and not re.search(r"/api/(auth/(back|with)|me/identities|sign-ins|stations/\{station\}/(give|limits))",str(k)): yield f"{at}[{k}]: new"
            if list(x)!=list(y) and set(x)==set(y): yield f"{at}: another order ({list(x)[:6]} / {list(y)[:6]})"
        else:
            if len(a)!=len(b): yield f"{at}: {len(a)} instead of {len(b)}"
            for v,w in zip(a,b): yield from differs(v,w,at+"[]")
    elif isinstance(a,str):
        if moment(a) and moment(b): return
        if a!=b: yield f"{at}: {a[:110]!r} became {b[:110]!r}"
    elif a!=b and not (isinstance(a,(int,float)) and not isinstance(a,bool) and abs(a-b)<1e-6): yield f"{at}: {a} became {b}"
# What 2.0 has and 1.x had not. An empty list is a list: 1.x wrote "nothing" at times.
NEW=re.compile(r"\.(domain|limits|ways|has_password|expires_at)$|paths\./api/(auth/(back|with)|me/identities|sign-ins|stations/\{station\}/(give|limits))")
# What is another thing on purpose, or is different every time it is asked.
MEANT=[re.compile(x) for x in (
    r"^GET /api/me/sessions \| \[",r"^GET /api/system/logs \| \.text",r"^GET /api/system \| \.(go|cpus|disk_\w+|mem_used):",r"^GET /api/metrics \| \.text",           # of the server and of the moment; 2.0 counts the processors it may use
    r"/transmission \| \.(audio\[\]\.kbps|server\.cores):",r"/demo/(logs|config) \| \.text",r"/(rehearsal|queue|announcements/now)[ ?]",r"\.pending:",r"/gifts/services \| \.addresses",r"/me/keys \| \.(id|secret)",  # another engine, drawn by lot, new keys
    r"^GET /[^ ]* \| (\.text: '<!doctype|content-security-policy)",r"manifest\.webmanifest \| content-type",                                                                  # the pages are built again each time
    r"passkeys?/begin \| 500 became 200",r"\| access-control-allow-origin: None became '\*'")]                                                                          # without a public address; who reads from another site learns why not
HEADS=("content-type","cache-control","content-disposition","content-security-policy","x-frame-options","access-control-allow-origin","x-content-type-options","referrer-policy","permissions-policy","vary","allow","location","content-language","www-authenticate","retry-after")

def compare(a,b):
    A,B=json.load(open(a)),json.load(open(b)); seen={}; same=0
    for (m,p,s1,k1,x,h1),(m2,p2,s2,k2,y,h2) in zip(A,B):
        q=re.sub(r"/\d+","/N",p); bad=[]
        if (m,p)!=(m2,p2): print("other questions from here on:",m,p,"/",m2,p2); break
        if s1!=s2: bad.append(f"{s1} became {s2} ({str(x)[:100]} / {str(y)[:100]})")
        else:
            for h in HEADS:
                was,is_=h1.get(h,"").lower(),h2.get(h,"").lower()
                # Without these 1.x left the browser to guess: an answer that is not kept, and JSON that says it is JSON.
                if was!=is_ and not (h=="cache-control" and not was and is_=="no-store") and not (h=="content-type" and m!="GET" and "text/plain" in was and "json" in is_): bad.append(f"{h}: {h1.get(h)!r} became {h2.get(h)!r}")
            bad+=list(differs(x,y))
        bad=[l for l in bad if not any(r.search(f"{m} {p} | {l}") for r in MEANT)]
        if not bad: same+=1; continue
        for l in bad:
            l=re.sub(r"\[\d+\]","[N]",l); seen.setdefault(f"{m} {q}",{}).setdefault(l,0); seen[f"{m} {q}"][l]+=1
    for q,l in seen.items():
        print(q)
        for t,n in list(l.items())[:int(os.environ.get("MOST","12"))]: print("    ",t,f"(x{n})" if n>1 else "")
    print(f"--- {same} ok, {len(A)-same} failed")
what=sys.argv[1]
fill() if what=="fill" else ask(sys.argv[2]) if what=="ask" else compare(*sys.argv[2:4])
