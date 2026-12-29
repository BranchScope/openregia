# Themes of the public page: what is accepted and what is not, the pictures, and what happens to them when a station moves, is copied or deleted.
import struct, zlib
from lib import *
c=admin(); S="/api/stations/demo"
st=c.get(S); sid=st["id"]; before={k:st["branding"].get(k) for k in ("themes","theme")}
def png(w=64,h=40): # half red, half transparent
    row=b"\0"+b"\xff\0\0\xff"*(w//2)+b"\0\0\0\0"*(w-w//2)
    k=lambda t,d: struct.pack(">I",len(d))+t+d+struct.pack(">I",zlib.crc32(t+d))
    return b"\x89PNG\r\n\x1a\n"+k(b"IHDR",struct.pack(">IIBBBBB",w,h,8,6,0,0,0))+k(b"IDAT",zlib.compress(row*h))+k(b"IEND",b"")
B=lambda i,kind="text",**k: {"id":i,"kind":kind,"half":False,"title":"","text":"","image":"","link":"",**k}
T=lambda i="mine1",**k: {"id":i,"name":"Mine","look":"sky","accent":"","page":"","font":"","corners":"","blocks":[],**k}
def save(themes=None,theme=None,s=S):
    b={}
    if themes is not None: b["themes"]=themes
    if theme is not None: b["theme"]=theme
    return c.put(s,{"branding":b})
page=lambda s="demo": C().get("/api/public/"+s)["theme"]

print("== official themes")
save([],""); check("at first the classic one",page()=="classic",page())
for x in ("dial","poster","cassette","sky","sleeve","classic"): save(theme=x); check(x,c.status==200 and page()==x,page())
save(theme="nothing"); check("one that doesn't exist: back to classic",c.status==200 and page()=="classic",page())

print("== your own")
r=c.post(S+"/pictures",raw=png()); pic=r.get("id") if isinstance(r,dict) else None; check("picture uploaded",c.status==200 and pic,r)
g=C(); p=g.get("/api/public/demo/picture/"+(pic or "x")); check("listeners see it",g.status==200 and p[:4]==b"RIFF" and g.headers.get("Content-Type")=="image/webp",(g.status,g.headers.get("Content-Type")))
open("/tmp/p.webp","wb").write(p); a=subprocess.run(["ffmpeg","-v","error","-i","/tmp/p.webp","-vf","format=rgba,crop=1:1:60:20","-f","rawvideo","-"],capture_output=True).stdout; check("what was transparent still is",len(a)==4 and a[3]<10,a)
c.post(S+"/pictures",raw=b"not a picture"); check("only pictures",c.status==400,c.status)
C().post(S+"/pictures",raw=png()); g=C(); g.post(S+"/pictures",raw=png()); check("only who manages the station",g.status==401,g.status)
for bad in ("../../keys/x","..%2f..%2fkeys","short","a"*80): g.get("/api/public/demo/picture/"+bad); check("no way out of the folder: "+bad[:14],g.status in (307,404),g.status)
mine=T(name="  Party  ",accent="#ff7a6b",page="#1d1a3d",font="shantell",corners="round",blocks=[B("text1",title="Hello",text="One\nTwo"),B("pict1","picture",image=pic,link="https://example.com/a?b=c",half=True),B("butt1","link",title="Write",link="mailto:me@example.com"),B("butt2","link",title="Call",link="tel:+15550100"),B("sche1","schedule")])
r=save([mine],"mine1"); check("saved",c.status==200,r); x=page()
check("the page gets all of it",isinstance(x,dict) and x["name"]=="Party" and x["blocks"][1]["image"]==pic and x["blocks"][1]["half"] and x["page"]=="#1d1a3d",x)
check("and not the themes kept aside","themes" not in json.dumps(C().get("/api/public/demo")["branding"]))
c.put(S,{"branding":{"tagline":"hey"}}); check("saving something else leaves it there",page()["id"]=="mine1",page())

print("== what is refused")
for why,t in {"unknown player":T(look="neon"),"unknown letters":T(font="comic"),"unknown corners":T(corners="spiky"),"a color that isn't one":T(accent="red;x:y"),"a page color that isn't one":T(page="url(x)"),"no name":T(name="  "),"a name too long":T(name="a"*61),
    "an id with other characters":T("A b/c"),"the id of an official theme":T("poster"),"41 blocks":T(blocks=[B("b%04d"%i) for i in range(41)]),"the same block twice":T(blocks=[B("same1"),B("same1")]),"an unknown block":T(blocks=[B("aaaa1","script")]),
    "a picture from elsewhere":T(blocks=[B("aaaa1","picture",image="https://example.com/x.png")]),"a text without end":T(blocks=[B("aaaa1",text="x"*5001)])}.items():
    save([t]); check(why,c.status==400,c.status)
for l in ("javascript:alert(1)","JavaScript:alert(1)"," javascript:alert(1)","data:text/html,x","//example.com","/login","example.com","https://","vbscript:x","file:///etc/passwd","java\tscript:alert(1)"):
    save([T(blocks=[B("aaaa1","link",link=l)])]); check("link "+repr(l),c.status==400,c.status)
save([T("mine1"),T("mine1")]); check("the same theme twice",c.status==400,c.status)
save([T("t%04d"%i) for i in range(31)]); check("31 themes",c.status==400,c.status)
check("and nothing changed",page()["name"]=="Party",page())

print("== moving, copying, deleting")
c.post(S+"/branding/logo",raw=png()); check("logo",c.status==200,c.status)
c.put(S,{"short_name":"demo2"}); check("new address",c.status==200,c.status)
g=C(); check("the logo followed",g.get("/api/public/demo2/branding/logo")[:4]==b"\x89PNG" ,g.status)
g.get("/api/public/demo2/picture/"+pic); check("the pictures too",g.status==200,g.status)
n=c.post("/api/stations/demo2/clone",{"name":"Copy","short_name":"copytheme"}); check("copied",c.status==200,n)
if c.status==200:
    c.put("/api/stations/copytheme",{"enable_public_page":True,"is_enabled":True}); x=page("copytheme"); check("with its theme",isinstance(x,dict) and x["name"]=="Party",x)
    g.get("/api/public/copytheme/picture/"+pic); check("and its own pictures",g.status==200,g.status)
    check("and its own logo",g.get("/api/public/copytheme/branding/logo")[:4]==b"\x89PNG",g.status)
    c.delete("/api/stations/copytheme?files=1&confirm=copytheme"); check("copy deleted",c.status in (200,204),c.status); time.sleep(1)
    g.get("/api/public/demo2/picture/"+pic); check("the first one keeps its picture",g.status==200,g.status)
c.put("/api/stations/demo2",{"short_name":"demo"}); check("back to the old address",c.status==200 and C().get("/api/public/demo/branding/logo")[:4]==b"\x89PNG",c.status)
save([]); check("without its theme, the classic one",page()=="classic",page())
c.delete(S+"/branding/logo"); save(before["themes"] or [],before["theme"] or ""); done()
