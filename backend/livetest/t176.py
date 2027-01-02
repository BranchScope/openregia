"""t176.py: on this day. What was said, loved and played on the same day of the years before is offered; a moment is cut, with a voice that says when
it was, and goes on air again only when somebody wants it. A guest who said no is not offered, and the files stay out of "all the music"."""
from lib import *
import voices, datetime, threading, http.server, urllib.request, queue, zoneinfo
from voices import VOICE, wait, seconds
c=admin(); sql=Pg(); MODEL={"ggml-base-q5_1.bin":59707625,"ggml-small-q5_1.bin":190085487}
class Files(http.server.BaseHTTPRequestHandler): # the place of the models
    def do_GET(s):
        n=s.path[1:]; p="/updates/"+n # kept from one round to the next
        if not os.path.exists(p) or os.path.getsize(p)!=MODEL[n]: urllib.request.urlretrieve("https://huggingface.co/ggerganov/whisper.cpp/resolve/main/"+n,p)
        s.send_response(200); s.send_header("Content-Length",str(MODEL[n])); s.end_headers()
        with open(p,"rb") as f:
            while b:=f.read(1<<20): s.wfile.write(b)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9109),Files).serve_forever,daemon=True).start()
class Tg(http.server.BaseHTTPRequestHandler):
    news=queue.Queue(); says=[]
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "null"); m=s.path.split("/")[-1]; r=True
        if m=="getMe": r={"id":1,"username":"radio_test_bot"}
        elif m=="getUpdates":
            try: r=[Tg.news.get(timeout=5)]
            except queue.Empty: r=[]
        elif m=="sendMessage": Tg.says.append(b["text"]); r={"message_id":len(Tg.says)}
        b=json.dumps({"ok":True,"result":r}).encode(); s.send_response(200); s.send_header("Content-Type","application/json"); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9103),Tg).serve_forever,daemon=True).start()

for x in c.get("/api/stations"):
    if x["short_name"]=="t176": c.delete(f"/api/stations/{x['id']}?confirm=t176")
st=c.post("/api/stations",{"name":"T176","short_name":"t176"}); I=st["id"]; S=f"/api/stations/{I}"; N=S+"/on-this-day"; voices.start(c,S)
tz=zoneinfo.ZoneInfo(c.get(S)["timezone"]); now=datetime.datetime.now(tz)
def back(y,off=0):
    try: d=now.replace(year=now.year-y)
    except ValueError: d=now.replace(year=now.year-y,day=28)
    return (d+datetime.timedelta(days=off)).replace(hour=10,minute=0,second=0,microsecond=0)
days=lambda **k: c.get(N+("?"+urllib.parse.urlencode(k) if k else ""))["days"]
check("a new station has nothing",days()==[]); c.get(N+"?date=yesterday"); check("not a date",c.status==400,c.status)

print("== a show of a year ago")
st=c.get(S); st["enable_streamers"]=True; st["broadcast"]["record_streams"]=True; c.put(S,st)
m=voices.upload(c,S,"T176 song.mp3",voices.tone(40,353,(("title","Blue sea"),("artist","The Lemons")))); p=c.post(S+"/playlists",{"name":"All","is_enabled":True}); c.post(f"{S}/playlists/{p['id']}/folders",{"path":""})
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start")
wait(lambda: c.get(S+"/overview")["status"]["running"]); c.post(S+"/streamers",{"username":"tester176","password":"secret999","display_name":"Marta","is_active":True})
text="Good morning everybody, and welcome to the breakfast show. Today we talk about the old bridge, because it is one hundred years old. My neighbor says that his grandfather carried the stones with a donkey, and that the donkey was the only one who never complained. What do you think about it? Write to us, and we will read your messages after the next song."
subprocess.run(["espeak-ng","-v","en-us","-s","150","-w","/tmp/v.wav",text],check=True); subprocess.run(["ffmpeg","-v","error","-y","-i","/tmp/v.wav","-af","apad=pad_dur=3","-ar","44100","-b:a","128k","/tmp/v.mp3"],check=True)
x=subprocess.run(["ffmpeg","-v","error","-re","-i","/tmp/v.mp3","-c","copy","-content_type","audio/mpeg","-f","mp3",f"icecast://tester176:secret999@{HOST}:8000/t176"],capture_output=True); check("a live show",x.returncode==0,x.stderr[-300:])
r=wait(lambda: [r for r in c.get(S+"/broadcasts")["rows"] if r["ended_at"] and r["recording_path"]],40); check("is recorded",r,r); R=r[0]["id"]
when=lambda d: sql(f"UPDATE live_sessions SET ended_at='{d.isoformat()}'::timestamptz+(ended_at-started_at), started_at='{d.isoformat()}' WHERE id={R}"); when(back(1))
d=days(); check("it is offered a year later",len(d)==1 and d[0]["years"]==1 and not d[0]["near"] and [x["who"] for x in d[0]["shows"]]==["Marta"] and not d[0]["moments"],d)
c.post(f"{S}/broadcasts/{R}/transcript",{"precise":False}); wait(lambda: days()[0]["moments"],300,2); d=days(); M=next((x for x in d[0]["moments"] if x["kind"]=="talk"),None); check("with its words, its best moments",M and "bridge" in " ".join(x["text"] for x in d[0]["moments"]) and 14<=M["to"]-M["from"]<=62,d)
when(back(1,-2)); d=days(); check("two days away: it says so",len(d)==1 and d[0]["near"] and d[0]["date"]==back(1,-2).date().isoformat(),d); when(back(3)); d=days(); check("three years ago",d[0]["years"]==3,d); when(back(1)); check("another day has nothing",days(date=(now+datetime.timedelta(days=40)).date().isoformat())==[])

print("== a guest who said no")
sql(f"INSERT INTO guest_consents (station_id,created_at,answered_at,name,way,asked,agreed,withdrawn,sessions) VALUES ({I},now(),now(),'Anna','page','[\"replay\"]','[]','{{}}','[{R}]')"); c.put(S+"/consent",{"on":True,"uses":["replay"],"texts":{}}); check("the guests are asked",c.status==200,c.status); d=wait(lambda: (lambda d: d if not d or d[0]["kept"] else None)(days()),10); check("her show is not offered",not any(x["moments"] for x in d or []),d)
sql(f"UPDATE guest_consents SET agreed='[\"replay\"]' WHERE station_id={I}"); d=days(); check("with her yes it is, and with her name",d and any("Anna" in x["guests"] for x in d[0]["moments"]),d)

print("== hearts, first times and the most listeners")
s=sql(f"SELECT song_id FROM media WHERE id={m['id']}")[0][0]; y=back(1); H=sql(f"INSERT INTO heart_lists (station_id,key_hash,created_at,opened_at) VALUES ({I},'t176',now(),now()) RETURNING id")[0][0]
sql(f"INSERT INTO hearts (station_id,list_id,song_id,title,artist,created_at) VALUES ({I},{H},'{s}','Blue sea','The Lemons','{y.isoformat()}')")
sql(f"INSERT INTO song_histories (station_id,started_at,song_id,media_id,title,artist,visible,listeners_start) VALUES ({I},'{y.isoformat()}'::timestamptz+interval '2 hours','{s}',{m['id']},'Blue sea','The Lemons',true,34),({I},'{y.isoformat()}'::timestamptz-interval '60 days','other',null,'Old','One',true,3)")
d=days()[0]; L=next((x for x in d["moments"] if x["kind"]=="loved"),None); check("the track people loved",L and L["hearts"]==1 and L["media_id"]==m["id"],d["moments"]); check("once",sum(x["title"]=="Blue sea" for x in d["moments"])==1); check("the most listeners",d["listeners"]==34 and "Blue sea" in d["peak"],d)
sql(f"DELETE FROM hearts WHERE station_id={I}"); check("on air for the first time",any(x["kind"]=="first" and x["title"]=="Blue sea" for x in days()[0]["moments"])); sql(f"INSERT INTO hearts (station_id,list_id,song_id,title,artist,created_at) VALUES ({I},{H},'{s}','Blue sea','The Lemons','{y.isoformat()}')")

print("== heard and played again")
D=d["date"]; c.put(N+"/morning",{"voice":"nobody"}); check("a voice that is not there",c.status==400,c.status); r=c.put(N+"/morning",{"voice":VOICE}); check("a voice",c.status==200 and r["voice"]==VOICE and not r["is_on"],r)
w=c.get(f"{N}/listen?date={D}&key={M['key']}"); long=seconds(w)[0] if isinstance(w,bytes) else 0; check("as it will go on air, with the voice",c.status==200 and long>M["to"]-M["from"]+2 and (not voices.said or any("A year ago, on T176. With Marta." in x for x in voices.said)),(c.status,long,voices.said[-3:]))
c.get(f"{N}/listen?date={D}&key=r999-1"); check("one that is not there",c.status==404,c.status)
r=c.post(N+"/play",{"date":D,"key":M["key"],"title":"","when":"next"}); check("it wants a name",c.status==400,r); r=c.post(N+"/play",{"date":D,"key":M["key"],"title":"The bridge and the donkey","when":"next"}); check("played again",c.status==200,r); F=r["media_id"]
f=c.get(f"{S}/media/{F}"); check("in a folder of its own",f["path"].startswith("On this day/"+D) and f["artist"]=="Marta",f["path"]); q=c.get(S+"/queue"); check("it is next",json.dumps(q).find("The bridge and the donkey")>0,str(q)[:300]); check("the playlist with all the music leaves it out",[x[0] for x in sql(f"SELECT media_id FROM playlist_media WHERE playlist_id={p['id']}")]==[str(m["id"])])
c.post(S+"/skip"); check("on air",wait(lambda: "donkey" in json.dumps(c.get(S+"/overview")["nowplaying"].get("now")),60,1)); d=days()[0]; x=next(x for x in d["moments"] if x["key"]==M["key"]); check("the page says so",x["aired_at"] and x["media_id"]==F,x)
r=c.post(N+"/play",{"date":D,"key":M["key"],"title":"Again","when":""}); check("the second time it is the same file",r.get("media_id")==F,r)
c.post(N+"/hide",{"date":D,"key":L["key"]}); check("not offered again",c.status==200 and not any(x["key"]==L["key"] for x in days()[0]["moments"]))

print("== the message of the morning")
TOKEN="12345:"+"a"*35; c.put("/api/system/telegram",{"token":TOKEN}); code=c.post("/api/me/telegram")["url"].split("start=")[1]
Tg.news.put({"update_id":int(time.time()),"message":{"message_id":1,"text":"/start "+code,"from":{"id":77,"first_name":"Ann","language_code":"en"},"chat":{"id":77,"type":"private"}}}); wait(lambda: Tg.says,20)
t=now.hour*100+now.minute; r=c.put(N+"/morning",{"is_on":True,"time":t}); check("turned on",r["is_on"],r); sql(f"UPDATE past_mornings SET last='' WHERE station_id={I}"); g=wait(lambda: next((x for x in Tg.says if "On this day" in x),None),75,1); check("what was on air a year ago",g and "Marta" in g and "/on-this-day" in g,Tg.says[-3:]); n=len(Tg.says); time.sleep(65); check("once a day",not any("On this day" in x for x in Tg.says[n:]))

print("== who can")
x=C(); x.get(N); check("who is not signed in",x.status==401,x.status); c.delete(f"/api/stations/{I}?confirm=t176&files=1"); check("it goes with the station",sql(f"SELECT (SELECT count(*) FROM past_marks WHERE station_id={I})+(SELECT count(*) FROM past_mornings WHERE station_id={I})")[0][0]=="0"); done()
