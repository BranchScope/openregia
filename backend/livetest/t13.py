# Statistiche: tre persone ascoltano per un tempo noto, e i conti devono tornare per brano e per playlist.
from lib import *
import threading
from datetime import datetime
c=admin(); S="/api/stations/radio-prova"; R=S+"/reports"
q="from="+datetime.now().strftime("%Y-%m-%d")+"&to="+datetime.now().strftime("%Y-%m-%d")
songs=lambda x="": c.get(f"{R}/songs?{q}&limit=500{x}")["rows"]
total=lambda l: sum(x["seconds"] for x in l)
def close(): # chiude il brano in onda: conta solo quello che è finito
    c.post(S+"/skip"); time.sleep(9)
def listen(sec,name):
    h=http.client.HTTPConnection(HOST,8080,timeout=20); h.request("GET","/listen/radio-prova/radio.mp3",headers={"User-Agent":"t13-"+name}); r=h.getresponse(); t=time.time()
    while time.time()-t<sec: r.read1(8192)
    h.close()
close(); a=songs(); pa=c.get(f"{R}/playlists?{q}")["rows"]
ts=[threading.Thread(target=listen,args=(n,s)) for n,s in ((40,"uno"),(25,"due"),(10,"tre"))]
for t in ts: t.start()
for t in ts: t.join()
close(); b=songs(); p=c.get(f"{R}/playlists?{q}")["rows"]
d=total(b)-total(a); check("tempo di ascolto dei brani (75 s)",68<=d<=82,d)
d=total(p)-total(pa); check("tempo di ascolto delle playlist (75 s)",68<=d<=82,d)
check("brani in ordine di ascolto",[x["seconds"] for x in b]==sorted([x["seconds"] for x in b],reverse=True) and b[0]["pos"]==1,b[:2])
check("playlist in ordine di ascolto",[x["seconds"] for x in p]==sorted([x["seconds"] for x in p],reverse=True),p)
check("la musica di prova viene dalla Rotazione generale",p[0]["name"]=="Rotazione generale" and p[0]["people"]>=3,p[:1])
k=next(x["key"] for x in p if x["name"]=="Rotazione generale"); f=songs("&playlist="+k); check("filtro per playlist",abs(total(f)-next(x["seconds"] for x in p if x["key"]==k))<1,(total(f),p))
o=c.get(f"{R}/overview?{q}")["summary"]; check("riepilogo coerente",o["seconds"]>=total(b)-1 and o["unique"]>=3,(o,total(b)))
for s in ("people","plays","gain","loss","votes"):
    r=c.get(f"{R}/songs?{q}&sort={s}"); check("classifica "+s,c.status==200 and isinstance(r["rows"],list),r)
r=c.get(f"{R}/songs/{b[0]['song_id']}?{q}"); check("scheda del brano",c.status==200,r)
r=c.get(f"{R}/audience?{q}"); check("pubblico",c.status==200,r)
for w in ("songs","playlists"):
    r=c.get(f"{R}/{w}?{q}&format=csv"); check("CSV "+w,isinstance(r,bytes) and r.count(b"\n")>=2,str(r)[:200])
done()
