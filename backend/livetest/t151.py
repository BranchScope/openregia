"""Who gives something gets an address of their own: no ads, a quality for them only, an email with the code, or the page after the gift."""
from lib import *
import array, email, math, re, threading, uuid
from aiosmtpd.controller import Controller
c=admin(); RATE=11025; NAME="t151"; P=f"/api/public/{NAME}"; ME=socket.gethostbyname(socket.gethostname())
def wait(f,t=30,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
mails=[]
class Box:
    async def handle_DATA(s,server,session,env):
        m=email.message_from_bytes(env.content); mails.append((env.rcpt_tos[0],"".join(p.get_payload(decode=True).decode() for p in m.walk() if p.get_content_type()=="text/plain"),m)); return "250 OK"
ct=Controller(Box(),hostname="0.0.0.0",port=2525); ct.start()
old=c.get("/api/settings"); c.put("/api/settings",{"trust_proxy":True,"base_url":"http://radio.example.com","smtp_host":"","smtp_from":""},want=200)
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); st=c.post("/api/stations",{"name":NAME}); S=f"/api/stations/{st['id']}"
HZ={"music-1":300,"music-2":340,"ad":900,"bed":1500}; SEC={"ad":8,"bed":60}
def sound(n):
    f=f"/tmp/t151-{n}.flac"; h=HZ[n]; sec=SEC.get(n,20)
    subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='0.3*sin(2*PI*{h}*t)|0.3*sin(2*PI*{h}*t)':s=44100:d={sec}","-metadata",f"title={n}","-metadata","artist=Test",f],check=True)
    b=open(f,"rb").read(); return c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":n+".flac","dir":"" if n.startswith("music") else "Ads"}),raw=b,want=200)["media"]["id"]
b=c.get(S)["broadcast"]; b.update({"crossfade_type":"normal","crossfade_seconds":2,"loudness_enabled":False,"auto_cue":False,"processing":"none","hls_segment":4}); c.put(S,{"broadcast":b,"enable_hls":True,"timezone":"Etc/UTC","enable_public_page":True})
ids={n:sound(n) for n in HZ}
pl=c.get(S+"/playlists"); [c.delete(f"{S}/playlists/{x['id']}") for x in pl]
p=c.post(S+"/playlists",{"name":"Music"}); c.post(S+"/media/batch",{"do":"playlists","ids":[ids["music-1"],ids["music-2"]],"add":[p["id"]]},want=200)
q=c.post(S+"/playlists",{"name":"Instead","is_enabled":False}); c.post(S+"/media/batch",{"do":"playlists","ids":[ids["bed"]],"add":[q["id"]]},want=200)
main=c.get(S+"/mounts")[0]["name"]

print("== off: nothing changes")
v=C(); d=c.get(S+"/supporters"); check("it begins turned off",not d["plan"]["is_enabled"] and d["list"]==[] and d["plan"]["no_ads"],d["plan"])
check("the page says nothing of it",v.get(P).get("gives") is None); v.post(P+"/supporter",{"code":"ABCDEFGHJKLM"}); check("no code opens anything",v.status==404,v.status)
g=c.post(S+"/goals",{"title":"A microphone","currency":"EUR","target":10000}); at=c.get(S+"/gifts/services")["addresses"]
def kofi(i,amount="6.00",cur="EUR",mail="jo@example.com",name="Jo"):
    d={"verification_token":"","message_id":i,"kofi_transaction_id":"receipt-of-"+i,"type":"Donation","is_public":True,"from_name":name,"message":"","amount":amount,"currency":cur,"email":mail}
    x=http.client.HTTPConnection(HOST,8080,timeout=30); x.request("POST",urllib.parse.urlsplit(at["kofi"]).path,"data="+urllib.parse.quote(json.dumps(d)),{"Content-Type":"application/x-www-form-urlencoded"}); return x.getresponse().status
kofi("before-it-was-on"); check("a gift gives no address",c.get(S+"/supporters")["list"]==[])

print("== what it gives")
for bad,why in (({"days":0},"no days"),({"currency":"euro"},"no such currency"),({"least":-1},"less than nothing"),({"playlist_id":10**8},"a playlist of nobody")):
    c.put(S+"/supporters",{"is_enabled":True,**bad}); check("refused: "+why,c.status==400,c.status)
d=c.put(S+"/supporters",{"is_enabled":True,"least":500,"currency":"EUR","days":30,"no_ads":True,"playlist_id":q["id"],"places":2},want=200)
check("turned on",d["plan"]["is_enabled"]); check("the page says what it is",(v.get(P)["gives"] or {}).get("least")==500,v.get(P).get("gives"))
m=c.post(S+"/mounts",{"name":"best.mp3","format":"mp3","bitrate":256,"only_supporters":True,"display_name":"Best"}); check("a quality only for them",c.status<300 and not m["is_visible"],m)
c.put(f"{S}/mounts/{c.get(S+'/mounts')[0]['id']}",{"only_supporters":True}); check("the main one stays open to everybody",c.status==400,c.status)
c.post(S+"/restart"); wait(lambda: c.get(S+"/overview")["status"]["running"],60); check("on air",wait(lambda: "music" in json.dumps(v.get(P+"/nowplaying")["now"]),60))
check("nobody else reads of it",not any("best" in x["url"] for x in v.get(P+"/nowplaying")["mounts"]))

print("== who gave")
kofi("g-small","4.00"); kofi("g-dollars","9.00","USD"); check("too little, or in another currency: no address",c.get(S+"/supporters")["list"]==[])
kofi("g-first"); l=c.get(S+"/supporters")["list"]; check("one gift, one address",len(l)==1 and l[0]["email"]=="jo@example.com" and len(l[0]["code"])==12 and l[0]["gifts"]==1,l)
until=lambda x: (time.mktime(time.strptime(x["until"][:19],"%Y-%m-%dT%H:%M:%S"))-time.time())/86400
check("for thirty days",29<until(l[0])<31,l[0]["until"]); kofi("g-first"); check("told twice, it counts once",29<until(c.get(S+"/supporters")["list"][0])<31)
c.put("/api/settings",{"smtp_host":ME,"smtp_port":2525,"smtp_from":"radio@example.test","smtp_secure":False,"smtp_user":"","smtp_password":""},want=200)
kofi("g-second",mail="JO@example.com"); l=c.get(S+"/supporters")["list"]; code=l[0]["code"]; check("the next gift makes the same one longer",len(l)==1 and 59<until(l[0])<61 and l[0]["gifts"]==2,l)
w=wait(lambda: mails and mails[-1]); spaced="-".join((code[:4],code[4:8],code[8:])); check("the code arrives by email",w and w[0].lower()=="jo@example.com" and spaced in w[1] and f"/listen/{NAME}/{code}" in w[1] and f"/{NAME}#code={code}" in w[1],w and w[1])
check("and the list says so",wait(lambda: c.get(S+"/supporters")["list"][0]["mailed_at"]))
kofi("g-nomail",mail="",name="Ann"); l=c.get(S+"/supporters")["list"]; ann=next(x for x in l if x["name"]=="Ann"); check("without an email there is an address too",len(l)==2 and ann["email"]=="",l)
r=v.post(P+"/supporter/find",{"ref":"receipt-of-g-nomail"}); check("the page after the gift shows it",v.status==200 and r["code"]==ann["code"] and r["good"],r)
v.post(P+"/supporter/find",{"ref":"receipt-of-nobody"}); check("another number shows nothing",v.status==404,v.status)
v.post(P+"/supporter/find",{"ref":"g-nomail"}); check("nor a number that is easy to guess",v.status==404,v.status)
n=len(mails); v.post(P+"/supporter/find",{"email":"jo@example.com"}); a=v.status; v.post(P+"/supporter/find",{"email":"nobody@example.com"}); check("by email: the same answer whoever asks",a==v.status and a<300,(a,v.status)); wait(lambda: len(mails)>n); time.sleep(1); check("and only who gave gets the code",len(mails)==n+1 and mails[-1][0]=="jo@example.com",[x[0] for x in mails])
check("the gifts tell no email","jo@example" not in json.dumps(c.get(S+"/gifts")).lower())
r=v.post(P+"/supporter",{"code":spaced.lower()}); check("the code opens its quality, however it is written",r.get("good") and r["no_ads"] and [x["name"] for x in r["qualities"]]==["Best"] and "email" not in r and "name" not in r,r)

print("== listening")
def head(path,ip="203.0.113.50"):
    h=http.client.HTTPConnection(HOST,8000,timeout=15); h.request("GET",f"/listen/{NAME}/{path}",headers={"X-Real-IP":ip}); r=h.getresponse(); b=r.read(200) if r.status==200 else r.read(); k=r.getheader("icy-br"); h.close(); return r.status,k,b
check("the quality is closed to the others",head("best.mp3")[0]==403 and head("best.mp3?code=ABCDEFGHJKLM")[0]==403,head("best.mp3")); check("and open with the code",head("best.mp3?code="+code)[:2]==(200,"256")); check("the personal address plays it",head(code)[:2]==(200,"256") and head(code+".m3u")[2].find(code.encode())>0,head(code+".m3u"))
check("a made up code is not an address",head("ABCDEFGHJKLM")[0]==404)
class Ear(threading.Thread):
    def __init__(s,path,ip): super().__init__(daemon=True); s.path,s.ip,s.data,s.end,s.over=path,ip,b"",False,0; s.start()
    def run(s):
        h=http.client.HTTPConnection(HOST,8000,timeout=40); h.request("GET",f"/listen/{NAME}/{s.path}",headers={"X-Real-IP":s.ip,"User-Agent":"Ear/"+s.ip}); r=h.getresponse()
        try:
            while not s.end:
                b=r.read1(4096)
                if not b: break
                s.data+=b
        except Exception: pass
        s.over=time.time()
class Pieces(threading.Thread):
    def __init__(s,code,ip): super().__init__(daemon=True); s.base,s.ip,s.got,s.end,s.init=f"/hls/{NAME}/"+(code+"/" if code else ""),ip,{},False,b""; s.start()
    def get(s,p):
        h=http.client.HTTPConnection(HOST,8080,timeout=12); h.request("GET",s.base+p,headers={"X-Real-IP":s.ip,"User-Agent":"Pieces/"+s.ip}); r=h.getresponse(); b=r.read(); return b if r.status==200 else b""
    def run(s):
        q=wait(lambda: re.findall(r"^(\S+)\.m3u8$",s.get("live.m3u8").decode(),re.M))[-1]
        while not s.end:
            l=s.get(q+".m3u8").decode(); i=re.search(r'MAP:URI="(.*?)"',l)
            if i and not s.init: s.init=s.get(i[1])
            for f,x in re.findall(r"^(\S+_(\d+)\.(?:aac|m4s))$",l,re.M):
                if int(x) not in s.got: s.got[int(x)]=s.get(f)
            time.sleep(1)
def story(data):
    f=f"/tmp/t151-heard"; open(f,"wb").write(data); x=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",f,"-f","s16le","-ar",str(RATE),"-ac","1","-"],capture_output=True).stdout); w=RATE//20; out=[]
    for i in range(0,len(x)-w-2,w):
        y=x[i:i+w+2]; hz=0
        if max(y)>=300: den=2*sum(a*a for a in y[1:w+1]) or 1; hz=math.acos(max(-1,min(1,sum((y[j]+y[j+2])*y[j+1] for j in range(w))/den)))*RATE/2/math.pi
        n=next((n for n,h in HZ.items() if abs(h-hz)<15),"" if hz else "-"); n="music" if n.startswith("music") else n
        if n and (not out or out[-1][0]!=n): out.append([n,i/RATE,i/RATE])
        elif n: out[-1][2]=i/RATE
    return [(n,round(b-a,1)) for n,a,b in out if b-a>.3]
ears={"everybody":Ear(main,"203.0.113.1"),"the personal address":Ear(code,"203.0.113.2"),"the code on the usual address":Ear(main+"?code="+code,"203.0.113.2")}; time.sleep(2); pieces={"everybody":Pieces("","203.0.113.1"),"with the code":Pieces(code,"203.0.113.2")}
now=time.time(); hm=lambda d: int(time.strftime("%H%M",time.gmtime(now+d*60)))
ad=c.post(S+"/campaigns",{"name":"Sponsor","start_time":hm(-20),"end_time":hm(40),"per_day":200,"spots":[ids["ad"]],"is_enabled":True},want=201); t0=time.time()
got=wait(lambda: c.get(f"{S}/campaigns/{ad['id']}/report")["total"],240,2); print(f"     an ad after {time.time()-t0:.0f} s"); time.sleep(30)
for e in [*ears.values(),*pieces.values()]: e.end=True
time.sleep(1.5)
for n,e in ears.items():
    s=story(e.data); print("    ",n,s); k=[x for x in s if x[0] in SEC]; want="ad" if n=="everybody" else "bed"
    check(n+": "+("the ad" if want=="ad" else "music in its place, and no ad"),k and {x[0] for x in k}=={want} and max(x[1] for x in k)>5.5,s)
for n,e in pieces.items():
    s=story(e.init+b"".join(e.got[k] for k in sorted(e.got))); print("     by pieces,",n,s); k={x[0] for x in s if x[0] in SEC}; check("by pieces, "+n,k=={"ad" if n=="everybody" else "bed"},s)
if failed and "log" in sys.argv: print(str(c.get(S+"/logs").get("text",""))[-3000:])
x=Pg()(f"SELECT no_ads, count(*) FROM listeners WHERE station_id={st['id']} AND ended_at IS NOT NULL GROUP BY 1"); check("the statistics know who heard no ads",{r[0] for r in x}=={"t","f"},x)
day=lambda d: time.strftime("%Y-%m-%d",time.gmtime(time.time()+d*86400)); rep=c.get(f"{S}/reports/royalties?format=plays&from={day(-1)}&to={day(1)}")
r=[x for x in rep.decode("utf-8-sig").splitlines() if "bed" in x.lower()]; check("the music in its place is in the report for the societies, with who heard it",r and r[0].rstrip().endswith(("2","3","4")),r)
c.put(f"{S}/campaigns/{ad['id']}",{"is_enabled":False})

print("== given around")
many=[Ear(code,f"198.51.100.{i}") for i in (1,2,3)]; r=wait(lambda: next((x for x in c.get(S+"/supporters")["list"] if x["code"]==code and x["crowd_at"]),None)); check("three places at once, and two are allowed: the station is told",r and r["most"]>=3,r)
n=len(mails); r=c.post(f"{S}/supporters/{r['id']}/address",want=200); new=r["code"]; check("a new address",new!=code and not r["crowd_at"]); check("who was on the old one goes away",wait(lambda: all(e.over for e in many),10)); check("and the old one is closed",head(code)[0]==404 and head(new)[0]==200)
check("the new one leaves by email",wait(lambda: len(mails)>n and new[:4]+"-"+new[4:8] in mails[-1][1]))
e=Ear(new,"203.0.113.9"); wait(lambda: e.data); c.put(f"{S}/supporters/{r['id']}",{"is_off":True},want=200); check("turned off, it stops",wait(lambda: e.over,10) and head(new)[0]==404); c.put(f"{S}/supporters/{r['id']}",{"is_off":False},want=200)
c.put(f"{S}/supporters/{r['id']}",{"until":"2026-01-01T00:00:00Z"},want=200); h=head(new); check("when it is over the address plays what everybody hears",h[0]==200 and h[1]==head(main)[1]!="256",h); x=v.post(P+"/supporter",{"code":new}); check("and the page says it",x["good"] is False and x["qualities"]==[],x)
print("== who can see them")
for x in c.get("/api/users"): x["email"]=="t151@example.test" and c.delete(f"/api/users/{x['id']}")
for x in c.get("/api/roles"): x["name"]=="T151" and c.delete(f"/api/roles/{x['id']}")
role=c.post("/api/roles",{"name":"T151","stations":[{"station_id":st["id"],"actions":["view","studio"]}]}); u=c.post("/api/users",{"email":"t151@example.test","name":"T151","password":"a long password 151","role_ids":[role["id"]]}); o=C(); o.post("/api/auth/login",{"email":"t151@example.test","password":"a long password 151"})
o.get(S+"/goals"); a=o.status; o.get(S+"/supporters"); check("not who only goes live",a==200 and o.status in (403,404),(a,o.status))
c.delete(f"{S}/supporters/{r['id']}",want=200); check("deleted",r["id"] not in [x["id"] for x in c.get(S+"/supporters")["list"]] and head(new)[0]==404)
for i in range(25): v.post(P+"/supporter",{"code":"ABCDEFGHJKLM"})
check("nobody can try many codes",v.status==429,v.status)
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); k=Pg()(f"SELECT (SELECT count(*) FROM supporters WHERE station_id={st['id']})+(SELECT count(*) FROM support_plans WHERE station_id={st['id']})"); check("they go with the station",k[0][0]=="0",k)
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{role['id']}")
c.put("/api/settings",{"smtp_host":"","smtp_from":"","base_url":old.get("base_url",""),"trust_proxy":old.get("trust_proxy",False)}); ct.stop(); done()
