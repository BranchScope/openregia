"""1.12: the details that are missing, found in an open encyclopedia: they wait for a yes, one by one or many at once."""
from lib import *
import http.server, threading, uuid, re, io
up_=urllib.parse; c=admin(); S="/api/stations/1"; D=S+"/media/details"
ART=None
class Book(http.server.BaseHTTPRequestHandler):
    """MusicBrainz and the Cover Art Archive, with made-up records."""
    at=[]; seen=[]; busy=0; down=False; bare=False
    def say(s,b,code=200,ct="application/json"):
        b=b if isinstance(b,bytes) else json.dumps(b).encode(); s.send_response(code); s.send_header("Content-Type",ct); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def do_GET(s):
        Book.at.append(time.time()); p=up_.urlparse(s.path); q=up_.parse_qs(p.query); Book.seen.append((up_.unquote_plus(s.path),s.headers["User-Agent"]))
        if p.path.startswith("/there/"): Book.at.pop(); return s.say(ART,ct="image/jpeg")
        if Book.down: return s.say({"error":"down"},500)
        if Book.busy>0: Book.busy-=1; return s.say({"error":"The MusicBrainz web server is currently busy. Please try again later."},503)
        if p.path.startswith("/caa/"):
            if Book.bare: return s.say(b"oops",500,"text/plain")
            if "g-album" not in p.path: return s.say(b"not found",404,"text/plain")
            s.send_response(307); s.send_header("Location","/there/front.jpg"); s.send_header("Content-Length","0"); return s.end_headers()
        who=lambda n,g=(): [{"name":n,"joinphrase":"","artist":{"id":"a","name":n,"genres":list(g)}}]
        rel=lambda i,t,kind="Album",more=(),date="1994-03-02",st="Official": {"id":"r-"+i,"title":t,"status":st,"date":date,"release-group":{"id":"g-"+i,"title":t,"primary-type":kind,"secondary-types":list(more),"genres":[{"name":"trip hop","count":4},{"name":"electronic","count":3}]}}
        L=lambda m,x: int((m+x)*1000)
        if p.path.endswith("/recording"):
            t=q["query"][0]; out=[]
            if "isrc:" in t and "ZZTST9400001" in t: out=[{"id":"code","score":100,"title":"Code Road","length":40000,"first-release-date":"1987","artist-credit":who("The Coded"),"releases":[rel("album","Roads",date="1987")]}]
            elif "Window" in t: out=[
                {"id":"concert","score":100,"title":"Window","length":40500,"first-release-date":"1990-01-01","disambiguation":"live, 1990: Somewhere","artist-credit":who("The Made Up"),"releases":[rel("live","Live Somewhere",more=["Live"],date="1990")]},
                {"id":"best","score":100,"title":"Window","length":40100,"first-release-date":"2001","artist-credit":who("The Made Up"),"releases":[rel("best","Best of",more=["Compilation"],date="2001")]},
                {"id":"window","score":97,"title":"Window","length":40200,"first-release-date":"1994-03-02","artist-credit":who("The Made Up"),"releases":[rel("best","Best of",more=["Compilation"],date="2001"),rel("album","Houses")]}]
            elif "Long One" in t: out=[{"id":"long","score":100,"title":"Long One","length":49000,"first-release-date":"2010","artist-credit":who("The Made Up"),"releases":[rel("single","Long One","Single",date="2010")]}]
            elif "Old Hit" in t and "primarytype" not in t: out=[{"id":"old","score":100,"title":"Old Hit","length":40000,"first-release-date":"2010","artist-credit":who("The Made Up"),"releases":[rel("top","Top 1000","Other",["Compilation"],"2010")]}]
            return s.say({"recordings":out})
        if "/recording/" in p.path:
            i=p.path.split("/")[-1]; T={"code":("Code Road","The Coded","1987","Roads",[]),"window":("Window","The Made Up","1994-03-02","Houses",["GBAAA9400001","GBAAA9400002"]),"old":("Old Hit","The Made Up","2010","Top 1000",["GBAAA7000001"]),"long":("Long One","The Made Up","2010","Long One",[])}.get(i)
            if not T: return s.say({"error":"Not Found"},404)
            work=[{"type":"performance","work":{"relations":[{"type":"composer","artist":{"name":"Ada Note"}}]}}] if i=="window" else []
            return s.say({"id":i,"title":T[0],"first-release-date":T[2],"isrcs":T[4],"genres":[],"artist-credit":who(T[1],[{"name":"downtempo","count":1}]),"relations":work,"releases":[rel("top",T[3],"Other",["Compilation"],T[2]) if i=="old" else rel("single" if i=="long" else "album",T[3],"Single" if i=="long" else "Album",date=T[2])]})
        return s.say({"label-info":[{"label":{"name":"Made Up Records"}}]})
    def log_message(*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9104),Book).serve_forever,daemon=True).start()
def wait(f,most=60,every=.5):
    end=time.time()+most
    while time.time()<end:
        x=f()
        if x: return x
        time.sleep(every)
def ff(*a): subprocess.run(["ffmpeg","-v","error","-y",*a],check=True)
def up(path,to,d="Lacking"):
    b=open(path,"rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":to,"dir":d}),raw=b); assert c.status==200,(c.status,r); return r["media"]["id"]
def undo():
    r=next(x for x in c.get(S+"/activity?limit=20")["rows"] if x["can_undo"]); a=c.post(f"/api/changes/{r['change']}/undo",{}); return c.status==200 or (r,a)
track=lambda id: (lambda m: m.get("media",m))(c.get(f"{S}/media/{id}")); of=lambda id: c.get(f"{S}/media/{id}/details"); names=lambda st="open": {t["id"]:t for t in c.get(D+f"?state={st}&limit=100")["tracks"]}
idle=lambda: (lambda s: s["done"]>=s["total"] and s)(c.get(D)["search"])
FIELDS=("title","artist","album","year","genre","label","composer","isrc")
for s in c.get("/api/stations"):
    if s["short_name"]=="t109-other": c.delete(f"/api/stations/{s['id']}?confirm={s['short_name']}&files=1")
c.post(D+"/search",{"mode":""}); c.put(D+"/key",{"key":""}); c.post(S+"/media/batch",{"do":"delete","dirs":["Lacking"]}); write=c.get(S)["broadcast"]["write_tags"] if "broadcast" in c.get(S) else None
ff("-f","lavfi","-i","testsrc=s=700x700:d=1","-frames:v","1","/tmp/front.jpg"); ART=open("/tmp/front.jpg","rb").read()
def tone(n,hz,long,*tags): ff("-f","lavfi","-i",f"sine=f={hz}:d={long}",*[x for t in tags for x in ("-metadata",t)],"-b:a","96k",f"/tmp/{n}.mp3"); return up(f"/tmp/{n}.mp3",n+".mp3")

print("== one track")
win=tone("window",300,40,"title=Window","artist=The Made Up"); full=of(win); check("it says what is missing",full["details"] is None and {"year","genre","cover","isrc"}<=set(full["lacks"]),full)
r=c.post(f"{S}/media/{win}/details"); d=r["details"]; check("found",c.status==200 and d["state"]=="open" and d["how"]=="name" and d["sure"],r)
check("the record it was made for, not the concert nor the collection",d["fields"]=={"year":"1994","genre":d["fields"]["genre"],"album":"Houses","isrc":"GBAAA9400001","composer":"Ada Note","label":"Made Up Records"} and d["recording"]=="window" and d["heard"]=="The Made Up - Window",d)
lib={x["genre"] for x in c.get(S+"/media?flat=1&limit=500")["files"]}; check("the genre is one the library has, if it can",d["fields"]["genre"]==("Trip Hop" if "Electronic" not in lib else "Electronic"),(d["fields"],lib)); b=c.get(f"{S}/media/{win}/details/cover"); check("with a cover to look at",c.status==200 and b[:2]==b"\xff\xd8" and d["cover"],c.status); m=track(win); check("nothing has changed",m["year"]==m["genre"]==m["album"]=="" and m["art_updated_at"]==0,m)
r=c.post(D+"/accept",{"tracks":[{"id":win,"fields":["year","cover"]}]}); m=track(win); check("yes to the year and the cover only",r=={"done":1} and m["year"]=="1994" and m["genre"]=="" and m["art_updated_at"]>0,(r,m)); a=c.get(f"/api/public/demo/art/{m['unique_id']}"); check("the cover is there",a==b,len(a))
probe=lambda id,n: json.loads(subprocess.run(["ffprobe","-v","error","-show_format","-show_streams","-of","json","-"],input=c.get(f"{S}/media/{id}/audio?download=1"),capture_output=True).stdout)
tags=lambda id: {k.lower():v for k,v in probe(id,0)["format"].get("tags",{}).items()}
check("in the file too",wait(lambda: tags(win).get("date")=="1994" and any(s["codec_type"]=="video" for s in probe(win,0)["streams"]),20),tags(win))
check("undo takes them back",undo() is True and track(win)["year"]=="" and track(win)["art_updated_at"]==0 and of(win)["details"]["state"]=="open",(track(win),of(win))); check("from the file too",wait(lambda: "date" not in tags(win),20),tags(win))
c.put(f"{S}/media/{win}",{"year":"1993","genre":"Mine"}); c.post(D+"/accept",{"tracks":[{"id":win}]}); m=track(win); check("what was written by hand stays",m["year"]=="1993" and m["genre"]=="Mine" and m["album"]=="Houses" and m["isrc"]=="GBAAA9400001",m); r=c.post(D+"/accept",{"tracks":[{"id":win}]}); check("not twice",c.status==400,r)

print("== the whole library, in the background")
c.post(S+"/media/batch",{"do":"delete","ids":[win]}); win=tone("window2",310,40,"title=Window (Remastered 2011)","artist=The Made Up","genre=trip hop"); code=tone("code",320,40,"title=code road","artist=Coded, The","TSRC=ZZTST9400001"); long=tone("long",330,40,"title=Long One","artist=The Made Up"); no=tone("unknown",340,40,"title=Nobody Knows","artist=Me"); old=tone("old",345,40,"title=Old Hit","artist=The Made Up"); short=tone("jingle",350,8,"title=Window","artist=The Made Up")
mine={win,code,long,no,old,short}; check("the code is read from the file",track(code)["isrc"]=="ZZTST9400001",track(code)["isrc"]); s=c.get(D)["search"]; check("how many lack something",s["new"]>=4 and s["mode"]=="" and not s["key"],s)
Book.at.clear(); Book.seen.clear(); Book.busy=1; c.post(D+"/search",{"mode":"once"}); s=c.get(D)["search"]; check("it runs",s["mode"]=="once" and s["total"]>=4,s); s=wait(lambda: c.get(D)["search"]["mode"]=="" and idle(),600,1); check("it ends, also when they were busy for a moment",bool(s) and not s["error"] and s["new"]==0,c.get(D)["search"])
gaps=[y-x for x,y in zip(Book.at,Book.at[1:])]; check("one question per second at most",min(gaps)>=1,min(gaps)); check("it says which program asks",all(u.startswith("OpenRegia/") and "github.com/BranchScope/openregia" in u for p_,u in Book.seen if not p_.startswith("/there")),Book.seen[:2])
check("and nothing of the station",not any("demo" in p_.lower() or "Lacking" in p_ or "station" in p_ for p_,_ in Book.seen),Book.seen[:4])
o=names(); check("proposals",mine&set(o)=={win,code,long,old},{k:v["title"] for k,v in o.items()}); check("not found",no in names("none") and short not in names("none"))
check("a remaster is the same song: no doubt, with the genre it had",o[win]["details"]["sure"] and "genre" not in o[win]["details"]["fields"],o[win]["details"]); check("by its code",o[code]["details"]["how"]=="code" and o[code]["details"]["sure"] and o[code]["details"]["fields"]["year"]=="1987",o[code]["details"]); check("nine seconds apart: to check",not o[long]["details"]["sure"] and o[long]["details"]["fields"]["year"]=="2010" and not o[long]["details"]["cover"],o[long]["details"])
x=o[old]["details"]; check("known only from a collection: no year, no record, to check",not x["sure"] and not {"year","album","label"}&set(x["fields"]) and not x["cover"] and x["fields"]["isrc"]=="GBAAA7000001",x); check("first those as long as this one, on a proper record",any("dur:[28" in p_ and "primarytype" in p_ and "status:official" in p_ for p_,_ in Book.seen),Book.seen[:3])
g=o[code]["details"]["fields"]["genre"]; check("the genre as the library writes it",g=="trip hop",g)
n=c.get(D)["counts"]; check("counted",n["open"]>=3 and n["sure"]>=2,n)

print("== many at once")
r=c.post(D+"/accept",{"sure":True}); check("yes to all the sure ones",r["done"]==n["sure"] and track(code)["year"]=="1987" and track(win)["year"]=="1994" and track(long)["year"]=="",r); check("one undo for all",undo() is True and track(code)["year"]==track(win)["year"]=="" and {win,code,long}<=set(names()),track(code)["year"])
r=c.post(D+"/refuse",{"ids":[long]}); check("no, thanks",r["done"]==1 and long in names("refused") and long not in names()); c.post(D+"/search",{"mode":"once"}); wait(lambda: c.get(D)["search"]["mode"]=="",60,1); check("it is not proposed again",long in names("refused")); c.post(D+"/refuse",{"ids":[long],"back":True}); check("unless one thinks again",long in names())
r=c.post(D+"/search",{"ids":[no]}); check("one of them again",r["done"]==1); check("still unknown",wait(lambda: idle() and no in names("none"),60,1)); c.post(S+"/media/batch",{"do":"delete","ids":[long]}); check("a deleted track goes away from here",long not in names()); check("and comes back",undo() is True and long in names()); b=c.get(f"{S}/media/{win}/details/cover"); check("covers are there after an undo",c.status==200)

print("== when something goes wrong")
Book.down=True; r=c.post(f"{S}/media/{no}/details"); check("it says so",c.status==400 and "encyclopedia" in r["error"] and "500" in r["error"] and "down" not in r["error"],r); Book.down=False
Book.bare=True; r=c.post(f"{S}/media/{win}/details"); check("without the covers the rest arrives",c.status==200 and not r["details"]["cover"] and r["details"]["fields"]["year"]=="1994",r); Book.bare=False; r=c.post(f"{S}/media/{win}/details"); check("and the cover the next time",r["details"]["cover"],r)
v=C()
for m_,p_,b_ in (("GET",D,None),("POST",D+"/search",{"mode":"once"}),("PUT",D+"/key",{"key":"x"}),("POST",D+"/accept",{"sure":True}),("POST",D+"/refuse",{"ids":[win]}),("GET",f"{S}/media/{win}/details",None),("POST",f"{S}/media/{win}/details",{}),("GET",f"{S}/media/{win}/details/cover",None)): v.req(m_,p_,b_); check("strangers can't: "+m_+" "+p_.replace(S,""),v.status in (401,403),v.status)
o=c.post("/api/stations",{"name":"t109-other"}); O=f"/api/stations/{o['id']}/media"; c.get(f"{O}/{win}/details"); a=c.status; c.get(f"{O}/{win}/details/cover"); b=c.status; c.post(O+"/details/accept",{"tracks":[{"id":win}]}); x=c.status; r=c.post(O+"/details/refuse",{"ids":[win]}); y=c.post(O+"/details/search",{"ids":[win]}); check("another station does not reach these tracks",(a,b,x)==(404,404,400) and r["done"]==0 and y["done"]==0 and win in names(),(a,b,x,r,y)); c.delete(f"/api/stations/{o['id']}?confirm={o['short_name']}&files=1")
c.post(D+"/search",{"mode":"x"}); a=c.status; c.post(D+"/search",{"ids":[]}); b=c.status; c.post(D+"/accept",{}); check("odd requests are refused",(a,b,c.status)==(400,400,400),(a,b,c.status))
c.post(S+"/media/batch",{"do":"delete","dirs":["Lacking"]})
done()
