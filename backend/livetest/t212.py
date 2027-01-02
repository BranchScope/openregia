"""The open archive: a piece of an old tape and a live show are chosen for everybody. The music is not in the file that people hear, only what the station chose is told,
words are found at the right second, and who recognizes their voice is heard by the station."""
from lib import *
import http.server, threading, urllib.request, subprocess, uuid, array, math, random
c=admin(); was=c.get("/api/settings")["trust_proxy"]; c.put("/api/settings",{"trust_proxy":True}); NET={"X-Forwarded-For":f"198.18.{random.randrange(256)}.{random.randrange(1,255)}"}; db=Pg(); NAME="t212"; MODEL={"ggml-base-q5_1.bin":59707625,"ggml-small-q5_1.bin":190085487}
class Files(http.server.BaseHTTPRequestHandler): # the place of the models
    def do_GET(s):
        n=s.path[1:]; p="/updates/"+n # kept from one round to the next
        if not os.path.exists(p) or os.path.getsize(p)!=MODEL[n]: urllib.request.urlretrieve("https://huggingface.co/ggerganov/whisper.cpp/resolve/main/"+n,p)
        s.send_response(200); s.send_header("Content-Length",str(MODEL[n])); s.end_headers()
        with open(p,"rb") as f:
            while b:=f.read(1<<20): s.wfile.write(b)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9109),Files).serve_forever,daemon=True).start()
def wait(f,t=60,every=.4):
    e=time.time()+t
    while time.time()<e:
        if r:=f(): return r
        time.sleep(every)
    return f()
def ff(*a): r=subprocess.run(["ffmpeg","-v","error","-y",*a],capture_output=True,text=True); assert r.returncode==0,r.stderr[-400:]
long=lambda f: float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0",f],capture_output=True,text=True).stdout)
def loud(f,hz): # the loudest half second of a tone, in decibels
    x=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",f,"-af",f"pan=mono|c0=c0,bandpass=f={hz}:width_type=h:w=6","-ar","8000","-f","s16le","-"],capture_output=True).stdout); return max(10*math.log10(sum(v*v for v in x[i:i+4000])/4000/2**30+1e-12) for i in range(0,len(x)-4000,4000))

print("== a tape: talk, a song, talk")
lines=[["Good morning from the old harbor. The mayor says that the new bridge will open in September.","My neighbor Gertrude has a garden full of tomatoes, and she gives them to everybody.","We will hear the children of the village school, who wrote a poem about the fishing boats."],["That was our song of the week. Now we talk about the jazz festival on the beach.","The trumpet player arrived by bicycle from the mountains, and he lost his hat.","Good night to everybody, and remember to close the window."]]
for k,l in enumerate(lines):
    for i,x in enumerate(l): subprocess.run(["espeak-ng","-v","en-us","-s","140","-w",f"w{i}.wav",x],check=True); ff("-i",f"w{i}.wav","-af","apad=pad_dur=0.8","-ar","44100","-ac","1",f"p{i}.wav")
    open("l.txt","w").write("".join(f"file p{i}.wav\n" for i in range(3))*2); ff("-f","concat","-safe","0","-i","l.txt",f"talk{k}.wav")
ff("-f","lavfi","-i","aevalsrc='0.16*(sin(2*PI*1220*t)+sin(2*PI*277*t)+sin(2*PI*330*t))*(0.6+0.4*sin(2*PI*2*t))+0.1*sin(2*PI*110*t)*gt(sin(2*PI*2*t)\\,0)+0.05*(random(0)-0.5)*gt(sin(2*PI*4*t)\\,0.7)':s=44100:d=45","-ac","1","song.wav")
open("l.txt","w").write("file talk0.wav\nfile song.wav\nfile talk1.wav\n"); ff("-f","concat","-safe","0","-i","l.txt","1991 Harbor.wav"); first=long("talk0.wav"); whole=long("1991 Harbor.wav")
for n in (NAME,NAME+"b"): c.delete(f"/api/stations/{n}?confirm={n}&files=1")
I=c.post("/api/stations",{"name":NAME})["id"]; S=f"/api/stations/{I}"; A=S+"/archive"; P=f"/api/public/{NAME}"; a=C(HOST)
b=open("1991 Harbor.wav","rb").read(); t=c.req("POST",f"{S}/tapes?id={uuid.uuid4()}&offset=0&total={len(b)}&name=1991%20Harbor.wav",raw=b)["tape"]
d=wait(lambda: (lambda d: d if d["tape"]["state"] in("ready","error") else None)(c.get(f"{S}/tapes/{t}")),240); p=d["pieces"][0]; check("the tape is ready",d["tape"]["state"]=="ready" and d["words"],d["tape"])
c.put(f"{S}/tape-pieces/{p['id']}",{"start":0,"until":d["tape"]["clean_long"],"title":"The harbor","day":"1991-06","story":"A morning at the harbor.","confirmed":True,"people":[{"id":0,"name":"Anna Rossi"},{"id":0,"name":"Paolo Bianchi"}]}); check("and in the memory",c.status==200,c.status); m=c.get(S+"/memory")["rows"][0]

print("== chosen, and still closed"); r=c.post(A,{"entry":m["id"]}); x=r.get("item",{}); O=f"{A}/{x.get('id')}"; s=x.get("stretches",[])
check("with what the memory says",(x["title"],x["day"],x["story"])==("The harbor","1991-06","A morning at the harbor."),x); check("nobody is named by itself",x["people"]==[] and [(y["name"],y["shown"]) for y in r["people"]]==[("Anna Rossi",False),("Paolo Bianchi",False)],r["people"])
check("the song is what is left out",len(s)==1 and abs(s[0]["from"]-first)<3 and abs(s[0]["to"]-first-45)<3 and not s[0]["keep"],(s,first)); check("chosen twice, it is one",c.post(A,{"entry":m["id"]})["item"]["id"]==x["id"])
ff("-f","lavfi","-i","color=c=red:s=2400x1200","-frames:v","1","p.jpg"); x=c.req("POST",O+"/pictures",raw=open("p.jpg","rb").read())["item"]; pic=x["pictures"][0]["id"]; check("a picture",c.status==200 and len(pic)>8,x["pictures"])
body={"title":"The old harbor","day":"1991-06-02","story":"A morning at the harbor.\n\nAnd a hat.","people":["Anna Rossi"],"pictures":[{"id":pic,"caption":"The boats"}],"stretches":s,"public":True}
ready=lambda: wait(lambda: (lambda i: i if i["state"] in("ready","error") else None)(c.get(O)["item"]),300)
c.put(O,{**body,"day":""}); check("at least the year",c.status==400,c.status); c.put(O,{**body,"stretches":[]}); check("the music cannot be forgotten",c.status==400,c.status); c.put(O,{**body,"pictures":[{"id":"../../keys/x","caption":""}]}); check("only its own pictures",c.get(O)["item"]["pictures"]==[],c.status)
x=c.req("POST",O+"/pictures",raw=open("p.jpg","rb").read())["item"]; pic=body["pictures"][0]["id"]=x["pictures"][0]["id"]
c.put(O,body); check("for everybody",c.status==200,c.status); x=ready(); check("the sound is made",x["showing"] and x["state"]=="ready" and abs(x["length"]-(whole-45))<4,x)
for u in ("/archive",f"/archive/{x['id']}",f"/archive/{x['id']}/audio.mp3",f"/archive/{x['id']}/pictures/{pic}.jpg","/archive/search?q=bridge"): a.get(P+u); check("closed: "+u.split("/")[-1][:12],a.status==404,a.status)
check("the page of the station does not say it",a.get(P)["archive"] is False)

print("== open"); c.put(A,{"on":True,"intro":"Our tapes."}); check("it opens",c.status==200,c.status); l=a.get(P+"/archive"); y=(l.get("rows") or [{}])[0]; check("everybody sees it",l["intro"]=="Our tapes." and l["music"] and len(l["rows"])==1 and y["title"]=="The old harbor" and y["day"]=="1991-06-02",l); check("and the page of the station says it",a.get(P)["archive"] is True)
z=a.get(f"{P}/archive/{x['id']}"); told=json.dumps([l,z]); check("with the story, the picture and who the station names",z["story"].endswith("And a hat.") and z["pictures"]==[{"id":pic,"caption":"The boats"}] and [q["name"] for q in z["people"]]==["Anna Rossi"],z); check("and nothing else",not any(w in told for w in("Paolo","stretches","tapes/","archive/t212","entry")),told)
f=a.req("GET",y["audio"]); open("o.mp3","wb").write(f); check("the sound",a.status==200 and a.headers["Content-Type"]=="audio/mpeg" and abs(long("o.mp3")-x["length"])<1,a.status); u,v=loud("1991 Harbor.wav",1220),loud("o.mp3",1220); check("the song is not in it",v<u-10,(u,v)); a.req("GET",y["audio"],headers={"Range":"bytes=1000-1999"}); check("in bits, for who moves ahead",a.status==206,a.status)
f=a.req("GET",y["art"]); check("the picture",a.status==200 and f[:2]==b"\xff\xd8",a.status); a.get(f"{P}/archive/{x['id']}/pictures/..%2f..%2fkeys.jpg"); check("nothing around it",a.status in(400,404),a.status)
h=a.get(P+"/archive/search?q=trumpet"); w=c.get(f"{S}/words/search?q=trumpet")["hits"][0]; check("a word is found, where it is now",h["total"]>=1 and h["hits"][0]["id"]==x["id"] and abs(min(q["from"] for q in h["hits"])-(min(q["from"] for q in c.get(f"{S}/words/search?q=trumpet")["hits"])-45))<4,(h["hits"][:1],w["from"])); check("a word of the story too",a.get(P+"/archive/search?q=hat")["pieces"]==[x["id"]] and a.get(P+"/archive/search?q=anna")["pieces"]==[x["id"]]); check("who is not named is not found",a.get(P+"/archive/search?q=paolo")["pieces"]==[])
html=a.req("GET",f"/{NAME}/archive/{x['id']}").decode(); check("a link to it says what it is",'og:title" content="The old harbor, t212"' in html and f"/pictures/{pic}.jpg" in html,html[:600])

print("== changed"); k=[{**s[0],"keep":True},{"from":0,"to":6,"kind":"hand","keep":False}]; c.put(O,{**body,"stretches":k}); a.get(f"{P}/archive/{x['id']}"); gone=a.status; n=ready(); check("until the new sound is there, nobody hears the old one",gone==404 and n["showing"],gone); check("with the song, without the beginning",abs(n["length"]-(x["length"]+45-6))<3,(x["length"],n["length"])); f=a.get(f"{P}/archive/{x['id']}"); open("k.mp3","wb").write(a.req("GET",f["audio"])); check("the song is there because the station said so",f["audio"]!=y["audio"] and loud("k.mp3",1220)>u-4)
ch=c.headers; c.put(O,body); ready(); c.delete(O); change=c.headers.get("X-Change"); a.get(f"{P}/archive/{x['id']}"); check("taken out of the archive",c.status==200 and a.status==404,(c.status,a.status)); c.post(f"/api/changes/{change}/undo",{}); z=a.get(f"{P}/archive/{x['id']}"); check("Undo brings it back, with its sound",c.status==200 and a.status==200 and len(a.req("GET",z["audio"]))>1e5 and a.req("GET",z["art"])[:2]==b"\xff\xd8",(c.status,a.status,change))

print("== it is my voice"); q=f"{P}/archive/{x['id']}/ask"; a.post(q,{"name":"Gertrude","contact":"gertrude@example.com","text":""},headers=NET); check("something has to be written",a.status==400,a.status); a.post(q,{"name":"Gertrude","contact":"gertrude@example.com","text":"Those are my tomatoes."},headers=NET); check("it arrives",a.status==201,a.status); l=c.get(A)["asks"]; f=[z["table"] for z in c.post(S+"/people/find",{"q":"gertrude"})["found"]]; check("it is among the data of people",f==["archive_asks"],f); check("the station reads it",len(l)==1 and (l[0]["name"],l[0]["contact"],l[0]["text"],l[0]["title"])==("Gertrude","gertrude@example.com","Those are my tomatoes.","The old harbor"),l); a.get(f"{P}/archive/{x['id']}"); check("nothing changes by itself",a.status==200)
for _ in range(5): a.post(q,{"text":"again"},headers=NET)
check("not as many as one wants",a.status==429,a.status); c.put(f"{S}/archive-asks/{l[0]['id']}",{"take":True}); a.get(f"{P}/archive/{x['id']}"); r=c.get(A); check("the station takes it away at once",c.status==200 and a.status==404 and next(y for y in r["asks"] if y["id"]==l[0]["id"])["took"] and not r["rows"][0]["public"],r["asks"][-1]);

print("== a live show"); path=db(f"SELECT path FROM tapes WHERE id={t}")[0][0]; L=int(db(f"INSERT INTO live_sessions (station_id,started_at,ended_at,recording_path,client,host) VALUES ({I},now()-interval '2 days',now()-interval '2 days'+interval '{whole} seconds','{path}','','Marta') RETURNING id")[0][0]); db(f"INSERT INTO song_histories (station_id,started_at,ended_at,song_id,relayed,title,artist,album,duration,visible,host,listen_seconds) VALUES ({I},now()-interval '2 days'+interval '{first} seconds',now()-interval '2 days'+interval '{first+45} seconds','x','','Blue sea','The Lemons','',45,true,false,0)")
c.get(S+"/memory"); e=next(y for y in c.get(S+"/memory")["rows"] if y["session"]==L); y=c.post(A,{"entry":e["id"]})["item"]; O2=f"{A}/{y['id']}"; check("somebody has to hear it first",y["state"]=="look",y["state"]); c.put(O2,{**body,"pictures":[],"stretches":[]}); check("nobody publishes it before",c.status==400,c.status); y=wait(lambda: (lambda i: i if i["state"]!="look" else None)(c.get(O2)["item"]),90); check("the song, with its name",len(y["stretches"])==1 and y["stretches"][0]["name"]=="The Lemons – Blue sea" and abs(y["stretches"][0]["from"]-first)<3,y["stretches"])
c.put(f"{S}/consent",{"on":True,"uses":["podcast"],"texts":{}}); db(f"INSERT INTO guest_consents (station_id,created_at,answered_at,name,way,asked,agreed,withdrawn,sessions) VALUES ({I},now(),now(),'Paolo','page','[\"podcast\"]','[]','{{}}','[{L}]')"); c.put(O2,{**body,"pictures":[],"stretches":y["stretches"]}); check("not if a guest said no",c.status==400 and c.get(O2)["against"]==1,c.status)

print("== who may, and what is forgotten"); a.get(A); check("not without an account",a.status==401,a.status); o=c.post("/api/stations",{"name":NAME+"b"})["id"]; c.get(f"/api/stations/{o}/archive/{x['id']}"); check("not from another station",c.status==404,c.status); c.post(f"/api/stations/{o}/archive",{"entry":m["id"]}); check("nor its memory",c.status==404,c.status); c.delete(f"/api/stations/{NAME}b?confirm={NAME}b&files=1")
c.put(O,{**body,"stretches":c.get(O)["item"]["stretches"]}); ready(); a.get(f"{P}/archive/{x['id']}"); check("back again",a.status==200,a.status); c.delete(f"{S}/tapes/{t}"); a.get(f"{P}/archive/{x['id']}"); check("the tape goes, what was published stays",c.status==200 and a.status==200,(c.status,a.status)); z=c.get(O); check("and the page knows it",z["source"] is None,z["source"])
c.put(O,{**body,"title":"Another title","stretches":z["item"]["stretches"]}); check("its words can change",c.status==200 and a.get(f"{P}/archive/{x['id']}")["title"]=="Another title",c.status); c.put(O,{**body,"stretches":[{**z["item"]["stretches"][0],"keep":True}]}); check("its sound cannot",c.status==400,c.status)
c.delete(f"{S}/memory/{m['id']}"); a.get(f"{P}/archive/{x['id']}"); check("what the memory forgets is not for everybody",c.status==200 and a.status==404 and not any(y["id"]==x["id"] for y in c.get(A)["rows"]),(c.status,a.status))
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); check("the station goes, with all of it",int(db(f"SELECT (SELECT count(*) FROM archive_items WHERE station_id={I})+(SELECT count(*) FROM archive_asks WHERE station_id={I})")[0][0])==0); c.put("/api/settings",{"trust_proxy":was}); done()
