# Riavvii mentre qualcuno legge coda, panoramica e pagina pubblica: il gestionale deve restare vivo.
from lib import *
import threading
c=admin(); S="/api/stations/radio-prova"; stop=False; slow=[]; n=0
paths=[S+"/queue",S+"/overview","/api/public/radio-prova","/api/stations",S+"/health"]
def hammer(p):
    global n
    x=C(); x.ck=c.ck
    while not stop:
        t=time.time()
        try: x.get(p)
        except Exception as e: slow.append((p,str(e)))
        if time.time()-t>8: slow.append((p,round(time.time()-t,1)))
        n+=1
print("== riavvii sotto carico")
ts=[threading.Thread(target=hammer,args=(p,),daemon=True) for p in paths*3]
[t.start() for t in ts]
for i in range(6):
    t=time.time(); r=c.post(S+"/restart"); check(f"riavvio {i+1}",c.status==200 and time.time()-t<30,(c.status,r)); time.sleep(1.5)
stop=True; [t.join(15) for t in ts]
check("nessuna risposta lenta",not slow,slow[:5]); check("tante letture",n>200,n); print("   letture",n)
time.sleep(6); o=c.get(S+"/overview"); check("la radio suona ancora",o["status"]["running"] and o["on_air"],o["status"])
done()
