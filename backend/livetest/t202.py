"""The audience in the room: a hundred phones behind one address, a code that changes, applause that grows with how many clap, nothing on the screen without a yes, and only totals afterwards."""
from lib import *
import threading
c=admin(); S="/api/stations/demo"; V=S+"/venue"; P="/api/public/demo/venue"; N=100
def wait(f,t=10,every=.1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
class Page:
    """A page that stays open and hears what the server tells it."""
    def __init__(s,path):
        s.last={}; s.count=0; s.h=http.client.HTTPConnection(HOST,8080,timeout=60); s.h.request("GET",path); s.r=s.h.getresponse(); s.status=s.r.status
        if s.status==200: threading.Thread(target=s.read,daemon=True).start()
    def read(s):
        kind=""
        try:
            for l in s.r:
                l=l.decode().rstrip("\n")
                if l.startswith("event: "): kind=l[7:]
                elif l.startswith("data: "): s.last[kind]=json.loads(l[6:]); s.count+=1
        except Exception: pass
    def close(s):
        try: s.h.sock.shutdown(socket.SHUT_RDWR)
        except Exception: pass
        s.h.close()
def many(f,l):
    out=[None]*len(l)
    def go(k):
        for i in range(k,len(l),20): out[i]=f(l[i])
    t=[threading.Thread(target=go,args=(k,)) for k in range(20)]; [x.start() for x in t]; [x.join() for x in t]; return out
def post(path,b): x=C(); r=x.post(P+path,b); return x.status,r
now=lambda: c.get(V)["now"]
if now(): c.post(V+"/close")
for n in c.get(V)["nights"]: c.delete(f"{V}/nights/{n['id']}")
for q in c.get(S+"/quizzes"): c.post(f"{S}/quizzes/{q['id']}/close"); c.delete(f"{S}/quizzes/{q['id']}")

print("== before"); check("without an evening nobody comes in",post("/enter",{"code":"ABCDEF"})[0]==409); o=C(); o.get(V); check("the desk is not for everybody",o.status==401,o.status)
r=c.post(V+"/open",{"home":False,"write":True}); check("the evening begins",c.status==200 and r["now"]["people"]==0,r); c.post(V+"/open",{}); check("one at a time",c.status==400,c.status)
key=r["now"]["key"]; x=C().get(f"{P}/screen/{key}"); check("the screen has a code, its picture and the address",len(x["code"])==6 and x["image"].startswith("data:image/png") and x["address"].endswith("/demo/here") and 0<x["left"]<=30000,x)
check("no screen without its key",C().get(P+"/screen/"+"x"*24).get("error") and Page(P+"/screen/"+"x"*24+"/events").status==404)
check("the public page does not invite who is at home",C().get("/api/public/demo")["venue"] is False)

print("== a hundred phones, one address")
check("a wrong code stays out",post("/enter",{"code":"222222"})[0]==400); check("an invented phone stays out",post("/clap",{"token":"abc.def"})[0]==409 and Page(P+"/here/abc.def").status==409)
t0=time.time(); got=many(lambda _: post("/enter",{"code":x["code"].lower()}),range(N)); tokens=[r.get("token") for s,r in got if s==200]; check("they all come in",len(set(tokens))==N,[g for g in got if g[0]!=200][:2])
check("who reloads is the same phone",post("/enter",{"token":tokens[0]})[1].get("token")==tokens[0] and now()["people"]==0)
pages=many(lambda k: Page(f"{P}/here/{k}"),tokens); screen=Page(f"{P}/screen/{key}/events"); check("everybody is there",wait(lambda: screen.last.get("venue",{}).get("people")==N),screen.last.get("venue")); print("     in",round(time.time()-t0,1),"s")

print("== the vote"); c.post(V+"/question",{"text":"One?","choices":["yes"]}); check("one answer is not a choice",c.status==400)
c.post(V+"/question",{"text":"Another song?","choices":["Yes","No","Later",""]}); q=wait(lambda: pages[7].last["venue"]["question"]); check("it is on every phone",q and q["choices"]==["Yes","No","Later"] and q["votes"]==[0,0,0],q)
t0=time.time(); r=many(lambda k: post("/vote",{"token":k,"to":"question","id":str(q["id"]),"choice":tokens.index(k)%2})[0],tokens); check("a hundred votes from one address",r==[200]*N,r)
v=wait(lambda: (lambda q: q["total"]==N and q)(screen.last["venue"]["question"])); print("     on the screen after",round(time.time()-t0,2),"s"); check("all on the screen",v and v["votes"]==[50,50,0],v)
for _ in range(3): post("/vote",{"token":tokens[0],"to":"question","id":str(q["id"]),"choice":2})
check("who changes their mind counts once",wait(lambda: screen.last["venue"]["question"]["votes"]==[49,50,1]),screen.last["venue"]["question"]); check("no other answers",post("/vote",{"token":tokens[0],"to":"question","id":str(q["id"]),"choice":3})[0]==400)
c.post(V+"/question/close",{}); check("closed",post("/vote",{"token":tokens[1],"to":"question","id":str(q["id"]),"choice":2})[0]==400 and wait(lambda: not screen.last["venue"]["question"]["open"]))

print("== the applause"); many(lambda k: post("/clap",{"token":k}),tokens[:1]*30); a=wait(lambda: screen.last.get("venue-claps")); check("one who taps thirty times is one",a=={"people":1,"level":.01},a)
many(lambda k: post("/clap",{"token":k}),tokens[:25]); check("a quarter of the room",wait(lambda: screen.last["venue-claps"]=={"people":25,"level":.25},3),screen.last["venue-claps"])
many(lambda k: post("/clap",{"token":k}),tokens); check("everybody",wait(lambda: screen.last["venue-claps"]=={"people":N,"level":1},3),screen.last["venue-claps"]); check("and then it goes down",wait(lambda: screen.last["venue-claps"]["people"]==0,6),screen.last["venue-claps"])

print("== the messages"); check("one arrives",post("/message",{"token":tokens[3],"name":"Ann","text":"Hello from the last row"})[0]==200); check("the next has to wait",post("/message",{"token":tokens[3],"text":"again"})[0]==400); check("the others do not",post("/message",{"token":tokens[4],"text":"Rude words"})[0]==200 and post("/message",{"token":tokens[5],"text":"A third"})[0]==200)
w=now()["waiting"]; time.sleep(1); check("nobody sees them",[m["text"] for m in w]==["Hello from the last row","Rude words","A third"] and not screen.last["venue"]["lines"] and "last row" not in json.dumps([p.last for p in pages]),screen.last["venue"])
c.post(V+"/messages",{"ids":[w[0]["id"]],"yes":True}); check("with a yes it is on the screen",wait(lambda: [(m["name"],m["text"]) for m in screen.last["venue"]["lines"]]==[("Ann","Hello from the last row")]),screen.last["venue"]["lines"])
c.post(V+"/messages",{"ids":[w[1]["id"]],"quiet":True}); time.sleep(5.1); check("that phone does not write any more",post("/message",{"token":tokens[4],"text":"I am back"})[0]==400 and len(now()["waiting"])==1,now()["waiting"])
c.post(V+"/messages",{"ids":[w[0]["id"]]}); check("taken off the screen",wait(lambda: screen.last["venue"]["lines"]==[]))
c.post(V+"/rules",{"write":False}); check("turned off",post("/message",{"token":tokens[9],"text":"hello"})[0]==400 and wait(lambda: pages[0].last["venue"]["write"] is False))

print("== the quiz"); z=c.post(S+"/quizzes",{"question":"Which year?","choices":["1968","1969"],"answers":["1969"],"mode":"draw","contact":True}); c.post(f"{S}/quizzes/{z['id']}/open"); check("on the phones",wait(lambda: (pages[1].last.get("quiz") or {}).get("question")=="Which year?"))
r=many(lambda k: post("/vote",{"token":k,"to":"quiz","id":str(z["id"]),"name":"Guest "+str(tokens.index(k)),"text":"1969"})[0],tokens[:30]); check("thirty answers from one address",r==[200]*30,r); check("one each",post("/vote",{"token":tokens[0],"to":"quiz","id":str(z["id"]),"name":"Again","text":"1968"})[0]==400)
c.post(V+"/close"); check("the evening does not end with it open",c.status==400 and now(),c.status); c.post(f"{S}/quizzes/{z['id']}/close"); check("somebody wins",wait(lambda: (screen.last.get("quiz") or {}).get("winner","").startswith("Guest ")),screen.last.get("quiz"))

print("== from home"); c.post(V+"/rules",{"home":True}); s,r=post("/enter",{}); check("no code is asked",s==200 and C().get("/api/public/demo")["venue"] is True,r); c.post(V+"/rules",{"home":False}); check("and then it is",post("/enter",{})[0]==400)
print("== the end"); n=c.post(V+"/close"); check("the totals",[n[k] for k in ("people","peak","votes","clapping","messages","shown")]==[N+1,N,130,N,3,1] and n["asked"]==[{"question":"Another song?","choices":["Yes","No","Later"],"votes":[49,50,1]}],n)
check("everybody is told",wait(lambda: pages[2].last["venue"] is None and screen.last["venue"] is None)); check("the phones and the screen are out",post("/clap",{"token":tokens[0]})[1].get("code")=="over" and C().get(f"{P}/screen/{key}").get("error"))
l=c.get(f"{S}/quizzes/{z['id']}/answers"); check("who answered is forgotten, how many is not",len(l)==30 and not any(a["name"] or a["text"] or a["contact"] for a in l),l[:2])
r=c.post(V+"/open",{})["now"]; check("the next one starts from nothing",r["key"]!=key and not r["lines"] and not r["waiting"] and post("/clap",{"token":tokens[0]})[1].get("code")=="enter",r); c.post(V+"/close"); check("one where nobody came leaves nothing",len(c.get(V)["nights"])==1)
c.delete(f"{V}/nights/{n['id']}"); check("deleted",c.status==200 and not c.get(V)["nights"]); c.delete(f"{S}/quizzes/{z['id']}"); [p.close() for p in [*pages,screen]]; done()
