"""A station that sleeps: it turns off when nobody listens, its schedule goes on, and who arrives hears it at the right point.
"t131.py ten make", then sleep, wake and drop: ten stations, to measure from outside what they take awake and asleep."""
from lib import *
import re, array, math, operator, os
ME=os.popen("hostname -i").read().split()[0]
c=admin(); S="/api/stations/demo"
sleeps=lambda s=S: c.get(s+"/sleep")
over=lambda: c.get(S+"/overview")
def until(f,most,every=.5):
    e=time.time()+most
    while time.time()<e:
        if f(): return True
        time.sleep(every)
    return False
def listen(path,sec,port=8080):
    """The sound of some seconds, when it was asked for, and how long its first byte took."""
    h=http.client.HTTPConnection(HOST,port,timeout=40); t=time.time(); h.request("GET",path,headers={"User-Agent":"VLC/3.0.20 LibVLC/3.0.20"}); r=h.getresponse(); b=b""; first=None
    while time.time()-t<sec and r.status==200:
        x=r.read1(8192)
        if not x: break
        if first is None: first=time.time()-t
        b+=x
    h.close(); return b,t,first
RATE=4000
def pcm(data):
    b=subprocess.run(["ffmpeg","-v","error","-i","pipe:0","-vn","-ac","1","-ar",str(RATE),"-f","s16le","-"],input=data,capture_output=True).stdout
    a=array.array("h"); a.frombytes(b[:len(b)//2*2]); return a
def place(x,song,near,within=4):
    """Where in the track a piece is, in seconds, and how much they are alike."""
    n=len(x); best=(0,0); ex=math.sqrt(sum(v*v for v in x)) or 1
    for i in range(max(int((near-within)*RATE),0),min(int((near+within)*RATE),len(song)-n)):
        y=song[i:i+n]; k=sum(map(operator.mul,x,y))/(ex*(math.sqrt(sum(map(operator.mul,y,y))) or 1))
        if k>best[1]: best=(i/RATE,k)
    return best
songs={}
def song(media):
    if media not in songs: songs[media]=pcm(c.get(f"{S}/media/{media}/audio"))
    return songs[media]
if "ten" in sys.argv:
    step=sys.argv[-1]; names=[f"t131-{i}" for i in range(1,11)]; base=[f"/api/stations/{n}" for n in names]
    if step=="make":
        for n,b in zip(names,base): c.post(S+"/clone",{"name":n,"short_name":n,"parts":{"media":True,"playlists":True,"mounts":True}}); c.post(b+"/restart")
        check("ten stations on air",until(lambda: all(c.get(b+"/overview")["status"]["running"] for b in base),60))
    if step=="sleep":
        for b in base: c.post(b+"/quality",{"sleep":1}); c.post(b+"/restart")
        check("all asleep",until(lambda: all(c.get(b+"/sleep")["since"] for b in base),200,2))
    if step=="wake":
        took=[listen(f"/listen/{n}/radio.mp3",4)[2] or 99 for n in names]; check("each one answers",max(took)<4,took); print("    first sound after",", ".join(f"{t:.2f}" for t in took),"s")
    if step=="drop":
        for n,b in zip(names,base): c.delete(f"{b}?confirm={n}")
        check("gone",len(c.get("/api/stations"))==1)
    done(); sys.exit()
iso=lambda s: __import__("datetime").datetime.fromisoformat(s.replace("Z","+00:00")).timestamp()
def asleep(most=100): return until(lambda: sleeps()["since"],most)
def room(need,since=8):
    """Waits for a track that goes on for some more seconds."""
    def ok(): o=over()["on_air"]; return o and not o["is_jingle"] and o["started_at"] and time.time()-iso(o["started_at"])>since and o["duration"]-(time.time()-iso(o["started_at"]))>need
    return until(ok,300)
def heard(name,b,t,most):
    """Is it the point of the schedule where it should be, without a hole where the station takes over?"""
    o=over()["on_air"]; x=pcm(b); due=t-iso(o["started_at"])
    at,alike=place(x[:3*RATE],song(o["media_id"]),due); check(name+": the right point of the right track",alike>.8 and -5<at-due<1,(at,due,alike)); print(f"    {at-due:+.1f} s from the live moment, alike {alike:.2f}")
    e=subprocess.run(["ffmpeg","-hide_banner","-i","pipe:0","-af","silencedetect=n=-55dB:d=0.1","-f","null","-"],input=b,capture_output=True).stderr.decode(); holes=[float(v) for v in re.findall(r"silence_duration: ([\d.]+)",e)]
    check(name+": no hole when the station takes over",not [v for v in holes if v>.15],holes)
    last=len(x)/RATE-4; z,k=place(x[int(last*RATE):][:3*RATE],song(o["media_id"]),at+last,1); check(name+": and it goes on from there",k>.8 and abs(z-at-last)<most,(z-at-last,k)); print(f"    after the station took over: {1000*(z-at-last):+.0f} ms, alike {k:.2f}")
old=c.get(S)["broadcast"]
try:
    c.post(S+"/quality",{"sleep":1,"hls":True}); check("it can sleep",c.status==200 and sleeps()["minutes"]==1,sleeps())
    c.post(S+"/restart"); check("the change is on air",c.status==200,c.status)
    until(lambda: over()["on_air"],20)
    b,_,_=listen("/listen/demo/radio.mp3",3); check("awake, one hears it",len(b)>30000,len(b))
    t=time.time(); ok=asleep(); check("nobody listens: it sleeps",ok,sleeps()); print(f"    after {time.time()-t:.0f} s")
    o=over(); check("for the people it is on",o["status"]["running"] and o["status"]["asleep"] and o["nowplaying"]["online"] and o["nowplaying"]["now"],o["status"])
    h=http.client.HTTPConnection(HOST,8080); h.request("HEAD","/listen/demo/radio.mp3"); check("a look at the address does not wake it",h.getresponse().status==200 and sleeps()["since"])
    a=over()["on_air"]; ok=until(lambda: over()["on_air"]["history_id"]!=a["history_id"],420,1); z=over()["on_air"]; check("the schedule goes on: another track",ok,(a,z))
    q=c.get(S+"/queue"); check("and the queue is ready",len(q)>=3,len(q))
    print("== the first who arrives"); room(40); b,t,first=listen("/listen/demo/radio.mp3",25); check("it does not wait long",first and first<2.5,first); print(f"    first sound after {first:.2f} s")
    check("awake",not sleeps()["since"],sleeps()); heard("mp3",b,t,.15)
    print("== with the automatic quality"); asleep(); room(20,20); t=time.time()
    lst=C().get("/hls/demo/live.m3u8").decode().split("\n"); v=[x for x in lst if x.endswith(".m3u8")][-1]; p=C().get("/hls/demo/"+v).decode(); pieces=re.findall(r"^[^#\n]+$",p,re.M); d=time.time()-t
    check("its pieces are ready at once",len(pieces)>=3 and d<4,(len(pieces),d)); print(f"    {len(pieces)} pieces after {d:.2f} s")
    b=b"".join(C().get("/hls/demo/"+x) for x in pieces); o=over()["on_air"]; due=t-iso(o["started_at"]); at,alike=place(pcm(b)[RATE:4*RATE],song(o["media_id"]),due-10,9); check("the right point of the track",alike>.8 and -22<at-due<0,(at-due,alike)); print(f"    {at-due:+.1f} s from the live moment")
    print("== a quality in Ogg"); m=c.post(S+"/mounts",{"name":"t131.opus","format":"opus","bitrate":96}); c.post(S+"/restart"); asleep(); room(40)
    b,t,first=listen("/listen/demo/t131.opus",20); check("it waits for the station, and hears it",first and first<8 and len(b)>60000,(first,len(b))); print(f"    first sound after {first:.2f} s"); heard("opus",b,t,.15)
    c.delete(f"{S}/mounts/{m['id']}")
    print("== what people do to it while it sleeps"); asleep(); a=over()["on_air"]; c.post(S+"/skip"); z=over()["on_air"]; check("the next track",c.status==200 and a["history_id"]!=z["history_id"] and sleeps()["since"],(c.status,a["title"],z["title"]))
    m=next(x for x in c.get(S+"/media?flat=1")["files"] if x["title"]!=z["title"] and x["artist"]!="Demo Radio"); c.post(f"{S}/media/{m['id']}/queue?when=now"); check("a track now",c.status==200 and until(lambda: over()["on_air"]["title"]==m["title"],10),(c.status,over()["on_air"]["title"]))
    print("== a live show"); d=c.post(S+"/streamers",{"username":"t131","password":"t131-secret","display_name":"T131","is_active":True,"enforce_schedule":False}); asleep()
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=40","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://t131:t131-secret@{HOST}:8000/demo"]); t=time.time()
    check("wakes it",until(lambda: over()["live"] and not sleeps()["since"],15),over()["live"]); print(f"    live after {time.time()-t:.1f} s"); time.sleep(3); x=pcm(listen("/listen/demo/radio.mp3",6)[0])[-3*RATE:]; k=2*math.pi*440/RATE; tone=abs(sum(v*complex(math.cos(k*i),-math.sin(k*i)) for i,v in enumerate(x)))*math.sqrt(2)/len(x)/(math.sqrt(sum(v*v for v in x)/len(x)) or 1); check("and it is the show that one hears",tone>.9,tone); check("awake for it","live" in sleeps()["awake"],sleeps()); p.terminate(); p.wait(); c.delete(f"{S}/streamers/{d['id']}"); until(lambda: not over()["live"],20)
    print("== who cannot do without it"); k=c.post(S+"/relays",{"display_name":"t131","type":"icecast","url":f"http://{ME}:9131","mount":"/x","enable_autodj":True,"source_host":ME,"source_port":9,"source_mount":"/x","source_password":"x","format":"mp3","bitrate":64}); check("an external server",c.status in (200,201),(c.status,k))
    check("wakes it",until(lambda: not sleeps()["since"],75),sleeps()); check("and it says so","relays" in sleeps()["awake"],sleeps()); c.delete(f"{S}/relays/{k['id']}")
    c.post(S+"/restart"); asleep(160); c.post(S+"/quality",{"sleep":0}); check("turned off, it wakes up",until(lambda: not sleeps()["since"] and over()["status"]["running"],20),sleeps())
finally: c.post(S+"/quality",{"sleep":0}); c.post(S+"/restart")
done()
