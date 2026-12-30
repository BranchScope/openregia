"""The check-up: every problem it looks for is caused here, and it has to notice."""
from lib import *
import http.server, threading, socket
class Clock(http.server.BaseHTTPRequestHandler):
    late=0
    def do_HEAD(self):
        self.send_response_only(200); self.send_header("Date",time.strftime("%a, %d %b %Y %H:%M:%S GMT",time.gmtime(time.time()-Clock.late))); self.end_headers()
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9105),Clock).serve_forever,daemon=True).start()
door=socket.create_server(("",9106)) # a platform that opens the door and says nothing
c=admin(); S="/api/stations/1"
def up(who=c):
    t=time.time(); g=who.post(S+"/checkup"); return g,{x["name"]:x["checks"] for x in g} if isinstance(g,list) else {},time.time()-t
def says(g,level,*words): return any(x["level"]==level and all(w.lower() in (x["title"]+" "+x["detail"]).lower() for w in words) for l in g.values() for x in l)
old=c.get("/api/settings"); base=old.get("base_url","")
c.put("/api/settings",{"base_url":f"http://{HOST}:8080"}); live=c.post(S+"/lives",{"name":"Fake platform","platform":"custom","address":"rtmp://openregia-ci-tool:9106/live","key":"x"})
raw,g,t=up(); print("  ",[(n,[(x["level"],x["title"]) for x in l]) for n,l in g.items()])
check("five parts, in a few seconds",len(g)==5 and t<30,(len(g),t)); check("the sound is measured",says(g,"ok","sounds good","LUFS")); check("the address leads here",says(g,"ok","leads here"))
check("without HTTPS it says so",says(g,"warning","without HTTPS")); check("the platform answers",says(g,"ok","Fake platform answers","key")); check("database, disk, memory, internet",all(says(g,"ok",w) for w in("Database answers","GB free on the disk","GB of memory","reaches the internet","saved and read")))
check("no text left untranslated","i18n:" not in json.dumps(raw)); it=admin(); check("in Italian too","Il server raggiunge internet" in json.dumps(it.req("POST",S+"/checkup",{},headers={"Accept-Language":"it"}),ensure_ascii=False))
Clock.late=300; door.close(); c.put("/api/settings",{"base_url":"http://openregia-ci-tool:9105"})
raw,g,t=up(); check("the clock is off",says(g,"warning","clock is","seconds off")); check("the address leads somewhere else",says(g,"error","leads to another server")); check("the platform doesn't answer",says(g,"error","Fake platform doesn't answer"),g.get("Live on the platforms")); check("closed ports",says(g,"warning","Port","can't be reached"))
c.put("/api/settings",{"base_url":"http://nowhere.invalid"}); raw,g,t=up(); check("a domain that doesn't exist",says(g,"error","nowhere.invalid doesn't answer"),g.get("From the outside"))
r=[]; th=[threading.Thread(target=lambda: r.append(admin().post(S+"/checkup"))) for _ in range(3)]; [x.start() for x in th]; [x.join() for x in th]
check("one at a time",sum(isinstance(x,list) for x in r)>=1 and any(isinstance(x,dict) and "already running" in str(x) for x in r),[type(x) for x in r])
check("strangers can't",C().post(S+"/checkup").get("code")=="login")
c.put("/api/settings",{"base_url":base}); c.delete(f"{S}/lives/{live['id']}"); done()
