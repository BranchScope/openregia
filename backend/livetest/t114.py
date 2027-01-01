"""The listening test of 1.12.0: off by default, ten seconds and nothing more, one vote each, the station decides."""
from lib import *
from voices import upload, tone, wait, seconds
c=admin(); S="/api/stations/demo"; A=S+"/auditions"; P="/api/public/demo"; me=C(); msg=lambda r: str(r)[:160]
for x in c.get(A): c.delete(f"{A}/{x['id']}")
def made_song():
    """Verses that are all different on the same three chords, and twice the same refrain."""
    import io,math,random,struct,wave
    R=22050; out=[]
    def part(seed,long,loud):
        r=random.Random(seed); notes=[r.choice([330,370,415,440,494,554,622,659,740,831]) for _ in range(int(long*4))]; ph=0
        for i in range(int(long*R)):
            t=i/R; f=notes[int(t*4)]*(1+.02*math.sin(2*math.pi*5.5*t)); ph+=2*math.pi*f/R; v=sum(math.sin(k*ph)/k for k in range(1,6))*min(1,(t*4%1)*8)
            b=sum(math.sin(2*math.pi*h*(len(out)/R)) for h in ((110,139,165),(147,185,220),(165,208,247))[int(len(out)/R/2)%3]); out.append(max(-1,min(1,loud*.25*v+.08*b)))
    part(1,2,0); [part(s,l,v) for s,l,v in ((2,28,.8),(9,12,1),(3,20,.8),(9,12,1),(4,16,.8))]
    f=io.BytesIO(); w=wave.open(f,"wb"); w.setparams((1,2,R,0,"NONE","")); w.writeframes(b"".join(struct.pack("<h",int(x*30000)) for x in out)); w.close(); return f.getvalue()
page=lambda who=me: who.get(P)["auditions"]; on=lambda v=True: c.put(S,{"audition":{"enabled":v}})
lists=lambda m: {p["name"] for p in c.get(f"{S}/media/{m}")["playlists"]}; one=lambda id: next(x for x in c.get(A) if x["id"]==id)
def vote(id,likes,ip=None,who=me): r=who.post(f"{P}/auditions/{id}/vote",{"likes":likes},headers={"X-Forwarded-For":ip} if ip else {}); return who.status,r
t=[upload(c,S,f"new-t114-{i}.mp3",tone(60,300+17*i,[("title",f"New song {i}"),("artist","The Newcomers"),("comment","secret note"),("copyright","whoever")]),want=200) for i in range(12)]
wait(lambda: all(c.get(f"{S}/media/{m['id']}").get("loudness") is not None for m in t),120)

print("== off by default")
check("off, and nothing on the page",c.get(S)["audition"]["enabled"] is False and page() is None,page()); check("uploaded: already in the rotation, that takes all the music",lists(t[0]["id"])=={"General rotation"},lists(t[0]["id"]))
a=c.post(A,{"media_id":t[0]["id"]}); check("chosen while it is off",c.status==201 and a["open"] and a["verdict"]=="few" and a["yes"]==a["no"]==0,a); check("it leaves the rotation until the station decides",lists(t[0]["id"])==set(),lists(t[0]["id"])); c.post(S+"/media/rescan"); time.sleep(4); check("  a scan does not put it back",lists(t[0]["id"])==set(),lists(t[0]["id"]))
check("still nothing on the page",page() is None); check("no votes while it is off",vote(a["id"],True)[0]==400)

print("== ten seconds, and nothing more")
on(); l=page(); check("on: it is on the page",len(l)==1 and l[0]["title"]=="New song 0" and l[0]["artist"]=="The Newcomers",l); x=l[0]; check("without votes, and nothing that leads to the track",set(x)=={"id","title","artist","art","clip"} and not any(s in json.dumps(x) for s in ("new-t114","media_id",str(t[0].get("unique_id","?"))+".")),x)
b=me.req("GET",x["clip"]); s,tags=seconds(b); check("ten seconds",me.status==200 and 9.8<s<10.3,(me.status,s)); check("its file says nothing about where it comes from",not tags or set(tags)<={"encoder"},tags); print(f"   {len(b)/1000:.0f} kB, {s:.2f} s, {tags}")
r=me.req("GET",x["clip"],headers={"Range":"bytes=0-999999999"}); check("asking for more gives the same",len(r)==len(b),len(r)); u=c.get(f"{S}/media/{t[0]['id']}"); uid=u["unique_id"]
for what,path in (("the file",f"{S}/media/{t[0]['id']}/audio"),("the download",f"{P}/media/{uid}"),("by its name",f"{P}/on-demand/{uid}"),("the play address",f"{P}/play/{uid}"),("the clip of somebody signed in",f"{A}/{a['id']}/clip"),("a guessed name",f"{P}/auditions/{a['id']}"),("a path",f"{P}/auditions/..%2F..%2Fmedia")):
    me.req("GET",path); check(f"  not {what}",me.status in (401,403,404),(path,me.status))
old=x["clip"]; c.put(f"{A}/{a['id']}",{"start":42}); x=page()[0]; b2=me.req("GET",x["clip"]); check("another passage: ten seconds again, at another address",me.status==200 and x["clip"]!=old and b2!=b and 9.8<seconds(b2)[0]<10.3); me.req("GET",old); check("the old one is gone",me.status==404,me.status)
c.put(f"{A}/{a['id']}",{"start":5000}); check("never beyond the end",one(a["id"])["start"]<=50.1 and 9.5<seconds(me.req("GET",page()[0]["clip"]))[0]<10.3,one(a["id"])["start"]); r=c.put(f"{A}/{a['id']}",{"clip":"x","yes":900,"media_id":t[5]["id"]}); n=one(a["id"]); check("votes and track are not for sale",n["yes"]==0 and n["media_id"]==t[0]["id"],n)

song=upload(c,S,"song-t114.wav",made_song(),want=200); h=c.post(A,{"media_id":song["id"]}); check("the refrain of a song: 30-42 and 62-74",29<=h["start"]<=33 or 61<=h["start"]<=65,h["start"]); c.delete(f"{A}/{h['id']}"); c.delete(f"{S}/media/{song['id']}")

print("== one vote each")
check("a vote",vote(a["id"],True)[0]==200); check("the answer says no numbers","yes" not in msg(vote(a["id"],True)[1])); vote(a["id"],True); n=one(a["id"]); check("three times: one vote",(n["yes"],n["no"])==(1,0),n); vote(a["id"],False); n=one(a["id"]); check("a second thought takes its place",(n["yes"],n["no"])==(0,1),n); vote(a["id"],True,"203.0.113.7"); n=one(a["id"]); check("an address that somebody made up does not count as another person",n["yes"]+n["no"]==1,n)
c.put("/api/settings",{"trust_proxy":True}); vote(a["id"],False,"203.0.113.8"); vote(a["id"],True,"203.0.113.9"); c.put("/api/settings",{"trust_proxy":False}); n=one(a["id"]); check("people from other connections do",n["yes"]+n["no"]==3,n)
for body in ({},{"likes":"yes"},{"likes":None}): me.post(f"{P}/auditions/{a['id']}/vote",body); check(f"  refused: {body}",me.status==400,me.status)
check("a track that is not there",vote(999999,True)[0]==400); c.put(S,{"enable_public_page":False}); me.req("GET",page_clip:=x["clip"]); check("no public page: no clip, no votes",me.status in (403,404) and vote(a["id"],True)[0] in (403,404),me.status); c.put(S,{"enable_public_page":True})
before=me.status; codes=[vote(a["id"],i%2==0)[0] for i in range(75)]; check("too many: it asks to slow down",429 in codes and codes[0]==200,codes); n=one(a["id"]); check("  and still one vote for that address",n["yes"]+n["no"]==3,n)

print("== what the station sees, and decides")
a2=c.post(A,{"media_id":t[1]["id"],"start":20}); check("a start of one's own",a2["start"]==20,a2); b2=c.put(f"{A}/{a2['id']}",{"start":-1}); check("find the refrain: it looks for it again",c.status==200 and 0<=b2["start"]<=50.1,(c.status,msg(b2))); c.put(f"{A}/{a2['id']}",{"start":20}); r=c.post(A,{"media_id":t[1]["id"]}); check("not twice",c.status==400,(c.status,r)); short=upload(c,S,"short-t114.mp3",tone(12,777)); r=c.post(A,{"media_id":short["id"]}); check("too short",c.status==400 and "15" in msg(r),r); c.post(A,{"media_id":999999}); check("not in the music",c.status==400)
for m in t[2:10]: c.post(A,{"media_id":m["id"]})
r=c.post(A,{"media_id":t[10]["id"]}); check("ten together, no more",c.status==400 and len(page())==10,(c.status,r,len(page())))
p=c.post(S+"/playlists",{"name":"Fresh t114"}); r=c.post(f"{A}/{a2['id']}/decide",{"in":True}); check("in, but where?",c.status==400,r); r=c.post(f"{A}/{a2['id']}/decide",{"in":True,"playlist_id":p["id"]}); check("in the playlist, and only there",c.status==200 and r["choice"]=="in" and not r["open"] and lists(t[1]["id"])=={"Fresh t114"},(c.status,r,lists(t[1]["id"]))); check("off the page",len(page())==9 and vote(a2["id"],True,who=C())[0] in (400,429))
last=lambda: next(y for y in c.get(S+"/activity?limit=10")["rows"] if y.get("can_undo")); r=c.post(f"/api/changes/{last()['change']}/undo",{}); n=one(a2["id"]); check("a second thought: one button puts it back in the test, out of the playlist",c.status==200 and n["open"] and n["choice"]=="" and lists(t[1]["id"])==set(),(r,n,lists(t[1]["id"]))); c.post(f"{A}/{a2['id']}/decide",{"in":True,"playlist_id":p["id"]})
r=c.post(f"{A}/{a['id']}/decide",{"in":False}); n=one(a["id"]); check("out: it stays out, its votes stay here",r["choice"]=="out" and n["yes"]+n["no"]==3 and lists(t[0]["id"])==set(),(n,lists(t[0]["id"]))); c.put(f"{A}/{a['id']}",{"open":True}); n=one(a["id"]); check("asked again: open, undecided, with its votes",n["open"] and n["choice"]=="" and n["yes"]+n["no"]==3,n)
c.delete(f"{A}/{a['id']}"); check("deleted: the rule of the folder counts again",lists(t[0]["id"])=={"General rotation"},lists(t[0]["id"]))
h=next(y for y in c.get(S+"/activity?limit=10")["rows"] if y.get("can_undo") and y["operation"]=="delete"); r=c.post(f"/api/changes/{h['change']}/undo",{}); check("and back with one button, out of the rotation",c.status==200 and any(x["id"]==a["id"] for x in c.get(A)) and lists(t[0]["id"])==set(),(r,lists(t[0]["id"])))
c.post(S+"/media/batch",{"do":"delete","ids":[t[2]["id"]]}); check("a track that is deleted leaves the page",len(page())==8 and all(x["title"]!="New song 2" for x in page()),len(page()))

print("== who can")
x=C(); x.get(A); check("not without signing in",x.status==401); x.post(f"{A}/{a['id']}/decide",{"in":False}); check("  nor decide",x.status==401)
on(False); check("off again: nothing on the page",page() is None); me.req("GET",page_clip); check("  and no clips",me.status==404,me.status)
for x in c.get(A): c.delete(f"{A}/{x['id']}")
c.delete(f"{S}/playlists/{p['id']}"); c.post(S+"/media/batch",{"do":"delete","ids":[m["id"] for m in t]+[short["id"]]}); done()
