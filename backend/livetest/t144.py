"""t144.py [icecast studio video off]: the key that saves you. Somebody live says something wrong (a tone of its own, and a red picture): the key is pressed, and it is nowhere. Not in the
streams, not in the automatic quality, not in what a platform receives, not in the recordings, not in the voices on their own."""
from lib import *
import array, asyncio, io, math, random, re, struct, threading, zipfile
import websockets
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; only=sys.argv[1:]; T="/tmp/t144"; os.makedirs(T,exist_ok=True); os.chdir(T)
def part(n): return not only or n in only
def wait(f,t=40,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def ff(*a,**k): return subprocess.run(["ffmpeg","-v","error","-y",*a],check=True,**k)
def ice(user): return f"icecast://{user}:sample-t144@{HOST}:8000/demo"
GOOD,BAD,JINGLE=500,3100,1900 # Hz
def heard(f,hz,win=.1,skip=0):
    """How much of a tone there is, each tenth of a second. 1 is as loud as it can be."""
    a=array.array("h",ff("-i",f,"-vn","-af","aresample=async=1:first_pts=0","-ac","1","-ar","8000","-f","s16le","-",capture_output=True).stdout); n=int(8000*win); k=2*math.cos(2*math.pi*hz/8000); out=[]
    for i in range(int(skip*8000),len(a)-n,n):
        p=q=0.
        for x in a[i:i+n]: p,q=x+k*p-q,p
        out.append(2*math.sqrt(max(0,p*p+q*q-k*p*q))/n/32768)
    return out
def spans(l,least,win=.1):
    """The moments in which it is there, in seconds."""
    out=[]
    for i,v in enumerate(l):
        if v>=least:
            if out and i*win-out[-1][1]<.35: out[-1][1]=round((i+1)*win,1)
            else: out.append([round(i*win,1),round((i+1)*win,1)])
    return [x for x in out if x[1]-x[0]>=.2]
live=lambda: c.get(S+"/overview").get("live") or {}
has=lambda: (live().get("safety") or {}).get("has",-1)
def up(f,name):
    import uuid; b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":"T144"}),raw=b); return r.get("media") or r
def clean():
    for x in c.get(S+"/streamers"):
        if x["username"].startswith("t144"): c.delete(f"{S}/streamers/{x['id']}")
    for x in c.get(S+"/lives"):
        if x["name"].startswith("T144"): c.delete(f"{S}/lives/{x['id']}")
    ids=[x["id"] for x in c.get(S+"/media?flat=1&q=t144&limit=50")["files"]]
    if ids: c.post(S+"/media/batch",{"do":"delete","ids":ids})
clean(); st=c.get(S); was=dict(st["broadcast"])
def setting(**k): b=dict(c.get(S)["broadcast"]); b.update(k); c.put(S,{"enable_streamers":True,"enable_hls":True,"broadcast":b},want=200); return c.get(S)["broadcast"]
for n,x in (("t144","Ada"),("t144b","Bob")): c.post(S+"/streamers",{"username":n,"password":"sample-t144","display_name":x,"is_active":True},want=201)
ff("-f","lavfi","-i",f"sine={JINGLE}:d=7","-af","volume=10dB","-ac","2","jingle.wav"); J=up("jingle.wav","t144 jingle.wav"); check("the jingle",J.get("id"),J); wait(lambda: c.get(f"{S}/media/{J['id']}").get("loudness") is not None or True,1)
b=setting(safety_seconds=3); check("less than five seconds are of no use",b["safety_seconds"]==5,b["safety_seconds"]); b=setting(safety_seconds=99); check("and twenty are enough",b["safety_seconds"]==20,b["safety_seconds"]); b=setting(safety_seconds=-1,safety_jingle=10**9); check("a track that is not there is not taken",b["safety_seconds"]==0 and b["safety_jingle"]==0,b)
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start")
wait(lambda: c.get(S+"/overview")["status"]["running"]); mount=c.get(S+"/overview")["nowplaying"]["mounts"][0]["url"].split("/listen/")[1]
def listen(name,secs):
    """The stream and the automatic quality, as listeners get them."""
    return [subprocess.Popen(["ffmpeg","-v","error","-y","-i",u,"-t",str(secs),"-c","copy",name+x]) for u,x in ((f"http://{HOST}:8080/listen/{mount}",".mp3"),(f"http://{HOST}:8080/hls/demo/live.m3u8",".ts"))]
def show(bad,secs,title=""): return f"aevalsrc='0.5*sin(2*PI*{GOOD}*t)*(1-between(t,{bad[0]},{bad[1]}))+0.5*sin(2*PI*{BAD}*t)*between(t,{bad[0]},{bad[1]})':s=44100:d={secs}"
def rows(name): return [r for r in c.get(S+"/broadcasts")["rows"] if (r.get("streamer") or {}).get("username")==name]
def recording(name,f): 
    r=wait(lambda: next((x for x in rows(name) if x["ended_at"] and x["recording_path"]),None),60); check("there is the recording",r,rows(name)[:1])
    if r: open(f,"wb").write(c.get(f"{S}/broadcasts/{r['id']}/audio")); return r
def titled(t): x=http.client.HTTPConnection(HOST,8000,timeout=10); x.request("GET","/admin/metadata?"+urllib.parse.urlencode({"mount":"/demo","mode":"updinfo","song":t}),headers={"Authorization":"Basic "+base64.b64encode(b"t144:sample-t144").decode()}); return x.getresponse().status
now=lambda: (c.get(f"{P}/nowplaying").get("now") or {}).get("text")

if part("off"):
    print("== turned off, nothing changes")
    setting(safety_seconds=0); p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine={GOOD}:d=9","-c:a","libmp3lame","-b:a","128k","-content_type","audio/mpeg","-f","mp3",ice("t144")]); x=wait(live,15); check("live, with nothing to throw away",x and "safety" not in x,x)
    r=c.post(S+"/rescue"); check("the key says so",c.status==400,(c.status,r)); p.wait(); wait(lambda: not live(),15)
    r=c.post(S+"/rescue"); check("and that nobody is live",c.status==400,(c.status,r)); o=C(); o.post(S+"/rescue"); check("it is not for strangers",o.status==401,o.status)

if part("icecast"):
    print("== a DJ with a program of their own")
    setting(safety_seconds=5,safety_jingle=0); SECS=70; WRONG=(40,41.5)
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",show(WRONG,SECS),"-c:a","libmp3lame","-b:a","192k","-content_type","audio/mpeg","-f","mp3",ice("t144")]); t0=time.time(); e=listen("a",SECS+14); x=wait(lambda: live().get("safety"),15); check("live, and the seconds begin to add up",x and x["want"]==5 and x["has"]<2,x)
    time.sleep(12); a=has(); wait(lambda: False,10); z=has(); print("     in ten seconds it grew by",round(z-a,2)); check("slowly",.15<z-a<.45,(a,z))
    check("a title is taken",titled("Right - One")==200); time.sleep(3); check("a title arrives with its sound",now()=="Right - One",now())
    r=c.post(S+"/rescue"); check("the key, with the music in its place",c.status==200 and .5<r["gone"]<3,r); time.sleep(1); x=live()["safety"]; m=now(); check("the music plays, and its title is there",x["covered"]>3 and m and m not in ("Right - One",),(x,m))
    wait(lambda: live()["safety"]["covered"]==0,15); time.sleep(1); x=live()["safety"]; check("after the music all the seconds are back",x["has"]>2.8,x); check("and the title of the show",wait(lambda: now()=="Right - One",6),now())
    setting(safety_jingle=J["id"]); print("     it has",round(has(),2),"seconds at",round(time.time()-t0,1))
    p.wait(); check("the last words go out before the show ends",live(),live()); gone=wait(lambda: not live(),12); check("and then it ends",gone,live()); [x.wait() for x in e]
    r=recording("t144","a-rec.mp3")
    for n in ("a.mp3","a.ts","a-rec.mp3"): b=spans(heard(n,BAD),.1); check(f"{n}: what nobody threw away is heard, whole",len(b)==1 and 1.3<b[0][1]-b[0][0]<1.8,b)
    print("== the same, and this time the key is pressed")
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",show((26,27.5),60),"-c:a","libmp3lame","-b:a","192k","-content_type","audio/mpeg","-f","mp3",ice("t144")]); wait(lambda: live().get("safety"),15); t0=time.time(); e=listen("b",70); time.sleep(8); c.post(S+"/rescue"); wait(lambda: has()>4.5,20); print("     after a jingle",live()["safety"])
    time.sleep(max(0,t0+24-time.time())); titled("Wrong - Title"); time.sleep(max(0,t0+28.2-time.time())); before=live()["safety"]; titled("Right - Two"); r=c.post(S+"/rescue"); print("     pressed at 28.2: ",r,before); check("all of it is thrown away",r["gone"]>3,r)
    x=live()["safety"]; check("what is being said now is thrown away too, for a moment",x["deaf"] and x["covered"]>3,x); seen=set(); wait(lambda: seen.add(now()) or False,8,.5); check("a title that was thrown away is never seen","Wrong - Title" not in seen and "Right - Two" in seen,seen)
    p.wait(); wait(lambda: not live(),15); [x.wait() for x in e]; recording("t144","b-rec.mp3")
    for n in ("b.mp3","b.ts","b-rec.mp3"):
        b=heard(n,BAD); j=spans(heard(n,JINGLE),.04); g=spans(heard(n,GOOD),.15); print("    ",n,"the show",g,"jingles",j,"the wrong word, at most",round(max(b),4)); check(f"{n}: the wrong word is nowhere",max(b)<.02,spans(b,.02)); check(f"{n}: the jingle covers it",len(j)==2,j)
    print("== the line of the DJ drops")
    send=lambda secs: subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine={GOOD}:d={secs}","-af","volume=12dB","-c:a","libmp3lame","-b:a","192k","-content_type","audio/mpeg","-f","mp3",ice("t144")])
    p=send(60); wait(lambda: live().get("safety"),15); e=listen("c",46); time.sleep(6); c.post(S+"/rescue"); wait(lambda: has()>3.5,20); one=live()["session_id"]; p.kill(); p.wait(); time.sleep(1.5); p=send(16); p.wait(); check("it is the same show",live().get("session_id")==one,live()); wait(lambda: not live(),15); [x.wait() for x in e]
    g=[x for x in spans(heard("c.mp3",GOOD),.15) if x[1]-x[0]>3]; print("    ",g); check("and nobody heard it",g and max(x[1]-x[0] for x in g)>18,g)

if part("studio"):
    print("== from the browser, on a line that may drop")
    setting(safety_seconds=0,safety_jingle=J["id"],record_streams=True,record_voices=True); PIECE=.25; SECS=56; W=f"ws://{HOST}:8080{P}"; ME={"user":"t144b","password":"sample-t144"}; WRONG=(30,31.5)
    def desk(src,secs): ff("-f","lavfi","-i",src,"-c:a","libopus","-b:a","128k","-f","webm","-cluster_time_limit","200","desk.webm"); b=open("desk.webm","rb").read(); k=len(b)//int(secs/PIECE)+1; return [b[i:i+k] for i in range(0,len(b),k)]
    pieces=desk(show(WRONG,SECS),SECS); ff("-f","lavfi","-i",show(WRONG,SECS),"-ac","1","-ar","48000","-c:a","libopus","-b:a","64k","-page_duration","20000","mic.ogg"); said=[]
    async def hear(w,kind,t=15):
        async with asyncio.timeout(t):
            while True:
                m=json.loads(await w.recv())
                if m["type"]==kind: return m
    async def main():
        w=await websockets.connect(W+"/studio/room",origin=f"http://{HOST}:8080",close_timeout=1); await w.send(json.dumps({"type":"hello",**ME})); await hear(w,"room")
        p=await asyncio.create_subprocess_exec("/app/caller","talk","mic.ogg",stdin=asyncio.subprocess.PIPE,stdout=asyncio.subprocess.PIPE); sdp=json.loads(await p.stdout.readline())
        await w.send(json.dumps({"type":"line","data":{"sdp":sdp,"layout":{"mic":re.search(r"a=mid:(\S+)",sdp)[1]}}})); m=await hear(w,"line"); p.stdin.write(json.dumps(m["data"]["sdp"]).encode()+b"\n"); await p.stdin.drain(); await asyncio.wait_for(p.stdout.readline(),20); p.stdin.write(b'"go"\n'); await p.stdin.drain()
        line="".join(random.choice("abcdef0123456789") for _ in range(24)); t0=time.time(); n=0
        async def on():
            l=await websockets.connect(W+"/studio/live",max_size=1<<24,close_timeout=1); await l.send(json.dumps({"type":"hello",**ME,"line":line,"held":2,"safety":5})); m=await hear(l,"go")
            async def ear():
                try:
                    async for x in l: said.append(json.loads(x))
                except websockets.ConnectionClosed: pass
            ears.append(asyncio.create_task(ear())); return l,m
        ears=[]; l,m=await on(); e=listen("d",SECS+14)
        async def until(t):
            nonlocal n
            while n<min(len(pieces),t/PIECE):
                if time.time()-t0<n*PIECE: await asyncio.sleep(.05); continue
                await l.send(struct.pack(">IB",n+1,1 if n==0 else 0)+pieces[n]); n+=1
        await until(9); await l.send(json.dumps({"type":"rescue","upto":n+2})) # the jingle fills the seconds
        await until(WRONG[0]+.9); l.transport.abort(); await asyncio.sleep(2.4); l,m=await on(); print("     the line dropped on the wrong word:",m["have"],"pieces of",n,"had arrived"); n=m["have"] # part of it is still in the browser
        at=int((time.time()-t0)/PIECE); await l.send(json.dumps({"type":"rescue","upto":at+2})); await until(SECS); await l.send(json.dumps({"type":"stop","total":len(pieces)})); await asyncio.sleep(9); p.stdin.close(); await w.close(); await l.close(); [await asyncio.to_thread(x.wait) for x in e]
    asyncio.run(main()); g=[m["gone"] for m in said if m["type"]=="rescued"]; s=[m["safety"] for m in said if m.get("safety")]; print("     thrown away",[round(x,2) for x in g],"seconds; the host saw up to",round(max(x["has"] for x in s),2)); check("the key answers",len(g)==2 and g[1]>3,g); check("the host sees the seconds",s and s[0]["want"]==5 and max(x["has"] for x in s)>3.5,s[:2])
    r=recording("t144b","d-rec.mp3"); b=heard("d.mp3",BAD); print("     jingles",spans(heard("d.mp3",JINGLE),.04))
    for n in ("d.mp3","d.ts","d-rec.mp3"): b=heard(n,BAD); g=spans(heard(n,GOOD),.15); print("    ",n,g,round(max(b),4)); check(f"{n}: the wrong word is nowhere",max(b)<.02,spans(b,.02)); check(f"{n}: the rest is there",sum(y-x for x,y in g)>30,g)
    v=wait(lambda: next((x for x in rows("t144b") if x["id"]==r["id"] and x["voices_path"]),None),40); check("there are the voices on their own",v)
    if v:
        z=zipfile.ZipFile(io.BytesIO(c.get(f"{S}/broadcasts/{r['id']}/voices")))
        for x in z.namelist(): open("voice.ogg","wb").write(z.read(x)); b=heard("voice.ogg",BAD); g=spans(heard("voice.ogg",GOOD),.15); print("    ",x,g,round(max(b),4)); check("not even there",max(b)<.02,spans(b,.02)); check("and the rest of the voice is",sum(y-x for x,y in g)>30,g)

if part("video"):
    print("== from a video program, towards a platform")
    setting(safety_seconds=5,safety_jingle=J["id"]); key=c.get(S+"/studio/feed")["key"]; WRONG=(34,35.5); SECS=64 # a voice that never says the same thing twice: that is how the pictures find their sound
    subprocess.run(["espeak-ng","-v","en-us","-s","140","-w","talk.wav"," ".join(f"This is sentence number {i}, and I keep talking because the program needs to hear a voice that never says the same thing twice, like {w}." for i,w in enumerate("apples bridges candles donkeys elephants flowers gardens hammers islands jackets kettles lemons".split()))],check=True); w=f"between(t,{WRONG[0]},{WRONG[1]})"
    ff("-f","lavfi","-i",f"color=0x204080:s=1280x720:r=30:d={SECS}","-i","talk.wav","-f","lavfi","-i",f"sine=1000:d={SECS}","-f","lavfi","-i",f"sine={BAD}:d={SECS}","-filter_complex",f"[0]drawbox=c=0xff00ff:t=fill:enable='{w}',drawbox=c=white:t=fill:enable='lt(mod(t,2),0.2)*not({w})'[v];[1]apad,volume='0.5*not({w})':eval=frame[a];[2]volume='2.5*lt(mod(t,2),0.2)*not({w})':eval=frame[b];[3]volume='4*{w}':eval=frame[x];[a][b][x]amix=3:duration=shortest:normalize=0,atrim=0:{SECS},aresample=44100,aformat=channel_layouts=stereo[s]","-map","[v]","-map","[s]","-c:v","libx264","-preset","ultrafast","-g","30","-pix_fmt","yuv420p","-c:a","aac","-b:a","160k","film.mp4")
    l=c.post(S+"/lives",{"name":"T144","platform":"custom","address":"rtmp://openregia-ci-tool:1988/live","key":"x","quality":"720","shape":"horizontal","is_enabled":True}); q=subprocess.Popen(["ffmpeg","-v","error","-y","-listen","1","-timeout","100","-i","rtmp://0.0.0.0:1988/live/x","-c","copy","v.flv"],stderr=subprocess.DEVNULL); time.sleep(1)
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-i","film.mp4","-c","copy","-f","flv",f"rtmp://{HOST}:8000/demo/{key}"]); wait(lambda: live().get("safety"),15); t0=time.time(); time.sleep(8); c.post(S+"/rescue"); time.sleep(max(0,t0+WRONG[1]+.9-time.time())); r=c.post(S+"/rescue"); print("     pressed:",r); p.wait(); wait(lambda: not live(),20); time.sleep(3); c.delete(f"{S}/lives/{l['id']}"); time.sleep(2); q.terminate(); q.wait(10)
    b=heard("v.flv",BAD); j=spans(heard("v.flv",JINGLE),.04); print("     jingles",j,"the wrong word, at most",round(max(b),4)); check("the platform never heard the wrong word",max(b)<.02,spans(b,.02))
    v=ff("-i","v.flv","-vf","fps=30:start_time=0,crop=iw/2:ih/4:iw/2:0,scale=8:4","-pix_fmt","rgb24","-f","rawvideo","-",capture_output=True).stdout; n=8*4*3; f=[[sum(v[i+k:i+n:3])/32 for k in range(3)] for i in range(0,len(v)-n+1,n)]
    wrong=[i/30 for i,x in enumerate(f) if x[0]>180 and x[2]>180 and x[1]<90]; blue=[i/30 for i,x in enumerate(f) if x[2]>x[0]+60]; print("     the camera for",round(len(blue)/30),"s, from",blue[:1],"to",blue[-1:]); check("and never saw the wrong picture",not wrong,wrong[:9]); check("the camera is there before and after",len(blue)>20*30,len(blue))
    see=[i/30 for i in range(1,len(f)) if min(f[i])>190 and min(f[i-1])<=190 and max(min(x) for x in f[max(0,i-20):i])<=190]; a=heard("v.flv",1000,.04); top=max(a); hear=[i*.04 for i in range(1,len(a)) if a[i]>=top*.5 and a[i-1]<top*.5 and max(a[max(0,i-15):i])<top*.5]
    dd=[(round(s,1),round(min((h-s for h in hear),key=abs),2)) for s in see if hear]; print("    ",len(see),"flashes,",len(hear),"beeps, beep minus flash:",dd); late=[x for s,x in dd if j and s>j[-1][1]+8]; check("the pictures go with their sound",len(dd)>=12 and sum(abs(x)<=.12 for _,x in dd)>=len(dd)*.7,dd); check("after the key too",len(late)>=3 and all(abs(x)<=.12 for x in late),late)

c.put(S,{"broadcast":was}); clean(); done()
