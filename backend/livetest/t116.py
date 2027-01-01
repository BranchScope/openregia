"""Talk up to the vocals, 1.12.0: where the singing starts (by hand, from the lyrics, from the sound), and the host that ends in time. The
part on air is measured on the stream: the voice, the music and the singing are three notes. It needs the voice of voices.py, not the real one."""
from lib import *
import voices, array, math, random, io, wave
from voices import VOICE, upload, wait
c=admin(); S="/api/stations/demo"; RATE=11025; M=lambda id: f"{S}/media/{id}"
def wav(x,rate): b=io.BytesIO(); w=wave.open(b,"wb"); w.setparams((1,2,rate,0,"NONE","")); w.writeframes(array.array("h",[int(max(-1,min(1,v))*32000) for v in x]).tobytes()); w.close(); return b.getvalue()
def mp3(x,rate,title): return subprocess.run(["ffmpeg","-v","error","-f","wav","-i","-","-metadata","title="+title,"-metadata","artist=T116","-ar","44100","-ac","2","-b:a","192k","-f","mp3","-"],input=wav(x,rate),capture_output=True,check=True).stdout
def song(long,at,seed=7):
    """A bass drum, plucked chords and, from a moment on, somebody who sings: notes reached from below, that tremble, a new vowel each."""
    x=[0.0]*int(long*RATE); r=random.Random(seed); tau=2*math.pi
    def put(t0,length,f):
        o=int(t0*RATE)
        for i in range(min(int(length*RATE),len(x)-o)): x[o+i]+=f(i/RATE)
    chords=((220,261.63,329.63),(174.61,220,261.63),(196,246.94,293.66))
    for n in range(int(long*2)):
        put(n/2,.2,lambda t: .4*math.sin(tau*55*t)*math.exp(-t*18))
        for hz in chords[n//4%3]: put(n/2,.5,lambda t: .05*math.exp(-t*5)*sum(math.sin(tau*hz*k*t)/k for k in range(1,7)))
    n=0
    while 0<=at<long:
        note=220*2**(r.randrange(8)/12); length=.35+.3*r.random(); v=r.choice(((750,1200),(300,2300),(450,900),(500,1800))); ph=[0.0]
        amp=[.15/k+math.exp(-((k*note-v[0])/160)**2)+.6*math.exp(-((k*note-v[1])/160)**2) for k in range(1,int(4500/note)+1)]
        def sing(t):
            ph[0]+=tau*note*(1-.09*math.exp(-t*14)+.018*math.sin(tau*5.5*t))/RATE; return .16*min(1,t*30,(length-t)*30)*sum(a*math.sin(k*ph[0]) for k,a in enumerate(amp,1))
        put(at,length,sing); at+=length; n+=1
        if n%6==0: at+=.5
    return x
print("== where the singing starts")
t=time.time(); a=upload(c,S,"sung-t116.mp3",mp3(song(45,14),RATE,"Sung")); b=upload(c,S,"played-t116.mp3",mp3(song(45,-1),RATE,"Played")); print(f"   two songs made in {time.time()-t:.0f} s"); know=lambda m: c.get(M(m["id"])+"/singing")
check("nobody knows yet",know(a)["at"] is None and know(a)["from"]=="",know(a)); t=time.time(); r=c.post(M(a["id"])+"/singing"); took=time.time()-t; check("heard in the sound",c.status==200 and abs(r["at"]-14)<1 and know(a)["from"]=="sound",r); print(f"   at 14 s, heard at {r['at']:.2f} s, in {took:.1f} s of work for 45 s of sound"); r=c.post(M(b["id"])+"/singing"); check("nobody sings",r["at"]<0 and know(b)=={"at":None,"from":"sound","start":know(b)["start"]},(r,know(b)))
c.put(M(a["id"]),{"lyrics":"[00:00.00]T116 - Sung\n[00:13.50]La la la\n[00:20.00]La la"}); k=know(a); check("the lyrics know better",k["at"]==13.5 and k["from"]=="lyrics",k)
r=c.put(M(a["id"])+"/singing",{"vocals":12.5}); check("by hand: it wins",c.status==200 and know(a)["at"]==12.5 and know(a)["from"]=="hand",r); c.put(M(a["id"])+"/singing",{"vocals":-1}); check("by hand: nobody sings",know(a)["at"] is None and know(a)["from"]=="hand",know(a)); r=c.put(M(a["id"])+"/singing",{"vocals":500}); check("not beyond the end",c.status==400,(c.status,r)); c.put(M(a["id"])+"/singing",{"vocals":None}); check("back to the lyrics",know(a)["from"]=="lyrics",know(a))
c.put(M(a["id"]),{"cue_in":3}); check("counted from where the track starts on air",know(a)["start"]==3 and know(a)["at"]==13.5,know(a)); c.put(M(a["id"]),{"cue_in":None}); x=C(); x.get(M(a["id"])+"/singing"); check("not without signing in",x.status==401); x.put(M(a["id"])+"/singing",{"vocals":1}); check("  nor change it",x.status==401)

print("== in the whole library")
L=lambda k="heard": c.get(f"{S}/media/singing?kind={k}&limit=100"); c.post(S+"/media/singing/search",{"mode":"nonsense"}); check("a mode that does not exist",c.status==400)
t=time.time(); c.post(S+"/media/singing/search",{"mode":"once"}); h=wait(lambda: (lambda s: s["mode"]=="" and s["done"]==s["total"] and s)(L()["search"]),240,1); check("all heard, then it stops by itself",h,L()["search"]); h=h or L()["search"]; print(f"   {h['total']} tracks, {time.time()-t:.0f} s; right in {h['right']} of {h['checked']} that somebody else knows"); check("it says how often it is right",h["checked"]>=1 and h["right"]>=1,h)
check("the lists",any(x["id"]==a["id"] for x in L("lyrics")["rows"]) and any(x["id"]==b["id"] for x in L("nobody")["rows"]),[(k,L(k)["total"]) for k in ("heard","nobody","hand","lyrics")])

print("== the host on air")
voices.start(c,S); note=lambda hz,s,v: [v*math.sin(2*math.pi*hz*i/RATE) for i in range(int(s*RATE))]; HOST=c.get(S)["host"]
def track(name,sings,long=40): # the music is a note of 300 Hz, who sings one of 3000
    x=note(300,long,.25); o=int(sings*RATE)
    for i in range(o,len(x)): x[i]+=.25*math.sin(2*math.pi*3000*i/RATE)
    m=upload(c,S,name+".mp3",mp3(x,RATE,name)); c.put(M(m["id"])+"/singing",{"vocals":sings}); wait(lambda: c.get(M(m["id"])).get("loudness") is not None,30); return m
def air(m,talk,link=0,**k):
    """Seconds of the stream with the voice, the music, the singing, and how loud they are (dB) in every fiftieth."""
    voices.sound.append(wav(note(1200,talk,.4),RATE)); c.put(S,{"host":{**HOST,"enabled":True,"voice":VOICE,"every":50,"days":[],"after":False,"before":False,"station":False,"clock":False,"requests":False,"over":3,"vocals":True,**k}})
    c.post(f"{M(FILL['id'])}/queue?when=now"); time.sleep(4); c.delete(S+"/queue"); c.post(f"{M(m['id'])}/queue?when=next"); v=None
    if link: # recorded in the Studio, for the point between two tracks
        c.post(f"{M(FILL['id'])}/queue?when=next"); v=c.req("POST",f"{S}/voice?title=Link+T116&over={link}&after={c.get(S+'/queue')[0]['id']}",raw=wav(note(1200,talk,.4),RATE)); assert c.status==200,v; c.post(S+"/skip")
    else: c.post(S+"/host/play"); assert c.status==200,c.status
    check("  the voice, then the track",wait(lambda: [x.get("media_id") for x in c.get(S+"/queue")[:2]]==[v and v["id"],m["id"]],15),[(x["title"],x.get("media_id")) for x in c.get(S+"/queue")[:3]]); time.sleep(4)
    p=subprocess.Popen(["ffmpeg","-v","error","-y","-t",str(talk+30),"-i",f"http://{HOST_}:8080/listen/demo/radio.mp3","-ac","1","-ar","12000","-f","s16le","/tmp/air.raw"]); time.sleep(3); c.post(S+"/skip"); p.wait(90)
    x=array.array("h",open("/tmp/air.raw","rb").read()); w=240; out=[]
    for o in range(0,len(x)-w,w):
        row=[]
        for hz in (1200,300,3000):
            q=2*math.cos(2*math.pi*hz/12000); s1=s2=0.0
            for v in x[o:o+w]: s1,s2=v/32768+q*s1-s2,s1
            row.append(10*math.log10(max(1e-9,(s1*s1+s2*s2-q*s1*s2)*4/w/w)))
        out.append(row)
    return out
import lib; HOST_=lib.HOST
def times(r):
    top=max(x[0] for x in r); v=[i for i,x in enumerate(r) if x[0]>top-12 and x[0]>-40]
    if not v: return None
    first,last=v[0]/50,(v[-1]+1)/50; full=max(x[2] for x in r[v[0]:]); s=next(i for i in range(v[0],len(r)) if r[i][2]>full-25 and all(y[2]>full-25 for y in r[i:i+10]))/50
    m=next((i for i in range(v[0],len(r)) if r[i][1]>-45 and all(y[1]>-45 for y in r[i:i+10])),0)/50; at=lambda sec,k: sum(y[k] for y in r[int(sec*50):int(sec*50)+10])/10
    return {"talks":round(last-first,2),"music after":round(m-first,2),"left before the singing":round(s-last,2),"music under the voice, dB below its full level":round(at(s+5,1)-at(last-1.8,1),1) if last-m-first>3 or m<last-2 else None,"singing, dB below its level":round(full-at(s+.1,2),1),"voice minus music, dB, from 5 s before its end":[round(at(last-k,0)-at(last-k,1)) for k in (5,4,3,2,1.5,1,.6,.3)]}
FILL=None
if not voices.said and not voices.sound and c.get(S+"/voices")["on"] and not os.path.exists("/bots/token"): print("   the voice is the real one: this part is not tried")
else:
    FILL=upload(c,S,"Fill T116.mp3",mp3(note(500,300,.2),RATE,"Fill T116"))
    for name,talk,sings,want in (("Long talk T116",12,8,"in time"),("Short talk T116",5,15,"early"),("Sings at once T116",5,0.3,"apart")):
        m=track(name,sings); r=times(air(m,talk,lines=[name])); print("  ",name,r); ok_=r and (0<=r["left before the singing"]<1.2 if want=="in time" else r["left before the singing"]>5 if want=="early" else r["left before the singing"]>-.1)
        check(f"a talk of {talk} s before a track that sings at {sings} s: {want}",ok_,r); check("  all its words are heard",r and abs(r["talks"]-talk)<.5,r)
    m=track("Unknown T116",8); c.put(M(m["id"])+"/singing",{"vocals":None}); r=times(air(m,10,lines=["Nobody knows"])); print("   nobody knows:",r); check("nobody knows where it starts: the last 3 seconds over the music, as always",r and 4<r["left before the singing"]<6.5,r)
    m=track("After a link T116",10); r=times(air(m,9,link=6)); print("   a recorded link, 6 s over the track:",r); check("a recorded link stays over the track as long as it was told",r and abs(r["left before the singing"]-4)<.5,r)
c.put(S,{"host":HOST}); c.delete(S+"/queue"); ids=[m["id"] for m in c.get(S+"/media?flat=1&limit=500&q=T116")["files"]]; c.post(S+"/media/batch",{"do":"delete","ids":ids}); done()
