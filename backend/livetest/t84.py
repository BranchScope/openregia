"""The guests of a live show when somebody vanishes, when somebody writes too much, and when many come and go."""
from lib import *
import base64, socket, struct, threading
c=admin(); S="/api/stations/demo"; G="/api/public/demo/guest"; R=S+"/studio/room"
class WS:
    """A browser that answers to a ping only if told so."""
    def __init__(s,path,hello,pong=True,ck=None):
        s.k=socket.create_connection((HOST,8080),timeout=30); s.pong=pong; s.buf=b""; s.pinged=0; s.got=[]; s.over=None; s.lock=threading.Lock(); s.slow=0
        s.k.sendall((f"GET {path} HTTP/1.1\r\nHost: {HOST}:8080\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: {base64.b64encode(os.urandom(16)).decode()}\r\n"+(f"Cookie: {ck}\r\n" if ck else "")+"\r\n").encode())
        while b"\r\n\r\n" not in s.buf: s.buf+=s.k.recv(4096)
        h,s.buf=s.buf.split(b"\r\n\r\n",1); s.status=int(h.split()[1]); s.k.settimeout(None); s.say(hello); threading.Thread(target=s.hear,daemon=True).start()
    def put(s,op,b):
        m=os.urandom(4); n=len(b); h=bytes([0x80|op,0x80|n]) if n<126 else bytes([0x80|op,0x80|126])+struct.pack(">H",n) if n<65536 else bytes([0x80|op,0x80|127])+struct.pack(">Q",n)
        k=int.from_bytes((m*(n//4+1))[:n],"big") if n else 0; b=(int.from_bytes(b,"big")^k).to_bytes(n,"big") if n else b""
        with s.lock: s.k.sendall(h+m+b)
    def say(s,x): s.put(1,json.dumps(x).encode())
    def take(s,n):
        while len(s.buf)<n:
            b=s.k.recv(65536)
            if not b: raise OSError("closed")
            s.buf+=b
        b,s.buf=s.buf[:n],s.buf[n:]; return b
    def hear(s):
        try:
            while True:
                if s.slow: time.sleep(s.slow)
                a,b=s.take(2); n=b&127
                if n==126: n=struct.unpack(">H",s.take(2))[0]
                elif n==127: n=struct.unpack(">Q",s.take(8))[0]
                d=s.take(n); op=a&15
                if op==9:
                    s.pinged=time.time()
                    if s.pong: s.put(10,d)
                elif op==8: raise OSError("goodbye")
                elif op==1: s.got.append((time.time(),json.loads(d)))
        except (OSError,ValueError) as e: s.over=time.time()
    def wait(s,f,t=10):
        e=time.time()+t
        while time.time()<e:
            for at,x in list(s.got):
                if f(x): return at,x
            time.sleep(.02)
    def end(s):
        try: s.k.close()
        except OSError: pass
host=lambda **k: WS(R,{"type":"hello",**k},ck=c.ck)
def guest(name="Ada",**k): return WS(G,{"type":"hello","token":token,"name":name,**k.pop("me",{})},**k)
h=host(on=True); r=h.wait(lambda x: x["type"]=="room"); check("the room",r,h.got); token=r[1]["token"]
print("== a guest who vanishes")
g=guest(pong=False); i=g.wait(lambda x: x["type"]=="in"); check("in",i,g.got); gid=i[1]["id"]; check("the host knows",h.wait(lambda x: x["type"]=="guest" and x["id"]==gid)); t0=time.time()
while not g.pinged and time.time()-t0<40: time.sleep(.05)
check("asked whether they are still there",g.pinged,round(time.time()-t0)); h.say({"type":"signal","id":gid,"data":{"n":1}}); t=time.time(); x=g.wait(lambda x: x["type"]=="signal",8); check("what the host sends meanwhile does not wait for the answer",x and x[0]-t<1,x and round(x[0]-t,2))
b=guest("Bea"); bid=b.wait(lambda x: x["type"]=="in")[1]["id"]
x=h.wait(lambda x: x["type"]=="gone" and x["id"]==gid,70); print("   gone after",x and round(x[0]-t0),"s"); check("who does not answer leaves their place",x); check("who does keeps it",b.over is None and not h.wait(lambda x: x["type"]=="gone" and x["id"]==bid,.1))
print("== a guest who never stops writing")
h.slow=.02; n=0; t=time.time(); big="x"*200
while time.time()-t<6 and h.over is None:
    try: b.say({"type":"signal","data":{"n":n,"x":big}}); n+=1
    except OSError: break
h.slow=0; time.sleep(1); print("   messages",n,"arrived",sum(x["type"]=="signal" for _,x in h.got)); check("the host stays in the room",h.over is None)
d=guest("Dan"); did=d.wait(lambda x: x["type"]=="in")[1]["id"]; check("and hears of who comes after",h.wait(lambda x: x["type"]=="guest" and x["id"]==did)); d.say({"type":"signal","data":{"n":"hi"}}); check("and what they write",h.wait(lambda x: x["type"]=="signal" and x["id"]==did and x["data"]["n"]=="hi"))
for x in (b,d): x.end()
h.end(); done()
