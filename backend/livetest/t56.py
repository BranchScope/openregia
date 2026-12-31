"""A show shared between two radios: the other one moves over when it really begins, comes back when it ends, and nobody hears
a hole nor what the first radio was playing before and after."""
from lib import *
import array, datetime, http.client, math, threading, zoneinfo
c=admin(); old=c.get("/api/settings").get("base_url",""); c.put("/api/settings",{"base_url":f"http://{HOST}:8080"})
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def radio(name,tracks): # a radio made of tones: they can be told apart
    r=c.post("/api/stations",{"name":name}); n=r["short_name"]; T=f"/api/stations/{n}"; ids={}
    for p in c.get(T+"/playlists"): c.delete(T+f"/playlists/{p['id']}")
    for pl,(f,sec,many) in tracks.items():
        p=c.post(T+"/playlists",{"name":pl,"type":"default","is_enabled":pl!="Show"}); ids[pl]=p["id"]
        for i in range(many):
            q=f"/tmp/{f}-{i}.mp3"; subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"sine=frequency={f}:duration={sec}","-af","volume=2","-ac","2","-metadata",f"title={pl} {i}","-metadata",f"artist={name}","-b:a","128k",q],check=True); b=open(q,"rb").read()
            c.req("POST",T+"/media/upload?"+urllib.parse.urlencode({"id":f"{n}-{f}-{i}-0000","offset":0,"total":len(b),"name":f"{f}-{i}.mp3","dir":pl}),raw=b,want=200)
    files=lambda: [m for pl in tracks for m in c.get(T+"/media?"+urllib.parse.urlencode({"dir":pl,"limit":50}))["files"] if m.get("length")]
    want=sum(m for _,_,m in tracks.values()); wait(lambda: len(files())==want,60); check(f"{name}: {want} tracks",len(files())==want,files())
    for pl in tracks: c.post(T+f"/playlists/{ids[pl]}/folders",{"path":pl},want=200)
    return T,n,ids
A,a,ia=radio("T56 one",{"Music":(500,15,4),"Show":(900,25,4)}); B,b,ib=radio("T56 two",{"Music":(300,170,3)})
for T in (A,B): c.post(T+"/start"); wait(lambda: c.get(T+"/overview")["status"]["running"]); check("on air",wait(lambda: (c.get(T+"/overview").get("on_air") or {}).get("title"),40))

print("== the link")
tz=zoneinfo.ZoneInfo(c.get(A)["timezone"]); now=datetime.datetime.now(tz); s=(now+datetime.timedelta(minutes=2)).replace(second=0,microsecond=0); e=s+datetime.timedelta(minutes=2); hm=lambda d: d.hour*100+d.minute
sh=c.post(A+"/shows",{"name":"The shared one","text":"From one radio to the other"}); c.post(A+"/given",{"show_id":sh["id"]}); check("a show without times can't be shared",c.status==400,c.status)
c.put(A+f"/playlists/{ia['Show']}",{"is_enabled":True,"schedule":[{"start_time":hm(s),"end_time":hm(e),"days":[]}]}); c.put(A+f"/shows/{sh['id']}",{"playlists":[ia["Show"]]})
g=c.post(A+"/given",{"show_id":sh["id"]}); check("the link",c.status==201 and "/api/shared/" in g["link"],g); v=C(); path=urllib.parse.urlparse(g["link"]).path; d=v.get(path); check("not on the air yet: there is nothing to hear",(v.req("GET",urllib.parse.urlparse(d["stream"]).path+"?"+urllib.parse.urlparse(d["stream"]).query),v.status)[1]==503,v.status); check("what it says",d["name"]=="The shared one" and d["station"]=="T56 one" and d["on"] is False and "/listen/" in d["stream"] and len(d["times"])>=7,d)
v.get(path[:-3]+"xyz"); check("another key says nothing",v.status==404,v.status)
for bad in ("hello","http://127.0.0.1:5432/api/shared/x",f"http://{HOST}:8080/api/shared/nothing",f"http://{HOST}:8080/api/status"): r=c.post(B+"/taken",{"link":bad}); check("refused: "+bad,c.status==400,(c.status,r))
t=c.post(B+"/taken",{"link":g["link"]}); check("taken",c.status==201 and t["name"]=="The shared one" and t["from"]=="T56 one" and len(t["times"])>=7,t); check("the link isn't told again","link" not in t,t)
check("in the schedule",[x for x in v.get(f"/api/public/{b}/schedule") if x["kind"]=="shared" and "T56 one" in x["title"]],v.get(f"/api/public/{b}/schedule")[:2]); r=c.get(A+"/given")[0]; check("the first radio knows who takes it",r["partner"]=="T56 two" and r["seen_at"],r)
check("nothing to start again",not c.get(B+"/overview")["status"].get("needs_restart"),c.get(B+"/overview")["status"])

print("== on air there too"); buf=bytearray(); on=[True]; end=e.timestamp()+75; seen=[]; cut=[]
def hear():
    h=http.client.HTTPConnection(HOST,8080,timeout=30); m=v.get(f"/api/public/{b}/nowplaying"); h.request("GET",urllib.parse.urlparse(m["listen_url"]).path); r=h.getresponse()
    while time.time()<end: buf.extend(r.read1(65536) or b"")
    h.close()
th=threading.Thread(target=hear); th.start(); began=time.time()
while time.time()<end:
    n=v.get(f"/api/public/{b}/nowplaying"); w=n["now"]["title"] if n.get("now") else None; o=c.get(B+"/taken")[0]["on_air"]
    if not seen or seen[-1][1:]!=(w,o): seen.append((round(time.time()-s.timestamp(),1),w,o)); print("   ",seen[-1])
    if o and len(seen)>1 and not any(x[1]=="partner" for x in seen) and time.time()>s.timestamp()+60: r=c.get(A+"/given")[0]; check("the first radio sees it on air there",r["on_air"] and r["listeners"]>=1,r); seen.append((0,"partner",o))
    if o and not cut and time.time()>s.timestamp()+80: # the line drops in the middle of the show
        l=[x for x in c.get(A+"/reports/listeners/live") if "iquidsoap" in json.dumps(x)]; check("the other radio is one of the listeners",len(l)==1,l); cut.append(c.delete(A+f"/reports/listeners/live/{l[0]['id']}")) if l else cut.append(0); check("the line drops",c.status==200,c.status)
    time.sleep(1)
th.join(); open("/tmp/b.mp3","wb").write(buf); pcm=array.array("h",subprocess.run(["ffmpeg","-v","quiet","-i","/tmp/b.mp3","-ac","1","-ar","8000","-f","s16le","-"],capture_output=True).stdout)
W=1600; row=[] # a fifth of a second at a time
for i in range(0,len(pcm)-W,W):
    w=pcm[i:i+W]; tot=sum(x*x for x in w); p={}
    for f in (300,500,900):
        k=2*math.cos(2*math.pi*f/8000); x1=x2=0.
        for x in w: x1,x2=x+k*x1-x2,x1
        p[f]=(x1*x1+x2*x2-k*x1*x2)/W*2/max(tot,1)
    row.append((0 if tot/W<60**2 else max(p,key=p.get) if max(p.values())>.5 else -1,p[500] if tot/W>60**2 else 0))
runs=[]
for f,_ in row:
    if runs and runs[-1][0]==f: runs[-1][1]+=1
    else: runs.append([f,1])
print("   ",[(f,round(n/5,1)) for f,n in runs if n>1]); loud=[f for f,n in runs if f>0 and n>=5]; only=[f for i,f in enumerate(loud) if not i or loud[i-1]!=f]
check("its music, the show, its music again",only==[300,900,300],only); check("no holes",max([n for f,n in runs[1:] if f==0] or [0])<=3,[n/5 for f,n in runs if f==0]); check("never what the other radio plays outside the show",sum(x>.3 for _,x in row)<=2,sum(x>.3 for _,x in row))
air=[x[0] for x in seen if x[2]]; off=next((x[0] for x in seen if air and x[0]>air[0] and not x[2] and x[1]!="partner"),0); long=sum(n for f,n in runs if f==900)/5; check("the whole show",off-air[0]>90 and off-air[0]-9<=long<=off-air[0]+2,(long,air[:1],off)); shown=[x[1] for x in seen if x[2]]; check("the titles come from the other radio",sum(str(x).startswith("Show") for x in shown)>=3 and "The shared one" not in shown,seen)
hist=[h for h in c.get(B+"/reports/timeline")["rows"] if h["title"].startswith("Show")]; check("in the history, with where it comes from",len(hist)>=3 and all(h["playlist"]=="The shared one (T56 one)" and h["artist"]=="T56 one" for h in hist),hist[:1]); check("back to normal",c.get(B+"/taken")[0]["on_air"] is False and seen[-1][1].startswith("Music"),seen[-1])

print("== the end"); c.put(B+f"/taken/{t['id']}",{"is_enabled":False}); check("paused: out of the schedule",c.status==200 and not [x for x in v.get(f"/api/public/{b}/schedule") if x["kind"]=="shared"])
c.delete(A+f"/given/{g['id']}"); v.get(path); check("no longer shared",v.status==404,v.status); c.delete(B+f"/taken/{t['id']}"); check("left",c.status==200 and c.get(B+"/taken")==[])
for n in (a,b): c.post(f"/api/stations/{n}/stop"); c.delete(f"/api/stations/{n}?files=1&confirm={n}")
c.put("/api/settings",{"base_url":old}); done()
