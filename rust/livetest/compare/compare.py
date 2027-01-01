"""The same music, in the same order, from 1.x and from 2.0: what a listener receives, one next to the other."""
from lib import *
import numpy as np, uuid
RATE=48000; HOSTS=sys.argv[1:3]
def ff(*a,**k): return subprocess.run(["ffmpeg","-y","-v","error",*a],check=True,**k)
def make(): # five pieces that can be told apart by a whistle, each at its own height: chords with a beat, at different volumes, one with silence at both ends
    rng=np.random.default_rng(4); out=[]
    for i,(base,vol,sec) in enumerate(((220,.5,24),(262,.12,22),(311,.7,26),(370,.3,21),(440,.5,23))):
        t=np.arange(sec*RATE)/RATE; s=sum(np.sin(2*np.pi*base*k*t+k)/k for k in (1,2,3,5))+.25*np.sin(2*np.pi*(3100+400*i)*t); s*=.6+.4*np.exp(-((t*2)%1)*6); s+=rng.normal(0,.05,len(t))
        s*=vol/np.max(np.abs(s)); s[:480]*=np.linspace(0,1,480); s[-480:]*=np.linspace(1,0,480)
        if i==3: s=np.concatenate([np.zeros(RATE),s,np.zeros(2*RATE)])
        f=f"/tmp/cmp{i}.flac"; ff("-f","f32le","-ar",str(RATE),"-ac","1","-i","-","-ac","2","-metadata",f"title=Piece {i}","-metadata","artist=Compare",f,input=s.astype("<f4").tobytes()); out.append((f,3100+400*i))
    return out
def setup(host,pieces,cross,kind,comp):
    c=C(host); r=c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":PW,"timezone":"Europe/Rome","demo":False}); c=admin(host)
    st=c.post("/api/stations",{"name":"Compare","short_name":"compare"}); S="/api/stations/compare"
    if c.status!=201: c.delete(S+"?files=1&confirm=compare"); c.post("/api/stations",{"name":"Compare","short_name":"compare"})
    b=c.get(S)["broadcast"]; c.put(S,{"broadcast":{**b,"crossfade_type":kind,"crossfade_seconds":cross,"duplicate_window":0,"processing":comp}})
    for f,_ in pieces:
        b=open(f,"rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":os.path.basename(f)}),raw=b)
    e=time.time()+60; m=[]
    while time.time()<e and (len(m)<len(pieces) or any(not x["length"] for x in m)): time.sleep(1); m=c.get(S+"/media")["files"]
    for p in c.get(S+"/playlists"): c.delete(f"{S}/playlists/{p['id']}")
    p=c.post(S+"/playlists",{"name":"All","type":"default","order":"sequential","is_enabled":True,"weight":5}); c.post(f"{S}/playlists/{p['id']}/songs",{"ids":[x["id"] for x in sorted(m,key=lambda x:x["path"])]})
    time.sleep(10); c.post(S+"/restart"); return c,S
def record(host,sec):
    h=http.client.HTTPConnection(host,8080,timeout=30); h.request("GET","/listen/compare/radio.mp3"); r=h.getresponse(); t=time.time(); b=b""
    while time.time()-t<sec: b+=r.read1(65536)
    return np.frombuffer(subprocess.run(["ffmpeg","-v","error","-i","-","-f","f32le","-ar",str(RATE),"-ac","1","-"],input=b,capture_output=True).stdout,"<f4")
STEP=RATE//20
def notes(x,pieces): # how loud each piece is, twenty times a second: its own whistle
    n=len(x)//STEP; w=np.hanning(4*STEP); out=np.zeros((len(pieces),n))
    for j in range(n-4):
        s=np.abs(np.fft.rfft(x[j*STEP:(j+4)*STEP]*w)); 
        for i,(_,high) in enumerate(pieces): k=round(high*4*STEP/RATE); out[i,j]=s[k-1:k+2].max()
    return out
def loud(x): 
    p=subprocess.run(["ffmpeg","-v","info","-f","f32le","-ar",str(RATE),"-ac","1","-i","-","-af","ebur128","-f","null","-"],input=x.astype("<f4").tobytes(),capture_output=True).stderr.decode(); return float(p.split("I:")[-1].split()[0])
def study(x,pieces):
    m=notes(x,pieces); top=m.max(1,keepdims=True); on=m>top*.05; seq=[]; j=0; n=m.shape[1]
    best=(m/top).argmax(0); cuts=[k for k in range(1,n) if best[k]!=best[k-1] and k>40 and np.all(best[k:k+20]==best[k])]
    for a,b in zip(cuts,cuts[1:]):
        i=best[a+20]; o=np.arange(max(0,a-300),min(n,b+300)); s=[k for k in o if on[i,k]]
        seq.append({"piece":int(i),"starts":s[0]/20,"ends":s[-1]/20,"loud":loud(x[(a+60)*STEP:(b-60)*STEP]),"fade":m[i]/top[i]})
    return seq
pieces=make(); all_={}
for name,cross,kind,comp in (("normal crossfade, 4 s",4,"normal","none"),("smart crossfade, 3 s, sound for the radio",3,"smart","radio"),("no crossfade, soft sound",0,"none","soft")):
    print("==",name); r=[]
    for host in HOSTS: c,S=setup(host,pieces,cross,kind,comp)
    time.sleep(12); rec=[None,None]
    import threading
    ts=[threading.Thread(target=lambda i=i: rec.__setitem__(i,record(HOSTS[i],150))) for i in (0,1)]; [t.start() for t in ts]; [t.join() for t in ts]
    a,b=(study(x,pieces) for x in rec); np.save(f"/tmp/{kind}0.npy",rec[0]); np.save(f"/tmp/{kind}1.npy",rec[1])
    print(f"   {'piece':>5} {'1.x: LUFS':>10} {'2.0: LUFS':>10} {'1.x: heard':>11} {'2.0: heard':>11} {'1.x: overlap':>13} {'2.0: overlap':>13}")
    def table(s): return {p["piece"]:(p["loud"],p["ends"]-p["starts"],(p["ends"]-q["starts"]) if q else None) for p,q in zip(s,s[1:])} # the last one may have been cut
    ta,tb=table(a),table(b); f=lambda v,n: f"{v:>{n}.2f}" if v is not None else " "*(n-1)+"-"
    for i in sorted(set(ta)&set(tb)): print("  ",f"{i:>5}",f(ta[i][0],10),f(tb[i][0],10),f(ta[i][1],11),f(tb[i][1],11),f(ta[i][2],13),f(tb[i][2],13))
    d=[abs(ta[i][0]-tb[i][0]) for i in set(ta)&set(tb)] if comp=="none" else [abs(loud(rec[0])-loud(rec[1]))]; check("as loud, within 1 dB",d and max(d)<1,d)
    d=[abs(ta[i][2]-tb[i][2]) for i in set(ta)&set(tb) if None not in (ta[i][2],tb[i][2])]; check("the same overlap, within half a second",d and max(d)<.5,d)
    print("    peak:",*(f"{np.max(np.abs(x)):.3f}" for x in rec),"  whole: ",*(f"{loud(x):.2f} LUFS" for x in rec))
done()
