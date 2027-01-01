"""Old things nobody had tried: fields of one's own, the intro of an address, the emergency track, a copied station, names in other alphabets, who takes a shift, and the small lists the pages read."""
from lib import *
import array, datetime as D_, math, uuid
c=admin(); T="/tmp/t128"; os.makedirs(T,exist_ok=True); N="t128"
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def drop(s): c.delete(f"/api/stations/{s}?files=1&confirm={s}")
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t128") or x["short_name"].startswith("radio") or x["name"].startswith("T128"): drop(x["short_name"])
    for f in c.get("/api/custom-fields"): c.delete(f"/api/custom-fields/{f['id']}")
clean(); st=c.post("/api/stations",{"name":"T128 old things","short_name":N}); S=f"/api/stations/{N}"
def ff(*a): subprocess.run(["ffmpeg","-v","error","-y",*a],check=True)
def sound(name,hz,d=6,*more): ff("-f","lavfi","-i",f"sine=f={hz}:d={d}","-af","volume=-3dB",*more,f"{T}/{name}"); return open(f"{T}/{name}","rb").read()
def up(name,b,to=None): r=c.req("POST",(to or S)+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":"T128"}),raw=b); return r
def send(p,b): return c.req("POST",p,raw=b,headers={"Content-Type":"application/octet-stream"})

print("== fields of one's own")
F="/api/custom-fields"; a=c.post(F,{"name":"Mood","auto_tag":"mood"}); check("made",c.status==200 and a["short_name"]=="mood",(c.status,a))
m=up("tagged.mp3",sound("tagged.mp3",440,8,"-metadata","title=Tagged","-metadata","artist=Ada","-metadata","mood=calm")); check("uploaded",c.status==200,(c.status,m))
song=lambda n: next((x for x in c.get(S+"/media?q="+n)["files"] if x["title"]==n),None); x=wait(lambda: song("Tagged")); M=f"{S}/media/{x['id']}"; mood=lambda: (c.get(M)["custom_fields"] or {})
check("filled in from the file",mood().get("mood")=="calm",mood()); c.put(M,{"custom_fields":{"mood":"bright"}}); check("and by hand",mood().get("mood")=="bright",mood())
c.post(F,{"name":"Mood"}); check("two with the same name: no",c.status==409,c.status); c.post(F,{"name":"  "}); check("none without a name",c.status==400,c.status)
r=c.put(f"{F}/{a['id']}",{"name":"Feeling","auto_tag":"mood"}); check("another name, the same id",(r["name"],r["short_name"])==("Feeling","mood"),r)
b=c.get(S+"/media/export"); b=b.decode() if isinstance(b,bytes) else str(b); check("in the sheet of the music","field:mood" in b and "bright" in b,(c.status,b[:200]))
c.delete(f"{F}/{a['id']}"); check("deleted with what was in it","mood" not in mood(),mood())
a=c.post(F,{"name":"Mood"}); check("one with the same name begins empty","mood" not in mood(),mood()); c.delete(f"{F}/{a['id']}")
a,b=c.post(F,{"name":"Настроение"}),c.post(F,{"name":"心情"}); check("names in other alphabets",a.get("short_name") and b.get("short_name") and a["short_name"]!=b["short_name"],(a,b))
c.put(M,{"custom_fields":{a["short_name"]:"да",b["short_name"]:"好"}}); check("each with its own",mood()=={a["short_name"]:"да",b["short_name"]:"好"},mood())
for v in (a,b): c.delete(f"{F}/{v['id']}")
c.delete(f"{F}/999999"); check("one that is not there",c.status==404,c.status)

print("== names in other alphabets")
a,b=c.post("/api/stations",{"name":"Радио Мир"}),c.post("/api/stations",{"name":"ラジオ"}); check("two stations, two addresses",a.get("short_name")=="radio" and b.get("short_name")=="radio-2",(a.get("short_name"),b.get("short_name"),a if c.status!=200 else ""))
for v in (a,b): v.get("short_name") and drop(v["short_name"])
r=c.post(S+"/hls",{"name":"высокое","bitrate":96}); check("a step of the automatic quality",c.status in (200,201) and r["name"]=="aac_96",(c.status,r)); c.delete(f"{S}/hls/{r.get('id')}")
P=[]
for n in ("Архив","アーカイブ"):
    r=c.post("/api/storage",{"name":n,"type":"media","adapter":"local"})
    P.append(r.get("path")); check("a place for the files of its own",c.status==200 and r["path"].rstrip("/").split("/")[-1]!="media",(c.status,r)); ids=r.get("id"); c.delete(f"/api/storage/{ids}")
check("not the same one",len(set(P))==2,P)

print("== the intro of an address")
def listen(mount,sec=4,host=HOST,name=N):
    """What one hears at the beginning: bytes, and the strongest of the tones in every half second."""
    k=http.client.HTTPConnection(host,8080,timeout=15); k.request("GET",f"/listen/{name}/{mount}?burst=0"); r=k.getresponse(); b=b""; e=time.time()+sec
    while time.time()<e:
        d=r.read1(65536)
        if not d: break
        b+=d
    k.close(); return b
TONES=(440,700,900,1300)
def notes(b,kind):
    open(f"{T}/got.{kind}","wb").write(b); R=8000; x=array.array("h",subprocess.run(["ffmpeg","-v","quiet","-i",f"{T}/got.{kind}","-f","s16le","-ac","1","-ar",str(R),"-"],capture_output=True).stdout); out=[]
    for i in range(0,len(x)-R//2,R//2):
        l={}
        for hz in TONES:
            w=2*math.cos(2*math.pi*hz/R); p=q=0.0
            for v in x[i:i+R//2]: p,q=v+w*p-q,p
            l[hz]=(p*p+q*q-w*p*q)/(R*R/16)
        t,v=max(l.items(),key=lambda y:y[1]); out.append(t if v>1e5 else 0)
    return out
for p in c.get(S+"/playlists"): c.delete(f"{S}/playlists/{p['id']}")
p=c.post(S+"/playlists",{"name":"One","type":"default","is_enabled":True}); c.post(f"{S}/playlists/{p['id']}/songs",{"ids":[x["id"]]})
m=next(v for v in c.get(S+"/mounts") if v["is_default"]); W=f"{S}/mounts/{m['id']}"; c.put(W,{"name":"main","format":"mp3","bitrate":128}); c.post(S+"/restart"); up_=lambda: c.get(S+"/overview")["status"]["running"]; wait(up_)
mount=lambda: next(v for v in c.get(S+"/mounts") if v["id"]==m["id"])
wait(lambda: 440 in notes(listen("main",2),"mp3")[:8]); r=send(W+"/intro",sound("intro.wav",900,3)); check("accepted",c.status==200,(c.status,r)); l=notes(listen("main"),"mp3"); check("one hears it first, then the station",l[:5]==[900]*5 and 440 in l[5:],l)
first=mount()["intro_path"]; c.put(W,{"bitrate":320}); wait(lambda: "-mp3-320" in mount()["intro_path"]); b=listen("main"); l=notes(b,"mp3"); check("better quality: still in time",l[:5]==[900]*5 and 440 in l[5:],(l,len(b)))
c.put(W,{"bitrate":128}); wait(lambda: mount()["intro_path"]==first); check("back to the one it had",mount()["intro_path"]==first,mount()["intro_path"])
c.put(W,{"format":"aac","bitrate":96}); c.post(S+"/restart"); wait(lambda: "-aac-96" in mount()["intro_path"]); wait(lambda: listen("main",1)[:1]==b"\xff"); b=wait(lambda: (lambda b: b if 440 in notes(b,"aac") else None)(listen("main")),30) or b""; l=notes(b,"aac")
check("another format: the intro has it too",b[:1]==b"\xff" and b[1:2] and b[1]&0xF6==0xF0 and l[:5]==[900]*5 and 440 in l[5:],(b[:4].hex(),l))
c.put(W,{"format":"opus"}); c.post(S+"/restart"); wait(lambda: listen("main",1)[:4]==b"OggS"); check("where there cannot be one: only the station",listen("main",2)[:4]==b"OggS"); send(W+"/intro",open(T+"/intro.wav","rb").read()); check("and it is said",c.status==400,c.status)
c.put(W,{"format":"mp3","bitrate":128}); c.post(S+"/restart"); wait(lambda: mount()["intro_path"]==first); s=time.time(); wait(lambda: 440 in notes(listen("main",5),"mp3")); print(f"  (on air again after {time.time()-s:.0f} s)"); send(W+"/intro",b"this is not a sound"*50); check("a file that is not a sound",c.status==400 and mount()["intro_path"]==first,(c.status,mount()["intro_path"]))

print("== the emergency track, and a copied station")
send(S+"/fallback",sound("courtesy.mp3",700,5)); check("accepted",c.status==200,c.status); own=c.get(S)["fallback_path"]
k=c.post(S+"/clone",{"name":"T128 copy","short_name":N+"copy","parts":{"mounts":True}}); check("copied",c.status==200,(c.status,k)); K=f"/api/stations/{N}copy"; cp=c.get(K)
check("its emergency track is a file of its own",cp["fallback_path"] and cp["fallback_path"]!=own,(own,cp["fallback_path"])); q=next(v for v in c.get(K+"/mounts") if v["name"]=="main"); check("the intro was copied too",q["intro_path"] and f"/{cp['id']}/" in q["intro_path"],q["intro_path"])
c.delete(K+"/fallback"); c.delete(f"{K}/mounts/{q['id']}/intro"); check("taken away from the copy",not c.get(K)["fallback_path"] and not next(v for v in c.get(K+"/mounts") if v["id"]==q["id"])["intro_path"])
c.delete(W+"/intro"); check("no intro any more",c.status==200 and not mount()["intro_path"],c.status); a=next((v for v in c.get(S+"/activity?limit=5")["rows"] if v.get("change")),None); r=c.post(f"/api/changes/{a['change']}/undo",{}); check("and it can be undone",c.status==200 and mount()["intro_path"]==first,(c.status,r,a["operation"],a["class"])); l=notes(listen("main"),"mp3"); check("one hears it again",l[:5]==[900]*5,l); c.delete(W+"/intro")
c.delete(f"{S}/playlists/{p['id']}"); c.post(S+"/queue/clear"); c.post(S+"/restart"); l=wait(lambda: (lambda l: l if 700 in l else None)(notes(listen("main",3),"mp3")),60); check("with nothing to play, the original still has its own",l and l.count(700)>=3,l)
how=lambda: c.get(S+"/overview")["status"]; n=how()["restarts"]
send(S+"/fallback",sound("courtesy.mp3",1300,5)); time.sleep(13); check("another one while that one plays: the radio does not stop",how()["running"] and how()["restarts"]==n,how()); check("it asks for a restart",c.get(S)["needs_restart"])
c.post(S+"/restart"); l=wait(lambda: (lambda l: l if 1300 in l else None)(notes(listen("main",3),"mp3")),60); check("then it takes its place",l and l.count(1300)>=3,l)
c.delete(S+"/fallback"); time.sleep(13); check("nor when it is taken away",how()["running"] and how()["restarts"]==n,how()); drop(N+"copy")

print("== who takes a shift, and the small lists")
D={}; v=C(); day=D_.datetime.now(D_.timezone.utc).date()+D_.timedelta(days=2)
for n in ("ada","bea"): D[n]=c.post(S+"/streamers",{"username":"t128"+n,"display_name":n.title(),"password":"secret999","is_active":True,"enforce_schedule":True,"schedule":[{"start_time":2100,"end_time":2300,"days":[day.isoweekday()]}] if n=="ada" else []})
me=lambda who,what="",**k: v.post(f"/api/public/{N}/studio/shifts"+(what and "/"+what),{"user":"t128"+who,"password":"secret999",**k})
t=next(x for x in me("ada")["turns"]); me("ada","ask",start=t["start"],note="Away"); ask=next(x["asking"] for x in c.get(S+"/shifts") if x["asking"]); give=lambda dj,i=ask: c.post(f"{S}/shifts/{i}/give",{"dj":dj})
give(999999); check("only to somebody of the station",c.status==404,c.status); give(D["bea"]["id"],999999); check("only a shift somebody looks for",c.status in (400,404),c.status)
r=give(D["bea"]["id"]); check("given",c.status==200,(c.status,r)); check("it is hers now",any(x["start"]==t["start"] for x in me("bea")["turns"]) and not any(x["start"]==t["start"] and x["dj"]==D["ada"]["id"] for x in c.get(S+"/shifts")),(me("bea")["turns"][:2])); give(D["bea"]["id"]); check("once is enough",c.status==400,c.status)
c.put(S,{"enable_messages":True}); v.post(f"/api/public/{N}/messages",{"name":"Ann","text":"Hello again"}); g=c.get(S+"/messages"); check("a message, still to be read",g["rows"] and not g["rows"][0]["is_read"],g); c.post(S+"/messages/read"); g=c.get(S+"/messages"); check("read",c.status==200 and g["rows"][0]["is_read"],g["rows"][0])
r=up("broken.mp3",b"not music at all "*400); g=c.get(S+"/media/errors"); check("a broken file is refused, or listed with why",c.status==200 and (isinstance(r,dict) and r.get("error") or g and g[0]["error"]),(r,g))
g=c.get(S+"/connection"); check("how a DJ connects",g["mount"]=="/"+N and g["stream_port"],g); g=c.get(S+"/places?q=rome"); check("looking for a city",c.status==200,(c.status,g)); g=c.get(S+"/areas"); check("the areas",c.status==200,(c.status,g))
g=c.get(S+"/reports/map?from=2026-01-01&to=2027-12-31"); check("the map",c.status==200,(c.status,g)); g=c.get("/api/routes"); check("the list of what programs can ask",c.status==200 and len(str(g))>5000,(c.status,len(str(g))))
clean(); done()
