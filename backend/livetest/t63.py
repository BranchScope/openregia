"""The automatic quality about three seconds behind: pieces given out in bits, as soon as they are there."""
from lib import *
import re, array, math
from datetime import datetime, timezone
c=admin(); S="/api/stations/demo"; NP="/api/public/demo/nowplaying"
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def station(**b):
    st=c.get(S); h=b.pop("enable_hls",st["enable_hls"]); st["enable_hls"]=h; st["broadcast"].update(b); r=c.put(S,st,want=200); c.post(S+"/restart"); time.sleep(4); wait(lambda: C().get(NP).get("online")); time.sleep(12); return r
before=c.get(S); q0=[x["bitrate"] for x in c.get(S+"/hls")] if c.get(S+"/hls") else []
get=lambda p: C().get("/hls/demo/"+p)
hls=lambda: [a for a in c.get(S+"/transmission")["audio"] if a["kind"]=="hls"]
print("== on"); r=station(low_delay=True,enable_hls=True,encode_on_demand=False); check("saved",r["broadcast"]["low_delay"])
check("the page knows it",C().get(NP)["low_delay"] is True); check("nobody listens: nothing is encoded",all(a["asleep"] for a in hls()),hls())
t=time.time(); m=get("live.m3u8").decode(); q=[l for l in m.splitlines() if l and l[0]!="#"][-1]; l=get(q).decode(); took=time.time()-t; n=q[:-5]; check("the list is ready at once",took<2.5 and "#EXT-X-VERSION:9" in l,(took,l))
per=float(re.search(r"PART-TARGET=([\d.]+)",l)[1]); hold=float(re.search(r"PART-HOLD-BACK=([\d.]+)",l)[1]); check("a player stays a little more than two seconds behind",2<=hold<2.6 and hold>=per*3-.01,(per,hold))
last=re.search(r'PRELOAD-HINT:TYPE=PART,URI="(.+)_(\d+)\.(\d+)\.m4s"',l); check("it says what comes next",last,l)
late=[]; waited=[]; msn,part=int(last[2]),int(last[3]); count=l.count(f"{n}_{msn-1}.") # bits of a whole piece
bits=len(re.findall(rf'URI="{n}_{msn-1}\.\d+\.m4s"',l)); sound=get(n+"_init.mp4"); check("what comes before the first",sound[4:8]==b"ftyp" and b"mp4a" in sound)
for i in range(16):
    t=time.time(); l=get(f"{n}.m3u8?_HLS_msn={msn}&_HLS_part={part}").decode(); waited.append(time.time()-t); name=f"{n}_{msn}.{part}.m4s"
    if name not in l: check("the list waits for "+name,False,l); break
    b=get(name); sound+=b
    if i>1: # when its last sample was on air, from the list
        at=[x for x in l[:l.index(name)].splitlines() if "DATE-TIME" in x][-1][25:]; end=datetime.fromisoformat(at.replace("Z","+00:00")).timestamp()+(part+1)*per; late.append(time.time()-end)
    part+=1
    if part==bits: msn,part=msn+1,0
check("every bit is there right after its sound",max(late)<.45,late); check("asking for it before waits for it",sum(w>.2 for w in waited)>=10 and max(waited)<1.6,waited)
r=subprocess.run(["ffmpeg","-v","warning","-i","-","-ac","1","-ar","8000","-f","s16le","-"],input=sound,capture_output=True); a=array.array("h"); a.frombytes(r.stdout[:len(r.stdout)//2*2]); check("the bits play one after the other",abs(len(a)/8000-16*per)<.3 and math.sqrt(sum(x*x for x in a)/len(a))>100,(len(a)/8000,16*per,r.stderr[:300]))
whole=get(f"{n}_{msn-1}.m4s"); check("a whole piece is there too",len(whole)>len(get(f"{n}_{msn-1}.0.m4s"))*3)
for bad in (f"{n}_{msn+9}.0.m4s",f"{n}_{msn}.77.m4s","nothing_1.0.m4s",f"{n}_x.0.m4s",f"{n}_{msn-900}.m4s"): get(bad)
x=C(); t=time.time(); x.get(f"/hls/demo/{n}_{msn+9}.0.m4s"); check("what does not exist is refused at once",x.status==404 and time.time()-t<1,x.status)
r=subprocess.run(["ffmpeg","-v","warning","-t","12","-i",f"http://{HOST}:8080/hls/demo/live.m3u8","-ac","1","-ar","8000","-f","s16le","-"],capture_output=True); check("an ordinary player goes through it too",abs(len(r.stdout)/16000-12)<.6 and b"error" not in r.stderr.lower(),(len(r.stdout)/16000,r.stderr[-300:]))
check("its listeners are counted",wait(lambda: c.get(S+"/transmission")["hls"]["listeners"]>=1,10))
print("== with the encoding on demand"); station(encode_on_demand=True); l=get(q).decode(); check("they go together","EXT-X-PART" in l and get(n+"_init.mp4")[4:8]==b"ftyp",l)
print("== off"); station(low_delay=False,encode_on_demand=False); l=get(q).decode(); check("as it always was","EXT-X-PART" not in l and ".aac" in l,l); check("and the page knows",C().get(NP)["low_delay"] is False)
station(enable_hls=before["enable_hls"],low_delay=before["broadcast"]["low_delay"],encode_on_demand=before["broadcast"]["encode_on_demand"])
done()
