"""The arrangement of the live video: what the editor saves, what the server draws and what the devices receive."""
from lib import *
c=admin(); S="/api/stations/demo"
c.put(S+"/video",{"layouts":None,"page":True,"page_server":False}); r=c.get(S+"/video/layouts"); u=r["usual"]; check("four usual arrangements",sorted(u)==["tall","tall_lyrics","wide","wide_lyrics"] and not r["mine"],r["mine"])
pic=lambda s="": c.get(S+"/video/preview"+s)
a=pic(); check("a picture",a[:3]==b"\xff\xd8\xff",a[:40])
c.put(S+"/video",{"layouts":u}); check("the usual places are not saved",not c.get(S+"/video/layouts")["mine"],c.get(S+"/video/layouts")["mine"])
mine=[{"id":"cover","x":0,"y":0,"w":720,"h":720},{"id":"song","x":740,"y":100,"w":500,"h":400,"size":60,"align":"right"},{"id":"note","x":740,"y":600,"w":500,"h":80,"size":30,"text":"Hello "*80},{"id":"trojan","x":0,"y":0,"w":10,"h":10}]
c.put(S+"/video",{"layouts":{"wide":mine}}); m=c.get(S+"/video/layouts")["mine"]; check("mine, cleaned",list(m)==["wide"] and [p["id"] for p in m["wide"]]==["cover","song","note"] and len(m["wide"][2]["text"])==200,m)
b=pic(); check("the picture changes",b[:3]==b"\xff\xd8\xff" and b!=a); check("the vertical one works too",pic("?shape=vertical")[:3]==b"\xff\xd8\xff")
o=subprocess.run(["curl","-sN","-m","4",f"http://{HOST}:8080/api/public/demo/stage"],capture_output=True,text=True).stdout; l=json.loads(o.split("event: look\ndata: ")[1].split("\n")[0])["layouts"]; check("the devices know it, and the usual places of the others",[p["id"] for p in l["wide"]]==["cover","song","note"] and len(l["tall"])>5,o[:300])
c.put(S+"/video",{"layouts":{"tall":[{"id":"song","x":1,"y":1,"w":99,"h":99}]}}); check("only what is sent",list(c.get(S+"/video/layouts")["mine"])==["tall"]); c.put(S+"/video",{"layouts":{"wide":None,"tall":None}}); check("back to the usual places",not c.get(S+"/video/layouts")["mine"])
c.put(S+"/video",{"layouts":"x"}); check("nonsense",c.status==400,c.status); done()
