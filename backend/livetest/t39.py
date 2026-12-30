"""Links recorded between one track and the next: in the queue, and in a playlist played in order."""
from lib import *
import math, struct, threading
def voice(sec,f=700): # a tone nobody else plays
    r=8000; d=b"".join(struct.pack("<h",int(12000*math.sin(2*math.pi*f*i/r))) for i in range(int(sec*r)))
    return b"RIFF"+struct.pack("<I",36+len(d))+b"WAVEfmt "+struct.pack("<IHHIIHH",16,1,1,r,r*2,2,16)+b"data"+struct.pack("<I",len(d))+d
c=admin(); S="/api/stations/demo"; q=lambda:c.get(S+"/queue")
for _ in range(20):
    if len(q())>=3: break
    time.sleep(1)
rows=q(); check("a queue to work on",len(rows)>=3,len(rows)); a,b=rows[1],rows[2]
m=c.req("POST",f"{S}/voice?title=Between&over=3&after={a['id']}",raw=voice(8)); check("recorded",c.status==200,m); r=q(); i=[x["title"] for x in r].index("Between") if any(x["title"]=="Between" for x in r) else -1
check("right after its track",i>0 and r[i-1]["title"]==a["title"] and r[i+1]["title"]==b["title"],[x["title"] for x in r]); check("it is not a track",i>0 and r[i]["is_jingle"] and r[i]["manual"])
check("the music comes in 3 seconds before the end",abs(m["length"]-3-m["start_next"])<0.6,(m["length"],m["start_next"]))
x=c.req("POST",f"{S}/voice?title=Late&after=999999",raw=voice(2)); check("a track already gone",c.status==400 and "Voice clips" in str(x),x)
# the first of the queue is already loaded by the audio engine: the link must still come right after it
r=q(); first=r[0]; m2=c.req("POST",f"{S}/voice?title=Second&after={first['id']}&over=3",raw=voice(6,900)); time.sleep(3); r2=q(); t=[y["title"] for y in r2]
check("after a track already loaded",t[:2]==[first["title"],"Second"] or t[0]=="Second",t)
# on air: skip until it plays, and listen
out=[]
def ear(sec):
    k=subprocess.run(["ffmpeg","-v","quiet","-t",str(sec),"-i",f"http://{HOST}:8000/listen/demo/radio.mp3","-ac","1","-ar","8000","-f","s16le","-"],capture_output=True).stdout; out.append(k)
th=threading.Thread(target=ear,args=(45,)); th.start(); time.sleep(4)
if r2[0]["title"]==first["title"]: c.post(S+"/skip"); time.sleep(8)
c.post(S+"/skip"); th.join()
def share(pcm,f): # how much of each half second is that tone
    n=4000; res=[]
    for i in range(0,len(pcm)//2-n,n):
        w=struct.unpack(f"<{n}h",pcm[i*2:(i+n)*2]); k=2*math.cos(2*math.pi*f/8000); s1=s2=0.
        for v in w: s1,s2=v+k*s1-s2,s1
        tot=sum(v*v for v in w)+1; res.append((s1*s1+s2*s2-k*s1*s2)/n*2/tot)
    return res
z=share(out[0],900); on=[i for i,v in enumerate(z) if v>.5]; check("heard on air",len(on)>=5,[round(v,2) for v in z])
h=c.get(S+"/history?limit=5") if False else None
np=c.get("/api/public/demo/nowplaying"); check("it does not show up as a track","Second" not in json.dumps(np.get("history",[])),np.get("history"))
# a playlist played in order
ms=c.get(S+"/media?limit=4")["rows"][:3] if "rows" in (c.get(S+"/media?limit=4") or {}) else c.get(S+"/media")["files"][:3]
p=c.post(S+"/playlists",{"name":"In order","type":"default","source":"songs","order":"sequential","is_enabled":False}); c.post(f"{S}/playlists/{p['id']}/songs",{"ids":[y["id"] for y in ms]}); L=c.get(f"{S}/playlists/{p['id']}/songs"); check("three tracks",len(L)==3,L)
c.req("POST",f"{S}/voice?title=Link+one&playlist={p['id']}&song={L[0]['id']}",raw=voice(3)); check("between the first and the second",[y["title"] for y in c.get(f"{S}/playlists/{p['id']}/songs")]==[L[0]["title"],"Link one",L[1]["title"],L[2]["title"]],[y["title"] for y in c.get(f"{S}/playlists/{p['id']}/songs")])
c.req("POST",f"{S}/voice?title=Opening&playlist={p['id']}",raw=voice(3)); check("before them all",c.get(f"{S}/playlists/{p['id']}/songs")[0]["title"]=="Opening")
p["order"]="shuffle"; c.put(f"{S}/playlists/{p['id']}",p); x=c.req("POST",f"{S}/voice?title=No&playlist={p['id']}",raw=voice(3)); check("not where the order changes",c.status==400,x)
c.delete(f"{S}/playlists/{p['id']}"); done()
