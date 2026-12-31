"""The smallest telephone company: it knows one number, lets it register, and calls it."""
import hashlib, os, random, re, socket, struct, threading, time, math
def rnd(): return "%016x"%random.getrandbits(64)
def md5(s): return hashlib.md5(s.encode()).hexdigest()
def alaw(v):
    s=0x80
    if v<0: v,s=-v-1,0
    v=min(v,32767); e=7; m=0x4000
    while e>0 and not v&m: m>>=1; e-=1
    return (s|e<<4|((v>>(e+3) if e else v>>4)&15))^0x55
def unalaw(b):
    b^=0x55; v=((b&15)<<4)+8; e=b>>4&7
    if e: v=(v+0x100)<<(e-1)
    return v if b&0x80 else -v
class Msg:
    def __init__(m,raw):
        head,_,m.body=raw.partition(b"\r\n\r\n"); l=head.decode("utf-8","replace").split("\r\n"); m.first=l[0]; m.h=[(k.strip().lower(),v.strip()) for k,_,v in (x.partition(":") for x in l[1:] if ":" in x)]
        m.code=int(m.first.split()[1]) if m.first.startswith("SIP/") else 0; m.method="" if m.code else m.first.split()[0]
    def __getitem__(m,k): return next((v for n,v in m.h if n==k),"")
    def all(m,k): return [v for n,v in m.h if n==k]
class Company:
    def __init__(c,user="radio",password="sesame",ip=None,port=5060):
        c.user,c.password=user,password; c.ip=ip or socket.gethostbyname(socket.gethostname()); c.s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM); c.s.bind((c.ip,port)); c.port=c.s.getsockname()[1]
        c.nonce=rnd(); c.contact=c.at=None; c.asked=0; c.refused=0; c.left=False; c.lines={}; c.alive=0; threading.Thread(target=c.run,daemon=True).start()
    def run(c):
        while True:
            raw,a=c.s.recvfrom(65535)
            if not raw.strip(): c.alive+=1; continue
            m=Msg(raw)
            if m.method=="REGISTER": c.register(m,a)
            elif m["call-id"] in c.lines: c.lines[m["call-id"]].hear(m,a)
            elif m.method and m.method!="ACK": c.answer(m,a,481,"No Such Call")
    def answer(c,m,a,code,why,*more):
        out=[f"SIP/2.0 {code} {why}"]
        for i,v in enumerate(m.all("via")): out.append("Via: "+(re.sub(r";rport(?!=)",f";rport={a[1]}",v)+f";received={a[0]}" if i==0 else v))
        out+=[f"From: {m['from']}",f"To: {m['to']}"+("" if ";tag=" in m["to"] else f";tag={rnd()}"),f"Call-ID: {m['call-id']}",f"CSeq: {m['cseq']}",*more,"Content-Length: 0","",""]
        c.s.sendto("\r\n".join(out).encode(),a)
    def register(c,m,a):
        c.asked+=1; z=m["authorization"]; f=dict(re.findall(r'(\w+)="?([^",]*)"?',z))
        if not z: return c.answer(m,a,401,"Unauthorized",f'WWW-Authenticate: Digest realm="phones", nonce="{c.nonce}", algorithm=MD5, qop="auth"')
        ha=md5(f"{f.get('username')}:phones:{c.password}"); hb=md5(f"REGISTER:{f.get('uri')}"); want=md5(":".join([ha,c.nonce,f.get("nc",""),f.get("cnonce",""),"auth",hb]) if f.get("qop") else f"{ha}:{c.nonce}:{hb}")
        if f.get("username")!=c.user or f.get("response")!=want: c.refused+=1; return c.answer(m,a,403,"Forbidden")
        x=re.search(r"expires=(\d+)",m["contact"]); n=int(x.group(1) if x else m["expires"] or 300); c.contact,c.at,c.left=re.search(r"<([^>]+)>",m["contact"]).group(1),a,n==0
        c.answer(m,a,200,"OK",f"Contact: <{c.contact}>;expires={min(n,120)}",f"Expires: {min(n,120)}")
    def call(c,number="+390101234567",name="Marta",forms="8 0 101",tone=700): return Line(c,number,name,forms,tone)
class Line:
    """Somebody who calls. state: ringing, talking, over; code is the answer when they are not let in."""
    def __init__(l,c,number,name,forms,tone):
        l.c,l.number,l.tone=c,number,tone; l.id=rnd(); l.tag=rnd(); l.totag=""; l.state="ringing"; l.code=0; l.seq=1; l.got=[]; l.heard=0; l.answer=""; l.r=socket.socket(socket.AF_INET,socket.SOCK_DGRAM); l.r.bind((c.ip,0)); l.to=None; l.forms=forms; l.silent=False
        l.frm=(f'"{name}" ' if name else "")+f"<sip:{number}@phones>;tag={l.tag}"; c.lines[l.id]=l; l.branch="z9hG4bK"+rnd(); l.send("INVITE",l.offer())
    def offer(l,way="sendrecv"): return f"v=0\r\no=- 1 {l.seq} IN IP4 {l.c.ip}\r\ns=-\r\nc=IN IP4 {l.c.ip}\r\nt=0 0\r\nm=audio {l.r.getsockname()[1]} RTP/AVP {l.forms}\r\na=rtpmap:101 telephone-event/8000\r\na={way}\r\n"
    def send(l,method,body="",branch=None):
        t=f";tag={l.totag}" if l.totag else ""; out=[f"{method} {l.c.contact} SIP/2.0",f"Via: SIP/2.0/UDP {l.c.ip}:{l.c.port};branch={branch or l.branch};rport",f"From: {l.frm}",f"To: <sip:{l.c.user}@phones>{t}",f"Call-ID: {l.id}",f"CSeq: {l.seq} {method}",f"Contact: <sip:company@{l.c.ip}:{l.c.port}>","Max-Forwards: 70"]
        if body: out.append("Content-Type: application/sdp")
        l.c.s.sendto(("\r\n".join(out+[f"Content-Length: {len(body)}","",""])+body).encode(),l.c.at)
    def hear(l,m,a):
        if m.method=="BYE": l.c.answer(m,a,200,"OK"); l.state="over"; return
        if m.method: return l.c.answer(m,a,200,"OK") if m.method!="ACK" else None
        if "INVITE" in m["cseq"] and m.code>=200:
            l.totag=m["to"].partition(";tag=")[2]; l.send("ACK",branch=l.branch if m.code>=300 else "z9hG4bK"+rnd())
            if m.code>=300: l.code=m.code; l.state="over"; return
            l.answer=m.body.decode(); l.to=(re.search(r"c=IN IP4 (\S+)",l.answer).group(1),int(re.search(r"m=audio (\d+)",l.answer).group(1))); l.form=int(re.search(r"RTP/AVP (\d+)",l.answer).group(1))
            if l.state=="ringing": l.state="talking"; threading.Thread(target=l.speak,daemon=True).start(); threading.Thread(target=l.listen,daemon=True).start()
    def speak(l):
        n=0; t=time.time(); ssrc=random.getrandbits(32)
        while l.state=="talking":
            b=bytes(alaw(int(9000*math.sin(2*math.pi*l.tone*(n*160+i)/8000))) for i in range(160))
            if not l.silent: l.r.sendto(struct.pack("!BBHII",0x80,8,n&65535,n*160,ssrc)+b,l.to)
            n+=1; time.sleep(max(0,t+n*.02-time.time()))
    def listen(l):
        l.r.settimeout(1)
        while l.state=="talking":
            try: b=l.r.recv(2000)
            except socket.timeout: continue
            l.heard+=1; l.got.append((b[1]&127,struct.unpack("!H",b[2:4])[0],b[12:])); l.got=l.got[-500:]
    def level(l,hz=None):
        """How loud what arrives is, or only one note of it."""
        v=[unalaw(x)/32768 for p,_,b in l.got[-100:] for x in b]
        if not v: return 0
        if not hz: return math.sqrt(sum(x*x for x in v)/len(v))
        return 2*math.hypot(sum(x*math.cos(2*math.pi*hz*i/8000) for i,x in enumerate(v)),sum(x*math.sin(2*math.pi*hz*i/8000) for i,x in enumerate(v)))/len(v)
    def bye(l): l.seq+=1; l.send("BYE",branch="z9hG4bK"+rnd()); l.state="over"
    def again(l,way): l.seq+=1; l.answer=""; l.branch="z9hG4bK"+rnd(); l.send("INVITE",l.offer(way))
    def wait(l,state,t=6):
        end=time.time()+t
        while time.time()<end and l.state!=state: time.sleep(.02)
        return l.state==state
if __name__=="__main__": # for the tests with a browser: GET /call?number=…&tone=…, /state, /bye
    import json
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
    from urllib.parse import urlparse, parse_qsl
    c=Company(); l=[None]
    class Desk(BaseHTTPRequestHandler):
        def log_message(self,*a): pass
        def do_GET(self):
            u=urlparse(self.path); q=dict(parse_qsl(u.query)); x=l[0]
            if u.path=="/call": x=l[0]=c.call(q.get("number","+390101234567"),q.get("name","Marta"),tone=int(q.get("tone",700))); x.wait("talking",4)
            if u.path=="/bye": x.bye()
            b=json.dumps({"registered":bool(c.contact) and not c.left,"state":x and x.state,"code":x and x.code,"heard":x and x.heard,"level":x and round(x.level(),4),"note":x and round(x.level(int(q.get("hz",440))),4),"forms":x and sorted({p for p,_,_ in x.got})}).encode()
            self.send_response(200); self.send_header("Content-Length",str(len(b))); self.end_headers(); self.wfile.write(b)
    ThreadingHTTPServer(("",80),Desk).serve_forever()
