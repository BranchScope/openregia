"""Inside the containers of night.sh. set: asks for the updates by itself. wait VERSION RESULT: until the night is over. ear: a listener who never leaves."""
import sys, time
if sys.argv[1]=="ear":
    import http.client
    drops=0; total=0; worst=0; began=time.time()
    try:
        while True:
            try:
                h=http.client.HTTPConnection("nginx",8080,timeout=20); h.request("GET","/listen/demo/radio.mp3",headers={"User-Agent":"VLC/3.0.20 LibVLC/3.0.20"}); r=h.getresponse(); last=time.time()
                while b:=r.read1(8192): worst=max(worst,time.time()-last); last=time.time(); total+=len(b)
            except Exception as e: print("    ",round(time.time()-began),"s",type(e).__name__)
            drops+=1; print("the ear: dropped",drops,"times, longest wait",round(worst,1),"s, after",round(time.time()-began),"s"); time.sleep(1)
    except KeyboardInterrupt: pass
    finally: print("the ear:",drops,"drops, longest wait",round(worst,1),"s,",total//1000,"kB")
from lib import *
c=admin(); U="/api/system/updates"
if sys.argv[1]=="set":
    c.put("/api/system/telegram",{"token":"12345:"+"a"*35}); c.put("/api/settings",{"smtp_host":"files","smtp_port":2525,"smtp_secure":False,"smtp_from":"radio@example.test"}); check("the mail",c.status==200,c.status)
    f={"id":77,"first_name":"Ann","language_code":"en"}; code=c.post("/api/me/telegram")["url"].split("start=")[1]; h=http.client.HTTPConnection("files",8000); h.request("POST","/push",json.dumps({"update_id":1,"message":{"message_id":1,"from":f,"chat":{"id":77,"type":"private"},"text":"/start "+code}})); h.getresponse().read()
    r=c.put("/api/settings",{"auto_update":"fixes","auto_update_from":0,"auto_update_to":0}); check("by itself, only the fixes",c.status==200 and r["auto_update"]=="fixes",r)
    print("   ",c.get(U)["night"]); sys.exit(0)
v,want=sys.argv[2:]; night=lambda: c.get(U).get("night") or {}
while not 3<=time.gmtime().tm_min<=50: time.sleep(5) # at the turn of the hour it waits for the next night
c.put("/api/settings",{"auto_update_from":time.gmtime().tm_hour,"auto_update_to":(time.gmtime().tm_hour+1)%24})
u=c.post(U+"/check"); print("   ",u.get("night")); end=time.time()+1800; said=""; res=""
while time.time()<end and not res:
    time.sleep(3)
    try:
        u=c.get(U); l=(u["night"] or {}).get("last") or {}
        if c.status==401: c=admin()
        if l.get("version")==v and l.get("result") not in ("","silent"): res=l["result"]
        now=(u["version"],u["state"],l.get("result"),[x for x in u["log"].splitlines() if x][-1:])
    except Exception as e: now=type(e).__name__
    if now!=said: said=now; print("   ",time.strftime("%H:%M:%S"),now)
print("   ",l); time.sleep(6)
st=c.get("/api/stations/demo/overview")["status"]; check("the station is on",st["running"],st); check("as it should be: "+want,res==want,res); sys.exit(res!=want)
