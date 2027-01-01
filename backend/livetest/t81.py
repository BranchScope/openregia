"""An ad for each area: who listens from Milan hears that of Milan, and nobody hears a click. Every recording is a tone of its own.
With "sounds" every address has a sound of its own, and the ads have it too."""
from lib import *
import array, math, re, struct, threading, uuid
c=admin(); MODE=sys.argv[1] if len(sys.argv)>1 else "plain"; RATE=11025
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
# ---- where the listeners are: a database of addresses made here
def mmdb(nets):
    def enc(v):
        if isinstance(v,str): b=v.encode(); return bytes([2<<5|len(b)])+b
        if isinstance(v,float): return bytes([3<<5|8])+struct.pack(">d",v)
        if isinstance(v,int): b=v.to_bytes(8,"big").lstrip(b"\0"); return (bytes([6<<5|len(b)]) if len(b)<=4 else bytes([len(b),2]))+b
        if isinstance(v,list): return bytes([len(v),4])+b"".join(map(enc,v))
        return bytes([7<<5|len(v)])+b"".join(enc(k)+enc(x) for k,x in v.items())
    data=b""; at=[]
    for _,v in nets: at.append(len(data)); data+=enc(v)
    nodes=[[None,None]]
    for (ip,_),off in zip(nets,at):
        n=int.from_bytes(bytes(map(int,ip.split("."))),"big")>>8; k=0
        for i in range(23,-1,-1):
            b=n>>i&1
            if i==0: nodes[k][b]=("d",off); break
            if nodes[k][b] is None: nodes.append([None,None]); nodes[k][b]=len(nodes)-1
            k=nodes[k][b]
    N=len(nodes); rec=lambda x: N if x is None else N+16+x[1] if isinstance(x,tuple) else x
    tree=b"".join(rec(a).to_bytes(3,"big")+rec(b).to_bytes(3,"big") for a,b in nodes)
    meta={"node_count":N,"record_size":24,"ip_version":4,"database_type":"Test","languages":["en"],"binary_format_major_version":2,"binary_format_minor_version":0,"build_epoch":1767225600,"description":{"en":"test"}}
    return tree+b"\0"*16+data+b"\xab\xcd\xefMaxMind.com"+enc(meta)
def spot(cc,city,lat,lon): return {"country":{"iso_code":cc},"city":{"names":{"en":city}},"location":{"latitude":lat,"longitude":lon}}
AT={"milan":"203.0.113.7","monza":"203.0.114.7","naples":"198.51.100.7","paris":"192.0.2.7","nowhere":"198.18.0.7"}
c.req("POST","/api/settings/geo",raw=mmdb([("203.0.113.0",spot("IT","Milan",45.4643,9.1895)),("203.0.114.0",spot("IT","Monza",45.5845,9.2744)),("198.51.100.0",spot("IT","Naples",40.8522,14.2681)),("192.0.2.0",spot("FR","Paris",48.8534,2.3488))]),headers={"Content-Type":"application/octet-stream"},want=200)
old=c.get("/api/settings"); c.put("/api/settings",{"trust_proxy":True},want=200)
# ---- a station with its music and its ads
name="ads-"+MODE; c.delete(f"/api/stations/{name}?confirm={name}&files=1")
st=c.post("/api/stations",{"name":name}); S=f"/api/stations/{st['id']}"
HZ={"music-1":300,"music-2":340,"music-3":380,"all":900,"milan":1300,"naples":1700,"france":2100}; SEC={"all":9,"milan":9,"naples":6.5,"france":9.4}
def sound(n,sec,pad=0):
    f=f"/tmp/t81-{n}.flac"; h=HZ[n]
    subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='0.3*sin(2*PI*{h}*t)|0.3*sin(2*PI*{h}*t)':s=44100:d={sec}","-af",f"afade=d=0.02,afade=t=out:st={sec-.02}:d=0.02,adelay={pad}:all=1,apad=pad_dur={pad/1000}","-metadata",f"title={n}","-metadata","artist=Test",f],check=True)
    b=open(f,"rb").read(); return c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":n+".flac","dir":"" if n[0:5]=="music" else "Ads"}),raw=b,want=200)["media"]["id"]
b=c.get(S)["broadcast"]; b.update({"crossfade_type":"none" if MODE=="cut" else "normal","crossfade_seconds":3,"loudness_enabled":MODE=="radio","auto_cue":False,"encode_on_demand":False,"low_delay":MODE!="cut","hls_segment":4,"processing":"radio" if MODE=="radio" else "none"})
def own(louder): return {"eq":[0]*6,"squeeze":[0]*3,"speed":5,"louder":louder,"even":False}
if MODE=="sounds": b.update({"processing":"ear","ear":own(4),"hls_sound":"ear","hls_ear":own(-2)})
LOUD={"mp3":-6.5,"aac high.aac":-16.5,"aac small.aac":-10.5,"pieces":-12.5} if MODE=="sounds" else {} # dB. The recordings are at -10.5
c.put(S,{"broadcast":b,"enable_hls":True})
ids={n:sound(n,SEC.get(n,24),400 if n in SEC else 0) for n in HZ}
c.post(S+"/media/batch",{"do":"playlists","ids":[ids[n] for n in ids if n in SEC],"add":[],"set":[]})
ms=c.get(S+"/mounts"); ms=ms if isinstance(ms,list) else ms["mounts"]; main=ms[0]["name"]
for n,f,k in (("high.aac","aac",96),("small.aac","aacplus",48),("open.opus","opus",64)): c.post(S+"/mounts",{"name":n,"format":f,"bitrate":k,**({"high.aac":{"sound":"ear","ear":own(-6)},"small.aac":{"sound":"plain"}}.get(n,{}) if MODE=="sounds" else {})})
pl=c.get(S+"/playlists"); pl=pl if isinstance(pl,list) else pl["rows"]
if pl: c.put(f"{S}/playlists/{pl[0]['id']}",{"folders":[]}); c.post(S+"/media/batch",{"do":"playlists","ids":[ids[n] for n in ids if n in SEC],"remove":[pl[0]["id"]]})
else: p=c.post(S+"/playlists",{"name":"Music"}); c.post(S+"/media/batch",{"do":"playlists","ids":[ids[n] for n in ids if n not in SEC],"add":[p["id"]]},want=200)
place=lambda n,lat,lon: {"name":n,"full":n,"lat":lat,"lon":lon}
V=[{"name":"Milano","places":[place("Milan",45.4643,9.1895)],"km":30,"spots":[ids["milan"]]},{"name":"Napoli","places":[place("Naples",40.8522,14.2681)],"km":60,"spots":[ids["naples"]]},{"name":"France","countries":["FR"],"spots":[ids["france"]]}]
c.put(S,{"timezone":"Etc/UTC"}); now=time.time(); hm=lambda d: int(time.strftime("%H%M",time.gmtime(now+d*60)))
AD={"name":"Sponsor","start_time":hm(2 if MODE=="sounds" else -20),"end_time":hm(40),"per_day":200,"spots":[ids["all"]],"versions":V,"is_enabled":True}
r=c.post(S+"/campaigns",{**AD,"versions":[{**V[0],"places":[]}]}); check("an area without a place is refused",c.status==400,r)
r=c.post(S+"/campaigns",{**AD,"versions":[{**V[0],"spots":[ids["music-1"]]}]}); check("a recording that is too long is refused",c.status==400,r)
ad=c.post(S+"/campaigns",AD,want=201); check("the sponsor has its areas",len(ad.get("versions") or [])==3 and ad["versions"][0]["files"],ad)
c.post(S+"/restart"); wait(lambda: c.get(S+"/overview")["status"]["running"])
check("on air",wait(lambda: "music" in json.dumps(c.get(f"/api/public/{name}/nowplaying")["now"]),40),c.get(S+"/overview"))
class Ear(threading.Thread):
    def __init__(s,path,where,port=8000): super().__init__(daemon=True); s.path,s.where,s.data,s.end=path,where,b"",False; s.start()
    def run(s):
        h=http.client.HTTPConnection(HOST,8000,timeout=40); h.request("GET",f"/listen/{name}/{s.path}",headers={"X-Real-IP":AT[s.where],"User-Agent":f"Ear/{s.where}"}); r=h.getresponse()
        while not s.end:
            b=r.read1(4096)
            if not b: break
            s.data+=b
class Pieces(threading.Thread):
    def __init__(s,q,where): super().__init__(daemon=True); s.q,s.where,s.got,s.end,s.init,s.private=q,where,{},False,b"",0; s.start()
    def get(s,p):
        h=http.client.HTTPConnection(HOST,8080,timeout=12); h.request("GET",f"/hls/{name}/{p}",headers={"X-Real-IP":AT[s.where],"User-Agent":"Pieces/"+s.where}); r=h.getresponse(); b=r.read()
        if "private" in (r.getheader("Cache-Control") or ""): s.private+=1
        return b if r.status==200 else b""
    def run(s):
        while not s.end:
            try:
                l=s.get(s.q+".m3u8").decode(); m=re.search(r'MAP:URI="(.*?)"',l)
                if m and not s.init: s.init=s.get(m[1])
                for f,x in re.findall(r"^(\S+_(\d+)\.(?:aac|m4s))$",l,re.M):
                    if int(x) not in s.got: s.got[int(x)]=s.get(f)
            except Exception as e: print("    pieces",repr(e))
            time.sleep(1)
def pitches(data,kind):
    f=f"/tmp/t81-heard.{kind}"; open(f,"wb").write(data)
    p=subprocess.run(["ffmpeg","-v","error","-i",f,"-f","s16le","-ar",str(RATE),"-ac","1","-"],capture_output=True); x=array.array("h",p.stdout); w=RATE//20; out=[]
    for i in range(int(1.5*RATE),len(x)-w-2,w):
        y=x[i:i+w+2]
        if max(y)<300: out.append((i/RATE,0,0)); continue
        num=sum((y[j]+y[j+2])*y[j+1] for j in range(w)); den=2*sum(v*v for v in y[1:w+1]) or 1; k=max(-1,min(1,num/den))
        out.append((i/RATE,math.acos(k)*RATE/2/math.pi,max(abs(y[j]-2*k*y[j+1]+y[j+2]) for j in range(w))/max(y)))
    return out
def loud(kind,a):
    """How loud a piece of what was heard last is."""
    x=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",f"/tmp/t81-heard.{kind}","-f","s16le","-ar",str(RATE),"-ac","1","-"],capture_output=True).stdout)[int((a[1]+.3)*RATE):int((a[1]+a[2]-.3)*RATE)]
    return round(10*math.log10(max(2*sum(v*v for v in x)/max(len(x),1),1))-90.31,1)
def story(p):
    """What played, with how long each lasted."""
    out=[]
    for t,hz,_ in p:
        n=next((n for n,h in HZ.items() if abs(h-hz)<12),"" if hz else "-")
        if n and (not out or out[-1][0]!=n): out.append([n,t,t])
        elif n: out[-1][2]=t
    return [(n,round(a,2),round(b-a,2)) for n,a,b in out if b-a>.12]
qs=re.findall(r"^(\S+)\.m3u8$",c.get(f"/hls/{name}/live.m3u8").decode(),re.M)
ears={f"{k} {p} {w}" if p!=main else f"{k} {w}":Ear(p,w) for k,p,w in (("mp3",main,"milan"),("mp3",main,"naples"),("mp3",main,"nowhere"),("aac","high.aac","monza"),("aac","high.aac","paris"),("aac","small.aac","milan"),("opus","open.opus","milan"))}
hls={w:Pieces(qs[-1],w) for w in ("milan","naples","nowhere")}
on=lambda: c.get(S+"/overview")
def aired(): return c.get(f"{S}/campaigns/{ad['id']}/report")["total"]
t0=time.time(); got=wait(lambda: aired(),240,2); print(f"    the ad went on air after {time.time()-t0:.0f} s"); time.sleep(3); late=Ear(main,"milan"); time.sleep(50)
for e in list(ears.values())+list(hls.values())+[late]: e.end=True
time.sleep(1.5)
WANT={"milan":"milan","monza":"milan","naples":"naples","paris":"france","nowhere":"all"}
def judge(label,data,kind,want,part=False):
    p=pitches(data,kind); s=story(p); print("    ",label,s); ads=[x for i,x in enumerate(s) if x[0] in SEC and i>0 and i+1<len(s) and (part or s[i-1][1]>1.5)]
    check(f"{label}: hears {want} and only that",{x[0] for x in ads}=={want},ads)
    if not ads: return
    a=ads[-1]; want_db=next((v for k,v in LOUD.items() if label.startswith(k)),None)
    if want_db and not part: l=[loud(kind,y) for y in (a,[y for y in s if y[0].startswith("music") and y[2]>4][-1])]; check(f"{label}: the ad and the music with the sound of the address, {want_db} dB",all(abs(v-want_db)<1 for v in l),l)
    if not part: check(f"{label}: all of it",abs(a[2]-SEC[want])<.35,a)
    i=s.index(a); q=[x for x in s if x[0]=="-" and x[1]>a[1]-3 and x[1]<a[1]+SEC["all"]+2]; check(f"{label}: a breath before and after, and no more",sum(x[2] for x in q)<1.4+max(0,SEC["all"]-SEC[want]),q)
    check(f"{label}: then the music",i+1<len(s) and any(x[0].startswith("music") for x in s[i+1:]),s)
    edge=[(round(t,2),round(o,2)) for t,hz,o in p if hz and o>.3 and a[1]-.9<t<a[1]+SEC["all"]+1.2 and not any(abs(t-x)<.12 for y in s for x in (y[1],y[1]+y[2]))]; check(f"{label}: no clicks",not edge,edge[:6])
for k,e in ears.items(): judge(k,e.data,{"mp3":"mp3","aac":"aac","opu":"ogg"}[k[:3]],"all" if k.startswith("opus") else WANT[e.where])
for w,e in hls.items(): judge("pieces "+w,e.init+b"".join(e.got[n] for n in sorted(e.got)),"mp4" if e.init else "aac",WANT[w]); check(f"pieces {w}: those that change are not for everybody",e.private>0,e.private)
judge("who comes in the middle",late.data,"mp3","milan",True)
r=c.get(f"{S}/campaigns/{ad['id']}/report"); print("    ",r.get("areas"),r["plays"][:1])
L=[p for p in r["plays"] if p.get("heard")]; print("    ",[(p["at"][11:19],p["listeners"],p["heard"]) for p in L])
check("the report counts who heard each",L and {"Milano":5,"Napoli":2,"France":1} in [p["heard"] for p in L] and all(a["heard"]==sum(p["heard"].get(a["name"],0) for p in L) for a in r["areas"]),r["areas"])
v=c.req("GET",f"{S}/campaigns/{ad['id']}/report?format=csv"); check("the file for the sponsor has the areas",b"Milano" in v and b"Napoli" in v,v[:300])
if failed and "log" in sys.argv: print(str(c.get(S+"/logs").get("text",""))[-3000:])
# ---- without areas the addresses go back to how they were
c.put(f"{S}/campaigns/{ad['id']}",{"versions":[]},want=200); check("it asks for a restart to go back",wait(lambda: on()["status"].get("needs_restart",True),10),"")
if "stay" not in sys.argv: c.delete(f"/api/stations/{name}?confirm={name}&files=1")
c.delete("/api/settings/geo"); c.put("/api/settings",{"trust_proxy":old["trust_proxy"]}); done()
