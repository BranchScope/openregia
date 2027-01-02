"""The record of everything that goes on air: each sound is where the clock says, also after a restart of the station.
"t132.py before", then a restart of OpenRegia from outside, then "t132.py after": what is missing. "t132.py hour" waits for the next file.
"t132.py off" ends."""
from lib import *
import re, array, math, operator, datetime, zoneinfo
c=admin(); S="/api/stations/demo"; A=S+"/air"; RATE=4000
TZ=zoneinfo.ZoneInfo(c.get(S)["timezone"]); iso=lambda s: datetime.datetime.fromisoformat(s.replace("Z","+00:00")).timestamp()
day=lambda t: datetime.datetime.fromtimestamp(t,TZ).strftime("%Y-%m-%d"); clock=lambda t: datetime.datetime.fromtimestamp(t,TZ).strftime("%H:%M:%S")
air=lambda t=None: c.get(A+"?day="+day(t or time.time()))
def until(f,most,every=.5):
    e=time.time()+most
    while time.time()<e:
        if f(): return True
        time.sleep(every)
    return False
def pcm(data):
    b=subprocess.run(["ffmpeg","-v","error","-i","pipe:0","-vn","-ac","1","-ar",str(RATE),"-f","s16le","-"],input=data,capture_output=True).stdout; a=array.array("h"); a.frombytes(b[:len(b)//2*2]); return a
def place(x,song,near,within=3):
    n=len(x); best=(0,0); ex=math.sqrt(sum(v*v for v in x)) or 1
    for i in range(max(int((near-within)*RATE),0),min(int((near+within)*RATE),len(song)-n)):
        y=song[i:i+n]; k=sum(map(operator.mul,x,y))/(ex*(math.sqrt(sum(map(operator.mul,y,y))) or 1))
        if k>best[1]: best=(i/RATE,k)
    return best
piece=lambda a,b: c.get(f"{A}/piece?day={day(a)}&from={clock(a)}&to={clock(b)}")
def right(name):
    """Takes three seconds of a track that is on now, and looks for them in the track."""
    ok=lambda: (lambda o: o and not o["is_jingle"] and o["media_id"] and o["duration"]-(time.time()-iso(o["started_at"]))>14)(c.get(S+"/overview")["on_air"])
    until(ok,120); o=c.get(S+"/overview")["on_air"]; began=iso(o["started_at"]); time.sleep(max(began+12-time.time(),0)); a=math.ceil(began+6); x=pcm(piece(a,a+3)); song=pcm(c.get(f"{S}/media/{o['media_id']}/audio"))
    at,alike=place(x[:3*RATE],song,a-began); check(name,alike>.7 and abs(at-(a-began))<1.5,(at,a-began,alike)); print(f"    {at-(a-began):+.2f} s from what the history says, alike {alike:.2f}")
gone=lambda since: [(round(iso(h["from"])-since,1),round(iso(h["to"])-iso(h["from"]),1)) for h in air()["holes"] if iso(h["to"])>since]
on=lambda: until(lambda: air()["now"]["state"]=="on",40)
mode=sys.argv[1] if len(sys.argv)>1 else ""
if mode=="before":
    c.put(A,{"on":True,"format":"opus","kbps":48,"days":30}); check("it is recording",on(),air()["now"]); time.sleep(20); print("    ",len(air()["parts"]),"files"); done(); sys.exit()
if mode=="after":
    check("it is recording again",on(),air()["now"]); time.sleep(12); d=air(); p=d["parts"][-2:]; h=iso(p[1]["begins"])-iso(p[0]["ends"]); check("only a moment is missing",-.01<h<float(sys.argv[2]),h); print(f"    missing between the two files: {h:.2f} s. Holes:",gone(iso(p[0]["ends"])-60)); right("after it, the sound is where the clock says"); done(); sys.exit()
if mode=="hour":
    n=len(air()["parts"]); t=(time.time()//3600+1)*3600; print("    waiting",round(t-time.time()),"s"); time.sleep(t-time.time()+20); p=air()["parts"][-2:]; check("another file",len(air()["parts"])==n+1 and iso(p[1]["begins"])==t,p); check("not a sample is missing",abs(iso(p[1]["begins"])-iso(p[0]["ends"]))<1/44100,p)
    x=pcm(piece(t-5,t+5)); check("a piece across the two",abs(len(x)/RATE-10)<.1,len(x)/RATE); e=subprocess.run(["ffmpeg","-hide_banner","-i","pipe:0","-af","silencedetect=n=-60dB:d=0.05","-f","null","-"],input=piece(t-5,t+5),capture_output=True).stderr.decode(); check("without a hole",not re.findall("silence_duration",e),e[-300:]); done(); sys.exit()
if mode=="off": c.put(A,{"on":False}); check("off",until(lambda: not air()["now"]["state"],10)); done(); sys.exit()
try:
    d=air(); check("off at first, with the usual choices",d["now"]["state"]=="" and not d["settings"]["on"] and (d["settings"]["format"],d["settings"]["kbps"],d["settings"]["days"])==("opus",48,30),d); check("it says how much room there is",d["stores"] and d["stores"][0]["free"]>0,d["stores"])
    for b in ({"format":"flac"},{"kbps":320},{"days":0},{"storage_id":999999}): c.put(A,{"on":True,**b}); check(f"refused: {b}",c.status==400,c.status)
    for p in ("","/piece?day=2026-01-01&from=10:00&to=10:01","/moment?day=2026-01-01&at=10:00","/1/sound"): x=C(); x.get(A+p); check("nobody from outside: "+(p.split("?")[0] or "/"),x.status==401,x.status)
    c.put(A,{"on":True}); check("turned on",c.status==200 and on(),air()["now"]); check("a station that is recorded does not sleep","recording" in c.get(S+"/sleep")["awake"],c.get(S+"/sleep")); time.sleep(10)
    right("each sound is where the clock says")
    now=time.time(); c.get(f"{A}/piece?day={day(now-90000)}&from={clock(now-90000)}&to={clock(now-89990)}"); check("nothing was recorded yesterday",c.status==400,c.status)
    r=c.get(f"{A}/piece?day={day(now-90000)}&from=00:00&to=04:00"); check("a piece that is too long",c.status==400 and "hours" in str(r),(c.status,r)); c.get(f"{A}/piece?day=x&from=../..&to=1"); check("a time that is not one",c.status==400,c.status)
    b=piece(now-8,now-2); check("a piece is an MP3 as long as it was asked",c.headers["Content-Type"]=="audio/mpeg" and "attachment" in c.headers["Content-Disposition"] and abs(len(pcm(b))/RATE-6)<.15,(len(pcm(b))/RATE,c.headers))
    m=c.get(f"{A}/moment?day={day(now-5)}&at={clock(now-5)}"); check("where a moment is",abs(iso(m["begins"])+m["offset"]-int(now-5))<.01,(m,now)); b=c.get(f"{A}/{m['id']}/sound",headers={"Range":"bytes=0-999"}); check("one can go anywhere in the file while it is written",c.status==206 and b[:4]==b"OggS" and c.headers["Content-Type"]=="audio/ogg",(c.status,c.headers))
    print("== who can hear it"); r=c.post("/api/roles",{"name":"t132","global":[],"stations":[{"station_id":1,"actions":["profile","reports"]}]}); u=c.post("/api/users",{"email":"t132@example.com","name":"t132","password":"password-t132","role_ids":[r["id"]]}); x=C(); x.post("/api/auth/login",{"email":"t132@example.com","password":"password-t132"}); x.get(A); check("who manages the station, without the permission for it",x.status==403,(x.status,r,u))
    c.put(f"/api/roles/{r['id']}",{"name":"t132","global":[],"stations":[{"station_id":1,"actions":["record"]}]}); y=x.get(A); check("who has only that one",x.status==200 and not y["changes"],(x.status,y)); x.put(A,{"on":False}); check("but they do not change it",x.status==403,x.status); c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{r['id']}")
    print("== the station starts again"); t=time.time(); c.post(S+"/restart"); time.sleep(15); h=gone(t-2); check("the hole is written down",len(h)<=1 and all(x[1]<12 for x in h),h); print("    holes:",h); right("and after it each sound is where the clock says")
    print("== in MP3"); n=len(air()["parts"]); c.put(A,{"format":"mp3","kbps":64}); check("another file begins",until(lambda: len(air()["parts"])>n,30),len(air()["parts"])); p=air()["parts"][-2:]; check("at most a moment is missing between the two",abs(iso(p[1]["begins"])-iso(p[0]["ends"]))<1,p); time.sleep(12); right("in MP3 too")
finally:
    c.put(A,{"on":False,"format":"opus","kbps":48})
check("off",until(lambda: not air()["now"]["state"],10)); d=air(); check("the files are in the storage",until(lambda: air()["now"]["late"]==0,10) and all(p["size"]>0 for p in d["parts"]),d["parts"]); b=c.get(f"{A}/{d['parts'][0]['id']}/sound"); check("and can still be heard",c.status==200 and len(b)==d["parts"][0]["size"],(c.status,len(b)))
done()
