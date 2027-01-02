"""t162.py [minutes] [tracks]: a small server at work. Fifty people listen from the beginning to the end while tracks are uploaded and measured, somebody goes live, a live
video leaves and a backup is made: nobody may hear a hole. Three minutes and ten tracks, off the shelf. The real trial is an hour and 200 tracks with SMALL=1 and the whole
installation inside 700 MB of memory without swap, which is what a server with 1 GB has left: a control group shared by its containers, with memory.max."""
from lib import *
import socket, threading, uuid
MIN=float(sys.argv[1]) if len(sys.argv)>1 else 3; N=int(sys.argv[2]) if len(sys.argv)>2 else 10
c=admin(); S="/api/stations/demo"; LISTEN=os.environ.get("LISTEN",HOST); T0=time.time(); at=lambda: f"{(time.time()-T0)/60:5.1f} min"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def run(*a): return subprocess.run(a,capture_output=True,check=True)
def clean():
    for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
    for s in c.get(S+"/streamers"):
        if s["username"]=="t162": c.delete(f"{S}/streamers/{s['id']}")
    l=[m["id"] for m in (c.get(S+"/media?q=Small+server&limit=500") or {}).get("files",[])]
    if l: c.post(S+"/media/batch",{"do":"delete","ids":l})
clean(); print("   small:",c.get("/api/me").get("small"))
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
started=c.get(S+"/overview")["status"]["started_at"]; up=c.get("/api/system")["started_at"]

class Ear(threading.Thread):
    def __init__(s): super().__init__(daemon=True); s.long=0; s.bytes=0; s.gone=None; s.start()
    def run(s):
        try:
            k=socket.create_connection((LISTEN,8000),30); k.sendall(b"GET /demo/radio.mp3 HTTP/1.1\r\nHost: x\r\nUser-Agent: VLC/3\r\n\r\n"); k.settimeout(30); last=time.time(); begun=last+10
            while b:=k.recv(65536):
                t=time.time(); s.bytes+=len(b)
                if t>begun: s.long=max(s.long,t-last)
                last=t
            s.gone="closed at "+at()
        except OSError as e: s.gone=f"{e} at {at()}"
ears=[Ear() for _ in range(50)]; time.sleep(12); check("fifty people listen",sum(e.bytes>0 and not e.gone for e in ears)==50,[e.gone for e in ears if e.gone][:3])

print("== tracks"); run("ffmpeg","-v","error","-y","-f","lavfi","-i","anoisesrc=c=pink:a=0.3:r=44100:d=200,tremolo=f=2:d=0.6","-b:a","192k","/tmp/t162.mp3"); slow=[]
def upload():
    u=admin()
    for i in range(N):
        f=f"/tmp/t162-{i}.mp3"; run("ffmpeg","-v","error","-y","-i","/tmp/t162.mp3","-c","copy","-metadata",f"title=Small server {i}","-metadata",f"artist=Nobody {i%40}",f); b=open(f,"rb").read(); os.remove(f); k=str(uuid.uuid4()); t=time.time()
        for o in range(0,len(b),8<<20): u.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":k,"offset":o,"total":len(b),"name":f"t162-{i}.mp3","dir":"t162"}),raw=b[o:o+(8<<20)])
        if u.status!=200: slow.append((i,u.status))
    print(f"   {N} tracks uploaded at {at()}",slow)
up1=threading.Thread(target=upload); up1.start()
print("== a live, with a video"); c.post(S+"/streamers",{"username":"t162","password":"secret162","display_name":"T162","is_active":True}); dj=min(600,MIN*60*.4)
rtmp=subprocess.Popen(["ffmpeg","-v","error","-nostdin","-y","-listen","1","-timeout","200","-i","rtmp://0.0.0.0:1971/live/x","-c","copy","-f","null","-"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(1)
v=c.post(S+"/lives",{"name":"Small","platform":"custom","address":"rtmp://openregia-ci-tool:1971/live","key":"x","quality":"720"}); check("the video is on air",wait(lambda: [x["status"] for x in c.get(S+"/lives")]==["on_air"],90),c.get(S+"/lives"))
k=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=440:d={dj}","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://t162:secret162@{HOST}:8000/demo"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
check("somebody is live",wait(lambda: c.get(S+"/overview").get("live"),60)); b=c.post("/api/backups",{}); check(f"a backup while they are, at {at()}",c.status==200,b); k.wait(dj+120); check("   the live got to its end",k.returncode==0,k.returncode)
check("the video is still on air",[x["status"] for x in c.get(S+"/lives")]==["on_air"] and rtmp.poll() is None,c.get(S+"/lives")); c.delete(f"{S}/lives/{v['id']}"); time.sleep(2); rtmp.kill()
up1.join(); left=lambda: c.get("/api/system")["analysis_pending"]; done_=wait(lambda: left()==0 and all(m["analyzed"] for m in c.get(S+"/media?q=Small+server&limit=500")["files"]),max(300,N*30),5); check(f"every track was uploaded and measured, at {at()}",done_ and not slow,(left(),slow))
if os.environ.get("CARE"): c.post("/api/system/database/care"); wait(lambda: not c.get("/api/system/database")["busy"],600,5); print("   the database:",c.get("/api/system/database")["last"])
while time.time()-T0<MIN*60: time.sleep(5); c.get(S+"/overview"); c.get(S+"/reports/overview")
gone=[e.gone for e in ears if e.gone]; check(f"{at()}: everybody is still there",not gone,(len(gone),gone[:3])); check(f"   the longest wait for the sound: {max(e.long for e in ears):.1f} s",max(e.long for e in ears)<4)
check("   nothing had to start again",c.get(S+"/overview")["status"]["started_at"]==started and c.get("/api/system")["started_at"]==up); clean(); done(); os._exit(0)
