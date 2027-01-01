"""Listening in a tunnel: who stays a minute behind has that minute ready, finds what was missed on the way out, and everybody else gets
the same lists as before."""
from lib import *
import re, uuid
c=admin(); NAME="t164"; P=f"/api/public/{NAME}"; v=C()
def wait(f,t=30,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); st=c.post("/api/stations",{"name":NAME}); S=f"/api/stations/{st['id']}"
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","sine=500:d=300","-metadata","title=Long","-metadata","artist=Test","/tmp/t164.mp3"],check=True)
b=open("/tmp/t164.mp3","rb").read(); m=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"long.mp3","dir":""}),raw=b,want=200)["media"]["id"]
[c.delete(f"{S}/playlists/{x['id']}") for x in c.get(S+"/playlists")]; p=c.post(S+"/playlists",{"name":"Long"}); c.post(S+"/media/batch",{"do":"playlists","ids":[m],"add":[p["id"]]},want=200)
c.put(S,{"enable_hls":True,"enable_public_page":True,"broadcast":{"hls_segment":2,"hls_segments":6,"encode_on_demand":True}},want=200); c.post(S+"/restart")
text=lambda u: (lambda r: r.decode() if isinstance(r,bytes) else "")(v.req("GET",f"/hls/{NAME}/{u}"))
first=lambda q="": [x for x in text("live.m3u8"+q).split("\n") if x and x[0]!="#"]
nums=lambda t: [int(x) for x in re.findall(r"_(\d+)\.(?:aac|m4s)\n",t)]
long=lambda t: sum(float(x) for x in re.findall(r"#EXTINF:([\d.]+)",t)); behind=lambda t: float((re.search(r"EXT-X-START:TIME-OFFSET=-([\d.]+)",t) or [0,0])[1])

print("== off"); check("on air",wait(lambda: nums(text(first()[0])),60)); usual=text(first()[0])
check("the page does not offer it",v.get(P+"/nowplaying").get("aside") is None); check("asking for it gives the usual lists",first("?aside=1")==first() and "START" not in text(first()[0]+"?aside=1") and wait(lambda: len(nums(text(first()[0]+"?aside=1")))==6),first("?aside=1"))

print("== on"); c.put(S,{"broadcast":{"aside":True}},want=200); check("without starting the station again",not c.get(S)["needs_restart"]); check("the page is told",wait(lambda: v.get(P+"/nowplaying").get("aside")==60)); t=text(first()[0])
check("who does not want it has the list of before",wait(lambda: len(nums(text(first()[0])))==6) and "START" not in text(first()[0]) and first()==[x.split("?")[0] for x in first("?aside=1")],(len(nums(t)),first("?aside=1")))
print("     more than two minutes, so that the encoders go to sleep: the list begins again"); time.sleep(140)
q=first("?aside=1")[-1]; began=time.time(); t=text(q); took=time.time()-began; n=nums(t)
check("the first who comes finds the whole minute",long(t)>=62 and behind(t)==60,(long(t),behind(t))); check(f"and does not wait for it ({took:.1f} s)",took<4,took); check("no hole in the numbers",n==list(range(n[0],n[0]+len(n))),n)
at=[time.mktime(time.strptime(x[:19],"%Y-%m-%dT%H:%M:%S")) for x in re.findall(r"DATE-TIME:(\S+)",t)]; check("the pieces say when they were on air",60<time.mktime(time.gmtime())-at[0]<90 and time.mktime(time.gmtime())-at[-1]<8,(time.mktime(time.gmtime())-at[0],))
size=[len(v.req("GET",f"/hls/{NAME}/{q.split('.')[0]}_{x}.aac")) for x in n[-30:]]; check("and they are all there",min(size)>1000,size)
print("     a tunnel of 75 seconds"); time.sleep(75); u=nums(text(q)); check("what was missed is still in the list",n[-1]+1 in u and len(u)>len(n),(n[-1],u[0])); r=v.req("GET",f"/hls/{NAME}/{q.split('.')[0]}_{n[-1]+1}.aac"); check("and can be had",v.status==200 and len(r)>1000,v.status)

print("== in bits"); c.put(S,{"broadcast":{"low_delay":True}},want=200); wait(lambda: "PART" in text(first()[0])); t=text(first("?aside=1")[-1]); check("who is behind gets whole pieces",wait(lambda: len(nums(text(first("?aside=1")[-1])))>20) and "PART" not in t and "MAP" in t,t[:300]); check("who is near gets the bits","PART-HOLD-BACK" in text(first()[-1]) and "START" not in text(first()[-1]))
c.put(S,{"broadcast":{"aside":False}},want=200); check("off again",wait(lambda: v.get(P+"/nowplaying").get("aside") is None) and "START" not in text(first("?aside=1")[-1]))
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); done()
