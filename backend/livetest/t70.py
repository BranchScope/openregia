"""The live videos made by a computer somewhere else: who may do it, how the program arrives there, and what happens to a live when the computer comes, goes away without a word, comes back, is turned off."""
from lib import *
import gzip, shutil, signal, struct
c=admin(); S="/api/stations/demo"; P="/api/computer"; B=f"http://{HOST}:8080"
def wait(f,t=30,every=.2):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
for x in c.get(S+"/computers"): c.delete(f"{S}/computers/{x['id']}")
for l in c.get(S+"/lives"): c.delete(f"{S}/lives/{l['id']}")
wait(lambda: c.get(S+"/overview")["status"]["running"])
def raw(path,key=None):
    r=subprocess.run(["curl","-s","-o","got.bin","-w","%{http_code}",*(["-H","X-OpenRegia-Computer: "+key] if key else []),B+path],capture_output=True,text=True).stdout; return r,open("got.bin","rb").read()

c.put(S+"/video",{"no_clips":True}) # a track with a film of its own, left by another test: who takes over has to open it, and for a moment shows the card

print("== who may do it")
k=c.post(S+"/computers",{"name":"Studio PC","key":"mine","card":"invented"}); check("a computer",c.status==201 and k["name"]=="Studio PC" and not k["online"] and not k["card"],k); check("  its key is not shown around","key" not in k and "key_hash" not in k,k)
key=c.get(f"{S}/computers/{k['id']}/key")["key"]; check("  but it can be asked for",len(key)>=24 and key!="mine")
c.post(S+"/computers",{"name":" "}); check("one without a name",c.status in(400,422),c.status)
more=[c.post(S+"/computers",{"name":f"N{i}"}).get("id") for i in range(5)]; check("no more than five",more[3] and not more[4] and c.status in(400,422),(more,c.status))
for i in more[:4]: c.delete(f"{S}/computers/{i}")
o=C(); o.get(S+"/computers"); check("strangers see nothing",o.status==401,o.status); o.get(f"{S}/computers/{k['id']}/key"); check("  nor the key",o.status==401,o.status)
for what in ("","/font/0","/clip/anything"): check(f"a wrong key: {what or 'the line'}",raw(P+what,"x"*32)[0]=="401")
check("a font",raw(P+"/font/0",key)[1][:4] in(b"\0\1\0\0",b"true",b"OTTO")); check("no other file",raw(P+"/font/99",key)[0]=="404" and raw(P+"/font/..%2f..%2fetc",key)[0]=="404" and raw(P+"/clip/anything",key)[0]=="404")

print("== the program")
arch={"x86_64":"amd64","aarch64":"arm64"}[os.uname().machine]
code,b=raw(P+f"/program/linux-{arch}"); check("it can be downloaded",code=="200" and b[:4]==b"\x7fELF",(code,b[:4])); check("  whole",b==gzip.open(f"/app/programs/openregia-video-linux-{arch}.gz").read()); check("  without anybody's key",key.encode() not in b)
check("no program for other systems",raw(P+"/program/plan9-mips")[0] in("400","422") and raw(P+"/program/..%2f..")[0]!="200")
windows=lambda at: c.get(f"{S}/computers/{k['id']}/program?system=windows-amd64&at={at}")
w=windows(B); mark=b"\0OpenRegia card\0"; n=struct.unpack(">I",w[-len(mark)-4:-len(mark)])[0]; card=json.loads(w[-len(mark)-4-n:-len(mark)-4]); check("for Windows it knows where to go",w[:2]==b"MZ" and w.endswith(mark) and card=={"address":B,"key":key},card.get("address"))
check("  and only to this server",b"evil.example" not in windows("https://evil.example"))

print("== a live, with the computer still off")
port=1981; rec=subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{port}/live/x","-c","copy","p.flv"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); time.sleep(1)
l=c.post(S+"/lives",{"name":"T70","platform":"custom","address":f"rtmp://openregia-ci-tool:{port}/live","key":"x","quality":"480","shape":"horizontal","is_enabled":True}); began=time.time()
state=lambda: next(x for x in c.get(S+"/lives") if x["id"]==l["id"]); me=lambda: next(x for x in c.get(S+"/computers") if x["id"]==k["id"])
check("on air",wait(lambda: state()["status"]=="on_air",40),state()); time.sleep(3); check("the server makes it",not me()["works"])
print("== the computer arrives, with an old program")
shutil.copy("/app/old-video","video"); os.chmod("video",0o755); log=open("video.log","wb")
def program(*a): return subprocess.Popen(["./video","-home","home","-with","libx264",*a],stdin=subprocess.DEVNULL,stdout=log,stderr=subprocess.STDOUT)
p=program(B,key); said=lambda: open("video.log",encoding="utf8").read()
x=wait(lambda: (lambda m: m["works"] and m)(me()),40); check("it makes the video",x and x["online"] and x["codec"]=="libx264" and x["makes"]==["480p30"],(x,said()[-600:]))
v=subprocess.run(["./video","-version"],capture_output=True,text=True).stdout.strip(); check("it updated itself",v!="0.0.1" and "0.0.1" not in v and "again" in said(),(v,said()[:400]))
check("the settings are private",os.stat("home/settings.json").st_mode&0o77==0); check("the key is not in the command lines",key not in subprocess.run("cat /proc/$(pgrep -x ffmpeg | tail -1)/cmdline",shell=True,capture_output=True,text=True).stdout)
time.sleep(5); check("speed measured",me()["up"]>200,me()); q=subprocess.run(["./video","-home","home"],capture_output=True,text=True,stdin=subprocess.DEVNULL,timeout=20); check("a second one does not start",q.returncode==1 and "already" in q.stdout,q.stdout)
print("== the cable comes out"); p.send_signal(signal.SIGSTOP); t0=time.time(); gone=wait(lambda: not me()["works"],8); check("the server goes on by itself",gone,me()); print("     after",round(time.time()-t0,1),"s"); time.sleep(3); p.send_signal(signal.SIGCONT)
check("the computer takes over again",wait(lambda: me()["works"],60),(me(),said()[-500:])); time.sleep(3)
print("== the program is closed"); p.kill(); p.wait(); check("the server goes on by itself",wait(lambda: not me()["works"] and not me()["online"],6),me()); time.sleep(3)
p=program(); check("it remembers where to go",wait(lambda: me()["works"],30),said()[-500:])
print("== from the panel"); c.put(f"{S}/computers/{k['id']}",{"is_enabled":False}); check("turned off",wait(lambda: not me()["online"],6)); time.sleep(3); check("  it knows",wait(lambda: "turned this computer off" in said(),20),said()[-300:])
c.put(f"{S}/computers/{k['id']}",{"is_enabled":True}); check("turned on",wait(lambda: me()["works"],40),me()); c.put(f"{S}/computers/{k['id']}",{"upload":1}); check("a line that is too thin gets nothing",wait(lambda: me()["online"] and not me()["works"],20) and (time.sleep(4) or not me()["works"]),me())
c.put(f"{S}/computers/{k['id']}",{"upload":50}); check("a good one does",wait(lambda: me()["works"],30),me())
nk=c.post(f"{S}/computers/{k['id']}/key",{})["key"]; check("a new key",nk!=key and wait(lambda: not me()["online"],6)); check("  the old program stays out",wait(lambda: "does not know this computer" in said(),30) and raw(P,key)[0]=="401",said()[-300:]); time.sleep(3); p.kill(); p.wait()
check("on air from the beginning to the end",state()["status"]=="on_air"); secs=time.time()-began; c.delete(f"{S}/lives/{l['id']}"); time.sleep(3); rec.terminate(); rec.wait(10)

print("== what the platform received")
b=open("p.flv","rb").read(); i=13; last={8:None,9:None}; bad=[]; heads=0; n=0; changes=0; sps=None
while i+15<=len(b):
    t=b[i]; size=int.from_bytes(b[i+1:i+4],"big"); at=int.from_bytes(b[i+4:i+7],"big")|b[i+7]<<24; d=b[i+11:i+11+size]
    if t in last:
        if d[1]==0: heads+=t==9
        elif t==8 or d[1]==1: # 2 is a goodbye
            if last[t] is not None and not 0<at-last[t]<=(35 if t==9 else 25): bad.append((t,last[t],at))
            last[t]=at; n+=t==9
    i+=15+size
print("    ",n,"pictures in",round(secs),"seconds"); check("every picture and every piece of sound, in line",not bad,(len(bad),bad[:5])); check("one beginning only",heads==1,heads); check("sound and pictures end together",abs(last[8]-last[9])<120,last); check("nothing was lost on the way",n>30*(secs-14),(n,secs))
r=json.loads(subprocess.run(["ffprobe","-v","error","-select_streams","a","-show_entries","stream=sample_rate,extradata_size,profile","-of","json","p.flv"],capture_output=True,text=True).stdout)["streams"][0]; check("the sound says how it is made: without it platforms play it slowed down",r.get("sample_rate")=="48000" and int(r.get("extradata_size",0))>=2,r)
r=subprocess.run(["ffmpeg","-v","error","-i","p.flv","-map","0","-f","null","-"],capture_output=True,text=True); bad=[x for x in r.stderr.splitlines() if "truncated" not in x.lower()]; check("it can be read from the beginning to the end",len(bad)<=4,bad[:6])
v=subprocess.run(["ffmpeg","-v","error","-i","p.flv","-vf","scale=64:36,format=gray","-fps_mode","passthrough","-f","rawvideo","-"],capture_output=True).stdout; N=64*36; f=[v[j:j+N] for j in range(0,len(v)-N+1,N)]
jump=[sum(abs(a-b) for a,b in zip(f[j],f[j-1]))/N for j in range(1,len(f))]; dark=min(sum(x) for x in f)/N; check("nobody can tell who made it",max(jump[30:])<14 and dark>3,(max(jump[30:]),dark))
c.delete(f"{S}/computers/{k['id']}"); check("removed",not c.get(S+"/computers")); c.put(S+"/video",{"no_clips":False}); done()
