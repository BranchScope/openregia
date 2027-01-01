"""The disk stops answering for eight seconds, three times: in the middle of a track, where one ends and the next begins, and during a live show that is recorded."""
from lib import *
import datetime
ts=lambda s: datetime.datetime.fromisoformat(s.replace("Z","+00:00")).timestamp()
part=sys.argv[1]
if part=="set": c=C(); c.post("/api/setup",{"name":"A","email":"admin@example.test","password":PW,"demo":True}); sys.exit()
c=admin(); S="/api/stations/demo"; now=lambda: C().get("/api/public/demo/nowplaying")
if part=="end": # waits until the track is about to end
    while True:
        n=(now() or {}).get("now")
        if n and 2.5<(left:=(n.get("duration") or n.get("length"))-(time.time()-ts(n["started_at"])))<4.5: print(f"    {left:.1f} s from the end of {n['title']}"); break
        time.sleep(.2)
if part=="dj":
    st=c.get(S); c.put(S,{"enable_streamers":True,"broadcast":{**st["broadcast"],"record_streams":True}}); c.post(S+"/streamers",{"username":"slow","password":"slow-disk-dj","display_name":"Slow","is_active":True})
    subprocess.Popen(["setsid","ffmpeg","-v","error","-re","-f","lavfi","-i","sine=f=1000:r=48000:d=40","-c:a","libmp3lame","-b:a","192k","-f","mp3","-content_type","audio/mpeg",f"icecast://slow:slow-disk-dj@{HOST}:8000/demo/live"],stdout=subprocess.DEVNULL,stderr=open("/tmp/dj.err","w"))
    e=time.time()+15
    while time.time()<e and not ((now() or {}).get("live") or {}).get("streamer"): time.sleep(.3)
    check("the DJ is on air",(now()["live"] or {}).get("streamer"),open("/tmp/dj.err").read()); done()
if part=="listen":
    name,sec=sys.argv[2],float(sys.argv[3]); r=http.client.HTTPConnection(HOST,8000,timeout=30); r.request("GET","/demo/radio.mp3"); a=r.getresponse(); t=last=time.time(); worst=0; b=b""
    while time.time()-t<sec: x=a.read1(8192); worst=max(worst,time.time()-last); last=time.time(); b+=x
    open(f"/tmp/{name}.mp3","wb").write(b); o=subprocess.run(["ffmpeg","-v","info","-i",f"/tmp/{name}.mp3","-af","silencedetect=n=-45dB:d=0.3","-f","null","-"],capture_output=True,text=True).stderr
    bad=[l.split("] ")[-1] for l in o.splitlines() if "silence_" in l or "Header missing" in l]; check(f"{name}: no hole, and the pieces never waited",not bad and worst<2 and len(b)>12000*sec,(worst,len(b),bad[:4])); done()
if part=="kept":
    e=time.time()+40
    while not (b:=c.get(S+"/broadcasts")["rows"][0])["recording_path"] and time.time()<e: time.sleep(1)
    x=c.get(S+f"/broadcasts/{b['id']}/audio"); open("/tmp/kept.mp3","wb").write(x if isinstance(x,bytes) else b"")
    sec=float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0","/tmp/kept.mp3"],capture_output=True,text=True).stdout.strip() or 0); check("the recording is whole",38<sec<43,(sec,b)); done()
