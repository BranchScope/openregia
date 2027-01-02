"""t188.py: the mail from the artists. What arrives from people nobody knows is the most exposed thing of a station: most of this test
tries to get something through that is not a track. The mail server is played by this test."""
from lib import *
import email, email.policy, itertools, random, struct, uuid, zlib
from aiosmtpd.controller import Controller
c=admin(); S="/api/stations/demo"; A=S+"/submissions"; P="/api/public/demo/artists"; PW2="sample-T188-2026"
def wait(f,t=20,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
mails=[]
class Post:
    async def handle_DATA(s,server,session,env): mails.append((env.rcpt_tos[0],email.message_from_bytes(env.content,policy=email.policy.default))); return "250 OK"
ct=Controller(Post(),hostname="0.0.0.0",port=2525); ct.start()
nets=itertools.count(1)
def somebody(): # everybody writes from a connection of their own
    x=C(); ip=f"198.18.{random.randrange(256)}.{next(nets)%250+1}"; go=x.req; x.req=lambda m,p,body=None,raw=None,headers=None,want=None: go(m,p,body,raw,{"X-Forwarded-For":ip,**(headers or {})},want); x.ip=ip; return x
def sound(name,*a): subprocess.run(["ffmpeg","-y","-v","error",*a,"/tmp/"+name],check=True); return open("/tmp/"+name,"rb").read()
def tune(s,f=440): return ["-f","lavfi","-i",f"sine=frequency={f}:duration={s}:sample_rate=44100"]
def piece(w,b,at,total,id,name="x.wav"): return w.req("POST",f"{P}/file?id={id}&offset={at}&total={total}&name={name}",raw=b)
def up(w,b,name="A track.wav",size=8<<20):
    """Uploads a file, waits until the server looked at it, and gives its code with what came out."""
    id=uuid.uuid4().hex; r=piece(w,b[:size],0,len(b),id,name)
    for at in range(size,len(b),size): r=piece(w,b[at:at+size],at,len(b),id,name)
    if not isinstance(r,dict) or not r.get("code"): return None,r
    x=wait(lambda: next((y for y in w.post(P+"/mine",{"codes":[r["code"]]}) if y["state"]!="checking"),None),60); return r["code"],{**x,"suggested":r["title"]}
def clean():
    r=c.get(A)
    for x in r["waiting"]+r["answered"]: c.delete(f"{A}/{x['id']}")
    for x in c.get(S+"/media?flat=1&q=T188&limit=50")["files"]: c.post(S+"/media/batch",{"do":"delete","ids":[x["id"]]})
    for u in c.get("/api/users"):
        if u["email"].startswith("t188"): c.delete(f"/api/users/{u['id']}")
    for r in c.get("/api/roles"):
        if r["name"].startswith("T188"): c.delete(f"/api/roles/{r['id']}")
    for p in c.get(S+"/playlists"):
        if p["name"].startswith("T188"): c.delete(f"{S}/playlists/{p['id']}")
clean(); st=c.get(S); old=c.get("/api/settings"); pg=Pg(); c.put("/api/settings",{"smtp_host":"","base_url":"","trust_proxy":True}); c.put(S,{"enable_public_page":True})
wav=sound("t188.wav",*tune(14),"-ac","2","-metadata","comment=where the artist lives"); mp3=sound("t188.mp3",*tune(13,500),"-b:a","192k","-metadata","title=</script><b>","-metadata","comment=a secret"); flac=sound("t188.flac",*tune(12,600),"-ar","96000","-sample_fmt","s32")

print("== closed until somebody opens it")
v=somebody(); c.put(A+"/settings",{"on":False}); d=v.get(P); check("the page says so",v.status==200 and d["on"] is False and "terms" not in d,d); piece(v,b"x",0,1,uuid.uuid4().hex); check("   and takes no file",v.status==400,v.status)
check("the public page does not speak of it",v.get("/api/public/demo")["artists"] is False)
for m,p in (("GET",A),("PUT",A+"/settings"),("GET",A+"/1/audio"),("POST",A+"/1/answer"),("PUT",A+"/1"),("DELETE",A+"/1")): v.req(m,p,{} if m in("PUT","POST") else None); check(f"   {m} {p[18:]} is not for who has no account",v.status==401,v.status)
role=c.post("/api/roles",{"name":"T188","stations":[{"station_id":st["id"],"actions":["view","studio","playlists"]}]}); c.post("/api/users",{"name":"Dan","email":"t188-dan@example.test","password":PW2,"role_ids":[role["id"]]}); dan=C(); dan.post("/api/auth/login",{"email":"t188-dan@example.test","password":PW2}); dan.get(A); check("nor for who does not manage the music",dan.status==403,dan.status)
pl=c.post(S+"/playlists",{"name":"T188 New faces","is_enabled":False}); r=c.put(A+"/settings",{"on":True,"words":"Only songs\x07 of ours","terms":{"it":"Dichiaro di averne i diritti, per {station}.","xx":"no such language"},"playlist_id":pl["id"]}); check("opened, with words of ours",c.status==200 and r["settings"]["on"] and r["settings"]["words"]=="Only songs of ours" and list(r["settings"]["terms"])==["it"] and r["settings"]["most_mb"]==150,r["settings"])
c.put(A+"/settings",{"most_mb":5000}); a=c.status; c.put(A+"/settings",{"playlist_id":999999}); check("   what makes no sense is refused",(a,c.status)==(400,400) and c.get(A)["settings"]["playlist_id"]==pl["id"],(a,c.status))
d=v.get(P); check("the page shows them, with the usual statement in English",d["on"] and d["words"]=="Only songs of ours" and st["name"] in d["terms"]["text"] and d["by_mail"] is False,d); E=d["terms"]; it=v.get(P,headers={"X-Language":"it"})["terms"]; check("   and the one of the station in Italian",it["text"]==f"Dichiaro di averne i diritti, per {st['name']}.",it); check("the public page has its link",v.get("/api/public/demo")["artists"] is True)

print("== what is not a track")
def chunk(k,b): return struct.pack(">I",len(b))+k+b+struct.pack(">I",zlib.crc32(k+b))
png=b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",struct.pack(">IIBBBBB",1,1,8,2,0,0,0))+chunk(b"IDAT",zlib.compress(b"\0\0\0\0"))+chunk(b"IEND",b"")
dressed=b"RIFF"+struct.pack("<I",36+40000)+b"WAVEfmt "+struct.pack("<IHHIIHH",16,0x55,2,44100,24000,1,0)+b"data"+struct.pack("<I",40000)+mp3[200:40200] # an MP3 that says it is a WAV
script=b"RIFF"+struct.pack("<I",36+4096)+b"WAVEfmt "+struct.pack("<IHHIIHH",16,1,2,44100,176400,4,16)+b"data"+struct.pack("<I",4096)+b"#!/bin/sh\nid\n"*315
for what,name,b in (("a page","song.mp3",b"<html><script>alert(1)</script></html>"*200),("a picture","cover.flac",png*40),("a program","song.wav",b"\x7fELF"+os.urandom(60000)),("a list of other files","song.mp3",b"#EXTM3U\n#EXTINF:10,\nfile:///etc/passwd\n"),("a list for ffmpeg","song.wav",b"ffconcat version 1.0\nfile '/etc/passwd'\n"*20),
    ("a video","song.mp3",sound("v.mp4","-f","lavfi","-i","color=s=64x64:d=12",*tune(12),"-shortest")),("another kind of sound","song.mp3",sound("o.ogg",*tune(12))),("something else dressed as a WAV","a.wav",dressed),("a script inside a WAV","a.wav",script),("two bytes that look like an MP3","a.mp3",b"\xff\xfb\x90\x00"+b"\0"*9000),("noise","a.mp3",os.urandom(90000)),
    ("only silence","a.wav",sound("s.wav","-f","lavfi","-i","anullsrc=d=15"))):
    w=somebody(); k,r=up(w,b,name); check("refused: "+what,r.get("state")=="bad" and r.get("problem"),r); w.post(P+"/send",{"code":k,"title":"T188 x","artist":"y","owner":"z","email":"a@example.test","agree":True,"read":E["read"]}); check("   and it can't be sent",w.status==400,w.status)
for what,b in (("too short",sound("b.wav",*tune(5))),("too long",sound("l.mp3",*tune(21*60),"-b:a","32k"))): k,r=up(somebody(),b); check("refused: "+what,r.get("state")=="bad" and r.get("problem"),r); print("      ",r.get("problem"))
w=somebody(); r=piece(w,b"x",0,(150<<20)+1,uuid.uuid4().hex); check("refused: too large, at the first piece",w.status==400 and "150" in r["error"],(w.status,r)); id=uuid.uuid4().hex; piece(w,b"x"*1000,0,2000,id); piece(w,b"x"*1000,1000,1<<30,id); check("   also when it grows on the way",w.status==400,w.status); up(w,b""); check("   nor an empty one",w.status==400,w.status)
piece(w,b"x",0,10,"../../keys/x"); check("   nor a number made to go elsewhere",w.status==400,w.status)
n=pg("SELECT count(*) FROM submissions WHERE state NOT IN ('bad','checking')")[0][0]; check("nothing of it waits for the station",n=="0" and c.get(A)["waiting"]==[],n)

print("== what is a track")
ann=somebody(); k,x=up(ann,wav,"../../My first song.wav",size=1<<20); check("a WAV in pieces, and its name is only a suggestion",x["state"]=="draft" and abs(x["length"]-14)<.2 and x["suggested"]=="My first song",x); form={"code":k,"title":"T188 First\nsong \u202e","artist":"Anna & the Birds","owner":"Anna Example","email":"Ann@Example.test","isrc":"it-abc-26-00001","link":"https://example.com/anna","note":"Hi!\x07\nRecorded at home","agree":True,"read":E["read"]}
check("the station does not see it until it is sent",c.get(A)["waiting"]==[])
for what,b in {"no title":{"title":"  "},"no owner of the rights":{"owner":""},"no email":{"email":"nobody"},"the box not ticked":{"agree":False},"an older text":{"read":"x"*24},"an ISRC that is not one":{"isrc":"12"},"a link that is not one":{"link":"javascript:alert(1)"},"the code of nobody":{"code":"x"*24}}.items(): r=ann.post(P+"/send",{**form,**b}); check("refused: "+what,ann.status==400 and r.get("error"),(ann.status,r))
r=ann.post(P+"/send",form); check("sent",ann.status==200 and r["state"]=="waiting" and r["title"]=="T188 First song",(ann.status,r)); ann.post(P+"/send",form); check("   once",ann.status==400,ann.status)
w=c.get(A)["waiting"]; x=w[0]; check("the station has it, with what they wrote",len(w)==1 and (x["title"],x["artist"],x["owner"],x["email"],x["isrc"],x["note"])==("T188 First song","Anna & the Birds","Anna Example","ann@example.test","ITABC2600001","Hi!\nRecorded at home") and x["kind"]=="wav" and x["there"],x); check("   and with the statement as they read it",x["terms"]==E["text"]); check("   but nothing that says from where",all(y not in json.dumps(c.get(A)) for y in (ann.ip,k,"ip_hash")))
check("the menu counts it",c.get(S+"/overview")["station"]["artists"]==1)
c.get(f"{A}/{x['id']}/audio"); check("they hear it in the panel",c.status==200 and c.headers["Content-Type"]=="audio/mpeg",(c.status,c.headers)); b=c.get(f"{A}/{x['id']}/audio?whole=1"); open("/tmp/w.flac","wb").write(b); z=subprocess.run(["ffprobe","-v","error","-show_format","-show_streams","-of","json","/tmp/w.flac"],capture_output=True,text=True).stdout; check("   the whole one is a copy of ours, without what the file carried",'"flac"' in z and "lives" not in z,z[:500])
r=[(ann.get(f"{P}/{q}"),ann.status)[1] for q in (x["id"],f"{x['id']}/audio","file")]+[(dan.get(f"{A}/{x['id']}/audio"),dan.status)[1]]; check("nobody else can, not even who sent it",r[:2]==[404,404] and r[2] in (404,405) and r[3]==403,r)
m=c.get(S+"/media?flat=1&q=T188")["files"]; check("and it is not among the music",m==[],m)
bob=somebody(); r=bob.post(P+"/mine",{"codes":["x"*24,""]}); check("who has no code sees nothing",r==[],r); k2,r=up(bob,wav); check("the same track again is refused, whoever sends it",r["state"]=="bad" and r["problem"],r); print("      ",r["problem"])
T=lambda k,who,**b: {**form,"code":k,"artist":who,"owner":who,"email":who.lower()+"@example.test","isrc":"","link":"",**b}
k2,r=up(bob,mp3,"b.mp3"); bob.post(P+"/send",T(k2,"Bob",title="T188 Second"),headers={"X-Language":"it"}); check("the statement has to be the one of their language",bob.status==400,bob.status); r=bob.post(P+"/send",T(k2,"Bob",title="T188 Second",read=it["read"]),headers={"X-Language":"it"}); check("an MP3, from who reads in Italian",bob.status==200 and r["state"]=="waiting",(bob.status,r))
cam=somebody(); k3,r=up(cam,b"ID3\x03\0\0\0\0\0\x0a"+b"\0"*10+flac,"c.flac"); check("a FLAC in high resolution, with a tag before it",r["state"]=="draft",r); cam.post(P+"/send",T(k3,"Cam",title="T188 Third")); check("   sent",cam.status==200,cam.status); w=c.get(A)["waiting"]; check("who sent first is heard first",[y["title"] for y in w]==["T188 First song","T188 Second","T188 Third"] and w[2]["rate"]==96000 and w[2]["bits"]==24,[(y["title"],y["rate"],y["bits"]) for y in w])

print("== the answer")
c.put("/api/settings",{"smtp_host":"openregia-ci-tool","smtp_port":2525,"smtp_from":"openregia@example.test","smtp_secure":False,"smtp_user":"","base_url":"http://radio.example.test"}); check("now the page says that the answer comes by email",v.get(P)["by_mail"] is True)
one,two,three=w; r=c.post(f"{A}/{one['id']}/answer",{"yes":True,"answer":"On Friday!"}); change=c.headers.get("X-Change"); check("yes",c.status==200 and r["state"]=="yes",(c.status,r)); m=c.get(S+"/media?flat=1&q=T188 First")["files"]; check("it is in the music, in the folder of the artists",len(m)==1 and m[0]["path"]=="From the artists/Anna & the Birds - T188 First song.flac" and m[0]["artist"]=="Anna & the Birds" and m[0]["isrc"]=="ITABC2600001",m); check("   and in the playlist that was chosen",pg(f"SELECT count(*) FROM playlist_media WHERE playlist_id={pl['id']}")[0][0]=="1")
c.post(f"{A}/{one['id']}/answer",{"yes":False}); check("one answer is enough",c.status==400,c.status); c.post(f"/api/changes/{change}/undo",{}); a=c.status; w=c.get(A)["waiting"]; check("a yes pressed by mistake goes back: it waits again, and the music is as it was",a==200 and w and w[0]["id"]==one["id"] and w[0]["there"] and c.get(S+"/media?flat=1&q=T188 First")["files"]==[],(a,[y["title"] for y in w])); t0=time.time()
c.post(f"{A}/{one['id']}/answer",{"yes":True,"answer":"On Friday at nine!"}); c.post(f"{A}/{two['id']}/answer",{"yes":False,"answer":"Too long for us"}); r=ann.post(P+"/mine",{"codes":[k]})[0]; check("who sent it reads the answer with their code",r["state"]=="yes" and r["answer"]=="On Friday at nine!" and "answered_by" not in r and r["code"]==k,r); z=bob.post(P+"/mine",{"codes":[k2]})[0]; check("   also a no",z["state"]=="no" and z["answer"]=="Too long for us",z); m=c.get(S+"/media?flat=1&q=T188 Second")["files"]; check("   which puts nothing in the music",m==[],m); check("no email leaves at once",mails==[])
ann.post(P+"/take-back",{"code":k}); check("what is in the music is not taken back from here",ann.status==400,ann.status); cam.post(P+"/take-back",{"code":"x"*24}); a=cam.status; cam.post(P+"/take-back",{"code":k3}); check("what waits is",(a,cam.status)==(404,200) and c.get(A)["waiting"]==[] and cam.post(P+"/mine",{"codes":[k3]})==[],(a,cam.status)); c.get(f"{A}/{three['id']}/audio"); check("   with its file",c.status==404,c.status)

print("== nothing more from somebody")
bid=two["id"]; c.put(f"{A}/{bid}",{"blocked":True}); piece(bob,b"x",0,10,uuid.uuid4().hex); check("from the same connection nothing arrives",bob.status==400,bob.status); eve=somebody(); ke,r=up(eve,sound("e.mp3",*tune(15,700),"-b:a","128k")); eve.post(P+"/send",T(ke,"Eve",title="T188 E",email="BOB@example.test")); check("   nor from the same email",eve.status==400,eve.status); bob.post(P+"/take-back",{"code":k2}); check("   and they can't wipe it off",bob.status==404,bob.status); c.put(f"{A}/{bid}",{"blocked":False}); r=eve.post(P+"/send",T(ke,"Eve",title="T188 E",email="bob@example.test")); check("until the station changes its mind",eve.status==200,(eve.status,r))

print("== who sends too much")
w=somebody(); r=[(piece(w,b"x",0,10,uuid.uuid4().hex),w.status)[1] for _ in range(10)]; check("a few unfinished files at a time, a few files an hour",r[:3]==[200]*3 and r[-1] in (400,429) and r.count(200)<=8,r); pg("UPDATE submissions SET size=3000000000 WHERE title='T188 E'"); w=somebody(); r=piece(w,b"x",0,10,uuid.uuid4().hex); check("when there is no more room the page says so",w.status==400 and r.get("error"),(w.status,r)); print("      ",r.get("error")); pg("UPDATE submissions SET size=1 WHERE title='T188 E'")
w=somebody(); r=[(w.get(P),w.status)[1] for _ in range(130)]; check("whoever asks too often is stopped",r[0]==200 and 429 in r,r[-3:])

print("== their data")
r=c.post(S+"/people/find",{"q":"ann@example.test"}); check("who asks for their data finds them too",c.status==200 and '"submissions"' in json.dumps(r),(c.status,str(r)[:300])); f=json.dumps(c.get(S+"/privacy")); check("the privacy notice says what is kept","If you send us your music" in f,f[:200])
g=wait(lambda: [m for to,m in mails if to=="ann@example.test"],150); t=g[0].get_body(("plain",)).get_content() if g else ""; check(f"the email leaves two minutes later ({time.time()-t0:.0f} s), one, with the words of the last answer",len(g)==1 and time.time()-t0>110 and "said yes" in str(g[0]["subject"]) and "On Friday at nine!" in t and "T188 First song" in t,(len(g),t[:300])); g=wait(lambda: [m for to,m in mails if to=="bob@example.test"],20); check("   in their language",g and "ha detto no" in str(g[0]["subject"]),g and g[0]["subject"])
c.put("/api/settings",{"smtp_host":old.get("smtp_host",""),"smtp_from":old.get("smtp_from",""),"base_url":old.get("base_url","")}); clean(); c.put(A+"/settings",{"on":False,"words":"","terms":{},"playlist_id":0}); check("nothing is left",pg("SELECT count(*) FROM submissions WHERE state IN ('waiting','yes','no')")[0][0]=="0"); ct.stop(); done()
