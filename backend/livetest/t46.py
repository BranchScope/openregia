"""What strangers, limited people and hostile files must not manage to do."""
from lib import *
import http.server, threading, uuid
c=admin(); S="/api/stations/demo"; ME="openregia-ci-tool"; sid=c.get(S)["id"]
PWD="sample-T46-2026"
def wait(f,t=40,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
class H(http.server.BaseHTTPRequestHandler): # a server of somebody else, which sends whoever calls it back inside
    seen=[]
    def go(s):
        n=int(s.headers.get("Content-Length") or 0); s.rfile.read(n); H.seen.append((s.path,dict(s.headers)))
        if s.path.startswith("/inside"): s.send_response(307); s.send_header("Location","http://127.0.0.1:7999/keys"); s.end_headers()
        else: s.send_response(200); s.end_headers(); s.wfile.write(b"ok")
    do_GET=do_POST=do_PUT=go
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9146),H).serve_forever,daemon=True).start()

print("== addresses that lead inside the server")
inside="inside the server"
hook=lambda url,**k: c.post(S+"/webhooks",{"name":"t46","type":"generic","is_enabled":False,"triggers":["song_changed"],"config":{"url":url,**k}})
for x in ("http://127.0.0.1:7999/x","http://169.254.169.254/latest/meta-data/","http://[::1]:7999/","http://[::ffff:127.0.0.1]:7999/","http://localhost:7999/","http://0.0.0.0:7999/"):
    r=hook(x); check("integration to "+x,c.status==400 and inside in json.dumps(r),(c.status,r))
r=c.post(S+"/playlists",{"name":"t46","source":"remote","remote_url":"http://127.0.0.1:7999/list","remote_type":"playlist"}); check("remote music",c.status==400 and inside in json.dumps(r),(c.status,r))
r=c.post(S+"/mounts",{"name":"t46","format":"mp3","bitrate":128,"relay_url":"http://127.0.0.1:7999/live"}); check("relay of a stream",c.status==400 and inside in json.dumps(r),(c.status,r))
r=c.post(S+"/mounts",{"name":"t46","format":"mp3","bitrate":128,"relay_url":"http://127.0.0.1:8000/listen/demo/radio.mp3"}); check("but a station can take another one of this server",c.status in (200,201),(c.status,r)); c.delete(f"{S}/mounts/{r.get('id')}")
r=c.post(S+"/relays",{"display_name":"t46","type":"icecast","url":"http://127.0.0.1:7999","mount":"/x"}); check("external server",c.status==400 and inside in json.dumps(r),(c.status,r))
r=c.post(S+"/lives",{"name":"t46","platform":"custom","address":"rtmp://127.0.0.1:7999/live","key":"k","is_enabled":False}); check("live video",c.status==400 and inside in json.dumps(r),(c.status,r))
r=hook(f"http://{ME}:9146/inside"); check("one that looks fine is accepted",c.status==201,r); w=r["id"]
r=c.post(f"{S}/webhooks/{w}/test"); check("but it can't lead inside later",c.status==400 and inside in json.dumps(r) and any(p=="/inside" for p,_ in H.seen),(c.status,r)); c.delete(f"{S}/webhooks/{w}")

print("== secrets don't follow a new address")
r=hook(f"http://{ME}:9146/ok",username="u",password="hidden-46"); w=r["id"]; check("saved, and hidden","hidden-46" not in json.dumps(r),r)
y=c.get(f"{S}/webhooks/{w}"); r=c.put(f"{S}/webhooks/{w}",{**y,"config":{**y["config"],"url":f"http://{ME}:9146/other"}}); check("another page of the same server",c.status==200,(c.status,r))
r=c.put(f"{S}/webhooks/{w}",{**y,"config":{**y["config"],"url":"http://collector.example.test/x"}}); check("another server wants the password again",c.status==400 and "again" in json.dumps(r),(c.status,r)); c.delete(f"{S}/webhooks/{w}")
l=c.post(S+"/lives",{"name":"t46","platform":"custom","address":f"rtmp://{ME}:1946/live","key":"stream-46","is_enabled":False}); check("a live",c.status in (200,201),l)
r=c.put(f"{S}/lives/{l['id']}",{**l,"address":"rtmp://collector.example.test/live"}); check("its key too",c.status==400 and "again" in json.dumps(r),(c.status,r)); c.delete(f"{S}/lives/{l['id']}")

print("== somebody who runs a station, but not the server")
for u in c.get("/api/users"):
    if u["email"].startswith("t46-"): c.delete(f"/api/users/{u['id']}")
for r in c.get("/api/roles"):
    if r["name"].startswith("t46"): c.delete(f"/api/roles/{r['id']}")
acts=["profile","broadcast","media","playlists","webhooks","mounts","relays"]
ro=c.post("/api/roles",{"name":"t46 boss","global":["settings"],"stations":[{"station_id":sid,"actions":acts}]}); check("role",c.status in (200,201),ro)
u=c.post("/api/users",{"name":"Boss","email":"t46-boss@example.test","password":PWD,"role_ids":[ro["id"]]}); m=C(); m.post("/api/auth/login",{"email":"t46-boss@example.test","password":PWD}); check("signed in",m.status==200,m.status)
was=c.get(S); r=m.put(S,{"description":"By the boss","broadcast":{"custom_top":"process.run('id')","stereo_tool_key":"x"},"branding":{"public_js":"alert(1)"},"fallback_path":"/etc/passwd"}); check("they change what is theirs",m.status==200,(m.status,r)); st=c.get(S)
check("not the code of the audio engine, nor of the page",st["broadcast"]["custom_top"]==was["broadcast"]["custom_top"] and st["branding"].get("public_js","")==was["branding"].get("public_js",""),st["broadcast"]); check("nor a file of the server",st.get("fallback_path")==was.get("fallback_path"),st.get("fallback_path")); check("the rest arrived",st["description"]=="By the boss",st["description"]); c.put(S,{"description":was["description"]})
base=c.get("/api/settings"); r=m.put("/api/settings",{"base_url":"http://collector.example.test","smtp_host":"collector.example.test","trust_proxy":True}); now=c.get("/api/settings"); check("not the address of the server, nor its mail",all(now.get(k)==base.get(k) for k in ("base_url","smtp_host","trust_proxy")),(m.status,r))
r=m.put(S,{"name":"A\u0001 b\u0007\nradio"}); check("names lose what can't be read",c.get(S)["name"]=="A b radio",(m.status,r)); c.put(S,{"name":was["name"]})

print("== signing in")
x=C(); x.req("POST","/api/auth/login",{"email":"t46-boss@example.test","password":PWD},headers={"X-OpenRegia":"","Origin":"http://elsewhere.example.test"}); check("not from another site",x.status==403,x.status)
r=C(); r.post("/api/auth/login",{"email":"x"*4000+"@example.test","password":"x"}); check("a very long email",r.status==401,r.status)
got=[]; k=C()
for i in range(10): k.post("/api/auth/login",{"email":"t46-boss@example.test","password":f"wrong{i}"}); got.append(k.status)
check("wrong passwords come to an end",got[0]==401 and got[-1]==429,got); m.get("/api/me"); check("who is already in stays in",m.status==200,m.status)

print("== files that aren't what they say")
def send(name,b):
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":""}),raw=b); time.sleep(4)
    return r,[f for f in (c.get(S+"/media?q="+name.split(".")[0]) or {}).get("files",[])]
r,f=send("t46list.mp3",b"ffconcat version 1.0\nfile '/etc/passwd'\nfile 'http://127.0.0.1:7999/x'\n"); check("a list of other files isn't music",not any(x.get("length") for x in f),(r,f))
r,f=send("t46hls.mp3",f"#EXTM3U\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\nhttp://{ME}:9146/leak.ts\n#EXT-X-ENDLIST\n".encode()); check("nor one of another server, which nobody calls",not any(x.get("length") for x in f) and not any("leak" in p for p,_ in H.seen),(r,f))
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","sine=600","-t","8","-metadata","title=t46 \" # quote","-metadata","artist=A\\nB","-b:a","96k","/tmp/t46good.mp3"],check=True); r,f=send("t46good.mp3",open("/tmp/t46good.mp3","rb").read()); check("true music still is",any(7<x.get("length",0)<9 for x in f),(r,f))
for q in ("t46","quote"):
    for x in (c.get(S+"/media?q="+q) or {}).get("files",[]): c.delete(f"{S}/media/{x['id']}")
c.delete(f"/api/users/{u['id']}"); c.delete(f"/api/roles/{ro['id']}"); done()
