"""The Alexa skill, with somebody here in place of Amazon: a chain of certificates made up on the spot, taken from ALEXA_CERTS
(see ci.sh), which only the tests use. Who signs well gets an answer, everybody else a 400. And what the public page needs to send
the sound to a speaker or a TV. Twice in the same minute it fails: new certificates are only taken a few at a time."""
from lib import *
import base64, datetime, http.server, io, re, struct, threading, zipfile
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import padding, rsa
from cryptography.x509.oid import NameOID
c=admin(); S="/api/stations/demo"; P="/api/public/demo/alexa"; UTC=datetime.timezone.utc; ID="amzn1.ask.skill.12345678-90ab-cdef-1234-567890abcdef"; OTHER=ID[:-1]+"0"
def wait(f,t=30,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()

# ---------------------------------------------------------------- Amazon
now=datetime.datetime.now(UTC); day=datetime.timedelta(days=1)
def sign(name,by=None,ca=False,start=-day,end=day,san=None):
    k=rsa.generate_private_key(public_exponent=65537,key_size=2048); n=x509.Name([x509.NameAttribute(NameOID.COMMON_NAME,name)])
    b=x509.CertificateBuilder().subject_name(n).issuer_name(by[0].subject if by else n).public_key(k.public_key()).serial_number(x509.random_serial_number()).not_valid_before(now+start).not_valid_after(now+end).add_extension(x509.BasicConstraints(ca,None),True)
    if san: b=b.add_extension(x509.SubjectAlternativeName([x509.DNSName(san)]),False)
    return b.sign(by[1] if by else k,hashes.SHA256()),k
pem=lambda *l: b"".join(x[0].public_bytes(serialization.Encoding.PEM) for x in l)
root=sign("Root of the test",ca=True); middle=sign("Middle",root,ca=True); stranger=sign("A stranger",ca=True); E="echo-api.amazon.com"
good=sign(E,middle,san=E); old=sign(E,middle,start=-3*day,end=-day,san=E); site=sign("www.example.com",middle,san="www.example.com"); fake=sign(E,stranger,san=E)
files={"/root.pem":pem(root),"/echo.api/cert.pem":pem(good,middle),"/echo.api/old.pem":pem(old,middle),"/echo.api/site.pem":pem(site,middle),"/echo.api/fake.pem":pem(fake,stranger),"/echo.api/alone.pem":pem(good),"/echo.api/page.pem":b"<html>"}
asked=[]
class Shop(http.server.BaseHTTPRequestHandler):
    def do_GET(s): asked.append(s.path); b=files.get(s.path); s.send_response(200 if b else 404); s.send_header("Content-Length",str(len(b or b""))); s.end_headers(); s.wfile.write(b or b"")
    def log_message(s,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9110),Shop).serve_forever,daemon=True).start()
AT=f"/echo.api/{int(time.time())}-"; files={k.replace("/echo.api/",AT):v for k,v in files.items()}; CERT=f"https://s3.amazonaws.com{AT}cert.pem"; a=C() # the program remembers the ones of the last try
def ask(kind,intent=None,locale="en-US",cert=CERT,key=good[1],skill=ID,late=0,tamper=False,head=None,**more):
    r={"type":kind,"requestId":"r","timestamp":(datetime.datetime.now(UTC)-datetime.timedelta(seconds=late)).strftime("%Y-%m-%dT%H:%M:%SZ"),"locale":locale,**more}
    if intent: r["intent"]={"name":intent}
    b=json.dumps({"version":"1.0","context":{"System":{"application":{"applicationId":skill}}},"request":r},ensure_ascii=False).encode()
    h={"SignatureCertChainUrl":cert,"Signature-256":base64.b64encode(key.sign(b,padding.PKCS1v15(),hashes.SHA256())).decode(),"Content-Type":"application/json"}; h.update(head or {}); h={k:v for k,v in h.items() if v is not None}
    return a.post(P,raw=b.replace(b'"1.0"',b'"1.1"') if tamper else b,headers=h)
says=lambda r: r["response"].get("outputSpeech",{}).get("text",""); does=lambda r: [x["type"] for x in r["response"].get("directives",[])]

print("== before"); c.put(S+"/alexa",{"enabled":False,"name":"","skill_id":"","locale":"en"}); base=c.get("/api/settings").get("base_url",""); c.put("/api/settings",{"base_url":"http://radio.example.test"})
np=wait(lambda: (lambda x: x if x.get("online") and x.get("now") else None)(a.get("/api/public/demo/nowplaying")),60); check("the station is on air",np and np["online"],np)
g=c.get(S+"/alexa"); check("off, with a name proposed and the languages Alexa speaks",not g["enabled"] and not g["saved"] and len(g["name"].split())>=2 and "it" in g["languages"] and "ru" not in g["languages"],g); check("without HTTPS it says so",not g["secure"] and g["stream"]=="",g)
ask("LaunchRequest"); check("off: nobody answers",a.status==404 and not asked,(a.status,asked)); a.get(S+"/alexa"); check("not for everybody",a.status==401,a.status)
c.get(S+"/alexa/package"); check("no package without a name",c.status==400,c.status)
for n,l,w in (("radio","en","two words"),("Radio 105","en","letters"),("open my radio","en","open"),("la radio","it","article"),("my alexa radio","en","alexa"),("radio one","ru","language")): r=c.put(S+"/alexa",{"name":n,"locale":l}); check(f"a name Amazon does not want: {n} ({l})",c.status==400 and w in r["error"],r)
r=c.put(S+"/alexa",{"name":"  Radio   Example ","locale":"it"}); check("a good one",c.status==200 and r["name"]=="radio example" and r["saved"] and r["texts"]["examples"][0]=="Alexa, apri radio example",r)
c.get(S+"/alexa/package"); check("no package without HTTPS: Amazon would refuse it",c.status==400,c.status); c.put("/api/settings",{"base_url":"https://radio.example.test"}); g=c.get(S+"/alexa"); check("with HTTPS there is an address and a stream",g["secure"] and g["address"]=="https://radio.example.test"+P and re.match(r"https://radio\.example\.test/listen/demo/.+\?on=alexa$",g["stream"]),g)

print("== the package")
def package():
    b=c.req("GET",S+"/alexa/package"); z=zipfile.ZipFile(io.BytesIO(b)); assert z.testzip() is None; return z
z=package(); n=z.namelist(); m=json.loads(z.read("skill-package/skill.json"))["manifest"]; check("a zip that opens, with all that is needed",c.headers["Content-Type"]=="application/zip" and {"ask-resources.json","skill-package/skill.json","skill-package/interactionModels/custom/it-IT.json"}<=set(n),n)
check("where to call, and that it plays",m["apis"]["custom"]["endpoint"]=={"uri":"https://radio.example.test"+P,"sslCertificateType":"Trusted"} and m["apis"]["custom"]["interfaces"]==[{"type":"AUDIO_PLAYER"}],m["apis"])
i=m["publishingInformation"]; l=i["locales"]["it-IT"]; check("how it looks in the store",i["category"]=="STREAMING_SERVICE" and len(l["name"])>1 and len(l["summary"])<=160 and len(l["examplePhrases"])==3 and "Ascolta" in l["summary"] and "privacyAndCompliance" not in m,i)
size=lambda b: struct.unpack(">II",b[16:24]); check("the icons",all(z.read(l[k].replace("file://","skill-package/"))[:8]==b"\x89PNG\r\n\x1a\n" and size(z.read(l[k].replace("file://","skill-package/")))==(s,s) for k,s in (("smallIconUri",108),("largeIconUri",512))),l)
q=json.loads(z.read("skill-package/interactionModels/custom/it-IT.json"))["interactionModel"]["languageModel"]; s=[x for y in q["intents"] for x in y["samples"]]; check("the sentences, in Italian, never twice",q["invocationName"]=="radio example" and "che canzone è questa" in s and len(s)==len(set(s)) and {"AMAZON.PauseIntent","AMAZON.ResumeIntent"}<={x["name"] for x in q["intents"]},q)
c.put(S+"/alexa",{"locale":"en"}); z=package(); check("in English, for all its countries",{x.split("/")[-1] for x in z.namelist() if "interactionModels" in x}=={"en-US.json","en-GB.json","en-AU.json","en-CA.json","en-IN.json"},z.namelist())

print("== turned on")
r=c.put(S+"/alexa",{"enabled":True}); check("not without the ID",c.status==400,r); r=c.put(S+"/alexa",{"enabled":True,"skill_id":"my-skill"}); check("nor with something else",c.status==400 and "amzn1.ask.skill." in r["error"],r); r=c.put(S+"/alexa",{"enabled":True,"skill_id":ID}); check("on",c.status==200 and r["enabled"],r)
r=ask("LaunchRequest"); d=(r["response"].get("directives") or [{}])[0] if a.status==200 else {}; check("open: it says hello and plays",a.status==200 and np["station"]["name"] in says(r) and d.get("type")=="AudioPlayer.Play" and d["playBehavior"]=="REPLACE_ALL" and r["response"]["shouldEndSession"],r)
x=d.get("audioItem",{}); check("a stream that an Echo opens",x and x["stream"]["url"]==g["stream"] and x["stream"]["token"] and x["stream"]["offsetInMilliseconds"]==0,x); check("names and pictures for the screens",x and x["metadata"]["title"]==np["station"]["name"] and x["metadata"]["art"]["sources"][0]["url"].startswith("https://") and x["metadata"]["backgroundImage"]["sources"],x)
for k,s in (("art",(512,512)),("backgroundImage",(1024,640))): u=urllib.parse.urlparse(x["metadata"][k]["sources"][0]["url"]); b=a.get(u.path+"?"+u.query); check(f"the picture {k} opens",a.status==200 and size(b)==s,a.status)
check("the title is the one on air",np["now"]["title"] in says(ask("IntentRequest","WhatsPlayingIntent")) or wait(lambda: a.get("/api/public/demo/nowplaying")["now"]["title"] in says(ask("IntentRequest","WhatsPlayingIntent")),5)); check("in the language of who asks","In onda c'è" in says(ask("IntentRequest","WhatsPlayingIntent",locale="it-IT")))
for n in ("Pause","Stop","Cancel"): r=ask("IntentRequest",f"AMAZON.{n}Intent"); check(f"{n}: it stops, in silence",does(r)==["AudioPlayer.Stop"] and not says(r),r)
check("resume: from now, not from where it was",does(ask("IntentRequest","AMAZON.ResumeIntent"))==["AudioPlayer.Play"]); r=ask("IntentRequest","AMAZON.NextIntent"); check("next: a live cannot, politely","live" in says(r) and not does(r),r)
r=ask("IntentRequest","AMAZON.HelpIntent"); check("help waits for an answer",says(r) and r["response"]["shouldEndSession"] is False and r["response"]["reprompt"],r)
check("the buttons, without a voice",does(ask("PlaybackController.PlayCommandIssued"))==["AudioPlayer.Play"] and does(ask("PlaybackController.PauseCommandIssued"))==["AudioPlayer.Stop"]); check("what only informs gets an empty answer",all(ask(k)["response"]=={} for k in ("AudioPlayer.PlaybackStarted","AudioPlayer.PlaybackStopped","AudioPlayer.PlaybackFinished","SessionEndedRequest","System.ExceptionEncountered")))
r=ask("AudioPlayer.PlaybackNearlyFinished",token="live-0-5"); check("the connection dropped: it goes on by itself",does(r)==["AudioPlayer.Play"] and r["response"]["directives"][0]["playBehavior"]=="ENQUEUE" and r["response"]["directives"][0]["audioItem"]["stream"]["expectedPreviousToken"]=="live-0-5",r)
t="live-0-1"; tries=0
while tries<10:
    r=ask("AudioPlayer.PlaybackFailed",token=t,error={"type":"MEDIA_ERROR_UNKNOWN","message":"x"})
    if not does(r): break
    tries+=1; t=r["response"]["directives"][0]["audioItem"]["stream"]["token"]
check("it does not start: it tries again, not forever",tries==2,tries); check("the certificate was taken once",asked.count(AT+"cert.pem")==1,asked); v=c.get(S+"/alexa")["call"]; check("the page knows that Amazon called",v["good"] and not v["refused"],v)

print("== somebody else")
def no(name,why="",**k): r=ask("LaunchRequest",**k); check(name+": 400",a.status==400 and "response" not in r and why in r["error"],(a.status,r))
no("without a signature",head={"Signature-256":None}); no("without a certificate",head={"SignatureCertChainUrl":None}); check("wanderers do not worry anybody",not (c.get(S+"/alexa")["call"]["reason"] or "").startswith("The certificate was not"))
no("signed by another key","signature",key=fake[1]); no("changed on the way","signature",tamper=True); no("the old signature, SHA-1",head={"Signature-256":None,"Signature":"x"}); no("of five minutes ago","old",late=300); no("of the future","old",late=-300); no("for another skill","another skill",skill=OTHER)
v=c.get(S+"/alexa")["call"]; check("the page says which one",v["skill"]==OTHER and v["refused"],v); k=len(asked)
for u in ("http://s3.amazonaws.com/echo.api/cert.pem","https://example.com/echo.api/cert.pem","https://s3.amazonaws.com/ECHO.API/cert.pem","https://s3.amazonaws.com:8443/echo.api/cert.pem","https://s3.amazonaws.com/echo.api/../somebody/cert.pem"): no("a certificate from "+u,cert=u)
check("and the server did not go looking for them",len(asked)==k,asked[k:])
for f,w in (("old","expired"),("site","another site"),("fake","somebody else"),("alone","incomplete"),("page","not a certificate"),("none","not there")): no("a certificate "+w,cert=f"https://s3.amazonaws.com{AT}{f}.pem",key={"old":old,"site":site,"fake":fake}.get(f,good)[1])
b=C(); b.post(P,raw=b"x"*(70<<10)); check("too long a question",b.status==400,b.status); k=len(asked); [ask("LaunchRequest",cert=f"https://s3.amazonaws.com{AT}{i}.pem") for i in range(30)]; check("nobody makes the server download forever",len(asked)-k<=10,len(asked)-k); ask("LaunchRequest"); check("Amazon still gets its answer",a.status==200,a.status)
r=c.post(S+"/alexa/try"); check("the check from outside says what is wrong",c.status==400 and "answer" in r["error"],r)

print("== who listens")
import http.client as hc
u=urllib.parse.urlparse(g["stream"]); h=hc.HTTPConnection(HOST,8080,timeout=20); h.request("GET",u.path+"?"+u.query,headers={"User-Agent":"Lavf/58.29.100"}); s=h.getresponse(); check("the address plays",s.status==200 and len(s.read(20000))==20000 and s.getheader("Content-Type") in ("audio/mpeg","audio/aac","audio/aacp"),s.status)
k=hc.HTTPConnection(HOST,8080,timeout=20); k.request("GET",u.path,headers={"User-Agent":"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36 CrKey/1.56.500000 DeviceType/AndroidTV"}); j=k.getresponse(); j.read(5000)
w=wait(lambda: (lambda l: l if {"Alexa","Chromecast"}<={x["client"] for x in l} else None)(c.get(S+"/reports/listeners/live")),10); check("the statistics tell an Echo and a Chromecast apart",w and {(x["client"],x["device"]) for x in w}>={("Alexa","speaker"),("Chromecast","tv")},[(x["client"],x["device"]) for x in c.get(S+"/reports/listeners/live")]); h.close(); k.close()

print("== speakers and TVs from the public page"); c.put("/api/settings",{"base_url":base})
f=[x for x in a.get("/api/public/demo/nowplaying")["mounts"] if x["format"] in ("mp3","aac","aacplus")]; check("there is a stream that they open by themselves",f and not f[0]["url"].endswith((".m3u8",".ogg")),f);
check("from any page (CORS)",s.getheader("Access-Control-Allow-Origin")=="*",s.getheaders())
a.get("/demo"); p=a.headers.get("Content-Security-Policy",""); q=next((x for x in p.split(";") if "script-src" in x),""); check("no script of Google or of others on the page",q and not re.search(r"https?:|\*",q),q)

r=c.put(S+"/alexa",{"enabled":False}); ask("LaunchRequest"); check("turned off: silence",a.status==404,a.status); a.get(P+"/icon.png"); check("without pictures too",a.status==404,a.status)
c.put(S+"/alexa",{"name":"","skill_id":"","locale":"en"}); check("as it was",not c.get(S+"/alexa")["saved"]); done()
