"""t139.py: playlists, times, jingles and cue points of Mixxx, RadioBOSS and SAM Broadcaster. First what was found, then the yes, and one undo takes it all back. The files are made here: SQLite makes the one of Mixxx, the others follow what is known of their format."""
from lib import *
import sqlite3, uuid
c=admin(); S="/api/stations/demo"; RUN=str(int(time.time()))[-5:]
def send(files,who=None,to=S):
    b="x"+uuid.uuid4().hex; raw=b"".join(f'--{b}\r\nContent-Disposition: form-data; name="file"; filename="{n}"\r\nContent-Type: application/octet-stream\r\n\r\n'.encode()+d+b"\r\n" for n,d in files)+f"--{b}--\r\n".encode()
    return (who or c).req("POST",to+"/elsewhere",raw=raw,headers={"Content-Type":"multipart/form-data; boundary="+b})
last=[None]
def bring(r,lists=None,who=None,to=S,**k): x=(who or c).post(to+"/elsewhere/bring",{"token":r["token"],"lists":list(range(len(r["lists"]))) if lists is None else lists,**k}); last[0]=c.headers.get("X-Change") or last[0]; return x
def undo(): return c.post(f"/api/changes/{last[0]}/undo",{"force":False})
def lists(): return [p for p in c.get(S+"/playlists") if "T139" in p["name"]]
def songs(p): return [x["path"] for x in (lambda r: next(v for v in r.values() if isinstance(v,list)) if isinstance(r,dict) else r)(c.get(f"{S}/playlists/{p['id']}/songs?limit=100")) for x in [x.get("media") or x]]
for p in lists(): c.delete(f"{S}/playlists/{p['id']}")
music=sorted(c.get(S+"/media?q=a&limit=50")["files"],key=lambda m: m["id"])[:5]; A,B,D,E,F=music; was={m["id"]:{k:m[k] for k in ("cue_in","cue_out","start_next","vocals")} for m in music}
for m in music: c.put(f"{S}/media/{m['id']}",{k:None for k in was[m["id"]]})
far=lambda m,root="D:/Radio/": root+m["path"]

# Mixxx
def mixxx(tracks,name="/tmp/mixxxdb.sqlite",extra=0):
    if os.path.exists(name): os.remove(name)
    d=sqlite3.connect(name); x=d.execute
    x("CREATE TABLE library (id INTEGER primary key AUTOINCREMENT, artist varchar(64), title varchar(64), location integer, duration float, samplerate integer, mixxx_deleted integer, beats BLOB)"); x("CREATE TABLE track_locations (id INTEGER PRIMARY KEY AUTOINCREMENT, location varchar(512) UNIQUE, fs_deleted INTEGER)")
    x("CREATE TABLE Playlists (id INTEGER primary key, name varchar(48), position INTEGER, hidden INTEGER DEFAULT 0 NOT NULL)"); x("CREATE TABLE PlaylistTracks (id INTEGER primary key, playlist_id INTEGER, track_id INTEGER, position INTEGER)")
    x("CREATE TABLE crates (id INTEGER PRIMARY KEY AUTOINCREMENT, name varchar(48) UNIQUE NOT NULL, autodj_source INTEGER NOT NULL DEFAULT 0)"); x("CREATE TABLE crate_tracks (crate_id INTEGER NOT NULL, track_id INTEGER NOT NULL)"); x("CREATE TABLE cues (id INTEGER PRIMARY KEY, track_id INTEGER, type INTEGER, position INTEGER, length INTEGER)")
    for i,(p,a,t,l) in enumerate(tracks,1): x("INSERT INTO track_locations VALUES (?,?,0)",(i,p)); x("INSERT INTO library (id,artist,title,location,duration,samplerate,mixxx_deleted,beats) VALUES (?,?,?,?,?,44100,0,?)",(i,a,t,i,l,b"\0"*3000))
    for i in range(extra): x("INSERT INTO track_locations (location) VALUES (?)",(f"D:/Radio/more/{i%300}/Track {i}.mp3",)); x("INSERT INTO library (artist,title,location,duration,samplerate,beats) VALUES ('Many',?,?,200,44100,?)",(f"Track {i}",len(tracks)+i+1,b"\0"*800)); x("INSERT INTO crate_tracks VALUES (1,?)",(len(tracks)+i+1,))
    x("INSERT INTO Playlists (id,name,hidden) VALUES (1,'T139 Evening',0),(2,'T139 history',2)"); x("INSERT INTO crates (id,name,autodj_source) VALUES (1,'T139 Rotation',1),(2,'T139 Nothing here',0)")
    for p,t in enumerate((3,1,2)): x("INSERT INTO PlaylistTracks (playlist_id,track_id,position) VALUES (1,?,?)",(t,p+1))
    for t in range(1,7): x("INSERT INTO crate_tracks VALUES (1,?)",(t,))
    x("INSERT INTO crate_tracks VALUES (2,6)"); q=lambda t,k,a,l=0: x("INSERT INTO cues (track_id,type,position,length) VALUES (?,?,?,?)",(t,k,int(a*88200),int(l*88200)))
    q(1,6,1.5); q(1,7,A["length"]-8,6); q(2,8,.5,B["length"]-2); q(3,6,2); q(4,6,1); d.commit(); d.close(); return open(name,"rb").read()
one=[(far(A),A["artist"],A["title"],A["length"]),("E:/moved/other name.mp3",B["artist"],B["title"],B["length"]),(far(D),"","",D["length"]+30),(far(E),E["artist"],E["title"],E["length"]),(far(F),"","",F["length"]),("D:/Radio/gone/Nobody.mp3","Nobody","Nothing",100)]
m=mixxx(one); c.put(f"{S}/media/{E['id']}",{"cue_in":3.25}); n=len(c.get(S+"/playlists"))
r=send([("mixxxdb.sqlite",m)]); check("Mixxx: what was found",c.status==200 and r["program"]=="Mixxx" and (r["tracks"],r["here"])==(6,5) and r["missing"]==["D:/Radio/gone/Nobody.mp3"],r)
L={l["name"]:l for l in r["lists"]}; check("   its playlists and its crates, with how many tracks are here",set(L)=={"T139 Evening","T139 Rotation","T139 Nothing here"} and L["T139 Rotation"]["on"] and (L["T139 Rotation"]["here"],L["T139 Rotation"]["tracks"])==(5,6) and L["T139 Nothing here"]["here"]==0,L)
check("   nothing has changed yet",len(c.get(S+"/playlists"))==n and c.get(f"{S}/media/{A['id']}")["cue_in"] is None)
b=bring(r,points=True,on=False); P={p["name"]:p for p in lists()}; check("brought in",c.status==200 and b=={"playlists":2,"points":2} and set(P)=={"T139 Evening","T139 Rotation"},(b,list(P)))
check("   turned off, and in their order",not any(p["is_enabled"] for p in P.values()) and P["T139 Evening"]["order"]=="sequential" and songs(P["T139 Evening"])==[D["path"],A["path"],B["path"]],songs(P["T139 Evening"]))
a=c.get(f"{S}/media/{A['id']}"); check("   the cue points",a["cue_in"]==1.5 and abs(a["start_next"]-(A["length"]-8))<.02 and abs(a["cue_out"]-(A["length"]-2))<.02,{k:a[k] for k in was[A["id"]]})
check("   not on another version of the track, nor where somebody had put some",c.get(f"{S}/media/{D['id']}")["cue_in"] is None and c.get(f"{S}/media/{E['id']}")["cue_in"]==3.25)
bring(r); check("   the same yes is good once",c.status==400,c.status)
u=undo(); check("one undo takes it all back",lists()==[] and c.get(f"{S}/media/{A['id']}")["cue_in"] is None,(c.status,[p["name"] for p in lists()]))
r=send([("mixxxdb.sqlite",m)]); b=bring(r,lists=[next(i for i,l in enumerate(r["lists"]) if l["on"])],points=True,replace=True,on=True); check("those that were on, on; and the points also over the others",b=={"playlists":1,"points":3} and lists()[0]["is_enabled"] and c.get(f"{S}/media/{E['id']}")["cue_in"]==1,b)
r=send([("mixxxdb.sqlite",m)]); check("   the second time it says there is one already",[l["taken"] for l in r["lists"] if l["name"]=="T139 Rotation"]==[True]); undo(); [c.delete(f"{S}/playlists/{p['id']}") for p in lists()]
t=time.time(); big=mixxx(one,"/tmp/big.sqlite",60000); t=time.time(); r=send([("mixxxdb.sqlite",big)]); t=time.time()-t; check(f"60,000 tracks in {len(big)>>20} MB: {t:.1f} s",r.get("tracks")==60006 and t<30,(str(r)[:200],t))

# RadioBOSS
ev=lambda *l: "[Event]\r\n"+"\r\n".join(l)+"\r\n"
W=lambda m: "D:\\Radio\\"+m["path"].replace("/","\\"); m3u=f"\ufeff#EXTM3U\r\n#EXTINF:{A['length']:.0f},{A['artist']} - {A['title']}\r\n{W(A)}\r\n#EXTINF:-1,{B['artist']} - {B['title']}\r\nX:\\elsewhere\\b.mp3\r\n".encode()
sdl="".join((ev("TaskName=Evening","FileName=C:\\Lists\\T139 Night.m3u8","EnabledEvent=1","DateTime=2026-05-01 20:30:00","UseDaysOfWeek=1","Days=0111110","TimeType=0","Immediately=1"),ev("TaskName=T139 News","FileName="+W(D),"EnabledEvent=1","UseDaysOfWeek=1","Days=1111111","TimeType=1","Hours=000000111111000000000000","Minutes=0,30"),
    ev("TaskName=Lower","FileName=setvol 50","EnabledEvent=1","DateTime=2026-05-01 20:30:00","UseDaysOfWeek=1","Days=1111111"),ev("TaskName=x","FileName=C:\\Lists\\T139 Lost.m3u8","EnabledEvent=1","DateTime=2026-05-01 20:30:00","UseDaysOfWeek=1","Days=1111111"))).encode()
r=send([("Main.sdl",sdl),("T139 Night.m3u8",m3u)]); notes=" ".join(r.get("notes",[])); check("RadioBOSS: times and playlists together",r.get("program")=="RadioBOSS" and [l["name"] for l in r["lists"]]==["T139 Night","T139 News :00","T139 News :30"] and "Lower" in notes and "T139 Lost.m3u8" in notes,r)
bring(r,on=True); P={p["name"]:p for p in lists()}; p=P.get("T139 Night",{}); s=(p.get("schedule") or [{}])[0]; q=P.get("T139 News :30",{}); check("   the evening, once, from its time, on its days",p.get("interrupt") and p["is_enabled"] and (s["start_time"],s["loop_once"],s["days"])==(2030,True,[1,2,3,4,5]) and s["end_time"]>2030,p)
check("   the news, at their minute, in their hours",q.get("type")=="per_hour" and q["per_hour_minute"]==30 and (q["schedule"][0]["start_time"],q["schedule"][0]["end_time"])==(600,1200),q); check("   found by artist and title too",songs(p)==[A["path"],B["path"]],songs(p)); undo(); check("   and back",lists()==[])

# SAM Broadcaster
esc=lambda s: s.replace("\\","\\\\").replace("'","\\'")
sql=("CREATE TABLE `songlist` (\n `ID` int,\n `filename` varchar(255),\n `songtype` char(1),\n `duration` int,\n `artist` varchar(255),\n `title` varchar(255),\n `xfade` varchar(50)\n);\nINSERT INTO `songlist` VALUES "+",".join(f"({i},'{esc(W(m))}','{k}',{int(m['length']*1000)},'{esc(m['artist'])}','{esc(m['title'])}','{x}')" for i,(m,k,x) in enumerate(((A,"S","&i=9000&o=20000"),(B,"J",""),(D,"S",f"&x={int(D['length']*1000)-3000}&xf=1")),1))+";\nINSERT INTO `category` (`ID`,`name`,`parentID`) VALUES (1,'T139 Music',0),(2,'T139 Night',1),(3,'T139 Spots',0);\nINSERT INTO `categorylist` (`songID`,`categoryID`,`sortID`) VALUES (3,2,1),(1,2,2),(2,3,1);\n").encode()
r=send([("samdb.sql",sql)]); check("SAM Broadcaster: its categories",r.get("program")=="SAM Broadcaster" and [(l["name"],l["jingles"],l["here"]) for l in r["lists"]]==[("T139 Music › T139 Night",False,2),("T139 Spots",True,1)],r)
b=bring(r,points=True); P={p["name"]:p for p in lists()}; check("   the jingles are jingles",P["T139 Spots"]["is_jingle"] and P["T139 Spots"]["type"]=="per_songs",P.get("T139 Spots")); a=c.get(f"{S}/media/{A['id']}"); d=c.get(f"{S}/media/{D['id']}"); check("   where the singing starts, and where the next one comes in",a["vocals"]==9 and abs(d["start_next"]-(D["length"]-3))<.02,(a["vocals"],d["start_next"])); undo()

# what goes wrong
for name,body in {"SAMDB.fdb":b"\x01\x00\x30\x39"+b"\0"*900,"photo.png":b"\x89PNG\r\n","cut.sqlite":m[:20000],"empty.m3u8":b"","samdb.sql":b"INSERT INTO `songlist` VALUES (1,'never ends","../../etc/x.m3u8":b""}.items():
    r=send([(name,body)]); check(f"  {name}: refused, and it says what to do",c.status==400 and len(r["error"])>20 and "root:" not in json.dumps(r),(c.status,r))
r=send([("x.xml",b"<?xml version='1.0'?><!DOCTYPE a [<!ENTITY e SYSTEM 'file:///etc/passwd'>]><songlist><filename>&e;</filename></songlist>")]); check("  an XML that asks for a file of the server does not get it","root:" not in json.dumps(r),r)
c.post(S+"/elsewhere",{}); check("  no file, no answer",c.status==400)
g=C(); send([("mixxxdb.sqlite",m)],who=g); check("who did not sign in gets nothing",g.status==401,g.status)
r=send([("mixxxdb.sqlite",m)]); o=next((x for x in c.get("/api/stations") if x["short_name"]!="demo"),None)
if o: bring(r,to=f"/api/stations/{o['id']}"); check("the yes of a station is not good for another",c.status==400,c.status)
for m in music: c.put(f"{S}/media/{m['id']}",was[m["id"]])
for p in lists(): c.delete(f"{S}/playlists/{p['id']}")
done()
