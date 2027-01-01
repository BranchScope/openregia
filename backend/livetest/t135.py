"""Listening together: the switch, the clock, the rooms, who waits for whom, and who can ask. How far three browsers really are from each other is measured by livetest/together/run.sh"""
from lib import *
c=admin(); S="/api/stations/1"; st=c.get(S); short=st["short_name"]; P="/api/public/"+short; was={k:st[k] for k in ("enable_hls","enable_public_page")}; out=C()
def option(**k): c.put(S,{**c.get(S),**k}); return c.status
def ask(code="abcd23",device="phone1",ready=0,who=out): r=who.post(P+"/together",{"code":code,"device":device,"ready":ready}); return r
if st["enable_together"]: option(enable_together=False); st=c.get(S) # a run that stopped halfway
check("off at first",not st["enable_together"] and not out.get(P)["together"])
ask(); check("off: nothing answers",out.status==404,out.status); out.get(P+"/together/clock"); check("nor the clock",out.status==404,out.status); out.get(P+"/together/link?code=abcd23"); check("nor the link",out.status==404,out.status)
check("turned on",option(enable_together=True,enable_hls=False)==200); check("not without the automatic quality",not out.get(P)["together"])
option(enable_hls=True)
if c.get(S)["needs_restart"]: c.post(S+"/restart")
e=time.time()+90
while time.time()<e and not (isinstance(ask(),dict) and out.status==200): time.sleep(2)
check("the page offers it",out.get(P)["together"]); a=ask(); check("a room",out.status==200 and a["devices"]==1 and a["line"]==a["next"],a)
t=time.time()*1000; x=float(out.get(P+"/together/clock")); check("the clock",abs(x-t)<200,x-t)
link=out.get(P+"/together/link?code=abcd23"); e=time.time()+90
while out.status==429 and time.time()<e: time.sleep(5); link=out.get(P+"/together/link?code=abcd23") # the run before used them up
check("link and picture",link["link"]==f"http://{HOST}:8080/{short}/together?with=abcd23" and link["image"].startswith("data:image/png;base64,"),str(link)[:200])
a=ask(); b=ask(device="tv0001"); check("two devices, the same line",b["devices"]==2 and b["line"]==a["line"],b); z=ask(code="zzzz99"); check("another room is another one",z["devices"]==1,z)
check("the delay is a piece and two seconds",6<=(a["behind"]+500)/1000<=9 or a["long"]<4*44100,a)
late=ask(device="tv0001",ready=a["line"]+2500); first=ask(); check("one is slow: everybody waits for it, at the same moment",late["next"]==a["line"]+2800 and first["next"]==late["next"] and first["from"]==late["from"] and first["line"]==a["line"],(a,late,first))
time.sleep(max(0,late["from"]/1000-time.time())+.5); n=ask(); check("and from then on",n["line"]==late["next"],n)
far=ask(device="tv0001",ready=a["line"]+1e9); check("but not forever",far["behind"]<=20500,far)
time.sleep(21); check("who goes away is not counted any more",ask()["devices"]==1)
m=out.get(f"/hls/{short}/live.m3u8").decode(); q=[l for l in m.split("\n") if l.endswith(".m3u8")][0]; l=out.get(f"/hls/{short}/{q}").decode(); k=[int(x.rsplit("_",1)[1].split(".")[0]) for x in l.split("\n") if x and x[0]!="#"]
r=ask(); at=(r["next"]-r["behind"])+(r["places"].get(q[:-5],{}).get(str(k[-1]),k[-1]*r["long"])+r["long"])/44.1; check("the last piece ended a moment ago, by the same clock",-500<time.time()*1000-at<r["long"]/44.1+2500,time.time()*1000-at)
for bad in ({"code":"a b"},{"code":"ab"},{"code":"x"*13},{"device":"../x"},{"code":"ABCD"}): ask(**bad); check("refused: "+str(bad),out.status==404,out.status)
out.get(P+"/together/link?code=%22%3E"); check("no link for something else",out.status==404,out.status)
option(enable_public_page=False); ask(); check("a hidden page answers nobody",out.status==404,out.status); option(enable_public_page=True)
slow=[out.get(P+"/together/link?code=abcd23") and out.status for _ in range(61)]; check("links in a hurry are refused",slow[-1]==429,slow[-3:])
gone="/api/stations/t135copy?confirm=t135copy&files=1"; c.delete(gone); new=c.post(S+"/clone",{"Name":"T135 copy","short_name":"t135copy","parts":{}}); check("a copy of the station keeps the switch",c.status in (200,201) and c.get(f"/api/stations/{new['id']}")["enable_together"],new); c.delete(gone); check("  and it goes away",c.status==200,c.status)
option(enable_together=False,**was); check("off again",not out.get(P)["together"]); done()
