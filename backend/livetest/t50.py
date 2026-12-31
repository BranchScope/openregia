"""Sound encoded only while somebody listens: nobody may notice. Same delay, no holes, ready at once; and it rests by itself."""
from lib import *
import socket, threading, array, math, re
c=admin(); S="/api/stations/demo"
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def rest(): c.post(S+"/restart"); time.sleep(4); return wait(lambda: any(a["online"] for a in air()) and C().get("/api/public/demo/nowplaying").get("online"))
air=lambda: [a for a in c.get(S+"/transmission")["audio"] if a["kind"]!="relay"]
class Ear(threading.Thread): # a player that writes down when everything arrives
    def __init__(s,path,sec,icy=False): super().__init__(); s.path,s.sec,s.icy,s.first,s.data,s.head=path,sec,icy,None,b"",b""; s.start()
    def run(s):
        k=socket.create_connection((HOST,8000),timeout=30); s.began=time.time()
        k.sendall(f"GET {s.path} HTTP/1.0\r\nHost: x\r\nUser-Agent: t50\r\n{'Icy-MetaData: 1'+chr(13)+chr(10) if s.icy else ''}\r\n".encode())
        while time.time()-s.began<s.sec:
            b=k.recv(65536)
            if not b: break
            if b"\r\n\r\n" not in s.head: s.head+=b; b=s.head.partition(b"\r\n\r\n")[2] if b"\r\n\r\n" in s.head else b""
            if b and s.first is None: s.first=time.time()-s.began
            s.data+=b
        s.ended=time.time(); k.close()
def sound(b,fmt=None): # 8000 samples a second, one side
    r=subprocess.run(["ffmpeg","-v","error","-i","-","-ac","1","-ar","8000","-f","s16le","-"],input=b,capture_output=True); a=array.array("h"); a.frombytes(r.stdout[:len(r.stdout)//2*2]); return a
def shift(a,b,n=8000,at=8000,reach=20000): # how many seconds b is ahead of a: where a piece of a is found inside b
    p=a[at:at+n]; best=(-1,0); e=math.sqrt(sum(x*x for x in p[::4])) or 1
    for step,rng in ((8,range(max(0,at-reach),min(len(b)-n,at+reach),8)),(1,None)):
        for o in rng or range(max(0,best[1]-10),best[1]+11):
            q=b[o:o+n:4]; s=sum(x*y for x,y in zip(p[::4],q))/(e*(math.sqrt(sum(x*x for x in q)) or 1))
            if s>best[0]: best=(s,o)
    return (at-best[1])/8000, best[0]
def pair(path): # the address under test and one that is always on, at the same moment
    a,b=Ear("/listen/demo/ref.flac",9),Ear(path,9); a.join(); b.join(); x,y=sound(a.data),sound(b.data); d,sure=shift(x,y)
    return {"first":round(b.first or 99,3),"seconds":len(y)/8000,"start":d,"sure":sure,"late":round(len(y)/8000-9-((len(y)-len(x))/8000+d),2)} # late: how far from the live moment what comes out of the speakers is, all included
if not any(m["name"]=="ref.flac" for m in c.get(S+"/mounts")): c.post(S+"/mounts",{"name":"ref.flac","format":"flac","bitrate":900})
aac=next((m for m in c.get(S+"/mounts") if m["name"]=="t50.aac"),None) or c.post(S+"/mounts",{"name":"t50.aac","format":"aac","bitrate":192})
c.post(S+"/quality",{"on_demand":False}); check("the station restarts with a reference",rest())
print("== always on"); before={p:pair("/listen/demo/"+p) for p in ("radio.mp3","t50.aac")}; print("  ",before)
r=c.post(S+"/quality",{"on_demand":True}); check("the switch is accepted",c.status==200,r); check("the station says so",c.get(S)["broadcast"]["encode_on_demand"] is True)
check("until it restarts, nothing changes",Ear("/listen/demo/radio.mp3",2).join() is None and all(not a["asleep"] for a in air() if a["kind"]=="mount"),air())
check("it restarts",rest()); time.sleep(12)
a=air(); check("MP3, AAC and the automatic quality rest; the rest goes on",all(x["online"] and x["asleep"]==(x["format"]!="flac") for x in a),a)
print("== the first listener")
for p in ("radio.mp3","t50.aac"):
    r=pair("/listen/demo/"+p); o=before[p]; print("  ",p,r)
    check(p+": the first byte arrives at once",r["first"]<.6,r); check(p+": the same sound",r["sure"]>.8,r)
    check(p+": no further from the live moment",r["late"]-o["late"]<.3,(o,r)); check(p+": the same reserve",r["seconds"]>o["seconds"]-.5,(o,r))
a=air(); check("now they work",all(not x["asleep"] and x["kbps"]>100 for x in a if x["kind"]=="mount"),a)
e=Ear("/listen/demo/radio.mp3",5,icy=True); e.join(); now=C().get("/api/public/demo/nowplaying")["now"]
n=int(re.search(rb"(?i)icy-metaint: *(\d+)",e.head)[1]); k=e.data[n]*16; title=e.data[n+1:n+1+k].decode(errors="replace").strip("\0"); check("the title is there",(now["title"] or "?") in title,(title,now["title"]))
print("== the automatic quality")
t=time.time(); m=C().get("/hls/demo/live.m3u8").decode(); q=[l for l in m.splitlines() if l and l[0]!="#"]; l=C().get("/hls/demo/"+q[-1]).decode(); took=time.time()-t
p=[x for x in l.splitlines() if x and x[0]!="#"]; check("three pieces are ready at once",len(p)>=3 and took<1.5,(took,l)); b=C().get("/hls/demo/"+p[-1]); check("a piece plays",len(sound(b[b.index(b"\xff"):]))>20000,len(b))
other=[x for x in C().get("/hls/demo/"+q[0]).decode().splitlines() if x and x[0]!="#"]; check("the qualities share the numbers",other[-1].split("_")[-1] in (p[-1].split("_")[-1],) or abs(int(other[-1].split("_")[-1][:-4])-int(p[-1].split("_")[-1][:-4]))<2,(p[-1],other[-1]))
r=subprocess.run(["ffmpeg","-v","warning","-t","14","-i",f"http://{HOST}:8080/hls/demo/live.m3u8","-ac","1","-ar","8000","-f","s16le","-"],capture_output=True); check("a player goes through it",len(r.stdout)/16000>13 and b"rror" not in r.stderr,(len(r.stdout)/16000,r.stderr[-300:]))
check("its listeners are counted",c.get(S+"/transmission")["hls"]["listeners"]>=1)
print("== resting again (two minutes)"); check("nobody listens: they rest",wait(lambda: all(x["asleep"] for x in air() if x["format"]!="flac"),170,3),air())
print("== fifty at the same time"); es=[Ear("/listen/demo/"+("radio.mp3" if i%2 else "t50.aac"),6) for i in range(50)]; [x.join() for x in es]
f=sorted(x.first or 99 for x in es); size=[len(x.data) for x in es]; check("everybody hears at once",f[-1]<1.5,(f[0],f[-1])); check("and gets the same",min(size[1::2])>max(size[1::2])*.85 and min(size[0::2])>max(size[0::2])*.85,(min(size),max(size)))
print("== the station restarts while somebody listens"); e=Ear("/listen/demo/radio.mp3",30); time.sleep(4); c.post(S+"/restart"); e.join()
check("they stay connected, and the music comes back",e.ended-e.began>29 and len(sound(e.data))/8000>18,(e.ended-e.began,len(sound(e.data))/8000))
print("== a change of quality"); e=Ear("/listen/demo/t50.aac",12); time.sleep(4); c.put(f"{S}/mounts/{aac['id']}",{**aac,"bitrate":96}); e.join(); check("it applies without a restart, and nobody is dropped",e.ended-e.began>11 and len(sound(e.data))/8000>11,(e.ended-e.began,len(sound(e.data))/8000))
c.get(S+"/transmission"); x=[a for a in air() if a["bitrate"]==96 and a["kind"]=="mount"]; check("the new one is in use",x and x[0]["kbps"]<165,x)
c.post(S+"/quality",{"on_demand":False}); check("back to always on",rest()); time.sleep(8); a=air(); check("nothing rests",all(not x["asleep"] and x["online"] for x in a),a)
for m in c.get(S+"/mounts"):
    if m["name"] in ("ref.flac","t50.aac"): c.delete(f"{S}/mounts/{m['id']}")
done()
