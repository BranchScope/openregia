"""The measurements of bench.sh: a station with the same work on every server, and a crowd that listens."""
import asyncio, os, subprocess, sys, time, urllib.parse, uuid
what=sys.argv[1]; RATE=44100
if what=="music": # eight tracks of three minutes: chords, a beat and some noise
    for i in range(8):
        f=f"/music/track{i+1}.mp3"; base=110*2**(i/8)
        if not os.path.exists(f): subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","aevalsrc='"+"|".join("0.2*("+"+".join(f"sin(2*PI*{base*k*d:.2f}*t)/{k}" for k in (1,2,3,4,5,7))+")*(0.5+0.5*exp(-5*mod(t,0.5)))+0.04*(random(0)-0.5)" for d in (1,1.003))+f"':s={RATE}:d=180","-b:a","256k","-metadata",f"title=Track {i+1}","-metadata","artist=Measure",f],check=True)
if what=="setup": # bench.py setup HOST: OpenRegia, 1.x or 2.x
    import lib; from lib import *
    h=sys.argv[2]; c=C(h); c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":PW,"timezone":"UTC","demo":False}); c=admin(h)
    c.post("/api/stations",{"name":"Measure","short_name":"measure"}); S="/api/stations/measure"; st=c.get(S); b=st["broadcast"]
    c.put(S,{"enable_hls":False,"broadcast":{**b,"crossfade_type":"normal","crossfade_seconds":2}})
    m=c.get(S+"/mounts"); c.put(f"{S}/mounts/{m[0]['id']}",{**m[0],"bitrate":192}); [c.delete(f"{S}/mounts/{x['id']}") for x in m[1:]]
    for f in sorted(os.listdir("/music")):
        b=open("/music/"+f,"rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f}),raw=b)
    e=time.time()+120; m=[]
    while time.time()<e and (len(m)<8 or any(not x["length"] for x in m)): time.sleep(1); m=c.get(S+"/media")["files"]
    for p in c.get(S+"/playlists"): c.delete(f"{S}/playlists/{p['id']}")
    p=c.post(S+"/playlists",{"name":"All","type":"default","order":"shuffle","is_enabled":True,"weight":5}); c.post(f"{S}/playlists/{p['id']}/songs",{"ids":[x["id"] for x in m]})
    time.sleep(8); c.post(S+"/restart"); print(h,len(m),"tracks,",[(x["format"],x["bitrate"]) for x in c.get(S+"/mounts")],"HLS",c.get(S)["enable_hls"])
if what=="air": # bench.py air URL: waits until there is sound
    import urllib.request
    while True:
        try:
            if len(urllib.request.urlopen(sys.argv[2],timeout=2).read(20000))==20000: break
        except Exception: time.sleep(.1)
if what=="crowd": # bench.py crowd URL N SECONDS: as many listeners, and what each of them receives
    u=urllib.parse.urlparse(sys.argv[2]); n=int(sys.argv[3]); T=float(sys.argv[4]); got=[0]*n; bad=0
    async def one(i,t):
        global bad
        try:
            await asyncio.sleep(i*5/n); r,w=await asyncio.open_connection(u.hostname,u.port or 80,limit=1<<17)
            w.write(f"GET {u.path} HTTP/1.1\r\nHost: {u.hostname}\r\nUser-Agent: measure/{i}\r\n\r\n".encode()); h=await r.readuntil(b"\r\n\r\n")
            if b" 200 " not in h.split(b"\r\n")[0]: bad+=1; return
            while (left:=t-time.time())>0:
                b=await asyncio.wait_for(r.read(65536),left+1)
                if not b: bad+=1; return
                got[i]+=len(b)
        except asyncio.TimeoutError: pass
        except Exception as e: bad+=1; print(repr(e))
    async def main(): t=time.time()+T; await asyncio.gather(*[one(i,t) for i in range(n)])
    asyncio.run(main()); g=sorted(got); print(f"    {n} listeners, {bad} cut, kbit/s each: {g[0]*8/T/1000:.0f} to {g[-1]*8/T/1000:.0f}")
