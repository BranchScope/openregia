"""Somebody taken off the staff while they are live from the browser, with the page open: they leave the air, and what happens in the studio is no longer told to them."""
from lib import *
import asyncio, threading, websockets
c=admin(); S="/api/stations/demo"; P="/api/public/demo"
def wait(f,t=15,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
live=lambda: (c.get(S+"/overview").get("live") or {}).get("name")
for u in c.get("/api/users"):
    if u["email"]=="t89@example.test": c.delete(f"/api/users/{u['id']}")
for r in c.get("/api/roles"):
    if r["name"]=="T89": c.delete(f"/api/roles/{r['id']}")
st=c.get(S); c.put(S,{"enable_streamers":True,"enable_messages":True}); wait(lambda: c.get(S+"/overview")["status"]["running"],40)
role=c.post("/api/roles",{"name":"T89","global":[],"stations":[{"station_id":st["id"],"actions":["view","studio"]}]}); u=c.post("/api/users",{"name":"T89","email":"t89@example.test","password":"t89-long-enough","role_ids":[role["id"]]})
w=C(); w.post("/api/auth/login",{"email":"t89@example.test","password":"t89-long-enough"}); check("signed in",w.get(S+"/overview").get("status"),w.status)
heard=[]
def page():
    k=http.client.HTTPConnection(HOST,8080,timeout=120); k.request("GET",S+"/events",headers={"Cookie":w.ck}); r=k.getresponse()
    try:
        while True:
            l=r.readline()
            if not l: break
            heard.append(l.decode())
    except OSError: pass
threading.Thread(target=page,daemon=True).start()
async def air():
    async with websockets.connect(f"ws://{HOST}:8080{S}/studio/live",additional_headers={"Cookie":w.ck},max_size=None) as k:
        await k.send(json.dumps({"type":"hello"})); p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=90","-c:a","libopus","-b:a","96k","-f","webm","-cluster_time_limit","300","-",stdout=asyncio.subprocess.PIPE,stderr=asyncio.subprocess.DEVNULL)
        try:
            while (b:=await p.stdout.read(4096)): await k.send(b)
        finally: p.kill()
def go():
    try: asyncio.run(air())
    except Exception: pass
threading.Thread(target=go,daemon=True).start(); check("live from the browser",wait(live,30),live())
say=lambda x: C().post(P+"/messages",{"name":"Ann","text":x}); told=lambda x: any(x in l for l in heard)
say("first hello"); check("the studio reads the messages",wait(lambda: told("first hello")),heard[-4:])
r=c.put(f"/api/roles/{role['id']}",{"name":"T89","global":[],"stations":[{"station_id":st["id"],"actions":["view","studio"]}]}); time.sleep(3); check("a role that stays the same does not touch the show",live(),(c.status,r,live()))
time.sleep(18); c.put(f"/api/users/{u['id']}",{"role_ids":[]}); check("taken off the staff: no longer live",c.status==200 and wait(lambda: not live(),8),(c.status,live()))
say("second hello"); time.sleep(3); check("nor are the messages told to them",not told("second hello")); w.get(S+"/overview"); check("as for everything else",w.status==403,w.status)
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{role['id']}"); done()
