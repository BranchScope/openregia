"""t175.py: a long recording in installments. It is divided in the pauses or at its chapters; each day a part goes on air at its hour, after a
voice that says what happened before; what was interrupted goes on from there, and the file on air is replaced by the next part."""
from lib import *
import voices, datetime, zoneinfo
from voices import VOICE, upload, wait, seconds
c=admin(); S="/api/stations/demo"; N=S+"/serials"; utc=datetime.timezone.utc
for x in c.get(N): c.delete(f"{N}/{x['id']}")
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start")
wait(lambda: c.get(S+"/overview")["status"]["running"]); voices.start(c,S)
one=lambda i: c.get(f"{N}/{i}")
line=lambda: c.get(S+"/reports/timeline?jingles=1").get("rows",[])

print("== a book to read: six minutes, a long pause at two and at four")
words=" ".join(f"Chapter talk number {n}, the ship sails on and the captain looks at the sea." for n in range(40))
subprocess.run(["espeak-ng","-v","en-us","-s","150","-w","/tmp/talk.wav",words],check=True)
def book(f,meta="",tail=0):
    open("/tmp/book.meta","w").write(";FFMETADATA1\ntitle="+f+"\nartist=T175 reader\n"+meta)
    g="".join(f"[0:a]atrim={k*5}:{k*5+d},asetpts=N/SR/TB,aresample=44100[t{k}];anullsrc=r=44100:cl=mono,atrim=0:3[s{k}];" for k,d in enumerate((117,119,118+tail)))
    subprocess.run(["ffmpeg","-v","error","-y","-i","/tmp/talk.wav","-i","/tmp/book.meta","-filter_complex",g+"[t0][s0][t1][s1][t2][s2]concat=n=6:v=0:a=1[o]","-map","[o]","-map_metadata","1","-map_chapters","1","-b:a","96k",f"/tmp/{f}.mp3"],check=True)
    return upload(c,S,f+".mp3",open(f"/tmp/{f}.mp3","rb").read(),"T175")
m=book("T175 voyage"); CUTS=(117,239)
short=upload(c,S,"T175 short.mp3",voices.tone(20,311),"T175")
r=c.post(N,{"media_id":short["id"],"minutes":2}); check("something short is refused",c.status==400,r); r=c.post(N,{"media_id":999999}); check("one that is not there",c.status==400,r)
x=c.post(N,{"media_id":m["id"],"minutes":2}); check("it starts to divide",c.status==200 and x["state"]=="dividing",x); K=x["id"]
x=wait(lambda: (lambda y: y if y["state"]!="dividing" else None)(one(K)),60); p=x["parts"]; check("three parts",x["state"]=="ready" and len(p)==3,(x["state"],x["error"],p))
check("cut inside the pauses",all(a<=q["to"]<=a+3 for q,a in zip(p,CUTS)),p); check("one after the other, to the end",p[0]["from"]==0 and all(a["to"]==b["from"] for a,b in zip(p,p[1:])) and abs(p[-1]["to"]-x["length"])<.1,p); check("nothing goes on air by itself",not x["is_on"] and not x["playlist_id"],x)

print("== chapters")
b=book("T175 chapters","".join(f"[CHAPTER]\nTIMEBASE=1/1000\nSTART={a}\nEND={e}\ntitle={t}\n" for a,e,t in ((0,60000,"The harbor"),(60000,118000,"The storm"),(118000,368000,"The island"))),tail=7)
y=c.post(N,{"media_id":b["id"],"minutes":2}); y=wait(lambda: (lambda z: z if z["state"]!="dividing" else None)(one(y["id"])),60); check("it finds them",[z["title"] for z in y["marks"]]==["The harbor","The storm","The island"],y["marks"])
y=c.post(f"{N}/{y['id']}/divide",{"by_chapters":True}); check("a chapter each time",[z["title"] for z in y["parts"]]==["The harbor","The storm","The island"],y["parts"]); y=c.post(f"{N}/{y['id']}/divide",{"minutes":1,"by_chapters":False}); check("or shorter parts",len(y["parts"])>=5,y["parts"])
c.delete(f"{N}/{y['id']}"); check("deleted, and the recording stays",c.status==200 and c.get(f"{S}/media/{b['id']}")["id"]==b["id"])

print("== its parts can be changed")
U=f"{N}/{K}"; bad=lambda l: (c.put(U,{"parts":l}),c.status)[1]
check("a hole is refused",bad([p[0],p[2]])==400); check("and a piece that is missing",bad(p[:2])==400); check("and nothing at all",bad([])==400); check("an hour that does not exist",(c.put(U,{"time":2570}),c.status)[1]==400); check("a voice that does not exist",(c.put(U,{"voice":"nobody"}),c.status)[1]==400)
p[0].update(title="The departure",recap="The ship leaves the harbor at dawn."); x=c.put(U,{"parts":p}); check("a title and what happens",x["parts"][0]["recap"]==p[0]["recap"],x)

print("== on air at its hour")
tz=zoneinfo.ZoneInfo(c.get(S)["timezone"])
def soon(least):
    t=datetime.datetime.now(tz)+datetime.timedelta(seconds=least); t=(t+datetime.timedelta(minutes=1)).replace(second=0,microsecond=0); return t,t.hour*100+t.minute
on=lambda: c.get(S+"/overview")["nowplaying"]
air=lambda t: wait(lambda: t in (on().get("now") or {}).get("title",""),210,1)
t,h=soon(50); said=len(voices.said); x=c.put(U,{"time":h,"days":[],"voice":VOICE,"is_on":True}); check("turned on",c.status==200 and x["is_on"],x)
x=wait(lambda: (lambda z: z if z["file_id"] and z["state"]=="ready" else None)(one(K)),60); check("the first part is ready",x and x["next"]==0 and datetime.datetime.fromisoformat(x["next_at"].replace("Z","+00:00"))==t,x)
check("the voice says the title and the number",(not voices.said[said:] or any("Part 1 of 3" in s and "The departure" in s for s in voices.said[said:])),voices.said[said:]); f=c.get(f"{S}/media/{x['file_id']}"); check("the voice and then the part",f["path"].startswith("Installments/") and p[0]["to"]+2<f["length"]<p[0]["to"]+20,(f["path"],f["length"]))
pub=json.dumps(C().get("/api/public/demo/schedule")); check("the schedule knows it","T175 voyage" in pub,pub[:300])
check("the last day is two days later",(datetime.datetime.fromisoformat(x["ends_at"].replace("Z","+00:00"))-t).days==2,x["ends_at"])
print("   it waits for",t.strftime("%H:%M")); check("on air at its time",air("part 1 of 3") and (datetime.datetime.now(tz)-t).total_seconds()<45,on().get("now"))
time.sleep(45); c.post(S+"/skip"); x=wait(lambda: (lambda z: z if z["at"]>0 and z["state"]=="ready" and z["made_at"] else None)(one(K)),150,2); check("interrupted: the same part, from there",x and x["next"]==0 and 10<x["at"]<50,(one(K)["at"],one(K)["state"])); g=c.get(f"{S}/media/{x['file_id']}"); check("the file has only what is left",g["id"]==f["id"] and g["length"]<f["length"]-10,(f["length"],g["length"]))
check("the voice says that it goes on",not voices.said or any("where we stopped" in s for s in voices.said),voices.said[-3:]); time.sleep(5); check("and it does not start again today","part 1 of 3" not in (on().get("now") or {}).get("title",""),on().get("now")) # the recording itself is music like the rest

print("== the next one, with what happened before")
t,h=soon(50); said=len(voices.said); x=c.put(U,{"next":1,"time":h}); check("another part by hand",x["next"]==1 and x["at"]==0,x); x=wait(lambda: (lambda z: z if z["state"]=="ready" and z["made_at"] else None)(one(K)),60); check("with what happened before",not voices.said[said:] or any("Previously" in s and "harbor at dawn" in s for s in voices.said[said:]),voices.said[said:])
check("on air",air("part 2 of 3")); x=wait(lambda: (lambda z: z if z["next"]==2 and z["state"]=="ready" and z["made_at"] else None)(one(K)),260,3); check("heard to the end: the next one is ready",x and x["at"]==0,(one(K)["next"],one(K)["state"],one(K)["error"]))
c.put(U,{"next":3,"is_on":False}); r=c.put(U,{"is_on":True}); check("after the last one it cannot be turned on",c.status==400,r)

print("== who can, and the end")
r=C(); r.get(N); check("who is not signed in",r.status==401,r.status); c.get(f"{N}/999999"); check("one that is not there",c.status==404,c.status)
x=one(K); c.delete(U); check("deleted",c.status==200 and not c.get(N)); c.get(f"{S}/media/{x['file_id']}"); check("with the file that was on air",c.status==404,c.status); c.get(f"{S}/playlists/{x['playlist_id']}"); check("and its hour",c.status==404,c.status); check("the recording stays",c.get(f"{S}/media/{m['id']}")["id"]==m["id"])
c.post(S+"/media/batch",{"action":"delete","dirs":["T175"]}); done()
