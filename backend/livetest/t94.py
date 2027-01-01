"""Several platforms at once and one of them stuck: it takes the connection and says nothing, it stops reading, it closes at once. The others must not notice, and the stuck one comes back by itself."""
from lib import *
import re, signal, socket, threading
c=admin(); S="/api/stations/demo"; ME="openregia-ci-tool"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
    return f()
for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
c.put(S+"/video",{"one_video":False}); wait(lambda: c.get(S+"/overview")["status"]["running"])
def take(port,f): return subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","200","-progress",f"{f}.progress","-stats_period","0.5","-i",f"rtmp://0.0.0.0:{port}/live/x","-c","copy",f+".flv"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
def live(port,q="480"): return c.post(S+"/lives",{"platform":"custom","name":str(port),"address":f"rtmp://{ME}:{port}/live","key":"x","quality":q,"shape":"horizontal","is_enabled":True})["id"]
st=lambda i: next(x for x in c.get(S+"/lives") if x["id"]==i)
class Mute: # takes connections and never says a word, or closes them as soon as they come
    def __init__(s,port,close=False):
        s.l=socket.create_server(("",port)); s.got=[]; s.times=[]; s.close=close; threading.Thread(target=s.run,daemon=True).start()
    def run(s):
        while True:
            try: x,_=s.l.accept()
            except OSError: return
            s.times.append(time.time()); x.close() if s.close else s.got.append(x)
good=take(1981,"good"); time.sleep(1); g=live(1981); check("the good one is on air",wait(lambda: st(g)["status"]=="on_air"),st(g)); time.sleep(8)
print("== it takes the connection and says nothing"); mute=Mute(1982); m=live(1982); time.sleep(3); print("    ",st(m)["status"],st(m).get("error"))
bad=wait(lambda: st(m)["status"]=="error",60); check("it is told, with a reason",bad and st(m)["error"],st(m)); n=len(mute.times); check("and it tries again",wait(lambda: len(mute.times)>n,60),mute.times); print("     tries after",[round(b-a) for a,b in zip(mute.times,mute.times[1:])])
print("== the same address answers at last"); mute.l.shutdown(socket.SHUT_RDWR); mute.l.close(); [x.close() for x in mute.got]; time.sleep(1); back=take(1982,"back"); check("it goes on air by itself",wait(lambda: st(m)["status"]=="on_air",90),st(m)); time.sleep(5)
print("== it stops reading in the middle"); back.send_signal(signal.SIGSTOP); t0=time.time(); r=wait(lambda: st(m)["status"]!="on_air",90); check("it is noticed",r,st(m)); print("     after",round(time.time()-t0),"s:",st(m)["status"],st(m).get("error")); back.send_signal(signal.SIGCONT); back.kill(); back.wait(); back=take(1982,"again"); check("and comes back",wait(lambda: st(m)["status"]=="on_air",120),st(m))
print("== it closes at once"); k=live(1983); shut=Mute(1983,True); time.sleep(40); d=[round(b-a) for a,b in zip(shut.times,shut.times[1:])]; print("     tries after",d); check("tries again, slower and slower",1<len(shut.times)<12,d); check("told as an error",st(k)["status"]=="error" and st(k)["error"],st(k))
time.sleep(3); check("the good one is still on air, on the same connection",st(g)["status"]=="on_air" and good.poll() is None,st(g))
for x in (g,m,k): c.delete(f"{S}/lives/{x}")
good.wait(20); back.wait(20)
for kind in "va":
    t=[float(x) for x in subprocess.run(["ffprobe","-v","error","-select_streams",kind,"-show_entries","packet=pts_time","-of","csv=p=0","good.flv"],capture_output=True,text=True).stdout.replace(",","").split()]; d=[b-a for a,b in zip(t,t[1:])]; check(f"the good one had no hole ({kind})",len(t)>500 and max(d)<.1,(len(t),max(d or [0])))
o=[int(x) for x in re.findall(r"out_time_us=(\d+)",open("good.progress").read())][10:-2]; low=min(b-a for a,b in zip(o,o[4:])); check("and no moment without news",low>1_000_000,low/1e6); done()
