"""What only 2.0 can do: the control process stops, dies or is started again, and whoever listens hears nothing of it."""
from lib import *
import threading
c=admin(); S="/api/stations/demo"; part=sys.argv[1]
def wait(f,t=40,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: v=f()
        except OSError: v=None
        if v: return v
        time.sleep(every)
now=lambda: (C().get("/api/public/demo/nowplaying") or {}).get("now")
if part=="listen": # until the file /tmp/enough appears: when each piece arrived, and the sound itself
    h=http.client.HTTPConnection(HOST,8000,timeout=30); h.request("GET","/demo/radio.mp3"); r=h.getresponse(); t=time.time(); worst=0; n=0; last=time.time()
    w=http.client.HTTPConnection(HOST,8080,timeout=30); w.request("GET","/listen/demo/radio.mp3"); wr=w.getresponse(); page=[0,time.time(),0]
    def other():
        try:
            while b:=wr.read1(8192): page[0]+=len(b); page[2]=max(page[2],time.time()-page[1]); page[1]=time.time()
        except Exception as e: page.append(repr(e))
    threading.Thread(target=other,daemon=True).start(); open("/tmp/ready","w")
    with open("/tmp/own.mp3","wb") as f:
        while not os.path.exists("/tmp/enough"):
            b=r.read1(8192)
            if not b: break
            f.write(b); n+=len(b); worst=max(worst,time.time()-last); last=time.time()
    sec=time.time()-t; json.dump({"seconds":sec,"bytes":n,"worst":worst,"page":page},open("/tmp/own.json","w"))
elif part=="look":
    n=wait(now); check("on air",n,n); json.dump(n,open("/tmp/before.json","w")); done()
elif part=="back":
    a=json.load(open("/tmp/before.json")); t=time.time(); n=wait(now); check("the pages answer again",n,n); print(f"    after {time.time()-t:.1f} s")
    o=c.get("/api/public/demo/nowplaying"); check("the station never stopped",o["online"] and (n["started_at"]==a["started_at"] or n["started_at"]>a["started_at"]),(a,n)); check("listeners are still counted",wait(lambda: c.get("/api/public/demo/nowplaying")["listeners"]["total"]>=1,20),o["listeners"])
    q=c.get(S+"/queue"); check("the queue is there",len(q)>=3,q); c.post(S+"/skip"); check("and it obeys",wait(lambda: now()["started_at"]!=n["started_at"],15),now()); json.dump(now(),open("/tmp/before.json","w")); done()
elif part=="heard":
    j=json.load(open("/tmp/own.json")); print("   ",j); check("the sound never waited",j["worst"]<1.5 and j["bytes"]>15000*(j["seconds"]-3),j); check("nor through the pages' address",j["page"][0]>10000 and len(j["page"])==3,j["page"])
    t=subprocess.run(["ffmpeg","-v","info","-i","/tmp/own.mp3","-af","silencedetect=n=-50dB:d=0.4","-f","null","-"],capture_output=True,text=True).stderr; bad=[l for l in t.splitlines() if "silence_start" in l or "Header missing" in l or "Error" in l]; check("without a hole",not bad,bad[:4]); done()
