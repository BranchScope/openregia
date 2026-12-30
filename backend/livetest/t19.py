"""Live video: the station goes out on a platform (RTMP) and on its public page, tracks with a video show it, the key stays secret."""
from lib import *
import re, uuid
c=admin(); S="/api/stations/demo"; ME="openregia-ci-tool"; KEY="secret-key-42"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def ff(*a,t=90): return subprocess.run(["ffmpeg","-hide_banner","-y",*a],capture_output=True,text=True,timeout=t)
def probe(f):
    r=json.loads(subprocess.run(["ffprobe","-v","error","-show_streams","-of","json",f],capture_output=True,text=True,timeout=60).stdout or "{}")
    return {s["codec_type"]:s for s in r.get("streams",[])}
def platform(port): return subprocess.Popen(["ffmpeg","-hide_banner","-y","-listen","1","-timeout","60","-i",f"rtmp://0.0.0.0:{port}/live/{KEY}","-t","12","-c","copy",f"/tmp/live{port}.flv"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
def red(f,at): # how red the middle of the picture is
    b=subprocess.run(["ffmpeg","-v","error","-ss",str(at),"-i",f,"-frames:v","1","-vf","crop=iw/4:ih/4,scale=1:1","-f","rawvideo","-pix_fmt","rgb24","-"],capture_output=True,timeout=60).stdout
    return len(b)>=3 and b[0]>150 and b[1]<50 and b[2]<50, list(b[:3])

print("== a track with a video")
for q in ("film","Busy"):
    for m in (c.get(S+"/media?q="+q) or {}).get("files",[]): c.delete(f"{S}/media/{m['id']}") # from a run before this one
ff("-f","lavfi","-i","color=red:s=640x360:r=25","-f","lavfi","-i","sine=880","-t","40","-c:v","libx264","-preset","ultrafast","-pix_fmt","yuv420p","-c:a","aac","-metadata","title=Red film","-metadata","artist=Test band","/tmp/film.mp4")
b=open("/tmp/film.mp4","rb").read()
r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"film.mp4","dir":""}),raw=b); check("uploaded",c.status==200,r)
film=wait(lambda: next((m for m in (c.get(S+"/media?q=Red+film") or {}).get("files",[]) if m["title"]=="Red film"),None),40)
check("it is known to have a video, and a picture of it is the cover",film and film["has_video"] and film["art_updated_at"]>0,film)

print("== a platform")
r=c.post(S+"/lives",{"name":"Wrong","platform":"custom","address":"http://example.test","key":"x"}); check("only RTMP addresses",c.status==400,r)
r=c.post(S+"/lives",{"name":"Tube","platform":"youtube","key":""}); check("the key is needed",c.status==400,r)
p=platform(1935); time.sleep(1)
l=c.post(S+"/lives",{"name":"My platform","platform":"custom","address":f"rtmp://{ME}:1935/live","key":KEY,"shape":"horizontal","quality":"720","is_enabled":True}); check("added",c.status in (200,201),l)
mine=lambda: next(x for x in c.get(S+"/lives") if x["id"]==l["id"])
check("on air there",wait(lambda: mine()["status"]=="on_air",40),mine()); check("the key never comes back",KEY not in json.dumps([l,c.get(S+"/lives")]))
p.wait(90); s=probe("/tmp/live1935.flv"); v=s.get("video",{}); check("720p with sound",v.get("codec_name")=="h264" and v.get("width")==1280 and s.get("audio",{}).get("codec_name")=="aac",s)
m=re.search(r"mean_volume: (-?[\d.]+)",ff("-i","/tmp/live1935.flv","-af","volumedetect","-f","null","-").stderr); check("the music can be heard",m and float(m[1])>-50,m and m[0])
r=wait(lambda: mine()["status"]=="error",60); check("when the platform hangs up it says so, without the key",r and mine()["error"] and KEY not in mine()["error"],mine())
p=platform(1935); check("and it goes back by itself",wait(lambda: mine()["status"]=="on_air",70),mine()); p.kill()
c.put(f"{S}/lives/{l['id']}",{**mine(),"is_enabled":False}); check("turned off",wait(lambda: mine()["status"]=="off",20),mine())
r=c.put(f"{S}/lives/{l['id']}",{**mine(),"address":f"rtmp://{ME}:1936/live","shape":"vertical","quality":"480"}); check("another address wants the key again",c.status==400 and "again" in json.dumps(r),(c.status,r))
r=c.put(f"{S}/lives/{l['id']}",{**mine(),"address":f"rtmp://{ME}:1936/live","key":KEY,"shape":"vertical","quality":"480"}); check("with the key it moves",c.status==200,(c.status,r))

print("== the video of the track, vertical")
c.post(f"{S}/media/{film['id']}/queue?when=next"); check("queued",c.status in (200,201,204),c.status)
now=lambda: (c.get("/api/public/demo/nowplaying").get("now") or {}).get("title")
def skip():
    if now()=="Red film": return True
    c.post(S+"/skip"); time.sleep(4); return now()=="Red film"
check("the film is on air",wait(skip,60),now())
p=platform(1936); time.sleep(1); c.put(f"{S}/lives/{l['id']}",{**mine(),"is_enabled":True}); p.wait(90)
v=probe("/tmp/live1936.flv").get("video",{}); check("vertical",v.get("width")==480 and v.get("height")>=848,v); check("the film can be seen",red("/tmp/live1936.flv",9)[0],red("/tmp/live1936.flv",9))
c.delete(f"{S}/lives/{l['id']}")

print("== Telegram: 1280x720 as it shows it, with more bits than usual because it compresses it again")
ff("-f","lavfi","-i","mandelbrot=s=1280x720:r=30:start_scale=1.2:end_pts=400","-f","lavfi","-i","anoisesrc=c=pink:a=0.4,tremolo=f=0.7:d=0.9","-t","50","-vf","noise=alls=14:allf=t","-c:v","libx264","-preset","ultrafast","-crf","24","-pix_fmt","yuv420p","-c:a","aac","-metadata","title=Busy film","/tmp/busy.mp4")
b=open("/tmp/busy.mp4","rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"busy.mp4","dir":""}),raw=b)
busy=wait(lambda: next((m for m in c.get(S+"/media?q=Busy+film").get("files",[]) if m["title"]=="Busy film"),None),40)
l=c.post(S+"/lives",{"platform":"telegram","address":f"rtmp://{ME}:1937/live","key":KEY,"is_enabled":False}); check("720p, what Telegram shows",l.get("quality")=="720",l)
r=c.post(S+"/lives",{"platform":"telegram","address":f"rtmp://{ME}:1937/live","key":KEY,"quality":"1440","shape":"vertical","is_enabled":False}); check("no more than it takes, never vertical",r.get("quality")=="720" and r.get("shape")=="horizontal",r); c.delete(f"{S}/lives/{r['id']}")
p=platform(1937); time.sleep(1); c.put(f"{S}/lives/{l['id']}",{**mine(),"is_enabled":True}); check("on air",wait(lambda: mine()["status"]=="on_air",40),mine()); p.kill(); p.wait()
c.post(f"{S}/media/{busy['id']}/queue?when=now"); check("the busy film is on air",wait(lambda: now()=="Busy film",25),now()); p=platform(1937); p.wait(90)
k=[x.split(",") for x in subprocess.run(["ffprobe","-v","error","-show_entries","packet=codec_type,pts_time,dts_time,size,flags","-of","csv=p=0","/tmp/live1937.flv"],capture_output=True,text=True).stdout.split()]
k=[(x[0],float(x[1]),float(x[2]),int(x[3]),x[4]) for x in k]; keys=[x[1] for x in k if x[0]=="video" and "K" in x[4]]; at=sorted((x[2],x[3]) for x in k)
heavy=max(sum(s for u,s in at if t<=u<t+1) for t,_ in at)//1024
check("a complete picture every second",len(keys)>8 and all(abs(b-a-1)<0.05 for a,b in zip(keys,keys[1:])),keys); check("pictures only go forward",all(x[1]==x[2] for x in k if x[0]=="video"))
check("the seconds weigh the same, more or less",500<heavy<850,f"{heavy} KB"); print("   the heaviest second weighs",heavy,"KB")
a=[x[1] for x in k if x[0]=="audio"]; check("the sound has no holes",all(b-a<0.03 for a,b in zip(a,a[1:])),len(a)); s=probe("/tmp/live1937.flv"); check("720p, stereo",s["video"]["height"]==720 and s["audio"]["channels"]==2,s)
c.delete(f"{S}/lives/{l['id']}")

print("== the other kinds of video files")
for kind,codecs in (("mkv",["-c","copy"]),("mov",["-c","copy"]),("webm",["-c:v","libvpx","-deadline","realtime","-cpu-used","8","-b:v","300k","-c:a","libopus"])):
    name="Film in "+kind; ff("-i","/tmp/film.mp4",*codecs,"-metadata","title="+name,f"/tmp/film.{kind}"); b=open(f"/tmp/film.{kind}","rb").read()
    c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"film.{kind}","dir":""}),raw=b)
    m=wait(lambda: next((m for m in c.get(S+"/media?q=Film+in+"+kind).get("files",[]) if m["title"]==name),None),40); check(kind+": it has a video",m and m["has_video"],m)
    if m: c.post(f"{S}/media/{m['id']}/queue?when=now"); r=wait(lambda: now()==name,25); time.sleep(5); check(kind+": the radio plays it",r and now()==name,now())

print("== the public page")
np=lambda: c.get("/api/public/demo/nowplaying"); check("off by default",not np().get("video_url")); c.get("/hls/demo/video.m3u8"); check("and the address does not answer",c.status==404,c.status)
c.put(S+"/video",{"page":True,"page_server":True,"page_quality":"360"}); check("turned on",c.status==200,c.status); check("the page knows",wait(lambda: np().get("video_url"),10),np().get("video_url"))
get=lambda: C().req("GET","/hls/demo/video.m3u8"); check("the stream starts",wait(lambda: b".m3u8" in get() or b".ts" in get(),40),get())
wait(lambda: "ilm" not in (now() or ""),70); time.sleep(8) # the films of before are over
r=ff("-t","6","-i",f"http://{HOST}:8080/hls/demo/video.m3u8","-c","copy","/tmp/page.ts"); s=probe("/tmp/page.ts"); check("360p with sound",s.get("video",{}).get("height")==360 and "audio" in s,r.stderr[-300:])
b=subprocess.run(["ffmpeg","-v","error","-i","/tmp/page.ts","-frames:v","1","-vf","crop=4:4:4:4,scale=1:1","-f","rawvideo","-pix_fmt","rgb24","-"],capture_output=True).stdout; check("the color is the one of the station",len(b)>=3 and all(abs(x-y)<8 for x,y in zip(b,(0xe4,0x57,0x2e))),list(b[:3]))
i=c.get(S+"/video"); check("the server keeps up",i["late"]==0,i["late"]); check("no key in the settings",KEY not in json.dumps(i))
for shape,w in (("horizontal",1280),("vertical",720)):
    j=c.get(S+"/video/preview?shape="+shape); open("/tmp/p.jpg","wb").write(j); check("preview "+shape,probe("/tmp/p.jpg")["video"]["width"]==w)
c.put(S+"/video",{"page":False}); check("off again",not np().get("video_url")); done()
