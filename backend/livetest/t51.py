"""One video for several platforms: encoded once, at a quality that all of them take, and who stays apart keeps its own."""
from lib import *
import socket
c=admin(); S="/api/stations/demo"; ME=socket.gethostbyname(socket.gethostname())
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
c.put(S+"/video",{"one_video":False})
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
def take(port,n): return subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{port}/live/x","-t","200","-c","copy",f"/tmp/one{n}.flv"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
def look(n): return json.loads(subprocess.run(["ffprobe","-v","error","-of","json","-show_entries","stream=codec_type,height,width,sample_rate,bit_rate",f"/tmp/one{n}.flv"],capture_output=True,text=True).stdout or "{}").get("streams",[])
size=lambda n: next(((s["width"],s["height"]) for s in look(n) if s["codec_type"]=="video"),None)
states=lambda: {x["platform"]:x["status"] for x in c.get(S+"/lives")}
outs=lambda: c.get(S+"/transmission")["video"]
srv=[take(p,f"a{p}") for p in (1951,1952,1953)]; time.sleep(1); add=lambda **x: c.post(S+"/lives",{**x,"key":"x"})
yt=add(platform="youtube",name="YouTube",quality="1080"); tw=add(platform="twitch",name="Twitch",quality="720"); fb=add(platform="facebook",name="Facebook",quality="480",together="no")
print("== a video for each"); check("three on air",wait(lambda: list(states().values()).count("on_air")==3,60),states()); time.sleep(6)
check("each has its own size",[size(f"a{p}") for p in (1952,1951,1953)]==[(1920,1080),(1280,720),(854,480)],[size(f"a{p}") for p in (1952,1951,1953)])
s=c.get(S+"/video")["shared"]; check("the page says what would be shared",len(s)==1 and s[0]["quality"]=="720" and s[0]["video"]==4500 and sorted(s[0]["lives"])==sorted([yt["id"],tw["id"]]),s)
print("== one for both"); [p.kill() for p in srv]; time.sleep(1); srv=[take(p,f"b{p}") for p in (1951,1952,1953)]
c.put(S+"/video",{"one_video":True}); time.sleep(3); check("all on air again",wait(lambda: list(states().values()).count("on_air")==3,90),states()); time.sleep(8)
got=[size(f"b{p}") for p in (1952,1951,1953)]; check("YouTube and Twitch get the same, Facebook its own",got==[(1280,720),(1280,720),(854,480)],got)
a,b=(next((s for s in look(f"b{p}") if s["codec_type"]=="audio"),{}) for p in (1952,1951)); check("the sound suits the strictest",a.get("sample_rate")==b.get("sample_rate")=="44100",(a,b))
def packets(n): return {l.split(",")[-1].strip() for l in subprocess.run(["ffmpeg","-v","error","-i",f"/tmp/one{n}.flv","-map","0:v","-c","copy","-f","framemd5","-"],capture_output=True,text=True).stdout.splitlines() if l[:1] not in "#"}
a,b,other=(packets(f"b{p}") for p in (1952,1951,1953)); check("encoded once: they are the very same packets",len(a&b)>60 and not a&other,(len(a),len(b),len(a&b),len(a&other)))
print("== turning one off leaves the other alone"); since=next(x["since"] for x in c.get(S+"/lives") if x["platform"]=="youtube"); c.put(f"{S}/lives/{tw['id']}",{**tw,"is_enabled":False}); time.sleep(8)
y=next(x for x in c.get(S+"/lives") if x["platform"]=="youtube"); check("YouTube never stopped",y["status"]=="on_air" and y["since"]==since,(y["status"],y["since"],since))
r=c.put(f"{S}/lives/{tw['id']}",{**tw,"together":"whatever"}); check("only yes, no or as usual",r["together"]=="",r)
for l in (yt,tw,fb): c.delete(f"{S}/lives/{l['id']}")
c.put(S+"/video",{"one_video":False}); [p.kill() for p in srv]; done()
