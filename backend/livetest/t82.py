"""An account that changes: passkeys after a new email, links to choose a password that are still around."""
from lib import *
import base64, email, hashlib, re, struct
from aiosmtpd.controller import Controller
from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.asymmetric import ec
c=admin(); ME="openregia-ci-tool"; A="t82-a@example.test"; B="t82-b@example.test"; PWD="sample-T82-2026"; SITE="radio.example.test"; ORIGIN="http://"+SITE; AT={"Host":SITE,"Origin":ORIGIN}
def clean():
    for u in c.get("/api/users"):
        if u["email"].startswith("t82-"): c.delete(f"/api/users/{u['id']}")
b64=lambda b: base64.urlsafe_b64encode(b).rstrip(b"=").decode(); raw=lambda s: base64.urlsafe_b64decode(s+"="*(-len(s)%4))
def bstr(b): return (bytes([0x58,len(b)]) if len(b)<256 else b"\x59"+struct.pack(">H",len(b)))+b
class Key:
    """A passkey, as a phone keeps it: it gives back the name of the account it was given when it was made."""
    def __init__(s): s.k=ec.generate_private_key(ec.SECP256R1()); s.id=os.urandom(32); s.n=0
    def data(s,flags,more=b""): s.n+=1; return hashlib.sha256(SITE.encode()).digest()+bytes([flags])+struct.pack(">I",s.n)+more
    def said(s,kind,o): return json.dumps({"type":"webauthn."+kind,"challenge":o["publicKey"]["challenge"],"origin":ORIGIN,"crossOrigin":False}).encode()
    def make(s,who):
        r=who.post("/api/me/passkeys/begin",headers=AT); o=r["options"]; s.user=raw(o["publicKey"]["user"]["id"]); p=s.k.public_key().public_numbers()
        cose=b"\xa5\x01\x02\x03\x26\x20\x01\x21"+bstr(p.x.to_bytes(32,"big"))+b"\x22"+bstr(p.y.to_bytes(32,"big"))
        auth=s.data(0x45,bytes(16)+struct.pack(">H",32)+s.id+cose); att=b"\xa3\x63fmt\x64none\x67attStmt\xa0\x68authData"+bstr(auth)
        return who.post(f"/api/me/passkeys/finish?id={r['id']}&name=t82",{"id":b64(s.id),"rawId":b64(s.id),"type":"public-key","response":{"clientDataJSON":b64(s.said("create",o)),"attestationObject":b64(att)}},headers=AT)
    def enter(s,by=None):
        who=C(); r=who.post("/api/auth/passkey/begin",headers=AT); said=s.said("get",r["options"]); auth=s.data(0x05); sign=(by or s).k.sign(auth+hashlib.sha256(said).digest(),ec.ECDSA(hashes.SHA256()))
        r=who.post(f"/api/auth/passkey/finish?id={r['id']}",{"id":b64(s.id),"rawId":b64(s.id),"type":"public-key","response":{"clientDataJSON":b64(said),"authenticatorData":b64(auth),"signature":b64(sign),"userHandle":b64(s.user)}},headers=AT); who.said=r
        return who
def entry(mail,pw): m=C(); m.post("/api/auth/login",{"email":mail,"password":pw}); return m
clean(); u=c.post("/api/users",{"name":"Ada","email":A,"password":PWD,"role_ids":[]}); m=entry(A,PWD); check("signed in",m.status==200,u)
print("== passkeys")
k=Key(); r=k.make(m); check("a passkey",m.status==200,r); w=k.enter(); check("it opens the account",w.status==200 and w.get("/api/me")["user"]["email"]==A,w.said)
w=k.enter(Key()); check("signed by another one, no",w.status==401,w.said)
r=m.put("/api/me",{"email":B,"current_password":PWD}); check("a new email",m.status==200,r); w=k.enter(); check("the passkey still opens the account",w.status==200 and w.get("/api/me")["user"]["email"]==B,w.said)
k2=Key(); k2.make(m); check("and so does one made now",k2.enter().status==200)
print("== a link to choose a password, asked before")
mails=[]
class Box:
    async def handle_DATA(s,srv,ses,env): mails.append(env.content); return "250 OK"
box=Controller(Box(),hostname="0.0.0.0",port=2582); box.start(); was=c.get("/api/settings")
c.put("/api/settings",{"smtp_host":ME,"smtp_port":2582,"smtp_from":"openregia@example.test","smtp_secure":False,"smtp_user":"","base_url":f"http://{HOST}:8080"})
def link(mail):
    mails.clear(); C().post("/api/auth/forgot",{"email":mail}); e=time.time()+15
    while not mails and time.time()<e: time.sleep(.2)
    b=" ".join((p.get_payload(decode=True) or b"").decode("utf-8","replace") for p in email.message_from_bytes(mails[0]).walk()) if mails else ""
    return (re.search(r"token=([\w-]+)",b) or [0,""])[1]
def use(t,pw): x=C(); x.post("/api/auth/reset",{"token":t,"password":pw}); return x.status
t=link(B); check("the link arrives",len(t)>20,mails[:1]); check("it works",use(t,PWD+"b")==200); check("once",use(t,PWD+"c")==400); m=entry(B,PWD+"b"); check("with the new password",m.status==200)
t=link(B); r=m.post("/api/me/password",{"current":PWD+"b","password":PWD+"d"}); check("they change the password by themselves",m.status==200,r); check("the link that was around is worth nothing",use(t,PWD+"e")==400); m=entry(B,PWD+"d"); check("the password is theirs",m.status==200)
t=link(B); r=m.put("/api/me",{"email":A,"current_password":PWD+"d"}); check("they change the email",m.status==200,r); check("nor the one sent to the old address",use(t,PWD+"e")==400)
t=link(A); r=c.put(f"/api/users/{u['id']}",{"password":PWD+"f"}); check("an administrator changes it",c.status==200,r); check("nor the one of before",use(t,PWD+"e")==400); check("and that one is good",entry(A,PWD+"f").status==200)
c.put("/api/settings",{"smtp_host":was["smtp_host"],"smtp_port":was["smtp_port"],"smtp_from":was["smtp_from"],"base_url":was["base_url"]}); box.stop(); clean()
done()
