# Restarts while someone reads queue, overview and public page: the server must stay alive.
from lib import *
import threading
c=admin(); S="/api/stations/demo"; stop=False; slow=[]; n=0
paths=[S+"/queue",S+"/overview","/api/public/demo","/api/stations",S+"/health"]
def hammer(p):
    global n
    x=C(); x.ck=c.ck
    while not stop:
        t=time.time()
        try: x.get(p)
        except Exception as e: slow.append((p,str(e)))
        if time.time()-t>8: slow.append((p,round(time.time()-t,1)))
        n+=1
print("== restarts under load")
ts=[threading.Thread(target=hammer,args=(p,),daemon=True) for p in paths*3]
[t.start() for t in ts]
for i in range(6):
    t=time.time(); r=c.post(S+"/restart"); check(f"restart {i+1}",c.status==200 and time.time()-t<30,(c.status,r)); time.sleep(1.5)
stop=True; [t.join(15) for t in ts]
check("no slow answer",not slow,slow[:5]); check("plenty of reads",n>200,n); print("   reads",n)
time.sleep(6); o=c.get(S+"/overview"); check("the radio still plays",o["status"]["running"] and o["on_air"],o["status"])
done()
