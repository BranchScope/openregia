"""Everybody outside, for night.sh: GitHub with its files, a Telegram and a mail server that write down what they are told."""
import http.server, json, os, queue, socketserver, threading
news=queue.Queue()
def told(x): open("/tmp/told.txt","a").write(x+"\n")
open("/tmp/told.txt","w").close(); os.chdir("/www")
class Web(http.server.SimpleHTTPRequestHandler):
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers["Content-Length"])) or "null"); m=s.path.split("/")[-1]
        if m=="sendMessage": told("Telegram: "+b["text"].replace("\n"," / "))
        if m=="push": news.put(b) # what somebody writes to the bot
        l=[]
        if m=="getUpdates":
            try: l=[news.get(timeout=5)]
            except queue.Empty: pass
        r=json.dumps({"ok":True,"result":{"id":1,"username":"radio_test_bot","message_id":1} if m!="getUpdates" else l}).encode(); s.send_response(200); s.send_header("Content-Length",str(len(r))); s.end_headers(); s.wfile.write(r)
    def log_message(s,*a): pass
class Mail(socketserver.StreamRequestHandler):
    def handle(s):
        say=lambda x: s.wfile.write((x+"\r\n").encode()); say("220 here"); data=False; text=[]
        for l in s.rfile:
            l=l.decode().rstrip("\r\n")
            if data:
                if l==".": data=False; say("250 ok"); told("Mail: "+" / ".join(text)); text=[]
                else: text.append(l)
            elif l.upper().startswith("DATA"): data=True; say("354 go on")
            elif l.upper().startswith("QUIT"): say("221 bye"); return
            else: say("250 ok")
threading.Thread(target=socketserver.ThreadingTCPServer(("",2525),Mail).serve_forever,daemon=True).start()
http.server.ThreadingHTTPServer(("",8000),Web).serve_forever()
