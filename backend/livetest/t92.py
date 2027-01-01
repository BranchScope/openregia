"""Three restarts that somebody asked for are not trouble: no holes counted, no warning, and the bots stay in their calls.
   t92.py app, t92.py db: the same for the bots when /tmp/t92.go is there and OpenRegia, or its database, starts again (docker restart)."""
from lib import *
import re, threading
c=admin(); S="/api/stations/demo"; H={"X-Bots-Token":open("/bots/token").read().strip()}; what=(sys.argv[1:] or ["station"])[0]; G="-1001234567890"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
wait(lambda: c.get(S+"/overview")["status"]["running"])
holes=lambda: int(re.search(r"^openregia_sound_holes_total (\d+)",(lambda m: m.decode() if isinstance(m,bytes) else m)(c.get("/api/metrics")),re.M)[1])
for b in c.get(S+"/bots"): c.delete(f"{S}/bots/{b['id']}")
b=c.post(S+"/bots",{"kind":"discord","token":"x"*40}); call=c.post(S+"/calls",{"account_id":b["id"],"place":G,"title":"t92"}); check("a call",call.get("id"),(b,call))
seen=[]; over=threading.Event()
def bots(): # what their program does: it asks, and when nobody answers it asks again
    k=C()
    while not over.is_set():
        try:
            r=k.post("/api/bots/sync",{"accounts":{}},headers=H); n=[len(x["calls"]) for x in r["accounts"]] if k.status==200 else None
        except Exception: k,n=C(),None
        seen.append((round(time.time()-t0,1),n)); time.sleep(.2)
t0=time.time(); threading.Thread(target=bots,daemon=True).start(); check("the bots have it",wait(lambda: seen and seen[-1][1]==[1],5),seen)
if what=="station":
    p=subprocess.Popen(["ffmpeg","-v","error","-i",f"http://{HOST}:8000/demo","-f","null","-"],stdin=subprocess.DEVNULL); time.sleep(12); n=holes()
    for _ in range(3): r=c.post(S+"/restart"); check("restarted",c.status==200,r); wait(lambda: c.get(S+"/overview")["status"]["running"],20,.5); time.sleep(12)
    check("they are not holes",holes()==n,(n,holes())); time.sleep(6); w=[x for x in c.get("/api/system")["warnings"] or [] if x["id"]=="holes"]; check("nor a warning",not w,w); check("who listens is still there",p.poll() is None); p.kill()
else: open("/tmp/t92.go","w").close(); time.sleep(40); os.remove("/tmp/t92.go")
over.set(); bad=[x for x in seen if x[1] is not None and x[1]!=[1]]; print("     asked",len(seen),"times, without an answer",sum(x[1] is None for x in seen)); check("nobody tells the bots to leave",not bad,(len(bad),bad[:5]))
c=admin(); c.delete(f"{S}/bots/{b['id']}"); done()
