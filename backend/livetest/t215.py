from lib import *
# who may sit in the booth of a live show, and a room full of people behind one address
import asyncio, websockets, random
c=admin(); S="/api/stations/demo"; P="/api/public/demo"; PW="a-long-password-1"; n=random.randrange(10**6)
def dj(name,**k): d=c.post(S+"/streamers",{"username":f"{name}{n}","password":PW,"display_name":name,"is_active":True,**k}); return d["id"]
async def sit(name,then=None,t=45):
    async with websockets.connect(f"ws://{HOST}:8080{P}/studio/booth",origin=None) as ws:
        await ws.send(json.dumps({"type":"hello","user":f"{name}{n}","password":PW,"as":"next"})); m=json.loads(await asyncio.wait_for(ws.recv(),10)); t0=time.time()
        if m["type"]!="in" or not then: return m["type"],None
        await asyncio.to_thread(then)
        try:
            while True: await asyncio.wait_for(ws.recv(),max(.1,t-(time.time()-t0)))
        except asyncio.TimeoutError: return "in",None
        except websockets.ConnectionClosed: return "in",time.time()-t0
a,b=dj("Ada"),dj("Bruno",enforce_schedule=True,schedule=[])
r=asyncio.run(sit("Ada")); check("who can take the line has a place in the booth",r[0]=="in",r)
r=asyncio.run(sit("Bruno")); check("a DJ who has no shift now has none",r[0]=="error",r)
r=asyncio.run(sit("Ada",lambda:c.put(S+f"/streamers/{a}",{"is_active":False}))); check("a DJ who is turned off leaves it by themselves",r[0]=="in" and r[1] is not None,r)
for x in (a,b): c.delete(S+f"/streamers/{x}")
c.post(S+"/venue/open",{"home":False,"write":True}); k=c.get(S+"/venue")["now"]["key"]; v=C(); n=0; bad=None
for i in range(700):
    if i%60==0: code=v.get(f"{P}/venue/screen/{k}")["code"]
    r=v.post(P+"/venue/enter",{"code":code}); n+=v.status==200; bad=bad or (v.status!=200 and (i,v.status,r))
check("700 people behind one address come in",n==700,(n,bad)); c.post(S+"/venue/close",{})
done()
