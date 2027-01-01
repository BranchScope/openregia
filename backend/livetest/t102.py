"""A server with little room, and a page that anybody can open.
   python3 t102.py disk     on an empty copy whose data folder is a disk of 300 MB (a tmpfs volume will do)
   python3 t102.py public   on the usual copy"""
from lib import *
import uuid
only=sys.argv[1:] or ["public"]
if "disk" in only:
    c=C(); c.post("/api/setup",{"name":"Admin","email":"admin@example.test","password":PW,"timezone":"Europe/Rome","demo":True}); c=admin(); S="/api/stations/demo"
    size=400<<20; part=bytes(8<<20); id=str(uuid.uuid4()); sent=0; r=None
    while sent<size:
        r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":id,"offset":sent,"total":size,"name":"long.wav","dir":""}),raw=part); sent+=len(part)
        if c.status!=200: break
    check("a file that does not fit is refused before it fills the disk",sent==len(part) and c.status==400,(sent>>20,c.status,r)); check("it says why","disk" in str(r),r)
    disk=c.get("/api/system"); print("   ",str({k:v for k,v in disk.items() if "disk" in k})[:200])
    r=c.post("/api/backups",{"storage_id":[x for x in c.get("/api/storage") if x["type"]=="backup"][0]["id"],"with_media":True}); check("so is a backup, or it fits",c.status in (200,400) and "no space" not in str(r),(c.status,r))
    e=time.time()+40
    while time.time()<e and not c.get("/api/public/demo/nowplaying")["now"]: time.sleep(1)
    check("the station is on air",bool(c.get("/api/public/demo/nowplaying")["now"]))
if "public" in only:
    c=admin(); S="/api/stations/demo"; old=c.get(S); g=C(); P="/api/public/demo"; pl=c.get(S+"/playlists")[0]
    c.put(S,{"enable_requests":True,"enable_public_page":True},want=200); c.put(S+f"/playlists/{pl['id']}",{"in_requests":True},want=200); time.sleep(6)
    a=g.get(P+"/requests?limit=3"); check("whoever opens the page sees the tracks",len(a["rows"])==3 and a["total"]>3,a); b=g.get(P+"/requests?limit=5"); check("and more of them on request",len(b["rows"])==5 and b["rows"][:3]==a["rows"])
    n=sum((g.get(P+"/requests"),g.status==200)[1] for _ in range(300)); check("many people behind one address all see them",n==300,n)
    n=sum((g.get(P+f"/requests?offset={i+1}&limit=100"),g.status==200)[1] for i in range(260)); check("one that leafs through everything is slowed down",150<n<=200,n)
    c.put(S,{"enable_requests":old["enable_requests"],"enable_public_page":old["enable_public_page"]})
done()
