"""What the station needs money for: the services that tell about the donations, the names that wait, the page and the video."""
from lib import *
import hashlib, hmac, threading, urllib.error, urllib.request
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; WEB="http://"+HOST+":8080"
c.put(S,{"enable_public_page":True}); c.put(S+"/video",{"page":True,"page_server":False})
for x in c.get(S+"/goals"): c.delete(S+"/goals/%d"%x["id"])
def wait(f,t=15,every=.2):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
# ---- what a listener's page hears
heard=[]
def listen():
    r=urllib.request.urlopen(WEB+P+"/events",timeout=600); kind=""
    for l in r:
        l=l.decode().strip()
        if l.startswith("event:"): kind=l[6:].strip()
        elif l.startswith("data:") and kind in ("goal","thanks"): heard.append((kind,json.loads(l[5:])))
threading.Thread(target=listen,daemon=True).start(); time.sleep(1)
last=lambda k: next((v for x,v in reversed(heard) if x==k),None)
def knock(url,body,head={},kind="application/json"):
    r=urllib.request.Request(WEB+urllib.parse.urlsplit(url).path,data=body.encode(),method="POST",headers={"Content-Type":kind,**head})
    try: return urllib.request.urlopen(r,timeout=30).status
    except urllib.error.HTTPError as e: return e.code

check("no goal: nothing on the page",c.get(P+"/goal") is None and heard==[("goal",None)])
c.post(S+"/gifts",{"name":"Anna","amount":500}); check("no goal: nothing to write a donation for",c.status==400)
for bad,why in (({"title":""},"no title"),({"title":"A","currency":"euro"},"no such currency"),({"title":"A","target":-1},"a sum below zero"),({"title":"A","link":"javascript:alert(1)"},"a link that is not a page")):
    c.post(S+"/goals",{"currency":"EUR",**bad}); check("refused: "+why,c.status==400,str(c.status))
g=c.post(S+"/goals",{"title":"A new microphone","target":20000,"before":1000,"currency":"EUR","link":"https://ko-fi.com/demo","video":"always","amounts":True})
check("a goal, active at once",g["is_enabled"] and g["got"]==1000 and g["ask"] and g["page"],str(g))
p=wait(lambda: last("goal")); check("the page hears of it",p and p["target"]==20000 and p["got"]==1000 and p["link"]=="https://ko-fi.com/demo" and "before" not in p,str(p))
d=c.get(S+"/gifts/services"); at=d["addresses"]
check("an address for each service",set(at)=={"kofi","stripe","paypal","coffee","other"} and not any(d["set"].values()) and len({x.rsplit("/",1)[1] for x in at.values()})==1)
d=c.put(S+"/gifts/services",{"kofi":"tok-1","stripe":"whsec_x"}); check("the secrets are saved and never come back",d["set"]=={"kofi":True,"stripe":True,"coffee":False} and "tok-1" not in json.dumps(d) and "whsec_x" not in json.dumps(c.get(S+"/gifts/services")))

kofi=lambda i,tok="tok-1",name="Jo Example",amount="3.00",cur="EUR": "data="+urllib.parse.quote(json.dumps({"verification_token":tok,"message_id":i,"type":"Donation","is_public":True,"from_name":name,"message":"Good luck!","amount":amount,"currency":cur,"email":"jo@example.com"}))
F="application/x-www-form-urlencoded"
check("Ko-fi tells about a donation",knock(at["kofi"],kofi("k-1"),kind=F)==200)
check("the bar grows",wait(lambda: (last("goal") or {}).get("got")==1300)); check("the name waits for somebody of the station",last("goal")["names"]==[] and last("thanks") is None)
check("told twice, it counts once",knock(at["kofi"],kofi("k-1"),kind=F)==200 and c.get(S+"/goals")[0]["got"]==1300)
check("a message that is not from Ko-fi is refused",knock(at["kofi"],kofi("k-2","wrong"),kind=F)==404)
check("nobody gets in without the key",knock(at["kofi"][:-5]+"zzzzz",kofi("k-3"),kind=F)==404 and knock(at["kofi"].replace("/kofi/","/bank/"),kofi("k-3"),kind=F)==404)
check("nonsense is refused",knock(at["other"],"{")==400 and knock(at["other"],'{"name":"X"}')==400)
card=json.dumps({"type":"checkout.session.completed","data":{"object":{"id":"cs_1","payment_status":"paid","amount_total":1250,"currency":"eur","customer_details":{"name":"MARIO ROSSI"},"custom_fields":[{"key":"name","text":{"value":"Mario"}}]}}})
n=str(int(time.time())); sig="t=%s,v1=%s"%(n,hmac.new(b"whsec_x",(n+"."+card).encode(),hashlib.sha256).hexdigest())
check("Stripe, signed",knock(at["stripe"],card,{"Stripe-Signature":sig})==200 and knock(at["stripe"],card.replace("1250","9950").replace("cs_1","cs_2"),{"Stripe-Signature":sig})==404)
l=c.get(S+"/gifts?goal=%d"%g["id"]); check("the list of who gave",[(x["name"],x["amount"],x["service"],x["shown"]) for x in l]==[("Mario",1250,"stripe",False),("Jo Example",300,"kofi",False)],str(l))
check("no email and no name of the card",not any(w in json.dumps(l) for w in ("jo@example","ROSSI")))
knock(at["other"],json.dumps({"id":"o-1","name":"Sam","amount":"10","currency":"USD"})); r=c.get(S+"/goals")[0]
check("another currency waits to be counted",r["got"]==2550 and r["others"]==1,str(r))
o=c.get(S+"/gifts")[0]; c.put(S+"/gifts/%d"%o["id"],{"counts":920}); check("and then it counts",c.get(S+"/goals")[0]["got"]==3470)
# ---- thanks
c.put(S+"/gifts/%d"%l[0]["id"],{"shown":True}); t=wait(lambda: last("thanks")); check("thanks to who was let in",t=={"name":"Mario","amount":1250,"currency":"EUR"},str(t))
check("and the name stays on the page",wait(lambda: last("goal")["names"]==["Mario"]))
c.put(S+"/gifts/%d"%l[0]["id"],{"shown":False}); check("and goes away on request",wait(lambda: last("goal")["names"]==[]))
c.put(S+"/goals/%d"%g["id"],{"ask":False,"amounts":False}); knock(at["kofi"],kofi("k-4",name="  Lea\n<b> "),kind=F)
t=wait(lambda: (last("thanks") or {}).get("name")!="Mario" and last("thanks"),30); check("without the check the name goes out by itself, after the one before, and without the sum",t=={"name":"Lea <b>","amount":0,"currency":"EUR"},str(t))
# ---- the video: what the devices of the listeners draw
def stage(want,t=20):
    r=urllib.request.urlopen(WEB+P+"/stage?shape=wide",timeout=t); kind=""; e=time.time()+t
    for x in r:
        x=x.decode().strip()
        if x.startswith("event:"): kind=x[6:].strip()
        elif x.startswith("data:") and kind==want and x[5:].strip()!="null": return json.loads(x[5:])
        if time.time()>e: return
b=stage("goal"); check("the bar of the video",b and b["title"]=="A new microphone" and abs(b["share"]-.1885)<.001 and "162" in b["left"],str(b))
c.post(S+"/goals/%d/try"%g["id"],{"name":"Try Me"}); check("trying the thanks",wait(lambda: last("thanks")["name"]=="Try Me",30)); check("nothing is written down for a try",len(c.get(S+"/gifts"))==4)
v=stage("comment"); check("and the thanks over it",v and "Try Me" in v["text"],str(v))
# ---- one at a time
h=c.post(S+"/goals",{"title":"The rent","currency":"EUR"}); q=c.get(S+"/goals"); check("a new goal takes the place of the other",[x["is_enabled"] for x in sorted(q,key=lambda x:x["id"])]==[False,True])
check("without a sum there is no bar",wait(lambda: (last("goal") or {}).get("title")=="The rent") and last("goal")["target"]==0)
def first(want,t=4): # the first thing a device hears about it
    try:
        kind=""
        for x in urllib.request.urlopen(WEB+P+"/stage?shape=wide",timeout=t):
            x=x.decode().strip()
            if x.startswith("event:"): kind=x[6:].strip()
            elif x.startswith("data:") and kind==want: return x[5:].strip()
            elif x.startswith("data:") and kind=="bars": return
    except OSError: pass
l=[first(x) for x in ("goal","poll")]; check("a device whose screen was off hears that the bar and the vote are over",l==["null","null"],str(l))
c.put(S+"/goals/%d"%h["id"],{"page":False}); check("it leaves the page",wait(lambda: last("goal") is None) and c.get(P+"/goal") is None)
c.post(S+"/gifts",{"name":"Cash","amount":2000,"shown":True}); check("one written by hand",c.get(S+"/gifts?goal=%d"%h["id"])[0]["service"]=="hand")
n=c.post(S+"/gifts/services"); check("new addresses: the old ones close",knock(at["other"],'{"name":"X","amount":1,"currency":"EUR"}')==404 and knock(n["addresses"]["other"],'{"name":"X","amount":1,"currency":"EUR"}')==200 and n["set"]["kofi"])
c.put(S+"/video",{"page":False})
for x in (g,h): c.delete(S+"/goals/%d"%x["id"])
check("deleted with their donations",c.get(S+"/goals")==[] and c.get(S+"/gifts")==[])
# ---- who may
role=c.post("/api/roles",{"name":"Looks","stations":[{"station_id":1,"actions":["view"]}]}); u=c.post("/api/users",{"name":"Eve","email":"eve@example.test","password":PW,"role_ids":[role["id"]]})
e=C(); e.post("/api/auth/login",{"email":"eve@example.test","password":PW}); seen=[]
for m,x in (("GET","/gifts"),("GET","/gifts/services"),("POST","/gifts"),("POST","/goals"),("POST","/gifts/services")): e.req(m,S+x,{} if m=="POST" else None); seen.append(e.status)
check("who can only look sees no donation and no address",seen==[403]*5,str(seen)); c.delete("/api/users/%d"%u["id"]); c.delete("/api/roles/%d"%role["id"])
done()
