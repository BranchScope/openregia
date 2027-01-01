"""A video program such as OBS goes live by RTMP, SRT and WHIP. It sends a film with a flash and a beep every two seconds: in the video that arrives at the platform the two must be together."""
from lib import *
import re, array, math, threading
c=admin(); S="/api/stations/demo"; P="/api/public/demo"
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
subprocess.run(["espeak-ng","-v","en-us","-s","140","-w","talk.wav"," ".join(f"This is sentence number {i}, and I keep talking because the program needs to hear a voice that never says the same thing twice, like {w}." for i,w in enumerate("apples bridges candles donkeys elephants flowers gardens hammers islands jackets kettles lemons".split()))],check=True)
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","color=0x204060:s=1280x720:r=30:d=60","-i","talk.wav","-f","lavfi","-i","sine=1000:d=60","-filter_complex","[0]drawbox=c=white:t=fill:enable='lt(mod(t,2),0.2)'[v];[1]apad,volume=0.5[a];[2]volume='2.5*lt(mod(t,2),0.2)':eval=frame[b];[a][b]amix=2:duration=shortest:normalize=0,atrim=0:60,aresample=48000,aformat=channel_layouts=stereo[s]","-map","[v]","-map","[s]","-c:v","libx264","-preset","ultrafast","-pix_fmt","yuv420p","-profile:v","baseline","-g","60","-c:a","aac","-b:a","160k","film.mp4"],check=True)
subprocess.run(["ffmpeg","-v","error","-y","-i","film.mp4","-an","-c:v","copy","-bsf:v","h264_mp4toannexb","film.h264"],check=True); subprocess.run(["ffmpeg","-v","error","-y","-i","film.mp4","-vn","-c:a","libopus","-b:a","128k","-page_duration","20000","film.ogg"],check=True)
st=c.get(S); st["enable_streamers"]=True; c.put(S,st); wait(lambda: c.get(S+"/overview")["status"]["running"])
live=lambda: (c.get(S+"/overview").get("live") or {})

print("== the keys")
f=c.get(S+"/studio/feed"); check("one of my own",c.status==200 and len(f["key"])>20 and f["port"] and f["station"]=="demo" and not f["bare"],{k:v for k,v in f.items() if k!="key"}); check("always the same",c.get(S+"/studio/feed")["key"]==f["key"])
for x in c.get(S+"/streamers"):
    if x["username"]=="obs-dj": c.delete(f"{S}/streamers/{x['id']}")
d=c.post(S+"/streamers",{"username":"obs-dj","display_name":"Dora","password":"dora-secret","is_active":True}); g=c.get(f"{S}/streamers/{d['id']}/feed"); check("and one for each DJ",g["key"]!=f["key"])
o=C(); r=o.post(P+"/studio/feed",{"user":"obs-dj","password":"dora-secret"}); check("who has the password sees it",r.get("key")==g["key"],o.status); o.post(P+"/studio/feed",{"user":"obs-dj","password":"wrong"}); check("who does not, does not",o.status==403,o.status)
o.get(S+"/studio/feed"); check("strangers neither",o.status==401,o.status)

def send(how,key,secs,extra=(),film="film.mp4"):
    to={"rtmp":["-f","flv",f"rtmp://{HOST}:8000/demo/{key}"],"srt":["-f","mpegts",f"srt://{HOST}:8000?streamid=demo/{key}&latency=200000"]}.get(how)
    if how=="whip": return subprocess.Popen(["/app/caller","whip",f"http://{HOST}:8080{P}/whip",key,"film.h264","film.ogg",str(secs)],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True)
    return subprocess.Popen(["ffmpeg","-v","error","-re","-i",film,"-t",str(secs),"-c","copy",*extra,*to],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True)
print("== who cannot come in")
for how in ("rtmp","srt","whip"):
    t0=time.time(); p=send(how,"not-the-key",20); out=p.communicate(timeout=60)[0]; check(f"{how}: a wrong key is refused",p.returncode!=0 and time.time()-t0<15 and not live(),(p.returncode,round(time.time()-t0,1),out[-200:]))

def flashes(f):
    v=subprocess.run(["ffmpeg","-v","error","-i",f,"-vf","fps=30:start_time=0,crop=iw/2:ih/4:iw/2:0,scale=16:9","-pix_fmt","gray","-f","rawvideo","-"],capture_output=True).stdout; y=[sum(v[i:i+144])/144 for i in range(0,len(v)-143,144)]
    a=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",f,"-vn","-af","aresample=async=1:first_pts=0,highpass=950,highpass=950,lowpass=1050,lowpass=1050","-ac","1","-ar","6000","-f","s16le","-"],capture_output=True).stdout); e=[math.sqrt(sum(x*x for x in a[i:i+200])/200) for i in range(0,len(a)-199,200)]
    up=lambda s,t: [i/30 for i in range(1,len(s)) if s[i]>=t and s[i-1]<t and max(s[max(0,i-20):i])<t]
    return y,up(y,190),up(e,max(e)*.5)
def platform(port,q="720"):
    r=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{port}/live/x","-c","copy",f"p{port}.flv"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(1)
    l=c.post(S+"/lives",{"name":f"T61 {port}","platform":"custom","address":f"rtmp://openregia-ci-tool:{port}/live","key":"x","quality":q,"shape":"horizontal","is_enabled":True}); return r,l
def strip(f,at): # is something written at the bottom left?
    v=subprocess.run(["ffmpeg","-v","error","-ss",str(at),"-i",f,"-frames:v","1","-vf","crop=iw/3:ih/6:iw/20:ih*3/4,scale=64:16","-pix_fmt","gray","-f","rawvideo","-"],capture_output=True).stdout; return max(v)-min(v) if v else -1
port=1971; pc=far(c,S)
for how,bare,key in (("rtmp",False,f["key"]),("srt",True,g["key"]),("whip",False,f["key"])):
    if pc and how=="srt": continue
    print("== live by",how); c.post(f"{S}/streamers/{d['id']}/feed",{"bare":True})
    r,l=platform(port); p=send(how,key,34); x=wait(live,15); check("on air",x and x.get("client")==how.upper(),x); check("with the right name",x and (x["name"]=="Dora")==(key==g["key"]),x)
    if how=="rtmp":
        q=send("rtmp",g["key"],20); out=q.communicate(timeout=30)[0]; check("another one is told that it is taken",q.returncode!=0 and live().get("client")=="RTMP",out[-200:])
    time.sleep(6); pc and pc.works()
    out=p.communicate(timeout=80)[0]; gone=wait(lambda: not live(),12); check("it ends when the program stops",gone,live()); time.sleep(4); c.delete(f"{S}/lives/{l['id']}"); time.sleep(2); r.terminate(); r.wait(10)
    if how=="whip": check("  goodbye",("bye 200" in out),out[-300:])
    y,see,hear=flashes(f"p{port}.flv"); dd=[min((h-s for h in hear),key=abs) for s in see if hear]; print("    ",len(see),"flashes,",len(hear),"beeps, beep minus flash:",[round(x,2) for x in dd])
    good=[x for x in dd if abs(x)<=.1]; first=next((i for i,x in enumerate(dd) if abs(x)<=.1),99)
    check("the pictures arrive",len(see)>=8,(see,hear)); check("together with their sound, after the first ones at most",first<=4 and len(good)>=len(dd)-first-1,dd)
    if see: s=strip(f"p{port}.flv",see[0]+1.2); check("written who it is" if not bare else "nothing written over it",(s>60)==(not bare),s)
    port+=1

if pc: pc.end(); c.delete(f"{S}/streamers/{d['id']}"); done(); sys.exit()
print("== the connection drops and comes back")
p=send("rtmp",f["key"],40); wait(live,15); a=live(); time.sleep(3); p.kill(); time.sleep(.3); p=send("rtmp",f["key"],12); time.sleep(5); b=live(); check("the new one takes its place at once",b and b["started_at"]!=a["started_at"],(a,b))
c.post(S+"/studio/feed",{"renew":True}); check("a new key sends away who has the old one",wait(lambda: not live(),10)); p.communicate(timeout=30); check("the key is another",c.get(S+"/studio/feed")["key"]!=f["key"])
print("== sealed with a password"); k=c.get(S+"/studio/feed")["key"]; p=subprocess.Popen(["ffmpeg","-v","error","-re","-i","film.mp4","-t","8","-c","copy","-f","mpegts",f"srt://{HOST}:8000?streamid=demo/{k}&passphrase={k}"],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True); check("SRT, encrypted",wait(live,12)); out=p.communicate(timeout=30)[0]
print("== shows of a second or so: the music comes back")
def music(t=3):
    b=subprocess.run(["ffmpeg","-hide_banner","-nostats","-rw_timeout","8000000","-t",str(t),"-i",f"http://{HOST}:8000/demo/radio.mp3","-af","volumedetect","-f","null","-"],capture_output=True,text=True).stderr
    m=re.search(r"mean_volume: (-?[\d.]+)",b); return float(m[1]) if m else -99
stuck=[]
for t in (.3,.6,.9,1.2,1.6,2.2):
    subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=330:d={t}","-c:a","libmp3lame","-b:a","128k","-f","mp3","-content_type","audio/mpeg",f"icecast://obs-dj:dora-secret@{HOST}:8000/demo"],capture_output=True); time.sleep(9)
    v=[music() for _ in range(3)]
    if max(v)<-50: stuck.append((t,v)); subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=330:d=8","-c:a","libmp3lame","-b:a","128k","-f","mp3","-content_type","audio/mpeg",f"icecast://obs-dj:dora-secret@{HOST}:8000/demo"],capture_output=True); time.sleep(5)
check("the station is never left silent",not stuck,stuck)
print("== a visitor who speaks RTMP badly")
def piece(n): return b"\x03\0\0\0"+n.to_bytes(3,"big")+b"\x14\0\0\0\0"
k=socket.create_connection((HOST,8000),5); k.settimeout(5); k.sendall(b"\x03"+bytes(1536)); k.recv(4096); k.sendall(bytes(1536)+piece(300)+bytes(128)+piece(1)+bytes(200))
try:
    while k.recv(9000): pass
    gone=True
except ConnectionError: gone=True
except OSError: gone=False
check("only their connection is closed",gone)
print("== the port still does what it did"); check("listening",subprocess.run(["curl","-s","-m","3","-o","/dev/null","-w","%{http_code}",f"http://{HOST}:8000/demo/radio.mp3"],capture_output=True,text=True).stdout=="200")
wait(lambda: not live(),15); p=subprocess.Popen(["ffmpeg","-v","error","-re","-i","film.mp4","-t","10","-vn","-c:a","libmp3lame","-b:a","128k","-f","mp3","-content_type","audio/mpeg",f"icecast://obs-dj:dora-secret@{HOST}:8000/demo"],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True); check("a DJ with Icecast",wait(live,12)); p.communicate(timeout=30)
c.delete(f"{S}/streamers/{d['id']}"); done()
