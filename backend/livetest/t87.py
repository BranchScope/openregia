"""A DJ who is live when their account is turned off, or deleted."""
from lib import *
c=admin(); S="/api/stations/demo"
def wait(f,t=15,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
live=lambda: (c.get(S+"/overview").get("live") or {}).get("name")
for x in c.get(S+"/streamers"):
    if x["username"] in ("t87a","t87b"): c.delete(f"{S}/streamers/{x['id']}")
c.put(S,{"enable_streamers":True}); wait(lambda: c.get(S+"/overview")["status"]["running"],40)
def go(u):
    d=c.post(S+"/streamers",{"username":u,"display_name":u.upper(),"password":"t87-secret","is_active":True},want=201)
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=120","-c:a","libmp3lame","-b:a","128k","-f","mp3","-content_type","audio/mpeg",f"icecast://{u}:t87-secret@{HOST}:8000/demo"],stderr=subprocess.DEVNULL); check(u+" is live",wait(lambda: live()==u.upper(),30),live()); return d,p
d,p=go("t87a"); r=c.put(f"{S}/streamers/{d['id']}",{**d,"comments":"still a good DJ"}); time.sleep(2); check("changing something else does not touch the show",live()=="T87A",(c.status,live()))
c.put(f"{S}/streamers/{d['id']}",{**d,"is_active":False}); check("turned off: no longer live",wait(lambda: not live(),8),live()); time.sleep(4); check("nor again",not live(),live()); p.terminate(); p.wait(10); c.delete(f"{S}/streamers/{d['id']}"); wait(lambda: not live())
d,p=go("t87b"); c.delete(f"{S}/streamers/{d['id']}"); check("deleted: no longer live",c.status==200 and wait(lambda: not live(),8),(c.status,live())); p.terminate(); p.wait(10); wait(lambda: not live()); done()
