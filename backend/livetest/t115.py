"""The jingle factory of 1.12.0: made, heard, made again in the same place when the tagline changes, put back. Needs a voice: see voices.py."""
from lib import *
import voices, io, wave
from voices import VOICE, upload, tone, wait, seconds
c=admin(); S="/api/stations/demo"; J=S+"/jingles"
for j in c.get(J): c.delete(f"{J}/{j['id']}")
c.put(S,{"branding":{"tagline":""}}); voices.start(c,S); name=c.get(S)["name"]
bed=upload(c,S,"bed-t115.mp3",tone(40,221,[("title","A bed"),("artist","Nobody")])); wait(lambda: c.get(f"{S}/media/{bed['id']}").get("loudness") is not None,60)
new=lambda **k: {"name":"Morning","text":"{station}. {tagline}","voice":VOICE,"speed":1,"bed_id":bed["id"],"bed_from":5,"tone":"hall","effect":"whoosh",**k}
state=lambda: c.get(J+"/state"); one=lambda id: next(x for x in c.get(J) if x["id"]==id); msg=lambda r: str(r)[:160]

print("== what it refuses")
r=c.post(J,new()); check("no tagline yet: it says where to write it",c.status==400 and "tagline" in msg(r),(c.status,r))
for what,k in (("no name",{"name":" "}),("no words",{"text":" "}),("a voice that does not exist",{"voice":"xx"}),("an effect that does not exist",{"effect":"../x"}),("a tone that does not exist",{"tone":"x,volume=9"}),("too long",{"text":"a"*301}),("a bed from nowhere",{"bed_id":999999,"text":"Hello."})):
    r=c.post(J,new(**k)); check(what,c.status==400,(c.status,r))
check("nothing was left behind",c.get(J)==[] and not [m for m in c.get(S+"/media?flat=1&q=Morning")["files"]],c.get(J))

print("== heard, then made")
check("nothing was ever made again: an empty list, not none",state()["making"]["failed"]=={} or state()["making"]["total"]>0,state())
c.put(S,{"branding":{"tagline":"Only good songs"}}); t=time.time(); b=c.req("POST",J+"/listen",new()); w=wave.open(io.BytesIO(b)); long=w.getnframes()/w.getframerate()
check("heard before saving",c.status==200 and 3<long<15,(c.status,long)); print(f"   {long:.1f} s of sound, ready in {time.time()-t:.1f} s"); check("hearing saves nothing",c.get(J)==[])
dry=c.req("POST",J+"/listen",new(bed_id=None,tone="",effect="")); w=wave.open(io.BytesIO(dry)); check("the voice alone is shorter",w.getnframes()/w.getframerate()<long-1)
j=c.post(J,new()); check("made",c.status==201 and j["track"] and j["words"]==name+". Only good songs" and not j["old"],j); m=c.get(f"{S}/media/{j['media_id']}"); check("it does not play like a song, where the rotation takes all the music",j["track"]["playlists"]==[],j["track"])
check("it is a track of the music",m["title"]=="Morning" and m["path"]=="Jingles/Morning.mp3" and abs(m["length"]-long)<.3,(m["title"],m["path"],m["length"],long)); check("its level is known at once",m["loudness"] is not None,m)
plain=c.post(J,new(name="Plain",text="You are listening to {station}.",bed_id=None)); check("another one, without the tagline",c.status==201,plain); two=c.post(J,new(name="Morning",text="{tagline}!",effect="hit")); check("the same name twice: another file",two["track"]["path"]!=j["track"]["path"],two)

print("== where it plays")
p=c.post(S+"/playlists",{"name":"Jingles t115","type":"per_songs","per_songs":4,"is_jingle":True}); c.post(f"{S}/playlists/{p['id']}/songs",{"ids":[j["media_id"]]}); pad=c.post(S+"/pads",{"media_id":j["media_id"],"label":"Morning"})
x=one(j["id"])["track"]; check("it says where",[y["id"] for y in x["playlists"]]==[p["id"]] and x["pads"]==1,x)

print("== the tagline changes")
c.put(f"{S}/media/{j['media_id']}",{"genre":"Ours","cue_in":1}); old=c.req("GET",f"{S}/media/{j['media_id']}/audio"); c.put(S,{"branding":{"tagline":"The sound of the coast, all day and all night"}})
l={x["id"]:x for x in c.get(J)}; check("those that say it are old, the other is not",l[j["id"]]["old"] and l[two["id"]]["old"] and not l[plain["id"]]["old"],l); check("it shows what it says, and what it would say",l[j["id"]]["words"].endswith("Only good songs") and l[j["id"]]["next"].endswith("all night"),l[j["id"]]); check("nothing changed by itself",c.req("GET",f"{S}/media/{j['media_id']}/audio")==old)
c.post(J+"/again"); check("started",c.status==200); r=c.post(J+"/again"); check("not twice together",c.status==400 or not state()["making"]["going"],(c.status,r)); r=c.put(f"{J}/{plain['id']}",new(name="Plain",text="Hi.",bed_id=None)) if state()["making"]["going"] else None; check("no changes meanwhile",r is None or c.status==400,(c.status,r))
m2=wait(lambda: not state()["making"]["going"],90); k=state()["making"]; check("two made, none failed",k["done"]==2 and k["total"]==2 and not k["failed"],k)
n=one(j["id"]); check("same track, same playlist, same button",n["media_id"]==j["media_id"] and n["track"]["path"]==j["track"]["path"] and n["track"]["playlists"]==x["playlists"] and n["track"]["pads"]==1 and not n["old"],n); check("the words are the new ones",n["words"].endswith("all night") and n["next"]=="",n)
new2=c.req("GET",f"{S}/media/{j['media_id']}/audio"); m=c.get(f"{S}/media/{j['media_id']}"); check("the sound is another, and its length too",new2!=old and m["length"]>long+.5 and abs(seconds(new2)[0]-m["length"])<.3,(m["length"],long,seconds(new2))); check("what people wrote stays, the cue point goes",m["genre"]=="Ours" and m["cue_in"] is None and m["title"]=="Morning",(m["genre"],m["cue_in"],m["title"])); check("level measured again",m["loudness"] is not None)
c.post(J+"/again"); wait(lambda: not state()["making"]["going"]); check("again with nothing to do: nothing happens",state()["making"]["total"]==0 and c.req("GET",f"{S}/media/{j['media_id']}/audio")==new2)

print("== put back")
audio=lambda x: c.req("GET",f"{S}/media/{x['media_id']}/audio"); log=lambda: c.get(S+"/activity?limit=20")["rows"]
def undo(pick): a=next((y for y in log() if y.get("can_undo") and pick(y)),None); r=c.post(f"/api/changes/{a['change']}/undo",{}) if a else None; return c.status if a else 0,r
r=undo(lambda y: y["operation"]=="action"); n=one(j["id"]); check("one button puts all of them back",r[0]==200 and audio(j)==old and one(two["id"])["old"] and n["old"],(r,audio(j)==old,n))
m=c.get(f"{S}/media/{j['media_id']}"); check("with the length of before",abs(m["length"]-long)<.3 and m["cue_in"]==1,(m["length"],m["cue_in"]))
r=undo(lambda y: y["operation"]=="undo"); check("and forward again",r[0]==200 and audio(j)==new2 and not one(j["id"])["old"],r)
c.delete(f"{J}/{two['id']}"); check("deleted, with its track",c.status==200 and not any(x["id"]==two["id"] for x in c.get(J)) and c.req("GET",f"{S}/media/{two['media_id']}/audio") is not None and c.status==404,c.status)
r=undo(lambda y: y["operation"]=="delete"); n=next((x for x in c.get(J) if x["id"]==two["id"]),None); check("and back, with its track",r[0]==200 and n and n["track"] and not n["track"]["playlists"] and c.req("GET",f"{S}/media/{n['media_id']}/audio") and c.status==200,(r,n))

print("== when something is missing")
c.put(f"{J}/{j['id']}",new(name="Evening",text="Good evening from {station}.",tone="phone",effect="bells")); n=one(j["id"]); m=c.get(f"{S}/media/{j['media_id']}"); check("edited: same track, with the new name",c.status==200 and n["media_id"]==j["media_id"] and m["title"]=="Evening" and n["track"]["pads"]==1,(c.status,n,m["title"]))
r=c.put(f"{J}/{j['id']}",{"media_id":bed["id"]}); check("the track cannot be chosen from outside",one(j["id"])["media_id"]==j["media_id"],r)
c.post(S+"/media/batch",{"do":"delete","ids":[plain['media_id']]}); n=one(plain["id"]); check("its track was deleted: it says so",n["track"] is None,n); r=c.put(f"{J}/{plain['id']}",new(name="Plain",text="You are listening to {station}.",bed_id=None)); check("saved again: made again",c.status==200 and r["track"],(c.status,r))
c.put(f"{J}/{j['id']}",new(name="Evening",text="{tagline}")); before=audio(j); c.put(S,{"branding":{"tagline":"Something else"}})
if voices.said: # only with the voice of the tests, that can be stopped
    voices.stop(); wait(lambda: not c.get(S+"/voices")["on"],40); c.post(J+"/again"); wait(lambda: not state()["making"]["going"],60); k=state()["making"]; check("no voice: each one says why, and plays as before",len(k["failed"])==k["total"]>0 and audio(j)==before and one(j["id"])["old"],k); print("   ",list(k["failed"].values())[:1]); voices.silent.clear(); wait(lambda: c.get(S+"/voices")["on"],20)
c.post(S+"/media/batch",{"do":"delete","ids":[bed['id']]}); c.post(J+"/again"); wait(lambda: not state()["making"]["going"],60); n=one(j["id"]); check("without its bed it is made with the voice alone, or it says why",not n["old"] or str(j["id"]) in state()["making"]["failed"],(n,state())); print("   ",n["bed_id"],state()["making"]["failed"])

print("== who can")
x=C(); x.get(J); check("not without signing in",x.status==401,x.status); x.post(J+"/listen",new()); check("  nor listen",x.status==401)
for i in (j,two,plain): c.delete(f"{J}/{i['id']}")
c.delete(f"{S}/playlists/{p['id']}"); c.put(S,{"branding":{"tagline":""}}); check("tidied up",c.get(J)==[])
done()
