"""Other servers that freeze with the connection open, or that stumble: the station does not stop with them, and what it says keeps its order."""
from lib import *
import http.client, http.server, threading, uuid
c=admin(); ME=os.popen("hostname -i").read().split()[0]; os.makedirs("snd",exist_ok=True)
for x in c.get("/api/stations"):
    if x["short_name"].startswith("t192"): c.delete(f"/api/stations/{x['short_name']}?files=1&confirm={x['short_name']}")
def wait(f,t=25,every=.5):
    e=time.time()+t
    while time.time()<e:
        v=f()
        if v: return v
        time.sleep(every)
n=c.post("/api/stations",{"name":"T192 frozen"})["short_name"]; T="/api/stations/"+n; c.put(T,{"broadcast":{**c.get(T)["broadcast"],"sleep_minutes":0}})
p=c.get(T+"/playlists")[0]["id"]; ids=[]
for i in range(3):
    f=f"snd/t192-{i}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency=300:duration={60+i}","-metadata",f"title=Ours {i}","-b:a","128k",f],check=True); d=open(f,"rb").read()
    ids.append(c.req("POST",T+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(d),"name":os.path.basename(f),"dir":""}),raw=d)["media"]["id"])
c.post(T+f"/playlists/{p}/songs",{"ids":ids})

def server(port,talk): # talk gets the connection, once the question has been read
    s=socket.socket(); s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1); s.setsockopt(socket.SOL_SOCKET,socket.SO_RCVBUF,8192); s.bind(("",port)); s.listen(50); seen=[]
    def one(k):
        try: k.recv(4096); seen.append(k); talk(k)
        except OSError: pass
    def run():
        while True: threading.Thread(target=one,args=(s.accept()[0],),daemon=True).start()
    threading.Thread(target=run,daemon=True).start(); return seen
def longest(secs): # the longest time without a byte for who listens
    h=http.client.HTTPConnection(HOST,8080,timeout=60); h.request("GET",urllib.parse.urlparse(c.get(f"/api/public/{n}/nowplaying")["listen_url"]).path); r=h.getresponse(); end=time.time()+secs; last=time.time(); gap=0
    while time.time()<end:
        if not r.read1(65536): return 99
        gap=max(gap,time.time()-last); last=time.time()
    h.close(); return round(gap,1)
def on_air(): c.post(T+"/restart"); return wait(lambda: (c.get(T+"/overview").get("on_air") or {}).get("title"),40)

print("== an external server"); held=server(9192,lambda k: k.sendall(b"HTTP/1.0 200 OK\r\n\r\n")) # it takes the connection and never reads
r=c.post(T+"/relays",{"display_name":"frozen","type":"icecast","url":f"http://{ME}:9192","mount":"/x","enable_autodj":True,"source_host":ME,"source_port":9192,"source_mount":"/x","source_password":"x","format":"mp3","bitrate":320})
check("on air",on_air()); check("it is connected",wait(lambda: held,30)); g=longest(60); check("who listens here does not notice",g<4,g); check("it is tried again",len(held)>1,len(held)); c.delete(T+f"/relays/{r['id']}")

print("== a stream that is relayed"); subprocess.run("ffmpeg -y -v error -f lavfi -i sine=900:duration=90 -b:a 128k snd/t192-far.mp3",shell=True,check=True); far=open("snd/t192-far.mp3","rb").read(); froze=[]
def talk(k): # an Icecast that plays for 25 seconds, and then nothing, with the connection open
    if froze: return
    froze.append(0); k.sendall(b"HTTP/1.0 200 OK\r\nServer: Icecast 2.4.4\r\nContent-Type: audio/mpeg\r\nicy-name: x\r\nicy-br: 128\r\n\r\n"+far[:64000]); t=time.time(); i=64000
    while time.time()-t<25: j=64000+int((time.time()-t)*16000); k.sendall(far[i:j]); i=j; time.sleep(.1)
    froze[0]=time.time()
server(9193,talk)
q=c.post(T+"/playlists",{"name":"Far","type":"default","source":"remote","remote_type":"stream","remote_url":f"http://{ME}:9193/x","is_enabled":True}); check("added",c.status==201,q); check("on air",on_air())
check("it plays",wait(lambda: froze,40)); g=longest(60); check("it froze meanwhile",froze and froze[0]>0,froze); check("the music of the station comes in at once",g<4,g)

print("== an integration that stumbles"); heard=[]; fell=[]
class Hook(http.server.BaseHTTPRequestHandler):
    def log_message(s,*a): pass
    def do_POST(s):
        e=json.loads(s.rfile.read(int(s.headers["Content-Length"])))["event"]; bad=e=="station_offline" and not fell # the first one goes wrong: it is sent again three seconds later
        (fell if bad else heard).append(e); s.send_response(500 if bad else 200); s.end_headers()
h=http.server.ThreadingHTTPServer(("",9194),Hook); threading.Thread(target=h.serve_forever,daemon=True).start()
c.delete(f"{T}/playlists/{q['id']}"); r=c.post(T+"/webhooks",{"name":"t192","type":"generic","is_enabled":True,"triggers":["station_online","station_offline"],"config":{"url":f"http://{ME}:9194/"}}); check("added",c.status==201,r)
check("the station starts again",on_air()); wait(lambda: len(heard)>1,20); check("it hears that the station stopped, and then that it is back",fell and heard==["station_offline","station_online"],(fell,heard)); h.shutdown()
c.delete(T+"?files=1&confirm="+n); done()
