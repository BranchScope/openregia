"""Music from outside: a server with the OpenSubsonic interface (made up here), the songs that go in the library, and a computer
at home that takes the songs of YouTube Music in the place of the server. Nothing leaves this network."""
from lib import *
import hashlib, http.server, threading, urllib.parse as U
c=admin(); S="/api/stations/demo"; F=S+"/find"; ME="openregia-ci-tool"; PORT=9158; KEY="find-zebra-90"
def wait(f,t=40,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
def mk(p,*a): subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=frequency=500:sample_rate=48000:duration=14",*a,p],check=True); return open(p,"rb").read()
FLAC=mk("/tmp/a.flac","-metadata","title=Blue Harbor","-metadata","artist=Lina Rossi; The Quays","-metadata","album=Night Boats"); PLAIN=mk("/tmp/c.flac"); WEBM=mk("/tmp/b.webm","-c:a","libopus","-b:a","128k")
PNG=subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=red:s=300x300","-frames:v","1","-f","image2pipe","-c:v","png","-"],capture_output=True,check=True).stdout
# In the place of yt-dlp (see FIND_PROGRAM_URL in ci.sh): it makes a sound, or complains the way the real one does.
PROGRAM=rb"""#!/bin/sh
while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; last=$1; shift; done
case "$last" in
  *refusedxxxx) echo "ERROR: [youtube] x: Sign in to confirm you're not a bot" >&2; exit 1;;
  *gonexxxxxxx) echo "ERROR: [youtube] x: Video unavailable" >&2; exit 1;;
  *knowsxxxxxx) echo "ERROR: knows $(env | cut -d= -f1 | sort | xargs)" >&2; exit 1;;
esac
ffmpeg -v error -f lavfi -i sine=600:d=15 -c:a libopus -b:a 128k -f webm "$(echo "$out" | sed 's/%(ext)s/webm/')"
"""
songs=[{"id":"s1","title":"Blue Harbor","artist":"Lina Rossi","album":"Night Boats","duration":14,"suffix":"flac","bitRate":800},{"id":"s2","title":"Blue Harbor (Live)","artist":"Lina Rossi","album":"On Stage","duration":61,"suffix":"mp3","bitRate":320},{"id":"gone","title":"Lost Song","artist":"Nobody","album":"","duration":30,"suffix":"mp3","bitRate":128}]+[{"id":f"n{i}","title":f"Number {i}","artist":"Counting","album":"","duration":14,"suffix":"flac","bitRate":800} for i in range(47)]
class H(http.server.BaseHTTPRequestHandler):
    seen=[]
    def log_message(s,*a): pass
    def out(s,b,kind,code=200): s.send_response(code); s.send_header("Content-Type",kind); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def do_GET(s):
        u=U.urlparse(s.path); q={k:v[0] for k,v in U.parse_qs(u.query).items()}; H.seen.append(s.path)
        if u.path=="/cover.png": return s.out(PNG,"image/png")
        if u.path=="/SHA2-256SUMS": return s.out((hashlib.sha256(PROGRAM).hexdigest()+"  yt-dlp_linux\n").encode(),"text/plain")
        if u.path=="/yt-dlp_linux": return s.out(PROGRAM,"application/octet-stream")
        ok=q.get("u")=="dj" and q.get("t")==hashlib.md5((KEY+q.get("s","")).encode()).hexdigest()
        r={"subsonic-response":{"status":"ok","version":"1.16.1"} if ok else {"status":"failed","error":{"code":40,"message":"Wrong username or password"}}}
        if ok and u.path.endswith("search3.view"): w=q["query"].lower().split(); r["subsonic-response"]["searchResult3"]={"song":[x for x in songs if all(y in (x["title"]+" "+x["artist"]).lower() for y in w)][int(q.get("songOffset",0)):][:int(q["songCount"])]}
        if ok and u.path.endswith("download.view"):
            if q["id"]=="n40": time.sleep(25)
            return s.out(FLAC if q["id"]=="s1" else PLAIN,"audio/flac") if q["id"][0] in "sn" else s.out(b"no","text/plain",404)
        s.out(json.dumps(r).encode(),"application/json")
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",PORT),H).serve_forever,daemon=True).start()
for x in c.get("/api/music-sources"): c.delete(f"/api/music-sources/{x['id']}")
c.delete(F+"?all=1"); state=lambda: c.get(F); song=lambda t: next((x for x in state()["songs"] if x["title"]==t),{})

print("== nothing until somebody turns it on")
r=state(); check("no source, no songs",r["sources"]==[] and r["songs"]==[],r); c.get(F+"/songs?q=blue&source=1"); check("no search",c.status==404,c.status)
r=c.get(F+"/link?url=http://127.0.0.1:8080/api/status"); check("only links to songs",c.status==400,(c.status,r)); r=c.get(F+"/link?url=https://open.spotify.com.example.org/track/3h5T5JypYU7huFiVYhv1dr"); check("only on Spotify",c.status==400,(c.status,r))

print("== a server written by hand")
A=f"http://{ME}:{PORT}"; r=c.post("/api/music-sources",{"kind":"subsonic","address":A,"user":"dj","password":"wrong"}); check("added",c.status==201 and r["password"]=="",r); src=r["id"]
r=c.post(f"/api/music-sources/{src}/try"); check("a wrong password is told",c.status==400 and "Wrong username" in str(r),r); check("the password never travels",not any("wrong" in x for x in H.seen),H.seen)
c.put(f"/api/music-sources/{src}",{"password":KEY}); r=c.post(f"/api/music-sources/{src}/try"); check("then it answers",c.status==200,r)
c.put(f"/api/music-sources/{src}",{"address":"http://somewhere.example.org"}); check("a new address wants the password again",c.status==400,c.status)
r=c.post("/api/music-sources",{"kind":"subsonic","address":"http://127.0.0.1:6010","user":"x","password":"x"}); check("not the inside of the server",c.status==400,r)
d=C(); d.get(F); check("whoever is not signed in sees nothing",d.status==401,d.status)

print("== looking for songs")
l=c.get(f"{F}/songs?q=blue harbor&source={src}")["songs"]; check("found",[x["id"] for x in l]==["s1","s2"] and l[0]["kind"]=="FLAC" and l[0]["media_id"]==0,l)
want=[{"title":"Blue Harbor - Remastered","artists":["Lina Rossi"],"seconds":14},{"title":"Blue Harbor","artists":["Somebody Else"],"seconds":200},{"title":"Never Made","artists":["Lina Rossi"],"seconds":100}]
m=c.post(F+"/match",{"source":src,"songs":want}); check("the right one, for sure",m[0]["sure"] and m[0]["found"][0]["id"]=="s1",m[0]); check("a doubt is said",not m[1]["sure"],m[1]); check("and what is missing too",m[2]["found"]==[] and not m[2]["sure"],m[2])

r=c.get(f"{F}/songs?q=counting&source={src}"); ids=[x["id"] for x in r["songs"]]; pages=1
while r["next"] and pages<9: r=c.get(f"{F}/songs?q=counting&source={src}&page={U.quote(r['next'])}"); ids+=[x["id"] for x in r["songs"]]; pages+=1
check("a page at a time, up to the last song",pages==3 and ids==[f"n{i}" for i in range(47)],(pages,ids)); r=c.get(f"{F}/songs?q=counting&source={src}&page=../-5"); check("a strange page is the first one",[x["id"] for x in r["songs"]][:1]==["n0"],r)

print("== changing one's mind")
N=lambda i: {"id":f"n{i}","title":f"Number {i}","artists":["Counting"],"seconds":14}
c.post(F,{"source":src,"folder":"New","songs":[N(40),N(41)]}); check("the slow one is arriving",wait(lambda: song("Number 40").get("status")=="taking",10),state()["songs"]); at=time.time(); i=song("Number 40")["id"]
c.delete(f"{F}/{i}"); check("it goes off the list at once",song("Number 40")=={} and c.status==200,state()["songs"]); wait(lambda: song("Number 41").get("status")=="ready",15); check("and the next one does not wait for it",song("Number 41").get("status")=="ready" and time.time()-at<12,(time.time()-at,state()["songs"]))
c.post(F,{"source":src,"folder":"New","songs":[N(40),N(42),N(43)]}); wait(lambda: song("Number 40").get("status")=="taking",10); c.delete(F+"?all=1"); r=state(); check("stop and clear leaves nothing",r["songs"]==[] and r["left"]==0,r)
c.post(F,{"source":src,"folder":"New","songs":[N(44)]}); check("then it starts again",wait(lambda: song("Number 44").get("status")=="ready",15),state()["songs"]); time.sleep(3)
r=[x["path"] for x in c.get(S+"/media?folder=New&limit=200")["files"]]; check("what was stopped never arrives",not any(f"Number {i}" in " ".join(r) for i in (40,42,43)),r); c.delete(F+"/0"); check("no number, no song",c.status==404,c.status)
p=c.post(S+"/playlists",{"name":"Twice"}); c.post(F,{"source":src,"folder":"Again","playlist_id":p["id"],"songs":[N(44)]}); wait(lambda: state()["left"]==0,15)
r=c.get(f"{S}/media?playlist={p['id']}")["files"]; check("a song of the library goes in the playlist without a second copy",len(r)==1 and r[0]["path"].startswith("New/"),r); c.delete(F+"?all=1")
c.post(F,{"source":src,"folder":"Again","songs":[N(41)]}); wait(lambda: state()["left"]==0,15); r=song("Number 41"); check("also when the list was cleared",r.get("status")=="ready" and c.get(f"{S}/media/{r.get('media_id') or 0}").get("path","").startswith("New/"),r); c.delete(f"{S}/playlists/{p['id']}"); c.delete(F+"?all=1")

print("== into the library")
p=c.post(S+"/playlists",{"name":"From outside"}); check("a playlist",c.status==201,p)
r=c.post(F,{"source":src,"folder":"New/Found","playlist_id":p["id"],"songs":[{**l[0],"cover":A+"/cover.png"},{"id":"gone","title":"Lost Song","artists":["Nobody"]}]}); check("two songs in line",c.status==200 and r["added"]==2,r)
wait(lambda: state()["left"]==0); x=song("Blue Harbor"); check("arrived",x.get("status")=="ready" and x.get("media_id"),x); y=song("Lost Song"); check("the other one says why not",y.get("status")=="error" and y.get("error"),y)
b=c.get(S+"/media/"+str(x.get("media_id") or 0)); check("in the folder, as it was",b.get("path")=="New/Found/Lina Rossi - Blue Harbor.flac" and b.get("size",0)>=len(FLAC)*.9,b); check("with its artists and its album",b.get("artists")==["Lina Rossi","The Quays"] and b.get("album")=="Night Boats",b); check("and its cover",b.get("art_updated_at",0)>0,b)
r=c.get(f"{S}/media?playlist={p['id']}"); check("and in the playlist",len(r["files"])==1,r)
l=c.get(f"{F}/songs?q=blue harbor&source={src}")["songs"]; check("now the search says that it is there",l[0]["media_id"]==x["media_id"] and l[1]["media_id"]==0,[z["media_id"] for z in l])
c.post(F+"/again"); wait(lambda: state()["left"]==0); check("trying again",song("Lost Song").get("status")=="error")

print("== a computer at home")
r=c.post("/api/music-sources",{"kind":"youtube","away":True}); check("YouTube Music, taken elsewhere",c.status==201 and len(r["password"])>20,r); yt=r["id"]; code=r["password"]
c.post("/api/music-sources",{"kind":"youtube"}); check("only one of these",c.status==400,c.status)
h=C(); W="/api/find/work"; auth={"X-Code":code}; h.req("GET",W); check("without the code, nothing",h.status==401,h.status); h.req("GET",W,headers={"X-Code":code[:-1]+"x"}); check("nor with a wrong one",h.status==401,h.status)
h.req("GET",W+"?wait=1",headers=auth); check("no work now",h.status==204,h.status); h.req("GET","/api/stations",headers=auth); check("the code opens nothing else",h.status==401,h.status)
got=[]; t=threading.Thread(target=lambda: got.append((h.req("GET",W+"?wait=20",headers=auth),time.time()))); t.start(); time.sleep(2); at=time.time()
c.post(F,{"source":yt,"folder":"Home","mp3":True,"songs":[{"id":"abcdefghijk","title":"Paper Moons","artists":["The Quays","Ada"],"album":"Tides","seconds":14,"cover":A+"/cover.png"}]}); t.join(25); w=got[0][0] if got else {}
check("who waits hears about it at once",got and w.get("ref")=="abcdefghijk" and got[0][1]-at<2,got); check("somebody is on it",song("Paper Moons").get("status")=="taking",song("Paper Moons"))
h.req("POST",f"{W}/{w.get('id')}?ext=.exe",raw=b"MZ",headers=auth); check("only sound",h.status==400,h.status); h.req("POST",f"{W}/{w.get('id')}?ext=/../../nowhere/x.webm",raw=WEBM,headers=auth); check("sent, and it cannot choose where it goes",h.status==200,h.status)
x=song("Paper Moons"); b=c.get(S+"/media/"+str(x.get("media_id") or 0)); check("in the library, as the MP3 that was asked",x.get("status")=="ready" and b.get("path")=="Home/The Quays - Paper Moons.mp3" and b.get("title")=="Paper Moons" and b.get("artists")==["The Quays","Ada"] and b.get("album")=="Tides",(x,b)); check("at 320 kbit/s",b.get("size",0)>14*320*125*.9,b.get("size"))
h.req("POST",f"{W}/{w.get('id')}?ext=.webm",raw=WEBM,headers=auth); check("not twice",h.status==404,h.status)
c.post(F,{"source":yt,"songs":[{"id":"abcdefghij"+str(i),"title":f"Song {i}","artists":["Ada"]} for i in range(3)]}); w=h.req("GET",W+"?wait=5",headers=auth); h.req("POST",f"{W}/{w['id']}?error=refused",raw=b"",headers=auth)
r=[x for x in state()["songs"] if x["title"].startswith("Song ")]; check("when YouTube refuses, nobody insists",len(r)==3 and all(x["status"]=="error" and "YouTube" in x["error"] for x in r),r)
r=c.get("/api/music-sources"); check("it was heard from",next(x for x in r if x["id"]==yt)["seen"],r)

print("== the computer at home is another OpenRegia: here, the same one"); c.delete(F+"?all=1")
r=c.post("/api/music-sources",{"kind":"helping","address":"http://openregia-ci-app:8080","password":code}); check("it helps",c.status==201 and r["password"]=="",r); at_home=r["id"]; r=c.post(f"/api/music-sources/{at_home}/try"); check("the code is good",c.status==200,r)
c.put(f"/api/music-sources/{at_home}",{"password":"wrong"}); r=c.post(f"/api/music-sources/{at_home}/try"); check("a wrong code is told",c.status==400 and "code" in str(r),r); c.put(f"/api/music-sources/{at_home}",{"password":code})
c.post(F,{"source":yt,"folder":"Home","songs":[{"id":i,"title":t,"artists":["Ada"]} for i,t in (("abcdefghijz","From Home"),("gonexxxxxxx","Not There"),("knowsxxxxxx","What It Knows"),("refusedxxxx","Refused"))]}); wait(lambda: state()["left"]==0,120)
x=song("From Home"); check("the song made the whole way",x.get("status")=="ready" and x.get("media_id"),state()["songs"]); check("one that is gone says so",song("Not There").get("status")=="error" and "taken from there" in song("Not There").get("error",""),song("Not There"))
r=song("What It Knows").get("error",""); check("the program knows nothing about us",r.count("knows") and "PATH" in r and not any(k in r for k in ("DATABASE","SECRET","PASS","KEY","TOKEN")),r); check("a refusal is told",'YouTube' in song("Refused").get("error",""),song("Refused")); c.delete(f"/api/music-sources/{at_home}")

print("== cleaning up")
c.delete(F+"?all=1"); check("an empty list",state()["songs"]==[]); [c.delete(f"/api/music-sources/{i}") for i in (src,yt)]; check("no sources",c.get("/api/music-sources")==[])
c.delete(f"{S}/playlists/{p['id']}"); c.post(S+"/media/batch",{"do":"delete","dirs":["New","Home","Again"]}); print("   cleaned",c.status); done()
