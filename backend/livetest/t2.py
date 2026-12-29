from lib import *
import threading, socket, re, struct
c=admin(); S="/api/stations/radio-prova"
def np(): return c.get(S+"/overview")
def record(sec, out, path="/listen/radio-prova/radio.mp3", port=8080, hdr=None):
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
print("== ascolto")
r,n,f=record(6,"a.mp3"); v,s=vol("a.mp3")
check("mp3 dalla porta web",r.status==200 and n>6*16000*0.9,(r.status,n)); check("audio non muto",v and v>-40,v); check("parte subito",f<1.0,f)
print("   header",dict(r.getheaders()))
r,n,f=record(4,"b.mp3","/radio-prova/radio.mp3",8000); check("mp3 dalla porta 8000",r.status==200 and n>4*16000*.9,(r.status,n))
r,n,f=record(3,"c.mp3","/listen/radio-prova"); check("senza nome flusso",r.status==200 and n>30000,(r.status,n))
r,n,f=record(3,"i.mp3","/radio-prova/radio.mp3",8000,{"Icy-MetaData":"1","User-Agent":"foobar2000/2.1"}); 
mi=int(dict(r.getheaders()).get("icy-metaint",0)); b=open("i.mp3","rb").read(); L=b[mi]*16 if mi else 0; check("metadati ICY",b"StreamTitle='" in b[mi+1:mi+1+L],(mi,b[mi:mi+80]))
h=http.client.HTTPConnection(HOST,8080); h.request("GET","/listen/radio-prova/radio.m3u"); x=h.getresponse(); print("   m3u",x.status,x.read()[:120])
print("== HLS")
h=http.client.HTTPConnection(HOST,8080); h.request("GET","/hls/radio-prova/live.m3u8"); x=h.getresponse(); b=x.read().decode(); check("playlist HLS",x.status==200 and "#EXTM3U" in b,(x.status,b[:200])); print("   ",b.replace("\n"," | ")[:400])
e=subprocess.run(["ffmpeg","-y","-v","error","-i",f"http://{HOST}:8080/hls/radio-prova/live.m3u8","-t","6","-c:a","pcm_s16le","h.wav"],capture_output=True,text=True,timeout=60); v,s=vol("h.wav"); check("HLS si ascolta",v and v>-40,(v,e.stderr[:200]))
time.sleep(1); l=c.get(S+"/reports/listeners/live"); check("ascoltatore HLS contato",any(x["kind"]=="hls" for x in l),l)
print("== controlli")
st=np(); cur=st["on_air"]["title"]; nxt=st["nowplaying"]["next"]["title"]
t=time.time(); c.post(S+"/skip",want=200)
while np()["on_air"]["title"]==cur and time.time()-t<15: time.sleep(.3)
o=np()["on_air"]["title"]; check("salta il brano",o!=cur,(cur,o)); check("va in onda il previsto",o==nxt or np()["on_air"]["is_jingle"],(nxt,o)); print("   dopo",round(time.time()-t,1),"s")
ms=c.get(S+"/media?flat=1")["files"]; m=[x for x in ms if x["title"]!=o and x["artist"]!="Radio Prova"][0]
t=time.time(); c.post(S+f"/media/{m['id']}/queue?when=now",want=200)
while np()["on_air"]["title"]!=m["title"] and time.time()-t<20: time.sleep(.3)
check("riproduci subito",np()["on_air"]["title"]==m["title"],np()["on_air"]["title"]); print("   dopo",round(time.time()-t,1),"s")
m2=[x for x in ms if x["title"] not in (o,m["title"]) and x["artist"]!="Radio Prova"][0]
c.post(S+f"/media/{m2['id']}/queue?when=next",want=200); q=c.get(S+"/queue"); check("riproduci dopo: primo in coda",q[0]["title"]==m2["title"],[x["title"] for x in q])
ids=[x["id"] for x in q if not x["sent"]]; 
if len(ids)>2:
    c.put(S+"/queue/order",[ids[1],ids[0]]+ids[2:],want=200); q2=[x["id"] for x in c.get(S+"/queue") if not x["sent"]]; check("riordino coda",q2[:2]==[ids[1],ids[0]],(ids,q2))
    c.delete(S+f"/queue/{ids[2]}",want=200); check("togli dalla coda",ids[2] not in [x["id"] for x in c.get(S+"/queue")])
t=time.time(); c.post(S+"/skip")
while np()["on_air"]["title"]!=m2["title"] and time.time()-t<15: time.sleep(.3)
check("dopo il salto suona quello scelto",np()["on_air"]["title"]==m2["title"],np()["on_air"]["title"])
done()
