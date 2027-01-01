"""The consent of the guests: what they are asked before they come in, what stays written, and who is told before a recording is published."""
from lib import *
import threading
from websockets.sync.client import connect
c=admin(); S="/api/stations/demo"; G="/api/public/demo/guest"; W=f"ws://{HOST}:8080"; v=C()
def wait(f,t=15,every=.3):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
class Line:
    def __init__(s,path,**hello):
        s.got=[]; s.over=False; s.k=connect(W+path,origin=f"http://{HOST}:8080",max_size=None).__enter__(); s.k.send(json.dumps({"type":"hello",**hello})); threading.Thread(target=s.hear,daemon=True).start()
    def hear(s):
        try:
            for m in s.k:
                if isinstance(m,str): s.got.append(json.loads(m))
        except Exception: pass
        s.over=True
    def wait(s,kind,t=6,f=lambda x: True): return wait(lambda: next((x for x in s.got if x["type"]==kind and f(x)),None),t,.05)
ASK=S+"/consent"; LIST=S+"/consents"; rows=lambda: c.get(LIST+"?limit=200")["rows"]
was=c.get(ASK); c.put(ASK,{"on":False,"uses":["replay","podcast","clips"],"texts":{}})
for x in rows(): c.delete(f"{LIST}/{x['id']}")
for x in c.get("/api/stations"):
    if x["short_name"].startswith("t127"): c.delete(f"/api/stations/{x['id']}?confirm={x['short_name']}")
for x in c.get(S+"/streamers"):
    if x["username"]=="tester127": c.delete(f"{S}/streamers/{x['id']}")
for x in c.get(S+"/shows"):
    if x["name"].startswith("T127"): c.delete(f"{S}/shows/{x['id']}")
for x in c.get(S+"/podcasts"):
    if x["title"].startswith("T127"): c.delete(f"{S}/podcasts/{x['id']}")
st=c.get(S); before=(st["enable_streamers"],st["broadcast"]["record_streams"]); st["enable_streamers"]=True; st["broadcast"]["record_streams"]=True; c.put(S,st)
dj=c.post(S+"/streamers",{"username":"tester127","password":"secret999","display_name":"Nina","is_active":True}); wait(lambda: c.get(S+"/overview")["status"]["running"],60)
h=Line("/api/public/demo/studio/room",user="tester127",password="secret999",on=True); room=h.wait("room"); check("the host is in the studio",room,h.got); T=room["token"]
def come(name,**k): return Line(G,token=T,name=name,**k)

print("== off")
check("nothing is asked",v.get(G+"/terms")=={"on":False}); g=come("Ada"); check("who is invited comes in as always",g.wait("in") and "code" not in g.wait("in"),g.got); m=h.wait("guest",f=lambda x: x["name"]=="Ada"); check("the host sees nothing new",m and "said" not in m,m); g.k.close(); check("and nothing is written",rows()==[])
r=c.post(LIST,{"name":"Ada","answers":{}}); check("not even by hand",c.status==400 or was["since"],r)

print("== on")
c.put(ASK,{"on":True,"uses":["podcast","clips","nonsense"],"texts":{"it":"Ciao! Qui è {station}.","xx":"?","fr":"  "}}); a=c.get(ASK); check("saved, without what does not exist",a["on"] and a["uses"]==["podcast","clips"] and a["texts"]=={"it":"Ciao! Qui è {station}."} and a["since"],a)
terms=lambda l: v.get(f"{G}/terms?lang={l}")["terms"]; it,en,de=terms("it"),terms("en"),terms("de"); name=c.get(S)["name"]
check("their own words, with the name of the radio",it["text"]==f"Ciao! Qui è {name}." and [x["id"] for x in it["uses"]]==["podcast","clips"],it); check("the usual text for the others",name in en["text"] and len(en["text"])>80 and name in de["text"] and len(de["text"])>80 and len({it["text"],en["text"],de["text"]})==3,(en,de)); check("going live is said too","ive" in en["live"] and "diretta" in it["live"])
c.put(ASK,{"on":True,"uses":["podcast","clips"],"texts":{"it":a["texts"]["it"],"en":"Hello from us."}}); check("or the English one, if the radio wrote it",terms("de")["text"]=="Hello from us."); c.put(ASK,{"on":True,"uses":["podcast","clips"],"texts":a["texts"]})
yes=lambda t=en,**k: {"lang":t["lang"],"read":t["read"],"answers":{"podcast":True,"clips":True,**k}}
for why,q in (("no answer",None),("an answer to half of it",{**yes(),"answers":{"podcast":True}}),("the answer to another text",{**yes(),"read":it["read"]}),("no language",{**yes(),"lang":""})):
    g=come("Ada",**({"consent":q} if q else {})); e=g.wait("error"); check("they stay out with "+why,e and len(e["message"])>20 and not g.wait("in",.3),g.got)
g=Line(G,token="nonsense",name="Ada",consent=yes()); check("an old invitation is still no good",g.wait("error")); check("nothing is written of who stays out",rows()==[] and not h.wait("guest",.5,lambda x: x.get("said")))
g=come("Ada",consent=yes(clips=False)); i=g.wait("in"); check("a no is fine too",i and len(i["code"])>20,g.got); m=h.wait("guest",f=lambda x: x.get("said")); check("the host knows at once",m and m["name"]=="Ada" and m["said"]["no"]==["clips"] and not m["said"]["waiting"] and "code" not in m,m)
w=rows(); check("written: who, when, for what, with which text",len(w)==1 and w[0]["name"]=="Ada" and w[0]["asked"]==["podcast","clips"] and w[0]["agreed"]==["podcast"] and w[0]["answered_at"] and w[0]["lang"]=="en" and en["text"] in w[0]["text"] and all(u["text"] in w[0]["text"] for u in en["uses"]) and w[0]["way"]=="page",w)
check("no address, no secret","code" not in w[0] and "ip" not in str(list(w[0])),list(w[0])); CODE=i["code"]
b=come("Ada",id=i["id"],key=i["key"]); check("a line that dropped comes back without asking again",b.wait("in") and b.wait("in")["id"]==i["id"],b.got)
g=come("Ada",consent={**yes(clips=False),"code":CODE}); check("the same answer is not written twice",g.wait("in") and g.wait("in")["code"]==CODE and len(rows())==1,rows()); g.k.close()
g=come("Ada",consent={**yes(),"code":CODE}); check("another answer is",g.wait("in") and g.wait("in")["code"]!=CODE and len(rows())==2); ADA2=g.wait("in")["code"]; g.k.close()
for k in range(4): come(f"Full {k}",consent=yes()).wait("in")
n=len(rows()); g=come("Late",consent=yes()); check("when the studio is full nothing is written",g.wait("error") and wait(lambda: len(rows())==n,3) and not any(x["name"]=="Late" for x in rows()),(n,len(rows())))
h.k.close(); time.sleep(.5); h=Line("/api/public/demo/studio/room",user="tester127",password="secret999",on=True); T=h.wait("room")["token"]; time.sleep(1)
for x in rows(): c.delete(f"{LIST}/{x['id']}")

print("== in a live show")
run=lambda *a: subprocess.run(a,check=True,capture_output=True)
def live(*inside,during=()):
    old={x["id"] for x in c.get(S+"/broadcasts")["rows"]}; came=[come(n,consent=q) for n,q in inside]; [x.wait("in") for x in came]
    p=subprocess.Popen(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=440:d=12","-c:a","libmp3lame","-b:a","96k","-content_type","audio/mpeg","-f","mp3",f"icecast://tester127:secret999@{HOST}:8000/demo"]); wait(lambda: c.get(S+"/overview")["live"],10); time.sleep(1)
    more=[come(n,consent=q) for n,q in during]; [x.wait("in") for x in more]; p.wait(); r=wait(lambda: [x for x in c.get(S+"/broadcasts")["rows"] if x["id"] not in old and x["ended_at"] and x["recording_path"]],30)
    time.sleep(1.5); return r[0]["id"],came+more
said=lambda *ids: c.get(f"{LIST}/said?shows="+",".join(map(str,ids)))
pod=c.post(S+"/podcasts",{"title":"T127","source":"manual","is_enabled":True})["id"]; sh=c.post(S+"/shows",{"name":"T127","streamers":[dj["id"]],"podcast_id":pod,"auto_publish":True,"is_enabled":True}); check("a show that publishes by itself",sh.get("auto_publish"),sh)
r1,gs=live(("Bea",yes(clips=False)),during=[("Carlo",yes(podcast=False))]); s=said(r1)[str(r1)]; check("who was there before, and who came during",sorted((x["name"],tuple(x["no"])) for x in s)==[("Bea",("clips",)),("Carlo",("podcast",))],s)
check("with a no it is not published by itself",c.get(f"{S}/podcasts/{pod}/episodes")==[]); check("but a person can",c.post(f"{S}/broadcasts/{r1}/episode",{"podcast":pod,"title":"All the same"}) and len(c.get(f"{S}/podcasts/{pod}/episodes"))==1)
code=gs[0].wait("in")["code"]; hers=next(x for x in rows() if x["name"]=="Bea"); check("their page of answers leads to what is online",hers["shows"][0]["episode"]=="All the same" and hers["shows"][0]["kept"],hers); [x.k.close() for x in gs]; h.k.close(); time.sleep(.5); h=Line("/api/public/demo/studio/room",user="tester127",password="secret999",on=True); T=h.wait("room")["token"]
r2,gs=live(("Dora",yes())); check("when everybody agrees it is published",wait(lambda: len(c.get(f"{S}/podcasts/{pod}/episodes"))==2,10)); check("and nobody is against",said(r2)[str(r2)][0]["no"]==[],said(r2)); check("many at once, and none",len(said(r1,r2,999999))==2 and said()=={})

print("== a change of mind")
me=gs[0].wait("in")["code"]; p=v.post(G+"/answer",{"code":me}); check("their own page",v.status==200 and p["name"]=="Dora" and p["agreed"]==["podcast","clips"] and p["withdrawn"]=={} and en["text"] in p["text"] and "sessions" not in p,p)
for x in ("","nonsense",me+"x"): v.post(G+"/answer",{"code":x}); check("  not with another code",v.status==400)
p=v.post(G+"/withdraw",{"code":me,"use":"podcast"}); check("one yes is withdrawn",list(p["withdrawn"])==["podcast"] and p["agreed"]==["podcast","clips"],p); check("who hosts sees it",h.wait("said",f=lambda x: x["said"]["no"]==["podcast"]),h.got[-3:]); check("and the recording too",said(r2)[str(r2)][0]["no"]==["podcast"])
v.post(G+"/withdraw",{"code":me,"use":"podcast"}); check("only once",v.status==400); p=v.post(G+"/withdraw",{"code":me,"use":""}); check("or everything",sorted(p["withdrawn"])==["clips","podcast"],p)
g=come("Dora",consent={**yes(),"code":me}); check("then they can only answer again",g.wait("in") and g.wait("in")["code"]!=me); codes=[v.post(G+"/answer",{"code":"guess"}) and v.status for _ in range(40)]; check("nobody can try codes all day",429 in codes,codes)

print("== by voice")
x=c.post(LIST,{"name":"Elio","show":r1,"answers":{"podcast":True}}); check("every question has an answer here too",c.status==400,x); x=c.post(LIST,{"name":"Elio","show":r1,"answers":{"podcast":True,"clips":False}}); check("who was in the studio in person",c.status==200 and x["way"]=="voice" and x["sessions"]==[r1],x); check("next to that recording",[y["name"] for y in said(r1)[str(r1)]]==["Bea","Carlo","Elio"],said(r1))
c.post(LIST,{"name":"Elio","show":999999,"answers":{"podcast":True,"clips":False}}); check("not in a show that is not there",c.status==404); E=f"{LIST}/{x['id']}"; y=c.put(E,{"name":"Elio","answers":{"podcast":True,"clips":True}}); check("nobody here turns a no into a yes",c.status==400,y); y=c.put(E,{"name":"Elio B."}); check("the name can be put right",c.status==200 and y["name"]=="Elio B.",y)
y=c.post(E+"/withdraw",{"use":"podcast"}); check("but a yes can be taken back for them",c.status==200 and "podcast" in y["withdrawn"],y)
f=c.get(LIST+"?format=csv"); f=f.decode("utf-8-sig") if isinstance(f,bytes) else f; line=next(z for z in f.splitlines() if z.startswith("Elio")); check("in a file","withdrawn on" in line and ",no," in line and "by voice" in line and len(f.splitlines())>5,f[:600]); check("looked for by name",[z["name"] for z in c.get(LIST+"?q=eli")["rows"]]==["Elio B."] and c.get(LIST+"?q=%25")["total"]==0)
c.delete(E); check("deleted for good",c.status==200 and "Elio" not in str(rows()) and len(said(r1)[str(r1)])==2); log=str(c.get(S+"/activity?limit=50"))if c.get(S+"/activity?limit=50") else ""; check("and the activity log never knew the name","Elio" not in log,log[:300])

print("== who may")
def person(do,mail):
    ro=c.post("/api/roles",{"name":"T127 "+mail,"stations":[{"station_id":st["id"],"actions":["view",*do]}]}); u=c.post("/api/users",{"name":mail,"email":f"t127-{mail}@example.test","password":"sample-T127-2026","role_ids":[ro["id"]]}); w=C(); w.post("/api/auth/login",{"email":f"t127-{mail}@example.test","password":"sample-T127-2026"}); return w,lambda: (c.delete(f"/api/users/{u['id']}"),c.delete(f"/api/roles/{ro['id']}"))
w,bye=person(["podcasts"],"pods"); got=[w.req(m,p,{} if m!="GET" else None) and w.status for m,p in (("GET",ASK),("PUT",ASK),("GET",LIST),("POST",LIST),("DELETE",f"{LIST}/{rows()[0]['id']}"))]; z=w.get(f"{LIST}/said?shows={r1}"); check("who publishes is told, and no more",got==[403]*5 and w.status==200 and len(z[str(r1)])==2,(got,w.status,z)); bye()
w,bye=person([],"eyes"); w.get(f"{LIST}/said?shows={r1}"); check("who only looks is not",w.status==403,w.status); bye(); v.get(LIST); check("nor is who is outside",v.status==401)
k=c.post("/api/stations",{"name":"T127 other","short_name":"t127b"}); o=f"/api/stations/{k['id']}"; x=rows()[0]["id"]; c.delete(f"{o}/consents/{x}"); a1=c.status; c.put(o+"/consent",{"on":True,"uses":["clips"],"texts":{}}); z=c.get(f"{o}/consents/said?shows={r1}"); v2=C(); v2.post("/api/public/t127b/guest/answer",{"code":me}); check("each radio has its own",(a1,z)==(404,{}) and v2.status in(400,429) and any(y["id"]==x for y in rows()),(a1,z,v2.status)); c.delete(o+"?confirm=t127b")
k=c.post(S+"/clone",{"name":"T127 twin","short_name":"t127c","parts":{}}); o=f"/api/stations/{k['id']}"; z=c.get(o+"/consent"); check("a copy asks the same, and has no answers",c.status==200 and z["on"] and z["uses"]==["podcast","clips"] and z["texts"]==a["texts"] and c.get(o+"/consents")["total"]==0,z); c.delete(o+"?confirm=t127c")

print("== off again")
c.put(ASK,{**a,"on":False}); g=come("Fay"); check("nobody is asked",g.wait("in"),g.got); check("what was answered still counts",len(said(r1)[str(r1)])==2); h.k.close()
for x in rows(): c.delete(f"{LIST}/{x['id']}")
for r in (r1,r2): c.delete(f"{S}/broadcasts/{r}")
c.delete(f"{S}/shows/{sh['id']}"); c.delete(f"{S}/podcasts/{pod}"); c.delete(f"{S}/streamers/{dj['id']}"); st=c.get(S); st["enable_streamers"],st["broadcast"]["record_streams"]=before; c.put(S,st); c.put(ASK,{"on":False,"uses":["replay","podcast","clips"],"texts":{}}); done()
