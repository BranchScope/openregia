"""The show in other languages: who listens to that address hears the station, then the interpreter over it and in time with it, then the
station again, without a hole. The interpreter here repeats what they hear, as an echo with a whistle: if the two were not together one
would hear it twice."""
from lib import *
import array, math, random, threading, uuid, warnings
from websockets.sync.client import connect
warnings.simplefilter("ignore")
c=admin(); S="/api/stations/demo"; L=S+"/languages"; NP="/api/public/demo/nowplaying"; RATE=24000
def wait(f,t=30,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
for x in c.get(L): c.delete(f"{L}/{x['id']}")
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start")
wait(lambda: c.get(NP)["online"])
def talk():
    """Somebody who reads for four minutes: in music made of notes one period is the same as another, and nothing could be measured."""
    random.seed(5); words="radio house seven green window talk mountain bread forty river paper chair music night simple question".split()
    subprocess.run(["espeak-ng","-s","150","-w","t.wav"," ".join(random.choice(words)+("." if i%9==8 else "") for i in range(620))],check=True); b=open("t.wav","rb").read()
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":"T150 talk.wav","dir":""}),raw=b); return (r.get("media") or r)["id"]
class Ear(threading.Thread):
    """Somebody who listens, and keeps what arrives with its moment."""
    def __init__(s,path):
        super().__init__(daemon=True); s.path=path; s.b=b""; s.gap=0; s.when=0; s.status=0; s.on=True; s.start()
    def run(s):
        k=http.client.HTTPConnection(HOST,8080,timeout=20); k.request("GET",s.path+"?burst=0"); r=k.getresponse(); s.status=r.status; last=time.time(); s.born=last
        if r.status!=200: return
        while s.on:
            b=r.read1(4096)
            if not b: break
            now=time.time(); s.gap,s.when=max((s.gap,s.when),(now-last,now)); last=now; s.b+=b
        s.ended=time.time(); k.close()
    def pcm(s,last):
        """The last seconds, one channel at 8 kHz."""
        b=s.b[-int((last+2)*192000/8):]; o=subprocess.run(["ffmpeg","-v","quiet","-f","mp3","-i","pipe:0","-ac","1","-ar","8000","-f","s16le","pipe:1"],input=b,capture_output=True).stdout; a=array.array("h",o[:len(o)//2*2]); return a[-int(last*8000):]
T0=time.time(); LOG=[]
def mark(n): LOG.append((n,round(time.time()-T0,1)))
def rms(a): return math.sqrt(sum(x*x for x in a)/max(1,len(a)))/32768
def note(a,hz,rate=8000):
    """How much of one note there is, in windows of a tenth of a second: the middle one."""
    n=rate//10; out=[]
    for i in range(0,len(a)-n,n):
        x=sum(a[i+j]*math.cos(2*math.pi*hz*j/rate) for j in range(n)); y=sum(a[i+j]*math.sin(2*math.pi*hz*j/rate) for j in range(n)); out.append(2*math.hypot(x,y)/n/32768)
    return sorted(out)[len(out)//2] if out else 0
class Interpreter(threading.Thread):
    """Hears, and after a while says it again. loud: of the echo. whistle: of a note on top."""
    def __init__(s,key,loud=0.,whistle=0.,late=(.2,.6)):
        super().__init__(daemon=True); s.loud,s.whistle,s.late=loud,whistle,late; s.on=True; s.heard=0; s.holes=0; s.said=[]; s.state=None; s.out=False; s.next=None
        s.ws=connect(f"ws://{HOST}:8080/api/public/demo/interpreter",max_size=None); s.ws.send(json.dumps({"type":"hello","token":key,"name":"Ann"})); s.hi=json.loads(s.ws.recv(timeout=10)); s.start()
    def run(s):
        q=[]; threading.Thread(target=s.talk,args=(q,),daemon=True).start()
        try:
            for m in s.ws:
                if isinstance(m,str):
                    m=json.loads(m); s.out|=m["type"]=="out"; s.state=m if m["type"]=="state" else s.state; continue
                at,=struct.unpack("<d",m[:8]); a=array.array("h",m[8:]); s.holes+=s.next is not None and at!=s.next; s.next=at+len(a); s.heard+=len(a); q.append((time.time()+random.uniform(*s.late),at,a))
        except Exception: pass
        s.on=False
    def talk(s,q):
        while s.on:
            if not q or q[0][0]>time.time(): time.sleep(.005); continue
            _,at,a=q.pop(0)
            if s.loud or s.whistle:
                try: s.ws.send(struct.pack("<d",at)+array.array("h",[int(max(-32767,min(32767,x*s.loud+32767*s.whistle*math.sin(2*math.pi*3000*(at+i)/RATE)))) for i,x in enumerate(a)]).tobytes())
                except Exception: return
    def end(s): s.on=False; s.ws.close()

song=talk(); wait(lambda: c.get(f"{S}/media/{song}").get("length"),60); c.post(f"{S}/media/{song}/queue?when=now"); check("the reading is on air",wait(lambda: "talk" in json.dumps(c.get(NP)["now"]),40),(c.status,c.get(NP)["now"]))
print("== a new language"); r=c.post(L,{"name":"English"}); check("added",c.status==201 and r["mount"]=="english" and r["key"] and r["url"].endswith("/listen/demo/english"),(c.status,r)); one=f"{L}/{r['id']}"; key=r["key"]
main=c.get(S+"/mounts")[0]; w=c.post(S+"/mounts",{"name":"t150","format":"mp3","bitrate":64}); bad=c.post(L,{"name":"Main","mount":"t150"}); check("not at the address of a stream",w.get("name")=="t150" and c.status==400,(w,bad)); c.delete(f"{S}/mounts/{w['id']}"); c.post(L,{"name":"english"}); check("nor twice",c.status==400,c.status)
check("the page knows it, and that nobody is interpreting",[(l["name"],l["here"]) for l in c.get(NP)["languages"]]==[("English",False)],c.get(NP).get("languages"))
v=C(); v.get(L); check("the link is not for everybody",v.status==401,v.status)
en=Ear("/listen/demo/english"); usual=Ear(f"/listen/demo/{main['name']}"); time.sleep(14)
def alike(a,b):
    """How much the end of one is the same as the other, and how far apart they are: that never changes, while nobody moves the sound."""
    a,b=a.pcm(1e6),b.pcm(1e6); i=len(a)-24000; x=a[i:i+16000]; n=len(x); ex=math.sqrt(sum(t*t for t in x)) or 1
    def score(o,k): y=b[o:o+n]; return sum(p*q for p,q in zip(x[::k],y[::k]))/(math.sqrt(sum(t*t for t in x[::k]))*math.sqrt(sum(t*t for t in y[::k])) or 1)
    lo=max(0,len(b)-96000); rough=max(((score(o,16),o) for o in range(lo,len(b)-n,2)),default=(0,0))[1]; s,o=max((score(o,1),o) for o in range(max(0,rough-20),min(len(b)-n,rough+20))); return s,o-i
s,o=alike(en,usual); check("without an interpreter it is the usual program",en.status==200 and s>.9,(en.status,s,o)); print(f"   the same as the station: {s:.3f}")

print("== the interpreter comes"); w=connect(f"ws://{HOST}:8080/api/public/demo/interpreter"); w.send(json.dumps({"type":"hello","token":"wrong","name":"X"})); m=json.loads(w.recv(timeout=10)); check("not with another link",m["type"]=="error",m); w.close()
a=Interpreter(key); check("they come in",a.hi["type"]=="in" and a.hi["name"]=="English",a.hi); check("the page offers the language",wait(lambda: c.get(NP)["languages"][0]["here"],10),c.get(NP)["languages"]); check("the station sees who",c.get(L)[0]["here"]=="Ann",c.get(L))
time.sleep(4); check("they hear the station at once, without holes",3*RATE<a.heard<5*RATE and not a.holes,(a.heard/RATE,a.holes)); time.sleep(4)
s,_=alike(en,usual); check("while they are silent nothing changes",s>.9,s)
a.whistle=.05; time.sleep(9); x=en.pcm(4); y=usual.pcm(8); w1,w0=note(x,3000),note(y,3000); check("their voice is heard there",w1>.08 and w1>10*w0,(w1,w0))
s,_=alike(en,usual); check("and the station is under it",s<.5,s)
check("they see who listens",a.state and a.state["n"]==1,a.state)
a.whistle=0; a.loud=1.; time.sleep(9)
# with the echo in its place there is one sound only, the same as the station. Half a hundredth of a second away would leave a comb.
s,o2=alike(en,usual); check("the voice is exactly where it was said",s>.9 and abs(o2-o)<=8,(s,o,o2)); print(f"   {abs(o2-o)/8:.2f} ms apart, {s:.3f}")
a.loud=0; time.sleep(7); lev=rms(en.pcm(3))/max(1e-6,rms(usual.pcm(3))); s,_=alike(en,usual); check("then the station comes back up",s>.9 and .6<lev<1.6,(s,lev))

print("== what goes wrong"); a.whistle=.05; time.sleep(4); a.ws.socket.close(); a.on=False; mark('drop'); check("their line drops: the page says so",wait(lambda: not c.get(NP)["languages"][0]["here"],60),c.get(NP)["languages"]); time.sleep(8); s,_=alike(en,usual); check("who listens hears the station",s>.85,s)
mark('again'); b=Interpreter(key); d=Interpreter(key,whistle=.05); check("the same link opened again takes the place",wait(lambda: b.out,10) and not d.out,(b.out,d.out)); time.sleep(8); check("and is heard",note(en.pcm(4),3000)>.08,note(en.pcm(4),3000))
late=Interpreter.__new__(Interpreter); d.late=(2.5,2.6); wait(lambda: d.state and d.state.get("voices"),15); check("who has a line that is too slow is told",d.state and d.state.get("voices"),d.state)
mark('link'); r=c.post(one+"/link"); check("with a new link the old one goes out",r["key"]!=key and wait(lambda: d.out,10),r); m=connect(f"ws://{HOST}:8080/api/public/demo/interpreter"); m.send(json.dumps({"type":"hello","token":key,"name":"X"})); q=json.loads(m.recv(timeout=10)); check("and does not work any more",q["type"]=="error",q); m.close()
time.sleep(3); check("in all this who listened never heard a hole",en.is_alive() and en.gap<1.2,(en.is_alive(),en.gap)); print(f"   the longest wait for a piece {en.gap:.2f} s, for the station {usual.gap:.2f} s"); print("   at",[round(x.when-T0,1) for x in (en,usual)],LOG)
n=c.get(NP)["listeners"]["total"]; check("they count as listeners",n==2,n)
c.put(one,{"lower":24}); check("the settings change while they listen",c.status==200 and en.is_alive(),c.status); t=c.get(one); check("the link stays",t["key"]==r["key"] and t["lower"]==24,t)
c.delete(one); check("deleted, the address is not there",wait(lambda: not en.is_alive(),10) and (e:=Ear("/listen/demo/english")) and wait(lambda: e.status,10)==404,en.is_alive()); check("the page does not know it any more",not c.get(NP).get("languages"))
usual.on=False; c.post(S+"/media/batch",{"do":"delete","ids":[song]}); done()
