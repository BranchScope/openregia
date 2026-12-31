"""The comments of the lives in one list, and the chosen one in the video: Twitch, YouTube and Kick are played by this test."""
from lib import *
import base64, datetime, http.server, socket, threading
c=admin(); S="/api/stations/demo"; ME=socket.gethostbyname(socket.gethostname())
def wait(f,t=60):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(1)
    return f()
# ---- Twitch: its chat
irc=socket.socket(); irc.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1); irc.bind(("0.0.0.0",9106)); irc.listen(4); rooms=[]; heard=[]
def twitch():
    while True:
        k,_=irc.accept(); f=k.makefile("r",encoding="utf8",newline="\n")
        for l in f:
            heard.append(l.strip())
            if l.startswith("JOIN"): k.sendall((f":justinfan1!x@x JOIN {l.split()[1]}\r\n").encode()); rooms.append(k); break
threading.Thread(target=twitch,daemon=True).start()
def say(who,text,id): rooms[-1].sendall(f"@badge-info=;display-name={who};id={id};mod=0 :{who.lower()}!a@a.tmi.twitch.tv PRIVMSG #radiolina :{text}\r\n".encode())
# ---- YouTube and Kick: their APIs
subprocess.run("openssl genrsa -out /tmp/k.pem 2048 2>/dev/null; openssl rsa -in /tmp/k.pem -pubout -out /tmp/k.pub 2>/dev/null",shell=True); asked=[]
def serve(port,f):
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(s): b=json.dumps(f(s)).encode(); s.send_response(200); s.send_header("Content-Type","application/json"); s.end_headers(); s.wfile.write(b)
        def log_message(*a): pass
    threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",port),H).serve_forever,daemon=True).start()
def youtube(s):
    if s.path.startswith("/liveChat"): asked.append(time.time()); return {"nextPageToken":"p2","pollingIntervalMillis":1000,"items":[{"id":"y1","snippet":{"displayMessage":"Ciao da YouTube","publishedAt":datetime.datetime.now(datetime.timezone.utc).isoformat()},"authorDetails":{"displayName":"Marco"}}]}
    if s.path.startswith("/channels"): return {"items":[{"id":"UC"+"a"*22}]}
    if s.path.startswith("/playlistItems"): return {"items":[]}
    return {"items":[{"id":"abcdefghijk","liveStreamingDetails":{"actualStartTime":"2026-01-01T00:00:00Z","concurrentViewers":"4","activeLiveChatId":"room"}}]}
serve(9107,youtube); serve(9108,lambda s:{"data":{"public_key":open("/tmp/k.pub").read()}})
for x in c.get(S+"/lives"): c.delete(f"{S}/lives/{x['id']}")
if not c.get(S+"/overview")["status"]["running"]: c.post(S+"/start"); wait(lambda: c.get(S+"/overview")["status"]["running"])
def take(port): return subprocess.Popen(["ffmpeg","-hide_banner","-v","error","-y","-listen","1","-timeout","100","-i",f"rtmp://0.0.0.0:{port}/live/x","-t","70","-c","copy",f"/tmp/chat{port}.flv"],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
srv=[take(p) for p in (1951,1952,1953)]; time.sleep(1); add=lambda **x: c.post(S+"/lives",{**x,"key":"x"})
tw=add(platform="twitch",name="On Twitch",address=f"rtmp://{ME}:1951/live",channel="radiolina"); yt=add(platform="youtube",name="On YouTube",address=f"rtmp://{ME}:1952/live",channel="abcdefghijk",app_secret="key"); fb=add(platform="facebook",name="On Facebook",address=f"rtmp://{ME}:1953/live")
check("three lives on air",wait(lambda: sum(x["status"]=="on_air" for x in c.get(S+"/lives"))==3,60),[(x["platform"],x["status"]) for x in c.get(S+"/lives")])
src=lambda: {x["platform"]:x["error"] for x in c.get(S+"/chat")["sources"]}
check("all of them are in the list",wait(lambda: len(src())==3,20),src()); check("Twitch is read without an account",wait(lambda: rooms and src().get("twitch")=="",15) and any(x.startswith("NICK justinfan") for x in heard),heard)
check("Facebook says that it keeps them",wait(lambda: src().get("facebook"),10),src())
say("Anna","Bella questa canzone!","t1"); say("Anna","Bella questa canzone!","t1"); say("Bob","\x01ACTION balla\x01","t2"); msgs=lambda: c.get(S+"/chat")["messages"]
check("Twitch arrives, once",wait(lambda: [m["text"] for m in msgs() if m["platform"]=="twitch"]==["Bella questa canzone!","balla"],10),msgs()); check("YouTube arrives, once",wait(lambda: [m["author"] for m in msgs() if m["platform"]=="youtube"]==["Marco"],25),msgs())
check("it is not asked too often",len(asked)<2 or min(b-a for a,b in zip(asked,asked[1:]))>9,asked)
c.put(f"{S}/lives/{yt['id']}",{"channel":"@nobody"}); check("a live that is not public says how to find it",wait(lambda: "link" in src().get("youtube",""),25),src())
# ---- Kick calls the server, with a signature
kick=c.post(S+"/lives",{"platform":"kick","name":"On Kick","key":"x","channel":"radiolina","address":f"rtmp://{ME}:1999/live"}); body=json.dumps({"message_id":"k1","broadcaster":{"channel_slug":"RadioLina"},"sender":{"username":"Kim"},"content":"Hi from Kick"}); at=datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
def deliver(body,sign,when=at):
    s=subprocess.run(["openssl","dgst","-sha256","-sign","/tmp/k.pem"],input=f"m1.{when}.{sign}".encode(),capture_output=True).stdout
    k=http.client.HTTPConnection(HOST,8080,timeout=20); k.request("POST","/api/kick",body,{"Kick-Event-Type":"chat.message.sent","Kick-Event-Message-Id":"m1","Kick-Event-Message-Timestamp":when,"Kick-Event-Signature":base64.b64encode(s).decode()}); return k.getresponse().status
check("a forged comment is refused",deliver(body.replace("Hi","Ha"),body)==400); check("an old one too",deliver(body,body,"2026-01-01T00:00:00Z")==400); check("a real one is taken",deliver(body,body)==200 and any(m["author"]=="Kim" and m["place"]=="On Kick" for m in msgs()),msgs())
# ---- a quiz answered in the comments
z=c.post(S+"/quizzes",{"question":"Who sings Caruso?","answers":["Lucio Dalla"],"mode":"draw","minutes":0,"chat":True,"video":False}); c.post(f"{S}/quizzes/{z['id']}/open"); say("Bob","no idea, sorry","q1"); say("Carla","lucio dala!!","q2"); say("Carla","Lucio Dalla","q3"); say("Dan","it's Lucio Dalla I think","q4")
ans=lambda: c.get(f"{S}/quizzes/{z['id']}/answers"); check("only the right comments take part, once each",wait(lambda: len(ans())==2,10) and [(a["name"],a["right"],a["place"]) for a in ans()]==[("Carla",True,"twitch"),("Dan",True,"twitch")],ans()); check("and stay comments",wait(lambda: any(m["text"]=="lucio dala!!" for m in msgs()),5))
w=c.post(f"{S}/quizzes/{z['id']}/close")["winner"]; w2=c.post(f"{S}/quizzes/{z['id']}/again")["winner"]; check("a name, then the other one",{w["name"],w2["name"]}=={"Carla","Dan"},(w,w2)); c.delete(f"{S}/quizzes/{z['id']}")
# ---- in the video
m=next(x for x in msgs() if x["author"]=="Anna"); c.post(S+"/chat/show",{"id":"nothing"}); check("only what was written",c.status==400,c.status); c.post(S+"/chat/show",{"id":m["id"]}); check("shown",c.get(S+"/chat")["shown"]=={"author":"Anna","text":"Bella questa canzone!"},c.get(S+"/chat")["shown"])
time.sleep(14); check("then it goes away by itself",c.get(S+"/chat")["shown"] is None); x=C(); x.get(S+"/chat"); check("not for everybody",x.status==401,x.status)
for l in (tw,yt,fb,kick): c.delete(f"{S}/lives/{l['id']}")
check("nothing left to follow",wait(lambda: not src(),15),src()); [p.kill() for p in srv]
done()
