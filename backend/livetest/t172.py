"""t172.py: the music beds and the box of effects. Everything in the box can be listened to and taken once; a bed goes round and closes where it
   should; who goes live without an account hears them too, and nobody else. What it sounds like on the desk: desk/t172.mjs"""
from lib import *
import uuid, tempfile, os
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; PW2="sample-T172-2026"; os.chdir(tempfile.mkdtemp())
code=lambda v,m,p,**k: (v.req(m,p,**k),v.status)[1]
def clean():
    for x in c.get("/api/users"):
        if x["email"].startswith("t172"): c.delete(f"/api/users/{x['id']}")
    for x in c.get("/api/roles"):
        if x["name"].startswith("T172"): c.delete(f"/api/roles/{x['id']}")
    for x in c.get(S+"/streamers"):
        if x["username"]=="t172dj": c.delete(f"{S}/streamers/{x['id']}")
    for w in ("beds","pads"):
        for x in c.get(f"{S}/{w}"): c.delete(f"{S}/{w}/{x['id']}")
    l=[x["id"] for q in ("T172","Effects/") for x in c.get(S+"/media?flat=1&limit=200&q="+q)["files"] if q=="T172" or x["path"].startswith("Effects/")]
    if l: c.post(S+"/media/batch",{"do":"delete","ids":l})
def person(name,actions):
    r=c.post("/api/roles",{"name":"T172 "+name,"stations":[{"station_id":c.get(S)["id"],"actions":actions}]}); c.post("/api/users",{"name":name,"email":f"t172-{name.lower()}@example.test","password":PW2,"role_ids":[r["id"]]})
    v=C(); v.post("/api/auth/login",{"email":f"t172-{name.lower()}@example.test","password":PW2}); return v
def heard(b,rate=16000):
    """how long a sound is, and the loudest point of it"""
    if not isinstance(b,bytes): return 0,0
    open("x","wb").write(b); o=subprocess.run(["ffmpeg","-v","error","-i","x","-ac","1","-ar",str(rate),"-f","s16le","-"],capture_output=True).stdout
    import array; x=array.array("h"); x.frombytes(o[:len(o)//2*2]); return len(x)/rate,max(map(abs,x),default=0)/32768
clean()

print("== the box"); l=c.get(S+"/box"); ids=[x["id"] for x in l]; check("effects and beds",len(l)==47 and len(set(ids))==47 and sum(1 for x in l if x.get("bed"))==3,len(l))
t=time.time(); bad=[]
for i in ids:
    s,top=heard(c.get(f"{S}/box/{i}/audio"))
    if not .05<s<60 or not .1<top<=1: bad.append((i,round(s,2),round(top,2)))
check("each of them makes a sound",not bad,bad); print(f"   all of them in {time.time()-t:.0f} s"); t=time.time(); c.get(f"{S}/box/{ids[0]}/audio"); check("made once, then kept",time.time()-t<.3,time.time()-t); check("one that is not there",code(c,"GET",S+"/box/..%2f..%2fetc/audio")==404 and code(c,"GET",S+"/box/nothing/audio")==404 and code(c,"POST",S+"/box/nothing",body={})==404)
p=c.post(S+"/box/applause",{}); m=c.get(f"{S}/media/{p['media_id']}"); check("the applause is on a button",m["path"].startswith("Effects/") and any(x["id"]==p["id"] for x in c.get(S+"/studio/pads")),m.get("path")); q=c.post(S+"/box/applause",{}); check("asked twice it is the same one",q["id"]==p["id"] and len(c.get(S+"/pads"))==1,q)
check("it says what is taken",[x["id"] for x in c.get(S+"/box") if x["have"]]==["applause"]); check("no playlist takes it by itself",not any(m["id"] in [y["id"] for y in c.get(f"{S}/playlists/{x['id']}/songs")] for x in c.get(S+"/playlists")) if code(c,"GET",f"{S}/playlists/{c.get(S+'/playlists')[0]['id']}/songs")==200 else True)

print("== a bed"); b=c.post(S+"/box/bed_news",{}); l=c.get(S+"/studio/beds"); k=l[0]["sound"] if l else {}; check("the one of the box knows its points",len(l)==1 and l[0]["id"]==b["id"] and 0<b["loop_from"]<b["loop_to"]<b["hit"] and k["from"]<k["to"]<k["hit"]<k["long"],(b,k))
s,_=heard(c.get(l[0]["audio"])); check("its sound: what goes round, and the last hit",abs(s-k["long"])<.05,(s,k["long"]))
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","aevalsrc='0.5*exp(-30*mod(t,0.5))*sin(2*PI*110*(1+mod(floor(t*2),4)/4)*t)*lt(t,40)+0.1*sin(2*PI*220*t)*lt(t,40)+0.8*exp(-3*(t-40))*sin(2*PI*110*t)*gte(t,40)':s=44100:d=43","-metadata","title=T172 Mine","m.flac"],check=True); f=open("m.flac","rb").read()
r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(f),"name":"T172.flac","dir":""}),raw=f); M=(r.get("media") or r)["id"]
g=c.post(S+"/beds/find",{"media_id":M}); check("the points of a track of ours",c.status==200 and 0<=g["start"]<=g["loop_from"]<g["loop_to"]<=43 and abs(g["hit"]-40)<.1,g); check("whole bars go round",g["bar"]>0 and abs((n:=(g["loop_to"]-g["loop_from"])/g["bar"])-round(n))<.03,g)
w=c.get(f"{S}/beds/look?media={M}"); check("its wave",abs(w["length"]-43)<.1 and len(w["peaks"])>100,w.get("length"))
two={"media_id":M,"name":"T172 bed","volume":1,"under":.5,**{x:g[x] for x in ("start","loop_from","loop_to","hit","bar")}}; h=c.req("POST",S+"/beds/hear",body=two); s,_=heard(h); check("heard before it is kept",abs(s-(g["loop_to"]-g["start"]+(43-g["hit"])))<1.5,(s,g)); check("   and nothing is written",len(c.get(S+"/beds"))==1)
check("points that make no sense",code(c,"POST",S+"/beds",body={**two,"loop_to":g["loop_from"]})==400 and code(c,"POST",S+"/beds",body={**two,"media_id":999999})==400); z=c.post(S+"/beds",{**two,"start":-5,"loop_to":900}); check("   or outside the track come back in",z.get("start")==0 and 42.9<z.get("loop_to",0)<43.1,z); c.delete(f"{S}/beds/{z.get('id')}")
B=c.post(S+"/beds",two); check("kept",c.status==201 and B["name"]=="T172 bed",B); c.put(S+"/beds/order",[B["id"],b["id"]]); check("in the order that was chosen",[x["id"] for x in c.get(S+"/studio/beds")]==[B["id"],b["id"]]); old=c.get(S+"/studio/beds")[0]["audio"]; B=c.get(f"{S}/beds/{B['id']}"); c.put(f"{S}/beds/{B['id']}",{**B,"hit":-1}); x=c.get(S+"/studio/beds")[0]; s,_=heard(c.get(x["audio"])); check("without a last hit it only goes round, and has a new address",x["audio"]!=old and x["sound"]["hit"]==0 and abs(s-x["sound"]["to"])<.05,(x["sound"],s))

print("== who"); ann,bob=person("Ann",["practice"]),person("Bob",["media"]); check("who practices hears them and changes nothing",code(ann,"GET",S+"/studio/beds")==200 and code(ann,"GET",x["audio"])==200 and code(ann,"POST",S+"/beds",body=two)==403 and code(ann,"DELETE",f"{S}/beds/{B['id']}")==403 and code(ann,"POST",S+"/box/gong",body={})==403); check("who only has the music does not",code(bob,"GET",S+"/studio/beds")==403); check("nor who is not signed in",code(C(),"GET",S+"/studio/beds")==401 and code(C(),"GET",x["audio"])==401)
c.post(S+"/streamers",{"username":"t172dj","password":"secret999","display_name":"Dj","is_active":True}); v=C(); check("a DJ needs the password",code(v,"POST",P+"/studio/beds",body={"user":"t172dj","password":"wrong"})==403); l=v.post(P+"/studio/beds",{"user":"t172dj","password":"secret999"}); check("   and then has them, without an account",v.status==200 and [x["id"] for x in l]==[B["id"],b["id"]],l)
a=l[1]["audio"]; s,_=heard(v.get(a)); check("   with an address that plays",abs(s-l[1]["sound"]["long"])<.05,s); u=a.split("/"); check("   that cannot be changed",all(code(v,"GET","/".join(y))==404 for y in (u[:-1]+["0"*64],u[:-2]+[str(int(u[-2])+9),u[-1]],u[:-3]+[str(B["id"])]+u[-2:])))
o=c.post("/api/stations",{"name":"T172 other"}) if not [x for x in c.get("/api/stations") if x["name"]=="T172 other"] else next(x for x in c.get("/api/stations") if x["name"]=="T172 other"); O=f"/api/stations/{o['id']}"; check("another station has its own",c.get(O+"/studio/beds")==[] and code(c,"GET",f"{O}/studio/beds/{b['id']}/audio")==404 and code(c,"POST",O+"/beds",body=two) in (400,404)); c.delete(f"{O}?confirm={o['short_name']}&files=1")

print("== away"); c.delete(f"{S}/beds/{b['id']}"); check("the track stays when its bed goes",code(c,"GET",f"{S}/media/{b['media_id']}")==200 and len(c.get(S+"/beds"))==1); c.post(S+"/media/batch",{"do":"delete","ids":[M]}); check("and the bed goes with its track",c.get(S+"/beds")==[] and c.get(S+"/studio/beds")==[]); clean(); done()
