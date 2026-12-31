"""Short videos from the recordings: a DJ (a synthetic voice) talks, plays music and talks again. The words are recognized, the music is left out, the video has them."""
from lib import *
import re, http.server, threading, urllib.request, math, cmath, array
c=admin(); S="/api/stations/demo"; MODEL={"ggml-base-q5_1.bin":59707625,"ggml-small-q5_1.bin":190085487}
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
class Files(http.server.BaseHTTPRequestHandler): # stands between the server and the place of the models, to break the first download
    asked=0
    def do_GET(s):
        Files.asked+=1; n=s.path[1:]
        if Files.asked==1: s.send_response(200); s.send_header("Content-Length",str(MODEL[n])); s.end_headers(); s.wfile.write(b"x"*100000); return
        p="/updates/"+n # kept from one round to the next
        if not os.path.exists(p) or os.path.getsize(p)!=MODEL[n]: urllib.request.urlretrieve("https://huggingface.co/ggerganov/whisper.cpp/resolve/main/"+n,p)
        s.send_response(200); s.send_header("Content-Length",str(MODEL[n])); s.end_headers()
        with open(p,"rb") as f:
            while b:=f.read(1<<20): s.wfile.write(b)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9109),Files).serve_forever,daemon=True).start()

print("== a show with talking and music")
one="Good morning everybody and welcome to the morning show. Today we talk about the weather, because it has been raining for three weeks. My neighbor says that he has never seen so much water in his life. What do you think about it? Write to us, and we will read your messages after the next song."
two="Welcome back. We received many messages about the rain. Anna writes that her garden has become a swimming pool, and that the cat is not happy at all. Thank you Anna, and good luck with the cat!"
for i,x in enumerate((one,two)): subprocess.run(["espeak-ng","-v","en-us","-s","150","-w",f"v{i}.wav",x],check=True)
subprocess.run(["ffmpeg","-v","error","-y","-i","v0.wav","-f","lavfi","-i","aevalsrc='0.25*sin(2*PI*220*t)+0.2*sin(2*PI*277*t)+0.15*sin(2*PI*330*t)*(1+0.2*sin(2*PI*2*t))':d=14:s=22050","-i","v1.wav","-filter_complex","[0]aresample=44100[a];[1]aresample=44100[b];[2]aresample=44100[c];[a][b][c]concat=n=3:v=0:a=1","show.mp3"],check=True)
st=c.get(S); st["enable_streamers"]=True; st["broadcast"]["record_streams"]=True; c.put(S,st)
for x in c.get(S+"/streamers"):
    if x["username"]=="tester42": c.delete(f"{S}/streamers/{x['id']}")
dj=c.post(S+"/streamers",{"username":"tester42","password":"secret999","display_name":"Marta","is_active":True}); sh=c.post(S+"/shows",{"name":"Rain & friends","streamers":[dj["id"]]}); check("a show of its DJ",c.status==201,sh)
wait(lambda: c.get(S+"/overview")["status"]["running"],60)
x=subprocess.run(["ffmpeg","-v","error","-re","-i","show.mp3","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://tester42:secret999@{HOST}:8000/demo"],capture_output=True); check("went on air",x.returncode==0,x.stderr[-300:])
rec=wait(lambda: [r for r in c.get(f"{S}/shows/{sh['id']}/recordings") if r["end"]],30); check("the recording is there",rec,rec); rec=rec[0]["id"]; R=f"{S}/broadcasts/{rec}"

print("== what was said")
t=c.get(R+"/transcript"); check("nothing yet, and it says what it needs",t["state"]["status"]=="none" and t["able"] and t["transcript"] is None and t["recording"]["host"]=="Marta" and t["precise"] in (0,190085487),t)
c.post(R+"/clips",{"from":0,"to":10}); check("no video without the words",c.status==400,c.status)
if t["fast"]:
    c.post(R+"/transcript",{"precise":False}); check("starts",c.status==200,c.status); t=wait(lambda: (lambda y: y if y["state"]["status"] in("error","ready") else None)(c.get(R+"/transcript")),60); check("a broken download is refused",t["state"]["status"]=="error" and "i18n" not in t["state"]["error"] and "download" in t["state"]["error"],t["state"])
at=time.time(); c.post(R+"/transcript",{"precise":False}); seen=set()
def ready(): x=c.get(R+"/transcript"); seen.add(x["state"]["status"]); return x if x["state"]["status"] in("error","ready") else None
t=wait(ready,300,.2); x=t["transcript"]; check("then it works",x is not None,t["state"]); print("   ",round(time.time()-at),"s",seen)
p=x["phrases"]; said=" ".join(y["text"] for y in p if not y["music"]).lower(); print("   ",[(round(y["from"],1),round(y["to"],1),"MUSIC" if y["music"] else "",y["text"]) for y in p]); check("the words are those",sum(w in said for w in("morning","weather","raining","neighbor","water","messages","garden","swimming pool","cat"))>=7,said); check("the language too",x["language"]=="en",x["language"])
check("in order, with their times",all(a["to"]<=b["from"]+.3 for a,b in zip(p,p[1:])) and all(y["words"] for y in p)); best=x["best"]; b=[(p[m["from"]],p[m["to"]]) for m in best]; check("it suggests moments",best and all(14<=z["to"]-a["from"]<=62 for a,z in b) and not any(y["music"] for m in best for y in p[m["from"]:m["to"]+1]),best)

print("== edited from the words")
e=lambda: c.get(R+"/edit"); full=x["length"]; check("no copy yet",e()["ready"] is False and e()["cuts"]==[] and e()["state"]["status"]=="none",e())
c.put(R+"/edit",{"cuts":[]}); check("nothing to take out",c.status==400,c.status); c.put(R+"/edit",{"cuts":[[0,full]]}); r=wait(lambda: (lambda y: y if y["state"]["status"]=="error" else None)(e()),60); check("nothing would be left: it says so",r["state"]["status"]=="error" and "left" in r["state"]["error"] and not r["ready"],r)
line=next(y for y in p if "neighbor" in y["text"].lower()); after=next(y for y in p if y["from"]>=line["to"]-.01); talk=[y for y in p if not y["music"]]; i=max(range(1,len(talk)),key=lambda j: talk[j]["from"]-talk[j-1]["to"]); song=[talk[i-1]["to"],talk[i]["from"]]
cuts=[[line["words"][0]["from"],after["from"]],song]; gone=sum(b-a for a,b in cuts); c.put(R+"/edit",{"cuts":cuts}); check("it starts",c.status==200,c.status); r=wait(lambda: (lambda y: y if y["ready"] or y["state"]["status"]=="error" else None)(e()),60); check("the copy is there, as long as it should be",r["ready"] and abs(r["length"]-(full-gone))<.6 and len(r["cuts"])==2,(r,full,gone))
cut=c.get(R+"/audio?edited=1"); open("cut.mp3","wb").write(cut); o=c.get(R+"/audio"); check("the recording is whole",len(o)>len(cut)>1000,(len(o),len(cut))); print("   ","song",song,[(y["from"],y["to"],y["music"],y["words"][-1:]) for y in p if y["music"] or y["to"]>song[0]-2 and y["from"]<song[1]+2])

def seconds(f): # how much of the three notes of the song there is in each second
    a=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",f,"-ac","1","-ar","4000","-f","s16le","-"],capture_output=True).stdout); note=lambda x,n: 2*abs(sum(v*cmath.exp(-2j*math.pi*n*i/4000) for i,v in enumerate(x)))/len(x)/32768
    return [min(note(a[i:i+4000],n) for n in(220,277,330)) for i in range(0,len(a)-3999,4000)]
tones=[round(max(-90,20*math.log10(max(1e-5,v))),1) for v in seconds("cut.mp3")]; print("   ",tones); check("the song is gone",sum(v>-26 for v in tones)<=2,tones)
pub=c.post(f"{S}/shows/{sh['id']}/recordings/{rec}"); ep=lambda: next(y for y in c.get(f"{S}/podcasts/{pub['podcast']}/episodes") if y["id"]==pub["episode"]) if True else None
check("the episode is the copy",c.status==200 and abs(ep()["length"]-r["length"])<.6,(c.status,pub))
c.put(R+"/edit",{"cuts":[song]}); r2=wait(lambda: (lambda y: y if y["state"]["status"]=="none" and len(y["cuts"])==1 else None)(e()),60); c.post(R+"/edit/episode"); check("a new copy takes its place in the episode",c.status==200 and abs(ep()["length"]-r2["length"])<.6 and r2["length"]>r["length"],(c.status,ep(),r2))
c.delete(R+"/edit"); check("the copy can go, the recording stays",c.status==200 and not e()["ready"] and len(c.get(R+"/audio"))==len(o)); c.get(R+"/audio?edited=1"); check("no copy, no file",c.status==404,c.status)

print("== the video")
a,z=b[0]; bad=c.post(R+"/clips",{"from":5,"to":500}); check("not too long",c.status==400,bad)
k=[c.post(R+"/clips",{"title":"Rain, again: \"three\" weeks/é","from":a["from"],"to":z["to"],"shape":s}) for s in("tall","wide")]; check("both shapes",all(y["status"]=="waiting" for y in k),k); at=time.time()
c.delete(f"{S}/clips/{k[1]['id']}"); check("not while it is being made",c.status==400,c.status)
m=wait(lambda: (lambda l: l if all(y["status"] in("ready","error") for y in l) else None)(c.get(f"{S}/clips?recording={rec}")),240); check("ready",[y["status"] for y in m]==["ready","ready"],m); print("   ",round(time.time()-at),"s for two, long",round(z["to"]-a["from"]),"s each",[y["size"] for y in m])
for y,size in zip(k,("1080,1920","1920,1080")):
    v=c.get(f"{S}/clips/{y['id']}/video"); open("clip.mp4","wb").write(v); r=json.loads(subprocess.run(["ffprobe","-v","error","-show_streams","-show_format","-of","json","clip.mp4"],capture_output=True).stdout); vs,as_=[next(s for s in r["streams"] if s["codec_type"]==w) for w in("video","audio")]
    check(f"{size}: size, codecs, length",f"{vs['width']},{vs['height']}"==size and vs["codec_name"]=="h264" and vs["pix_fmt"]=="yuv420p" and as_["codec_name"]=="aac" and abs(float(r["format"]["duration"])-(z["to"]-a["from"]+.5))<.4,r["format"])
    e=subprocess.run(["ffmpeg","-i","clip.mp4","-af","loudnorm=print_format=json","-f","null","-"],capture_output=True,text=True).stderr; lufs=float(json.loads(e[e.rindex("{"):e.rindex("}")+1])["input_i"]); check("  as loud as the others there",-16.5<lufs<-12,lufs); check("  it plays before the end of the download",v.index(b"moov")<v.index(b"mdat"))
h=c.req("GET",f"{S}/clips/{k[0]['id']}/video?download=1",headers={"Range":"bytes=0-99"}); check("pieces of it, for the phones",c.status==206 and len(h)==100,(c.status,len(h)))
c.delete(f"{S}/clips/{k[1]['id']}"); check("deleted",c.status==200 and [y["id"] for y in c.get(S+"/clips")]==[k[0]["id"]])
c.delete(R); c.get(f"{S}/clips/{k[0]['id']}/video"); check("without the recording, the video stays",c.status==200,c.status); c.delete(f"{S}/clips/{k[0]['id']}")
c.delete(f"{S}/shows/{sh['id']}"); c.delete(f"{S}/streamers/{dj['id']}"); done()
