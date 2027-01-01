"""The phone number of the station: it registers with a small telephone company, and whoever calls with nobody in the studio finds it busy."""
import socket, time
from lib import *
from sip import Company
a=admin(); S="/api/stations/1"; P=S+"/phone"
def until(f,t=8):
    end=time.time()+t
    while time.time()<end:
        if f(): return True
        time.sleep(.05)
    return False
c=Company(); me=c.ip
SET={"is_enabled":True,"number":"010 123 4567","server":me,"transport":"udp","user":"radio","password":"sesame"}
print("== the settings")
a.put(P,{"is_enabled":False,"blocked":[],"refuse_anon":False,"login":""}); p=a.get(P); check("off, unless somebody wants it", not p["is_enabled"] and not p["up"] and p["password"]=="",p)
for bad in ({"server":"127.0.0.1"},{"server":"169.254.169.254"},{"server":"a b"},{"server":"x:99999"},{"server":"http://x"},{"user":""},{"user":"a\r\nVia: x"},{"transport":"carrier pigeon"}): a.put(P,{**SET,**bad},want=400)
check("nonsense is refused",True)
p=a.put(P,{**SET,"password":"wrong"}); check("a wrong password is said at once", not p["up"] and p["code"]==403 and c.refused>=1,p); n=c.asked; time.sleep(4); check("and nobody insists", c.asked-n<=2,c.asked-n)
p=a.put(P,{"password":"sesame"}); check("then it works", p["up"] and p["set"] and p["password"]=="" and c.contact,p)
p=a.put(P,{"number":"010 7654321","password":""}); check("the password stays when it is not written", p["up"] and p["number"]=="010 7654321",p)
check("nobody else sees it", "sesame" not in str(a.get(P)))
a.put(P,{"server":"203.0.113.9","password":""},want=400); p=a.get(P); check("nor does it go to another address by itself", p["server"]==me and p["set"],p)
a.put(P,{"server":"","password":"","is_enabled":False}); p=a.get(P); check("without an address it is forgotten", not p["set"],p); p=a.put(P,SET); check("and written again it works", p["up"],p)
print("== who calls")
def busy(why,**o):
    x=c.call(**o); x.wait("over"); check(why,x.code==486,(x.state,x.code)); return x
busy("with nobody in the studio it is busy")
x=c.call(forms="18 9"); x.wait("over"); check("a sound that nobody understands is refused",x.code==488,x.code)
was=c.contact; c.contact="sip:somebody@"+was.split("@")[1]; c2=socket.socket(socket.AF_INET,socket.SOCK_DGRAM); c2.bind((me,0)); c2.settimeout(3)
c2.sendto(f"INVITE sip:100@x SIP/2.0\r\nVia: SIP/2.0/UDP {me}:{c2.getsockname()[1]};branch=z9hG4bKx1;rport\r\nFrom: <sip:100@x>;tag=1\r\nTo: <sip:100@x>\r\nCall-ID: scan\r\nCSeq: 1 INVITE\r\nContact: <sip:100@{me}>\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n".encode(),c.at)
try: r=c2.recv(4000).decode().split("\r\n")[0]
except socket.timeout: r="nothing"
check("who looks for phones around the internet finds nothing","200" not in r and "180" not in r,r); c.contact=was
for junk in (b"\x00"*400,b"INVITE\r\n\r\n",b"INVITE sip:x SIP/2.0\r\nVia: \r\n\r\n",b"SIP/2.0 200 OK\r\n\r\n"): c.s.sendto(junk,c.at)
time.sleep(.5); busy("nonsense does no harm")
print("== it stays there")
check("the way in through a router is kept open",until(lambda:c.alive>=1,25),c.alive)
a.put(P,{"is_enabled":False}); check("when it is turned off it says so",until(lambda:c.left),c.left); check("and it is off",not a.get(P)["up"])
done()
