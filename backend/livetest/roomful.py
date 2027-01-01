"""The listeners' room with a thousand people: python3 roomful.py [people] [messages a second] [seconds of each part]. The pages are open and hear the news, some people write, and three listeners tell whether the sound arrives on time. Not part of the tests: it measures."""
from lib import *
import asyncio, random, threading
N=int((sys.argv+["1000"])[1]); RATE=float((sys.argv+["","10"])[2]) if len(sys.argv)>2 else 10; SECS=int(sys.argv[3]) if len(sys.argv)>3 else 60
c=admin(); c.put("/api/settings",{"trust_proxy":True}); S="/api/stations/demo"; P="/api/public/demo"; c.put(S,{"enable_public_page":True}); c.put(S+"/room/settings",{"enabled":True,"free":True,"slow":0,"keep":1,"words":["nope"]}); c.post(S+"/room/empty"); c.post(S+"/start")
mount=c.get(P+"/nowplaying")["mounts"][0]["url"]; net=lambda i: f"198.18.{i//250}.{i%250+1}"
gaps=[]; stop=False
def listen(i): # the longest wait for the next piece of sound, second by second
    k=http.client.HTTPConnection(HOST,8080,timeout=30); k.request("GET",urllib.parse.urlparse(mount).path,headers={"X-Forwarded-For":net(20000+i)}); r=k.getresponse(); last=time.time()
    while not stop:
        b=r.read1(4096); now=time.time()
        if not b: gaps.append((now,99)); return
        gaps.append((now,now-last)); last=now
for i in range(3): threading.Thread(target=listen,args=(i,),daemon=True).start()
heard={}; sent={}; open_=0
async def page(i,ready):
    global open_
    r,w=await asyncio.open_connection(HOST,8080); w.write(f"GET {P}/events HTTP/1.1\r\nHost: {HOST}\r\nX-Forwarded-For: {net(i)}\r\n\r\n".encode()); typ=b""; open_+=1
    try:
        while True:
            l=await r.readline()
            if not l: break
            if l.startswith(b"event:"): typ=l[7:].strip()
            elif l.startswith(b"data:"):
                if typ==b"build": ready.release()
                if typ==b"room":
                    now=time.time()
                    for x in json.loads(l[5:]).get("add",[]): heard.setdefault(x["id"],[]).append(now)
    finally: open_-=1; w.close()
async def call(path,body=None,i=0):
    r,w=await asyncio.open_connection(HOST,8080); b=json.dumps(body).encode() if body is not None else b""; w.write(f"{'POST' if body is not None else 'GET'} {path} HTTP/1.1\r\nHost: {HOST}\r\nX-OpenRegia: 1\r\nX-Forwarded-For: {net(i)}\r\nContent-Type: application/json\r\nContent-Length: {len(b)}\r\nConnection: close\r\n\r\n".encode()+b); t=await r.read(); w.close(); h,_,d=t.partition(b"\r\n\r\n")
    if b"chunked" in h.lower():
        o=b""
        while d:
            n,_,d=d.partition(b"\r\n"); n=int(n,16)
            if not n: break
            o+=d[:n]; d=d[n+2:]
        d=o
    return int(h.split()[1]),d
pc=lambda l,p: sorted(l)[min(len(l)-1,int(len(l)*p))] if l else 0
def mark(name,t):
    g=[x for at,x in gaps if at>=t]; print(f"MARK {name} {time.time():.1f} pages={open_} longest wait for the sound={max(g or [0])*1000:.0f} ms",flush=True)
async def main():
    global stop
    await asyncio.sleep(8); t=time.time(); print(f"MARK start {t:.1f}",flush=True); await asyncio.sleep(SECS); mark("only the radio",t)
    t=time.time(); ready=asyncio.Semaphore(0); pages=[asyncio.create_task(page(i,ready)) for i in range(N)]
    for _ in range(N): await ready.acquire()
    print(f"{N} pages open in {time.time()-t:.1f} s"); t=time.time(); await asyncio.sleep(SECS); mark("everybody here, nobody writes",t)
    keys=[json.loads((await call(P+"/room/enter",{"nick":f"Person {i} x"},i))[1])["key"] for i in range(100)]
    t=time.time(); n=0; bad=0; took=[]
    async def say(n):
        nonlocal bad
        a=time.time(); s,d=await call(P+"/room/messages",{"key":keys[n%100],"text":f"message number {n}, more or less as long as people write"},n%100); took.append(time.time()-a)
        if s==200: sent[json.loads(d)["id"]]=a
        else: bad+=1
    jobs=[]
    while time.time()<t+SECS: jobs.append(asyncio.create_task(say(n))); n+=1; await asyncio.sleep(1/RATE)
    await asyncio.gather(*jobs); await asyncio.sleep(3); mark(f"{RATE:.0f} messages a second",t)
    late=[x-sent[i] for i,l in heard.items() if i in sent for x in l]; print(f"{len(sent)} messages, {bad} refused; each answered in {pc(took,.5)*1000:.0f} ms (95 in 100 within {pc(took,.95)*1000:.0f}); read by everybody: {sum(len(heard.get(i,[]))==N for i in sent)}; on the pages after {pc(late,.5):.2f} s, 95 in 100 within {pc(late,.95):.2f}, the last after {max(late or [0]):.2f} s",flush=True)
    t=time.time(); l=await asyncio.gather(*[call(P+"/room",None,i) for i in range(N)]); print(f"{N} people who open the room together: all served in {time.time()-t:.2f} s, {sum(s!=200 for s,_ in l)} refused"); await asyncio.sleep(5); mark("all in together",t)
    stop=True
    for x in pages: x.cancel()
asyncio.run(main()); c.put(S+"/room/settings",{"enabled":False}); c.post(S+"/room/empty"); c.put("/api/settings",{"trust_proxy":False})
