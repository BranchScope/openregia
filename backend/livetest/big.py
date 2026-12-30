"""How OpenRegia behaves with a large library: rows added directly to the database, without files. Not part of the usual round."""
from lib import *
import subprocess, sys
c=admin(); S="/api/stations/1"
def t(name,m,p,b=None,n=5):
    v=[]
    for _ in range(n):
        a=time.time(); r=c.req(m,p,b); v.append(time.time()-a)
    size=len(json.dumps(r)) if not isinstance(r,(bytes,str)) else len(r)
    print(f"{sorted(v)[n//2]*1000:8.0f} ms  {c.status}  {size//1024:6d} kB  {name}")
pls=c.get(S+"/playlists"); P=pls[0]["id"]
for name,p in (("music page","/media?per_page=50"),("search","/media?per_page=50&q=song%201234"),("everything, by artist","/media?flat=1&per_page=50&sort=artist"),("a folder","/media?per_page=50&dir=big/d7"),("playlists","/playlists"),("tracks of a playlist",f"/playlists/{P}/media?per_page=50"),("queue","/queue"),("overview","/overview"),("statistics","/reports/overview?days=365"),("best tracks","/reports/songs?days=365"),("timeline","/reports/timeline"),("schedule","/calendar"),("health","/health"),("artists","/reports/artists?days=365")):
    t(name,"GET",S+p)
t("public page: requests","GET","/api/public/demo/requests"); t("public page: now","GET","/api/public/demo/nowplaying"); t("skip","POST",S+"/skip",{},3); t("the queue again from zero","DELETE",S+"/queue",None,3)
