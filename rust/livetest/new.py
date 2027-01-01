"""What only 2.0 has, one part at a time: new.py keys"""
from lib import *
c=admin(); S="/api/stations/demo"; part=sys.argv[1]
def key(limits=None,end=None,**more):
    k=c.post("/api/me/keys",{"comment":"a program","limits":limits,"expires_at":end,**more}); return c.status,k
def ask(k,method,path,body=None,whole=False):
    o=C(); r=o.req(method,path,body,headers={"X-API-Key":k}); return (o.status,r) if whole else o.status
if part=="keys":
    full=key()[1]["secret"]; check("a key without limits does what its owner does",ask(full,"GET","/api/users")==200 and ask(full,"PUT",S,{})!=403)
    look=key({"reads":True,"stations":[],"actions":["view","media"],"global":[]})[1]; k=look["secret"]
    check("one that looks at the music sees it",ask(k,"GET",S+"/media")==200,look); check("and the station",ask(k,"GET",S)==200)
    check("it does not change it",ask(k,"POST",S+"/media/folders",{"path":"x"})==403); check("nor sees the keys of the DJs, the people and the account",[ask(k,"GET",p) for p in (S+"/streamers/1/feed","/api/users","/api/me/keys","/api/audit")]==[403]*4,[ask(k,"GET",p) for p in (S+"/streamers/1/feed","/api/users","/api/me/keys","/api/audit")])
    check("nor makes other keys",ask(k,"POST","/api/me/keys",{"comment":"y"})==403); check("nor changes the password",ask(k,"POST","/api/me/password",{})==403)
    l=c.get("/api/stations"); me=l[0]["id"]
    away=key({"reads":False,"stations":[me+999],"actions":["view","playlists"],"global":[]})[1]["secret"]; check("one for another station does not enter here",ask(away,"GET",S)==403)
    here=key({"reads":False,"stations":[me],"actions":["view","playlists"],"global":[]})[1]["secret"]; check("one for this station works on its playlists, and only on them",ask(here,"GET",S+"/playlists")==200 and ask(here,"PUT",S+"/playlists/999999",{})==404 and ask(here,"POST",S+"/media/folders",{"path":"x"})==403)
    check("a key with nothing is not made",key({"reads":True,"stations":[],"actions":[],"global":[]})[0]==400); check("nor with what does not exist",key({"reads":True,"stations":[],"actions":["fly"],"global":[]})[0]==400); check("nor already over",key(None,"2020-01-01T00:00:00Z")[0]==400)
    t=time.strftime("%Y-%m-%dT%H:%M:%SZ",time.gmtime(time.time()+3)); short=key(None,t)[1]["secret"]; check("a key with an end works",ask(short,"GET","/api/users")==200); time.sleep(4)
    r=ask(short,"GET","/api/users",whole=True); check("and then no more",r[0]==401 and "expired" in json.dumps(r[1]),r)
    for x in c.get("/api/me/keys"): c.delete(f"/api/me/keys/{x['id']}")
    done()
