"""Podcasts with chapters: proposed from the words of an episode, corrected, and published in the feed, in the MP3 itself and on the public page. The file on the disk is never touched."""
from lib import *
import hashlib, http.server, threading, urllib.request, uuid, xml.etree.ElementTree as X
from datetime import datetime, timedelta, timezone
c=admin(); S="/api/stations/demo"; MODEL={"ggml-base-q5_1.bin":59707625,"ggml-small-q5_1.bin":190085487}
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
class Files(http.server.BaseHTTPRequestHandler): # the place of the models
    def do_GET(s):
        n=s.path[1:]; p="/updates/"+n # kept from one round to the next
        if not os.path.exists(p) or os.path.getsize(p)!=MODEL[n]: urllib.request.urlretrieve("https://huggingface.co/ggerganov/whisper.cpp/resolve/main/"+n,p)
        s.send_response(200); s.send_header("Content-Length",str(MODEL[n])); s.end_headers()
        with open(p,"rb") as f:
            while b:=f.read(1<<20): s.wfile.write(b)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9109),Files).serve_forever,daemon=True).start()
run=lambda *a: subprocess.run(a,check=True,capture_output=True).stdout
def put(title,f,**k): e=c.post(P+"/episodes",{"title":title,**k}); b=open(f,"rb").read(); r=c.req("POST",f"{P}/episodes/{e['id']}/audio?id={uuid.uuid4()}&offset=0&total={len(b)}&name={f}",raw=b); check("  the sound is up",r.get("done"),r); return e["id"]
def probe(b): open("got.mp3","wb").write(b); return json.loads(run("ffprobe","-v","error","-show_chapters","-show_format","-show_streams","-of","json","got.mp3"))
sound=lambda f: run("ffmpeg","-v","error","-i",f,"-map","0:a","-f","md5","-")
md5=lambda b: hashlib.md5(b).hexdigest()
TALK={"weather":["Good morning, and welcome to the show.","Let me start with the weather, because this rain is not going to stop.","It has been raining since yesterday, and I came here in the rain, with no umbrella.","The forecast says that the wind turns, and the rain becomes snow.","The weather was better last year, without all this rain and this wind.","If you have a picture of the rain, send it to us."],
 "library":["Yesterday I went to see the new library.","The library has a reading room with wooden tables, and a glass floor above it.","There are forty thousand books, and you can borrow a guitar, like you borrow a book.","The librarian told me that they gave out six hundred library cards.","The reading room of the library is open on holidays too.","Bring your own coffee, and don't spill it on the books."],
 "pumpkin":["Okay, here is the recipe with the pumpkin.","You cut the pumpkin in half, and you put it in the oven for forty minutes with some salt.","When the pumpkin is soft, you mix it with an egg and some cheese.","Don't throw away the seeds of the pumpkin, put them in the oven too, with salt.","My grandmother used to add a cookie, and it makes the pumpkin taste better.","Then put some butter on top, and eat it with a spoon."]}
parts=[]; starts={}; at=0
for name,l in TALK.items():
    starts[name]=at
    for x in l:
        f=f"p{len(parts)}.wav"; run("espeak-ng","-v","en-us","-s","155","-w","x.wav",x); run("ffmpeg","-v","error","-y","-i","x.wav","-af","apad=pad_dur=0.4","-ar","44100","-ac","1",f); parts.append(f); at+=float(run("ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0",f))
open("l.txt","w").write("".join(f"file '{f}'\n" for f in parts)); run("ffmpeg","-v","error","-y","-f","concat","-safe","0","-i","l.txt","talk.wav"); run("ffmpeg","-v","error","-y","-f","lavfi","-i","color=red:s=64x64:d=1","-frames:v","1","c.jpg")
run("ffmpeg","-v","error","-y","-i","talk.wav","-i","c.jpg","-map","0:a","-map","1:v","-c:v","copy","-b:a","96k","-metadata","title=In the file","-disposition:v","attached_pic","talk.mp3"); run("ffmpeg","-v","error","-y","-i","talk.wav","-c:a","libopus","-b:a","48k","talk.ogg"); run("ffmpeg","-v","error","-y","-i","talk.wav","-map_metadata","-1","-id3v2_version","0","-write_xing","0","-b:a","96k","bare.mp3")
for x in c.get(S+"/podcasts"):
    if x["title"].startswith("T126"): c.delete(f"{S}/podcasts/{x['id']}")
pod=c.post(S+"/podcasts",{"title":"T126","source":"manual","is_enabled":True,"allow_download":True})["id"]; P=f"{S}/podcasts/{pod}"; U=f"/api/public/demo/podcasts/{pod}"; e=put("Show of Monday","talk.mp3",description="By hand."); E=f"{P}/episodes/{e}"; v=C()
page=lambda e=e: next(x for x in v.get(U)["episodes"] if x["id"]==e)
def feed(e=e): i=next(x for x in X.fromstring(v.get(f"/demo/podcast/{pod}/feed")).iter("item") if f"/episodes/{e}/" in x.find("enclosure").get("url")); return {"about":i.findtext("description"),"size":int(i.find("enclosure").get("length")),"chapters":None if (k:=i.find("{https://podcastindex.org/namespace/1.0}chapters")) is None else dict(k.attrib)}
whole=open("talk.mp3","rb").read(); before=(page(),feed())

print("== proposed from the words")
d=c.get(E+"/draft"); check("without the words it says what to do",c.status==400 and "write down" in d["error"],d); c.post(E+"/transcript",{"precise":False}); t=wait(lambda: (lambda y: y if y["state"]["status"] in("error","ready") else None)(c.get(E+"/transcript")),300); check("the words",t and t["transcript"],t)
at=time.time(); d=c.get(E+"/draft"); print("   ",round((time.time()-at)*1000),"ms",d["title"],"|",d["chapters"],[round(x) for x in starts.values()])
near=lambda a: any(abs(x["at"]-a)<20 for x in d["chapters"][1:]); check("where the subject changes",near(starts["library"]) and near(starts["pumpkin"]) and 3<=len(d["chapters"])<=5 and d["chapters"][0]["at"]==0,d["chapters"]); names=" ".join(x["title"] for x in d["chapters"]).lower(); check("with the words of each",all(w in names for w in("rain","library","pumpkin")),names); check("a title and a description too",d["title"] and 60<len(d["description"])<800,d)
n={w: len(c.get(E+"/draft?how_many="+w)["chapters"]) for w in("fewer","more")}; check("fewer, or more",n["fewer"]<=len(d["chapters"])<=n["more"],n)
check("nothing is published by itself",(page(),feed())==before and page()["chapters"]==[] and feed()["chapters"] is None); v.get(f"{U}/episodes/{e}/chapters.json"); check("no file of chapters either",v.status==404,v.status); b=v.get(f"{U}/episodes/{e}/audio.mp3"); check("and the sound is the one that was sent",md5(b)==md5(whole) and feed()["size"]==len(whole))

print("== corrected, and published")
L=[{"at":62.5,"title":" The  pumpkin "},{"at":0,"title":"Che tempo fa: è già inverno"},{"at":31,"title":"図書館 & books"}]
for why,l in (("no title",[{"at":0,"title":"  "}]),("after the end",[{"at":0,"title":"a"},{"at":9999,"title":"b"}]),("two together",[{"at":5,"title":"a"},{"at":5.4,"title":"b"}]),("before the beginning",[{"at":-3,"title":"a"}]),("too many",[{"at":i,"title":"x"} for i in range(0,101)])): r=c.put(E,{"chapters":l}); check("refused: "+why,c.status==400 and r["error"],(c.status,r))
r=c.put(E,{"chapters":L,"title":"Rain and pumpkins"}); want=[(0,"Che tempo fa: è già inverno"),(31,"図書館 & books"),(62.5,"The pumpkin")]; got=lambda l,a="at": [(x[a],x["title"]) for x in l]; check("saved, in order",c.status==200 and got(r["chapters"])==want and r["title"]=="Rain and pumpkins" and r["description"]=="By hand.",r)
check("on the page",got(page()["chapters"])==want,page()); j=v.get(f"{U}/episodes/{e}/chapters.json"); check("for the apps",v.status==200 and j["version"].startswith("1.") and got(j["chapters"],"startTime")==want and v.headers["Content-Type"]=="application/json+chapters" and v.headers.get("Access-Control-Allow-Origin")=="*",(j,v.headers))
f=feed(); check("in the feed",f["chapters"]["type"]=="application/json+chapters" and f["chapters"]["url"].endswith(f"{U}/episodes/{e}/chapters.json"),f); check("and as a list in the description, for the others",f["about"]=="By hand.\n\n00:00 Che tempo fa: è già inverno\n00:31 図書館 & books\n01:02 The pumpkin",f["about"])
b=v.get(f"{U}/episodes/{e}/audio.mp3"); tag=v.headers.get("Etag"); p=probe(b); check("inside the MP3",[(float(x["start_time"]),x["tags"]["title"]) for x in p["chapters"]]==want and abs(float(p["chapters"][-1]["end_time"])-float(p["format"]["duration"]))<.2,p["chapters"])
check("the title and the cover of the file are still there",p["format"]["tags"]["title"]=="In the file" and any(s["codec_type"]=="video" for s in p["streams"]),p["format"]["tags"]); check("the sound is the same",sound("got.mp3")==sound("talk.mp3")); check("as long as the feed says",len(b)==f["size"]>len(whole),(len(b),f["size"],len(whole)))
pieces=[]
for a,z in ((0,9),(100,5000),(len(b)-20000,len(b)-1)): x=v.req("GET",f"{U}/episodes/{e}/audio.mp3",headers={"Range":f"bytes={a}-{z}"}); pieces.append(v.status==206 and x==b[a:z+1])
check("pieces from anywhere",all(pieces),pieces); c.put(E,{"chapters":L[:2]}); x=v.req("GET",f"{U}/episodes/{e}/audio.mp3",headers={"Range":"bytes=100-199","If-Range":tag}); check("with other chapters, half a download begins again",tag and v.status==200 and v.headers.get("Etag")!=tag,(v.status,tag,v.headers.get("Etag")))
c.put(E,{"chapters":L,"description":"Times by hand: 0:00 start, 1:02 end."}); check("who wrote the times already keeps their own",feed()["about"]=="Times by hand: 0:00 start, 1:02 end.",feed()["about"]); c.put(E,{"chapters":[]}); b=v.get(f"{U}/episodes/{e}/audio.mp3"); check("without chapters, the file that was sent",md5(b)==md5(whole) and feed()["chapters"] is None and feed()["size"]==len(whole))

print("== other files")
o=put("Opus","talk.ogg"); c.put(f"{P}/episodes/{o}",{"chapters":L}); b=v.get(f"{U}/episodes/{o}/audio.ogg"); check("not an MP3: the file stays as it is, the chapters are next to it",md5(b)==md5(open("talk.ogg","rb").read()) and feed(o)["size"]==len(b) and len(v.get(f"{U}/episodes/{o}/chapters.json")["chapters"])==3)
o=put("No tags","bare.mp3"); c.put(f"{P}/episodes/{o}",{"chapters":L}); p=probe(v.get(f"{U}/episodes/{o}/audio.mp3")); check("an MP3 without tags",len(p["chapters"])==3 and sound("got.mp3")==sound("bare.mp3"),p["chapters"])
m=c.get(S+"/media?flat=1&limit=1")["files"][0]; was=c.get(f"{S}/media/{m['id']}/audio?download=1"); c.post(P+"/episodes/from-media",{"ids":[m["id"]]}); o=next(x for x in c.get(P+"/episodes") if x["media_id"]==m["id"]); c.put(f"{P}/episodes/{o['id']}",{"chapters":[{"at":0,"title":"One"},{"at":2,"title":"Two"}]}); p=probe(v.get(f"{U}/episodes/{o['id']}/audio.mp3")); check("a track of the library: in the episode, and not in the library",len(p["chapters"])==2 and len(was)>1000 and c.get(f"{S}/media/{m['id']}/audio?download=1")==was,p["chapters"])
o=put("Tomorrow","bare.mp3",publish_at=(datetime.now(timezone.utc)+timedelta(days=1)).isoformat()); c.put(f"{P}/episodes/{o}",{"chapters":L}); v.get(f"{U}/episodes/{o}/chapters.json"); a=v.status; c.get(f"{U}/episodes/{o}/chapters.json"); check("before its day only the station sees them",(a,c.status)==(404,200),(a,c.status))

print("== when the recording is edited again")
st=c.get(S); st["enable_streamers"]=True; st["broadcast"]["record_streams"]=True; c.put(S,st)
for x in c.get(S+"/streamers"):
    if x["username"]=="tester126": c.delete(f"{S}/streamers/{x['id']}")
dj=c.post(S+"/streamers",{"username":"tester126","password":"secret999","display_name":"Marta","is_active":True}); wait(lambda: c.get(S+"/overview")["status"]["running"],60); old={x["id"] for x in c.get(S+"/broadcasts")["rows"]}
subprocess.run(["ffmpeg","-v","error","-re","-t","30","-i","talk.mp3","-map","0:a","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://tester126:secret999@{HOST}:8000/demo"]); rec=wait(lambda: [r for r in c.get(S+"/broadcasts")["rows"] if r["id"] not in old and r["ended_at"] and r["recording_path"]],30)[0]["id"]; R=f"{S}/broadcasts/{rec}"
r=c.post(R+"/episode",{"podcast":pod,"title":"Live"}); o=next(x["id"] for x in c.get(P+"/episodes") if x["title"]=="Live"); c.put(f"{P}/episodes/{o}",{"chapters":[{"at":0,"title":"a"},{"at":5,"title":"b"},{"at":20,"title":"c"}]}); ch=lambda: [round(x["at"],1) for x in next(x for x in c.get(P+"/episodes") if x["id"]==o)["chapters"]]
c.put(R+"/edit",{"cuts":[[8,14]]}); wait(lambda: c.get(R+"/edit")["ready"],60); c.post(R+"/edit/episode"); a=ch(); c.put(R+"/edit",{"cuts":[[1,3]]}); wait(lambda: (lambda y: y["ready"] and y["cuts"]==[[1,3]] and y["state"]["status"]=="none")(c.get(R+"/edit")),60); c.post(R+"/edit/episode"); check("the chapters stay with their words",(a,ch())==([0,5,14],[0,3,18]),(a,ch()))

print("== who may")
ro=c.post("/api/roles",{"name":"T126 eyes","stations":[{"station_id":st["id"],"actions":["view"]}]}); u=c.post("/api/users",{"name":"Eyes","email":"t126-eyes@example.test","password":"sample-T126-2026","role_ids":[ro["id"]]}); w=C(); w.post("/api/auth/login",{"email":"t126-eyes@example.test","password":"sample-T126-2026"}); w.get(E+"/draft"); a=w.status; w.put(E,{"chapters":[]}); check("only who looks after the podcasts",(a,w.status)==(403,403),(a,w.status))
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{ro['id']}"); c.delete(R); c.delete(f"{S}/streamers/{dj['id']}"); c.delete(P); done()
