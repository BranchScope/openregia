"""The radio in a shop: the link of its tablet, its hours, what is said only there, one device with its name, and a notice when it is silent."""
from lib import *
from voices import start, stop, VOICE, upload, tone, seconds
import http.server, threading
c=admin(); st=c.get("/api/stations/demo"); S=f"/api/stations/{st['id']}"; P=S+"/shops"; Y=S+"/shop-announcements"; sql=Pg(); v=C(); old=c.get("/api/settings"); v2=C()
c.put(S,{"timezone":"Etc/UTC"}); c.put("/api/settings",{"analytics_level":"full"})
for x in c.get(Y): c.delete(f"{Y}/{x['id']}")
for x in c.get(P): c.delete(f"{P}/{x['id']}")
def ok(name,r,want): check(name,c.status==want,(c.status,r))
class Tg(http.server.BaseHTTPRequestHandler): # a Telegram with one chat
    ups=[]; told=[]
    def log_message(s,*a): pass
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "null"); m=s.path.split("/")[-1]; r=True
        if m=="getMe": r={"id":1,"username":"shop_bot"}
        elif m=="getUpdates":
            e=time.time()+2; r=[]
            while time.time()<e and not r: r=[u for u in Tg.ups if u["update_id"]>=b["offset"]]; time.sleep(.1)
        elif m=="sendMessage": Tg.told.append(b["text"]); r={"message_id":len(Tg.told)}
        b=json.dumps({"ok":True,"result":r}).encode(); s.send_response(200); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
http.server.ThreadingHTTPServer.allow_reuse_address=True; web=http.server.ThreadingHTTPServer(("",9103),Tg); threading.Thread(target=web.serve_forever,daemon=True).start()
c.put("/api/system/telegram",{"token":"20700:"+"a"*35}); code=c.post("/api/me/telegram")["url"].split("start=")[1]; f={"id":207,"first_name":"Ann","language_code":"en"}
Tg.ups.append({"update_id":1,"message":{"message_id":5,"from":f,"chat":{"id":207,"type":"private"},"text":"/start "+code}})
print("== the places")
ok("a place needs a name",c.post(P,{"name":" "}),400); ok("and hours that exist",c.post(P,{"name":"x","hours":[{"days":[9],"from":900,"to":1900}]}),400)
a=c.post(P,{"name":"Coffee (Main St)","silent":1},want=201); K=a["link"].split("/")[-1]; U=f"/api/public/demo/place/{K}"; check("it has a private link from the beginning",len(K)>=18 and "/demo/place/" in a["link"],a); check("nobody has opened it yet",a["now"]["state"]=="never" and a["now"]["open"],a["now"])
quiet=c.post(P,{"name":"Library","silent":1}); back=c.post(P,{"name":"Gym","silent":1}); off=c.post(P,{"name":"Closed shop","silent":1,"hours":[{"days":[],"from":int(time.strftime("%H%M",time.gmtime(time.time()+7200))),"to":int(time.strftime("%H%M",time.gmtime(time.time()+10800)))}]})
sql(f"UPDATE shop_places SET seen_at=now()-interval '3 hours', played_at=now()-interval '3 hours' WHERE id IN ({quiet['id']},{off['id']})"); sql(f"UPDATE shop_places SET seen_at=now(), told_at=now()-interval '42 minutes' WHERE id={back['id']}")
KB=back["link"].split("/")[-1]; beat=lambda: v2.post(f"/api/public/demo/place/{KB}",{"device":"g","state":"on","volume":1}); beat()
x=v.get(U); check("its page knows what to do",v.status==200 and x["plan"]["name"]=="Coffee (Main St)" and x["plan"]["always"] and x["streams"] and x["station"],x); check("the clock of the server is in it",abs(x["plan"]["now"]/1000-time.time())<5)
v.get("/api/public/demo/place/nothing"); check("another address opens nothing",v.status==404); h=v.get(f"/demo/place/{K}"); check("search engines stay out, and the page says nothing of what it opens",v.headers.get("X-Robots-Tag")=="noindex" and b"og:title" not in h and b"place/"+K.encode()+b"/manifest" in h,h[:300])
m=v.get(U+"/manifest.webmanifest"); check("it can be put on the home screen",m["display"]=="fullscreen" and m["start_url"]=="/demo/place/"+K and "Coffee" in m["name"],m)
now=lambda i: next(y for y in c.get(P) if y["id"]==i)["now"]
for s,vol,want in (("on",.5,"on"),("on",0,"mute"),("hand",.5,"hand"),("rubbish",.5,"wait")): v.post(U,{"device":"one","state":s,"volume":vol}); check(f"   {s} at {vol}: {want}",now(a["id"])["state"]==want,now(a["id"]))
v.post(U,{"device":"two","state":"on","volume":.4}); n=now(a["id"]); check("with two tablets, one that plays is enough",n["state"]=="on" and n["devices"]==2 and n["volume"]==.4,n)
x=v.get(f"/api/public/demo/place/{off['link'].split('/')[-1]}")["plan"]; check("a place that is closed knows when it opens",not x["always"] and x["open"] and 7000<x["open"][0][0]/1000-time.time()<7300,x["open"][:2]); check("   and the station sees it",not now(off["id"])["open"] and now(off["id"])["until"])
print("== one device, with its name")
def listen(key,ua,ip):
    s=socket.create_connection((HOST,8080)); s.sendall(f"GET {urllib.parse.urlsplit(x0['url']).path}?place={key} HTTP/1.1\r\nHost: x\r\nUser-Agent: {ua}\r\nX-Forwarded-For: {ip}\r\n\r\n".encode()); s.recv(4000); return s
x0=v.get(U)["streams"][0]; l=[listen(K,"Mozilla/5.0 (iPad) Safari/605","203.0.113.7"),listen(K,"Mozilla/5.0 (Windows NT 10.0) Chrome/130","203.0.113.8")]; time.sleep(1.5)
L=[y for y in c.get(S+"/reports/listeners/live") if y["device"]=="shop"]
check("both lines are there",len(L)==2,L); check("with the name of the place",L and all(y["client"]=="Coffee Main St" for y in L),L)
time.sleep(.5); r=sql(f"SELECT count(*),count(DISTINCT hash) FROM listeners WHERE station_id={st['id']} AND device='shop' AND client='Coffee Main St' AND ended_at IS NULL")[0]; check("and in the statistics it is one",r[1]=="1",r)
for s in l: s.close()
print("== said only there")
t=upload(c,S,"offer.wav",tone(2.5,207,ext="wav"),"t207"); long=upload(c,S,"long.mp3",tone(200,208),"t207")
at=int(time.strftime("%H%M",time.gmtime(time.time()+1500))); far=int(time.strftime("%H%M",time.gmtime(time.time()+14400)))
ok("a recording that is too long is refused",c.post(Y,{"name":"x","what":"track","media_id":long["id"],"at":[at]}),400); ok("a text without words too",c.post(Y,{"name":"x","what":"text","text":"","voice":VOICE,"at":[at]}),400); ok("and every minute",c.post(Y,{"name":"x","what":"track","media_id":t["id"],"every":1}),400); ok("and a place of nobody",c.post(Y,{"name":"x","what":"track","media_id":t["id"],"at":[at],"places":[999999]}),400)
o=c.post(Y,{"name":"Offer","what":"track","media_id":t["id"],"at":[at,far],"places":[a["id"]]},want=201); w=c.post(Y,{"name":"Time","what":"text","text":"Welcome to {place}. It is {time}","voice":VOICE,"at":[at]},want=201); u=c.post(Y,{"name":"Hello","what":"text","text":"Welcome to {place}","voice":VOICE,"at":[at]},want=201)
s=v.get(U)["plan"]["says"]; check("the page knows the next ones, and only those of the next hours",[(y["name"],y["fresh"]) for y in s]==[("Offer",False),("Time",True),("Hello",False)],s); check("   at their time",all(0<s[0]["at"]/1000-time.time()<1510 for y in s))
check("another place hears only what is for all",[y["name"] for y in v.get(f"/api/public/demo/place/{KB}")["plan"]["says"]]==["Time","Hello"])
g=lambda y,when=None,key=K: v.get(f"/api/public/demo/place/{key}/say/{y['id']}?at={when or y['at']}")
b=g(s[0]); d=seconds(b)[0]; check("the recording arrives ready",v.status==200 and v.headers["Content-Type"]=="audio/mpeg" and 2.3<d<2.8,(v.status,d)); g(s[0],s[0]["at"]+60000); check("not at a time that is not its own",v.status==404,v.status); g(s[0],key=KB); check("nor in another place",v.status==404,v.status)
g(s[1]); check("a text with the time in it waits for the last minutes",v.status==404,v.status)
os.makedirs("/tmp/v",exist_ok=True); start(c,S); b=g(s[2]); d=seconds(b)[0]; check("a text is read aloud",v.status==200 and d>.5,(v.status,d,b[:200] if v.status!=200 else ""))
b=c.req("POST",Y+"/listen?place=The bar",{"what":"text","text":"Welcome to {place}","voice":VOICE}); check("it can be heard before",c.status==200 and len(b)>3000,(c.status,str(b)[:200]))
n=c.post(S+"/announcements",{"name":"t207","text":"Hello from {station}","voice":VOICE,"minute":1,"is_enabled":False}); q=c.post(Y,{"name":"Ours","what":"announcement","says_id":n["id"],"at":[at]},want=201); s=[y for y in v.get(U)["plan"]["says"] if y["name"]=="Ours"]; b=g(s[0]); check("one of the announcements of the station too",v.status==200 and seconds(b)[0]>.5,(v.status,b[:200] if v.status!=200 else ""))
v.post(U,{"device":"one","state":"on","volume":.5,"said":{"id":o["id"],"at":s[0]["at"]}}); check("the station sees what was said",now(a["id"])["said"]["id"]==o["id"]); c.put(f"{Y}/{o['id']}",{"is_enabled":False}); check("turned off, nobody hears it",not [y for y in v.get(U)["plan"]["says"] if y["name"]=="Offer"])
y=c.req("GET",S+"/file"); check("the places are in the file of the settings, without their link",b"Coffee (Main St)" in y and b"Offer" in y and K.encode() not in y)
print("== a place that is silent")
e=time.time()+75
while time.time()<e and not (any("Library" in x for x in Tg.told) and any("Gym" in x for x in Tg.told)): beat(); time.sleep(2)
T=[x for x in Tg.told if "🔇" in x or "🔊" in x]; check("the station is told, with the reason",any("Library has been silent for" in x and "does not answer" in x and "/places" in x for x in T),Tg.told); check("and when it plays again",any("Gym plays again, after 42 minutes" in x or "Gym plays again, after 43 minutes" in x for x in T),T); check("not for who is closed, nor for who plays",not any("Closed shop" in x or "Coffee" in x for x in T),T); check("only once",sum("Library" in x for x in T)==1)
print("== the link")
n=c.post(f"{P}/{a['id']}/link")["link"].split("/")[-1]; v.get(U); check("a new link closes the one before",v.status==404); v.get(f"/api/public/demo/place/{n}"); check("and works",v.status==200); c.delete(f"{P}/{a['id']}/link",want=200); v.get(f"/api/public/demo/place/{n}"); check("closed",v.status==404)
c.delete(f"{P}/{a['id']}",want=200); k=c.get(Y); check("without the place, what was said there is for nobody, not for everybody",next(y for y in k if y["id"]==o["id"])["places"]==[a["id"]],k)
for x in c.get(Y): c.delete(f"{Y}/{x['id']}")
for x in c.get(P): c.delete(f"{P}/{x['id']}")
stop(); c.put("/api/settings",{"analytics_level":old["analytics_level"]}); c.put("/api/system/telegram",{"token":""}); c.delete(f"{S}/announcements/{q['says_id']}")
for x in (t,long): c.delete(f"{S}/media/{x['id']}")
web.shutdown(); done()
