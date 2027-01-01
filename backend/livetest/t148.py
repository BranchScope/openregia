"""Live sports: who keeps the score has a line that drops, sends things twice and in the wrong order, and nothing is lost or counted twice.
The clock says the same at the desk, on the page and in the video."""
from lib import *
import random, threading, urllib.request
c=admin(); S="/api/stations/demo"; M=S+"/matches"; P="/api/public/demo"; WEB="http://"+HOST+":8080"; random.seed(7)
st=c.get(S); was=st.get("video"); c.put(S,{"enable_public_page":True}); c.put(S+"/video",{"page":True,"page_server":False})
for m in c.get(M): c.delete(f"{M}/{m['id']}")
def wait(f,t=15,every=.2):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
heard={"match":[],"board":[]}
def listen(path,kind,to):
    k=""
    for l in urllib.request.urlopen(WEB+path,timeout=600):
        l=l.decode().strip()
        if l.startswith("event:"): k=l[6:].strip()
        elif l.startswith("data:") and k==kind: heard[to].append((time.time(),json.loads(l[5:])))
threading.Thread(target=listen,args=(P+"/events","match","match"),daemon=True).start()
threading.Thread(target=listen,args=(P+"/stage?shape=wide","match","board"),daemon=True).start(); time.sleep(1)
last=lambda k: heard[k][-1][1] if heard[k] else None
n=0
def op(kind,ago=0,**k):
    global n; n+=1; return {"op":f"phone-{n:04d}-{random.randrange(1<<30):x}","kind":kind,"ago":int(ago*1000),**k}
halves=[{"name":"1st half","minutes":45},{"name":"2nd half","minutes":45},{"name":"Penalties","minutes":0,"apart":True}]

print("== the match"); c.post(M,{"home":"Rovers","periods":halves}); check("two teams are needed",c.status==400,c.status)
m=c.post(M,{"home":"Rovers","away":"United","timed":True,"periods":halves}); one=f"{M}/{m['id']}"; key=m["key"]; check("made, and nobody sees it yet",c.status==201 and key and c.get(P+"/match") is None and not last("match"),(c.status,m))
c.put(one,{"is_on":True}); check("shown: the page and the video have it",wait(lambda: last("match") and last("board")) and last("match")["score"]==[0,0] and last("board")["home"]=="Rovers",(last("match"),last("board")))
check("the key is not for the listeners",key not in json.dumps(c.get(P+"/match")) and key not in json.dumps(heard))
v=C(); send=lambda ops,tok=key,rev=-1,name="Kim": v.post(P+"/match",{"token":tok,"name":name,"ops":ops,"rev":rev})
send([],"wrong"); check("not without the link",v.status==403,v.status); v.get(one+"/steps"); check("nor the desk without an account",v.status==401,v.status)

print("== a phone with a bad line"); start=op("start"); goal=op("score",team=0); r=send([start,goal]); check("the match begins, and a goal",v.status==200 and len(r["steps"])==2 and r["match"]["key"]=="",(v.status,r))
p=wait(lambda: last("match")["score"]==[1,0] and last("match")); check("the page hears of it",p and p["clock"]["running"] and p["period"]=="1st half",last("match")); check("and the video",wait(lambda: last("board")["score"]==["1","0"]),last("board"))
for _ in range(5): send([start,goal])
check("the same thing sent six times counts once",last("match")["score"]==[1,0] and len(c.get(one+"/steps")["steps"])==2)
send([op("who",target=goal["op"],who="Rossi")]); check("who scored is said afterwards",wait(lambda: last("match")["scorers"]==[["Rossi 1'"],[]]),last("match")); check("the video says it for a while",wait(lambda: last("board")["line"].startswith("Rossi 1'")),last("board"))
# forty things in a match that began 30 minutes ago, kept by the phone and sent in pieces, in any order, many of them more than once, by many at a time
far=[op("clock",ago=1800,ms=0)]+[op("score",ago=1800-40*i,team=int(i%3==0)) for i in range(1,40)]; undo=[op("undo",ago=5,target=x["op"]) for x in random.sample(far[1:],7)]; gone={u["target"] for u in undo}
right=[1+sum(1 for x in far[1:] if x["op"] not in gone and not x["team"]),sum(1 for x in far[1:] if x["op"] not in gone and x["team"])]
# the goal and the start came before, for the clock: they happened now, and the clock was set 30 minutes ago
bag=[(x,time.time()) for x in far+undo]*3; random.shuffle(bag); fails=[]
def push(part):
    w=C()
    for i in range(0,len(part),7):
        w.post(P+"/match",{"token":key,"name":"Kim","ops":[{**x,"ago":x["ago"]+int((time.time()-t)*1000)} for x,t in part[i:i+7]],"rev":0}); fails.append(w.status) if w.status!=200 else None
l=[threading.Thread(target=push,args=(bag[i::6],)) for i in range(6)]; [t.start() for t in l]; [t.join() for t in l]
d=c.get(one+"/steps"); check("144 sendings, out of order, from six places",not fails and len(d["steps"])==3+47,(fails[:3],len(d["steps"]))); check("leave the right score",wait(lambda: last("match")["score"]==right) and c.get(M)[0]["score"]==f"{right[0]} – {right[1]}",(right,last("match")["score"],c.get(M)[0]["score"])); check("and the same in the video",wait(lambda: last("board")["score"]==[str(x) for x in right],10),last("board"))

print("== the clock"); t0=time.time(); send([op("clock",ms=600000)]); time.sleep(1)
a,b,d=last("match")["clock"],last("board")["clock"],c.get(one+"/steps"); check("one clock everywhere",a==b and a["ms"]==600000 and a["running"],(a,b)); check("the moment is that of the server",abs(a["at"]-d["now"]+1000)<700,(a["at"],d["now"]))
time.sleep(6); send([op("stop",ago=4)]); w=600000+(time.time()-t0-4)*1000; q=wait(lambda: not last("match")["clock"]["running"] and last("match")["clock"]); check("a stop that took four seconds to arrive counts from when it was pressed",q and abs(q["ms"]-w)<400,(q,w))
was_=q["ms"]; send([op("start")]); time.sleep(3); send([op("stop",ago=1)]); q=wait(lambda: (x:=last("match")["clock"]) and not x["running"] and x["ms"]>was_ and x); check("stopped and started again, it goes on from there",q and abs(q["ms"]-was_-2000)<400,(q,was_))
send([op("period",period=1)]); q=wait(lambda: last("match")["period"]=="2nd half" and last("match")); check("the second half goes on from 45",q and q["clock"]["base"]==2700000 and q["clock"]["ms"]==0 and not q["clock"]["running"],q)
r=c.post(one+"/steps",{"ops":[op("score",team=1)]}); right[1]+=1; check("the desk writes too",c.status==200 and wait(lambda: last("match")["score"]==right),last("match")["score"])
rev=r["rev"]; r=send([],rev=rev); check("without news the answer is short","steps" not in r and r["rev"]==rev,r)

print("== the end"); send([op("period",period=2),op("score",team=0),op("score",team=1),op("score",team=0)]); check("the penalties are counted apart",wait(lambda: last("match").get("apart")==[2,1]) and last("match")["score"]==right,last("match"))
end=op("end"); send([end]); check("over",wait(lambda: last("match")["over"]) and c.get(one)["over_at"],last("match")); send([op("undo",target=end["op"])]); check("the end can be taken back",wait(lambda: not last("match")["over"]) and not c.get(one)["over_at"]); send([op("end")])
check("the result stays in the list",wait(lambda: c.get(one)["score"]==f"{right[0]} – {right[1]} (2 – 1)"),c.get(one)["score"])
bad=[{"op":"x","kind":"score"},op("goal"),op("undo"),{**op("score"),"op":"y"*99}]; check("nonsense is refused",all((send([x]),v.status)[1]==400 for x in bad))
r=c.post(one+"/link"); send([]); check("with a new link the old one does not work",v.status==403 and r["key"]!=key,v.status)
sets=[{"name":f"Set {i}"} for i in range(1,6)]; w=c.post(M,{"sport":"volleyball","home":"A","away":"B","periods":sets,"timed":True,"is_on":True}); check("another one takes its place",[x["id"] for x in c.get(M) if x["is_on"]]==[w["id"]] and w["timed"] is False,c.get(M))
for s,(x,y) in enumerate(((25,20),(23,25),(3,1))):
    c.post(f"{M}/{w['id']}/steps",{"ops":([op("period",period=s)] if s else [])+[op("score",team=0) for _ in range(x)]+[op("score",team=1) for _ in range(y)]})
check("volleyball counts the sets",wait(lambda: last("match").get("set")==[3,1]) and last("match")["score"]==[1,1] and last("match")["past"]==[[25,20],[23,25]],last("match")); check("and the video too",wait(lambda: last("board")["small"]==["3","1"] and last("board")["score"]==["1","1"]),last("board"))
c.put(f"{M}/{w['id']}",{"page":False}); check("it can stay out of the page",wait(lambda: last("match") is None) and last("board"),last("match")); c.put(f"{M}/{w['id']}",{"is_on":False}); check("taken off the video",wait(lambda: last("board") is None),last("board"))
for m in c.get(M): c.delete(f"{M}/{m['id']}")
check("deleted with all that happened",c.get(M)==[]); done()
