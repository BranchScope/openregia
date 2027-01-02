"""t161.py: the graphics card of the server makes the live videos. Without one (the usual case) it checks that turning it on is refused and that the processor
goes on. With one (docker run --gpus all), that the picture passes from the card to the processor and back while the platform notices nothing.
"t161.py hold 1080 60 120" keeps one live on air for so many seconds: to look at the processor from outside, or to kill the encoder of the card."""
from lib import *
c=admin(); S="/api/stations/demo"; ME="openregia-ci-tool"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
card=lambda: c.get(S+"/video")["card"]
for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
def platform(port,f): p=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-nostdin","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{port}/live/x","-c","copy",f],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(1); return p
def live(port,quality="1080",frames=""): return c.post(S+"/lives",{"name":"Card","platform":"custom","address":f"rtmp://{ME}:{port}/live","key":"x","quality":quality,"frames":frames})
state=lambda: [x["status"] for x in c.get(S+"/lives")]
if "hold" in sys.argv:
    q,fps,sec=sys.argv[sys.argv.index("hold")+1:][:3]; p=platform(1971,"/tmp/card.flv"); l=live(1971,q,"" if fps=="30" else fps); wait(lambda: state()==["on_air"]); print("on air",card()); time.sleep(int(sec))
    print("card",card()); print("state",state(),"platform still there:",p.poll() is None); c.delete(f"{S}/lives/{l['id']}"); time.sleep(2); p.terminate(); p.wait(); sys.argv.append("look")
def look(f,fps):
    v=json.loads(subprocess.run(["ffprobe","-v","error","-select_streams","v","-show_entries","stream=width,height,profile:packet=pts_time,flags,size","-of","json",f],capture_output=True,text=True).stdout)
    t=sorted(float(p["pts_time"]) for p in v["packets"]); d=[b-a for a,b in zip(t,t[1:])]; k=[float(p["pts_time"]) for p in v["packets"] if "K" in p["flags"]]
    gone=sum(x>1.6/fps for x in d); rate=sum(int(p["size"]) for p in v["packets"])*8/(t[-1]-t[0])/1e6
    print(f"   {v['streams'][0]}, {len(t)} frames in {t[-1]-t[0]:.1f} s, longest wait {max(d)*1000:.0f} ms, {gone} holes, key frames every {max(b-a for a,b in zip(k,k[1:])):.1f} s at most, {rate:.1f} Mbit/s")
    bad=subprocess.run(["ffmpeg","-v","error","-i",f,"-map","0:v","-f","null","-"],capture_output=True,text=True).stderr
    return dict(stream=v["streams"][0],long=max(d),gone=gone,keys=max(b-a for a,b in zip(k,k[1:])),bad=bad,rate=(len(t)-1)/(t[-1]-t[0]))
if "look" in sys.argv: print(look("/tmp/card.flv",float(sys.argv[3] if len(sys.argv)>3 and sys.argv[3].isdigit() else 30))); sys.exit()

print("== the card"); c.put("/api/system/card",{"on":False}); k=card(); check("off, off the shelf",not k["on"] and not k["makes"],k)
r=c.put("/api/system/card",{"on":True})
if c.status!=200:
    check("no card works here: refused with a reason",c.status==400 and "card" in r["error"].lower(),(c.status,r)); check("   and it stays off",not card()["on"],card())
    p=platform(1971,"/tmp/card.flv"); l=live(1971); check("the processor makes the video",wait(lambda: state()==["on_air"]),state()); time.sleep(15); c.delete(f"{S}/lives/{l['id']}"); time.sleep(2); p.terminate(); p.wait()
    x=look("/tmp/card.flv",30); check("   and it is fine",x["bad"]=="" and x["gone"]==0,x); done(); sys.exit()
k=card(); check("tried and turned on",k["on"] and k["works"] and k["card"],k); print("   ",k)
p=platform(1971,"/tmp/card.flv"); l=live(1971); check("a live at 1080p",wait(lambda: state()==["on_air"]),state()); check("   the card makes it",wait(lambda: card()["makes"],30),card()); time.sleep(20)
c.put("/api/system/card",{"on":False}); check("turned off while it is live",c.status==200 and not card()["makes"],card()); time.sleep(20); check("   the live goes on, with the processor",state()==["on_air"] and p.poll() is None,state())
c.put("/api/system/card",{"on":True}); check("turned on again",wait(lambda: card()["makes"],40),card()); time.sleep(20); check("   still the same live",state()==["on_air"] and p.poll() is None,state())
c.delete(f"{S}/lives/{l['id']}"); time.sleep(2); p.terminate(); p.wait(); x=look("/tmp/card.flv",30)
check("one picture from the beginning to the end, with no frame missing",x["bad"]=="" and x["gone"]==0 and x["long"]<.1,x); check("   1920x1080, and a key frame as often as the platforms want",x["stream"]["width"]==1920 and x["keys"]<=4.1,x)
c.put("/api/system/card",{"on":False}); done()
