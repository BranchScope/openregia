from lib import *
import threading, socket, re, struct
c=admin(); S="/api/stations/demo"
def np(): return c.get(S+"/overview")
def record(sec, out, path="/listen/demo/radio.mp3", port=8080, hdr=None):
    h=http.client.HTTPConnection(HOST,port,timeout=20); h.request("GET",path,headers=hdr or {"User-Agent":"VLC/3.0.20 LibVLC/3.0.20"}); r=h.getresponse()
    t=time.time(); f=open(out,"wb"); n=0; first=None
    while time.time()-t<sec:
        b=r.read1(8192)
        if not b: break
        if first is None: first=time.time()-t
        f.write(b); n+=len(b)
    f.close(); h.close(); return r,n,first
def vol(p):
    e=subprocess.run(["ffmpeg","-hide_banner","-i",p,"-af","silencedetect=n=-50dB:d=0.8,volumedetect","-f","null","-"],capture_output=True,text=True).stderr
    m=re.search(r"mean_volume: (-?[\d.]+)",e); s=re.findall(r"silence_duration: ([\d.]+)",e); d=re.search(r"time=(\S+) bitrate",e.split("size=")[-1])
    return float(m[1]) if m else None, s
print("== listening")
r,n,f=record(6,"a.mp3"); v,s=vol("a.mp3")
check("mp3 from the web port",r.status==200 and n>6*40000*0.9,(r.status,n)); check("audio is not silent",v and v>-40,v); check("starts right away",f<1.0,f)
print("   header",dict(r.getheaders()))
r,n,f=record(4,"b.mp3","/demo/radio.mp3",8000); check("mp3 from port 8000",r.status==200 and n>4*40000*.9,(r.status,n))
r,n,f=record(3,"c.mp3","/listen/demo"); check("without a stream name",r.status==200 and n>30000,(r.status,n))
r,n,f=record(3,"i.mp3","/demo/radio.mp3",8000,{"Icy-MetaData":"1","User-Agent":"foobar2000/2.1"}); 
mi=int(dict(r.getheaders()).get("icy-metaint",0)); b=open("i.mp3","rb").read(); L=b[mi]*16 if mi else 0; check("ICY metadata",b"StreamTitle='" in b[mi+1:mi+1+L],(mi,b[mi:mi+80]))
h=http.client.HTTPConnection(HOST,8080); h.request("GET","/listen/demo/radio.m3u"); x=h.getresponse(); print("   m3u",x.status,x.read()[:120])
print("== HLS")
h=http.client.HTTPConnection(HOST,8080); h.request("GET","/hls/demo/live.m3u8"); x=h.getresponse(); b=x.read().decode(); check("HLS playlist",x.status==200 and "#EXTM3U" in b,(x.status,b[:200])); print("   ",b.replace("\n"," | ")[:400])
e=subprocess.run(["ffmpeg","-y","-v","error","-i",f"http://{HOST}:8080/hls/demo/live.m3u8","-t","6","-c:a","pcm_s16le","h.wav"],capture_output=True,text=True,timeout=60); v,s=vol("h.wav"); check("HLS can be heard",v and v>-40,(v,e.stderr[:200]))
time.sleep(1); l=c.get(S+"/reports/listeners/live"); check("HLS listener counted",any(x["kind"]=="hls" for x in l),l)
print("== controls")
st=np(); cur=st["on_air"]["title"]; nxt=st["nowplaying"]["next"]["title"]
t=time.time(); c.post(S+"/skip",want=200)
while np()["on_air"]["title"]==cur and time.time()-t<15: time.sleep(.3)
o=np()["on_air"]["title"]; check("skip the track",o!=cur,(cur,o)); check("the expected track goes on air",o==nxt or np()["on_air"]["is_jingle"],(nxt,o)); print("   after",round(time.time()-t,1),"s")
ms=c.get(S+"/media?flat=1")["files"]; m=[x for x in ms if x["title"]!=o and x["artist"]!="Demo Radio"][0]
t=time.time(); c.post(S+f"/media/{m['id']}/queue?when=now",want=200)
while np()["on_air"]["title"]!=m["title"] and time.time()-t<20: time.sleep(.3)
check("play now",np()["on_air"]["title"]==m["title"],np()["on_air"]["title"]); print("   after",round(time.time()-t,1),"s")
m2=[x for x in ms if x["title"] not in (o,m["title"]) and x["artist"]!="Demo Radio"][0]
c.post(S+f"/media/{m2['id']}/queue?when=next",want=200); q=c.get(S+"/queue"); check("play next: first in the queue",q[0]["title"]==m2["title"],[x["title"] for x in q])
for _ in range(3): # a track can leave the queue in the middle: then once more
    ids=[x["id"] for x in c.get(S+"/queue") if not x["sent"]]
    if len(ids)<3: break
    c.put(S+"/queue/order",[ids[1],ids[0]]+ids[2:],want=200); q2=[x["id"] for x in c.get(S+"/queue") if not x["sent"]]
    if q2[:2]==[ids[1],ids[0]]: break
if len(ids)>2:
    check("queue reordered",q2[:2]==[ids[1],ids[0]],(ids,q2))
    c.delete(S+f"/queue/{ids[2]}",want=200); check("remove from the queue",ids[2] not in [x["id"] for x in c.get(S+"/queue")])
t=time.time(); c.post(S+"/skip")
while np()["on_air"]["title"]!=m2["title"] and time.time()-t<15: time.sleep(.3)
check("after the skip the chosen one plays",np()["on_air"]["title"]==m2["title"],np()["on_air"]["title"])
done()
