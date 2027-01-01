"""An installation of 1.x before, during and after 2.0: the same data, the same passwords, the same sound."""
from lib import *
from datetime import datetime
import base64, re, socket, threading, uuid
what,V=sys.argv[1:3]; ME="openregia-ci-tool"; SEEN="/tmp/seen.json"
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
    return f()
def station(c): return "/api/stations/"+c.get("/api/stations")[0]["short_name"]

# What is asked before and after. An address that the old version does not have is not compared.
def look(c):
    S=station(c); out={}
    for p in ("/api/stations",S,S+"/playlists",S+"/streamers",S+"/webhooks",S+"/relays",S+"/podcasts",S+"/sftp-users",S+"/mounts",S+"/hls",S+"/outputs",S+"/schedule",S+"/remotes",S+"/shows",S+"/requests",
              "/api/users","/api/roles","/api/storage","/api/settings","/api/keys",S+"/media?dir=T",S+"/broadcasts",S+"/pads",S+"/campaigns",S+"/automations",S+"/clocks",
              S+"/agenda",S+"/board",S+"/rotation",S+"/energy",S+"/consent",S+"/ear"):
        r=c.get(p)
        if c.status==200 and isinstance(r,(dict,list)): out[p]=r
    for p in c.get(S+"/playlists"):
        r=c.get(f"{S}/playlists/{p['id']}/songs")
        if c.status==200: out[f"{S}/playlists/{p['id']}/songs"]=r
        else: print("    ",f"{S}/playlists/{p['id']}/songs",c.status,str(r)[:200])
    for p in c.get(S+"/podcasts"): out[f"{S}/podcasts/{p['id']}/episodes"]=c.get(f"{S}/podcasts/{p['id']}/episodes")
    return out
# What moves by itself.
LIVE={"status","now","now_playing","nowplaying","listeners","last_sent","last_error","last_login","last_seen","updated_at","online","is_online","uptime","version","size","used","free","total","num_songs_left","position","pending","shuffle_pos",
      "played_at","last_played","play_count","plays","current","next","unique","peak","server","ip","client","up","running","started_at","connected","error","queue","backup_last","counts","is_live","used_bytes","last_used","last_ip","files","played","kept"}
def moment(x): # the same moment, wherever the clock is
    try: return round(datetime.fromisoformat(re.sub(r"(\.\d{3})\d*",r"\1",x).replace("Z","+00:00")).timestamp(),3) if isinstance(x,str) and re.match(r"\d{4}-\d\d-\d\dT",x) else None
    except ValueError: return None
# What the versions after that one have changed on purpose, 1.x too: how the delay of the DJs is written, the name of the first role, and that nobody can read a password.
MEANT=lambda at,a,b: at.endswith(".dj_buffer") and a==4 and b==1 or a=="Amministratore" and "Administrator" in str(b) or b=="••••••••" or re.search(r"password|secret|key",at) and str(b).startswith("enc1:") and what=="back"
def differs(a,b,at=""):
    if not isinstance(a,(dict,list)) and MEANT(at,a,b): return
    if moment(a) and moment(a)==moment(b): return
    if isinstance(a,dict) and isinstance(b,dict):
        for k,v in a.items():
            if k in LIVE: continue
            if k not in b: yield f"{at}.{k}: gone (it was {str(v)[:60]})"
            else: yield from differs(v,b[k],f"{at}.{k}")
    elif isinstance(a,list) and isinstance(b,list):
        by=lambda l: {x["id"]:x for x in l} if l and all(isinstance(x,dict) and "id" in x for x in l) else None
        x,y=by(a),by(b)
        if x is not None and y is not None:
            for k,v in x.items():
                if k in y: yield from differs(v,y[k],f"{at}[{k}]")
                else: yield f"{at}[{k}]: gone"
        elif len(a)!=len(b): yield f"{at}: {len(a)} instead of {len(b)}"
        else:
            for i,(v,w) in enumerate(zip(a,b)): yield from differs(v,w,f"{at}[{i}]")
    elif isinstance(a,(int,float)) and isinstance(b,(int,float)) and not isinstance(a,bool):
        if abs(a-b)>1e-6: yield f"{at}: {a} became {b}"
    elif a!=b and not (a in (None,"",[],{}) and b in (None,"",[],{})): yield f"{at}: {str(a)[:80]!r} became {str(b)[:80]!r}"

got=[]
def listen_for_relay(): # a server that wants to know the password of who sends it the station
    s=socket.socket(); s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1); s.bind(("",9700)); s.listen(5); s.settimeout(90)
    def run():
        try:
            while True:
                k,_=s.accept(); k.settimeout(10); b=b""
                while b"\r\n\r\n" not in b:
                    x=k.recv(4096)
                    if not x: break
                    b+=x
                for l in b.decode("latin1").split("\r\n"):
                    if l.lower().startswith("authorization: basic "): got.append(base64.b64decode(l.split()[-1]).decode())
                k.sendall(b"HTTP/1.0 200 OK\r\n\r\n"); threading.Thread(target=lambda: [None for _ in iter(lambda: k.recv(65536),b"")],daemon=True).start()
        except Exception: pass
    threading.Thread(target=run,daemon=True).start()

def works(c): # everything that a password opens, and the sound
    S=station(c); n=S.split("/")[-1]
    on=wait(lambda: (c.get(f"/api/public/{n}/nowplaying") or {}).get("now")); check("on air",on,on)
    b=b""
    k=http.client.HTTPConnection(HOST,8080,timeout=20); k.request("GET",f"/listen/{n}/radio.mp3"); r=k.getresponse(); e=time.time()+4
    while time.time()<e: b+=r.read(4096)
    k.close(); open("/tmp/heard.mp3","wb").write(b); t=subprocess.run(["ffmpeg","-v","error","-i","/tmp/heard.mp3","-af","volumedetect","-f","null","-","-loglevel","info"],capture_output=True,text=True).stderr
    loud=[l for l in t.splitlines() if "max_volume" in l]; check("listeners hear it",len(b)>40000 and loud and float(loud[0].split("max_volume:")[1].split()[0])>-40,(len(b),loud))
    listen_for_relay(); check("the relay still knows its password",wait(lambda: any(x.endswith(":relay-secret-1") for x in got),60),got)
    import paramiko
    try:
        t=paramiko.Transport((HOST,2022)); t.connect(username="moving-files",password="prova-T7-2026"); ls=paramiko.SFTPClient.from_transport(t).listdir("/"); t.close(); check("SFTP: same password, same files","T" in ls,ls)
    except Exception as e: check("SFTP: same password, same files",False,repr(e))
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=14","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://movingdj:secret-of-the-dj@{HOST}:8000/{n}"],stderr=subprocess.PIPE)
    live=wait(lambda: (c.get(f"/api/public/{n}/nowplaying").get("live") or {}).get("is_live") or (c.get(S+"/overview").get("live") or {}),12); check("the DJ gets in with the same password",live,(live,p.poll())); p.wait(20)

if what=="fill":
    c=C(); wait(lambda: c.get("/api/status")); r=c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":PW,"timezone":"Europe/Rome","demo":True,"code":PW}); check("set up",c.status==200,r)
    c=admin(); S=station(c); st=c.get(S)
    subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=frequency=700:duration=30","-metadata","title=Moving on","-metadata","artist=The Boxes","-metadata","genre=House","/tmp/box.mp3"],check=True); b=open("/tmp/box.mp3","rb").read()
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"box.mp3","dir":"T"}),raw=b); check("a track",c.status==200,r)
    m=wait(lambda: (c.get(S+"/media?dir=T") or {}).get("files")); check("in the library",m,m); m=m[0]
    r=c.put(f"{S}/media/{m['id']}",{**m,"title":"Moving on, again","fade_in":1.5,"cue_out":28}); check("its details",c.status==200,r)
    p=c.post(S+"/playlists",{"name":"Moving","type":"default","weight":7,"is_enabled":True,"schedule":[{"start_time":800,"end_time":930,"days":[1,3]}]}); check("a playlist",c.status==201,p)
    r=c.post(f"{S}/playlists/{p['id']}/songs",{"ids":[m["id"]]}); check("with it",c.status in (200,201,204),r)
    r=c.post(S+"/streamers",{"username":"movingdj","password":"secret-of-the-dj","display_name":"Môving DJ","is_active":True}); check("a DJ",c.status==201,r)
    r=c.post(S+"/sftp-users",{"username":"moving-files","password":"prova-T7-2026"}); check("an SFTP user",c.status==201,r)
    for kind,b in (("webhooks",{"name":"Moving hook","type":"generic","is_enabled":True,"triggers":["song_changed"],"config":{"url":f"http://{ME}:9701/x","username":"u","password":"hook-secret"}}),
                   ("relays",{"display_name":"Moving relay","type":"icecast","url":f"http://{ME}:9700","mount":"/live","is_visible":True,"enable_autodj":True,"source_host":ME,"source_port":9700,"source_mount":"/live","source_user":"source","source_password":"relay-secret-1","autodj_format":"mp3","autodj_bitrate":128}),
                   ("podcasts",{"title":"Moving podcast","description":"Boxes","language":"it","author":"Me","email":"me@example.test"})):
        r=c.post(f"{S}/{kind}",b); check("one of the "+kind,c.status==201,(c.status,r))
    r=c.put(S,{"enable_streamers":True,"broadcast":{**c.get(S)["broadcast"],"crossfade_seconds":3.5}}); check("settings of the station",c.status==200,r)
    r=c.post("/api/users",{"name":"Second","email":"second@example.test","password":PW+"2","role_ids":[]}); check("another person",c.status in (200,201),r)
    # What the newer ones have: where it is not there yet, there is nothing to bring along.
    day=lambda n: time.strftime("%Y-%m-%d",time.gmtime(time.time()+n*86400)); dj=c.get(S+"/streamers")[0]["id"]
    for name,how,b in (("agenda","POST",{"title":"Moving night","place":"The yard","starts_at":day(5)+"T20:00:00Z","ends_at":day(5)+"T23:00:00Z","on_air":True,"streamer_id":dj}),("board","POST",{"kind":"todo","text":"Carry the boxes","day":day(3)}),
                       ("rotation","PUT",{"enabled":True,"groups":[{"name":"Hot","weeks":2,"per_day":24}],"from":None}),("energy","PUT",{"enabled":True,"days":[[5]*12+[95]*12 for _ in range(7)]}),("consent","PUT",{"on":True,"uses":["podcast","clips"],"texts":{"en":"Hello from us."}})):
        c.get(f"{S}/{name}")
        if c.status==404: continue
        r=(c.post if how=="POST" else c.put)(f"{S}/{name}",b); check("one of the newer things: "+name,c.status in (200,201),(c.status,r))
    c.put(S,{"broadcast":{**c.get(S)["broadcast"],"record_streams":True}}); c.post(S+"/restart"); time.sleep(3); works(c)
    l=wait(lambda: [x for x in (lambda y: y if isinstance(y,list) else y.get("rows") or [])(c.get(S+"/broadcasts") or []) if x.get("recording") or x.get("recording_path") or x.get("has_recording")],15)
    if l: r=c.post(f"{S}/broadcasts/{l[0]['id']}/episode",{"podcast":c.get(S+"/podcasts")[0]["id"],"title":"The boxes, live"}); print("     an episode from the recording:",c.status,str(r)[:120])
    time.sleep(2); json.dump(look(c),open(SEEN,"w")); done()
else:
    c=admin(); check("the administrator gets in",c.status==200,c.status); x=C(); x.post("/api/auth/login",{"email":"second@example.test","password":PW+"2"}); check("so does the other person",x.status==200,x.status)
    if what=="again": works(c); done(); sys.exit()
    was=json.load(open(SEEN)); now=look(c); bad=[]
    for p,v in was.items():
        if p not in now: bad.append(f"{p}: it does not answer any more"); continue
        bad+=list(differs(v,now[p],p))
    check(f"everything is as before ({len(was)} pages compared)",not bad,len(bad)); [print("     ",l) for l in bad[:40]]
    works(c); done()
