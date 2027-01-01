"""Programs that go live by WHIP and vanish, as most do: nothing of them has to stay behind. Their answers pass through this program, which writes down the address each one got."""
from lib import *
import http.server, threading
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; got=[]
class Middle(http.server.BaseHTTPRequestHandler):
    def log_message(s,*a): pass
    def do_POST(s):
        h=http.client.HTTPConnection(HOST,8080,timeout=30); h.request("POST",s.path,s.rfile.read(int(s.headers["Content-Length"])),{k:v for k,v in s.headers.items() if k in ("Content-Type","Authorization")}); r=h.getresponse(); b=r.read(); got.append(r.getheader("Location"))
        s.send_response(r.status); [s.send_header(k,v) for k,v in r.getheaders() if k in ("Content-Type","Location")]; s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1",5588),Middle).serve_forever,daemon=True).start()
def wait(f,t=60):
    e=time.time()+t
    while time.time()<e and not f(): time.sleep(.5)
    return f()
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","testsrc=s=320x180:r=30:d=30","-pix_fmt","yuv420p","-c:v","libx264","-profile:v","baseline","-g","30","-bf","0","film.h264"],check=True); subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","sine=440:d=30","-c:a","libopus","-page_duration","20000","film.ogg"],check=True)
st=c.get(S); st["enable_streamers"]=True; c.put(S,st); wait(lambda: c.get(S+"/overview")["status"]["running"]); key=c.get(S+"/studio/feed")["key"]; live=lambda: c.get(S+"/overview").get("live") or {}
for _ in range(2):
    p=subprocess.Popen(["/app/caller","whip",f"http://127.0.0.1:5588{P}/whip",key,"film.h264","film.ogg","25"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); on=wait(live); time.sleep(2); p.kill(); p.wait(); check("live, then gone without a word",on and wait(lambda: not live()),live())
time.sleep(2)
for x in got: c.req("DELETE",x); check("nothing of it is left",c.status==404,(x,c.status))
done()
