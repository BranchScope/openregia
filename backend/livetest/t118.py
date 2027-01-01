"""t118.py KIND, with killaudio.sh when /tmp/t118.go is there. The audio engine crashes in the middle of a live show: whatever the DJ sends, listeners hear them again, and the recording is whole.
MP3 can be read from any point. Ogg and what comes from a browser cannot: what opens the sound has to be said again."""
from lib import *
import array, math, cmath
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; only=sys.argv[1:]; R=8000
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
live=lambda: (c.get(S+"/overview").get("live") or {})
for x in c.get(S+"/streamers"):
    if x["username"]=="t118": c.delete(f"{S}/streamers/{x['id']}")
c.put(S,{"enable_streamers":True,"broadcast":{"record_streams":True}}); wait(lambda: c.get(S+"/overview")["status"]["running"])
d=c.post(S+"/streamers",{"username":"t118","display_name":"T118","password":"t118-secret","is_active":True},want=201); key=c.get(f"{S}/streamers/{d['id']}/feed")["key"]
def note(sec=3):
    """How much of what listeners hear is the note of the DJ, 0 to 1."""
    b=subprocess.run(["ffmpeg","-v","quiet","-t",str(sec+2),"-i",f"http://{HOST}:8000/listen/demo/radio.mp3","-ac","1","-ar",str(R),"-f","s16le","-"],capture_output=True).stdout; a=array.array("h",b[:len(b)//2*2])[-sec*R:]; n=max(1,len(a))
    return abs(sum(x*cmath.exp(-2j*math.pi*441*i/R) for i,x in enumerate(a)))/n*math.sqrt(2)/max(1,math.sqrt(sum(x*x for x in a)/n))
NOTE="aevalsrc=0.12*sin(2*PI*441*t)+0.05*(2*random(0)-1):s=48000:d=300"; ICE=f"icecast://t118:t118-secret@{HOST}:8000/demo"
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","testsrc=s=320x180:r=30:d=100","-pix_fmt","yuv420p","-c:v","libx264","-profile:v","baseline","-g","30","-bf","0","film.h264"],check=True)
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",NOTE,"-t","100","-ac","2","-c:a","libopus","-b:a","96k","-page_duration","20000","film.ogg"],check=True)
def ice(codec,f,ctype): return ["ffmpeg","-v","error","-re","-f","lavfi","-i",NOTE,"-ac","2","-c:a",codec,"-b:a","128k","-f",f,"-content_type",ctype,ICE]
film=["ffmpeg","-v","error","-re","-f","lavfi","-i","testsrc=s=320x180:r=30","-re","-f","lavfi","-i",NOTE,"-pix_fmt","yuv420p","-c:v","libx264","-preset","ultrafast","-g","60","-c:a","aac","-b:a","128k"]
for name,cmd in (("mp3",ice("libmp3lame","mp3","audio/mpeg")),("vorbis",ice("libvorbis","ogg","application/ogg")),("opus",ice("libopus","ogg","application/ogg")),("flac",ice("flac","ogg","application/ogg")),
                 ("browser",["/app/caller","whip",f"http://{HOST}:8080{P}/whip",key,"film.h264","film.ogg","90"]),("rtmp",[*film,"-f","flv",f"rtmp://{HOST}:8000/demo/{key}"])):
    if only and name not in only: continue
    p=subprocess.Popen(cmd,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); on=wait(live,15); t0=time.time(); heard=wait(lambda: note()>.7,25,1); check(f"{name}: on air",on and heard,note())
    was=c.get(S+"/overview")["status"]["restarts"]; open("/tmp/t118.go","w").close(); check("   the engine crashes, and starts again",wait(lambda: c.get(S+"/overview")["status"]["restarts"]>was and c.get(S+"/overview")["status"]["running"],70),c.get(S+"/overview")["status"]); time.sleep(3)
    back=wait(lambda: note()>.7,20,1); check("   the DJ is heard again",back and bool(live()),(note(),bool(live()))); sid=live().get("session_id"); long=time.time()-t0; p.kill(); p.wait(); check("   it ends",wait(lambda: not live(),40))
    r=wait(lambda: next((x for x in c.get(S+"/broadcasts")["rows"] if x["id"]==sid and x.get("recording_path")),None),40); f=f"/tmp/t118-{name}"
    if not r: check("   the recording is there",False,c.get(S+"/broadcasts")["rows"][0]); continue
    open(f,"wb").write(c.get(f"{S}/broadcasts/{sid}/audio")); q=subprocess.run(["ffmpeg","-v","error","-i",f,"-ac","1","-ar","8000","-f","s16le","-"],capture_output=True); got=len(q.stdout)/16000
    check("   the recording is whole",abs(got-long)<8 and not q.stderr.strip(),(r["recording_path"],round(got),round(long),q.stderr[-200:])); c.delete(f"{S}/broadcasts/{sid}")
if not only or "noise" in only:
    import base64, os, socket
    s=socket.create_connection((HOST,8000)); s.sendall(b"SOURCE /demo HTTP/1.0\r\nAuthorization: Basic "+base64.b64encode(b"t118:t118-secret")+b"\r\nContent-Type: application/ogg\r\nUser-Agent: noise\r\n\r\n"); print("    ",s.recv(200)[:60])
    said=lambda: [x["title"] for x in c.get(S+"/health") if x["level"]=="error" and "T118" in x["title"]]; t0=time.time()
    while time.time()-t0<40 and not said():
        for _ in range(10): s.sendall(os.urandom(2000)); time.sleep(.2)
    check("what the audio engine cannot read: the overview says that nobody hears it",said(),c.get(S+"/health")); s.close(); check("   it ends",wait(lambda: not live(),40)); check("   and is not said any more",not said(),said())
c.delete(f"{S}/streamers/{d['id']}"); done()
