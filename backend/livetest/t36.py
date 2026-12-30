"""Lists for the collecting societies, and the missing credits looked up on a fake MusicBrainz."""
from lib import *
import http.server, threading, csv, io, urllib.parse as up

class MB(http.server.BaseHTTPRequestHandler):
    seen=[]; at=[]
    def do_GET(self):
        MB.seen.append((self.path,self.headers["User-Agent"])); MB.at.append(time.time()); p=up.urlparse(self.path); q=up.parse_qs(p.query)
        if p.path.endswith("/recording"):
            t=q["query"][0]; title=t.split('"')[1] if '"' in t else ""; artist=t.split('"')[3] if t.count('"')>3 else ""
            b={"recordings":[] if "Song 2" in title else [{"id":"r1","score":100,"title":title,"artist-credit":[{"name":artist}],"releases":[{"id":"x1","title":"Best of","status":"Official"}]}]}
        elif "/recording/" in p.path: b={"id":"r1","isrcs":["ITTST2600001"],"relations":[{"type":"performance","work":{"relations":[{"type":"composer","artist":{"name":"Paolo Test"}},{"type":"lyricist","artist":{"name":"Vito Words"}}]}}]}
        else: b={"label-info":[{"label":{"name":"Test Records"}}]}
        b=json.dumps(b).encode(); self.send_response(200); self.send_header("Content-Length",str(len(b))); self.end_headers(); self.wfile.write(b)
    def log_message(self,*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9104),MB).serve_forever,daemon=True).start()
c=admin(); S="/api/stations/1"; R=S+"/reports/royalties"; today=time.strftime("%Y-%m-%d"); P=f"?from={time.strftime('%Y-%m-%d',time.gmtime(time.time()-86400*3))}&to={today}"
def table(f): b=c.get(R+P+"&format="+f); t=(b if isinstance(b,bytes) else str(b).encode()).decode("utf-8-sig"); return list(csv.reader(io.StringIO(t)))
m=c.get(R+"/missing"+P); check("tracks played",m["tracks"]>0,m); check("what is missing",m["without_composer"]>0 and m["rows"][0]["plays"]>=m["rows"][-1]["plays"],m["rows"][:2])
a=table("authors"); check("for the authors: title, composer, performer, plays, length",len(a)==len(table("tracks")) and len(a[0])==5,a[:2]); r=table("producers"); check("for the producers: with label and ISRC",len(r[0])==7 and "ISRC" in r[0],r[:2])
first=m["rows"][0]; c.put(f"{S}/media/{first['id']}",{"composer":"Written By Hand"}); check("filled in by hand",c.status==200)
l=c.post(R+"/missing"+P); check("the search starts",l["running"] and l["total"]==c.get(R+"/missing"+P)["total"],l); c.post(R+"/missing"+P); n0=l["total"]
for _ in range(200):
    l=c.get(R+"/missing"+P)["lookup"]
    if not l["running"]: break
    time.sleep(1)
check("it ends",not l["running"] and l["done"]==n0 and l["found"]>0 and not l["error"],l)
gaps=[y-x for x,y in zip(MB.at,MB.at[1:])]; check("one question per second at most",min(gaps)>=1,min(gaps)); check("it says which program asks",all(u.startswith("OpenRegia/") and "github.com/BranchScope" in u for _,u in MB.seen))
f=c.get(f"{S}/media/{first['id']}"); f=f.get("media",f); check("what was written by hand stays",f["composer"]=="Written By Hand" and f["isrc"] in("ITTST2600001",first["isrc"]) and f["label"],f)
n=c.get(R+"/missing"+P); check("fewer are missing",n["without_composer"]<m["without_composer"],(n["without_composer"],m["without_composer"])); check("in the list too",any("Paolo Test, Vito Words" in x for x in table("authors") for x in x))
check("strangers see nothing",(C().get(R+"/missing"+P),1)[1] and C().get(R+"/missing"+P).get("code")=="login")
done()
