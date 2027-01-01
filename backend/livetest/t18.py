"""A standby server: it copies everything, goes on air when the main one stops, and steps back when it returns.
Phases: join, down (the main server is off), up (it is back), promote (it is off again, for good)."""
from lib import *
import http.server, threading, socket, re
phase=sys.argv[1] if len(sys.argv)>1 else "join"; MAIN="openregia-ci-app"; SPARE="openregia-ci-spare"; S="/api/stations/demo"; F="/tmp/dns.json"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        try: r=f()
        except (TypeError,KeyError): r=None # while the database is being replaced the answer is an error
        if r: return r
        time.sleep(every)
    return f()
class CF(http.server.BaseHTTPRequestHandler): # just enough of Cloudflare: one zone with one record
    def log_message(s,*a): pass
    def go(s):
        d=json.load(open(F)); ok=s.headers.get("Authorization")=="Bearer good-key"; r=[]
        if not ok: b={"success":False,"errors":[{"message":"Invalid API token"}],"result":None}
        else:
            if s.path.startswith("/zones?"): r=[{"id":"z1"}] if s.path.endswith("name=example.test") else []
            elif s.command=="PATCH": d["ip"]=json.loads(s.rfile.read(int(s.headers["Content-Length"])))["content"]; d["changes"]+=1; json.dump(d,open(F,"w")); r={}
            elif "dns_records" in s.path: r=[{"id":"r1","content":d["ip"]}] if "name=radio.example.test" in s.path else []
            b={"success":True,"result":r}
        b=json.dumps(b).encode(); s.send_response(200 if ok else 403); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    do_GET=do_PATCH=go
dns=lambda: json.load(open(F))
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",5577),CF).serve_forever,daemon=True).start()
def heard(host,mount=None): # seconds of real sound in 6 seconds of listening
    u=C(host).get("/api/public/demo/nowplaying"); m=mount or (u.get("station") or {}).get("listen_url") or "/listen/demo/radio.mp3"; m=urllib.parse.urlparse(m).path
    r=subprocess.run(["ffmpeg","-hide_banner","-t","6","-i",f"http://{host}:8080{m}","-af","volumedetect","-f","null","-"],capture_output=True,text=True,timeout=40).stderr
    v=re.search(r"mean_volume: (-?[\d.]+) dB",r); return v and float(v[1])>-60, r[-300:]
if phase=="join":
    c=admin(MAIN); x=C(SPARE); check("the second server is empty",x.get("/api/status")["setup_done"] is False,x.get("/api/status"))
    print("== pairing"); C(MAIN).post("/api/standby/code",{"address":f"http://{MAIN}:8080"}); 
    r=c.post("/api/standby/code",{"address":f"http://{MAIN}:8080"}); check("code created",c.status==200 and "#" in r["code"],r); code=r["code"]
    check("the page of the main server shows it is paired",c.get("/api/standby")["paired"] is True)
    x.post("/api/standby/join",{"code":code[:-3]+"xxx","address":f"http://{SPARE}:8080"}); check("wrong code refused",x.status>=400,x.status)
    c.post("/api/standby/join",{"code":code,"address":""}); check("a server can't stand by for itself",c.status==400,c.status)
    n=C(MAIN); n.req("GET","/api/standby/snapshot"); check("the copy needs the key",n.status==403,n.status)
    r=x.post("/api/standby/join",{"code":code,"address":f"http://{SPARE}:8080"}); check("paired",x.status==200,r)
    r=wait(lambda: C(SPARE).get("/api/status").get("standby")); check("it knows it is a standby server",r)
    d=wait(lambda: (lambda k: k if k.get("peer",{}).get("copied") else None)(c.get("/api/standby")),120); check("first copy finished",d,c.get("/api/standby"))
    print("== the copy"); y=admin(SPARE); check("same accounts",y.status==200,y.status)
    a={m["path"]:m["id"] for m in c.get(S+"/media?flat=1&limit=500")["files"]}; b={m["path"]:m["id"] for m in y.get(S+"/media?flat=1&limit=500")["files"]}; check("same music",a==b and len(a)>5,(len(a),len(b)))
    i=next(iter(b.values())); z=y.req("GET",S+f"/media/{i}/audio"); check("the files are really there",y.status in (200,206) and len(z)>10000,(y.status,len(z)))
    k=y.get("/api/keys"); check("its secrets are open there too: the key came with the copy",y.status==200 and k["locked"]==[] and k["id"]==c.get("/api/keys")["id"],k); y.post("/api/keys/code",{"password":PW}); check("the recovery code is made on the main server",y.status==409,y.status)
    check("same playlists",[p["name"] for p in c.get(S+"/playlists")]==[p["name"] for p in y.get(S+"/playlists")])
    r=y.put(S,{"name":"Changed here"}); check("changes are refused here",y.status>=400 and "standby" in str(r).lower(),(y.status,r))
    check("it isn't on air",not C(SPARE).get("/api/public/demo/nowplaying").get("online") and not heard(SPARE)[0])
    check("pages of the main server know the second address",C(MAIN).get("/api/public/demo")["standby"]==f"http://{SPARE}:8080",C(MAIN).get("/api/public/demo").get("standby"))
    print("== settings"); json.dump({"ip":socket.gethostbyname(MAIN),"changes":0},open(F,"w"))
    st={"address":f"http://{SPARE}:8080","wait":10,"every":5,"dns_name":"radio.example.test","dns_ip":socket.gethostbyname(SPARE)}
    r=y.put("/api/standby",{**st,"dns_token":"bad"}); check("wrong Cloudflare key refused, with the reason","Invalid API token" in str(r),r)
    r=y.put("/api/standby",{**st,"dns_name":"other.example.test","dns_token":"good-key"}); check("unknown name refused",y.status==400,r)
    r=y.put("/api/standby",{**st,"dns_token":"good-key"}); check("saved",y.status==200 and r["state"]["has_dns"] and not r["state"].get("dns_token") and not r["state"].get("key"),r); check("nothing changed in the DNS",dns()["changes"]==0)
    print("== a change on the main server"); c.post(S+"/playlists",{"name":"t18 new","type":"default","is_enabled":True},want=201); y.post("/api/standby/copy"); r=wait(lambda: any(p["name"]=="t18 new" for p in y.get(S+"/playlists") or []),60); check("arrives with the next copy, still signed in",r,y.status)
    wait(lambda: not y.get("/api/standby")["state"]["copying"])
if phase=="down":
    t=time.time(); y=admin(SPARE); r=wait(lambda: y.get("/api/standby")["state"]["active"],60); print(f"   on air after {time.time()-t:.0f} s"); check("it takes over by itself",r,y.get("/api/standby"))
    r=wait(lambda: C(SPARE).get("/api/public/demo/nowplaying").get("online") is not False and heard(SPARE)[0],40); check("the station can be heard",r,heard(SPARE)[1])
    r=wait(lambda: dns()["ip"]==socket.gethostbyname(SPARE),40); check("the domain leads here",r,(dns(),y.get("/api/standby")["state"].get("dns_error")))
    h=C(SPARE); p=h.get("/api/public/demo"); hls=next((q for q in [p.get("hls"),p.get("hls_url")] if isinstance(q,str) and q),"/hls/demo/live.m3u8"); h.req("GET",urllib.parse.urlparse(hls).path,headers={"Origin":"http://elsewhere.test"}); check("pages opened from the other address can play it (CORS)",h.headers.get("Access-Control-Allow-Origin")=="*",(hls,h.status,h.headers))
    y.post(S+"/skip"); check("it can be operated while on air",y.status==200,y.status)
if phase=="up":
    y=admin(SPARE); wait(lambda: y.get("/api/standby")["state"]["answers"],40); check("it sees that the main server is back",y.get("/api/standby")["state"]["answers"]); check("it doesn't stop at once",y.get("/api/standby")["state"]["active"])
    ip=dns()["ip"]; r=wait(lambda: dns()["ip"]!=ip,100); check("the domain goes back first",r and dns()["ip"]==socket.gethostbyname(MAIN),dns()); check("while players move, both are on air",y.get("/api/standby")["state"]["active"] and heard(MAIN)[0])
    r=wait(lambda: not y.get("/api/standby")["state"]["active"],130); check("then it steps back",r,y.get("/api/standby")); time.sleep(3); check("and is silent",not heard(SPARE)[0])
if phase=="promote":
    y=admin(SPARE); r=wait(lambda: y.get("/api/standby")["state"]["active"],60); check("on air again",r and wait(lambda: heard(SPARE)[0],40)); r=y.post("/api/standby/promote"); check("promoted",y.status==200,r); check("it is a main server now",y.get("/api/standby")["role"]=="main" and not C(SPARE).get("/api/status").get("standby"),y.get("/api/standby"))
    check("still on air",heard(SPARE)[0]); y.put(S,{"description":"Changed here"}); check("and accepts changes",y.status==200,y.status)
done()
