"""The test channel: a hidden address to hear a playlist, another time of the schedule or another sound. The station goes on."""
from lib import *
import array, math, datetime, threading, operator
c=admin(); S="/api/stations/demo"; K=S+"/channel"; RATE=4000
now=lambda: c.get(K); over=lambda: c.get(S+"/overview")
def listen(path,sec,out=None):
    h=http.client.HTTPConnection(HOST,8080,timeout=30); h.request("GET",path); r=h.getresponse(); b=b""; t=time.time(); first=None
    while time.time()-t<sec and r.status==200:
        x=r.read1(8192)
        if not x: break
        if first is None: first=time.time()-t
        b+=x
    h.close(); res=(r.status,b,first)
    if out is not None: out.append(res)
    return res
def pcm(data):
    b=subprocess.run(["ffmpeg","-v","error","-i","pipe:0","-vn","-ac","1","-ar",str(RATE),"-f","s16le","-"],input=data,capture_output=True).stdout
    a=array.array("h"); a.frombytes(b[:len(b)//2*2]); return a
def place(x,song):
    """How much a piece looks like the best place of a track, and where that is."""
    n=len(x); best=(0,0); ex=math.sqrt(sum(v*v for v in x)) or 1
    for i in range(len(song)-n):
        y=song[i:i+n]; v=sum(map(operator.mul,x,y))/(ex*(math.sqrt(sum(map(operator.mul,y,y))) or 1))
        if v>best[0]: best=(v,i/RATE)
    return best
def until(f,most,every=.5):
    e=time.time()+most
    while time.time()<e:
        if f(): return True
        time.sleep(every)
    return False
def holes(b):
    """The silences of more than a tenth of a second, after the beginning."""
    x=pcm(b)[3*RATE:]; w=RATE//20; still=[max(map(abs,x[i:i+w]),default=0)<30 for i in range(0,len(x)-w,w)]; return sum(a and b for a,b in zip(still,still[1:]))*.05
pls=[p for p in c.get(S+"/playlists") if p["source"]=="songs" and p["num_songs"]>2]; pl=next((p for p in pls if p["order"]=="sequential"),pls[0]); made=role=None
try:
    print("== a playlist"); c.delete(K); check("none at the beginning",now() is None,now()); n0=over()["listeners"]
    x=c.post(K,{"kind":"playlist","playlist":pl["id"],"hours":1}); check("open",c.status==200 and x["what"]==pl["name"] and x["listeners"]==0 and not x["title"],(c.status,x)); P=x["path"]; check("nobody can guess it",len(P.split("/")[-1])==32,P)
    st,b,first=listen(P,20); check("it is heard without signing in",st==200 and first is not None and len(b)>300000,(st,first,len(b))); print(f"    first sound after {first or 0:.1f} s, {len(b)*8/20000:.0f} kbit/s")
    x=now(); check("it says what plays",x["title"]!="" and x["tracks"]==pl["num_songs"],x); title=x["title"]
    m=next(m for m in c.get(S+"/media?flat=1")["files"] if m["title"]==title); v,at=place(pcm(b)[-4*RATE:-3*RATE],pcm(c.get(f"{S}/media/{m['id']}/audio"))); check("it is that track",v>.8,(v,at)); print(f"    alike {v:.2f}, {at:.1f} s into the track")
    check("no listener of the station",over()["listeners"]==n0,over()["listeners"])
    print("== two people, and the next track"); out=[]; w=[threading.Thread(target=listen,args=(P,24,out)) for _ in (1,2)]; [k.start() for k in w]; time.sleep(5); check("two of them",now()["listeners"]==2,now()); title=now()["title"]; c.post(K+"/skip"); check("skip",c.status==200,c.status); check("another track",until(lambda: now()["title"] not in ("",title),8),now()); [k.join() for k in w]; check("both hear it",len(out)==2 and all(s==200 and len(b)>300000 for s,b,_ in out),[(s,len(b)) for s,b,_ in out]); h=holes(out[0][1]); check("without holes",h<.5,h)
    print("== from a track to the next one"); title=now()["title"]; st,b,_=listen(P,62); x=now()["title"]; h=holes(b); check("it goes on by itself, without holes",x not in ("",title) and h<.5,(title,x,h))
    print("== a code that does not exist"); st=listen("/listen/demo/"+"x"*32,2)[0]; check("404",st==404,st)
    print("== another time, with another sound"); at=(datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(days=1)).strftime("%Y-%m-%dT%H:%M:%SZ"); y=c.post(K,{"kind":"time","at":at,"sound":"radio","hours":1}); check("open",c.status==200 and y["tracks"]>5,(c.status,y)); check("the address of before is over",listen(P,2)[0]==404); P=y["path"]
    r=c.get(f"{S}/rehearsal?from={at}&hours=1")["items"]; st,b,first=listen(P,10); x=now(); check("heard",st==200 and len(b)>60000,(st,len(b))); check("what the rehearsal says",x["title"] in [i["title"] for i in r[:2]],(x["title"],r[0]["title"])); print(f"    first sound after {first or 0:.1f} s")
    print("== a sound that nobody saved"); ear=c.get(S+"/ear")["starts"][0]["ear"]; was=c.get(S)["broadcast"]; c.post(K,{"kind":"playlist","playlist":pl["id"],"sound":"ear","ear":ear,"hours":1}); P=now()["path"]; st,b,first=listen(P,8); check("heard",st==200 and len(b)>60000,(st,len(b))); check("the station keeps its own",c.get(S)["broadcast"]==was)
    print("== it turns off by itself"); time.sleep(2); check("nobody",now()["listeners"]==0,now()); check("nothing plays after half a minute",until(lambda: now()["title"]=="",45),now()); st,b,first=listen(P,6); check("and on again",st==200 and len(b)>40000,(st,len(b)))
    print("== what it does not accept")
    for w,o in (("hours",{"kind":"playlist","playlist":pl["id"],"hours":99}),("sound",{"kind":"playlist","playlist":pl["id"],"sound":"x","hours":1}),("playlist",{"kind":"playlist","playlist":999999,"hours":1}),("too far",{"kind":"time","at":"2099-01-01T00:00:00Z","hours":1}),("what",{"kind":"x","hours":1})): c.post(K,o); check(w,c.status==400,c.status)
    check("the one of before still works",now()["path"]==P)
    print("== who may"); role=c.post("/api/roles",{"name":"t133","global":[],"stations":[{"station_id":1,"actions":["reports"]}]}); made=c.post("/api/users",{"email":"t133@example.com","name":"t133","password":"password-t133","role_ids":[role["id"]]}); x=C(); x.get(K); check("not without signing in",x.status==401,x.status); x.post("/api/auth/login",{"email":"t133@example.com","password":"password-t133"}); x.get(K); a=x.status; x.post(K,{"kind":"playlist","playlist":pl["id"],"hours":1}); check("nor without the permission",a==403 and x.status==403,(a,x.status))
    print("== closed"); c.delete(K); check("over",now() is None and listen(P,2)[0]==404); check("the station went on",over()["status"]["running"])
finally:
    c.delete(K)
    for p,o in (("users",made),("roles",role)):
        if o and o.get("id"): c.delete(f"/api/{p}/{o['id']}")
done()
