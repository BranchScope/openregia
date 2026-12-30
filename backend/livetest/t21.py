"""Scrolling lyrics in the live video: from the track or from LRCLIB (here a fake one), in time with the music, off by default."""
from lib import *
import re, uuid, threading, http.server
c=admin(); S="/api/stations/demo"; asked=[]; KNOWN="Known song "+uuid.uuid4().hex[:6] # never asked before
LRC="[00:05.00]MMMM MMMM MMMM\n[00:20.00]WWWW WWWW WWWW\n[00:35.00]MMMM MMMM MMMM"
class Fake(http.server.BaseHTTPRequestHandler):
    def do_GET(s):
        q=dict(urllib.parse.parse_qsl(urllib.parse.urlparse(s.path).query)); asked.append(q)
        r=[{"duration":90,"syncedLyrics":"[00:01.00]wrong\n[00:02.00]version"},{"duration":60.4,"syncedLyrics":LRC},{"duration":60,"syncedLyrics":None}] if q.get("track_name")==KNOWN else []
        b=json.dumps(r).encode(); s.send_response(200); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",9099),Fake).serve_forever,daemon=True).start()
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def song(title,artist="Chirpers"): # a sound that never repeats, silent from second 19 to 20: the second line starts right there
    f="/tmp/"+title.replace(" ","_")[:20].replace("(","")+".mp3"
    subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","aevalsrc=0.4*sin(2*PI*(200*t+12*t*t))*(1-between(t\\,19\\,20)):d=60:s=44100","-metadata","title="+title,"-metadata","artist="+artist,"-q:a","4",f],check=True)
    b=open(f,"rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f[5:],"dir":""}),raw=b)
    return wait(lambda: next((m for m in (c.get(S+"/media?q="+title.split(" (")[0]) or {}).get("files",[]) if m["title"]==title),None),40)
now=lambda: (c.get("/api/public/demo/nowplaying").get("now") or {}).get("title")
def play(m):
    c.post(f"{S}/media/{m['id']}/queue?when=now"); return wait(lambda: now()==m["title"],30)
def words(): # with the lyrics the cover gets smaller and leaves plain color next to it, and the right side fills up
    open("/tmp/l.jpg","wb").write(c.get(S+"/video/preview?shape=horizontal"))
    def busy(area):
        r=subprocess.run(["ffmpeg","-v","error","-i","/tmp/l.jpg","-vf",f"crop={area},format=gray","-f","rawvideo","-"],capture_output=True).stdout
        m=sorted(r)[len(r)//2]; return sum(abs(x-m)>20 for x in r)/max(1,len(r))
    global beside; beside=busy("640:250:520:170")
    return busy("150:150:285:140")<0.02 and busy("640:420:520:130")>0.03
a,b_,d=song(KNOWN+" (Remastered 2011)"),song("Unknown song"),song("Own words"); check("three tracks",a and b_ and d,[a,b_,d])

print("== off by default")
i=c.get(S+"/video")["settings"]; check("off",not i.get("lyrics") and not i.get("lyrics_online"),i)
check("playing",play(a),now()); time.sleep(3); check("the usual picture",not words()); check("nothing asked outside",not asked,asked)
for t in ("東京の夜","中国歌曲","노래"): check("letters of "+t,play(song(t,t)) and wait(lambda: (words(),beside>0.02)[1],8),beside)
play(a)

print("== from the archive")
c.put(S+"/video",{"lyrics":True}); check("turned on",c.status==200,c.status); words(); time.sleep(2); check("still nothing asked: that is another choice",not asked,asked)
c.put(S+"/video",{"lyrics_online":True,"page":True,"page_server":True,"page_quality":"360"}); check("with the archive",c.status==200,c.status)
check("found, without what is in brackets",wait(lambda: any(q.get("track_name")==KNOWN for q in asked),20),asked); check("only artist and title leave the server",all(set(q)=={"artist_name","track_name"} for q in asked),asked)
check("they are in the picture",wait(words,15))
play(b_); wait(lambda: any(q.get("track_name")=="Unknown song" for q in asked),20); time.sleep(2); check("a track nobody wrote: the usual picture",not words())
c.put(f"{S}/media/{d['id']}",{**d,"lyrics":LRC}); check("own lyrics saved",c.status==200,c.status)

print("== in time with the music")
check("the page streams",wait(lambda: b".ts" in (C().req("GET","/hls/demo/video.m3u8") or b"") or b".m3u8" in (C().req("GET","/hls/demo/video.m3u8") or b""),40)); play(a)
check("it does not ask twice",sum(q.get("track_name")==KNOWN for q in asked)==1,asked)
subprocess.run(["ffmpeg","-v","error","-y","-t","40","-i",f"http://{HOST}:8080/hls/demo/video.m3u8","-c","copy","/tmp/ly.ts"],timeout=120)
e=subprocess.run(["ffmpeg","-hide_banner","-i","/tmp/ly.ts","-af","silencedetect=n=-45dB:d=0.7","-vn","-f","null","-"],capture_output=True,text=True).stderr
ends=[float(x) for x in re.findall(r"silence_end: ([\d.]+)",e)]; check("the pause in the music can be heard",ends,e[-300:])
raw=subprocess.run(["ffmpeg","-v","error","-i","/tmp/ly.ts","-an","-vf","fps=30,crop=320:200:260:70,scale=80:50,format=gray","-f","rawvideo","-"],capture_output=True).stdout
fr=[raw[k:k+4000] for k in range(0,len(raw)-3999,4000)]; mv=[sum(abs(x-y) for x,y in zip(p,q)) for p,q in zip(fr,fr[1:])]
if ends:
    k=int(ends[-1]*30); near=[(j/30-ends[-1]) for j,v in enumerate(mv) if abs(j-k)<120 and v>1500]
    check("the lines move when the music says so",near and -0.15<near[0]<0.35 and near[-1]<0.9,near[:3]+near[-2:])
    print("     first movement %.2f s after the note, last %.2f s"%(near[0],near[-1]) if near else "")
play(d); check("the ones written in the track win",wait(words,15)); check("without asking anyone",not any(q.get("track_name")=="Own words" for q in asked),asked)
c.put(S+"/video",{"lyrics":False,"lyrics_online":False,"page":False}); time.sleep(1); check("off again",not words()); done()
