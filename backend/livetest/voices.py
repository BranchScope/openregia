"""A voice for the tests. With the container of the bots it is the real one. Without it, espeak-ng reads in its place: the program must
then find the files of the voice already there, even empty (voices/en_US-joe-medium.onnx in its data folder)."""
from lib import *
import threading, wave, io
VOICE="en_US-joe-medium"; said=[]; silent=threading.Event(); sound=[] # silent: it does not answer, as when its container is stopped. sound: what it says in place of the words
def start(c,S):
    e=time.time()+17 # one that answered a moment ago may be gone
    while time.time()<e and c.get(S+"/voices")["on"]: time.sleep(1)
    if c.get(S+"/voices")["on"]: return print("   the voice: the real one")
    print("   the voice: espeak-ng"); b=C(); h=lambda: {"X-Bots-Token":open("/bots/token").read().strip()}
    def run():
        while True:
            if silent.is_set(): time.sleep(.3); continue
            try: w=b.req("POST","/api/bots/sync",{"accounts":{},"wait":1},headers=h())
            except Exception: time.sleep(1); continue
            for j in w.get("speech",[]) if isinstance(w,dict) else []:
                said.append(j["text"]); f=f"/tmp/said-{j['id']}.wav"
                if sound: open(f,"wb").write(sound[-1])
                else: subprocess.run(["espeak-ng","-v","en","-s",str(int(150*j["speed"])),"-w",f,j["text"]],check=True)
                b.req("POST",f"/api/bots/speech/{j['id']}",raw=open(f,"rb").read(),headers=h()); os.remove(f)
            time.sleep(.2)
    threading.Thread(target=run,daemon=True).start()
    e=time.time()+20
    while time.time()<e and not c.get(S+"/voices")["on"]: time.sleep(.5)
    check("the voice is there",c.get(S+"/voices")["on"])
def stop(): silent.set()
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def upload(c,S,name,raw,dir="",want=200):
    import uuid
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(raw),"name":name,"dir":dir}),raw=raw); assert c.status==want,(c.status,r)
    return r.get("media") or r
def tone(s,f=330,tags=(),ext="mp3",vol=.3):
    """A sound of some seconds that is never the same twice, so it is not taken for a copy of another."""
    o=f"/tmp/tone-{f}.{ext}"; m=[x for k,v in tags for x in ("-metadata",f"{k}={v}")]
    subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"aevalsrc={vol}*sin(2*PI*{f}*t)*(0.6+0.4*sin(2*PI*t*{1+f%7}/3))|{vol}*sin(2*PI*{f*1.5}*t):s=44100:d={s}",*m,o],check=True); return open(o,"rb").read()
def seconds(raw):
    open("/tmp/len.bin","wb").write(raw); r=subprocess.run(["ffprobe","-v","error","-show_entries","format=duration:format_tags","-of","json","/tmp/len.bin"],capture_output=True,text=True)
    try: f=json.loads(r.stdout)["format"]; return float(f["duration"]),f.get("tags",{})
    except Exception: return 0,{}
