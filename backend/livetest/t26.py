"""How many people follow the station elsewhere: the lives (here a fake Telegram) and the calls, in the statistics too."""
from lib import *
import socket, threading, datetime
c=admin(); S="/api/stations/demo"; ME=socket.gethostbyname(socket.gethostname()); CHAN="1234567890"; TOKEN=open("/bots/token").read().strip()
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
srv=subprocess.Popen(["ffmpeg","-hide_banner","-y","-listen","1","-timeout","200","-i",f"rtmp://0.0.0.0:1945/live/{CHAN}:abcdef","-c","copy","-f","null","-"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
for x in c.get(S+"/lives")+c.get(S+"/calls")+c.get(S+"/bots"): # leftovers of a run that was stopped
    for k in ("lives","calls","bots"): c.delete(f"{S}/{k}/{x['id']}")
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])

print("== settings")
tw=c.post(S+"/lives",{"platform":"twitch","key":"live_x","channel":"https://www.twitch.tv/RadioLina","app_id":" abc ","app_secret":"very-secret","is_enabled":False})
check("the channel comes out of its address",tw.get("channel")=="radiolina" and tw.get("app_id")=="abc",tw); check("the secret stays on the server",tw.get("app_secret") not in ("very-secret",""),tw.get("app_secret"))
c.put(f"{S}/lives/{tw['id']}",{**tw,"name":"Twitch 2"}); check("saving again keeps it",c.status==200 and c.get(f"{S}/lives")[0]["app_secret"]==tw["app_secret"],c.status)
fb=c.post(S+"/lives",{"platform":"facebook","key":"k","channel":"x","app_secret":"y","is_enabled":False}); check("nothing to ask to Facebook",fb.get("channel")=="" and fb.get("app_secret")=="",fb); c.delete(f"{S}/lives/{fb['id']}"); c.delete(f"{S}/lives/{tw['id']}")
p={x["type"]:x.get("counts") for x in c.get(S+"/video")["platforms"]}; check("the platforms say what they need",p["telegram"]=="account" and p["twitch"]=="app" and p["youtube"]=="key" and not p["facebook"],p)

print("== a live and a call")
b=c.post(S+"/bots",{"kind":"telegram","api_id":12345,"api_hash":"0123456789abcdef0123456789abcdef","token":"123456789:"+"A"*35}); check("bot added",c.status in (200,201),b)
call=c.post(S+"/calls",{"account_id":b["id"],"place":"-1009999999999","title":"The group"}); check("call added",c.status in (200,201),call)
l=c.post(S+"/lives",{"platform":"telegram","name":"The channel","address":f"rtmp://{ME}:1945/live","key":CHAN+":abcdef"}); check("live added",c.status in (200,201),l)
state={"people":3,"watching":7,"session":""}; work={}; stop=False; h={"X-Bots-Token":TOKEN}
def bots():
    k=C()
    while not stop:
        r=k.req("POST","/api/bots/sync",{"accounts":{str(b["id"]):{"status":"ready","name":"@radio","session":state["session"],"places":[],"calls":{str(call["id"]):{"status":"on_air","since":int(time.time())-60,"people":state["people"]}},
            "watching":{} if state["watching"] is None else {"-100"+CHAN:state["watching"]}}}},headers=h)
        if isinstance(r,dict): work.update(r)
        time.sleep(2)
threading.Thread(target=bots,daemon=True).start()
mine=lambda: next((x for x in c.get(S+"/lives") if x["id"]==l["id"]),{}); there=lambda: {x["kind"]:x for x in c.get(S+"/overview")["elsewhere"]}
check("the live is on air",wait(lambda: mine().get("status")=="on_air",60),mine())
check("the bots know which channel to look at",wait(lambda: work.get("accounts") and work["accounts"][0]["watch"]==["-100"+CHAN],10),work.get("accounts"))
check("without an account it says what is missing",wait(lambda: mine().get("uncounted"),75) and mine()["viewers"] is None,mine())
state["session"]="signed-in"
check("people in the live",wait(lambda: mine().get("viewers")==7,75),mine()); check("people in the call",c.get(S+"/calls")[0].get("viewers")==3,c.get(S+"/calls"))
o=there(); check("both on the overview",o.get("live",{}).get("viewers")==7 and o.get("call",{}).get("viewers")==3,o)

print("== statistics")
today=datetime.date.today().isoformat(); q=f"?from={today}&to={today}"
state.update(people=5,watching=9); wait(lambda: mine().get("viewers")==9,75)
r=c.get(S+"/reports/platforms"+q); t=next((x for x in r["rows"] if x["platform"]=="telegram"),{}); check("Telegram has its row",t and t["peak"]==9 and t["name"]=="Telegram",r["rows"])
check("the hours add up",t and abs(t["seconds"]-t["avg"]*t["air"])<1 and t["seconds"]>=(7+3+9+5)*60,t)
one=c.get(S+"/reports/platforms"+q+"&platform=telegram"); sh={x["kind"]:x for x in one.get("shows",[])}; check("one live and one call",len(one.get("shows",[]))==2 and sh["live"]["name"]=="The channel" and sh["live"]["peak"]==9 and sh["call"]["peak"]==5,one.get("shows"))
check("nothing on a platform never used",c.get(S+"/reports/platforms"+q+"&platform=twitch")["rows"]==[]); c.get(S+"/reports/platforms"+q+"&platform=nowhere"); check("unknown platform",c.status==400,c.status)
g=c.get(S+"/reports/overview"+q); check("in the general statistics",abs(g["summary"]["elsewhere"]-t["seconds"])<61*20 and g["summary"]["seconds"]>=g["summary"]["elsewhere"]>0 and g["summary"]["peak"]>=14,g["summary"])
check("divided by origin",[x["platform"] for x in g["platforms"]]==["telegram"] and sum(x["seconds"] for x in g["platform_cells"])>0,g["platforms"]); check("the chart has them too",abs(sum(x["seconds"] for x in g["series"])-g["summary"]["seconds"])<61*20,(sum(x["seconds"] for x in g["series"]),g["summary"]["seconds"]))
csv=c.get(S+"/reports/platforms"+q+"&format=csv"); csv=csv.decode() if isinstance(csv,bytes) else str(csv); check("CSV",csv.count("\n")>=3 and "The channel" in csv and "Telegram" in csv,csv[:300])
state["watching"]=None; check("sent away from the channel",wait(lambda: mine().get("viewers") is None and mine().get("uncounted"),75),mine())
stop=True; c.delete(f"{S}/lives/{l['id']}"); c.delete(f"{S}/bots/{b['id']}"); srv.kill(); check("the history stays",c.get(S+"/reports/platforms"+q)["rows"]); done()
