"""Search the words: a live show and two episodes, with synthetic voices. What was said is found with the right second, with accents, between quotation marks and in the episode made from the recording; all the words are written in one go, one at a time, and the writing stops and steps aside."""
from lib import *
import http.server, threading, urllib.request, subprocess, uuid
c=admin(); MODEL={"ggml-base-q5_1.bin":59707625,"ggml-small-q5_1.bin":190085487}
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
class Files(http.server.BaseHTTPRequestHandler): # the place of the models
    down=True
    def do_GET(s):
        n=s.path[1:]
        if Files.down: s.send_error(503); return
        p="/updates/"+n # kept from one round to the next
        if not os.path.exists(p) or os.path.getsize(p)!=MODEL[n]: urllib.request.urlretrieve("https://huggingface.co/ggerganov/whisper.cpp/resolve/main/"+n,p)
        s.send_response(200); s.send_header("Content-Length",str(MODEL[n])); s.end_headers()
        with open(p,"rb") as f:
            while b:=f.read(1<<20): s.wfile.write(b)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9109),Files).serve_forever,daemon=True).start()
def talk(name,voice,lines): # says the lines with two seconds between them, and tells when each one begins
    at,out=0,[]
    for i,x in enumerate(lines):
        subprocess.run(["espeak-ng","-v",voice,"-s","145","-w",f"w{i}.wav",x],check=True); subprocess.run(["ffmpeg","-v","error","-y","-i",f"w{i}.wav","-af","apad=pad_dur=2","-ar","44100","-ac","1",f"p{i}.wav"],check=True)
        out.append(at); at+=float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0",f"p{i}.wav"],capture_output=True,text=True).stdout)
    open("l.txt","w").write("".join(f"file 'p{i}.wav'\n" for i in range(len(lines)))); subprocess.run(["ffmpeg","-v","error","-y","-f","concat","-safe","0","-i","l.txt","-b:a","96k",name],check=True); return out
find=lambda q,**k: c.get(f"{W}/search?q={urllib.parse.quote(q)}"+"".join(f"&{a}={b}" for a,b in k.items()))
state=lambda: c.get(W)["work"]
told=lambda h: "".join(h["text"]); marks=lambda h: [x.lower() for x in h["text"][1::2]]
def put(pod,title,f):
    e=c.post(f"{S}/podcasts/{pod}/episodes",{"title":title})["id"]; sound(pod,e,f); return e
def sound(pod,e,f): b=open(f,"rb").read(); r=c.req("POST",f"{S}/podcasts/{pod}/episodes/{e}/audio?id={uuid.uuid4()}&offset=0&total={len(b)}&name=t125.mp3",raw=b); check("  the sound is up",r.get("done"),r)
for x in c.get("/api/stations"):
    if x["short_name"]=="t125": c.delete(f"/api/stations/{x['id']}?confirm=t125")
st=c.post("/api/stations",{"name":"T125","short_name":"t125"}); S=f"/api/stations/{st['id']}"; W=S+"/words"; base=state(); check("a new station has nothing to write",base["left"]==0 and base["done"]==0 and base["mode"]=="",base)

print("== nothing written yet")
en=["Good morning, this is the breakfast show, and today we talk about the jazz festival in the old harbor.","My neighbor has a garden full of tomatoes, and she gives them to everybody.","The mayor says that the new bridge will open in September.","And now the weather: rain in the morning, and sunshine after lunch."]
it=["Buongiorno a tutti, benvenuti alla trasmissione.","La città si prepara al festival del mare, perché mancano pochi giorni.","Il sindaco ha detto che la piscina resterà aperta anche di notte.","Grazie per l'ascolto, e a domani."]
den=talk("en.mp3","en-us",en); dit=talk("it.mp3","it",it); pod=c.post(S+"/podcasts",{"title":"T125","source":"manual","is_enabled":False})["id"]; eit=put(pod,"Sindaco",  "it.mp3")
st=c.get(S); st["enable_streamers"]=True; st["broadcast"]["record_streams"]=True; c.put(S,st)
dj=c.post(S+"/streamers",{"username":"tester125","password":"secret999","display_name":"Marta","is_active":True}); wait(lambda: c.get(S+"/overview")["status"]["running"],60)
x=subprocess.run(["ffmpeg","-v","error","-re","-i","en.mp3","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",f"icecast://tester125:secret999@{HOST}:8000/t125"],capture_output=True); check("a live show",x.returncode==0,x.stderr[-300:])
rec=wait(lambda: [r for r in c.get(S+"/broadcasts")["rows"] if r["ended_at"] and r["recording_path"]],30); check("is recorded",rec,rec); rec=rec[0]["id"]; R=f"{S}/broadcasts/{rec}"; E=f"{S}/podcasts/{pod}/episodes/{eit}"
w=state(); check("two things without words, and how long they are",w["left"]==base["left"]+2 and w["done"]==base["done"] and w["long"]>40 and w["mode"]=="",w); r=find("festival"); check("so nothing is found",c.status==200 and r["total"]==0 and r["hits"]==[],r)
t=c.get(E+"/transcript"); check("the episode says so too",t["state"]["status"]=="none" and t["recording"]["here"] and t["transcript"] is None,t); b=c.get(E+"/audio"); check("its sound can be heard, also of a hidden podcast",c.status==200 and len(b)==os.path.getsize("it.mp3"),c.status)

print("== all in one go")
c.post(W,{"mode":"twice"}); check("no such way",c.status==400,c.status)
if c.get(W)["fast"]:
    c.post(W,{"mode":"once","precise":False}); w=wait(lambda: (lambda w: w if w["error"] else None)(state()),30); check("what it needs does not arrive: it says so, and blames no recording","download" in w["error"] and w["failed"]==0 and w["left"]==base["left"]+2 and w["mode"]=="once",w)
Files.down=False; at=time.time(); c.post(W,{"mode":"once","precise":False}); check("it starts",c.status==200,c.status); seen,both=set(),0
def over():
    global both
    w=state(); seen.add(w["state"]); n=sum(c.get(x+"/transcript")["state"]["status"] in("listening","downloading") for x in(R,E)); both=max(both,n); return w if not w["mode"] else None
w=wait(over,300,.3); print("   ",round(time.time()-at),"s",seen); check("it ends by itself, and turns itself off",w and w["left"]==base["left"] and w["done"]==base["done"]+2 and w["failed"]==0,w); check("one at a time",both<=1,both)

print("== found, at the right second")
near=lambda h,want: abs(h["from"]-want)<1.5
off=c.get(R+"/transcript")["transcript"]["phrases"][0]["from"] # what was recorded before the first word
r=find("festival"); k={h["kind"]:h for h in r["hits"]}; check("in the recording and in the episode",r["total"]==2 and r["in"]==2 and set(k)=={"recording","episode"},r)
check("with who, when, and the word apart from the others",k["recording"]["id"]==rec and k["recording"]["title"]=="Marta" and k["episode"]["id"]==eit and k["episode"]["podcast"]==pod and all(marks(h)==["festival"] for h in k.values()),k)
check("the seconds are those",near(k["recording"],off+den[0]) and near(k["episode"],dit[1]),(k["recording"]["from"],den[0],k["episode"]["from"],dit[1]))
check("newest first",[h["kind"] for h in r["hits"]]==["recording","episode"],[h["date"] for h in r["hits"]])
r=find("when did we talk about the GARDEN with tomatoes?"); h=r["hits"] and r["hits"][0]; check("a whole question",h and h["id"]==rec and near(h,off+den[1]) and "garden" in marks(h) and "tomatoes" in marks(h),r)
r=find("citta perche"); check("without the accents",r["total"]==1 and marks(r["hits"][0])==["città","perché"],r)
r=find('"jazz festival"'); check("a phrase",r["total"]==1 and r["hits"][0]["id"]==rec and marks(r["hits"][0])==["jazz festival"],r); check("not in another order",find('"festival jazz"')["total"]==0); check("the beginning of a word",find("tomat")["total"]==1)
r=find("festival giraffe"); check("a word nobody said is left out, and it says so",r["total"]==2 and r["left"]==["giraffe"],r); check("nobody said it",find("giraffe")["total"]==0)
r=find("bridge"); check("with what comes before and after",r["total"]==1 and "tomatoes" in "".join(r["hits"][0]["before"])+told(r["hits"][0]) and "weather" in "".join(r["hits"][0]["after"]),r)
r=find("festival",limit=1,offset=1); check("one page at a time",r["total"]==2 and len(r["hits"])==1 and r["hits"][0]["kind"]=="episode",r)
find("x"*400); check("not a whole book",c.status==400,c.status); r=find("%_'; drop table episodes; --"); check("signs are nothing",c.status==200,r)
h=c.req("GET",f"{R}/audio",headers={"Range":"bytes=100000-100099"}); check("the sound starts from anywhere",c.status==206 and len(h)==100,c.status)

print("== the episode made from the recording")
p=c.get(R+"/transcript")["transcript"]["phrases"]; a=next(x for x in p if "neighbor" in x["text"].lower() or "garden" in x["text"].lower()); z=next(x for x in p if x["from"]>=off+den[2]-1.5); cut=[a["from"],z["from"]]
c.put(R+"/edit",{"cuts":[cut]}); wait(lambda: c.get(R+"/edit")["ready"],60); e=c.post(R+"/episode",{"podcast":pod,"title":"The bridge"}); check("published without a piece",c.status==200,e); e=next(x["id"] for x in c.get(f"{S}/podcasts/{pod}/episodes") if x["title"]=="The bridge"); E2=f"{S}/podcasts/{pod}/episodes/{e}"
r=find("bridge"); h=r["hits"][0]; check("found once, with its place in the episode",r["total"]==1 and h["episode"]["id"]==e and abs(h["episode"]["at"]-(h["from"]-(cut[1]-cut[0])))<.05,r)
h=find("tomatoes")["hits"][0]; check("what was taken out is in the recording only",h["episode"]["id"]==e and h["episode"]["at"] is None,h)
x=c.get(E2+"/transcript")["transcript"]; check("the episode has the words of the recording",x and not any("tomato" in y["text"].lower() for y in x["phrases"]) and any("bridge" in y["text"].lower() for y in x["phrases"]),x)
check("so there is nothing more to write",state()["left"]==base["left"],state())
c.delete(R); r=find("bridge"); check("the recording goes, the words of the episode stay",r["total"]==1 and r["hits"][0]["kind"]=="episode" and r["hits"][0]["id"]==e and find("tomatoes")["total"]==0,r)

print("== the new ones too, and when something goes wrong")
sound(pod,e,"it.mp3"); w=state(); check("another sound, other words to write",w["left"]==base["left"]+1 and find("bridge")["total"]==0,w)
c.post(W,{"mode":"always","precise":False}); w=wait(lambda: (lambda w: w if w["left"]==base["left"] else None)(state()),120); r=find("sindaco"); check("they are written",w and r["total"]==2,(w,r)); check("and it goes on watching",state()["mode"]=="always")
c.post(W,{"mode":""}); subprocess.run(["ffmpeg","-v","error","-y","-stream_loop","40","-i","it.mp3","-c","copy","long.mp3"],check=True); l=put(pod,"Long","long.mp3"); c.post(W,{"mode":"once","precise":False}); w=wait(lambda: (lambda w: w if w["now"]=="Long" and w["state"]=="listening" else None)(state()),60); check("a long one is on its way",w,state())
n=put(pod,"Short","it.mp3"); N=f"{S}/podcasts/{pod}/episodes/{n}"; c.post(N+"/transcript",{"precise":False}); at=time.time(); t=wait(lambda: (lambda t: t if t["transcript"] else None)(c.get(N+"/transcript")),60); check("who asks goes first",t and not c.get(f"{S}/podcasts/{pod}/episodes/{l}/transcript")["transcript"],t and t["state"]); print("   ",round(time.time()-at),"s")
w=wait(lambda: (lambda w: w if w["now"]=="Long" else None)(state()),60); check("then it begins again",w,state()); c.post(W,{"mode":""}); w=wait(lambda: (lambda w: w if not w["now"] else None)(state()),10); check("stopped: nothing goes on",w and w["mode"]=="" and c.get(f"{S}/podcasts/{pod}/episodes/{l}/transcript")["state"]["status"]=="none",w)
c.delete(f"{S}/podcasts/{pod}/episodes/{l}")

print("== who may")
v=C(); v.get(W); a=v.status; ro=c.post("/api/roles",{"name":"T125 eyes","stations":[{"station_id":st["id"],"actions":["view"]}]}); c.post("/api/users",{"name":"Eyes","email":"t125-eyes@example.test","password":"sample-T125-2026","role_ids":[ro["id"]]}); v.post("/api/auth/login",{"email":"t125-eyes@example.test","password":"sample-T125-2026"})
got=[a]
for m,x in(("GET",W),("GET",W+"/search?q=festival"),("POST",W),("GET",N+"/transcript"),("GET",N+"/audio")): v.req(m,x,{} if m=="POST" else None); got.append(v.status)
check("only who looks after the podcasts",got==[401,403,403,403,403,403],got)
for u in c.get("/api/users"):
    if u["email"]=="t125-eyes@example.test": c.delete(f"/api/users/{u['id']}")
c.delete(f"/api/roles/{ro['id']}"); c.delete(f"{S}/podcasts/{pod}"); check("without the podcast its words are gone",find("sindaco")["total"]==0 and state()["done"]==base["done"],state())
c.delete(S+"?confirm=t125"); done()
