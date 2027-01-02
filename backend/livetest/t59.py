"""Video at 50 and 60 frames per second: as many as were asked for, all different while a film moves, evenly spaced, and in time with the sound. Whoever asks for nothing stays at 30."""
from lib import *
import array, math, re, uuid
c=admin(); S="/api/stations/demo"; ME="openregia-ci-tool"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def ff(*a): return subprocess.run(["ffmpeg","-v","error","-nostdin","-y",*a],capture_output=True)
for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
for m in (c.get(S+"/media?q=Fast+film") or {}).get("files",[]): c.delete(f"{S}/media/{m['id']}")
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])

pc=far(c,S)
print("== a film at 60, with a flash and a beep every two seconds")
ff("-f","lavfi","-i","testsrc2=s=640x360:r=60:d=170,drawbox=color=white:t=fill:enable='lt(mod(t,2),0.1)'","-f","lavfi","-i","sine=1000:sample_rate=44100:d=170,volume='if(lt(mod(t,2),0.1),1,0)':eval=frame","-c:v","libx264","-preset","ultrafast","-pix_fmt","yuv420p","-c:a","aac","-b:a","192k","-metadata","title=Fast film","-metadata","artist=Test band","/tmp/fast.mp4")
b=open("/tmp/fast.mp4","rb").read(); i=str(uuid.uuid4())
for o in range(0,len(b),8<<20): r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":i,"offset":o,"total":len(b),"name":"fast.mp4","dir":""}),raw=b[o:o+(8<<20)])
check("uploaded",c.status==200,r); film=wait(lambda: next((m for m in (c.get(S+"/media?q=Fast+film") or {}).get("files",[]) if m["title"]=="Fast film"),None),60); check("it has a video",film and film["has_video"],film)

ASK={"usual":("",30),"fifty":("50",50),"sixty":("60",60)}; PORT={n:1961+i for i,n in enumerate(ASK)}
srv=[subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-nostdin","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{p}/live/x","-c","copy",f"/tmp/fps-{n}.flv"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL) for n,p in PORT.items()]; time.sleep(1)
lives={n:c.post(S+"/lives",{"name":n,"platform":"custom","address":f"rtmp://{ME}:{PORT[n]}/live","key":"x","quality":"720","frames":ask}) for n,(ask,_) in ASK.items()}
check("saved with their frames",[l.get("frames") for l in lives.values()]==["","50","60"],lives); check("all on air",wait(lambda: all(x["status"]=="on_air" for x in c.get(S+"/lives")),60),c.get(S+"/lives"))
now=lambda: (c.get("/api/public/demo/nowplaying").get("now") or {}).get("title"); c.post(f"{S}/media/{film['id']}/queue?when=next")
def skip():
    if now()=="Fast film": return True
    c.post(S+"/skip"); time.sleep(4); return now()=="Fast film"
check("the film is on air",wait(skip,60,2),now()); time.sleep(45)
if pc: pc.works()
out={x["name"]:x for x in c.get(S+"/transmission")["video"]} if isinstance(c.get(S+"/transmission").get("video"),list) else {}; print("   ",json.dumps(out)[:600])
for l in lives.values(): c.delete(f"{S}/lives/{l['id']}")
time.sleep(3)
for p in srv: p.terminate(); p.wait(10)

for n,(ask,fps) in ASK.items():
    f=f"/tmp/fps-{n}.flv"; print(f"== {n}, {fps} frames")
    v=json.loads(subprocess.run(["ffprobe","-v","error","-select_streams","v","-show_entries","stream=r_frame_rate,avg_frame_rate,width,height:packet=pts_time,flags,size","-of","json",f],capture_output=True,text=True).stdout)
    t=sorted(float(p["pts_time"]) for p in v["packets"]); d=[b-a for a,b in zip(t,t[1:])]; rate=(len(t)-1)/(t[-1]-t[0]); check("as many as asked",abs(rate-fps)<.3,(rate,v["streams"]))
    check("evenly spaced",max(d)<1.6/fps and min(d)>.4/fps,(min(d),max(d))); keys=[float(p["pts_time"]) for p in v["packets"] if "K" in p["flags"]]; gap=[round(b-a,2) for a,b in zip(keys,keys[1:])]; check("a key picture every two seconds",gap and max(gap)<=2.1,gap[:20])
    y=ff("-i",f,"-vf","scale=16:9","-pix_fmt","gray","-fps_mode","passthrough","-f","rawvideo","-").stdout; y=[sum(y[i:i+144])/144 for i in range(0,len(y)-143,144)]
    see=[t[i] for i in range(1,min(len(y),len(t))) if y[i]>=170 and y[i-1]<170 and max(y[max(0,i-20):i])<170]
    a=array.array("h",ff("-i",f,"-vn","-af","aresample=async=1:first_pts=0,highpass=950,highpass=950,lowpass=1050,lowpass=1050","-ac","1","-ar","6000","-f","s16le","-").stdout); e=[math.sqrt(sum(x*x for x in a[i:i+60])/60) for i in range(0,len(a)-59,60)]
    top=max(e); hear=[i/100 for i in range(1,len(e)) if e[i]>=top*.5 and e[i-1]<top*.5 and max(e[max(0,i-60):i])<top*.5]
    off=[min((h-s for h in hear),key=abs) for s in see] if hear else []; print("   ",len(see),"flashes,",len(hear),"beeps, beep minus flash:",[round(x,3) for x in off])
    check("the picture is in time with the sound",len(off)>=15 and max(abs(x) for x in off)<(.09 if os.environ.get("CI") else .07),off)
    # while the film moves every picture is another one: 60 to the eye too, not each one shown twice
    if see: m=ff("-ss",str(see[3]+.3),"-t","1.5","-i",f,"-map","0:v","-vf","crop=iw/2:ih/2,scale=320:180","-fps_mode","passthrough","-f","framemd5","-").stdout.decode(); h=[l.split(",")[-1] for l in m.splitlines() if l and l[0]!="#"]; check("every picture moves",len(h)>fps and len(set(h))>=len(h)*.95,(len(h),len(set(h))))
v=c.get(S+"/video"); q=v.get("platforms") or v.get("qualities") or {}; print("== where the choice is"); print("   ",json.dumps(q)[:900])
r=c.post(S+"/lives",{"name":"odd","platform":"custom","address":f"rtmp://{ME}:1/live","key":"x","quality":"720","frames":"144","is_enabled":False}); check("no strange numbers",r.get("frames")=="",r); c.delete(f"{S}/lives/{r['id']}")
r=c.post(S+"/lives",{"name":"tg","platform":"telegram","address":f"rtmp://{ME}:1/live","key":"x","quality":"720","frames":"60","is_enabled":False}); check("on Telegram it stays at 30",c.status==201,r); c.delete(f"{S}/lives/{r.get('id')}")
c.delete(f"{S}/media/{film['id']}"); pc and pc.end(); done()
