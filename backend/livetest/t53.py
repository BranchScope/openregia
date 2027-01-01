"""An update does not interrupt the lives: the platform keeps the same connection, sees the card for a while, then the live again."""
from lib import *
import re
c=admin(); S="/api/stations/demo"; step=sys.argv[1] if len(sys.argv)>1 else "open"; KEEP="/tmp/t53.json"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
    return f()
def take(port,n): return subprocess.Popen(["setsid","ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","100","-progress",f"/tmp/{n}.progress","-stats_period","0.5","-i",f"rtmp://0.0.0.0:{port}/live/x","-c","copy",f"/tmp/{n}.flv"],stdout=subprocess.DEVNULL,stderr=open(f"/tmp/{n}.err","w")).pid
alive=lambda p: os.path.exists(f"/proc/{p}") and "Z" not in open(f"/proc/{p}/stat").read().rsplit(")",1)[1][:3]
lives=lambda: {x["platform"]:x for x in c.get(S+"/lives")}
def on(n=3): return wait(lambda: [x["status"] for x in lives().values()].count("on_air")==n,90)
if step=="open":
    for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
    c.put(S+"/video",{"one_video":False})
    if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
    pids={n:take(p,n) for n,p in (("tw",1951),("yt",1952),("fb",1953))}; time.sleep(1)
    for p,q in (("youtube","720"),("twitch","720"),("facebook","480")): c.post(S+"/lives",{"platform":p,"name":p,"quality":q,"key":"x"})
    check("three on air",on(),lives()); time.sleep(12); json.dump({"pids":pids,"since":{k:v["since"] for k,v in lives().items()},"gone":time.time()},open(KEEP,"w"))
if step in ("back","crash"):
    k=json.load(open(KEEP)); away=time.time()-k["gone"]
    check(f"after {away:.0f} seconds the platforms are still there",all(alive(p) for p in k["pids"].values()),k); check("they are on air",on(),lives())
    check("since before",{n:v["since"][:19] for n,v in lives().items()}=={n:v[:19] for n,v in k["since"].items()},(k["since"],lives())); time.sleep(15); k["gone"]=time.time(); json.dump(k,open(KEEP,"w"))
if step=="end":
    k=json.load(open(KEEP)); 
    for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
    check("goodbye to all",wait(lambda: not any(alive(p) for p in k["pids"].values()),15))
    for n in k["pids"]:
        print("==",n); f=f"/tmp/{n}.flv"; err=open(f"/tmp/{n}.err").read(); check("nothing strange came in",not [l for l in err.splitlines() if "Connection" not in l and "I/O" not in l and "Input/output" not in l],err[:400])
        for kind,most in (("v",0.075),("a",0.075)):
            t=[float(x) for x in subprocess.run(["ffprobe","-v","error","-select_streams",kind,"-show_entries","packet=pts_time","-of","csv=p=0",f],capture_output=True,text=True).stdout.replace(",","").split()]
            d=[b-a for a,b in zip(t,t[1:])]; check(f"{dict(v='pictures',a='sound')[kind]} without a hole in {t[-1]-t[0]:.0f} seconds",len(t)>1000 and max(d)<most and min(d)>0,(len(t),max(d),min(d)))
        o=[int(x) for x in re.findall(r"out_time_us=(\d+)",open(f"/tmp/{n}.progress").read())]; o=o[8:]; low=min(b-a for a,b in zip(o,o[4:])) if len(o)>8 else 0; check("and at the pace of a clock",low>1_000_000,low) # in two seconds, more than one goes by
        p=subprocess.run(["ffmpeg","-hide_banner","-nostats","-i",f,"-vf","freezedetect=n=0.001:d=3","-af","silencedetect=n=-60dB:d=2","-f","null","-"],capture_output=True,text=True).stderr
        bad=[l for l in p.splitlines() if re.search(r"error|corrupt|invalid|non.?monoton|missing",l,re.I)]; check("a player has nothing to complain about",not bad,bad[:3])
        s=[float(x) for x in re.findall(r"silence_duration: ([\d.]+)",p)]; print("   silent for",s); check("silent only after the crash: an update leaves the music on",len(s)==1,s)
        for i,m in enumerate(re.findall(r"silence_start: ([\d.]+)",p)[:1]): subprocess.run(["ffmpeg","-v","error","-y","-ss",str(float(m)+1),"-i",f,"-frames:v","1",f"/tmp/{n}-card.png"])
done()
