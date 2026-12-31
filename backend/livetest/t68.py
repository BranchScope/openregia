# The first second: whoever presses play hears the sound at once, wherever it is cut, and Safari's two connections are one listener.
from lib import *
import http.client, json, re, threading, time
c=admin(); S="/api/stations/1"
BR=[0,32,40,48,56,64,80,96,112,128,160,192,224,256,320]
def size(b,i):
    if i+4>len(b) or b[i]!=0xFF or b[i+1]&0xFE!=0xFA: return 0
    k,r=BR[b[i+2]>>4] if b[i+2]>>4<15 else 0,[44100,48000,32000,0][b[i+2]>>2&3]
    return 144000*k//r+(b[i+2]>>1&1) if k and r else 0
def start(path, ua="Mozilla/5.0 (Windows NT 10.0) Chrome/143.0 Safari/537.36", keep=0):
    h=http.client.HTTPConnection(HOST,8080,timeout=10); t=time.time(); h.request("GET",path,headers={"User-Agent":ua}); r=h.getresponse(); b=b""; first=0
    h.sock and h.sock.settimeout(0.25)
    try:
        while time.time()-t<0.5:
            x=r.read1(65536)
            if not first: first=time.time()-t
            b+=x
    except Exception: pass
    if keep: return h,r
    h.close(); return b,first
have={m["name"]:m for m in c.get(S+"/mounts")}
if "tiny.mp3" not in have:
    c.post(S+"/mounts",{"name":"tiny.mp3","display_name":"tiny","format":"mp3","bitrate":64,"is_visible":False}); c.post(S+"/restart"); time.sleep(14)
whole,late=0,0
for i in range(16):
    b,first=start("/listen/demo/radio.mp3?tag=s%d"%i); at=0
    for _ in range(12):
        n=size(b,at)
        if not n: break
        at+=n
    else: whole+=1
    late=max(late,first); time.sleep(0.13)
check("it always begins with a whole frame",whole==16,whole)
check("the first byte comes at once",0<late<0.4,"%.3f"%late)
n=len(start("/listen/demo/tiny.mp3")[0]); check("a browser finds its first block at 64 kbps too",n>=36000,n)
n=len(start("/listen/demo/tiny.mp3?burst=1")[0]); check("whoever asks for less gets less",n<20000,n)
n=len(start("/listen/demo/radio.mp3",ua="Mozilla/5.0 (iPhone; CPU iPhone OS 27_2 like Mac OS X) AppleWebKit/605.1.15 Version/27.2 Mobile/15E148 Safari/604.1")[0]); check("an iPhone gets five seconds",n>=190000,n)
time.sleep(1.5)
def people(): return c.get("/api/public/demo/nowplaying")["listeners"]["total"]
was=people(); ua="Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/27.3 Safari/605.1.15"
a=start("/listen/demo/radio.mp3?tag=twice",ua,1); b=start("/listen/demo/radio.mp3?tag=twice",ua,1); time.sleep(1.5)
check("Safari's two connections are one listener",people()==was+1,(was,people()))
l=[x for x in c.get(S+"/reports/listeners/live") if "27.3" in x.get("user_agent","")]
check("one in the list too",len(l)==1,len(l))
if l: c.delete(S+"/reports/listeners/live/%d"%l[0]["id"]); time.sleep(1.5); check("sent away, with both",people()==was,people())
a[0].close(); b[0].close()
h=http.client.HTTPConnection(HOST,8080,timeout=10); h.request("GET","/demo"); p=h.getresponse().read().decode()
m=re.search(r'<script type="application/json" id="openregia-first">(.*?)</script>',p,re.S); d=json.loads(m[1]) if m else {}
check("the page comes with the station",d.get("/public/demo",{}).get("nowplaying",{}).get("station",{}).get("short_name")=="demo" and d.get("/status",{}).get("setup_done") is True,list(d))
h.request("GET","/stations"); check("and the control panel does not","openregia-first\">" not in h.getresponse().read().decode())
done()
