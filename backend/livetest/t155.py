"""Podcasts counted properly: a person once a day, a minute at least, robots out, pieces together, and the plain requests beside."""
import subprocess, time, http.client, threading
from lib import *
c=admin(); s=c.get("/api/stations")[0]; S="/api/stations/"+s["uuid"]; P="/api/public/"+s["short_name"]; db=Pg()
# Four minutes at 128 kbit/s, with a cover of 1.5 MB before the sound: a minute is 960 kB.
subprocess.run("ffmpeg -v error -y -f lavfi -i sine=300:d=240 -b:a 128k /tmp/t155.mp3 && head -c 1500000 /dev/urandom > /tmp/t155.bin",shell=True,check=True)
plain=open("/tmp/t155.mp3","rb").read(); n=1_500_000; frame=b"APIC"+bytes([(n>>21)&127,(n>>14)&127,(n>>7)&127,n&127,0,0])+open("/tmp/t155.bin","rb").read(); m=len(frame)
sound=b"ID3\x04\0\0"+bytes([(m>>21)&127,(m>>14)&127,(m>>7)&127,m&127])+frame+plain[10+((plain[6]<<21)|(plain[7]<<14)|(plain[8]<<7)|plain[9]):]
pod=c.post(S+"/podcasts",{"title":"t155","source":"manual","is_enabled":True,"allow_download":True})["id"]
def episode(title,data):
    e=c.post(f"{S}/podcasts/{pod}/episodes",{"title":title})["id"]; c.post(f"{S}/podcasts/{pod}/episodes/{e}/audio?name={title}.mp3&id={title}-{time.time_ns()}&offset=0&total={len(data)}",raw=data); return e
e=episode("t155a",sound); other=episode("t155b",sound); file=f"{P}/podcasts/{pod}/episodes/{e}/audio.mp3"
def ask(ua,rng=None,method="GET",take=None,path=file,ip=None,**h):
    k=http.client.HTTPConnection(HOST,8080,timeout=60); h={"User-Agent":ua,**{a.replace("_","-"):b for a,b in h.items()}}
    if rng: h["Range"]="bytes="+rng
    k.request(method,path,headers=h); r=k.getresponse(); b=r.read(take) if take else r.read(); k.close(); return r.status,len(b)
def numbers(**q): return c.get(S+f"/reports/podcasts?podcast={pod}"+"".join(f"&{k}={v}" for k,v in q.items()))
def listens(): r=numbers(); return r["summary"]["listens"],r["summary"]["asks"]
size=len(sound); start=size-3_840_000
check("before anybody listens there is nothing",listens()==(0,0),numbers())
check("a look at the headers",ask("AntennaPod/3.4.0",method="HEAD")[0]==200 and listens()==(0,1),listens())
ask("AntennaPod/3.4.0","0-1"); check("two bytes, to see whether pieces work, are not a listen",listens()==(0,2),listens())
ask("AntennaPod/3.4.0",f"0-{start+400_000}"); check("the cover and half a minute neither",listens()==(0,3),listens())
ask("AntennaPod/3.4.0",f"0-{start+400_000}"); check("the same half again neither",listens()==(0,4),listens())
ask("AntennaPod/3.4.0",f"{start+2_000_000}-{start+2_700_000}"); check("with another piece it is more than a minute: one listen",listens()==(1,5),listens())
ask("AntennaPod/3.4.0"); ask("AntennaPod/3.4.0"); check("the same person again in the day is still one",listens()==(1,7),listens())
ask("Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"); ask("curl/8.5.0"); ask("atc/1.0 watchOS/10.0 model/Watch6,1"); ask("")
r=numbers(); check("robots, and the watch that copies from the phone, stay out and are told apart",r["summary"]["listens"]==1 and r["summary"]["asks"]==11 and r["summary"]["robots"]==4,r["summary"])
ask("Overcast/3.0 (+http://overcast.fm/; iOS podcast app)"); check("another app is another person, even if it gives an address as robots do",listens()==(2,12),listens())
ua="Mozilla/5.0 (X11; Linux x86_64; rv:130.0) Gecko/20100101 Firefox/130.0"; page=dict(Referer=f"http://{HOST}:8080/{s['short_name']}/podcast/{pod}"); page["Host"]=f"{HOST}:8080"
ask(ua,"0-",**page); r=numbers(); check("who listens on the public page is told apart",{"page","AntennaPod","Overcast"}=={x["name"] for x in r["apps"]},r["apps"])
w=C(); heard=f"{P}/podcasts/{pod}/episodes/{e}/heard"
w.post(heard,{"pieces":[[0,60],[58,120]]},headers={"User-Agent":ua}); r=numbers(); check("the page tells how much was heard",w.status==200 and abs(r["episodes"][0]["share"]-.5)<.02,(w.status,r["episodes"]))
w.post(heard,{"pieces":[[0,240]]},headers={"User-Agent":"Somebody who never asked for it/1.0"}); check("who did not take the file cannot say that it was heard",w.status==200 and abs(numbers()["episodes"][0]["share"]-.5)<.02)
w.post(heard,{"pieces":[[-50,9e9]]*51},headers={"User-Agent":ua}); check("too many pieces are refused",w.status==400,w.status)
threads=[threading.Thread(target=ask,args=("Castbox/8.5",f"{start+i*100_000}-{start+(i+1)*100_000-1}")) for i in range(30)]; [t.start() for t in threads]; [t.join() for t in threads]
check("thirty pieces at the same time are one listen",listens()[0]==4,listens()); check("and one row",db(f"SELECT count(*), max(asks) FROM episode_plays WHERE episode_id={e} AND client='Castbox'")==[["1","30"]],db(f"SELECT * FROM episode_plays WHERE episode_id={e}"))
ask("AntennaPod/3.4.0",path=f"{P}/podcasts/{pod}/episodes/{other}/audio.mp3"); r=numbers(); check("each episode has its own",[(x["title"],x["listens"]) for x in r["episodes"]]==[("t155a",4),("t155b",1)],r["episodes"])
rows=db("SELECT hash, country, client FROM episode_plays"); check("no address is kept",all(len(x[0])==32 for x in rows) and "ip" not in [x[0] for x in db("SELECT column_name FROM information_schema.columns WHERE table_name='episode_plays'")],rows)
c.get(f"{S}/podcasts/{pod}/episodes/{e}/audio"); check("the station that tries an episode is not a listen",listens()[0]==5,listens())
b=c.get(S+f"/reports/podcasts?podcast={pod}&format=csv"); check("the table as CSV",b"t155a" in b and c.headers["Content-Type"].startswith("text/csv"),b[:200])
k=C(); k.get(S+"/reports/podcasts"); check("only who sees the statistics",k.status==401,k.status)
c.delete(f"{S}/podcasts/{pod}"); check("without the podcast its numbers do not show",numbers()["summary"]["asks"]>=0 and numbers()["episodes"]==[])
done()
