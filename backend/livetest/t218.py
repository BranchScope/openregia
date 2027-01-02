"""The sound of a call of Telegram: chosen in the page, handed to the program of the calls, shown in the Broadcast page."""
from lib import *
c=admin(); S="/api/stations/demo"; H={"X-Bots-Token":open("/bots/token").read().strip()}; c2=C()
for b in c.get(S+"/bots"): c.delete(f"{S}/bots/{b['id']}")
b=c.post(S+"/bots",{"kind":"telegram","token":"1234567890:AAExampleExampleExampleExampleExample","api_id":12345,"api_hash":"0123456789abcdef0123456789abcdef"}); T=str(b["id"])
def wait(f,t):
    e=time.time()+t
    while not (v:=f()) and time.time()<e: time.sleep(1)
    return v
work=lambda: [x for a in c2.post("/api/bots/sync",{"accounts":{T:{"status":"ready","name":"@demo","session":"S"*350}}},headers=H)["accounts"] for x in a["calls"]]
print("== the choice"); x=c.post(S+"/calls",{"account_id":b["id"],"place":"-1001","title":"Friends","video":True,"quality":"360"}); U=f"{S}/calls/{x['id']}"; w=work()
check("nobody chose: the best, as before",x["sound"]=="best" and len(w)==1 and w[0]["sound"]==510 and not w[0]["joined"],(x,w))
out=lambda: next((o for o in c.get(S+"/transmission")["video"]["outputs"] if o["calls"]),None); first=wait(lambda: (lambda o: o if o and o["status"]=="on_air" else None)(out()),60); check("the Broadcast page shows the sound of the call next to the video, and not inside it",first and first["sound"]==0 and first["sounds"]==[510],first)
look=wait(lambda: (lambda o: o if o["kbps"]>o["picture"]*.6 else None)(out()),40); check("what is measured is what was planned",look and look["kbps"]<look["picture"]*1.4,out())
for k,kbps,joined in (("balanced",256,False),("light",128,True)):
    c.put(U,{"sound":k}); w=work(); o=out(); check(k,w and w[0]["sound"]==kbps and w[0]["joined"] is joined and w[0]["id"]==x["id"] and w[0]["video"],w); check("   and the page says so",o and o["sounds"]==[kbps],o)
y=c.post(S+"/calls",{"account_id":b["id"],"place":"-1002","title":"Family","video":True,"quality":"360"}); o=out(); check("two calls with two sounds: the page shows both",o and o["sounds"]==[510,128],o); c.delete(f"{S}/calls/{y['id']}")
check("the video never started again",out()["since"]==first["since"] and out()["times"]==first["times"],(first,out()))
r=c.put(U,{"quality":"480"}); check("any sound goes with any video",r["sound"]=="light" and r["quality"]=="480",r)
r=c.put(U,{"video":False}); w=work(); check("and with no video",w and w[0]["sound"]==128 and not w[0]["video"],w)
r=c.put(U,{"sound":"deafening"}); check("anything else is the best",r["sound"]=="best" and work()[0]["sound"]==510,r)
c.delete(S+"/bots/"+T); done()
