"""What the directories of stations ask: the answers, the logos in their sizes, an open directory that is imitated, what the stream and the page say, and the file for the cars."""
from lib import *
import http.server, re, struct, threading
import xml.etree.ElementTree as ET
c=admin(); st=c.get("/api/stations/demo"); S=f"/api/stations/{st['id']}"; F=S+"/found"; v=C(); old=c.get("/api/settings"); was={k:st[k] for k in ("name","url","description","genre","branding")}
def ok(name,r,want): check(name,c.status==want,(c.status,r))
def png(b): return struct.unpack(">II",b[16:24]) if isinstance(b,bytes) and b[:4]==b"\x89PNG" else None
def head(path,**h):
    s=socket.create_connection((HOST,8080)); s.sendall((f"GET {path} HTTP/1.1\r\nHost: x\r\nConnection: close\r\n"+"".join(f"{k}: {x}\r\n" for k,x in h.items())+"\r\n").encode()); b=b""
    while b"\r\n\r\n" not in b: b+=s.recv(4096)
    s.close(); return {k.lower():x.strip() for k,_,x in (l.partition(":") for l in b.split(b"\r\n\r\n")[0].decode().split("\r\n")[1:])}
c.put("/api/settings",{"base_url":"https://radio.example.com"}); c.put(S,{"name":"Radio Example One","url":"https://www.example.org","description":"Music & words","genre":"Pop"}); c.delete(S+"/branding/logo")
print("== the answers")
x=c.get(F); check("what is known is there already",x["name"]=="Radio Example One" and x["site"]=="https://www.example.org" and x["page"]=="https://radio.example.com/demo" and x["genres"]==["Pop"] and x["logo"]==0 and not x["cars"] and not x["tell"],x); check("the first stream is one they all play",x["streams"][0]["format"] in ("mp3","aac") and x["streams"][0]["url"].startswith("https://radio.example.com/listen/demo/"),x["streams"])
ok("a country that does not exist",c.put(F,{"country":"ITA"}),400); ok("a frequency without its code",c.put(F,{"waves":[{"kind":"fm","ecc":"e0","mhz":95.8}]}),400); ok("one that is not on the dial",c.put(F,{"waves":[{"kind":"fm","ecc":"e0","mhz":9.58,"pi":"c586"}]}),400)
x=c.put(F,{"city":"Springfield","country":"us","languages":["en","es","English"],"genres":[" Pop ","pop","Rock","","Local news"],"about":"A longer text","sent":{"tunein":"2027-01-02","Bad one":"2027-01-02","x":"soon"}}); check("in order",x["country"]=="US" and x["languages"]==["en","es"] and x["genres"]==["Pop","Rock","Local news"] and x["sent"]=={"tunein":"2027-01-02"},x)
y=c.req("GET",S+"/file"); check("they are in the file of the settings",b"Springfield" in y and b"Local news" in y)
print("== the logo")
subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i","color=c=red:s=1400x1400,format=rgba","-frames:v","1","/tmp/logo.png"],check=True); c.req("POST",S+"/branding/logo",raw=open("/tmp/logo.png","rb").read()); check("the large one is kept",c.status==200 and c.get(F)["logo"]==1400,c.get(F)["logo"]); b=v.get("/api/public/demo/branding/logo"); check("   and the page has the small one",png(b)==(600,600),png(b))
for s in ("1200x1200","1024x300"): b=c.get(f"{F}/logo?size={s}"); check("   "+s,png(b)==tuple(map(int,s.split("x"))),(c.status,png(b)))
b=c.get(f"{F}/logo?size=1200x1200&clear=1"); check("   on nothing too",png(b)==(1200,1200)); c.get(F+"/logo?size=5000x5000"); check("no other size",c.status==404); b=v.get("/api/public/demo/logo/600x600.png"); check("the public one has an address",v.status==200 and png(b)==(600,600)); v.get("/api/public/demo/logo/601x600.png"); check("   in these sizes only",v.status==404)
print("== the open directory")
class Dir(http.server.BaseHTTPRequestHandler):
    l=[]; asked=[]; code=200
    def log_message(s,*a): pass
    def do_GET(s): Dir.asked.append((s.path,dict(s.headers))); b=json.dumps(Dir.l).encode(); s.send_response(Dir.code); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
web=http.server.ThreadingHTTPServer(("",9182),Dir); threading.Thread(target=web.serve_forever,daemon=True).start()
good={"stationuuid":"a-1","name":"Radio Example One","url":c.get(F)["streams"][0]["url"],"url_resolved":"","homepage":"https://www.example.org/","favicon":"https://radio.example.com/api/public/demo/logo/512x512.png","countrycode":"US","lastcheckok":1,"lastchecktime_iso8601":"2027-01-02T10:00:00Z"}
Dir.l=[good,{**good,"stationuuid":"a-2","url":"https://radio.example.com/listen/demo/gone.mp3","name":"Radio Exmple","favicon":""},{**good,"stationuuid":"b","url":"http://198.51.100.7/x","homepage":"http://another.example"},{**good,"stationuuid":"c","name":"Radio Example One Hundred","url":"http://198.51.100.8/x","homepage":""}]
r=c.post(F+"/check",{"name":"Radio Example"}); w=[[z["what"] for z in y["wrong"]] for y in r["ours"]]; check("ours are told from the others",[y["id"] for y in r["ours"]]==["a-1","a-2"] and [y["id"] for y in r["others"]]==["b"],r); check("what is right is right",w[0]==[],w); check("   and what is old is said",w[1]==["address","name","no_logo"],w)
p,h=Dir.asked[0]; q=urllib.parse.parse_qs(urllib.parse.urlsplit(p).query); check("one request, with the name and nothing else of ours",len(Dir.asked)==1 and q["name"]==["Radio Example"] and set(q)=={"name","limit","hidebroken","order","reverse"} and h["User-Agent"].startswith("OpenRegia/") and "example" not in json.dumps(h).lower(),(p,h))
Dir.code=503; r=c.post(F+"/check",{"name":"x"}); check("when it is down it is said",c.status==400 and "Radio Browser" in r["error"],r); ok("an empty name",c.post(F+"/check",{"name":" "}),400); web.shutdown()
print("== what the stream says")
path=urllib.parse.urlsplit(c.get(F)["streams"][0]["url"]).path; h=head(path); check("nothing more, as long as nobody chose it","icy-index-metadata" not in h and h.get("icy-name")=="Radio Example One",h)
c.put(F,{"tell":True}); time.sleep(1); h=head(path,**{"Icy-MetaData":"1"}); check("then who it is, for the directories",h.get("icy-version")=="2" and h.get("icy-index-metadata")=="1" and h.get("icy-country-code")=="US" and h.get("icy-language-codes")=="en,es" and h.get("icy-main-stream-url")==c.get(F)["streams"][0]["url"] and h.get("icy-logo")=="https://radio.example.com/api/public/demo/logo/600x600.png",h)
print("== what the page says")
b=v.get("/demo").decode(); m=re.search(r'<script type="application/ld\+json">(.*?)</script>',b,re.S); g={x["@type"]:x for x in json.loads(m[1])["@graph"]} if m else {}; check("who it is, for the search engines",g.get("RadioStation",{}).get("name")=="Radio Example One" and g["RadioStation"]["address"]=={"@type":"PostalAddress","addressLocality":"Springfield","addressCountry":"US"} and g["RadioBroadcastService"]["inLanguage"]==["en","es"],g); n=c.get("/api/public/demo/nowplaying")["now"]; check("   with the track on air",not n or g.get("BroadcastEvent",{}).get("workPerformed",{}).get("name") and g["BroadcastEvent"]["publishedOn"]["@id"]==g["RadioBroadcastService"]["@id"],g.get("BroadcastEvent")); check("no file for the cars, no line about it","radioepg" not in b)
print("== the cars")
v.get("/radiodns/spi/3.1/SI.xml"); check("no file, until it is asked for",v.status==404,v.status)
x=c.put(F,{"cars":True,"waves":[{"kind":"fm","ecc":"E0","mhz":95.8,"pi":"5201"},{"kind":"dab","ecc":"E0","eid":"5001","sid":"5202"}]}); check("the names that the cars look for",[y["name"] for y in x["waves_now"]]==["09580.5201.5e0.fm.radiodns.org","0.5202.5001.5e0.dab.radiodns.org"],x["waves_now"])
b=v.get("/radiodns/spi/3.1/SI.xml"); check("the file is there",v.status==200 and v.headers["Content-Type"].startswith("application/xml"),(v.status,b[:200])); N="{http://www.worlddab.org/schemas/spi}"; t=ET.fromstring(b); s=t.find(f"{N}services/{N}service"); kids=[e.tag.replace(N,"") for e in s]; order=["shortName","mediumName","longName","mediaDescription","presentationLanguage","keywords","link","bearer","geolocation"]
check("   its parts are in the order of the rules",[k for i,k in enumerate(kids) if i==0 or kids[i-1]!=k]==order,kids); check("   with names of the right length",[s.find(N+k).text for k in order[:3]]==["Radio","Radio Example","Radio Example One"],[s.find(N+k).text for k in order[:3]])
l=[(e.get("url").split("/")[-1],e.get("type")) for e in s.iter(N+"multimedia")]; check("   the five logos",l==[("32x32.png","logo_colour_square"),("112x32.png","logo_colour_rectangle"),("128x128.png","logo_unrestricted"),("320x240.png","logo_unrestricted"),("600x600.png","logo_unrestricted")],l); check("   which are there",all(png(v.get("/api/public/demo/logo/"+k))==tuple(map(int,k[:-4].split("x"))) for k,_ in l))
d=[e.get("id") for e in s.iter(N+"bearer")]; check("   and where it is heard",d[:2]==["fm:5e0.5201.09580","dab:5e0.5001.5202.0"] and d[2].startswith("https://radio.example.com/listen/"),d); check("the page leads to it",b'<link rel="radioepg" href="https://radio.example.com/radiodns/spi/3.1/SI.xml">' in v.get("/demo"))
k=c.post(S+"/clone",{"name":"t208 copy","parts":{}}); k=k if c.status in (200,201) else None
if k: y=c.get(f"/api/stations/{k['id']}/found"); check("a copy is not listed anywhere yet",y["city"]=="Springfield" and y["sent"]=={} and y["waves"]==[],y); r=c.delete(f"/api/stations/{k['id']}?confirm={k['short_name']}&files=1"); check("   and goes away",c.status==200,(c.status,r))
c.put(F,{"city":"","country":"","languages":[],"genres":[],"about":"","sent":{},"tell":False,"cars":False,"waves":[]}); c.delete(S+"/branding/logo"); c.put(S,{k:was[k] for k in ("name","url","description","genre")}); c.put("/api/settings",{"base_url":old["base_url"]}); done()
