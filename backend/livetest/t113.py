"""The joints between the tracks, heard before they go on air: what you hear is what the station does, what somebody fixes holds on air too, and an overlap longer than the crossfade is as long as it says."""
from lib import *
import array, datetime as D, math, subprocess, threading, uuid
c=admin(); T="/tmp/t113"; os.makedirs(T,exist_ok=True)
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    for x in c.get("/api/stations"):
        if x["short_name"].startswith("t113"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
    for u in c.get("/api/users"):
        if u["email"].startswith("t113"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T113"): c.delete(f"/api/roles/{r['id']}")
clean(); st=c.post("/api/stations",{"name":"T113 joints"}); S="/api/stations/"+st["short_name"]; J=S+"/joints"
# Each track is a note of its own, so that where one ends and the other begins can be measured.
HZ={"Ann":300,"Bob":520,"Cat":900,"Dan":1500}
def up(name):
    f=f"{T}/{name}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine={HZ[name]}:d=40","-af","volume=-3dB","-b:a","96k","-metadata",f"title={name}","-metadata",f"artist=The {name}s",f],check=True)
    b=open(f,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name+".mp3","dir":"T113"}),raw=b); assert c.status==200,(c.status,r); return (r.get("media") or r)["id"]
M={n:up(n) for n in HZ}
for p in c.get(S+"/playlists"): c.delete(f"{S}/playlists/{p['id']}")
p=c.post(S+"/playlists",{"name":"In order","type":"default","order":"sequential","is_enabled":True}); c.post(S+f"/playlists/{p['id']}/songs",{"ids":list(M.values())},want=200)
s=c.get(S); s["broadcast"].update(crossfade_type="normal",crossfade_seconds=3,processing="none",auto_cue=False,loudness_enabled=False); c.put(S,s,want=200); c.post(S+"/restart"); wait(lambda: c.get(S+"/overview")["status"]["running"])
morning=(D.datetime.now(D.timezone.utc)+D.timedelta(1)).strftime("%Y-%m-%dT08:00:00Z"); joints=lambda q="&minutes=60": c.get(f"{J}?from={morning}{q}"); pair=lambda l,a,b: next((x for x in l if x["from"]["title"]==a and x["to"]["title"]==b),None)
def notes(f,rate=8000,step=.05):
    """How loud each note is, twenty times a second, in dB."""
    a=array.array("h",subprocess.run(["ffmpeg","-v","error","-i",f,"-ac","1","-ar",str(rate),"-f","s16le","-"],capture_output=True).stdout); n=int(rate*step); out={k:[] for k in HZ}
    for k,hz in HZ.items():
        w=2*math.cos(2*math.pi*hz/rate)
        for i in range(0,len(a)-n,n):
            x=y=0.0
            for v in a[i:i+n]: x,y=v+w*x-y,x
            out[k].append(10*math.log10((x*x+y*y-w*x*y)/(n*n/4)/(32768**2)+1e-12))
    return out
def together(l,a,b,step=.05,low=-34):
    """Seconds in which the two notes of the first joint between them are both heard; less than zero is a hole."""
    A=[v>max(l[a])+low for v in l[a]]; B=[v>max(l[b])+low for v in l[b]]
    for i in range(1,len(B)):
        if B[i] and not B[i-1] and any(A[max(0,i-20):i+1]):
            e=i
            while e<len(A) and A[e]: e+=1
            while e>0 and not A[e-1]: e-=1
            return round((e-i)*step,2)
def begins(l,k,step=.05,low=-34): return [i*step for i in range(1,len(l[k])) if l[k][i]>max(l[k])+low and max(l[k][max(0,i-20):i])<=max(l[k])+low]
def heard(path,name):
    b=c.get(path); ok=c.status==200 and isinstance(b,bytes); open(f"{T}/{name}","wb").write(b if ok else b""); return f"{T}/{name}" if ok else None
length=lambda f: float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0",f],capture_output=True,text=True).stdout.strip() or 0)
sound=lambda a,b,q="": f"{J}/sound?from={M[a]}&to={M[b]}{q}"

print("== the joints of tomorrow")
l=joints(); check("each pair of the playlist, once, with how many times they meet",c.status==200 and {(x["from"]["title"],x["to"]["title"]) for x in l}=={("Ann","Bob"),("Bob","Cat"),("Cat","Dan"),("Dan","Ann")} and len(l)==4 and all(20<=x["times"]<=30 for x in l),l); x=pair(l,"Ann","Bob"); check("with the crossfade of the station",x and x["long"]==3 and x["how"]=="usual" and not x["fixed"],x)
t0=time.time(); f=heard(sound("Ann","Bob"),"a.mp3"); took=time.time()-t0; check("it can be heard",f,c.status); n=notes(f); t=together(n,"Ann","Bob"); print(f"     made in {took:.1f} s, {length(f):.1f} s long, together for {t} s"); check("eight seconds before, eight after",18<=length(f)<=20,length(f)); check("together for three seconds, two of them fading",1.7<=t<=3.1,t); usual=t
t0=time.time(); heard(sound("Ann","Bob"),"a2.mp3"); check("the second time it is there already",time.time()-t0<1,time.time()-t0)
r=[]; th=[threading.Thread(target=lambda q: r.append((lambda k: (setattr(k,"ck",c.ck),k.get(q),k.status)[2])(C())),args=(sound(a,b),)) for a,b in (("Bob","Cat"),("Cat","Dan"),("Dan","Ann"),("Ann","Cat"))]; [x.start() for x in th]; [x.join() for x in th]; check("four people at the same time",r==[200]*4,r)

print("== with every kind of sound")
was=c.get(S)["broadcast"]
def level(f):
    """The quietest second of a file, in dB: a filter that breaks is silent from some point on."""
    p=subprocess.run(["ffmpeg","-v","error","-i",f,"-ac","1","-ar","8000","-f","s16le","-"],capture_output=True); a=array.array("h",p.stdout); return min(round(20*math.log10(max(1,math.sqrt(sum(x*x for x in a[i:i+8000])/8000))/32768),1) for i in range(0,len(a)-8000,8000))
for p in ("soft","radio","voice","ear"):
    c.put(S,{"broadcast":{**was,"processing":p}}); f=heard(sound("Ann","Bob"),p+".mp3"); l=level(f) if f else None; check("heard with the sound: "+p,f and l>-45,l)
c.put(S,{"broadcast":was})

print("== tried before it is kept")
f=heard(sound("Ann","Bob","&out=35&in=4&long=8"),"b.mp3"); t=together(notes(f),"Ann","Bob") if f else None; check("longer than the crossfade, and truly so",t and 6<=t<=8.2,t); tried=t; check("nothing was kept",pair(joints(),"Ann","Bob")["long"]==3 and c.get(J+"/fixed")==[])
f=heard(sound("Ann","Bob","&out=40&in=0&long=0"),"c.mp3"); t=together(notes(f),"Ann","Bob") if f else None; check("one after the other, without a hole",t is not None and -.15<=t<=.15,t)

print("== what is refused")
fix=lambda a,b,**k: c.post(J+"/fixed",{"from_id":M.get(a,999999),"to_id":M.get(b,999999),"out":40,"in":0,"long":3,**k})
for name,k in (("longer than the tracks",{"long":25}),("less than nothing",{"long":-1}),("it ends before it begins",{"out":1}),("it starts when it is over",{"in":39}),("words",{"out":"late"})): e=fix("Ann","Bob",**k); check(name,c.status==400 and e.get("error"),(c.status,e))
fix("Ann","Nobody"); check("a track that is not there",c.status==404,c.status); c.get(sound("Ann","Bob","&out=nan&in=0&long=1")); a=c.status; c.get(sound("Ann","Bob","&out=x&in=0&long=1")); check("numbers that are not numbers",(a,c.status)==(400,400),(a,c.status))
o=c.get("/api/stations/demo/media?flat=1&limit=5")["files"][0]["id"]; c.get(f"{J}/sound?from={o}&to={M['Ann']}"); check("nor one of another station",c.status==404,c.status); check("nothing was kept",c.get(J+"/fixed")==[])
v=C(); v.get(f"{J}?from={morning}"); a=v.status; ro=c.post("/api/roles",{"name":"T113 eyes","stations":[{"station_id":st["id"],"actions":["view"]}]}); c.post("/api/users",{"name":"Eyes","email":"t113-eyes@example.test","password":"sample-T113-2026","role_ids":[ro["id"]]}); v.post("/api/auth/login",{"email":"t113-eyes@example.test","password":"sample-T113-2026"})
v.get(f"{J}?from={morning}"); b=v.status; v.get(sound("Ann","Bob")); d=v.status; v.post(J+"/fixed",{"from_id":M["Ann"],"to_id":M["Bob"],"out":40,"in":0,"long":1}); check("who can only look reads the list, and no more",(a,b,d,v.status)==(401,200,403,403),(a,b,d,v.status))
ro2=c.post("/api/roles",{"name":"T113 lists","stations":[{"station_id":st["id"],"actions":["view","playlists"]}]}); c.post("/api/users",{"name":"Lists","email":"t113-lists@example.test","password":"sample-T113-2026","role_ids":[ro2["id"]]}); v.post("/api/auth/login",{"email":"t113-lists@example.test","password":"sample-T113-2026"}); v.post(J+"/fixed",{"from_id":M["Ann"],"to_id":M["Bob"],"out":40,"in":0,"long":1,"always":True}); check("who cannot touch the tracks cannot change them for good",v.status==403,v.status)

print("== fixed, and on air")
r=fix("Ann","Bob",out=35,**{"in":4},long=8); check("kept",c.status==200 and len(r)==1 and r[0]["from_title"]=="Ann" and r[0]["long"]==8,r); x=pair(joints(),"Ann","Bob"); check("the list says so",x["how"]=="hand" and x["fixed"] and x["long"]==8 and x["from"]["out"]==35 and x["to"]["in"]==4,x)
m=c.get(f"{S}/media/{M['Cat']}"); m["start_next"]=28; c.put(f"{S}/media/{M['Cat']}",m,want=200); x=pair(joints(),"Cat","Dan"); check("a track that says where the next one starts",12<=x["long"]<=12.1 and x["how"]=="usual",x)
mount=c.get(S+"/mounts")[0]["name"].strip("/"); c.delete(S+"/queue"); time.sleep(2)
subprocess.run(["ffmpeg","-y","-v","error","-i",f"http://{HOST}:8000/listen/{st['short_name']}/{mount}","-t","250","-c","copy",T+"/air.mp3"],timeout=300); n=notes(T+"/air.mp3"); a,d=together(n,"Ann","Bob"),together(n,"Bob","Cat"); b=next((round(y-x,1) for x in begins(n,"Cat") for y in begins(n,"Dan") if 0<y-x<40),None); print(f"     on air: fixed {a} s, usual {d} s; Dan begins {b} s after Cat")
check("on air it is the one that was fixed, as it was heard",a and abs(a-tried)<=.3,(a,tried)); check("the next one starts where the track asks",b and 27.5<=b<=28.5,b); check("the others are as always, as they were heard",d and abs(d-usual)<=.3,(d,usual))

print("== always, back to automatic, and undone")
r=fix("Dan","Ann",out=38,**{"in":2},long=5,always=True); d,a=c.get(f"{S}/media/{M['Dan']}"),c.get(f"{S}/media/{M['Ann']}"); check("the tracks themselves have changed",d["cue_out"]==38 and d["start_next"]==33 and a["cue_in"]==2 and len(r)==1,(d["cue_out"],d["start_next"],a["cue_in"],r)); x=pair(joints(),"Dan","Ann"); check("so it holds with no joint of its own",x["long"]==5 and not x["fixed"],x)
def undo(): a=next(x for x in c.get(S+"/activity?limit=10")["rows"] if x.get("change")); c.post(f"/api/changes/{a['change']}/undo",{}); return c.status
check("undone, they are as before",undo()==200 and c.get(f"{S}/media/{M['Dan']}")["cue_out"] is None and c.get(f"{S}/media/{M['Ann']}")["cue_in"] is None)
i=c.get(J+"/fixed")[0]["id"]; r=c.delete(f"{J}/fixed/{i}"); check("back to automatic",r==[] and pair(joints(),"Ann","Bob")["how"]=="usual",r); check("undone, it is fixed again",undo()==200 and pair(joints(),"Ann","Bob")["how"]=="hand"); c.delete(f"{J}/fixed/999999"); check("one that is not there",c.status==404,c.status)
c.post(S+"/media/batch",{"do":"delete","ids":[M["Bob"]]}); check("a track that is deleted takes its joints away",c.get(J+"/fixed")==[] and joints() and c.status==200)

print("== without crossfades")
s=c.get(S); s["broadcast"]["crossfade_type"]="none"; c.put(S,s,want=200); l=joints(); check("one after the other",l and all(x["how"]=="apart" and x["long"]==0 for x in l),l[:1]); f=heard(sound("Ann","Cat"),"d.mp3"); t=together(notes(f),"Ann","Cat") if f else None; check("heard like that too",t is not None and -.2<=t<=.15,t)
c.get(f"{J}?from=soon"); a=c.status; c.get(f"{J}?from=2031-01-01T08:00:00Z"); check("a day that is not a day, or too far",(a,c.status)==(400,400),(a,c.status))
clean(); done()
