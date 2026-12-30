"""External SFTP storage, live from the browser, timed breaks, voice clips, listeners and restart."""
from lib import *
import uuid, asyncio, websockets, threading
from datetime import datetime, timedelta
from zoneinfo import ZoneInfo
c=admin(); S="/api/stations/demo"; os.makedirs("snd",exist_ok=True)
def wait(f,t=25,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
np=lambda: c.get("/api/public/demo/nowplaying")
def rec(sec,out,path="/listen/demo/radio.mp3"): subprocess.run(["ffmpeg","-y","-v","error","-i",f"http://{HOST}:8080{path}","-t",str(sec),"-c","copy",out],timeout=sec+40)
def tone(p,f):
    import array,math
    e=subprocess.run(["ffmpeg","-v","error","-i",p,"-ac","1","-ar","8000","-f","s16le","-"],capture_output=True).stdout; a=array.array("h",e); out=[]
    for i in range(0,len(a)-4000,4000):
        w=a[i:i+4000]; k=2*math.cos(2*math.pi*f/8000); s1=s2=0
        for x in w: s0=x+k*s1-s2; s2=s1; s1=s0
        out.append((s1*s1+s2*s2-k*s1*s2)/len(w)*2/(sum(x*x for x in w) or 1)>.5)
    return out
if len(sys.argv)<2 or "sftp" in sys.argv:
    print("== external SFTP storage")
    for x in c.get("/api/storage"):
        if x["name"].startswith("t9"): c.delete(f"/api/storage/{x['id']}")
    u,p=os.environ.get("SFTP_USER","tester"),os.environ["SFTP_PASS"]
    b={"type":"backup","name":"t9 sftp","adapter":"sftp","path":"music/copies","sftp_host":"openregia-ci-sftp","sftp_port":22,"sftp_user":u,"password":p}
    r=c.post("/api/storage",b); check("it asks to confirm the fingerprint first",c.status==409 and r["code"].startswith("host_key:SHA256:"),(c.status,r)); fp=r["code"][9:]
    r=c.post("/api/storage",{**b,"sftp_host_key":"SHA256:other"}); check("different fingerprint refused",c.status==409,(c.status,r))
    r=c.post("/api/storage",{**b,"sftp_host_key":fp,"password":"wrong"}); check("wrong password: message",c.status==400,r); print("   ",r)
    r=c.post("/api/storage",{**b,"sftp_host_key":fp}); check("created",c.status==200,r); sid=r["id"]; check("password not returned",p not in json.dumps(c.get("/api/storage")))
    r=c.post("/api/backups",{"storage_id":sid}); check("backup on SFTP",c.status==200,r); l=[x for x in c.get("/api/backups") if x["storage_id"]==sid]; check("listed",len(l)==1 and l[0]["size"]>1000,l)
    r=c.get(f"/api/backups/download?storage={sid}&path="+l[0]["path"]); check("downloaded in full",c.status==200 and len(r)==l[0]["size"],c.status)
    c.delete(f"/api/backups?storage={sid}&path="+l[0]["path"]); check("deleted",not [x for x in c.get("/api/backups") if x["storage_id"]==sid]); c.delete(f"/api/storage/{sid}")
if len(sys.argv)<2 or "web" in sys.argv:
    print("== live from the browser")
    for d in c.get(S+"/streamers"):
        if d["username"]=="t9dj": c.delete(S+f"/streamers/{d['id']}")
    c.post(S+"/streamers",{"username":"t9dj","password":"sample-t9","display_name":"DJ Nine","is_active":True})
    async def live(path,hello,sec,f,headers=None,titles=True):
        out=[]
        async with websockets.connect(f"ws://{HOST}:8080{path}",additional_headers=headers or {},max_size=None) as w:
            await w.send(json.dumps({"type":"hello",**hello})); m=json.loads(await asyncio.wait_for(w.recv(),20)); out.append(m)
            if m["type"]!="ready": return out
            p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=frequency={f}:sample_rate=48000:duration={sec}","-ac","2","-c:a","libopus","-b:a","128k","-f","webm","-cluster_time_limit","300","-",stdout=asyncio.subprocess.PIPE)
            t=time.time(); sent=False
            while (b:=await p.stdout.read(4096)):
                await w.send(b)
                if titles and not sent and time.time()-t>5: sent=True; await w.send(json.dumps({"type":"title","title":"Lìve Session","artist":"Guest"}))
            await w.send(json.dumps({"type":"stop"}))
            try:
                while True: out.append(json.loads(await asyncio.wait_for(w.recv(),10)))
            except Exception: pass
        return out
    r=asyncio.run(live("/api/public/demo/studio/live",{"user":"t9dj","password":"wrong"},3,900)); check("wrong DJ password rejected",r[0]["type"]=="error",r)
    res=[]; th=threading.Thread(target=lambda:res.extend(asyncio.run(live("/api/public/demo/studio/live",{"user":"t9dj","password":"sample-t9"},22,900)))); rt=threading.Thread(target=rec,args=(26,"web.mp3")); rt.start(); time.sleep(3); th.start()
    check("live as DJ Nine",wait(lambda:np()["live"]["active"] and np()["live"]["streamer"]=="DJ Nine",12),np()["live"]); check("title chosen in the studio",wait(lambda:np()["now"]["title"]=="Lìve Session",14),np()["now"])
    th.join(); rt.join(); f=tone("web.mp3",900); print("   ","".join("#" if x else "." for x in f),res); check("the browser's voice can be heard",sum(f)>=20,sum(f)); check("the program resumes",wait(lambda:not np()["live"]["active"],10),np()["live"]); check("closing confirmed",res[-1]["type"]=="ended",res)
    print("== the line drops and comes back")
    async def back(): # the first connection stays open without a word, as when the network goes away
        me={"user":"t9dj","password":"sample-t9"}; first={}
        async def lost():
            async with websockets.connect(f"ws://{HOST}:8080/api/public/demo/studio/live",max_size=None) as w:
                await w.send(json.dumps({"type":"hello",**me})); first["got"]=[json.loads(await asyncio.wait_for(w.recv(),20))]
                p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-f","lavfi","-i","sine=frequency=900:sample_rate=48000:duration=4","-ac","2","-c:a","libopus","-f","webm","-",stdout=asyncio.subprocess.PIPE)
                while (b:=await p.stdout.read(4096)): await w.send(b)
                try:
                    while True: first["got"].append(json.loads(await asyncio.wait_for(w.recv(),25)))
                except Exception as e: first["end"]=type(e).__name__
        a=asyncio.create_task(lost()); await asyncio.sleep(6)
        busy=await live("/api/public/demo/studio/live",me,2,900,titles=False); again=await live("/api/public/demo/studio/live",{**me,"again":True},6,900,titles=False); await a
        return first,busy,again
    first,busy,again=asyncio.run(back()); check("without saying it is the same show: refused",busy[0]["type"]=="error",busy); check("the new connection takes the place of the lost one",again[0]["type"]=="ready",again); check("the lost one is closed",first.get("end")=="ConnectionClosedOK" or first["got"][-1]["type"]=="ended",first); check("ended by the DJ: nothing to take up again",again[-1]=={"type":"ended","again":False},again)
    wait(lambda:not np()["live"]["active"],12)
    r=asyncio.run(live("/api/stations/demo/studio/live",{},4,900,{"Cookie":c.ck},False)); check("from the studio with the account",r[0]["type"]=="ready",r)
    try: r=asyncio.run(live("/api/stations/demo/studio/live",{},4,900,{},False)); check("studio without sign-in: rejected",False,r)
    except Exception as e: check("studio without sign-in: rejected","401" in str(e),e)
    try: r=asyncio.run(live("/api/stations/demo/studio/live",{},4,900,{"Cookie":c.ck,"Origin":"http://other-site.example"},False)); check("from another site: rejected",False,r)
    except Exception as e: check("from another site: rejected","403" in str(e),e)
if len(sys.argv)<2 or "times" in sys.argv:
    print("== voice clip and timed breaks")
    subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=frequency=700:duration=6","-c:a","libopus","snd/voice.webm"],check=True)
    r=c.req("POST",S+"/voice?title=Test clip&when=next",raw=open("snd/voice.webm","rb").read()); check("clip saved",c.status==200 and r["title"]=="Test clip",r); q=c.get(S+"/queue"); check("queued as next",any(x["title"]=="Test clip" for x in q[:2]),[x["title"] for x in q]); clip=r["id"]
    for p in c.get(S+"/playlists"):
        if p["name"].startswith("t9"): c.delete(S+f"/playlists/{p['id']}")
    tz=ZoneInfo("Europe/Rome"); now=datetime.now(tz); at=now+timedelta(minutes=2 if now.second<35 else 3); hm=at.hour*100+at.minute; end=at+timedelta(minutes=2)
    p=c.post(S+"/playlists",{"name":"t9 break","is_enabled":True,"type":"default","source":"songs","interrupt":True,"schedule":[{"start_time":hm,"end_time":end.hour*100+end.minute,"days":[],"loop_once":True}]}); check("playlist scheduled",c.status==201,p); c.post(S+f"/playlists/{p['id']}/songs",{"ids":[clip]})
    t0=wait(lambda:(c.get(S+"/overview")["on_air"] or {}).get("playlist")=="t9 break" and datetime.now(tz),240,.5); target=at.replace(second=0,microsecond=0); late=(t0-target).total_seconds() if t0 else None; check("it interrupts at the right time (within 6 s)",late is not None and -1<=late<=6,late); print("    delay",late)
    time.sleep(12); check("then the rotation comes back",(np()["now"] or {}).get("playlist")!="t9 break",np()["now"]); c.delete(S+f"/playlists/{p['id']}"); c.post(S+"/media/batch",{"do":"delete","ids":[clip]})
if "restart" in sys.argv:
    print("== a listener stays connected while the station restarts"); rt=threading.Thread(target=rec,args=(40,"restart.mp3")); rt.start(); time.sleep(8); c.post(S+"/restart",{}); check("restart accepted",c.status==200,c.status); rt.join()
    d=float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0","restart.mp3"],capture_output=True,text=True).stdout or 0); s=subprocess.run(["ffmpeg","-i","restart.mp3","-af","silencedetect=n=-50dB:d=1.5","-f","null","-"],capture_output=True,text=True).stderr; check("connection never dropped",d>=38,d); print("    gaps:",[l.split("silence_duration: ")[1].split()[0] for l in s.splitlines() if "silence_duration" in l])
done()
