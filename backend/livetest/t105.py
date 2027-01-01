"""The sound set by ear: one person hears before and after while moving the sliders, nobody else does, and what goes on air when they
save is what they heard."""
from lib import *
import array, asyncio, math, struct, threading, urllib.parse, uuid, websockets
c=admin(); R=44100
def wait(f,t=40,every=.3):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except Exception: r=None
        if r: return r
        time.sleep(every)
for n in ("t105","t105-empty"): c.delete(f"/api/stations/{n}?confirm={n}&files=1")
st=c.post("/api/stations",{"name":"t105"}); S=f"/api/stations/{st['id']}"
# A tone that climbs says where one is, among tones that say how loud the low, the middle and the high sounds are.
LOW,MID,TOP=100,1500,9000
for i in range(2):
    f=f"/tmp/t105-{i}.flac"; subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc='0.12*sin(2*PI*{LOW}*t)+0.10*sin(2*PI*{MID}*t)+0.06*sin(2*PI*{TOP}*t)+0.08*sin(2*PI*(300*t+2*t*t))':s={R}:d=150:c=stereo","-metadata",f"title=Chord {i}","-metadata","artist=Test",f],check=True)
    b=open(f,"rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":f"chord-{i}.flac","dir":""}),raw=b,want=200)
def tone(x,hz,at=0,n=R):
    """How loud a tone is, in dB, in the left side of a second of sound."""
    w=2*math.cos(2*math.pi*hz/R); a=b=0.0
    for v in x[at:at+n]: a,b=v+w*a-b,a
    return 10*math.log10(max((a*a+b*b-w*a*b)/(n*n/4)/32768**2,1e-12))
def chord(x,at=0): return [round(tone(x,h,at),1) for h in (LOW,MID,TOP)]
def near(a,b,by=.7): return all(abs(x-y)<=by for x,y in zip(a,b))
FLAT={"eq":[0]*6,"squeeze":[0]*3,"speed":5,"louder":0,"even":False}
async def session(hello,talk,who=None,station=None):
    async with websockets.connect(f"ws://{HOST}:8080{station or S}/ear/try",additional_headers={"Cookie":(who or c).ck},max_size=None) as ws:
        await ws.send(json.dumps(hello)); return await talk(ws)
class Heard:
    def __init__(s,ws): s.ws,s.before,s.after,s.state,s.error=ws,array.array("h"),array.array("h"),{},None
    async def more(s,sec):
        """Listens for some seconds of sound."""
        n=len(s.after)+int(sec*R)
        while len(s.after)<n:
            m=await asyncio.wait_for(s.ws.recv(),20)
            if isinstance(m,str):
                j=json.loads(m); s.state=j
                if j["type"]=="error": s.error=j["message"]; return s
                continue
            x=array.array("h",m); s.before.extend(x[0::4]); s.after.extend(x[2::4])
        return s
    async def say(s,**m): await s.ws.send(json.dumps(m))
def run(hello,talk,**k): return asyncio.run(session(hello,talk,**k))

print("== the starting points"); j=c.get(S+"/ear"); check("four, with a name",[x["id"] for x in j["starts"]]==["clear","warm","fm","soft"],j); check("six bands",len(j["bands"])==6 and all(len(x["ear"]["eq"])==6 for x in j["starts"]),j)
print("== listening, away from the air")
b=c.get(S)["broadcast"]; b.update({"processing":"none","loudness_enabled":False,"auto_cue":False,"crossfade_type":"none"}); c.put(S,{"broadcast":b},want=200); c.post(S+"/restart"); wait(lambda: c.get(S+"/overview")["status"]["running"])
async def first(ws):
    h=Heard(ws); t=time.time(); await h.more(.1); print(f"    the first sound after {time.time()-t:.1f} s"); await h.more(2.5); flat=(chord(h.before,R),chord(h.after,R))
    check("nothing moved, nothing changes",near(*flat,.1),flat); check("the title is there",h.state.get("title","").startswith("Chord"),h.state); check("as loud as before",abs(h.state["before"]-h.state["after"])<.1,h.state)
    await h.say(type="change",target="station",sound="ear",ear={**FLAT,"eq":[0,6,0,0,0,-9]}); n=len(h.after); await h.more(2.5); x=chord(h.after,len(h.after)-R); was=chord(h.before,len(h.before)-R)
    check("more low sounds and fewer high ones",x[0]-was[0]>3 and x[2]-was[2]<-6,(was,x)); check("before is still as it was",near(was,flat[0],.3),(was,flat[0]))
    jump=max(abs(h.after[i+1]-2*h.after[i]+h.after[i-1]) for i in range(n-R//10,len(h.after)-1)); usual=max(abs(h.after[i+1]-2*h.after[i]+h.after[i-1]) for i in range(R,2*R)); check("no click while it moves",jump<usual*1.6,(jump,usual))
    await h.say(type="change",target="station",sound="plain"); await h.more(1.5); check("untouched is the file itself",near(chord(h.after,len(h.after)-R),flat[0],.1),chord(h.after,len(h.after)-R))
    other=h.state["media"]; await h.say(type="play"); await h.more(5); check("another track",h.state["media"]!=other,h.state)
    return h
run({"target":"station","sound":"ear","ear":FLAT},first)
check("nothing changed on air",c.get(S)["broadcast"]["processing"]=="none" and not c.get(S)["needs_restart"],"")

print("== what one hears is what goes on air"); WARM={"eq":[3,-4,2,-3,5,4],"squeeze":[6,4,8],"speed":6,"louder":2,"even":False}
async def sample(ws): h=Heard(ws); await h.more(5); return h
h=run({"target":"station","sound":"ear","ear":WARM},sample); tried=chord(h.after,len(h.after)-R)
b.update({"processing":"ear","ear":WARM}); c.put(S,{"broadcast":b},want=200); check("the first time the station has to start again",c.get(S)["needs_restart"],"")
c.post(S+"/restart"); wait(lambda: c.get(S+"/overview")["status"]["running"]); c.post(S+"/mounts",{"name":"all.flac","format":"flac","bitrate":320}); c.post(S+"/restart"); wait(lambda: c.get(S+"/overview")["status"]["running"]); check("nothing else to do",not c.get(S)["needs_restart"],""); time.sleep(8)
class Air(threading.Thread):
    """A listener."""
    def __init__(s,path): super().__init__(daemon=True); s.data,s.gone,s.path=b"",None,path; s.start()
    def run(s):
        k=http.client.HTTPConnection(HOST,8000,timeout=30); k.request("GET",s.path); r=k.getresponse()
        while True:
            try: d=r.read1(4096)
            except Exception as e: s.gone=repr(e); return
            if not d: s.gone="closed"; return
            s.data+=d
def decoded(b): return array.array("h",subprocess.run(["ffmpeg","-v","error","-i","pipe:0","-f","s16le","-ac","1","-ar",str(R),"-"],input=b,capture_output=True).stdout)
a=Air("/listen/t105/all.flac"); time.sleep(8); x=decoded(a.data); air=chord(x,len(x)-2*R); check("to half a dB, on every band",near(tried,air,.5),(tried,air)); print("    tried",tried,"on air",air)

print("== moving it while it is on air"); n=len(a.data); b["ear"]={**WARM,"eq":[3,-4,2,-3,5,-12]}; c.put(S,{"broadcast":b},want=200); check("no need to start again",not c.get(S)["needs_restart"],""); time.sleep(10); x=decoded(a.data); now=chord(x,len(x)-2*R); check("the high sounds came down",now[2]-air[2]<-5,(air,now)); check("the listener is still there",not a.gone,a.gone)
st2=c.get(S)["broadcast"]["ear"]; check("it is saved",st2["eq"][5]==-12,st2)
b["ear"]={"eq":[99,-99,0,0,0,0],"squeeze":[50,-1,0],"speed":99,"louder":99,"even":True}; c.put(S,{"broadcast":b},want=200); e=c.get(S)["broadcast"]["ear"]; check("out of range becomes the most there is",e["eq"][:2]==[12,-12] and e["squeeze"]==[10,0,0] and e["louder"]==8,e)
for bad in ({"processing":"loud"},{"hls_sound":"x"}): c.put(S,{"broadcast":{**b,**bad}}); check(f"refused: {bad}",c.status==400,c.status)

print("== the same person twice, and what goes wrong")
async def twice(ws):
    h=Heard(ws); await h.more(1)
    async with websockets.connect(f"ws://{HOST}:8080{S}/ear/try",additional_headers={"Cookie":c.ck},max_size=None) as w2:
        await w2.send(json.dumps({"target":"station","sound":"plain"})); k=Heard(w2); await k.more(1); check("the second one plays",len(k.after)>0,"")
        try: await asyncio.wait_for(h.more(30),8); over=h.error
        except websockets.ConnectionClosed: over="closed"
        except asyncio.TimeoutError: over=None
        check("the first one ends",over,over)
run({"target":"station","sound":"plain"},twice)
async def error(ws): h=Heard(ws); await h.more(1); return h.error
check("an address that is not there",run({"target":"999999","sound":"ear","ear":FLAT},error),"")
check("a sound that is not there",run({"target":"station","sound":"x"},error),"")
T=f"/api/stations/{c.post('/api/stations',{'name':'t105-empty'})['id']}"; m=run({"target":"station","sound":"ear","ear":FLAT},error,station=T); check("without tracks it says what to do","Upload" in (m or ""),m)
for r in c.get("/api/roles"):
    if r["name"]=="T105": c.delete(f"/api/roles/{r['id']}")
for u in c.get("/api/users"):
    if u["email"]=="t105@example.test": c.delete(f"/api/users/{u['id']}")
role=c.post("/api/roles",{"name":"T105","global":[],"stations":[{"station_id":st["id"],"actions":["view"]}]}); u=c.post("/api/users",{"name":"T105","email":"t105@example.test","password":"t105-long-enough","role_ids":[role["id"]]})
w=C(); w.post("/api/auth/login",{"email":"t105@example.test","password":"t105-long-enough"})
try: run({"target":"station","sound":"plain"},error,who=w); code=200
except websockets.InvalidStatus as e: code=e.response.status_code
check("who can only look cannot try it",code==403,code)
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{role['id']}")
for n in ("t105","t105-empty"): c.delete(f"/api/stations/{n}?confirm={n}&files=1")
done()
