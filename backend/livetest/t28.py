"""What each platform receives: the size, the weight, the sound and the distance between complete pictures it asks for."""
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
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
for l in c.get(S+"/lives"): c.delete(f"{S}/lives/{l['id']}")
info={p["type"]:p for p in c.get(S+"/video")["platforms"]}
check("every platform offers all its qualities, down to 360p",all([q["id"] for q in p["qualities"]][-3:]==["720","480","360"] for p in info.values()) and info["youtube"]["qualities"][0]["id"]=="2160",info)
SHORT={"2160":(3840,2160),"1440":(2560,1440),"1080":(1920,1080),"720":(1280,720),"480":(854,480),"360":(640,360)}
# Only the ones without a fixed address: the others would go to the real platform.
for i,(name,q) in enumerate((("instagram","720"),("instagram","1080"),("telegram","720"),("kick","1080"),("tiktok","360"),("custom","1440"),("custom","2160"))):
    p=info[name]; want=next(x for x in p["qualities"] if x["id"]==q); port=1946+i; f=f"/tmp/p{i}.flv"; tag=f"{name} {q}"
    srv=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","60","-i",f"rtmp://0.0.0.0:{port}/live/x","-t","16","-c","copy",f],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(1)
    l=c.post(S+"/lives",{"platform":name,"address":f"rtmp://{ME}:{port}/live","key":"x","shape":p["shape"],"quality":q})
    ok=wait(lambda: srv.poll() is not None,90); srv.kill(); c.delete(f"{S}/lives/{l['id']}")
    check(f"{tag}: received",ok,l)
    if not ok: continue
    ff=lambda k,*a: subprocess.run(["ffprobe","-v","error","-select_streams",k,*a,"-of","csv=p=0",f],capture_output=True,text=True).stdout.split()
    v=[x.split(",") for x in ff("v","-show_entries","packet=pts_time,size,flags")]; a=[x.split(",") for x in ff("a","-show_entries","packet=pts_time,size")]
    per=lambda l: [round(sum(int(x[1]) for x in l if t<=float(x[0])<t+2)*8/2000) for t in range(4,14,2)]
    V,A=per(v),per(a); w,h=SHORT[q] if p["shape"]=="horizontal" else SHORT[q][::-1]
    print("   ",tag,"video",V,"sound",A)
    keys=[float(x[0]) for x in v if "K" in x[2]]; gaps=[y-x for x,y in zip(keys,keys[1:])]
    check(f"{tag}: size and pictures a second",ff("v","-show_entries","stream=width,height,r_frame_rate")==[f"{w},{h},30/1"],ff("v","-show_entries","stream=width,height,r_frame_rate"))
    check(f"{tag}: never over {want['video']} kbps"+(" and never under" if p.get("steady") else ""),all(x<want["video"]*1.12 for x in V) and (not p.get("steady") or all(x>want["video"]*.88 for x in V)),V)
    check(f"{tag}: sound",ff("a","-show_entries","stream=codec_name,sample_rate,channels")==[f"aac,{p.get('rate') or 48000},2"] and all(want["audio"]*.7<x<want["audio"]*1.15 for x in A),(A,want["audio"]))
    check(f"{tag}: complete pictures",gaps and max(gaps)<(1.05 if p.get("seconds") else 2.05),gaps)
done()
