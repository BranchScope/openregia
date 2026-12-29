"""Prima configurazione: account amministratore e stazione di prova in onda."""
from lib import *
c=C(); st=c.get("/api/status"); check("istanza vuota",st["setup_done"] is False,st)
c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":"corta","demo":True}); check("password corta rifiutata",c.status==400,c.status)
r=c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":PW,"demo":True}); check("configurata",c.status==200 and r["station"]=="radio-prova",r)
x=C(); x.post("/api/setup",{"name":"Altro","email":"altro@example.test","password":PW}); check("non si rifà una seconda volta",x.status in (400,403,409),x.status)
t=time.time(); n=None
while time.time()-t<25 and not n: n=c.get("/api/public/radio-prova/nowplaying")["now"]; time.sleep(.5)
check("in onda",bool(n),n); print(f"    dopo {time.time()-t:.0f} s:",n and n["text"])
S="/api/stations/radio-prova"; time.sleep(4); q=c.get(S+"/queue"); check("coda pronta, con il perché di ogni scelta",len(q)>=3 and all(x["log"] for x in q),q)
p={x["name"]:x["num_songs"] for x in c.get(S+"/playlists")}; check("brani e sigla al loro posto",p=={"Rotazione generale":6,"Sigle":1},p)
check("nessun errore da segnalare",not [x for x in c.get(S+"/health") if x["level"]=="error"],c.get(S+"/health")); done()
