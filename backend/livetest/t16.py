"""Addresses with UUIDs, main station, stations that recommend each other."""
import re
from lib import *
c=admin(); a=C(); S="/api/stations/demo"
print("== UUIDs")
st=c.get(S); u=st["uuid"]
check("the station has a UUID",re.fullmatch(r"[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}",u),u)
check("found by UUID",c.get(f"/api/stations/{u}")["id"]==st["id"]); check("by number",c.get(f"/api/stations/{st['id']}")["uuid"]==u); check("uppercase too",c.get(f"/api/stations/{u.upper()}")["id"]==st["id"])
c.get("/api/stations/00000000-0000-0000-0000-000000000000"); check("unknown UUID",c.status==404,c.status)
c.put(S,{"uuid":"11111111-1111-1111-1111-111111111111"}); check("it can't be changed",c.get(S)["uuid"]==u)
check("in the list of the account",[x["uuid"] for x in c.get("/api/me")["stations"] if x["id"]==st["id"]]==[u])
r=c.post("/api/stations",{"name":"T16 night","uuid":u}); n=r["short_name"]; N=f"/api/stations/{n}"; check("every new station has its own",r["uuid"]!=u and len(r["uuid"])==36,r.get("uuid"))
k=c.post(f"/api/stations/{u}/clone",{"name":"T16 copy","parts":{}}); K=k["short_name"]; check("copies too",k["uuid"] not in (u,r["uuid"]) and len(k["uuid"])==36,k)
check("default qualities",[(x["format"],x["bitrate"]) for x in c.get(N+"/mounts")]==[("mp3",320)] and sorted(x["bitrate"] for x in c.get(N+"/hls"))==[64,128,320],(c.get(N+"/mounts"),c.get(N+"/hls")))
print("== ready-made qualities")
own=lambda: [(x["name"],x["bitrate"],x["display_name"],x["is_default"]) for x in c.get(N+"/mounts")]; steps=lambda: sorted(x["bitrate"] for x in c.get(N+"/hls"))
c.post(N+"/mounts",{"name":"extra.ogg","format":"ogg","bitrate":96}); c.post(N+"/quality",{"set":"light"})
check("light set",own()==[("radio.mp3",128,"MP3 128 kbps",True),("extra.ogg",96,"",False)] and steps()==[32,64,128],(own(),steps()))
m=c.get(N+"/mounts")[0]; c.put(f"{N}/mounts/{m['id']}",{"display_name":"Hi-Fi"}); c.post(N+"/quality",{"set":"balanced"}); check("a name chosen by hand stays",own()[0][:3]==("radio.mp3",192,"Hi-Fi") and steps()==[48,96,192],(own(),steps()))
c.post(N+"/quality",{"hls":False}); check("HLS off, qualities untouched",c.get(N)["enable_hls"] is False and steps()==[48,96,192]); c.post(N+"/quality",{"hls":True}); check("HLS on again",c.get(N)["enable_hls"] is True)
c.post(N+"/quality",{"set":"golden"}); check("unknown set refused",c.status==400,c.status); c.post(N+"/quality",{}); check("empty request refused",c.status==400,c.status); a.post(N+"/quality",{"set":"best"}); check("sign-in needed",a.status==401,a.status)
print("== main station")
check("none at the beginning",a.get("/api/status")["main_station"]==0 and a.get("/api/status")["home_station"]=="")
c.put("/api/settings",{"main_station_id":999999}); check("it must exist",c.status==400,c.status)
c.put("/api/settings",{"main_station_id":r["id"],"main_home":True}); s=a.get("/api/status"); check("chosen",s["main_station"]==r["id"] and s["home_station"]==n,s)
check("first in the public list",[x["nowplaying"]["station"]["short_name"] for x in a.get("/api/public/stations")][0]==n)
check("the home page is its page","<title>T16 night</title>" in a.get("/").decode(),a.get("/")[:300])
c.put(N,{"enable_public_page":False}); check("page closed: the home page goes back to the list",a.get("/api/status")["home_station"]==""); c.put(N,{"enable_public_page":True})
print("== recommended stations")
P="/api/public/demo"; rec=lambda: [x["nowplaying"]["station"]["short_name"] for x in a.get(P+"/recommended")["stations"]]
check("off at the beginning",a.get(P)["recommends"] is False and rec()==[])
def put(l,**o): return c.put(S,{"recommend":{"enabled":True,"stations":l,**o}})
one=lambda i,**o: {"station_id":i,"text":"Listen at night","when":"always","slots":[],**o}
put([one(r["id"]),one(k["id"])],title="Our friends",place="top",style="banner",show_song=True); check("saved",c.status==200,c.status)
x=a.get(P+"/recommended"); check("shown in the chosen order",rec()==[n,K] and (x["title"],x["place"],x["style"],x["show_song"])==("Our friends","top","banner",True) and x["stations"][0]["text"]=="Listen at night",x)
check("the page knows",a.get(P)["recommends"] is True); check("each station has its own",a.get(f"/api/public/{n}/recommended")["stations"]==[])
put([one(st["id"]),one(r["id"]),one(r["id"])]); check("never itself, never twice",rec()==[n],rec())
c.put(N,{"enable_public_page":False}); check("closed pages are not suggested",rec()==[]); c.put(N,{"enable_public_page":True}); check("and come back",rec()==[n])
from datetime import datetime,timedelta
from zoneinfo import ZoneInfo
now=datetime.now(ZoneInfo(st["timezone"])); h=lambda d: int((now+timedelta(minutes=d)).strftime("%H%M"))
slot=lambda a,b,**o: {"start_time":h(a),"end_time":h(b),"days":[],"start_date":"","end_date":"",**o}
put([one(r["id"],slots=[slot(-60,60)])]); check("inside its time slot",rec()==[n]); put([one(r["id"],slots=[slot(60,120)])]); check("outside its time slot",rec()==[])
put([one(r["id"],slots=[slot(-60,60,days=[(now.isoweekday()+2)%7+1])])]); check("another day",rec()==[])
put([one(r["id"],when="live")]); check("only during live shows",rec()==[])
c.post(N+"/stop"); time.sleep(3); put([one(r["id"],when="on_air")]); check("only when on air",rec()==[],rec()); c.post(N+"/start")
put([one(r["id"],when="sometimes")]); check("wrong moment refused",c.status==400,c.status); put([],style="giant"); check("wrong style refused",c.status==400,c.status); put([one(r["id"],slots=[{"start_time":9999,"end_time":0,"days":[]}])]); check("wrong time refused",c.status==400,c.status)
c.put(S,{"recommend":{"enabled":False,"main_link":True}}); check("link to the main station",a.get(P+"/recommended")["main"]=={"name":"T16 night","short_name":n} and a.get(P)["recommends"],a.get(P+"/recommended"))
c.put(N,{"recommend":{"main_link":True}}); check("the main station doesn't link to itself",a.get(f"/api/public/{n}/recommended")["main"] is None)
c.put(S,{"recommend":{"main_link":False}})
for x in (n,K): c.delete(f"/api/stations/{x}?files=1&confirm={x}")
s=c.get("/api/settings"); check("deleting the main station resets the choice",s["main_station_id"]==0 and not s["main_home"],s.get("main_station_id")); c.put("/api/settings",{"locale":"en"}); check("the settings can still be saved",c.status==200,c.status)
# An address that was just added has no sound until the changes are applied: the page keeps the ones that have it.
D="/api/stations/demo"; was=c.get("/api/public/demo/nowplaying"); m=c.post(D+"/mounts",{"name":"just-added","format":"mp3","bitrate":96,"is_visible":True,"is_default":True}); time.sleep(1.5); now=c.get("/api/public/demo/nowplaying")
check("the page does not send people to an address without sound",m.get("id") and now["listen_url"]==was["listen_url"] and "just-added" not in str(now["mounts"]),(was["listen_url"],now["listen_url"]))
c.post(D+"/restart"); end=time.time()+40
while time.time()<end and "just-added" not in str(c.get("/api/public/demo/nowplaying")["listen_url"]): time.sleep(1)
check("once applied it is the main one","just-added" in c.get("/api/public/demo/nowplaying")["listen_url"])
c.delete(f"{D}/mounts/{m['id']}"); old=next(x for x in c.get(D+"/mounts")); c.put(f"{D}/mounts/{old['id']}",{**old,"is_default":True}); c.post(D+"/restart"); time.sleep(12)
# A bitrate that the format cannot have would stop the program that makes the whole station: it becomes the closest one.
made=[c.post(D+"/mounts",{"name":f"t16-{f}-{k}","format":f,"bitrate":k,"is_visible":False}) for f,k in (("ogg",32),("mp3",100),("mp3",16),("aacplus",320))]
check("a bitrate that does not exist becomes the closest",[m["bitrate"] for m in made]==[48,96,32,128],[m.get("bitrate") for m in made])
c.post(D+"/restart"); time.sleep(12); v=c.get(D+"/overview")["status"]; check("and the station goes on air with all of them",v["running"] and not v["restarts"],v)
for m in made: c.delete(f"{D}/mounts/{m['id']}")
c.post(D+"/restart"); time.sleep(8)
done()
