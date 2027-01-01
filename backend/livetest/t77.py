"""Recordings that sound good by themselves: a show with a host and a guest, each on a line of their own, with hiss, a room that echoes and music. What is said with the microphone closed never comes out."""
from lib import *
import asyncio, re, threading, websockets
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; T="/tmp/t77"; os.makedirs(T,exist_ok=True); os.chdir(T)
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def ff(*a): r=subprocess.run(["ffmpeg","-y","-v","error",*a],capture_output=True,text=True,timeout=300); r.returncode and print("   ",r.stderr[-400:]); return r.returncode==0
def length(f): return float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0",f],capture_output=True,text=True).stdout.strip() or 0)
def vol(f,a,b,af=""): # dB, of a piece, in a band
    s=subprocess.run(["ffmpeg","-hide_banner","-ss",f"{a:.3f}","-t",f"{b-a:.3f}","-i",f,"-af",(af+"," if af else "")+"volumedetect","-f","null","-"],capture_output=True,text=True).stderr; return float(s.split("mean_volume:")[1].split()[0])
def lufs(f,a=0,b=9999): return float(re.findall(r"I:\s+(-?[\d.]+) LUFS",subprocess.run(["ffmpeg","-hide_banner","-nostats","-ss",f"{a:.3f}","-t",f"{b-a:.3f}","-i",f,"-af","ebur128=framelog=quiet","-f","null","-"],capture_output=True,text=True).stderr)[-1])
def fetch(path,name):
    b=c.get(path); ok=c.status==200 and isinstance(b,bytes); open(name,"wb").write(b if ok else b""); return ok

print("== the material")
SAY={"h1":("en-us+m3",160,"Good evening everybody, and welcome to the show. Tonight we talk about the sea, and about the people who live there."),"h2":("en-us+m3",160,"Before we go on, let me read a message from a listener who writes from the mountains."),"h3":("en-us+m3",160,"Stay with us, because after the music there is a surprise for all of you."),
 "g1":("en-gb+f2",150,"I spent ten years on a small island. In winter nobody comes, and you learn to listen to the wind."),"g2":("en-gb+f2",150,"My father used to say that the best fish is the one you share with somebody."),"g3":("en-gb+f2",150,"Can they hear me now? I do not want them to know about the money, please keep it between us."),"g4":("en-gb+f2",150,"It is a book of photographs, and it comes out in the spring. I am very happy with it.")}
for k,(v,sp,x) in SAY.items(): subprocess.run(["espeak-ng","-v",v,"-s",str(sp),"-w",k+"_.wav",x],check=True); ff("-i",k+"_.wav","-af","silenceremove=start_periods=1:start_threshold=-50dB,loudnorm=I=-20:TP=-2,aresample=48000","-ac","1",k+".wav")
L={k:length(k+".wav") for k in SAY}; at={}; t=5.5
def put(k,gap):
    global t
    t+=gap; at[k]=(t,t+L[k]); t+=L[k]
put("h1",0); music_off=t+1; t=music_off+4; pause=(t-2.2,t-.3); opened=music_off+.5; put("g1",0); put("h2",.5); put("g2",.5); closed=t+.6; music_on=t+1; t+=3; put("g3",0); opened2=t+1; t+=1.6; put("g4",0); put("h3",.6); closed2=t+.6; END=t+8
def line(ks,out,room,hiss): # one tape: the sentences at their place, the room, the hiss of the microphone
    i=sum((["-i",k+".wav"] for k in ks),[]); g="".join(f"[{n}]adelay={int(at[k][0]*1000)}[a{n}];" for n,k in enumerate(ks))+"".join(f"[a{n}]" for n in range(len(ks)))+f"amix=inputs={len(ks)}:normalize=0,{room}apad=whole_dur={END}[v];anoisesrc=d={END}:c=pink:a={hiss}:r=48000[n];[v][n]amix=inputs=2:normalize=0:duration=longest,atrim=0:{END}[o]"
    ff(*i,"-filter_complex",g,"-map","[o]","-ac","1",out)
line(["h1","h2","h3"],"host.wav","",.02); line(["g1","g2","g3","g4"],"guest.wav","volume=0.25,aecho=0.9:0.8:43|71|113|167:0.45|0.35|0.25|0.15,",.012)
talk="+".join(f"between(t,{a-.2:.2f},{b+.2:.2f})" for k,(a,b) in at.items() if k!="g3"); air=f"between(t,{opened:.2f},{closed:.2f})+between(t,{opened2:.2f},{closed2:.2f})"; airh=f"between(t,5,{music_off:.2f})+"+air
ff("-f","lavfi","-i",f"aevalsrc='(0.16*sin(2*PI*220*t)+0.13*sin(2*PI*277.2*t)+0.13*sin(2*PI*329.6*t))*(0.7+0.3*sin(2*PI*2*t))+0.3*sin(2*PI*65*t)*exp(-9*mod(t,0.5))+0.03*sin(2*PI*9000*t)':d={END}:s=48000","-i","host.wav","-i","guest.wav","-filter_complex",
 f"[0]volume='(1-between(t,{music_off:.2f},{music_on:.2f}))*(1-0.7*min(1,{talk}))':eval=frame[m];[1]volume='min(1,{airh})':eval=frame[h];[2]volume='min(1,{air})':eval=frame[g];[m][h][g]amix=inputs=3:normalize=0,alimiter=limit=0.7:level=0,aformat=channel_layouts=stereo","show.wav")
for x in ("host","guest"): ff("-i",x+".wav","-c:a","libopus","-b:a","64k","-page_duration","20000",x+".ogg")
check("the material is there",abs(length("show.wav")-END)<.3 and all(length(x+".ogg")>END-1 for x in("host","guest")),(length("show.wav"),END)); print("   ",round(END),"s;",{k:tuple(round(v,1) for v in x) for k,x in at.items()})

print("== a show with two people")
st0=c.get(S); b0=dict(st0["broadcast"])
def conf(**k): st=c.get(S); st["enable_streamers"]=True; st["broadcast"].update(k); c.put(S,{"enable_streamers":True,"broadcast":st["broadcast"]}); return c.get(S)["broadcast"]
check("off to begin with",b0.get("clean_recordings","")=="",b0.get("clean_recordings")); check("only what makes sense",conf(clean_recordings="always")["clean_recordings"]=="")
conf(record_streams=True,record_voices=True,clean_recordings="use")
for x in c.get(S+"/streamers"):
    if x["username"]=="t77dj": c.delete(f"{S}/streamers/{x['id']}")
for x in c.get(S+"/shows"):
    if x["name"]=="t77": c.delete(f"{S}/shows/{x['id']}")
dj=c.post(S+"/streamers",{"username":"t77dj","password":"sample-t77","display_name":"Ada","is_active":True}); sh=c.post(S+"/shows",{"name":"t77","streamers":[dj["id"]],"auto_publish":True}); check("a show that publishes by itself",c.status==201,sh)
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
ME={"user":"t77dj","password":"sample-t77"}; W=f"ws://{HOST}:8080{P}"
async def hear(w,kind,t=15):
    async with asyncio.timeout(t):
        while True:
            m=json.loads(await w.recv())
            if m["type"]==kind: return m
async def door(w,sound,layout): # a voice on a line with the server
    p=await asyncio.create_subprocess_exec("/app/caller","talk",sound,stdin=asyncio.subprocess.PIPE,stdout=asyncio.subprocess.PIPE); sdp=json.loads(await p.stdout.readline()); mid=re.search(r"a=mid:(\S+)",sdp)[1]
    await w.send(json.dumps({"type":"line","data":{"sdp":sdp,"layout":{layout:mid}}})); m=await hear(w,"line"); p.stdin.write(json.dumps(m["data"]["sdp"]).encode()+b"\n"); await p.stdin.drain(); assert (await asyncio.wait_for(p.stdout.readline(),20)).strip()==b"up"; return p
async def onair(file,people=True,sec=None):
    opened=[]; w=None
    if people:
        w=await websockets.connect(W+"/studio/room",origin=f"http://{HOST}:8080"); await w.send(json.dumps({"type":"hello",**ME})); room=await hear(w,"room"); check("each voice is kept",room.get("voices") and room.get("hall"),room)
        g=await websockets.connect(W+"/guest",origin=f"http://{HOST}:8080"); await g.send(json.dumps({"type":"hello","token":room["token"],"name":"Bea"})); await hear(g,"in"); opened=[await door(w,"host.ogg","mic"),await door(g,"guest.ogg","sound")]
    async with websockets.connect(W+"/studio/live",max_size=None) as l:
        await l.send(json.dumps({"type":"hello",**ME})); await hear(l,"ready")
        p=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re",*(["-t",str(sec)] if sec else []),"-i",file,"-c:a","libopus","-b:a","192k","-f","webm","-cluster_time_limit","200","-",stdout=asyncio.subprocess.PIPE)
        for x in opened: x.stdin.write(b'"go"\n'); await x.stdin.drain()
        while (b:=await p.stdout.read(4096)): await l.send(b)
        await l.send(json.dumps({"type":"stop"}))
        try: await hear(l,"ended")
        except Exception: pass
    for x in opened: x.stdin.close(); await x.wait()
    if w: await g.close(); await w.close()
rows=lambda: [x for x in c.get(S+"/broadcasts?limit=50&streamer="+str(dj["id"]))["rows"]]
asyncio.run(onair("show.wav")); r=wait(lambda: next((x for x in rows() if x["ended_at"] and x["recording_path"]),None),40); check("recorded",r,rows()); R=f"{S}/broadcasts/{r['id']}"
k=lambda: c.get(R+"/clean"); eps=lambda: [e for s_ in c.get(S+"/shows") if s_["id"]==sh["id"] and s_["podcast_id"] for e in c.get(f"{S}/podcasts/{s_['podcast_id']}/episodes")]
x=k(); check("it waits its turn",x["state"]["status"] in("waiting","working") and not x["ready"],x); check("and the episode waits for it",eps()==[],eps())

print("== somebody is live: it stops")
c.post(R+"/clean"); check("not twice at once",c.status==400,c.status)
wait(lambda: k()["state"]["status"]=="working",120,.3); print("    begins",k()["state"]); th=threading.Thread(target=lambda: asyncio.run(onair("show.wav",False,26))); th.start(); seen=[]
def paused(): x=k()["state"]; seen.append((x["status"],round(x["progress"],2),x["paused"])); return x["paused"] or x["status"]=="ready"
wait(paused,25,.5); x=k()["state"]; quick=x["status"]=="ready"
if quick: print("    it was over before the live show began: the pause was not seen")
else: p0=k()["state"]["progress"]; time.sleep(6); p1=k()["state"]; check("it stops where it is",p1["paused"] and abs(p1["progress"]-p0)<.01,(p0,p1,seen[-5:]))
th.join(); x=wait(lambda: (lambda y: y if y["ready"] or y["state"]["status"]=="error" else None)(k()),240); check("then it goes on to the end",x["ready"] and x["state"]["status"]=="ready",x); check("with the voices one by one",x["way"]=="voices" and x["voices"],x); check("in use, as the station wants",x["used"],x)

print("== how it sounds")
check("both can be downloaded",fetch(R+"/audio","before.mp3") and fetch(R+"/audio?clean=1","after.mp3")); A,B="before.mp3","after.mp3"; check("as long as the recording",abs(length(A)-length(B))<.06,(length(A),length(B))); l=lufs(B); check("at the loudness of the podcasts",abs(l+16)<.7,l); print("    whole: before",lufs(A),"after",l,"LUFS")
# where the show begins in the recording: the pilot note of the music stops at a known moment
edge=next((i/20 for i in range(int(8*20),int(length(A)*20)) if vol(A,i/20,i/20+.05,"highpass=f=8000,highpass=f=8000")<-62),music_off); off=edge-music_off; print("    the show begins at",round(off,2),"s of the recording")
def both(a,b,af="",f=vol): return tuple(round(f(x,a+off,b+off,af) if f is vol else f(x,a+off,b+off),1) for x in(A,B))
V={q:both(*at[q],f=lufs) for q in("h1","g1","h2","g2","g4","h3")}; print("    each voice, before and after:",V); h=[V[q][1] for q in V]; was=[V[q][0] for q in V]; check("every voice is as loud as the others",max(h)-min(h)<2.5 and max(was)-min(was)>7,(was,h))
n=both(*pause); voice=both(*at["h2"],f=lufs); print("    noise in a pause",n,"and under a voice at",voice,": apart",round(voice[0]-n[0],1),round(voice[1]-n[1],1)); check("the hiss is gone",(voice[1]-n[1])-(voice[0]-n[0])>12,(n,voice))
e=both(at["g2"][1]+.12,at["g2"][1]+.32); g=both(*at["g2"],f=lufs); print("    what the room still says after the guest",e,"under a voice at",g); check("the room too",(g[1]-e[1])-(g[0]-e[0])>5,(e,g))
pilot="bandpass=f=9000:width_type=h:w=60"; alone=both(1,4.5,pilot); un=both(at["h1"][0]+.5,at["h1"][1]-.3,pilot); m=both(1,4.5,f=lufs); print("    the music, lowered under the voice:",[round(u-a,1) for u,a in zip(un,alone)],"dB; alone it is at",m); check("the music is lower under who talks",un[1]-alone[1]<un[0]-alone[0]-3,(alone,un))

print("== what nobody had to hear")
# the band of the voice where the music has nothing
band="highpass=f=1500,highpass=f=1500,lowpass=f=5000,lowpass=f=5000"; q=at["g3"]; on=both(*at["g4"],band); o=both(*q,band); tape=both(q[1]+.1,opened2-.1,band); print("    the guest on air",on,"the same with the microphone closed",o,"only music",tape); check("what was said with the microphone closed is not there",o[1]<on[1]-25 and o[1]<tape[1]+3,(on,o,tape))

print("== the episode, the editing, the choice")
e=wait(eps,20); check("the episode is made once, from the cleaned copy",e and len(e)==1 and abs(e[0]["size"]-k()["size"])<10,(e and e[0]["size"],k()["size"]))
ed=lambda: c.get(R+"/edit"); idle=lambda: (lambda y: y if y["state"]["status"] not in("waiting","working") else None)(ed())
c.put(R+"/edit",{"cuts":[[at["g1"][0]+off-.3,at["g1"][1]+off+.3]]}); x=wait(lambda: idle() and ed()["ready"] and ed(),60); fetch(R+"/audio?edited=1","cut.mp3"); check("the editing from the words starts from it",x and x["clean"] and abs(length("cut.mp3")-(length(B)-L["g1"]-.6))<.5 and abs(lufs("cut.mp3")+16)<1.2,(x,length("cut.mp3"),lufs("cut.mp3")))
c.put(R+"/clean",{"used":False}); check("back to the original",c.status==200 and not k()["used"],c.status); x=wait(idle,60); fetch(R+"/audio?edited=1","cut.mp3"); check("the edited copy follows",x and not x["clean"] and abs(lufs("cut.mp3")-lufs(A))<1.5,(x,lufs("cut.mp3"),lufs(A)))
mine=lambda: next(e for e in eps() if e["id"]==ed()["episode"])["size"]; was=mine(); c.post(R+"/edit/episode"); check("and the episode, when asked",c.status==200 and mine()==ed()["size"]!=was,(c.status,was,mine(),ed()["size"])); c.put(R+"/clean",{"used":True}); wait(idle,60)
c.delete(R+"/clean"); x=k(); c.get(R+"/audio?clean=1"); check("deleted, and the recording stays",c.status==404 and not x["ready"] and not x["used"] and x["state"]["status"]=="none",x); c.get(R+"/audio"); check("  whole",c.status==200); c.put(R+"/clean",{"used":True}); check("nothing to use now",c.status==400,c.status); wait(idle,60)

print("== without the voices, and by hand")
conf(clean_recordings="",record_voices=False); r2=next(x for x in rows() if x["id"]!=r["id"]); Q=f"{S}/broadcasts/{r2['id']}"; c.delete(Q+"/clean"); n=len(eps())
asyncio.run(onair("show.wav",False)); r3=wait(lambda: next((x for x in rows() if x["id"] not in(r["id"],r2["id"]) and x["ended_at"] and x["recording_path"]),None),40); Q=f"{S}/broadcasts/{r3['id']}"; time.sleep(6); x=c.get(Q+"/clean"); check("nothing by itself when it is off",x["state"]["status"]=="none" and r3["clean_state"]=="",x); check("and the episode is there at once",wait(lambda: len(eps())>n,20),len(eps()))
th=threading.Thread(target=lambda: asyncio.run(onair("show.wav",False,18))); th.start(); wait(lambda: c.get(S+"/overview")["live"],15,.5); c.post(Q+"/clean"); check("with the button",c.status==200,c.status); seen=set()
for _ in range(10): seen.add(c.get(Q+"/clean")["state"]["status"]); time.sleep(1)
check("it does not begin while somebody is live",seen=={"waiting"},seen); th.join(); x=wait(lambda: (lambda y: y if y["ready"] or y["state"]["status"]=="error" else None)(c.get(Q+"/clean")),120); check("from the recording alone, and it says so",x["ready"] and x["way"]=="mix" and not x["used"],x)
fetch(Q+"/audio","before2.mp3"); fetch(Q+"/audio?clean=1","after2.mp3"); A,B="before2.mp3","after2.mp3"; edge=next((i/20 for i in range(int(8*20),int(length(A)*20)) if vol(A,i/20,i/20+.05,"highpass=f=8000,highpass=f=8000")<-62),music_off); off=edge-music_off; V={q:both(*at[q],f=lufs) for q in("g1","h2","g2")}; n=both(*pause); print("    voices",V,"noise",n,"whole",lufs(B)); check("the voices are nearer",abs(V["h2"][1]-V["g1"][1])<abs(V["h2"][0]-V["g1"][0])-1,V); check("less hiss",(V["h2"][1]-n[1])-(V["h2"][0]-n[0])>6,(n,V)); check("same length, same loudness as the podcasts",abs(length(A)-length(B))<.06 and abs(lufs(B)+16)<.7,(length(A),length(B),lufs(B)))

print("== who may, and what cannot be")
v=C(); v.get(Q+"/clean"); check("not without signing in",v.status in(401,403),v.status); v.post(Q+"/clean"); check("nor ask for it",v.status in(401,403),v.status)
other=next((s["id"] for s in c.get("/api/stations") if s["short_name"]!="demo"),None) or c.post("/api/stations",{"name":"t77 other","short_name":"t77other"})["id"]; c.get(f"/api/stations/{other}/broadcasts/{r3['id']}/clean"); check("not from another station",c.status==404,c.status); c.post(f"/api/stations/{other}/broadcasts/{r3['id']}/clean"); check("  nor make it",c.status==404,c.status)
known={x["id"] for x in rows()}; asyncio.run(onair("show.wav",False,5)); r4=wait(lambda: next((x for x in rows() if x["id"] not in known and x["ended_at"]),None),40); c.post(f"{S}/broadcasts/{r4['id']}/clean"); check("nothing to clean without a recording",c.status==400 or r4["recording_path"],(c.status,r4))
c.post(Q+"/clean"); c.delete(f"{S}/broadcasts/{r3['id']}"); check("the show can be deleted in the middle",c.status==200,c.status); time.sleep(8); c.get(Q+"/clean"); check("and nothing is left",c.status==404,c.status)
c.put(S,{"enable_streamers":st0["enable_streamers"],"broadcast":b0}); [c.delete(f"{S}/broadcasts/{x['id']}") for x in rows()]; c.delete(f"{S}/shows/{sh['id']}"); c.delete(f"{S}/streamers/{dj['id']}"); check("as it was",c.get(S)["broadcast"].get("clean_recordings","")=="")
done()
