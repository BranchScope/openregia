"""Updates from the control panel. The list of versions comes from a fake GitHub, and the helper is played by this test."""
from lib import *
import http.server, os, threading

class Hub(http.server.BaseHTTPRequestHandler):
    answer=[200,[]]
    seen=[]; carrier="1"
    def do_GET(self):
        Hub.seen.append({k.lower():v for k,v in self.headers.items()}); code,b=Hub.answer; b=json.dumps(b).encode()
        if "compose" in self.path: code,b=200,f"services:\n  carrier:\n    image: ghcr.io/x/openregia:carrier-{Hub.carrier}\n".encode()
        self.send_response(code); self.send_header("Content-Length",str(len(b))); self.end_headers(); self.wfile.write(b)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9102),Hub).serve_forever,daemon=True).start()
def out(v,**k): return {"tag_name":"v"+v,"name":"OpenRegia "+v,"body":"**News**\n\n- one","html_url":"https://github.com/x/"+v,"published_at":"2027-01-01T10:00:00Z","draft":False,"prerelease":False,**k}

c=admin(); me=c.get("/api/status")["version"]; U="/api/system/updates"
print("== what is out")
Hub.answer=[200,[out("99.0.0-beta"),out("98.0.0",prerelease=True),out("97.0.0",draft=True),out("9.10.0"),out("9.9.1"),out(me),out("0.1.0")]]
u=c.post(U+"/check"); check("the last version, compared as a number",u["latest"]=="9.10.0" and [x["version"] for x in u["news"]]==["9.10.0","9.9.1"],u)
check("nothing about this server is told",Hub.seen and Hub.seen[-1]["user-agent"]=="OpenRegia" and me not in str(Hub.seen[-1]),Hub.seen)
check("it says that the carrier changes too, and that nobody is live",u["cuts"] is True and u["live"]==[],(u["cuts"],u["live"]))
Hub.carrier="x"; check("and nothing when it is not known",c.post(U+"/check")["cuts"] is False)
check("administrators see it in every page",c.get("/api/status")["update"]=="9.10.0"); check("nobody else does",C().get("/api/status")["update"]=="")
Hub.answer=[403,{}]; u=c.post(U+"/check"); check("GitHub refuses: it says so, and what was known stays","403" in u["error"] and u["latest"]=="9.10.0",u)
print("== without the helper")
check("it gives the command",u["way"]=="command",u); c.post(U,{"version":"9.10.0"}); check("and does not try",c.status==400,c.status)
print("== with the helper")
box="/updates"; ok=os.path.isdir(box)
check("the shared folder is there",ok)
if ok:
    def put(f,s): open(f"{box}/{f}","w").write(s)
    put("alive",""); check("the button is on",c.get(U)["way"]=="button")
    c.post(U,{"version":"0.1.0"}); check("an old version is refused",c.status==400,c.status); c.post(U,{"version":"9.10.0; rm -rf /"}); check("and what is not a version",c.status==400 and not os.path.exists(box+"/request"),c.status)
    c.post(U,{"version":"9.10.0"}); check("asked",c.status in (200,204) and open(box+"/request").read()=="9.10.0",c.status); check("it is running",c.get(U)["state"]=="running")
    c.post(U,{"version":"9.10.0"}); check("only one at a time",c.status==400,c.status)
    os.remove(box+"/request"); put("state",'{"state":"running","version":"9.10.0"}'); put("log","Saving a backup\n"); u=c.get(U); check("how it goes",u["state"]=="running" and "backup" in u["log"],u)
    put("state",'{"state":"failed","version":"9.10.0"}'); u=c.get(U); check("it went wrong",u["state"]=="failed" and u["target"]=="9.10.0" and u["log"],u)
    c.post(U,{"version":"9.10.0"}); check("it can be tried again",c.status in (200,204),c.status)
    for f in ("alive","state","log","request"): os.path.exists(f"{box}/{f}") and os.remove(f"{box}/{f}")
done()
