"""Programs that go live with all kinds of sound: one channel or two, at every rate. Listeners hear the right note, as loud in one ear as in the other."""
from lib import *
import array, math, cmath
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; only=sys.argv[1:]
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
live=lambda: (c.get(S+"/overview").get("live") or {})
for x in c.get(S+"/streamers"):
    if x["username"]=="t93": c.delete(f"{S}/streamers/{x['id']}")
c.put(S,{"enable_streamers":True}); wait(lambda: c.get(S+"/overview")["status"]["running"]); d=c.post(S+"/streamers",{"username":"t93","display_name":"T93","password":"t93-secret","is_active":True},want=201); key=c.get(f"{S}/streamers/{d['id']}/feed")["key"]
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","testsrc=s=320x180:r=30:d=30","-pix_fmt","yuv420p","-c:v","libx264","-profile:v","baseline","-g","30","-bf","0","film.h264"],check=True)
ICE=f"icecast://t93:t93-secret@{HOST}:8000/demo"; R=8000
def ears(sec=5):
    """What the listeners hear now: for each ear how loud it is, and how much of that is the note."""
    b=subprocess.run(["ffmpeg","-v","quiet","-t",str(sec),"-i",f"http://{HOST}:8000/listen/demo/radio.mp3","-ac","2","-ar",str(R),"-f","s16le","-"],capture_output=True).stdout; a=array.array("h",b[:len(b)//4*4]); out=[]
    for e in (a[0::2],a[1::2]):
        e=e[-3*R:]; n=max(1,len(e)); all=math.sqrt(sum(x*x for x in e)/n); note=abs(sum(x*cmath.exp(-2j*math.pi*441*i/R) for i,x in enumerate(e)))/n*math.sqrt(2); out.append((round(all),round(note/max(all,1),2)))
    return out
def one(name,cmd,t=16):
    if only and not any(o in name for o in only): return
    p=subprocess.Popen(cmd,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); on=wait(live,15); time.sleep(5); e=ears(); check(name,on and min(x[0] for x in e)>300 and abs(e[0][0]-e[1][0])<.1*max(e[0][0],e[1][0]) and min(x[1] for x in e)>.8,(live(),e)); print("     ",e); p.terminate(); p.wait(10); wait(lambda: not live(),20); time.sleep(1)
NOTE="aevalsrc=0.12*sin(2*PI*441*t)+0.05*(2*random(0)-1)" # a pure note alone weighs almost nothing, and programs keep it until there is enough to send
def tone(rate,ch): return ["-re","-f","lavfi","-i",f"{NOTE}:s={rate}:d=60","-ac",str(ch),"-ar",str(rate)]
for name,codec,f,ctype in (("mp3","libmp3lame","mp3","audio/mpeg"),("aac","aac","adts","audio/aac"),("opus","libopus","ogg","application/ogg"),("flac","flac","ogg","application/ogg"),("vorbis","libvorbis","ogg","application/ogg")):
    for rate in (22050,32000,44100,48000):
        for ch in (1,2):
            if name=="opus" and rate!=48000 or name=="vorbis" and rate==22050 or ch==2 and rate not in (44100,48000): continue
            one(f"{name} {rate} Hz, {ch}",["ffmpeg","-v","error",*tone(rate,ch),"-c:a",codec,"-b:a","96k","-f",f,"-content_type",ctype,ICE])
film=["-re","-f","lavfi","-i","testsrc=s=320x180:r=30"]; pic=["-t","60","-pix_fmt","yuv420p","-c:v","libx264","-preset","ultrafast","-g","60","-c:a","aac","-b:a","96k"]
for rate in (22050,44100,48000):
    for ch in (1,2):
        for how,to in (("rtmp",["-f","flv",f"rtmp://{HOST}:8000/demo/{key}"]),("srt",["-f","mpegts",f"srt://{HOST}:8000?streamid=demo/{key}&latency=200000"])):
            if ch==2 and rate==22050: continue
            one(f"{how} {rate} Hz, {ch}",["ffmpeg","-v","error",*film,*tone(rate,ch),*pic,*to])
for ch in (1,2):
    subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",NOTE+":s=48000:d=30","-ac",str(ch),"-c:a","libopus","-b:a","96k","-page_duration","20000","film.ogg"],check=True); one(f"whip, {ch}",["/app/caller","whip",f"http://{HOST}:8080{P}/whip",key,"film.h264","film.ogg","25"])
for k,ch in enumerate((1,2,1)): subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",NOTE+f":s=48000:d={(3,3,24)[k]}","-ac",str(ch),"-c:a","libopus","-b:a","96k","-page_duration","20000",f"part{k}.ogg"],check=True)
open("film.ogg","wb").write(b"".join(open(f"part{k}.ogg","rb").read() for k in range(3))) # an encoder may change its mind along the way
one("whip, 1 then 2 then 1",["/app/caller","whip",f"http://{HOST}:8080{P}/whip",key,"film.h264","film.ogg","28"])
c.delete(f"{S}/streamers/{d['id']}"); done()
