"""What administrators see of the broadcast, and the video of the public page drawn by the devices: in time with what each of them hears."""
from lib import *
import base64, re, threading, uuid
c=admin(); S="/api/stations/demo"
def wait(f,t=60,every=0.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
class Events: # a page that receives live updates
    def __init__(s,path,cookie=None):
        s.all=[]; s.con=http.client.HTTPConnection(HOST,8080,timeout=60); s.con.request("GET",path,headers={"Accept":"text/event-stream",**({"Cookie":cookie} if cookie else {})}); s.r=s.con.getresponse(); s.status=s.r.status
        if s.status==200: threading.Thread(target=s.run,daemon=True).start()
    def run(s):
        kind=""
        try:
            while l:=s.r.readline().decode():
                if l.startswith("event: "): kind=l[7:].strip()
                elif l.startswith("data: "): s.all.append((time.time(),kind,json.loads(l[6:])))
        except Exception: pass
    def of(s,kind): return [x[2] for x in list(s.all) if x[1]==kind]
    def close(s): s.con.sock and s.con.sock.close()
LRC="[00:05.00]First line\n[00:20.00]Second line"
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","aevalsrc=0.4*sin(2*PI*(200*t+12*t*t))*(1-between(t\\,19\\,20)):d=60:s=44100","-metadata","title=Pause","-metadata","artist=Chirpers","-b:a","128k","/tmp/pause.mp3"],check=True)
b=open("/tmp/pause.mp3","rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"pause.mp3","dir":""}),raw=b)
m=wait(lambda: next((m for m in (c.get(S+"/media?q=Pause") or {}).get("files",[]) if m["title"]=="Pause" and m["loudness"] is not None),None),40); check("a track with a pause",m,m)
c.put(f"{S}/media/{m['id']}",{**m,"lyrics":LRC}); c.put(S+"/video",{"page":False,"lyrics":True})
now=lambda: (c.get("/api/public/demo/nowplaying").get("now") or {}).get("title")
def play(): c.post(f"{S}/media/{m['id']}/queue?when=now"); return wait(lambda: now()=="Pause",30)

print("== the data of the broadcast")
x=C(); x.get(S+"/transmission"); check("not for everybody",x.status==401,x.status)
check("playing",play()); d=wait(lambda: (lambda d: d if d["source"]["file"] and any(a["kbps"] for a in d["audio"]) else None)(c.get(S+"/transmission")),20); s=d["source"]
check("the file on air",s["kind"]=="track" and s["title"]=="Pause" and s["file"]["codec"]=="mp3" and s["file"]["kbps"]==128 and s["file"]["rate"]==44100,s); check("its loudness and the correction",s["loudness"] is not None and abs(s["gain"])<=20,s)
ev=Events(S+"/transmission",c.ck); time.sleep(12); d=ev.of("state")[-1]; l=ev.of("levels")
mp3=[a for a in d["audio"] if a["kind"]=="mount" and a["format"]=="mp3"]; check("the addresses are measured",mp3 and all(abs(a["kbps"]-a["bitrate"])<=a["bitrate"]*0.06 for a in mp3),d["audio"])
hls=[a for a in d["audio"] if a["kind"]=="hls"]; check("the automatic quality takes what it says",len(hls)>1 and all(0<a["kbps"]<=a["bitrate"]*1.12+4 for a in hls),hls)
check("every second",10<=len(ev.of("state"))<=14,len(ev.of("state"))); check("the levels, ten times a second",90<len(l)<130,len(l))
want=s["loudness"]+s["gain"]; check("the sound is as loud as it should be",abs(l[-1]["loudness"]-want)<2 and -30<l[-1]["left"]<=0,(l[-1],want)); check("nothing is cut",l[-1]["full"]==0,l[-1])
check("the server",d["server"]["cores"]>0 and d["server"]["total"]>0,d["server"]); ev.close()

print("== the video drawn by the devices")
np=lambda: c.get("/api/public/demo/nowplaying"); x=C(); x.get("/api/public/demo/stage"); check("off by default",x.status==404 and not np().get("video_on_device"),x.status)
c.put(S+"/video",{"page":True,"page_server":False}); n=np(); check("the page draws it, the server does not",n.get("video_on_device") and not n.get("video_url"),n)
play(); T=uuid.uuid4().hex; ev=Events("/api/public/demo/stage?shape=wide"); before=Events("/api/public/demo/stage"); check("whoever watches is counted",wait(lambda: c.get(S+"/transmission")["video"]["watchers"]==2,5))
p=subprocess.Popen(["ffmpeg","-v","error","-y","-t","26","-i",f"http://{HOST}:8080/listen/demo/radio.mp3?tag={T}","-ac","1","-ar","8000","-f","s16le","/tmp/heard.raw"])
at=wait(lambda: C().get("/api/public/demo/heard?tag="+T).get("at"),10); check("the server knows what they hear",at,at); p.wait(60)
AZ="ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"; b=ev.of("bars"); check("bars, once a second",20<=len(b)<=45 and all(x["count"]==64 and len(x["bars"])%64==0 for x in b),(len(b),b[:1])); look=ev.of("look"); check("how the video looks, once",len(look)==1 and set(look[0]["layouts"])=={"wide","tall","wide_lyrics","tall_lyrics"} and look[0]["name"],look); song=[x for x in ev.of("song") if x["lyrics"]]; check("the lyrics of the track",song and [w[1] for w in song[-1]["lyrics"]]==["First line","Second line"],song)
page=C().get("/").decode(); b1=ev.of("build"); check("the page and the server tell which version they are",len(b1)==1 and f'<meta name="openregia-build" content="{b1[0]}">' in page,(b1,page[-300:])); check("a page left open since before 1.6.2 gets no bars it would misread",before.of("look") and not before.of("bars")); before.close()
seen=[(x["at"]+i*2000/15,sum(q[i*64:i*64+64])) for x in b for q in [[AZ.index(y) for y in x["bars"]]] for i in range(len(q)//64)]
st=c.get(S); tag=st["branding"]["tagline"]; c.put(S,{"branding":{"tagline":"A new line"}}); check("a change of the look arrives at once",wait(lambda: ev.of("look")[-1]["tagline"]=="A new line",4,.2),ev.of("look")[-1:]); c.put(S,{"branding":{"tagline":tag}}); ev.close()
raw=open("/tmp/heard.raw","rb").read(); v=memoryview(raw[:len(raw)//2*2]).cast("h"); loud=[max(map(abs,v[k:k+80]))>500 for k in range(0,len(v)-80,80)] # hundredths of a second
k=next((k for k in range(60,len(loud)) if loud[k] and not any(loud[k-60:k-2])),None); check("the pause is heard",k,k)
if k:
    heard=at+k*10; top=max(x[1] for x in seen); near=[x for x in seen if abs(x[0]-heard)<2500]
    bars=next((y[0] for z,y in zip(near,near[1:]) if y[1]>top*0.15 and z[1]<=top*0.15 and any(w[1]<top*0.08 for w in near if w[0]<y[0])),None)
    check("the bars start again with the sound",bars and abs(bars-heard)<150,bars and bars-heard); print("   bars after the sound: %d ms"%(bars-heard) if bars else "")
    q=[x for x in song if x["at"]<=heard][-1] if any(x["at"]<=heard for x in song) else song[0]; pos=q["position"]+(heard-q["at"])/1000; check("the lyrics too",abs(pos-20)<0.2,pos); print("   the track is at %.2f s where the note starts, at 20"%pos)
c.put(S+"/video",{"page":False,"lyrics":False}); check("off again",not np().get("video_on_device")); c.delete(f"{S}/media/{m['id']}"); done()
