from lib import *
import socket, re, threading
exec(open("/t/t2.py").read().split("print(\"== ascolto\")")[0].split("from lib import *")[1])
def rec_bg(sec,out):
    t=threading.Thread(target=lambda:record(sec,out)); t.start(); return t
def tone(p,f):  # quota di secondi in cui domina la frequenza f
    e=subprocess.run(["ffmpeg","-v","error","-i",p,"-ac","1","-ar","8000","-f","s16le","-"],capture_output=True).stdout
    import array,math; a=array.array("h",e); out=[]
    for i in range(0,len(a)-4000,4000):
        w=a[i:i+4000]; k=2*math.cos(2*math.pi*f/8000); s1=s2=0
        for x in w: s0=x+k*s1-s2; s2=s1; s1=s0
        p=(s1*s1+s2*s2-k*s1*s2)/len(w); tot=sum(x*x for x in w) or 1
        out.append(p*2/tot>0.5)
    return out
print("== DJ")
for d in c.get(S+"/streamers"): c.delete(S+f"/streamers/{d['id']}")
d=c.post(S+"/streamers",{"username":"marta","password":"segreta99","display_name":"Marta Riva","is_active":True},want=201); check("crea DJ",c.status==201 and "password" not in d,d)
r=c.post(S+"/streamers",{"username":"marta","password":"segreta99"}); check("doppione rifiutato",c.status==400,r)
def dj(url,sec,f=1000,fmt="mp3",extra=[]):
    codec={"mp3":["-c:a","libmp3lame","-b:a","128k","-f","mp3","-content_type","audio/mpeg"],"ogg":["-c:a","libvorbis","-f","ogg","-content_type","application/ogg"],"opus":["-c:a","libopus","-f","ogg","-content_type","application/ogg"],"aac":["-c:a","aac","-b:a","128k","-f","adts","-content_type","audio/aac"]}[fmt]
    return subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=frequency={f}:sample_rate=44100:duration={sec}","-ac","2",*codec,*extra,url],stderr=subprocess.PIPE,text=True)
p=dj(f"icecast://marta:sbagliata@{HOST}:8000/radio-prova",3); err=p.communicate(timeout=20)[1]; check("password errata rifiutata","401" in err or "403" in err or "Unauthorized" in err,err)
time.sleep(1); check("nessuna diretta aperta",np()["live"] is None)
t=rec_bg(34,"live.mp3"); time.sleep(4)
p=dj(f"icecast://marta:segreta99@{HOST}:8000/radio-prova",18); time.sleep(6)
o=np(); check("diretta attiva",o["live"] and o["live"]["name"]=="Marta Riva",o["live"]); check("titolo della diretta",o["on_air"]["title"]!="" and o["nowplaying"]["live"]["streamer"]=="Marta Riva",o["on_air"]); print("   in onda:",o["on_air"]["title"],"|",o["on_air"].get("artist"),"kbps",o["live"]["kbps"],o["live"]["client"])
# metadati inviati dal programma del DJ
import base64
h=http.client.HTTPConnection(HOST,8000); h.request("GET","/admin/metadata?mount=/radio-prova&mode=updinfo&song="+urllib.parse.quote("Lucio Però - Città di notte"),headers={"Authorization":"Basic "+base64.b64encode(b"marta:segreta99").decode()}); x=h.getresponse(); x.read(); time.sleep(1)
o=np(); check("titolo aggiornato dal DJ",o["on_air"]["title"]=="Città di notte" and o["on_air"]["artist"]=="Lucio Però",(x.status,o["on_air"]))
b4=[x["title"] for x in c.get(S+"/queue")]
p.wait(); time.sleep(3); o=np(); check("diretta chiusa",o["live"] is None,o["live"]); print("   dopo la diretta:",o["on_air"] and o["on_air"]["title"],"coda era",b4)
t.join(); f=tone("live.mp3",1000); v,s=vol("live.mp3"); print("   tono DJ:","".join("#" if x else "." for x in f),"silenzi",s,"vol",v)
check("il DJ si sente",sum(f)>=26,sum(f)); check("nessun buco di silenzio",not s,s)
time.sleep(3); b=c.get(S+"/broadcasts"); r0=b["rows"][0]; check("registrazione salvata",r0["recording_path"]!="" and r0["recording_size"]>200000,r0); print("   ",r0["recording_path"],r0["recording_size"])
x=c.get(S+f"/broadcasts/{r0['id']}/audio"); check("registrazione scaricabile",c.status==200 and len(x)==r0["recording_size"],c.status)
hist=c.get(S+"/reports/timeline")["rows"]; print("   storico:",[(h["title"],h["streamer"]) for h in hist[:4]])
for fmt in ():
    p=dj(f"icecast://marta:segreta99@{HOST}:8000/radio-prova",9,880,fmt); time.sleep(5); record(3,"f.mp3"); f=tone("f.mp3",880); check("diretta "+fmt,sum(f)>=3,(f,np()["live"])); p.wait(); print("   ",(p.stderr.read() or "")[:200]); time.sleep(4)
print("== utente 'source' con password utente:password")
p=dj(f"icecast://source:marta%3Asegreta99@{HOST}:8000/radio-prova",6); time.sleep(4); check("formato source",np()["live"] is not None); p.wait(); print("   ",p.stderr.read()[:200]); time.sleep(3)
print("== Shoutcast v1")
def shout(pw,sec,f=600):
    k=socket.create_connection((HOST,8001),timeout=10); k.sendall((pw+"\r\n").encode()); r=k.recv(200)
    if b"OK2" not in r: k.close(); return r
    k.sendall(b"content-type:audio/mpeg\r\nicy-name:x\r\nicy-br:128\r\n\r\n")
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i",f"sine=frequency={f}:sample_rate=44100:duration={sec}","-ac","2","-c:a","libmp3lame","-b:a","128k","-f","mp3","-"],stdout=subprocess.PIPE)
    while True:
        b=p.stdout.read(4096)
        if not b: break
        k.sendall(b)
    k.close(); return r
print("   errata:",shout("radio-prova:marta:no",1))
t=threading.Thread(target=lambda:shout("radio-prova:marta:segreta99",10)); t.start(); time.sleep(6); record(3,"s.mp3"); f=tone("s.mp3",600); check("diretta Shoutcast v1",sum(f)>=3,(f,np()["live"])); t.join(); time.sleep(3)
print("== cambio DJ ravvicinato e caduta di rete")
d2=c.post(S+"/streamers",{"username":"luca","password":"segreta88","display_name":"Luca","is_active":True})
p1=dj(f"icecast://marta:segreta99@{HOST}:8000/radio-prova",8,1000); time.sleep(6); p2=dj(f"icecast://luca:segreta88@{HOST}:8000/radio-prova",8,700); time.sleep(5.5); o=np(); check("secondo DJ subentra",o["live"] and o["live"]["name"]=="Luca",o["live"]); p2.wait(); time.sleep(3)
b=c.get(S+"/broadcasts")["rows"][:2]; check("registrazioni separate",len({x["recording_path"] for x in b})==2 and [x["streamer"]["username"] for x in b]==["luca","marta"],[(x["streamer"]["username"],x["recording_path"]) for x in b])
print("== scollega e blocca")
c.put(S,{"disconnect_ban":60},want=200)
p=dj(f"icecast://luca:segreta88@{HOST}:8000/radio-prova",20); time.sleep(4); c.post(S+"/kick-dj?ban=1",want=200); time.sleep(2); check("DJ scollegato",np()["live"] is None,np()["live"]); p.wait(timeout=25)
p=dj(f"icecast://luca:segreta88@{HOST}:8000/radio-prova",3); e=p.communicate()[1]; check("DJ bloccato","403" in e or "401" in e,e)
print("== fuori orario")
wd=int(time.strftime("%u")); c.put(S+f"/streamers/{d['id']}",{"enforce_schedule":True,"schedule":[{"start_time":300,"end_time":301,"days":[wd%7+1]}]},want=200)
p=dj(f"icecast://marta:segreta99@{HOST}:8000/radio-prova",3); e=p.communicate()[1]; check("fuori orario rifiutato","403" in e or "401" in e,e)
c.put(S+f"/streamers/{d['id']}",{"enforce_schedule":False,"schedule":[]})
done()
