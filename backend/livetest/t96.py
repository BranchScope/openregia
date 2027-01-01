"""The recording of a show, and its video, when the server goes away in the middle: with an update (docker restart) or without a word (docker kill).
   t96.py open, then the restart or the kill, then t96.py back. With a full disk: open, prlimit --fsize=0:unlimited on the program,
   t96.py stop, prlimit --fsize=unlimited, t96.py back."""
from lib import *
c=admin(); S="/api/stations/demo"; KEEP="/tmp/t96.json"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
    return None
rows=lambda: [r for r in c.get(S+"/broadcasts")["rows"] if (r.get("streamer") or {}).get("username")=="t96"]
live=lambda: (c.get(S+"/overview").get("live") or {})
if sys.argv[1]=="open":
    for x in c.get(S+"/streamers"):
        if x["username"]=="t96": c.delete(f"{S}/streamers/{x['id']}")
    b=c.get(S)["broadcast"]; b.update(record_streams=True); c.put(S,{"enable_streamers":True,"broadcast":b}); c.put(S+"/video",{"keep_shows":True,"show_quality":"360"}); wait(lambda: c.get(S+"/overview")["status"]["running"])
    c.post(S+"/streamers",{"username":"t96","password":"sample-t96","display_name":"T96","is_active":True},want=201)
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=600","-c:a","libmp3lame","-b:a","128k","-f","mp3","-content_type","audio/mpeg",f"icecast://t96:sample-t96@{HOST}:8000/demo"],stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,start_new_session=True)
    check("live",wait(live,30)); time.sleep(40); check("still live",live()); json.dump({"id":max(r["id"] for r in rows()),"pid":p.pid},open(KEEP,"w"))
elif sys.argv[1]=="stop": # nothing more can be written: what is there must not go away
    k=json.load(open(KEEP)); time.sleep(5); subprocess.run(["sh","-c",f"kill {k['pid']}"]); check("the show is over",wait(lambda: not live(),30)); time.sleep(15); r=next(r for r in rows() if r["id"]==k["id"]); check("its recording cannot be saved",not r["recording_path"],r)
else:
    k=json.load(open(KEEP)); mine=lambda: next(r for r in rows() if r["id"]==k["id"])
    r=wait(lambda: mine()["ended_at"] and mine()["recording_path"] and mine(),150) or mine(); check("the recording is there",r["recording_path"],r)
    def long(what): b=c.get(f"{S}/broadcasts/{k['id']}/{what}"); open("x","wb").write(b if isinstance(b,bytes) else b""); return float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0","x"],capture_output=True,text=True).stdout.strip() or 0)
    if r["recording_path"]: d=long("audio"); check("as long as the show, or nearly",d>35,d)
    r=wait(lambda: mine()["video_path"] and mine(),60) or mine(); check("and so is the video",r["video_path"],r)
    if r["video_path"]: d=long("video"); check("as long as the show, or nearly",d>25,d)
    c.put(S+"/video",{"keep_shows":False}); subprocess.run(["sh","-c",f"kill {k['pid']} 2>/dev/null"]); wait(lambda: not live())
done()
