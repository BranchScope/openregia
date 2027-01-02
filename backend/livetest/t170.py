"""The "on air" light: a real Mosquitto, a real Home Assistant that finds the station by itself, and the keys of a keypad.   First: home.sh up NETWORK NAME"""
from lib import *
import asyncio, threading, uuid, websockets
c=admin(); S="/api/stations/t170"; H=S+"/home"; K=S+"/keys"; B="openregia-ci-mqtt"; sql=Pg()
def wait(f,t=15,every=.1):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
class Broker(threading.Thread):
    """Somebody in the house: reads everything, and can write."""
    def __init__(s,clean=True):
        super().__init__(daemon=True); s.k=socket.create_connection((B,1883)); w=lambda x: struct.pack(">H",len(x.encode()))+x.encode(); s.w=w; s.now={}; s.kept={}; s.log=[]
        s.put(0x10,w("MQTT")+b"\x04\xc2\x00\x3c"+w("t170")+w("house")+w("t170 house")); s.f=s.k.makefile("rb"); assert s.msg()[1][1]==0; s.put(0x82,b"\x00\x01"+w("#")+b"\x00"); s.start()
    def put(s,t,b):
        n=len(b); l=b""
        while True:
            l+=bytes([n%128|(128 if n>127 else 0)]); n//=128
            if not n: break
        s.k.sendall(bytes([t])+l+b)
    def msg(s):
        t=s.f.read(1)[0]; n=i=0
        while True:
            x=s.f.read(1)[0]; n|=(x&127)<<(7*i); i+=1
            if x<128: break
        return t,s.f.read(n)
    def run(s):
        while True:
            try: t,b=s.msg()
            except Exception: return
            if t>>4!=3: continue
            n=b[0]*256+b[1]; top=b[2:2+n].decode(); v=b[2+n:].decode(); s.now[top]=v; s.log.append((time.time(),top,v))
            if t&1: s.kept[top]=v
    def write(s,top,v,keep=0): s.put(0x30|keep,s.w(top)+v.encode())
def up(name,f): return c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(f),"name":name,"dir":""}),raw=f).get("media")
def tone(hz,sec): return subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i",f"sine={hz}:d={sec},volume=.5","-metadata",f"title=T170 {hz}","-metadata",f"artist=A{hz}","-b:a","96k","-f","mp3","-"],capture_output=True).stdout
np=lambda: c.get("/api/public/t170/nowplaying"); title=lambda: ((np().get("now") or {}).get("song") or {}).get("title","") or json.dumps(np().get("now"))
print("== a station"); c.delete(f"{S}?files=1&confirm=t170"); I=c.post("/api/stations",{"name":"t170"})["id"]
ms=[up(f"t{i}.mp3",tone(300+i*50,60)) for i in range(5)]; jingle=up("j.mp3",tone(1500,31)); p=c.post(S+"/playlists",{"name":"All"})["id"]; c.post(S+f"/playlists/{p}/songs",{"ids":[m["id"] for m in ms]},want=200)
pad=c.post(S+"/pads",{"media_id":jingle["id"],"label":"Ta-da","color":"#2f6f73","mode":"once","volume":1}); check("a jingle on a button",pad.get("id"),pad); check("it is on air",wait(lambda: np().get("online"),60))
print("== the broker"); d=c.get(H); check("off, and it suggests a topic",not d["is_enabled"] and d["topic"]=="openregia/t170",d)
for why,x in (("no address",{"is_enabled":True,"address":""}),("the inside of the server",{"is_enabled":True,"address":"127.0.0.1:5432"}),("a topic with a wildcard",{"is_enabled":True,"address":B,"topic":"a/#"}),("the topic of Home Assistant",{"is_enabled":True,"address":B,"topic":"homeassistant"})): c.put(H,x); check("refused: "+why,c.status==400,c.status)
say=lambda: c.get(H)["state"]
c.put(H,{"is_enabled":True,"address":B,"user":"radio","password":"wrong"},want=200); check("a wrong password, in plain words",wait(lambda: "password" in say()["error"]),say())
c.put(H,{"address":f"{HOST}:2022","password":"x"},want=200); check("another kind of server is not a broker",wait(lambda: "isn't an MQTT broker" in say()["error"]),say())
home=Broker(); c.put(H,{"address":B,"user":"radio","password":"t170 sample","topic":"openregia/t170"},want=200); check("connected",wait(lambda: say()["since"]),say())
d=c.get(H); check("the password does not come back",d["password"]=="••••••••"); check("and in the database it is closed","t170 sample" not in sql(f"SELECT password FROM smart_homes WHERE station_id={I}")[0][0])
c.put(H,{"address":"other.example.com","password":"••••••••"}); check("to another address it does not go by itself",c.status==400,c.status)
T="openregia/t170/"; g=lambda k: home.now.get(T+k); check("what it says",wait(lambda: (g("status"),g("on_air"),g("live"),g("microphone"),g("silence"))==("online","ON","OFF","OFF","OFF")) and g("title"),home.now); check("the title",("T170" in g("title")),g("title"))
found={k:json.loads(v) for k,v in home.now.items() if k.startswith("homeassistant/") and v}; check("nine things to discover",len(found)==9,sorted(found)); check("the secrets are not in it","sample" not in json.dumps(found))
print("== somebody is live from the browser"); got=[]; live={"on":False}
async def studio():
    async with websockets.connect(f"ws://{HOST}:8080{S}/studio/live",additional_headers={"Cookie":c.ck},max_size=None) as ws:
        await ws.send(json.dumps({"type":"hello"})); m=json.loads(await ws.recv()); assert m["type"]=="ready",m
        f=await asyncio.create_subprocess_exec("ffmpeg","-v","error","-re","-f","lavfi","-i","sine=700:d=90","-ac","2","-c:a","libopus","-b:a","96k","-f","webm","-cluster_time_limit","250","-flush_packets","1","-live","1","-",stdout=asyncio.subprocess.PIPE)
        async def hear():
            async for x in ws:
                x=json.loads(x)
                if x["type"]=="press": got.append((time.time(),x))
                if x["type"]=="press" and x["do"]=="mic": live["mic"]=not live.get("mic"); await ws.send(json.dumps({"type":"mic","on":live["mic"]}))
        t=asyncio.create_task(hear()); live["on"]=True
        while live["on"] and (b:=await f.stdout.read(65536)): await ws.send(b)
        f.kill(); await ws.send(json.dumps({"type":"stop"})); await asyncio.sleep(.5); t.cancel()
keys={}
def key(**x): r=c.post(K,x); keys[r.get("name")]=r; return r
k=key(do="mic"); who=C(); P=lambda k: f"/api/key/{k['key']}"
check("the key of the microphone has a name and an address",k["name"]=="Microphone" and len(k["key"])>30,k); r=who.get(P(k)); check("with nobody live it says so",who.status==400 and "Nobody is live" in r["error"],r)
closed=who.get(P(k)+"/picture.png"); check("a picture, without signing in",closed[:8]==b"\x89PNG\r\n\x1a\n" and len(closed)<20000,len(closed)); tag=who.headers["Etag"]
who.req("GET",P(k)+"/picture.png",headers={"If-None-Match":tag}); check("the same picture is not sent twice",who.status==304,who.status)
th=threading.Thread(target=lambda: asyncio.run(studio())); th.start(); check("live",wait(lambda: g("live")=="ON",20) and g("on_air")=="ON"); check("who it is",wait(lambda: g("host")),g("host"))
t=time.time(); r=who.get(P(k)); check("the key opens the microphone",wait(lambda: g("microphone")=="ON",3)); print(f"     the lamp after {[x for x in home.log if x[1]==T+'microphone'][-1][0]-t:.2f} s")
r=who.get(P(k)+"/state"); check("and it is red",r["on"] and r["text"]=="OPEN" and r["color"]=="#c9281e",r); opened=who.get(P(k)+"/picture.png"); check("in the picture too",opened!=closed)
j=key(do="pad",target=pad["id"]); who.post(P(j)); check("a jingle goes through the page of who is live",wait(lambda: any(x["do"]=="pad" and x["pad"]==pad["id"] for _,x in got)),got)
home.write(T+f"jingle/{pad['id']}/press","PRESS"); check("from home too",wait(lambda: sum(x["do"]=="pad" for _,x in got)==2),got)
time.sleep(6); live["on"]=False; th.join(); check("the show is over: the microphone is closed",wait(lambda: g("microphone")=="OFF" and g("live")=="OFF",10),(g("microphone"),g("live")))
print("== buttons and keys with the music"); time.sleep(3); was=g("title"); home.write(T+"skip/press","PRESS"); check("skip, from home",wait(lambda: g("title")!=was,20),g("title"))
n=key(do="pad",target=pad["id"],now=True,name="Now"); who.get(P(n)); check("a jingle right away",wait(lambda: any(x.get("media_id")==jingle["id"] or "1500" in json.dumps(x) for x in (c.get(S+"/queue") or [])) or "1500" in json.dumps(np()),15),np().get("now"))
home.write(T+"skip/press","PRESS",1); time.sleep(.5); home.write(T+"skip/press","",1); c.put(H,{"is_enabled":False}); 
c.put(H,{"buttons":False,"is_enabled":True},want=200); wait(lambda: say()["since"]); check("without the buttons only the lights are left",wait(lambda: sum(1 for a,v in home.now.items() if a.startswith("homeassistant/") and v)==7),[a for a,v in home.now.items() if a.startswith("homeassistant/") and v])
s=key(do="skip"); l=key(do="listeners",name="People"); o=key(do="light"); r=who.get(P(l)+"/state"); check("how many listen",r["name"].isdigit() and r["text"]=="People",r); r=who.get(P(o)+"/state"); check("on air, with the music",r["text"]=="music",r)
who.req("GET",P(s),headers={"Sec-Purpose":"prefetch"}); check("a browser that guesses does not press",who.status==400,who.status); old=P(s); c.post(f"{K}/{s['id']}/again",want=200); who.get(old); check("after another address the old one is dead",who.status==404,who.status)
for x in range(40): who.get("/api/key/"+"x"*32)
check("who tries addresses is stopped",who.status==429,who.status); raw=sql(f"SELECT key, hash FROM deck_keys WHERE station_id={I}"); check("in the database the addresses are closed",not any(x["key"] in r[0]+r[1] for x in keys.values() for r in raw if x.get("key")))
g2=C(); g2.get(K); check("the list is not for everybody",g2.status==401,g2.status)
if "ha" in sys.argv:
    print("== Home Assistant"); import urllib.request; A="http://openregia-ci-ha:8123"; tok=[None]
    def ha(p,b=None,form=False):
        h={"Content-Type":"application/x-www-form-urlencoded" if form else "application/json"}
        if tok[0]: h["Authorization"]="Bearer "+tok[0]
        try: return json.loads(urllib.request.urlopen(urllib.request.Request(A+p,None if b is None else (urllib.parse.urlencode(b) if form else json.dumps(b)).encode(),h),timeout=30).read() or b"null")
        except Exception as e: return {"bad":str(e)}
    check("it is up",wait(lambda: isinstance(ha("/api/onboarding"),list),180,2)); c.put(H,{"buttons":True},want=200)
    code=ha("/api/onboarding/users",{"client_id":A+"/","name":"Test","username":"test","password":"t170 throwaway","language":"en"}).get("auth_code"); tok[0]=ha("/auth/token",{"grant_type":"authorization_code","code":code,"client_id":A+"/"},True).get("access_token"); check("a pretend house",tok[0])
    f=ha("/api/config/config_entries/flow",{"handler":"mqtt"}); 
    for _ in range(4):
        if f.get("type")=="menu": f=ha("/api/config/config_entries/flow/"+f["flow_id"],{"next_step_id":"broker"})
        elif f.get("type")=="form": f=ha("/api/config/config_entries/flow/"+f["flow_id"],{"broker":B,"port":1883,"protocol":"5","username":"house","password":"t170 house","other_settings":{"set_client_cert":False,"set_ca_cert":"off","transport":"tcp"}})
    check("with its MQTT integration",f.get("type")=="create_entry",str(f)[:300]); st=lambda: {x["entity_id"]:x for x in ha("/api/states") if "t170" in x["entity_id"]}
    check("the station is there by itself",wait(lambda: len(st())>=9,60,1),sorted(st())); check("and it answers",wait(lambda: all(v["state"]!="unavailable" for v in st().values()),30,.5)); x=st(); [print("    ",e,"=",v["state"],"·",v["attributes"].get("friendly_name")) for e,v in sorted(x.items())]
    check("with what happens now",[v["state"] for e,v in x.items() if e.endswith("on_air")]==["on"] and [v["state"] for e,v in x.items() if "title" in e][0]==g("title"),x.keys()); check("the microphone is closed",[v["state"] for e,v in x.items() if "microphone" in e]==["off"])
    was=g("title"); b=[e for e in x if e.startswith("button.") and "skip" in e]; ha("/api/services/button/press",{"entity_id":b[0]}); check("its button skips the track",wait(lambda: g("title")!=was,20),(b,g("title")))
    live.update(on=False,mic=False); th=threading.Thread(target=lambda: asyncio.run(studio())); th.start(); wait(lambda: g("live")=="ON",20); who2=C(); who2.get(P(k)); check("the microphone opens, and the house knows",wait(lambda: [v["state"] for e,v in st().items() if "microphone" in e]==["on"],5,.2)); time.sleep(6); live["on"]=False; th.join()
    c.put(H,{"is_enabled":False},want=200); check("when it is turned off the device goes away",wait(lambda: not st(),15,.5),sorted(st()))
else: c.put(H,{"is_enabled":False},want=200)
check("nothing stays in the broker",wait(lambda: not [a for a,v in home.now.items() if v and not a.endswith("/press") and ("t170" in a or a.startswith("homeassistant/") and a!="homeassistant/status")],10),[a for a,v in home.now.items() if v])
c.delete(f"{S}?files=1&confirm=t170"); check("deleted with the station",sql(f"SELECT count(*) FROM deck_keys WHERE station_id={I}")==[["0"]] and sql(f"SELECT count(*) FROM smart_homes WHERE station_id={I}")==[["0"]]); done(); sys.exit(failed)
"""A natural voice that takes its time (1.18.0): the same voice as before when it is off, pauses and takes when it is on, never late. Needs the container of the bots."""
from lib import *
import io, struct, wave
c=admin(); S="/api/stations/1"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def hear(voice,text,speed=1,tries=1):
    """The sound, its seconds, and how long it took."""
    for _ in range(tries):
        t=time.time(); b=c.req("POST",S+"/announcements/listen",{"voice":voice,"speed":speed,"text":text}); took=time.time()-t
        if c.status==200:
            w=wave.open(io.BytesIO(b)); n=w.getnframes(); return struct.unpack(f"<{n}h",w.readframes(n)),n/w.getframerate(),took
        last=(None,c.status,b)
        if "%" not in str(b): return last
        time.sleep(3)
    return last
def holes(x,rate=44100,least=.3):
    """The silences inside, in seconds."""
    k=rate//100; on=[max(map(abs,x[i:i+k]))>200 for i in range(0,len(x)-k,k)]; out=[]; run=0
    for v in on[on.index(True):]:
        if v:
            if run*.01>=least: out.append(run*.01)
            run=0
        else: run+=1
    return out
wait(lambda: c.get(S+"/voices")["on"],40)
say=f"Buongiorno a tutti dalla vostra radio, che stamattina comincia un po' prima del solito. Il sole è già alto sulle colline e la giornata promette bene, {int(time.time())%1000} volte bene. Restate con noi."
a=hear("st3-it-F3",say,tries=200); check("the voice of before",a[0] is not None,a[1:])
b=hear("st3-it-F3-care",say); check("the same with care",b[0] is not None,b[1:]); print("   seconds of sound, seconds to make it:",[round(y,1) for y in (*a[1:],*b[1:])])
check("it takes longer, and answers all the same",b[2]>a[2]*1.5 and b[2]<100,(a[2],b[2])); ha,hb=holes(a[0]),holes(b[0]); print("   silences:",ha,hb)
check("between the sentences there is the pause of a person",len(hb)>=2 and min(hb)>.33 and len({round(y,2) for y in hb})>1,(ha,hb)); check("the voice is as loud as before, and does not break",max(map(abs,b[0]))<32767 and .6<(sum(y*y for y in b[0][::7])/len(b[0]))**.5/(sum(y*y for y in a[0][::7])/len(a[0]))**.5<1.6)
for k in ("st3-it-M3-calm-care","st3-en-M4-lively-care"): x=hear(k,"Ciao, *buona* giornata."); check(k,x[0] is not None,x[1:])
check("a key that does not exist",hear("st3-it-F3-care-calm","Ciao")[1]==400 and hear("it_IT-paola-medium-care","Ciao")[1]==400)
print("== in a hurry")
long=" ".join(f"Questa è la frase numero {i} di un testo lungo, che da sola basta per quattro o cinque secondi di voce." for i in range(1,6)); x=hear("st3-it-F3-care",long); print("   a long text:",[round(y,1) for y in x[1:]]); check("a long text stays inside the time",x[0] is not None and x[2]<170,x[1:])
r=c.post(S+"/announcements",{"name":"t170","minute":0,"voice":"st3-it-F3-care","speed":1,"text":f"Prova numero {int(time.time())%1000}. {{time}}","days":[],"is_enabled":False}); check("an announcement keeps the choice",c.status in (200,201) and r["voice"]=="st3-it-F3-care",r)
t=time.time(); c.post(S+f"/announcements/{r['id']}/play"); check("it goes on air without making anybody wait for long",c.status==200 and time.time()-t<60,(c.status,round(time.time()-t,1))); c.delete(S+f"/announcements/{r['id']}")
done()
