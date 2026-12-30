"""The database stops answering for 50 seconds (all.sh freezes it 6 seconds after the start): nobody who listens may notice."""
from lib import *
import threading

def listen(seconds,out):
    s=http.client.HTTPConnection(HOST,8000,timeout=30); s.request("GET","/listen/demo/radio.mp3",headers={"User-Agent":"t33"}); r=s.getresponse()
    t0=last=time.time(); n=0; worst=0
    while time.time()-t0<seconds:
        n+=len(r.read1(65536)); now=time.time(); worst=max(worst,now-last); last=now
    out.update(bytes=n,worst=round(worst,2)); s.close()
c=admin(); st=c.get("/api/system")["stations"][0]["status"]; check("on air",st["running"],st)
a={}; t=threading.Thread(target=listen,args=(66,a)); t.start(); time.sleep(22)
b={}
try: listen(4,b)
except Exception as e: b["error"]=repr(e)
check("someone new comes in while it is frozen",b.get("bytes",0)>30000,b); t.join()
check("no silence, not even when the track changes",a.get("worst",99)<1.5,a)
time.sleep(3); c=admin(); check("afterwards everything answers",c.get("/api/stations/1/queue") is not None and c.status==200,c.status)
done()
