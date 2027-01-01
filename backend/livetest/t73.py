"""Lives in HEVC and AV1, made by a computer: what the platforms receive, what they see during an update and after a crash, when the computer goes away and comes back, and when one of them does not take the codec.
Steps: open, back (after a stop and a start of OpenRegia), crash (after a kill), away, end. Before the end, "return" waits for the ten minutes after which a live goes back to its codec. "look" only reads again what was received."""
from lib import *
import re, signal, socket, threading
S="/api/stations/demo"; KEEP="/tmp/t73.json"; step=sys.argv[1] if len(sys.argv)>1 else "open"; PORTS={"hevc":1952,"av1":1985,"plain":1951,"picky":1986}

if step=="platform": # it always answers, and writes every visit in a file of its own. A picky one hangs up when it is not H.264
    name,port=sys.argv[2],int(sys.argv[3]); log=open(f"/tmp/t73-{name}.log","a",buffering=1); door=socket.create_server(("0.0.0.0",port)); n=0
    def visit(n,a):
        say=lambda what: log.write(json.dumps({"n":n,"what":what,"at":time.time()})+"\n"); say("in"); inner=port*10+n
        p=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","60","-i",f"rtmp://127.0.0.1:{inner}/live/x","-c","copy",f"/tmp/t73-{name}-{n}.flv"],stdout=subprocess.DEVNULL,stderr=open(f"/tmp/t73-{name}-{n}.err","w"),stdin=subprocess.DEVNULL)
        for _ in range(100):
            try: b=socket.create_connection(("127.0.0.1",inner)); break
            except OSError: time.sleep(.05)
        def back():
            try:
                while d:=b.recv(65536): a.sendall(d)
            except OSError: pass
        threading.Thread(target=back,daemon=True).start(); got=b""; total=0
        try:
            while d:=a.recv(65536):
                total+=len(d); got=(got+d)[:200000]
                if total>20000 and total-len(d)<=20000: say("pictures"); say("told "+",".join(x for x in ("hvc1","av01") if x.encode() in got[:8000]))
                if name=="picky" and total>5000 and (b"hvc1" in got or b"av01" in got): say("no"); break
                b.sendall(d)
        except OSError: pass
        say("out"); a.close()
        try: b.shutdown(socket.SHUT_WR) # closing it at once would throw away what has not been read yet
        except OSError: pass
        p.wait(); b.close()
    while True: a,_=door.accept(); n+=1; threading.Thread(target=visit,args=(n,a),daemon=True).start()

c=admin()
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
    return f()
lives=lambda: {x["name"]:x for x in c.get(S+"/lives")}
visits=lambda name: [json.loads(l) for l in open(f"/tmp/t73-{name}.log")]
count=lambda name: max([v["n"] for v in visits(name)],default=0)
when=lambda name,n,what: next((v["at"] for v in visits(name) if v["n"]==n and v["what"]==what),None)
on=lambda *names: wait(lambda: all(lives()[n]["status"]=="on_air" for n in names),90)
me=lambda: next(iter(c.get(S+"/computers")))
out=lambda: {x["name"]:x for x in c.get(S+"/transmission")["video"]["outputs"]}
save=lambda k: json.dump(k,open(KEEP,"w")); WITH="libx264,libx265,libsvtav1"
def program(): return subprocess.Popen(["/tmp/far","-home","/tmp/far-home","-with",WITH],stdin=subprocess.DEVNULL,stdout=open("/tmp/far.log","a"),stderr=subprocess.STDOUT,start_new_session=True).pid

if step=="open":
    for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
    doors=[]
    for n in PORTS:
        open(f"/tmp/t73-{n}.log","w").close()
        doors.append(subprocess.Popen([sys.executable,__file__,"platform",n,str(PORTS[n])],stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=open("/tmp/t73.err","a"),start_new_session=True).pid)
    c.put(S+"/video",{"one_video":False})
    if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
    print("== where it can be chosen"); takes={p["type"]:p.get("codecs") or [] for p in c.get(S+"/video")["platforms"]}; check("on YouTube and on an address of one's own",sorted(k for k,v in takes.items() if v)==["custom","youtube"] and takes["youtube"]==["hevc","av1"],takes)
    x=c.post(S+"/lives",{"platform":"twitch","name":"t","quality":"480","key":"x","codec":"hevc","is_enabled":False}); check("nowhere else",x.get("codec")=="",x); c.delete(f"{S}/lives/{x['id']}")
    x=c.post(S+"/lives",{"platform":"youtube","name":"y","quality":"480","key":"x","codec":"vp9","is_enabled":False}); check("and nothing strange",x.get("codec")=="",x); c.delete(f"{S}/lives/{x['id']}")
    print("== with a computer"); pc=Computer(c,S,WITH); check("it says what it can make",me()["newer"]==["av1","hevc"],me())
    for name,platform,codec in (("hevc","youtube","hevc"),("av1","custom","av1"),("plain","twitch",""),("picky","custom","hevc")):
        c.post(S+"/lives",{"platform":platform,"name":name,"quality":"480","key":"x","codec":codec,**({"address":f"rtmp://openregia-ci-tool:{PORTS[name]}/live"} if platform=="custom" else {})})
    check("on air",on("hevc","av1","plain"),lives()); time.sleep(3); o=out(); check("each in its codec",[o[n]["codec"] for n in("hevc","av1","plain")]==["HEVC","AV1","H.264"] and all(o[n]["by"]=="Far" for n in("hevc","av1","plain")),o); print("    ",{n:(x["codec"],x["picture"],x["kbps"]) for n,x in o.items()},me()["makes"])
    check("the two weigh half",o["hevc"]["picture"]*2<=o["plain"]["picture"]*1.7,o)
    print("== a platform that does not take it"); check("it gets H.264 after two refusals",on("picky") and lives()["picky"]["instead"]=="platform" and out()["picky"]["codec"]=="H.264" and count("picky")==3,(lives()["picky"],count("picky"))); c.delete(f"{S}/lives/{lives()['picky']['id']}")
    time.sleep(8); save({"pid":pc.p.pid,"doors":doors,"since":{n:x["since"][:19] for n,x in lives().items()},"gone":time.time()})
if step in ("back","crash"):
    k=json.load(open(KEEP)); print(f"== {'after an update' if step=='back' else 'after a crash'}, {time.time()-k['gone']:.0f} seconds later"); check("the computer is back",wait(lambda: me()["works"]>=3,60),me()); check("on air",on("hevc","av1","plain"),lives())
    check("on the connection of before",[count(n) for n in("hevc","av1","plain")]==[1,1,1] and {n:x["since"][:19] for n,x in lives().items()}==k["since"],(lives(),k["since"])); check("in the codec of before",[out()[n]["codec"] for n in("hevc","av1","plain")]==["HEVC","AV1","H.264"],out()); time.sleep(20); k["gone"]=time.time(); save(k)
if step=="away":
    k=json.load(open(KEEP)); print("== the computer goes away"); os.killpg(k["pid"],signal.SIGKILL); t=time.time()
    for n in("hevc","av1"): check(f"{n}: a new connection",wait(lambda: count(n)==2 and when(n,2,"pictures"),30,.1)); print(f"     {n}: goodbye after {when(n,1,'out')-t:.1f} s, pictures again after {when(n,2,'pictures')-t:.1f} s, {when(n,2,'pictures')-when(n,1,'out'):.1f} s without a connection")
    check("on air in H.264",on("hevc","av1") and [out()[n]["codec"] for n in("hevc","av1","plain")]==["H.264"]*3,out()); check("and the page says why",[lives()[n]["instead"] for n in("hevc","av1","plain")]==["computer","computer",""],lives()); check("the other one did not notice",count("plain")==1); time.sleep(8)
    print("== it comes back"); k["pid"]=program(); check("it makes the three in H.264",wait(lambda: me()["works"]==3 and not any("HEVC" in m or "AV1" in m for m in me()["makes"]),60),me()); time.sleep(10); check("nobody is interrupted for that",[count(n) for n in("hevc","av1","plain")]==[2,2,1]); save(k)
if step=="return":
    k=json.load(open(KEEP)); print("== after ten minutes"); t=time.time()
    for n in("hevc","av1"): check(f"{n} goes back to its codec",wait(lambda: count(n)==3 and when(n,3,"pictures"),700),visits(n)); print(f"     {n}: after {time.time()-t:.0f} s, {when(n,3,'pictures')-when(n,2,'out'):.1f} s without a connection")
    check("on air",on("hevc","av1") and [out()[n]["codec"] for n in("hevc","av1","plain")]==["HEVC","AV1","H.264"],out()); time.sleep(20)
if step=="end":
    k=json.load(open(KEEP)); print("== the live starts again"); last=count("hevc"); x=lives()["hevc"]; c.put(f"{S}/lives/{x['id']}",{**x,"is_enabled":False}); time.sleep(4); c.put(f"{S}/lives/{x['id']}",{**x,"is_enabled":True}); check("in its codec at once",wait(lambda: count("hevc")==last+1 and lives()["hevc"]["status"]=="on_air",60) and out()["hevc"]["codec"]=="HEVC" and not lives()["hevc"]["instead"],out()); time.sleep(10)
    for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
    check("goodbye to all",wait(lambda: all(when(n,count(n),"out") for n in("hevc","av1","plain")),20)); time.sleep(2); c.delete(f"{S}/computers/{me()['id']}")
    for p in (k["pid"],*k["doors"]): os.killpg(p,signal.SIGKILL)
if step in ("end","look"):
    for name in("hevc","av1","plain"):
        for n in range(1,count(name)+1):
            f=f"/tmp/t73-{name}-{n}.flv"; v=json.loads(subprocess.run(["ffprobe","-v","error","-show_entries","stream=codec_name,width,height,color_space,sample_rate:packet=codec_type,pts_time,flags","-of","json",f],capture_output=True,text=True).stdout); kinds=[s["codec_name"] for s in v["streams"]]
            want={"hevc":["hevc","h264","hevc","hevc"],"av1":["av1","h264","av1"],"plain":["h264"]}[name][n-1]; print(f"== {name}, connection {n}: {kinds}"); check("the codec",sorted(kinds)==sorted([want,"aac"]),v["streams"]); check("the platform was told before",[x["what"] for x in visits(name) if x["n"]==n and x["what"].startswith("told")]==["told "+{"hevc":"hvc1","av1":"av01"}.get(want,"")],visits(name))
            for kind in("video","audio"):
                t=[float(p["pts_time"]) for p in v["packets"] if p["codec_type"]==kind]; d=[b-a for a,b in zip(t,t[1:])]; check(f"{dict(video='pictures',audio='sound')[kind]} without a hole in {t[-1]-t[0]:.0f} seconds",len(t)>100 and max(d)<(.12 if kind=="video" else .15) and min(d)>0,(len(t),max(d),min(d)))
            t=[float(p["pts_time"]) for p in v["packets"] if p["codec_type"]=="video" and "K" in p["flags"]]; print("     complete pictures at most",round(max([b-a for a,b in zip(t,t[1:])],default=0),2),"s apart")
            p=subprocess.run(["ffmpeg","-hide_banner","-nostats","-i",f,"-af","silencedetect=n=-60dB:d=2","-enc_time_base:v","demux","-f","null","-"],capture_output=True,text=True).stderr; bad=[l for l in p.splitlines() if re.search(r"error|corrupt|invalid|non.?monoton|missing|could not",l,re.I)]; check("a player has nothing to complain about",not bad,bad[:3])
            quiet=[(float(a),float(b)) for a,b in zip(re.findall(r"silence_start: ([\d.]+)",p),re.findall(r"silence_duration: ([\d.]+)",p))]; print("     silent at",quiet)
            quiet=[x for x in quiet if x[1]>8] # shorter ones are in the music
            if n==1: check("silent only after the crash: an update leaves the music on",len(quiet)==1,quiet)
            for a,l in quiet[:1] if n==1 else []:
                y=subprocess.run(["ffmpeg","-v","error","-ss",str(a+1),"-t","2","-i",f,"-vf","scale=64:36,format=gray","-fps_mode","passthrough","-f","rawvideo","-"],capture_output=True).stdout; s=[y[j:j+2304] for j in range(0,len(y)-2303,2304)]; same=max(sum(abs(p-q) for p,q in zip(a,b))/2304 for a,b in zip(s,s[1:])) if len(s)>1 else 99; check("the card stays still meanwhile",same<2 and sum(s[0])/2304>3,same); subprocess.run(["ffmpeg","-v","error","-y","-ss",str(a+1),"-i",f,"-frames:v","1",f"/tmp/t73-{name}-card.png"])
done()
