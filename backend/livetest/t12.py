"""Il pubblico: richieste che vanno in onda, voti, messaggi, ascolto a richiesta."""
from lib import *
c=admin(); S="/api/stations/radio-prova"; P="/api/public/radio-prova"; a=C()
def wait(f,t=60,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
now=lambda: a.get(P+"/nowplaying")["now"] or {}
print("== richieste")
c.put(S,{"request_threshold":0,"request_delay":0}); r=a.get(P+"/requests"); L=r["rows"]; check("elenco dei brani",len(L)>=6 and all("path" not in x for x in L),L[:1])
check("la sigla non si può chiedere",not any(x["title"]=="Sigla" for x in L)); cur=now()["title"]; q=[x["title"] for x in c.get(S+"/queue")]
w=next((x for x in L if x["title"] not in [cur]+q[:1]),L[0]); r=a.post(P+"/requests",{"id":w["id"],"name":"Anna <b>","message":"Per la nonna"}); check("richiesta accettata",a.status==200,r); print("   ",w["title"],r)
a.post(P+"/requests",{"id":w["id"]}); check("la stessa due volte: no",a.status==400,a.status)
o=next(x for x in L if x["title"]!=w["title"]); a.post(P+"/requests",{"id":o["id"]}); check("troppe di fila: no",a.status==400,a.status)
check("sconosciuta: no",a.post(P+"/requests",{"id":"inesistente"}) and a.status in (400,404),a.status)
check("lo studio la vede","Anna <b>" in json.dumps(c.get(S+"/reports/requests")),c.get(S+"/reports/requests"))
check("entra in coda",wait(lambda:any(x["request_id"] for x in c.get(S+"/queue")),20),[x["title"] for x in c.get(S+"/queue")])
for i in range(8):
    if now().get("is_request"): break
    c.post(S+"/skip"); time.sleep(5)
n=now(); check("va in onda",n.get("is_request") and n["title"]==w["title"],n); check("una volta sola",not any(x["request_id"] for x in c.get(S+"/queue")))
print("== voti e messaggi")
r=a.post(P+"/vote",{"song_id":now()["song_id"],"value":1}); check("voto",a.status==200,r); wait(lambda:now().get("votes")==1,5); check("contato",now().get("votes")==1,now()); a.post(P+"/vote",{"song_id":now()["song_id"],"value":1}); time.sleep(1); check("uno a testa",now().get("votes")==1,now().get("votes"))
r=a.post(P+"/messages",{"name":"Anna","text":"Ciao!"}); check("messaggio",a.status==200,r); check("arriva in studio",any(x["text"]=="Ciao!" for x in c.get(S+"/messages")["rows"]))
print("== a richiesta")
r=a.get(P+"/ondemand"); m=r["rows"][0]; check("elenco",len(r["rows"])==len(L)); b=a.req("GET",P+f"/ondemand/{m['id']}/audio",headers={"Range":"bytes=0-999"}); check("si ascolta anche a pezzi",a.status==206 and len(b)==1000,a.status)
c.put(S,{"enable_on_demand":False,"enable_requests":False}); a.get(P+"/ondemand"); x=a.status; a.get(P+"/requests"); check("spenti: non rispondono",x in (400,403,404) and a.status in (400,403,404),(x,a.status)); c.put(S,{"enable_on_demand":True,"enable_requests":True,"request_threshold":10}); done()
