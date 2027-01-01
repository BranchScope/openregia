"""What only 2.0 has, one part at a time: new.py keys|ways|fence|extensions|shop|share|tv|app|backpack"""
from lib import *
c=None if sys.argv[1] in("share","backpack") else admin(); S="/api/stations/demo"; part=sys.argv[1]
def key(limits=None,end=None,**more):
    k=c.post("/api/me/keys",{"comment":"a program","limits":limits,"expires_at":end,**more}); return c.status,k
def ask(k,method,path,body=None,whole=False):
    o=C(); r=o.req(method,path,body,headers={"X-API-Key":k}); return (o.status,r) if whole else o.status
if part=="keys":
    full=key()[1]["secret"]; check("a key without limits does what its owner does",ask(full,"GET","/api/users")==200 and ask(full,"PUT",S,{})!=403)
    look=key({"reads":True,"stations":[],"actions":["view","media"],"global":[]})[1]; k=look["secret"]
    check("one that looks at the music sees it",ask(k,"GET",S+"/media")==200,look); check("and the station",ask(k,"GET",S)==200)
    check("it does not change it",ask(k,"POST",S+"/media/folders",{"path":"x"})==403); check("nor sees the keys of the DJs, the people and the account",[ask(k,"GET",p) for p in (S+"/streamers/1/feed","/api/users","/api/me/keys","/api/audit")]==[403]*4,[ask(k,"GET",p) for p in (S+"/streamers/1/feed","/api/users","/api/me/keys","/api/audit")])
    check("nor makes other keys",ask(k,"POST","/api/me/keys",{"comment":"y"})==403); check("nor changes the password",ask(k,"POST","/api/me/password",{})==403)
    l=c.get("/api/stations"); me=l[0]["id"]
    away=key({"reads":False,"stations":[me+999],"actions":["view","playlists"],"global":[]})[1]["secret"]; check("one for another station does not enter here",ask(away,"GET",S)==403)
    here=key({"reads":False,"stations":[me],"actions":["view","playlists"],"global":[]})[1]["secret"]; check("one for this station works on its playlists, and only on them",ask(here,"GET",S+"/playlists")==200 and ask(here,"PUT",S+"/playlists/999999",{})==404 and ask(here,"POST",S+"/media/folders",{"path":"x"})==403)
    check("a key with nothing is not made",key({"reads":True,"stations":[],"actions":[],"global":[]})[0]==400); check("nor with what does not exist",key({"reads":True,"stations":[],"actions":["fly"],"global":[]})[0]==400); check("nor already over",key(None,"2020-01-01T00:00:00Z")[0]==400)
    t=time.strftime("%Y-%m-%dT%H:%M:%SZ",time.gmtime(time.time()+3)); short=key(None,t)[1]["secret"]; check("a key with an end works",ask(short,"GET","/api/users")==200); time.sleep(4)
    r=ask(short,"GET","/api/users",whole=True); check("and then no more",r[0]==401 and "expired" in json.dumps(r[1]),r)
    for x in c.get("/api/me/keys"): c.delete(f"/api/me/keys/{x['id']}")
    done()
elif part=="fence": # a station with limits, in somebody else's hands
    import uuid
    for x in c.get("/api/stations"):
        if x["short_name"]=="guest": c.delete(f"/api/stations/{x['id']}?confirm=guest&files=1")
    for x in c.get("/api/roles"):
        if "Guest radio" in x["name"]: c.delete(f"/api/roles/{x['id']}")
    for x in c.get("/api/users"):
        if x["email"].endswith("@radio.example"): c.delete(f"/api/users/{x['id']}")
    st=c.post("/api/stations",{"name":"Guest radio","short_name":"guest"}); G=f"/api/stations/{st['id']}"; check("another station",c.status in (200,201),st)
    c.put("/api/settings",{"base_url":f"http://{HOST}:8080"})
    def sound(secs,name,kbps=128):
        subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency=500:duration={secs}","-b:a",f"{kbps}k","-metadata",f"title={name}","/tmp/g.mp3"],check=True); return open("/tmp/g.mp3","rb").read()
    def up(who,b,name): r=who.req("POST",G+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":""}),raw=b); return who.status,r
    def wait(f,t=30):
        e=time.time()+t
        while time.time()<e:
            v=f()
            if v: return v
            time.sleep(.4)
        return f()
    # In somebody else's hands.
    r=c.post(G+"/give",{"name":"Gina","email":"gina@radio.example"}); check("the station is given away",c.status==200 and r["new"] and "/recover?token=" in r["link"],r)
    g=C(); g.post("/api/auth/reset",{"token":r["link"].split("token=")[1],"password":PW+"g"}); check("the link chooses a password",g.status==200,g.status); g.post("/api/auth/login",{"email":"gina@radio.example","password":PW+"g"})
    m=g.get("/api/me"); check("they see that station and nothing else",[x["short_name"] for x in g.get("/api/stations")]==["guest"] and m["global"]==[] and not m["user"]["is_admin"],m)
    check("they manage it",g.get(G+"/streamers")==[] and g.put(G,{"description":"Mine"})["description"]=="Mine"); g.get(S+"/media"); check("the others stay closed",g.status in (403,404),g.status); g.get("/api/users"); check("and the people too",g.status==403)
    r=c.post(G+"/give",{"name":"Ugo","email":"ugo@radio.example"}); rs=[x for x in c.get("/api/roles") if "Guest radio" in x["name"]]; check("for a second person the role is the same",len(rs)==1,rs)
    r=c.post(G+"/give",{"name":"Gina","email":"gina@radio.example"}); check("who has an account signs in as always",c.status==200 and not r["new"] and r["link"].endswith("/login"),r)
    g.post(G+"/give",{"name":"Eve","email":"eve@radio.example"}); check("they cannot give it to others",g.status==403)
    # The limits.
    lim=lambda **k: c.put(G,{"limits":{"space_gb":0,"bandwidth":0,"bitrate":0,"mounts":0,"cores":0,"memory":0,"no_lives":False,**k}})
    r=lim(cores=1,memory=10); check("a limit that makes no sense is put right",r["limits"]["memory"]==256 and r["limits"]["cores"]==1,r["limits"])
    r=g.put(G,{"limits":{"space_gb":99},"domain":"mine.example.com","max_listeners":9}); check("who manages it does not move them",r["limits"]["cores"]==1 and r["limits"]["space_gb"]==0 and r["domain"]=="" and r["max_listeners"]==0,r)
    t=g.get(G+"/limits"); check("but sees what is taken",g.status==200 and t["now"]["space"]==0 and t["now"]["mounts"]>0 and t["limits"]["cores"]==1,t)
    b=sound(20,"One"); n=len(b); check("a track goes in",up(g,b,"one.mp3")[0]==200); wait(lambda: g.get(G+"/limits")["now"]["space"]>=n*.9); t=g.get(G+"/limits")["now"]; check("and it is counted",abs(t["space"]-n)<9000,(t,n))
    lim(space_gb=(n*1.5)/2**30); s,r=up(g,sound(20,"Two"),"two.mp3"); check("no room for another one",s==400 and "limit" in json.dumps(r),(s,r)); lim(); check("with room it goes in",up(g,sound(20,"Two"),"two.mp3")[0]==200)
    check("on air",wait(lambda: (g.get("/api/public/guest/nowplaying") or {}).get("now"),40))
    lim(bitrate=96); r=g.post(G+"/mounts",{"name":"high.mp3","format":"mp3","bitrate":192}); check("no address above the highest quality",g.status==400 and "96" in json.dumps(r),r); g.post(G+"/mounts",{"name":"lossless.flac","format":"flac"}); check("nor without loss",g.status==400)
    def listen(secs,path="/listen/guest/radio.mp3"):
        k=http.client.HTTPConnection(HOST,8080,timeout=20); k.request("GET",path,headers={"User-Agent":"VLC/3.0"}); a=k.getresponse(); got=b""; e=time.time()+secs
        while a.status==200 and time.time()<e: got+=a.read(2048)
        def shut(): a.close(); k.close() # the answer holds the connection too
        return shut,a.status,got
    time.sleep(2); k,s,b=listen(5); open("/tmp/h.mp3","wb").write(b[-40000:]); k()
    rate=subprocess.run(["ffprobe","-v","error","-show_entries","stream=bit_rate","-of","csv=p=0","/tmp/h.mp3"],capture_output=True,text=True).stdout.strip(); check("what was there already comes down to it",s==200 and rate.startswith("96"),(s,rate,len(b)))
    now_=g.get(G+"/limits")["now"]["mounts"]; lim(mounts=now_); r=g.post(G+"/mounts",{"name":"more.mp3","format":"mp3","bitrate":64}); check("no more addresses than it may have",g.status==400 and str(now_) in json.dumps(r),r)
    lim(no_lives=True); live={"name":"TV","platform":"custom","address":"rtmp://openregia-ci-tool:1951/live","key":"k","is_enabled":True}; r=g.post(G+"/lives",live); check("no live videos",g.status==400,r); lim(); r=g.post(G+"/lives",{**live,"is_enabled":False}); check("without the limit they can be set up",g.status==201,r)
    lim(bandwidth=1); wait(lambda: g.get(G+"/limits")["now"]["listeners"]==0); rate=next(x for x in g.get(G+"/mounts") if x["is_default"])["bitrate"]; fit=1000//rate; hold=[listen(.3) for _ in range(fit+2)]; check("so many people fit in the bandwidth, and no more",[h[1] for h in hold]==[200]*fit+[403]*2,(rate,[h[1] for h in hold],g.get(G+"/limits")["now"])); [h[0]() for h in hold]; lim()
    wait(lambda: g.get(G+"/limits")["now"]["listeners"]==0); before=g.get("/api/public/guest/nowplaying")["now"]
    lim(cores=1,memory=300); k,s,b=listen(6); k(); check("with one processor and little memory it still plays",s==200 and len(b)>60000,(s,len(b))); t=g.get(G+"/limits")["now"]; check("its memory is known, and below the limit",0<t["memory"]<300,t)
    # An address of its own.
    r=c.put(G,{"domain":"not a domain"}); check("a domain that is not one",c.status==400,r); r=c.put(G,{"domain":"Guest.Example.com"}); check("its own domain",c.status==200 and r["domain"]=="guest.example.com",r); r=c.put(S,{"domain":"guest.example.com"}); check("no two stations at the same one",c.status==400,r)
    o=C(); page=o.get("/",headers={"Host":"guest.example.com"}).decode(); check("there its page is the first one",'"/public/guest"' in page,page[:300]); check("and the programs know",o.get("/api/status",headers={"Host":"guest.example.com:8080"})["home_station"]=="guest")
    page=C().get("/").decode(); check("elsewhere nothing changes",'"/public/guest"' not in page); u=c.get("/api/public/guest/nowplaying")["public_url"]; check("its links use it",u=="http://guest.example.com/",u)
    c.delete(f"{G}?confirm=guest&files=1"); check("the station goes away",c.status==200)
    for x in c.get("/api/users"):
        if x["email"].endswith("@radio.example"): c.delete(f"/api/users/{x['id']}")
    for x in c.get("/api/roles"):
        if "Guest radio" in x["name"]: c.delete(f"/api/roles/{x['id']}")
    done()
elif part=="shop": # what others share: run.sh puts SHOP_URL at this container, with a copy of shop/ in /t/shop
    import hashlib,http.server,shutil,threading
    W="/tmp/shop"; shutil.rmtree(W,ignore_errors=True); shutil.copytree("/t/shop",W); asked=[]
    class Serve(http.server.SimpleHTTPRequestHandler):
        def __init__(self,*a): super().__init__(*a,directory=W)
        def do_GET(self): asked.append(self.path); super().do_GET()
        def log_message(self,*a): pass
    web=http.server.ThreadingHTTPServer(("",8099),Serve); threading.Thread(target=web.serve_forever,daemon=True).start()
    def gone(*l): c.post(S+"/media/batch",{"do":"delete","ids":[x["id"] for x in l]}); assert c.status==200,c.status
    def again(): r=c.get("/api/shop?again=1"); return c.status,r
    def raw(p): r=c.req("GET",p,raw=b""); return c.status,r
    code,l=again(); kinds={x["kind"] for x in l}
    check("the whole shop is in the list",code==200 and kinds=={"theme","layout","automation","jingle","extension"} and len(l)==len(json.load(open(W+"/index.json"))["items"]),[x["id"] for x in l])
    n=len(asked); c.get("/api/shop"); check("the list is not read again each time",len(asked)==n)
    was=c.get(S); t=c.get("/api/shop/theme/seaside"); r=c.put(S,{"branding":{"themes":[{**t,"id":"seaside"}]}})
    check("a theme goes among those of the station",c.status==200 and r["branding"]["themes"][0]["look"]=="sky",r)
    c.put(S,{"branding":{"themes":was["branding"]["themes"]}})
    good=[]
    for x in l:
        if x["kind"]=="theme": c.put(S,{"branding":{"themes":[{**c.get(f"/api/shop/{x['id']}"),"id":x["id"].split("/")[1].replace("-","")}]}}); good.append(c.status==200)
        if x["kind"]=="layout":
            y=c.get(f"/api/shop/{x['id']}")["layouts"]; c.put(S+"/video",{"layouts":y}); mine=c.get(S+"/video/layouts")["mine"]
            good.append(c.status==200 and all([(p["id"],p["x"],p["y"],p["w"],p["h"]) for p in y[k]]==[(p["id"],p["x"],p["y"],p["w"],p["h"]) for p in mine[k]] for k in y))
    c.put(S+"/video",{"layouts":{}}); c.put(S,{"branding":{"themes":was["branding"]["themes"]}})
    check("every theme and every look of the shop is accepted as it is",len(good)>=5 and all(good),good)
    a=c.get("/api/shop/automation/show-to-podcast"); check("an automation arrives ready to be filled in",a["when"]=="recording" and a["then"][0]["do"]=="podcast",a)
    r=c.post(S+"/shop/jingle/three-notes"); m=r
    check("a jingle goes among the music, in its folder",c.status==201 and r["path"].startswith("Jingles/three-notes") and r["length"]>2,r)
    r=c.post(S+"/shop/jingle/three-notes"); check("taken twice it stays one",c.status==201 and r["id"]==m["id"],r)
    other=open(W+"/jingle/rising-wind/rising-wind.mp3","rb").read(); gone(m)
    c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":"jingle-of-ours-0000","offset":0,"total":len(other),"name":"three-notes.mp3","dir":"Jingles"}),raw=other); mine=c.get(S+"/media?dir=Jingles")["files"]
    r=c.post(S+"/shop/jingle/three-notes"); check("a file of the station with the same name stays where it is",c.status==201 and r["path"]=="Jingles/three-notes (2).mp3" and len(mine)==1 and {x["path"]:x["size"] for x in c.get(S+"/media?dir=Jingles")["files"]}["Jingles/three-notes.mp3"]==mine[0]["size"],(r,mine))
    gone(r,*mine)
    r=c.post("/api/shop/extension/clean-titles"); x=next((y for y in c.get("/api/extensions") if y["about"]["id"]=="clean-titles"),None)
    check("an extension is installed, and waits for a yes",x is not None and not x["is_enabled"],r)
    if x: c.delete(f"/api/extensions/{x['id']}")
    # A file that is not the one of the list.
    with open(W+"/jingle/three-notes/three-notes.mp3","r+b") as f: f.seek(3000); f.write(b"another")
    r=c.post(S+"/shop/jingle/three-notes"); check("a file that is not the one of the list is not used",c.status==400 and "whole" in str(r),(c.status,r))
    j=json.load(open(W+"/index.json")); first=j["items"][0]
    j["items"]+=[{**first,"id":"theme/../../etc"},{**first,"id":"program/x","kind":"program"},{**first,"id":"theme/evil","home":"javascript:alert(1)"}]
    json.dump(j,open(W+"/index.json","w")); code,r=again(); check("what is written badly is left out",code==200 and len(r)==len(l),[x["id"] for x in r])
    json.dump({"format":2,"items":[]},open(W+"/index.json","w")); code,r=again(); check("a list of the future asks for a newer OpenRegia",code==400 and "newer" in str(r),r)
    web.shutdown(); web.server_close(); code,r=again(); check("without the shop there is a sentence, not a fault",code==400 and "answer" in str(r),(code,r))
    done()
elif part=="app": # the app for the phones, with the name and the icon of the station
    import hashlib,io,re,zipfile,struct,zlib
    A=S+"/app"; P="/api/public/demo/app"; out=C(); raw=lambda who,p: who.req("GET",p,raw=b"")
    was=c.get(A)
    if was["there"]: c.delete(A)
    d=c.get(A); check("before it is made, it says how it would be",not d["there"] and d["app"]["name"]==c.get(S)["name"][:30] and d["app"]["package"].endswith(".demo") and d["fingerprint"]=="",d)
    base=c.get("/api/settings")["base_url"]; c.put("/api/settings",{"base_url":""}); c.put(A,{}); check("without an address there is nothing to open",c.status==400,c.status); c.put("/api/settings",{"base_url":f"http://{HOST}:8080"})
    raw(out,P); check("nobody finds it",out.status==404 and not c.get("/api/public/demo")["app"])
    for bad in ("radio","Com.Example.radio","com.example.","com.1.x","com.example.a b"): c.put(A,{"package":bad}); check(f"{bad!r} is not an id",c.status==400)
    c.put(A,{"play_url":"javascript:alert(1)"}); check("a store has an address",c.status==400)
    d=c.put(A,{"name":"Radio Città & \"Co\"","package":"com.example.radio.demo"}); check("made",c.status==200 and d["there"] and d["app"]["version"]==1 and re.fullmatch("([0-9A-F]{2}:){31}[0-9A-F]{2}",d["fingerprint"]),d)
    def signer(b): # the certificate in the signature, scheme 2
        end=b.rindex(b"PK\5\6"); at=struct.unpack("<I",b[end+16:end+20])[0]; assert b[at-16:at]==b"APK Sig Block 42"; size=struct.unpack("<Q",b[at-24:at-16])[0]; p=at-size-8+8; n,i=struct.unpack("<QI",b[p:p+12]); assert i==0x7109871a; v=b[p+12:p+8+n]
        cut=lambda v: (v[4:4+struct.unpack("<I",v[:4])[0]],v[4+struct.unpack("<I",v[:4])[0]:]); data=cut(cut(cut(v)[0])[0])[0]; return cut(cut(cut(data)[1])[0])[0]
    def look(b):
        z=zipfile.ZipFile(io.BytesIO(b)); return z.testzip() is None,z.read("AndroidManifest.xml").decode("utf-16-le","ignore"),json.loads(z.read("assets/station.json")),z
    a=raw(out,P+"/android.apk"); ok,m,about,z=look(a); check("people download it",out.status==200 and ok and "package-archive" in out.headers.get("Content-Type",""),(out.status,out.headers))
    check("it has the name and the id",'Radio Città & "Co"' in m and "com.example.radio.demo" in m and "PACKAGE" not in m and "LABEL" not in m); check("it knows its station",about["station"]=="demo" and about["address"]==f"http://{HOST}:8080" and about["texts"]["it"]["stop"]=="Ferma",about["address"])
    check("its key is the one the page shows",":".join(f"{x:02X}" for x in hashlib.sha256(signer(a)).digest())==d["fingerprint"])
    icon=z.read("res/mipmap-nodpi-v4/icon.png"); check("with an icon",icon[:4]==b"\x89PNG" and struct.unpack(">II",icon[16:24])==(192,192))
    o=raw(out,P); check("the page knows how big it is",o["size"]==len(a) and o["version"]==1 and "private_key" not in json.dumps(c.get(A)),o); check("and tells the apps that are out there",c.get("/api/public/demo")["app"]==o["code"])
    c.put(A,{}); check("saving again changes nothing",raw(out,P)["code"]==o["code"] and raw(out,P+"/android.apk")==a)
    c.put(A,{"name":"Radio Due"}); n=raw(out,P); b=raw(out,P+"/android.apk"); check("another name is a new version, with the same key",n["version"]==2 and n["code"]>o["code"] and signer(b)==signer(a) and "Radio Due" in look(b)[1],n)
    row=lambda c: b"\0"+bytes(c)*300; ch=lambda k,v: struct.pack(">I",len(v))+k+v+struct.pack(">I",zlib.crc32(k+v)); png=b"\x89PNG\r\n\x1a\n"+ch(b"IHDR",struct.pack(">IIBBBBB",300,300,8,2,0,0,0))+ch(b"IDAT",zlib.compress(row((20,120,220))*300))+ch(b"IEND",b"")
    c.req("POST",S+"/branding/app_icon",raw=png); check("an icon of its own",c.status==200,c.status); x=raw(out,P+"/android.apk"); check("goes in the app",look(x)[3].read("res/mipmap-nodpi-v4/icon.png")!=icon and raw(out,P)["version"]==3)
    for f in ("/android.aab","/iphone.zip"): raw(out,A+f); check("only who manages the station gets "+f[1:],out.status==401,out.status)
    b=raw(c,A+"/android.aab"); z=zipfile.ZipFile(io.BytesIO(b)); open("/tmp/a.sf","wb").write(z.read("META-INF/STATION.SF")); open("/tmp/a.rsa","wb").write(z.read("META-INF/STATION.RSA"))
    r=subprocess.run(["openssl","smime","-verify","-inform","DER","-in","/tmp/a.rsa","-content","/tmp/a.sf","-noverify","-out","/dev/null"],capture_output=True,text=True); check("the one for Google Play is signed",c.status==200 and "successful" in r.stderr,r.stderr); check("and has the id",b"com.example.radio.demo" in z.read("base/manifest/AndroidManifest.xml"))
    z=zipfile.ZipFile(io.BytesIO(raw(c,A+"/iphone.zip"))); p=z.read("Station.xcodeproj/project.pbxproj").decode(); check("the project for the iPhone is whole",'"com.example.radio.demo"' in p and "@ID@" not in p and z.read("App/Assets.xcassets/AppIcon.appiconset/icon.png")[16:24]==struct.pack(">II",1024,1024) and "microfono" not in z.read("App/Info.plist").decode() and len([n for n in z.namelist() if n.endswith(".lproj/InfoPlist.strings")])>10,z.namelist())
    f=c.get(A)["fingerprint"]; c.put(A,{"package":"com.example.other"}); check("another id is another app, with another key",c.get(A)["fingerprint"] not in ("",f))
    c.put(A,{"is_enabled":False}); raw(out,P); check("when it is hidden nobody finds it",out.status==404 and not c.get("/api/public/demo")["app"]); raw(out,P+"/android.apk"); check("not even the file",out.status==404)
    c.put("/api/settings",{"base_url":base})
    c.delete(S+"/branding/app_icon"); c.delete(A); check("deleted",c.status==200 and not c.get(A)["there"])
    done()
elif part=="tv": # the TV: videos prepared once, and sent as they are
    import re,uuid,os
    T=S+"/tv"; W="/tmp/tv"; os.makedirs(W,exist_ok=True)
    def tv(): return c.get(T)
    def wait(f,s=60):
        e=time.time()+s
        while time.time()<e:
            r=f()
            if r: return r
            time.sleep(.5)
    def make(name,size,rate,sec,color,hz):
        sound=["-f","lavfi","-i",f"sine=f={hz}:r=44100","-c:a","aac"] if hz else []
        subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"testsrc2=s={size}:r={rate}",*sound,"-vf",f"drawbox=c={color}:t=40","-c:v","libx264","-preset","ultrafast","-pix_fmt","yuv420p","-t",str(sec),f"{W}/{name}"],check=True)
        return f"{W}/{name}"
    def send(file,kind):
        b=open(file,"rb").read(); i=str(uuid.uuid4()); half=len(b)//2; r=None
        for a,z in ((0,half),(half,len(b))): r=c.req("POST",f"{T}/videos?id={i}&offset={a}&total={len(b)}&name={os.path.basename(file)}&kind={kind}",raw=b[a:z])
        return r["video"]
    def one(i): return next(v for v in c.get(T+"/videos") if v["id"]==i)
    def text(p): r=c.req("GET",p,raw=b""); return r.decode() if isinstance(r,bytes) else json.dumps(r)
    live="/hls/demo/tv/"
    for v in c.get(T+"/videos"): c.delete(f"{T}/videos/{v['id']}")
    for l in c.get(T+"/lists"): c.delete(f"{T}/lists/{l['id']}")
    c.put(T,{"is_enabled":False,"quality":720,"frames":30,"jingle_every":0,"ad_every":0,"on_page":True})
    check("a TV that is off shows nothing",text(live+"live.m3u8") and c.status==404,c.status); C().get("/api/public/demo/tv"); o=C(); o.get("/api/public/demo/tv"); check("not even to the public",o.status==404,o.status)
    a=send(make("First_one.mp4","1280x720",30,22,"red",440),"program"); b=send(make("tall.mkv","360x640",25,14,"blue",0),"program"); j=send(make("jingle.mov","640x480",50,5,"green",880),"jingle")
    check("the title comes from the name",a["title"]=="First one",a)
    r=wait(lambda: all(one(x["id"])["status"]=="ready" for x in (a,b,j)),120); l=c.get(T+"/videos"); check("the videos are ready",r,l)
    check("with their length",[round(one(x["id"])["length"]) for x in (a,b,j)]==[22,14,5],[x["length"] for x in l]); c.req("GET",f"{T}/videos/{a['id']}/still",raw=b""); check("and a picture",c.status==200)
    open(W+"/no.mp4","wb").write(b"\x00"*5000); n=send(W+"/no.mp4","program"); r=wait(lambda: one(n["id"])["status"]=="error"); check("what is not a video says so",r and one(n["id"])["error"],one(n["id"])); c.delete(f"{T}/videos/{n['id']}")
    t=text(f"{T}/videos/{b['id']}/watch.m3u8"); check("one can be watched alone",t.count(".ts")==4 and "ENDLIST" in t,t)
    # on air
    c.put(T,{"is_enabled":True,"jingle_every":1}); d=wait(lambda: (lambda d: d if d["air"]["on"] else None)(tv()),20); check("on air without a list",d and d["air"]["now"]["title"] in ("First one","tall","jingle"),d or tv())
    g=d["air"]["guide"]; check("the day to come is known",len(g)>1000 and {x["title"] for x in g[1:3]}=={"First one","tall"} and g[1]["title"]==g[3]["title"],(len(g),g[:3]))
    m=text(live+"live.m3u8"); check("two copies",m.count("STREAM-INF")==2 and "1280x720" in m and "640x360" in m,m)
    t=text(live+"hi.m3u8"); check("the playlist goes on",".ts" in t and "ENDLIST" not in t and tv()["air"]["watching"]>0,t)
    k=re.search(r"\n(\S+)/(\d+)-hi.ts",t); x=c.req("GET",live+k[0].strip(),raw=b""); check("a piece is a piece",c.status==200 and len(x)%188==0 and x[0]==0x47 and "immutable" in c.headers.get("Cache-Control",c.headers.get("cache-control","")),(c.status,c.headers)); c.req("GET",live+k[1]+"/999-hi.ts",raw=b""); check("beyond the end there is nothing",c.status==404)
    # somebody watches for a while: every video and jingle follow each other without holes
    t0=time.time(); p=subprocess.run(["ffmpeg","-v","warning","-y","-t","60","-i",f"http://{HOST}:8080{live}hi.m3u8","-map","0:v","-vf","scale=64:36,fps=10","-f","rawvideo","-pix_fmt","rgb24",W+"/seen.rgb","-map","0:a","-ac","1","-ar","8000","-f","s16le",W+"/heard.pcm"],capture_output=True,text=True,timeout=150)
    px=open(W+"/seen.rgb","rb").read(); n=64*36*3; frames=len(px)//n; print("   watched",frames/10,"s in",round(time.time()-t0),"s")
    def color(i):
        q=px[i*n:(i+1)*n]; best=None # the frame of each video has its color: the box is in the middle of the left edge, or after the black bars
        for x in range(0,40): 
            r,gg,bb=q[(18*64+x)*3:(18*64+x)*3+3]
            if max(r,gg,bb)>110 and min(r,gg,bb)<90 and sorted((r,gg,bb))[1]<110: return "red" if r==max(r,gg,bb) else "blue" if bb==max(r,gg,bb) else "green"
        return None
    def colors():
        runs=[]
        for i in range(len(px)//n):
            k=color(i)
            if k and (not runs or runs[-1][0]!=k): runs.append([k,0])
            if runs: runs[-1][1]+=1
        return [(k,v/10) for k,v in runs if v>10]
    runs=colors(); print("   ",runs); seq=[k for k,v in runs]
    check("nearly all of it was seen",frames>=560,(frames,p.stderr[-300:])); check("video, jingle, the other video, jingle",len(seq)>=4 and all((a=="green")!=(b=="green") for a,b in zip(seq,seq[1:])) and {"red","blue"}<=set(seq),seq)
    full=[v for k,v in runs[1:-1] if k=="green"]; check("each jingle lasts as long as it should",full and all(4.4<=x<=5.6 for x in full),full)
    import array; h=array.array("h",open(W+"/heard.pcm","rb").read()); check("the sound lasts as long as the picture",abs(len(h)/8000-frames/10)<1.5,(len(h)/8000,frames/10))
    # a platform gets the same pieces: nothing is encoded again
    ME="openregia-ci-tool"; rec=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-nostdin","-y","-listen","1","-timeout","60","-i","rtmp://0.0.0.0:1961/live/x","-c","copy",W+"/sent.flv"],stdin=subprocess.DEVNULL); time.sleep(1)
    for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
    v=c.post(S+"/lives",{"name":"Everywhere","platform":"custom","address":f"rtmp://{ME}:1961/live","key":"x","source":"tv","quality":"360","shape":"vertical"}); check("a platform that gets the TV",c.status==201 and (v["source"],v["quality"],v["shape"])==("tv","720","horizontal"),v)
    now=lambda: next(x for x in c.get(S+"/lives") if x["id"]==v["id"]); r=wait(lambda: now()["status"]=="on_air",30); check("it receives it",r,now()); t0=time.time(); time.sleep(45)
    shared=c.get(S+"/video")["shared"]; check("it stays out of the one video of the radio",not shared,shared); c.delete(f"{S}/lives/{v['id']}"); took=time.time()-t0; rec.wait(20)
    def times(kind): return [float(x.split(",")[0]) for x in subprocess.run(["ffprobe","-v","error","-select_streams",kind,"-show_entries","packet=dts_time","-of","csv=p=0",W+"/sent.flv"],capture_output=True,text=True).stdout.split() if x[0].isdigit()]
    pv,pa=times("v:0"),times("a:0"); long=max(b-a for a,b in zip(pv,pv[1:])); check("as long as it was on air",-2<pv[-1]-pv[0]-took<8,(pv[-1]-pv[0],took)); check("without holes, from one video to the next",long<.2 and max(b-a for a,b in zip(pa,pa[1:]))<.2 and min(b-a for a,b in zip(pv,pv[1:]))>=0,(long,max(b-a for a,b in zip(pa,pa[1:]))))
    p=subprocess.run(["ffmpeg","-v","error","-y","-i",W+"/sent.flv","-vf","scale=64:36,fps=10","-f","rawvideo","-pix_fmt","rgb24",W+"/seen.rgb"],capture_output=True,text=True); px=open(W+"/seen.rgb","rb").read(); seq=colors(); print("   ",seq); check("the videos follow each other there too",len(seq)>=3 and all((a=="green")!=(b=="green") for a,b in zip([x[0] for x in seq],[x[0] for x in seq][1:])),(seq,p.stderr[-300:]))
    # one skips, changes, deletes
    d=tv()["air"]; was=d["now"]["title"]; c.post(T+"/skip"); wait(lambda: tv()["air"]["now"]["title"]!=was,14); check("skipped",tv()["air"]["now"]["title"]!=was,tv()["air"]["now"])
    no=time.gmtime(time.time()+75); at=no.tm_hour*100+no.tm_min; zone=c.get(S)["timezone"]; 
    import zoneinfo,datetime; lt=datetime.datetime.now(zoneinfo.ZoneInfo(zone))+datetime.timedelta(seconds=75); at=lt.hour*100+lt.minute
    c.post(T+"/lists",{"name":"Always","videos":[a["id"]]}); e=c.post(T+"/lists",{"name":"News","videos":[b["id"]],"schedule":[{"start_time":at,"end_time":at,"days":[]}],"on_time":True}); check("two lists, one at its hour",c.status in (200,201),e)
    g=tv()["air"]["guide"]; x=next((x for x in g if x["list"]=="News"),None); start=lt.replace(second=0,microsecond=0).timestamp(); got=x and datetime.datetime.fromisoformat(x["at"].replace("Z","+00:00")).timestamp(); check("it starts on the dot",x and abs(got-start)<=2.1,(x,start,got))
    time.sleep(max(0,start+6-time.time())); d=tv()["air"]; check("and it did",d["now"]["title"]=="tall",d["now"])
    c.post(T+"/lists",{"name":"Bad","how":"sideways"}); check("an order that does not exist is refused",c.status==400)
    o=C(); r=o.get("/api/public/demo/tv"); check("the public sees what is on",o.status==200 and r["now"] and r["guide"],r); check("and the page knows that there is a TV",C().get("/api/public/demo").get("tv") is True)
    c.delete(f"{T}/videos/{b['id']}"); time.sleep(13); d=tv()["air"]; check("a deleted video leaves the air",d["now"]["title"]!="tall" and all(x["title"]!="tall" for x in d["guide"]),d["now"]); l=c.get(T+"/lists"); check("and its list",not next(x for x in l if x["name"]=="News")["videos"],l)
    c.put(T,{"is_enabled":False}); text(live+"hi.m3u8"); check("off again",c.status==404 and not tv()["air"]["on"],c.status)
    c.put(T,{"quality":999}); check("a quality that does not exist is refused",c.status==400)
    for l in c.get(T+"/lists"): c.delete(f"{T}/lists/{l['id']}")
    done()
elif part=="share": # two servers for the same listeners: the phases are join, share, down, up. own.sh starts and stops the main one in between
    import re,threading
    phase=sys.argv[2]; MAIN="openregia-ci-app"; SPARE="openregia-ci-spare"; at=lambda h: f"http://{h}:8080"
    def wait(f,t=60,every=.5):
        e=time.time()+t
        while time.time()<e:
            r=f()
            if r: return r
            time.sleep(every)
        return f()
    def go(host,path="/listen/demo/radio.mp3",**h): # where a listener ends up: the connection stays open
        import http.client
        for _ in range(3):
            k=http.client.HTTPConnection(host,8080,timeout=90); k.request("GET",path,headers={"User-Agent":h.get("agent","VLC/3.0"),**({"Icy-MetaData":"1"} if h.get("icy") else {}),**h.get("more",{})}); r=k.getresponse()
            if r.status!=302: return host,r,k
            u=urllib.parse.urlparse(r.getheader("Location")); host,path=u.hostname,u.path+("?"+u.query if u.query else "")
        return None,r,k
    def loud(b): open("/tmp/share.mp3","wb").write(b); r=subprocess.run(["ffmpeg","-hide_banner","-i","/tmp/share.mp3","-af","volumedetect","-f","null","-"],capture_output=True,text=True).stderr; v=re.search(r"mean_volume: (-?[\d.]+) dB",r); return v and float(v[1])>-60
    who={}
    def boss(h): who[h]=who.get(h) or admin(h); return who[h] # a session each: signing in again and again is refused
    def state(): return boss(MAIN).get("/api/standby")
    def listeners(): return c.get(S+"/reports/listeners/live")
    c=boss(MAIN) if phase in("join","share") else None
    if phase=="join":
        code=c.post("/api/standby/code",{"address":at(MAIN)})["code"]; x=C(SPARE); x.post("/api/standby/join",{"code":code,"address":at(SPARE)}); check("paired",x.status==200)
        c.put("/api/standby",{"share":{"on":True,"beyond":0,"countries":[]}}); check("somebody has to be chosen",c.status==400,c.status)
        check("first copy",wait(lambda: state()["peer"].get("copied"),120))
        r=c.put("/api/standby",{"share":{"on":True,"beyond":1,"countries":["IT"]}}); check("shared",c.status==200 and r["peer"]["share"]["on"],r)
        t=time.time(); check("the second server carries the stations",wait(lambda: state()["ready"],60),state()); print(f"   after {time.time()-t:.0f} s")
        y=boss(SPARE); s=y.get("/api/standby")["state"]; check("and it is not on air",not s["active"] and s["share"]["on"],s)
    if phase=="share":
        n=c.get("/api/public/demo/nowplaying")["listeners"]["total"]; check("its connections are not listeners",n==0,n)
        a=go(MAIN); check("the first listener stays here",a[0]==MAIN and a[1].status==200,a[0]); a[1].read(2000); time.sleep(.5)
        b=go(MAIN,icy=True); got=b[1].read(200000); check("the second goes there",b[0]==SPARE and b[1].getheader("icy-metaint"),(b[0],b[1].getheaders())); check("the same music is heard there",loud(got),len(got))
        check("with the title in it",b"StreamTitle='" in got)
        d=go(MAIN,path="/listen/demo/radio.mp3?tag=second%20server"); check("nobody hides by taking the name of a server",d[0]==SPARE,d[0]); d[1].read(1000)
        r=wait(lambda: (lambda l: l if len(l)==3 else None)(listeners()),15); check("the main server counts all three",r,listeners())
        n=wait(lambda: c.get("/api/public/demo/nowplaying")["listeners"]["total"]==3,15); check("on the public page too",n,c.get("/api/public/demo/nowplaying")["listeners"]); check("and it knows how many are there",state()["there"]==2,state()["there"])
        far=max(x["id"] for x in r); c.delete(f"{S}/reports/listeners/live/{far}"); check("one of those there is sent away from here",c.status==200 and wait(lambda: state()["there"]==1,15),(c.status,state()["there"]))
        b[1].close(); b[2].close(); d[1].close(); d[2].close(); check("who leaves there has left",wait(lambda: state()["there"]==0,15),state()["there"])
        # The copy happens again while somebody listens there.
        b=go(MAIN); b[1].read(4000); y=boss(SPARE); old=y.get("/api/standby")["state"]["copied"]; y.post("/api/standby/copy"); ok=[True]
        def drink():
            try:
                while len(b[1].read(4000))>0 and ok[0]: pass
                ok[0]=ok[0] and False
            except Exception as e: ok.append(str(e)); ok[0]=False
        t=threading.Thread(target=drink,daemon=True); t.start(); check("copied again",wait(lambda: (boss(SPARE).get("/api/standby").get("state") or {}).get("copied",old)!=old,90)); time.sleep(3); check("who was listening there did not notice",ok[0],ok)
        ok[0]=False
    if phase=="down": # the main one is off: who was there stays, and hears the station of the second
        b=go(SPARE); check("the second server lets listeners in by itself too",b[1].status==200,b[1].status); got=b""; t=time.time(); taken=None; y=None
        end=time.time()+75; cut=None; last=time.time(); worst=0
        while time.time()<end:
            try: x=b[1].read(4000)
            except Exception as e: cut=str(e); break
            if not x: cut="closed"; break
            worst=max(worst,time.time()-last); last=time.time(); got=(got+x)[-400000:]
        y=boss(SPARE); s=y.get("/api/standby")["state"]; check("it took over",s["active"],s); check("who was listening is still connected",cut is None,cut); print(f"   longest wait without sound {worst:.0f} s"); check("and hears music",loud(got[-160000:]),len(got))
    if phase=="up":
        b=go(SPARE); b[1].read(4000); cut=None; y=boss(SPARE)
        def back(): return not boss(SPARE).get("/api/standby")["state"]["active"]
        end=time.time()+150; gone=None
        while time.time()<end and not (gone and time.time()-gone>20):
            try: x=b[1].read(16000)
            except Exception as e: cut=str(e); break
            if not x: cut="closed"; break
            if gone is None and back(): gone=time.time(); print("   it gave back")
        c=boss(MAIN)
        check("it gives back",gone); check("who was listening there stays",cut is None,cut); check("ready again",wait(lambda: state()["ready"],40),state())
        r=c.put("/api/standby",{"share":{"on":False}}); check("off",c.status==200); a=go(MAIN); a[1].read(1000); b=go(MAIN); check("everybody stays here",b[0]==MAIN,b[0]); check("the other one stops carrying",wait(lambda: not boss(SPARE).get("/api/standby")["state"]["share"]["on"],40)); c.delete("/api/standby/code")
    done()
elif part=="backpack": # a radio that goes around with a copy of everything: the phases are pack, out, alone, back. backpack.sh turns the main one off and on in between
    import re,http.client,base64,uuid
    phase=sys.argv[2]; MAIN="openregia-ci-app"; BAG="openregia-ci-spare"; at=lambda h: f"http://{h}:8080"; who={}
    def wait(f,t=60,every=.5):
        e=time.time()+t
        while time.time()<e:
            r=f()
            if r: return r
            time.sleep(every)
        return f()
    def boss(h): who[h]=who.get(h) or admin(h); return who[h]
    def bag(): return boss(BAG).get("/api/standby")["state"] # nobody is signed out while it copies
    def trip(): return (bag().get("bag") or {}).get("trip")
    def sound(secs,hz,title="",kbps=128):
        subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency={hz}:sample_rate=44100:duration={secs}","-ac","2","-b:a",f"{kbps}k",*(["-metadata","artist=Square","-metadata",f"title={title}"] if title else ["-write_xing","0","-id3v2_version","0"]),"/tmp/b.mp3"],check=True); return open("/tmp/b.mp3","rb").read()
    def listen(h,secs,stop=None): # what comes out, in real time
        k=http.client.HTTPConnection(h,8080,timeout=30); k.request("GET","/listen/demo/radio.mp3?burst=0",headers={"User-Agent":"VLC/3.0"}); r=k.getresponse(); got=b""; e=time.time()+secs
        while time.time()<e and not (stop and stop()): got+=r.read(2000)
        k.close(); return got
    def of(b,*f): open("/tmp/h.mp3","wb").write(b); return subprocess.run(["ffmpeg","-hide_banner","-i","/tmp/h.mp3",*f,"-f","null","-"],capture_output=True,text=True).stderr
    def level(b,more=""): v=re.search(r"mean_volume: (-?[\d.]+) dB",of(b,"-af",more+"volumedetect")); return float(v[1]) if v else -99
    def loud(b,hz=None): return level(b)>-45 and (not hz or level(b,f"bandpass=f={hz}:width_type=h:w=60,")>level(b)-4) # with a number: nothing but that note
    def holes(b): return [float(x) for x in re.findall(r"silence_duration: ([\d.]+)",of(b,"-af","silencedetect=n=-50dB:d=0.3"))]
    def found(h): return [x for x in boss(h).get(S+"/media?q=Made")["files"] if "made" in json.dumps(x).lower()]
    if phase=="pack":
        c=boss(MAIN); c.delete("/api/standby/code"); c.delete("/api/standby/code?backpack=1"); st=c.get(S); c.post(S+"/media/batch",{"do":"delete","ids":[x["id"] for x in found(MAIN)]}); b=st["broadcast"]; b["record_streams"]=True; c.put(S,{"broadcast":b,"enable_streamers":True,"enable_requests":True,"enable_messages":True,"enable_public_page":True})
        for x in c.get(S+"/streamers"):
            if x["username"]=="square": c.delete(f"{S}/streamers/{x['id']}")
        c.post(S+"/streamers",{"username":"square","password":"square-123","display_name":"Mary in the square","is_active":True}); check("a DJ for the square",c.status in(200,201),c.status)
        for x in c.get(S+"/webhooks"):
            if x["name"]=="Secret one": c.delete(f"{S}/webhooks/{x['id']}")
        c.post(S+"/webhooks",{"name":"Secret one","type":"generic","is_enabled":False,"triggers":["song_changed"],"config":{"url":"http://openregia-ci-tool:1/the-key-of-outside"}}); check("something with a key of outside",c.status==201,c.status)
        code=c.post("/api/standby/code",{"address":at(MAIN),"backpack":True})["code"]; open("/tmp/bag-code","w").write(code); check("the code says what it makes","#backpack-" in code,code[:40])
        x=C(BAG); x.post("/api/standby/join",{"code":code,"address":""}); check("paired",x.status==200,x.status)
        check("the first copy",wait(lambda: C(BAG).get("/api/status")["setup_done"],150) and wait(lambda: bag()["copied"],60),bag()); s=bag(); check("it stays at home",not s["active"] and s["bag"]["trip"] is None and not s["error"],s)
        v=c.get("/api/standby"); check("the main server knows of it, and has no standby server",v["backpack"]["copied"] and not v["paired"],v); check("its key is nobody's business","key_hash" not in json.dumps(v["backpack"]),v["backpack"])
        y=boss(BAG); a=C(BAG).get("/api/status"); check("it says what it is",a["standby"] and a["backpack"]=="home",a)
        code=c.post("/api/standby/code",{"address":at(MAIN),"backpack":True})["code"]; open("/tmp/bag-code","w").write(code); y.post("/api/standby/copy"); check("with another code the one of before is worth nothing",wait(lambda: bag()["error"],30),bag()); r=y.post("/api/standby/join",{"code":code,"address":""}); check("paired again",y.status==200 and wait(lambda: bag()["copied"] and not bag()["error"] and not bag()["copying"],90),(r,bag()))
        m=y.get(S+"/media?dir=Demo"); check("the music is there",len(m["files"])>3,m); check("not the one of another trip",not found(BAG)); y.put(S,{"name":"x"}); check("changes are made at home",y.status==409,y.status)
        l=y.get("/api/storage"); check("every storage is here",l and all(q["adapter"]=="local" for q in l),l)
        y.put("/api/standby",{"bag":{"name":"Live from the square","stations":[],"on_main":False,"by_itself":True,"usual_address":True}}); check("its choices",y.status==200 and bag()["bag"]["name"]=="Live from the square",bag()["bag"])
        y.post("/api/standby/copy"); check("without a certificate it says so",wait(lambda: "certificate" in json.dumps(bag()["error"]),60),bag()["error"]); y.put("/api/standby",{"bag":{**{k:v for k,v in bag()["bag"].items() if k not in("trip","last")},"usual_address":False}})
        y.post("/api/standby/copy"); check("and then it copies again",wait(lambda: not bag()["copying"] and not bag()["error"],60),bag()["error"])
        y.post("/api/standby/leave"); check("only to try",wait(lambda: y.get("/api/public/demo/nowplaying")["online"],30)); y.post("/api/standby/forget"); check("the trip is forgotten",y.status==200 and trip() is None and bag()["bag"]["last"] is None and not bag()["active"],bag()); check("and it is silent again",wait(lambda: not y.get("/api/public/demo/nowplaying")["online"],20))
    if phase=="out":
        c,y=boss(MAIN),boss(BAG); y.post("/api/standby/leave"); check("it leaves",y.status==200,y.status); check("and it is on air",wait(lambda: y.get("/api/public/demo/nowplaying")["now"],40)); check("with a trip that begins",trip() and trip()["until"] is None,trip())
        check("who is nearby hears it",loud(listen(BAG,6))); check("the main server is on air as before",c.get("/api/public/demo/nowplaying")["online"] and not c.get("/api/public/demo/nowplaying")["live"]["active"])
        check("no copy in the meantime",(y.post("/api/standby/copy"),y.status)[1]==200 and not bag()["copying"],bag())
        a=sound(30,660,"Made there"); r=y.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(a),"name":"made-there.mp3","dir":""}),raw=a); check("new music",y.status in(200,201) and len(found(BAG))==1,(y.status,r))
        g=C(BAG); g.post("/api/public/demo/messages",{"name":"Anna","text":"Hello from the square"}); check("a message from nearby",g.status in(200,201),g.status)
        # The main server takes it on air.
        y.put("/api/standby",{"bag":{**{k:v for k,v in bag()["bag"].items() if k not in("trip","last")},"on_main":True}}); live=wait(lambda: (lambda l: l if l["live"]["active"] else None)(c.get("/api/public/demo/nowplaying")),60); check("the main server has it on air, with its name",live and live["live"]["streamer"]=="Live from the square",live and live["live"])
        check("and the title is the one of there",wait(lambda: c.get("/api/public/demo/nowplaying")["now"]["title"]==y.get("/api/public/demo/nowplaying")["now"]["title"],30),(c.get("/api/public/demo/nowplaying")["now"],y.get("/api/public/demo/nowplaying")["now"])); got=listen(MAIN,12); check("heard without holes",loud(got) and not holes(got),holes(got))
        # A DJ goes live there, and the main server hears them too.
        p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=frequency=880:sample_rate=44100:duration=45","-ac","2","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://square:square-123@{BAG}:8000/demo"]); check("the DJ of the square",wait(lambda: y.get("/api/public/demo/nowplaying")["live"]["active"],20)); time.sleep(16); check("is heard at home too",loud(listen(MAIN,6),880)); p.wait()
        c.post(S+"/kick-dj"); check("somebody at home sends it away",c.status==200,c.status); check("and it does not come back",wait(lambda: bag()["bag"]["on_main"] is False,20) and "sent" in json.dumps(trip()),trip()); check("the main server has its own music again",wait(lambda: not c.get("/api/public/demo/nowplaying")["live"]["active"],30))
        n=wait(lambda: (trip() or {}).get("sent",{}).get("song_histories"),60); check("meanwhile it tells what happened",n,trip())
    if phase=="hole": # the network goes for six seconds: nobody notices
        import threading
        c=boss(MAIN); key=open("/tmp/bag-code").read().split("#")[1]; a=sound(60,1200); got=[b""]; st=c.get(S)["id"]; go=True; me=uuid.uuid4().hex[:16]
        t=threading.Thread(target=lambda: got.__setitem__(0,listen(MAIN,52)))
        def send(i): h=json.dumps({"sending":me,"station":st,"name":"Hole","kind":"audio/mpeg","title":"One two","from":i*16000,"at":i*1000}).encode(); o=C(MAIN); r=o.req("POST","/api/standby/program",raw=h+b"\n"+a[i*16000:(i+1)*16000],headers={"X-Standby-Key":key}); return r
        t0=time.time(); late=[]
        for i in range(50):
            time.sleep(max(0,t0+i-time.time()))
            if i==12: t.start()
            if 25<=i<31: late.append(i); continue
            for j in late+[i]: r=send(j)
            late=[]
        t.join(); b=got[0][:16000*34]; check("on air",loud(b,1200),len(b)); check("six seconds without a network are not heard",not holes(b),holes(b)); r=send(3); check("what it already has is not taken twice",r.get("have")==50*16000 or r.get("over") is False,r)
        check("then the music of home comes back",wait(lambda: not c.get("/api/public/demo/nowplaying")["live"]["active"],60)); w=C(MAIN); w.req("POST","/api/standby/program",raw=b"{}\n",headers={"X-Standby-Key":"backpack-"+"x"*40}); check("nobody else can",w.status==403,w.status)
    if phase=="alone":
        y=boss(BAG); check("the main server does not answer",wait(lambda: not bag()["answers"],30)); check("turned off and on, it is still out",trip() and bag()["active"],bag()); check("and on air",wait(lambda: y.get("/api/public/demo/nowplaying")["now"],40)); check("who is nearby hears it",loud(listen(BAG,8)))
        y.post("/api/standby/home"); check("back home without a network",y.status==200,y.status); time.sleep(8); check("it keeps what happened for later",trip() and trip()["until"],trip())
    if phase=="back":
        c,y=boss(MAIN),boss(BAG); here=c.get("/api/public/demo/nowplaying"); check("the main server has everything",wait(lambda: bag()["bag"]["trip"] is None,150),trip()); last=bag()["bag"]["last"]; n=last["sent"]; print("SENT",n["song_histories"])
        check("tracks, listeners, shows, messages and music",all(n.get(k) for k in("song_histories","listeners","live_sessions","studio_messages","media")),n)
        l=[x for x in c.get(S+"/broadcasts?limit=20")["rows"] if (x.get("streamer") or {}).get("username")=="square"]; check("the recording is at home",len(l)==1 and l[0]["recording_path"],l)
        if l: b=c.req("GET",f"{S}/broadcasts/{l[0]['id']}/audio"); check("and it is the sound of the DJ",isinstance(b,bytes) and loud(b,880),str(b)[:100])
        m=c.get(S+"/messages")["rows"]; check("the message too, once",sum("Hello from the square" in json.dumps(x) for x in m)==1,m[:3])
        check("the new music is in the library",wait(lambda: len(found(MAIN))==1,60),found(MAIN))
        sent=json.dumps(c.get(S+"/reports/timeline?jingles=1")); check("the tracks of there are in the reports","Mary in the square" in sent)
        check("it copies again",wait(lambda: not bag()["active"] and not bag()["copying"] and not bag()["error"] and bag()["copied"]>last["until"],120),bag()); check("with the music that it had made",wait(lambda: len(found(BAG))==1,30),found(BAG)); check("and it is silent",not C(BAG).get("/api/public/demo/nowplaying")["online"])
        c.delete("/api/standby/code?backpack=1"); check("unpaired",c.get("/api/standby")["backpack"] is None)
    done()
elif part=="extensions": # small programs of others, each inside what was allowed: the packages are those of samples/extensions/dist
    import io,zipfile,urllib.request
    X="/api/extensions"; BUTTON={"station_id":next(x["id"] for x in c.get("/api/stations") if x["short_name"]=="demo")}
    for x in c.get(X): c.delete(f"{X}/{x['id']}")
    def package(name,**more): # one of the samples, which says something else about itself
        z=zipfile.ZipFile(f"/t/{name}.zip"); a=json.loads(z.read("extension.json")); a.update(more); o=io.BytesIO()
        with zipfile.ZipFile(o,"w",zipfile.ZIP_DEFLATED) as n: n.writestr("extension.json",json.dumps(a)); n.writestr("program.wasm",z.read("program.wasm"))
        return o.getvalue()
    def install(b): r=c.req("POST",X,raw=b); return c.status,r
    def save(x,**more): r=c.put(f"{X}/{x['id']}",{"is_enabled":True,"stations":[],"settings":{},"agreed":x["about"]["version"],**more}); return c.status,r
    def go(x): r=c.post(f"{X}/{x['id']}/run",BUTTON); return c.status,r
    def log(x): return [l["text"] for l in c.get(f"{X}/{x['id']}/log")]
    def wait(f,t=20):
        e=time.time()+t
        while time.time()<e:
            v=f()
            if v: return v
            time.sleep(.3)
    check("something else is not an extension",install(b"hello")[0]==400); check("nor one that says nonsense about itself",[install(package("jingle-record",**m))[0] for m in ({"id":"A B"},{"when":["always"]},{"hosts":["127.0.0.1"]},{"wants":{"actions":["fly"]}})]==[400]*4)
    s,x=install(package("jingle-record")); check("one arrives",s==201 and x["waits"] and not x["is_enabled"] and x["asks"]==["Start, stop and skip tracks"],x)
    check("before a yes it does nothing",go(x)[0]==400 and save(x,agreed="")[0]==400 and save(x,agreed="0.9")[0]==400)
    m=c.get(S+"/media?flat=1")["files"]; jingle=m[0]
    s,y=save(x,settings={"jingle":str(jingle["id"]),"least":"1"}); check("with a yes it works",s==200 and y["is_enabled"] and not y["waits"],y)
    who=lambda: [(l.get("player"),l.get("mount"),l.get("since") or l.get("started_at")) for l in c.get(S+"/reports/listeners/live")]
    check("nobody is listening yet",wait(lambda: not who(),75),who()) # who was there a moment ago has to leave first
    check("with nobody listening it has nothing to say",go(x)[0]==200 and log(x)==[],log(x))
    def listen(): r=urllib.request.urlopen(f"http://{HOST}:8080/listen/demo/radio.mp3",timeout=20); r.read(4000); return r
    a=listen(); check("somebody listens, and it starts by itself",wait(lambda: log(x))==["New record: 1 listeners. It was 0."],log(x))
    check("the jingle is in the queue",wait(lambda: jingle["id"] in [q.get("media_id") for q in c.get(S+"/queue")["items"]] if isinstance(c.get(S+"/queue"),dict) else jingle["id"] in [q.get("media_id") for q in c.get(S+"/queue")]),str(c.get(S+"/queue"))[:300])
    b=listen(); check("it remembers",bool(wait(lambda: "New record: 2 listeners. It was 1." in log(x))),log(x)); a.close(); b.close()
    s,z=install(package("jingle-record",version="1.1")); check("a new version goes on",s==201 and z["is_enabled"] and not z["waits"] and z["settings"]["least"]=="1",z)
    s,z=install(package("jingle-record",version="1.2",wants={"actions":["broadcast","media"]})); check("one that asks for more stops, and waits",s==201 and not z["is_enabled"] and z["waits"],z)
    c.delete(f"{X}/{x['id']}"); check("removed, it leaves nothing",c.get(X)==[])
    t=install(package("clean-titles"))[1]; old=jingle["title"].split(" (")[0]; c.put(f"{S}/media/{jingle['id']}",{"title":old+" (Official Video) [HD]"})
    title=lambda: c.get(f"{S}/media/{jingle['id']}")["title"]
    save(t); r=go(t); check("one in TypeScript, on trial",r[0]==200 and f"{old} (Official Video) [HD] → {old}" in log(t) and title()!=old,(r,log(t)))
    save(t,settings={"try":"false"}); r=go(t); check("and then for real",r[0]==200 and title()==old,(r,log(t),title()))
    n=install(package("clean-titles",id="only-looks",wants={"reads":True,"actions":["media"]}))[1]; c.put(f"{S}/media/{jingle['id']}",{"title":old+" (Official Video)"}); save(n,settings={"try":"false"}); r=go(n)
    check("one that may only read changes nothing",r[0]==400 and title()!=old and any("read" in l for l in log(n)),(r,log(n))); c.put(f"{S}/media/{jingle['id']}",{"title":old})
    n=install(package("clean-titles",id="nothing",wants={}))[1]; save(n); r=go(n); check("one that asked for nothing sees nothing",r[0]==400 and any("permission" in l for l in log(n)),(r,log(n)))
    n=install(package("clean-titles",id="elsewhere"))[1]; s,_=save(n,stations=[999999]); check("a station that does not exist is not all of them",s==404)
    e=install(package("earthquakes",hosts=["data.example.com"]))[1]; save(e); r=go(e); check("one in Go speaks only with who it said",r[0]==400 and any("earthquake.usgs.gov" in l for l in log(e)),(r,log(e)))
    n=install(package("clean-titles",id="listens",when=["request","message"]))[1]; save(n); before=len(log(n))
    c.put(S,{"enable_messages":True}); p=C(); p.post("/api/public/demo/messages",{"name":"Anna","text":"Hello from Bari"}); check("a message for the studio starts one",p.status in (200,201,204) and bool(wait(lambda: len(log(n))>before)),(p.status,log(n)))
    for y in c.get(X): c.delete(f"{X}/{y['id']}")
    done()
elif part=="ways": # a make-believe service on this computer: it says whatever the test wants it to say
    import base64, hashlib, hmac, http.server, threading
    b64=lambda b: base64.urlsafe_b64encode(b if isinstance(b,bytes) else json.dumps(b).encode()).decode().rstrip("=")
    subprocess.run(["openssl","genrsa","-out","/tmp/way.pem","2048"],check=True,capture_output=True)
    n=int(subprocess.run(["openssl","rsa","-in","/tmp/way.pem","-modulus","-noout"],check=True,capture_output=True,text=True).stdout.split("=")[1],16)
    sign=lambda what: subprocess.run(["openssl","dgst","-sha256","-sign","/tmp/way.pem"],input=what,check=True,capture_output=True).stdout
    me="http://openregia-ci-tool:9500/realms/radio"; now_=dict(alg="RS256",person={},token={},more=None,spoil=False,asked={},auth="",codes={})
    class Far(http.server.BaseHTTPRequestHandler):
        def log_message(s,*a): pass
        def give(s,v,code=200): b=json.dumps(v).encode(); s.send_response(code); s.send_header("Content-Type","application/json"); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
        def do_GET(s):
            if s.path.endswith("/.well-known/openid-configuration"): return s.give({"issuer":me,"authorization_endpoint":me+"/auth","token_endpoint":me+"/token","jwks_uri":me+"/certs","userinfo_endpoint":me+"/who","token_endpoint_auth_methods_supported":["client_secret_basic"]})
            if s.path.endswith("/certs"): return s.give({"keys":[{"kty":"RSA","kid":"k1","use":"sig","n":b64(n.to_bytes(256,"big")),"e":"AQAB"}]})
            if s.path.endswith("/who"): return s.give(now_["more"] or {})
            s.give({},404)
        def do_POST(s):
            f=dict(urllib.parse.parse_qsl(s.rfile.read(int(s.headers["Content-Length"])).decode())); q=now_["asked"]; now_["auth"]=s.headers.get("Authorization","")
            good=f.get("code")=="c1" and f["redirect_uri"]==q["redirect_uri"] and b64(hashlib.sha256(f["code_verifier"].encode()).digest())==q["code_challenge"] and now_["auth"]=="Basic "+base64.b64encode(b"radio:s%2Fcret").decode()
            if not good: return s.give({"error":"invalid_grant"},400)
            v={"iss":me,"aud":"radio","exp":time.time()+300,"nonce":q["nonce"],**now_["person"],**now_["token"]}; t=b64({"alg":now_["alg"],"kid":"k1"})+"."+b64(v)
            m=sign(t.encode()) if now_["alg"]=="RS256" else hmac.new(b"s/cret",t.encode(),hashlib.sha256).digest() if now_["alg"]=="HS256" else b""
            if now_["spoil"]: m=bytes([m[0]^1])+m[1:]
            s.give({"access_token":"a","token_type":"Bearer","id_token":t+"."+b64(m)})
    srv=http.server.ThreadingHTTPServer(("",9500),Far); threading.Thread(target=srv.serve_forever,daemon=True).start()
    base=c.get("/api/settings")["base_url"]; c.put("/api/settings",{"base_url":f"http://{HOST}:8080"}); made=[]
    for x in c.get("/api/sign-ins")["list"] or []: c.delete(f"/api/sign-ins/{x['id']}")
    for x in c.get("/api/users"):
        if x["email"].endswith("@radio.example") or x["email"].endswith("@else.example"): c.delete(f"/api/users/{x['id']}")
    for x in c.get("/api/roles"):
        if x["name"]=="Arrived": c.delete(f"/api/roles/{x['id']}")
    way={"name":"Radio login","issuer":me,"client_id":"radio","new_secret":"s/cret"}
    def say(x,code=400): return c.status==code and (not isinstance(x,dict) or x)
    r=c.post("/api/sign-ins",{**way,"issuer":"http://openregia-ci-tool:9500/realms/none"}); check("an address where there is nothing is refused",c.status==400,r)
    boss=next(x["id"] for x in c.get("/api/roles") if x["is_super"]); r=c.post("/api/sign-ins",{**way,"role_id":boss}); check("nobody arrives as an administrator",c.status==400,r)
    role=c.post("/api/roles",{"name":"Arrived","global":[],"stations":[{"station_id":c.get("/api/stations")[0]["id"],"actions":["view"]}]}); w=c.post("/api/sign-ins",way); W=f"/api/sign-ins/{w['id']}"
    check("the service is saved, and its secret does not come back",c.status==200 and w["has_secret"] and "s/cret" not in json.dumps([w,c.get("/api/sign-ins")]),w); check("where to send people back",c.get("/api/sign-ins")["back"]==f"http://{HOST}:8080/api/auth/back")
    check("the page of the sign-in has its button",C().get("/api/status")["ways"]==[{"id":w["id"],"name":"Radio login"}],C().get("/api/status"))
    def jar(o,r):
        for k,v in r.getheaders():
            if k.lower()=="set-cookie":
                a,b=v.split(";")[0].split("=",1)
                if b: o.jar[a]=b
                else: o.jar.pop(a,None)
    def raw(o,m,p,body=None):
        h=http.client.HTTPConnection(HOST,8080,timeout=60); d=json.dumps(body).encode() if body is not None else None
        h.request(m,p,d,{"X-OpenRegia":"1","Cookie":"; ".join(f"{a}={b}" for a,b in o.jar.items()),"Content-Type":"application/json"}); r=h.getresponse(); b=r.read(); jar(o,r); o.status=r.status; o.to=r.getheader("Location","")
        try: return json.loads(b)
        except Exception: return b
    class B: # a browser
        def __init__(s,ck=None): s.jar=dict([ck.split("=",1)]) if ck else {}
    def go(person,start=f"/api/auth/with/{w['id']}",o=None,code="c1",state=None,more=None,**k):
        now_.update(alg="RS256",token={},more=more,spoil=False,person=person); now_.update(k); o=o or B(); r=raw(o,"POST",start,{"next":"/system/users"})
        if o.status!=200: return o,r
        q=now_["asked"]=dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(r["address"]).query)); raw(o,"GET","/api/auth/back?"+urllib.parse.urlencode({"code":code,"state":state or q["state"]})); return o,r
    who=lambda o: (raw(o,"GET","/api/me") or {}).get("user",{}).get("email") if o.jar else None
    ann={"sub":"1","email":"Ann@radio.example","email_verified":True,"name":"Ann"}
    o,r=go(ann); check("whoever is not here stays outside",o.to=="/login?problem=unknown" and not who(o),(o.to,r)); check("what it asks for",now_["asked"]["scope"]=="openid email profile" and now_["asked"]["code_challenge_method"]=="S256",now_["asked"])
    c.put(W,{"role_id":role["id"],"domain":"radio.example"}); o,r=go({**ann,"sub":"9","email":"x@else.example"}); check("nor does who is of another domain",o.to=="/login?problem=unknown",o.to)
    o,r=go(ann); check("a new person comes in, on the page they wanted",o.to=="/system/users" and who(o)=="ann@radio.example",(o.to,who(o))); u=next(x for x in c.get("/api/users") if x["email"]=="ann@radio.example"); check("with the role that was chosen",[x["name"] for x in u["roles"]]==["Arrived"] and u["name"]=="Ann",u)
    o,r=go({**ann,"email":"ann.new@else.example","email_verified":False}); check("and is still the same person with another address",who(o)=="ann@radio.example",(o.to,who(o)))
    r=C().post("/api/auth/login",{"email":"ann@radio.example","password":""}); check("an account without a password does not open with an empty one","two_factor" not in r,r)
    for name,k in {"a token signed by somebody else":dict(spoil=True),"a token without a signature":dict(alg="none"),"a token for another program":dict(token={"aud":"them"}),"a token of another service":dict(token={"iss":"http://x"}),"an old token":dict(token={"exp":time.time()-3600}),"the token of another visit":dict(token={"nonce":"x"}),"a code that is not good":dict(code="c2")}.items():
        o,r=go(ann,**k); check(name+" does not open",o.to=="/login?problem=service" and not who(o),(o.to,who(o)))
    o,r=go(ann,alg="HS256"); check("a token signed with the secret that the two share does",who(o)=="ann@radio.example",o.to)
    o,r=go(ann,state="x"*32); check("a visit that nobody began goes nowhere",o.to=="/login?problem=late" and not who(o),o.to)
    a=raw(one:=B(),"POST",f"/api/auth/with/{w['id']}",{}); q=dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(a["address"]).query)); now_.update(alg="RS256",token={},spoil=False,person=ann,asked=q); raw(two:=B(),"GET",f"/api/auth/back?code=c1&state={q['state']}"); check("nor one that another browser began",two.to=="/login?problem=late",two.to)
    o,r=go({"sub":"2","email":"bob@radio.example"}); check("an address that nobody checked is not believed",o.to=="/login?problem=unsure",o.to)
    o,r=go({"sub":"2"},more={"sub":"2","email":"bob@radio.example","email_verified":True,"name":"Bob"}); check("the address can be asked for apart",who(o)=="bob@radio.example",(o.to,who(o)))
    o,r=go({"sub":"3"},more={"sub":"2","email":"carl@radio.example","email_verified":True}); check("but not that of somebody else",o.to=="/login?problem=unsure",o.to)
    boss=c.get("/api/me")["user"]["email"]; o,r=go({"sub":"4","email":boss,"email_verified":True}); check("whoever is here already comes into their own account",who(o)==boss,(o.to,who(o)))
    mine=c.get("/api/me/identities"); check("and finds it among their own",[x["name"] for x in mine]==["Radio login"],mine); c.delete(f"/api/me/identities/{mine[0]['id']}")
    o,r=go({"sub":"5","email":"home@else.example"},start=f"/api/me/identities/{w['id']}",o=B(c.ck)); check("one can link an account with another address",o.to=="/account/security",o.to); o,r=go({"sub":"5","email":"home@else.example"}); check("and then sign in with it",who(o)==boss,(o.to,who(o)))
    o,r=go(ann,start=f"/api/me/identities/{w['id']}",o=B(c.ck)); check("not the one of somebody else",o.to=="/account/security?problem=taken",o.to)
    o,r=go(ann,start=f"/api/me/identities/{w['id']}"); check("nor without having signed in",o.status==401,(o.status,r))
    c.put(W,{"is_enabled":False}); o,r=go(ann); check("a service that is off lets nobody in",o.status==404 and C().get("/api/status")["ways"]==[],(o.status,r))
    c.put(W,{"is_enabled":True}); c.put("/api/settings",{"base_url":"https://radio.example"}); o,r=go(ann); check("from another address it says where to go",o.status==400 and "radio.example" in json.dumps(r),r)
    r=c.put(W,{"issuer":"http://openregia-ci-tool:9500/other"}); check("the secret does not go to a new address by itself",c.status==400,r)
    c.put("/api/settings",{"base_url":base}); c.delete(W); check("without the service, no links either",(c.get("/api/me/identities") or [])==[])
    for x in c.get("/api/users"):
        if x["email"].endswith("@radio.example"): c.delete(f"/api/users/{x['id']}")
    c.delete(f"/api/roles/{role['id']}"); done()
