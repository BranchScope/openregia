"""Long answers travel packed: a playlist with many tracks is a fraction of its size, and says the same things. Who cannot open
them gets them as before, short ones are left alone, and what is made new is still told as JSON."""
from lib import *
import gzip, zlib
c=admin(); N="t97-packed"; S=f"/api/stations/{N}"
def raw(path,accept=None,method="GET",body=None):
    h=http.client.HTTPConnection(HOST,8080,timeout=60); k={"Cookie":c.ck,"X-OpenRegia":"1"}
    if accept: k["Accept-Encoding"]=accept
    if body is not None: k["Content-Type"]="application/json"; body=json.dumps(body)
    h.request(method,path,body,k); r=h.getresponse(); b=r.read(); return r.status,{a.lower():v for a,v in r.getheaders()},b
c.delete(S+"?files=1&confirm="+N) # of a try that stopped halfway
c.post("/api/stations",{"name":"T97","short_name":N}); check("station",c.status in (200,201),c.status)
try:
    for i in range(60): c.post(S+"/playlists",{"name":f"List {i}","description":"The same words again and again. "*8})
    st,h,plain=raw(S+"/playlists"); check("without asking it comes as it is",st==200 and "content-encoding" not in h and len(json.loads(plain))>=60,(st,h,len(plain)))
    st,h,b=raw(S+"/playlists","gzip, deflate, br"); check("a browser gets it packed",st==200 and h.get("content-encoding")=="gzip" and "Accept-Encoding" in h.get("vary",""),h)
    same=gzip.decompress(b) if h.get("content-encoding")=="gzip" else b; check("at most a fifth of the size",len(b)*5<len(plain),(len(b),len(plain))); check("with the same words",json.loads(same)==json.loads(plain))
    st,h,b=raw(S+"/playlists","gzip;q=0"); check("who refuses it gets it as it is","content-encoding" not in h and json.loads(b)==json.loads(plain),h)
    st,h,b=raw("/api/status","gzip"); check("a short answer is left alone",st==200 and "content-encoding" not in h and len(b)<16384,(h,len(b)))
    st,h,b=raw(S+"/playlists","gzip","POST",{"name":"New one","description":"x"*20000}); new=gzip.decompress(b) if h.get("content-encoding")=="gzip" else b
    check("something new and long too, and it says it is JSON",st==201 and h.get("content-type","").startswith("application/json") and json.loads(new)["name"]=="New one",(st,h,b[:80]))
finally:
    c.delete(S+"?files=1&confirm="+N); check("gone",c.status==200,c.status)
done()
