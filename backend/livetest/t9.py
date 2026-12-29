"""Archivio SFTP esterno, dirette dal browser, stacchi a orario, voce registrata, ascoltatori e riavvio."""
from lib import *
import uuid, asyncio, websockets, threading
from datetime import datetime, timedelta
from zoneinfo import ZoneInfo
c=admin(); S="/api/stations/radio-prova"; os.makedirs("snd",exist_ok=True)
def wait(f,t=25,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
np=lambda: c.get("/api/public/radio-prova/nowplaying")
def rec(sec,out,path="/listen/radio-prova/radio.mp3"): subprocess.run(["ffmpeg","-y","-v","error","-i",f"http://{HOST}:8080{path}","-t",str(sec),"-c","copy",out],timeout=sec+40)
def tone(p,f):
    import array,math
    e=subprocess.run(["ffmpeg","-v","error","-i",p,"-ac","1","-ar","8000","-f","s16le","-"],capture_output=True).stdout; a=array.array("h",e); out=[]
    for i in range(0,len(a)-4000,4000):
        w=a[i:i+4000]; k=2*math.cos(2*math.pi*f/8000); s1=s2=0
        for x in w: s0=x+k*s1-s2; s2=s1; s1=s0
        out.append((s1*s1+s2*s2-k*s1*s2)/len(w)*2/(sum(x*x for x in w) or 1)>.5)
    return out
if len(sys.argv)<2 or "sftp" in sys.argv:
    print("== archivio SFTP esterno")
    for x in c.get("/api/storage"):
        if x["name"].startswith("t9"): c.delete(f"/api/storage/{x['id']}")
    u,p=os.environ.get("SFTP_USER","utente"),os.environ["SFTP_PASS"]
    b={"type":"backup","name":"t9 sftp","adapter":"sftp","path":"musica/copie","sftp_host":"openregia-ci-sftp","sftp_port":22,"sftp_user":u,"password":p}
    r=c.post("/api/storage",b); check("prima chiede di confermare l'impronta",c.status==409 and r["code"].startswith("host_key:SHA256:"),(c.status,r)); fp=r["code"][9:]
    r=c.post("/api/storage",{**b,"sftp_host_key":"SHA256:altra"}); check("impronta diversa rifiutata",c.status==409,(c.status,r))
    r=c.post("/api/storage",{**b,"sftp_host_key":fp,"password":"sbagliata"}); check("password errata: messaggio",c.status==400,r); print("   ",r)
    r=c.post("/api/storage",{**b,"sftp_host_key":fp}); check("creato",c.status==200,r); sid=r["id"]; check("password non restituita",p not in json.dumps(c.get("/api/storage")))
    r=c.post("/api/backups",{"storage_id":sid}); check("backup su SFTP",c.status==200,r); l=[x for x in c.get("/api/backups") if x["storage_id"]==sid]; check("elencato",len(l)==1 and l[0]["size"]>1000,l)
    r=c.get(f"/api/backups/download?storage={sid}&path="+l[0]["path"]); check("scaricato intero",c.status==200 and len(r)==l[0]["size"],c.status)
    c.delete(f"/api/backups?storage={sid}&path="+l[0]["path"]); check("eliminato",not [x for x in c.get("/api/backups") if x["storage_id"]==sid]); c.delete(f"/api/storage/{sid}")
if len(sys.argv)<2 or "web" in sys.argv:
    print("== diretta dal browser")
    for d in c.get(S+"/streamers"):
        if d["username"]=="t9dj": c.delete(S+f"/streamers/{d['id']}")
    c.post(S+"/streamers",{"username":"t9dj","password":"prova-t9","display_name":"DJ Nove","is_active":True})
    async def live(path,hello,sec,f,headers=None,titles=True):
        out=[]
        async with websockets.connect(f"ws://{HOST}:8080{path}",additional_headers=headers or {},max_size=None) as w:
            await w.send(json.dumps({"type":"hello",**hello})); m=json.loads(await asyncio.wait_for(w.recv(),20)); out.append(m)
            if m["type"]!="ready": return out
            p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=frequency={f}:sample_rate=48000:duration={sec}","-ac","2","-c:a","libopus","-b:a","128k","-f","webm","-cluster_time_limit","300","-",stdout=asyncio.subprocess.PIPE)
            t=time.time(); sent=False
            while (b:=await p.stdout.read(4096)):
                await w.send(b)
                if titles and not sent and time.time()-t>5: sent=True; await w.send(json.dumps({"type":"title","title":"Dal vivo però","artist":"Ospite"}))
            await w.send(json.dumps({"type":"stop"}))
            try:
                while True: out.append(json.loads(await asyncio.wait_for(w.recv(),10)))
            except Exception: pass
        return out
    r=asyncio.run(live("/api/public/radio-prova/studio/live",{"user":"t9dj","password":"sbagliata"},3,900)); check("password DJ errata respinta",r[0]["type"]=="error",r)
    res=[]; th=threading.Thread(target=lambda:res.extend(asyncio.run(live("/api/public/radio-prova/studio/live",{"user":"t9dj","password":"prova-t9"},22,900)))); rt=threading.Thread(target=rec,args=(26,"web.mp3")); rt.start(); time.sleep(3); th.start()
    check("in diretta come DJ Nove",wait(lambda:np()["live"]["active"] and np()["live"]["streamer"]=="DJ Nove",12),np()["live"]); check("titolo scelto in studio",wait(lambda:np()["now"]["title"]=="Dal vivo però",14),np()["now"])
    th.join(); rt.join(); f=tone("web.mp3",900); print("   ","".join("#" if x else "." for x in f),res); check("si sente la voce del browser",sum(f)>=20,sum(f)); check("la programmazione riprende",wait(lambda:not np()["live"]["active"],10),np()["live"]); check("chiusura confermata",res[-1]["type"]=="ended",res)
    r=asyncio.run(live("/api/stations/radio-prova/studio/live",{},4,900,{"Cookie":c.ck},False)); check("dallo studio con l'account",r[0]["type"]=="ready",r)
    try: r=asyncio.run(live("/api/stations/radio-prova/studio/live",{},4,900,{},False)); check("studio senza accesso: respinto",False,r)
    except Exception as e: check("studio senza accesso: respinto","401" in str(e),e)
    try: r=asyncio.run(live("/api/stations/radio-prova/studio/live",{},4,900,{"Cookie":c.ck,"Origin":"http://altro-sito.example"},False)); check("da un altro sito: respinto",False,r)
    except Exception as e: check("da un altro sito: respinto","403" in str(e),e)
if len(sys.argv)<2 or "orari" in sys.argv:
    print("== voce registrata e stacchi a orario")
    subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=frequency=700:duration=6","-c:a","libopus","snd/voce.webm"],check=True)
    r=c.req("POST",S+"/voice?title=Voce prova&when=next",raw=open("snd/voce.webm","rb").read()); check("voce salvata",c.status==200 and r["title"]=="Voce prova",r); q=c.get(S+"/queue"); check("in coda come prossima",any(x["title"]=="Voce prova" for x in q[:2]),[x["title"] for x in q]); voce=r["id"]
    for p in c.get(S+"/playlists"):
        if p["name"].startswith("t9"): c.delete(S+f"/playlists/{p['id']}")
    tz=ZoneInfo("Europe/Rome"); now=datetime.now(tz); at=now+timedelta(minutes=2 if now.second<35 else 3); hm=at.hour*100+at.minute; end=at+timedelta(minutes=2)
    p=c.post(S+"/playlists",{"name":"t9 stacco","is_enabled":True,"type":"default","source":"songs","interrupt":True,"schedule":[{"start_time":hm,"end_time":end.hour*100+end.minute,"days":[],"loop_once":True}]}); check("playlist programmata",c.status==201,p); c.post(S+f"/playlists/{p['id']}/songs",{"ids":[voce]})
    t0=wait(lambda:(np()["now"] or {}).get("playlist")=="t9 stacco" and datetime.now(tz),240,.5); target=at.replace(second=0,microsecond=0); late=(t0-target).total_seconds() if t0 else None; check("interrompe all'orario giusto (entro 6 s)",late is not None and -1<=late<=6,late); print("    ritardo",late)
    time.sleep(12); check("poi torna la rotazione",(np()["now"] or {}).get("playlist")!="t9 stacco",np()["now"]); c.delete(S+f"/playlists/{p['id']}"); c.post(S+"/media/batch",{"do":"delete","ids":[voce]})
if "riavvio" in sys.argv:
    print("== un ascoltatore resta collegato mentre la stazione si riavvia"); rt=threading.Thread(target=rec,args=(40,"riavvio.mp3")); rt.start(); time.sleep(8); c.post(S+"/restart",{}); check("riavvio accettato",c.status==200,c.status); rt.join()
    d=float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0","riavvio.mp3"],capture_output=True,text=True).stdout or 0); s=subprocess.run(["ffmpeg","-i","riavvio.mp3","-af","silencedetect=n=-50dB:d=1.5","-f","null","-"],capture_output=True,text=True).stderr; check("collegamento mai caduto",d>=38,d); print("    pause:",[l.split("silence_duration: ")[1].split()[0] for l in s.splitlines() if "silence_duration" in l])
done()
