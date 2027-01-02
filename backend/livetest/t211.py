"""Old recordings: a tape with two days on it, hum at 51.5 Hz because it ran too fast, hiss, clicks and a side lower than the other. It is mended, divided, dated by what is said, confirmed by a person, and found in the words and in the memory. And the other ways it can go."""
from lib import *
import http.server, threading, urllib.request, subprocess, uuid, array, math, random
c=admin(); MODEL={"ggml-base-q5_1.bin":59707625,"ggml-small-q5_1.bin":190085487}
class Files(http.server.BaseHTTPRequestHandler): # the place of the models
    def do_GET(s):
        n=s.path[1:]; p="/updates/"+n # kept from one round to the next
        if not os.path.exists(p) or os.path.getsize(p)!=MODEL[n]: urllib.request.urlretrieve("https://huggingface.co/ggerganov/whisper.cpp/resolve/main/"+n,p)
        s.send_response(200); s.send_header("Content-Length",str(MODEL[n])); s.end_headers()
        with open(p,"rb") as f:
            while b:=f.read(1<<20): s.wfile.write(b)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9109),Files).serve_forever,daemon=True).start()
def wait(f,t=60,every=.5): # with t of some minutes where the work steps aside: it waits while the computer is busy with something else
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def ff(*a): r=subprocess.run(["ffmpeg","-v","error","-y",*a],capture_output=True,text=True); assert r.returncode==0,r.stderr[-400:]
long=lambda f: float(subprocess.run(["ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0",f],capture_output=True,text=True).stdout)

print("== a tape made here")
one=["Good morning. Today is Sunday, the third of May, nineteen eighty-seven. This is the breakfast show from the old harbor.","My neighbor Gertrude has a garden full of tomatoes, and she gives them to everybody in the street.","The mayor says that the new bridge will open in September, after eleven years of work and a lot of patience.","We will hear the children of the village school, who wrote a poem about the fishing boats."]
two=["Good evening. Today is Monday, the fourth of May. Tonight we talk about the jazz festival on the beach.","The trumpet player arrived by bicycle from the mountains, and he lost his hat on the way.","Tickets cost three thousand, and the money goes to the lighthouse that the storm broke last winter.","Good night to everybody, and remember to close the window."]
def join(name,l): open("l.txt","w").write("".join(f"file {chr(39)}{x}{chr(39)}\n" for x in l)); ff("-f","concat","-safe","0","-i","l.txt","-ac","1",name)
def talk(name,lines): # three times, with a breath after each line
    for i,x in enumerate(lines): subprocess.run(["espeak-ng","-v","en-us","-s","140","-w",f"w{i}.wav",x],check=True); ff("-i",f"w{i}.wav","-af","apad=pad_dur=1.2,volume=-3dB","-ar","44100","-ac","1",f"p{i}.wav")
    join(name,[f"p{i}.wav" for i in range(len(lines))]*3)
talk("one.wav",one); talk("two.wav",two)
ff("-f","lavfi","-i","aevalsrc='0.16*(sin(2*PI*220*t)+sin(2*PI*277*t)+sin(2*PI*330*t))*(0.6+0.4*sin(2*PI*2*t))+0.1*sin(2*PI*110*t)*gt(sin(2*PI*2*t)\\,0)+0.05*(random(0)-0.5)*gt(sin(2*PI*4*t)\\,0.7)':s=44100:d=75","-ac","1","song.wav")
ff("-f","lavfi","-i","anullsrc=r=44100:cl=mono","-t","8","gap.wav"); join("clean.wav",["one.wav","song.wav","gap.wav","two.wav"]); truth=long("clean.wav"); gap=long("one.wav")+75
# It ran 3% too fast, so what was 50 Hz on the tape is 51.5 in the file. Hiss, clicks, and the right side 5 dB lower.
ff("-i","clean.wav","-f","lavfi","-i",f"aevalsrc='0.02*sin(2*PI*50*t)+0.012*sin(2*PI*100*t)+0.008*sin(2*PI*150*t)+0.004*sin(2*PI*200*t)':s=44100:d={truth}","-f","lavfi","-i",f"anoisesrc=r=44100:a=0.006:c=white:d={truth}:seed=7","-filter_complex","[0][1][2]amix=inputs=3:normalize=0,asetrate=45423,aresample=44100,pan=stereo|c0=c0|c1=0.5623*c0[o]","-map","[o]","-c:a","pcm_s16le","dirty.wav")
b=bytearray(open("dirty.wav","rb").read()); at=b.index(b"data")+8; pcm=array.array("h",bytes(b[at:at+(len(b)-at)//4*4])); random.seed(3)
for _ in range(int(long("dirty.wav")/2)):
    i=random.randrange(1000,len(pcm)//2-1000)*2
    for k,v in enumerate((20000,-16000,9000,-5000)): # both sides
        for s in (0,1): pcm[i+2*k+s]=max(-32768,min(32767,pcm[i+2*k+s]+v))
open("Box 7 1987.wav","wb").write(bytes(b[:at])+pcm.tobytes())

for x in c.get("/api/stations"):
    if x["short_name"]=="t211": c.delete(f"/api/stations/{x['id']}?confirm=t211")
st=c.post("/api/stations",{"name":"T211","short_name":"t211"}); S=f"/api/stations/{st['id']}"; T=S+"/tapes"
def put(f,**k): b=open(f,"rb").read(); return c.req("POST",f"{T}?"+urllib.parse.urlencode({"id":uuid.uuid4(),"offset":0,"total":len(b),"name":f,**k}),raw=b)
l=c.get(T); room=l["room"]; check("a new station has none, and what it needs is said before",l["total"]==0 and room["free"]>1e8 and 0<room["pace"]["sound"]<1 and room["most"]==32<<30 and room["long"]==16,l)
open("x.wav","w").write("nothing"); put("x.wav"); check("a file without sound",c.status==400,c.status); open("x.txt","w").write("x"); put("x.txt"); check("another file",c.status==400,c.status)
c.req("POST",f"{T}?id={uuid.uuid4()}&offset=0&total={33<<30}&name=a.wav",raw=b"x"); check("more than 32 GB",c.status==400,c.status)

print("== mended and read")
start=time.time(); r=put("Box 7 1987.wav"); check("it arrives",r.get("done"),r); t=r["tape"]; O=f"{T}/{t}"
d=wait(lambda: (lambda d: d if d["tape"]["state"] in("ready","error") else None)(c.get(O)),400); x=d["tape"]; f=x["found"]; took=time.time()-start; print("   ",round(x["length"]),"s of tape in",round(took),"s")
check("it is ready",x["state"]=="ready" and x["mended"] and x["original"] and x["work"] is None,x)
check("3% too fast",abs(f["speed"]-1.03)<.003,f["speed"]); check("the hum of the mains",len(f["hum"])>0 and all(abs(h["hz"]-51.5)<.3 for h in f["hum"]),f["hum"]); check("hiss, clicks and a low side",f["hiss"]>0 and f["clicks"]>5 and abs(f["sides"]-5)<.6,f)
check("as long as it was in truth",abs(x["clean_long"]-truth)<1,(x["clean_long"],truth))
kinds=lambda a,b: {k:sum(max(0,min(p["to"],b)-max(p["from"],a)) for p in x["parts"] if p["kind"]==k)/(b-a) for k in("talk","music","both","quiet")}
k=kinds(0,gap-76),kinds(gap-73,gap-2),kinds(gap+9,truth-2); check("talk, a song, talk",k[0]["talk"]>.85 and k[1]["music"]>.85 and k[2]["talk"]>.85,k)
a=c.req("GET",O+"/audio"); open("out.flac","wb").write(a); o=c.req("GET",O+"/audio?original=1"); check("both can be heard, and the copy lost nothing in a codec",a[:4]==b"fLaC" and o[:4]==b"RIFF" and len(o)==os.path.getsize("Box 7 1987.wav"),(a[:4],o[:4]))
hum=lambda f,hz,a: float(subprocess.run(["ffmpeg","-v","info","-ss",str(a),"-t","6","-i",f,"-af",f"pan=mono|c0=c0,bandpass=f={hz}:width_type=h:w=2,volumedetect","-f","null","-"],capture_output=True,text=True).stderr.split("mean_volume:")[1].split()[0])
u,v=hum("Box 7 1987.wav",51.5,(gap+1)/1.03),hum("out.flac",50,gap+1); check("the hum is not there any more",v<u-25,(u,v))

print("== when, what, and how many")
p=d["pieces"]; check("two shows, divided in the silence between them",len(p)==2 and abs(p[0]["until"]-gap-7.5)<1.5 and p[1]["start"]==p[0]["until"],p)
check("the first day is said whole, the second without its year, which is in the name",p[0]["day"]=="1987-05-03" and p[1]["day"]=="1987-05-04",[y["day"] for y in p])
check("of the tape too, and it says why",x["day"]=="1987-05-03" and x["days"][0]["from"]=="words" and "May" in x["days"][0]["said"],x["days"]); check("how it begins",("breakfast" in p[0]["said"] or "morning" in p[0]["said"].lower()) and "evening" in p[1]["said"].lower(),[y["said"][:80] for y in p])
find=lambda q: c.get(f"{S}/words/search?q={urllib.parse.quote(q)}"); r=find("trumpet"); h=r["hits"] and r["hits"][0]; check("its words are in the search",r["total"]>=1 and h["kind"]=="tape" and h["id"]==t and h["day"]=="1987-05-03" and h["from"]>gap,r)
m=lambda q="": c.get(f"{S}/memory?q={urllib.parse.quote(q)}"); check("but not in the memory: nobody has confirmed",m()["total"]==0,m()); w=c.get(S+"/words")["work"]; check("and the writing of all the words has nothing to do with it",w["left"]==0,w)
P=f"{S}/tape-pieces/{p[0]['id']}"; body={k:p[0][k] for k in("start","until","title","day","story")}|{"confirmed":True,"people":[{"id":0,"name":"Anna Rossi","host":True}],"title":"The bridge","story":"Our first summer.\n\nWith the school."}
c.put(P,body|{"day":""}); check("at least the year",c.status==400,c.status); c.put(P,body|{"day":"2087-01-01"}); check("not in the future",c.status==400); c.put(P,body|{"until":1,"start":5}); check("the end after the beginning",c.status==400)
r=c.put(P,body); check("a person confirms",c.status==200 and r["pieces"][0]["confirmed"] and r["pieces"][0]["people"][0]["name"]=="Anna Rossi",r); r=m("rossi"); e=r["rows"] and r["rows"][0]
check("and the memory has it, with its day",r["total"]==1 and e["at"][:10]=="1987-05-03" and e["name"]=="The bridge" and e["summary"].startswith("Our first") and e["tape"]==t and e["here"] and e["words"] and e["day"]=="1987-05-03",r)
g=c.get(S+"/memory/people"); check("with who was there",len(g)==1 and g[0]["times"]==1,g)
c.put(f"{S}/memory/{e['id']}",{"title":"The new bridge","subjects":["A bridge"],"summary":"Opened in September","people":[{"id":g[0]["id"],"name":"","host":True}]}); y=c.get(O)["pieces"][0]; check("corrected there, it is corrected here",y["title"]=="The new bridge" and y["story"]=="Opened in September",y)
r=c.post(f"{S}/tape-pieces/{p[1]['id']}/split",{"at":p[1]["start"]+30}); check("a piece becomes two",len(r["pieces"])==3 and r["pieces"][1]["until"]==r["pieces"][2]["start"],r["pieces"]); c.post(f"{S}/tape-pieces/{p[1]['id']}/split",{"at":1}); check("not outside of it",c.status==400)
r=c.post(O+"/pieces",{"start":5,"until":20,"title":"The poem","day":"1987","confirmed":True}); check("and one by hand, of a year only",len(r["pieces"])==4 and m("poem")["rows"][0]["day"]=="1987",r); q=next(y["id"] for y in r["pieces"] if y["title"]=="The poem"); c.delete(f"{S}/tape-pieces/{q}"); check("taken away, the memory forgets it",m("poem")["total"]==0)

print("== again, and the original")
c.post(O+"/again",{"leave":["speed","nonsense"],"no_words":True}); d=wait(lambda: (lambda d: d if d["tape"]["state"]=="ready" else None)(c.get(O)),300); x=d["tape"]; y=next(y for y in d["pieces"] if y["confirmed"])
check("the speed is left as it was",x["leave"]==["speed"] and abs(x["clean_long"]-truth/1.03)<1 and abs(x["found"]["speed"]-1.03)<.003,x); check("and the pieces are where they were",len(d["pieces"])==3 and abs(y["until"]-p[0]["until"]/1.03)<.1,y)
c.delete(O+"/original"); x=c.get(O)["tape"]; check("the original goes only when somebody says it",c.status==200 and not x["original"] and x["mended"],x); c.req("GET",O+"/audio?original=1"); check("there is only the copy",c.status==404,c.status); c.post(O+"/again",{"leave":[]}); check("so it cannot be mended in another way",c.status==400,c.status)
put("x.wav"); ff("-i","one.wav","-t","40","-b:a","64k","Lato B.mp3"); t2=put("Lato B.mp3",words=0)["tape"]; d=wait(lambda: (lambda d: d if d["tape"]["state"]=="ready" else None)(c.get(f"{T}/{t2}")),300); x=d["tape"]
check("without words nobody guesses the day",x["day"]=="" and x["days"]==[] and not d["words"] and len(d["pieces"])==1 and x["title"]=="Lato B",d); check("an MP3 stays one",c.req("GET",f"{T}/{t2}/audio")[:3]==b"ID3"); d=c.put(f"{T}/{t2}",{"title":"Lato B","day":"1988"}); check("the day of the tape is that of its pieces too",d["pieces"][0]["day"]=="1988",d["pieces"])
n=C(HOST)
for u in (T,O,O+"/audio",O+"/words"): n.get(u); check("not for everybody",n.status==401,(u,n.status))
other=c.post("/api/stations",{"name":"T211b","short_name":"t211b"}); c.get(f"/api/stations/{other['id']}/tapes/{t}"); check("nor from another station",c.status==404,c.status); c.put(f"/api/stations/{other['id']}/tape-pieces/{p[0]['id']}",body); check("nor its pieces",c.status==404,c.status); c.delete(f"/api/stations/{other['id']}?confirm=t211b")
c.delete(O); check("it goes",c.status==200 and c.get(T)["total"]==1,c.status); check("its words too",find("trumpet")["total"]==0); r=m("bridge"); check("what the station remembers stays",r["total"]==1 and not r["rows"][0]["here"] and r["rows"][0]["name"]=="The new bridge",r)
c.delete(f"/api/stations/{st['id']}?confirm=t211"); done()
