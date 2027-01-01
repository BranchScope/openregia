"""Live videos drawn by the server, while 1.x gives way to 2.0: each platform must stay on the connection it has. lives.py open|back, called by onto.sh"""
from lib import *
import re
S="/api/stations/demo"; PORTS={"steady":1951,"free":1952}; c=admin() # Twitch wants the same weight all the time, YouTube does not
def wait(f,t=90):
    e=time.time()+t
    while time.time()<e and not f(): time.sleep(.5)
    return f()
lives=lambda: {x["name"]:x for x in c.get(S+"/lives")}
visits=lambda n: [json.loads(l) for l in open(f"/tmp/t73-{n}.log")]
on=lambda: wait(lambda: all(x["status"]=="on_air" for x in lives().values()))
if sys.argv[1]=="open":
    for x in lives().values(): c.delete(f"{S}/lives/{x['id']}")
    for n,p in PORTS.items():
        open(f"/tmp/t73-{n}.log","w").close(); subprocess.Popen([sys.executable,"/t/t73.py","platform",n,str(p)],stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,start_new_session=True)
    c.put(S+"/video",{"one_video":False}); c.post(S+"/start")
    for n,p in (("steady","twitch"),("free","youtube")): c.post(S+"/lives",{"platform":p,"name":n,"quality":"480","key":"x"})
    check("on air",on(),lives()); time.sleep(15)
else:
    time.sleep(5); check("still on air",on(),lives()); time.sleep(20)
    for n in PORTS: v=max(x["n"] for x in visits(n)); check(f"{n}: on the connection of before",v==1 and not [x for x in visits(n) if x["what"]=="out"],visits(n))
    for x in lives().values(): c.delete(f"{S}/lives/{x['id']}")
    time.sleep(8)
    for n in PORTS:
        f=f"/tmp/t73-{n}-1.flv"; r=json.loads(subprocess.run(["ffprobe","-v","error","-show_entries","packet=codec_type,pts_time","-of","json",f],capture_output=True,text=True).stdout)
        for k in ("video","audio"): t=[float(p["pts_time"]) for p in r["packets"] if p["codec_type"]==k]; d=[b-a for a,b in zip(t,t[1:])]; check(f"{n}: {k} without a hole in {t[-1]-t[0]:.0f} s",max(d)<.15 and min(d)>0,(max(d),min(d)))
        p=subprocess.run(["ffmpeg","-hide_banner","-nostats","-i",f,"-f","null","-"],capture_output=True,text=True).stderr; bad=[l for l in p.splitlines() if re.search(r"error|corrupt|invalid|non.?monoton|missing|could not",l,re.I)]; check(f"{n}: a player has nothing to complain about",not bad,bad[:3])
done()
