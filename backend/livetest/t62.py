"""Who keeps their place in the studio when a connection drops, and two hosts at the same desk."""
import asyncio, json
import websockets
from lib import *
a=admin(); S="/api/stations/1"; short=a.get(S)["short_name"]; W=f"ws://{HOST}:8080"
HOSTING=f"{W}{S}/studio/room"; DJS=f"{W}/api/public/{short}/studio/room"; GUEST=f"{W}/api/public/{short}/guest"
async def line(url, hello, ck=None):
    w=await websockets.connect(url, additional_headers={"Cookie":ck} if ck else {}, origin=f"http://{HOST}:8080"); await w.send(json.dumps({"type":"hello",**hello})); return w
async def hear(w, kind=None, t=6):
    try:
        async with asyncio.timeout(t):
            while True:
                m=json.loads(await w.recv())
                if kind is None or m["type"]==kind: return m
    except (TimeoutError, websockets.ConnectionClosed): return None
say=lambda w,**m: w.send(json.dumps(m))
for x in a.get(S+"/streamers"):
    if x["username"] in ("second-dj","third-dj"): a.delete(f"{S}/streamers/{x['id']}")
for u in ("second-dj","third-dj"): a.post(S+"/streamers",{"username":u,"password":"beside-1-you","display_name":u[:-3].title(),"is_active":True},want=201)
DJ={"user":"second-dj","password":"beside-1-you"}
async def main():
    print("== a connection that drops")
    h=await line(HOSTING,{},a.ck); room=await hear(h,"room"); check("the line with the server can be used", room.get("hall") and not room.get("voices"), room)
    g=await line(GUEST,{"token":room["token"],"name":"Marta"}); me=await hear(g,"in"); m=await hear(h,"guest"); check("whoever comes in gets a key", len(me["key"])>20 and me["hall"] and m["id"]==me["id"] and "key" not in m, m)
    await g.close(); check("nobody is told at once", await hear(h,"gone",t=3) is None)
    g=await line(GUEST,{"token":room["token"],"name":"Marta","id":me["id"],"key":me["key"]}); again=await hear(g,"in"); check("whoever comes back is the same person", again["id"]==me["id"] and await hear(h,t=1.5) is None, again)
    x=await line(GUEST,{"token":room["token"],"name":"Thief","id":me["id"],"key":"not-the-key-of-anybody"}); t=await hear(x,"in"); check("without the key they are another one", t["id"]!=me["id"] and await hear(g,"out",t=1) is None, t); await hear(h,"guest"); await say(h,type="out",id=t["id"])
    check("who is sent away does not come back with the key", await hear(x,"out") is not None); await hear(h,"gone")
    x=await line(GUEST,{"token":room["token"],"name":"Again","id":t["id"],"key":t["key"]}); y=await hear(x,"in"); check("as the same person", y["id"]!=t["id"]); await x.close()
    m=await hear(h,"gone",t=40); check("who does not come back leaves", m and m["id"]==y["id"], m)
    print("== the chair beside the host")
    s=await line(DJS,{**DJ,"beside":True}); m=await hear(s,"error"); check("nobody sits at a desk whose host did not offer it", m is not None, m)
    await say(h,type="chair",on=True); await asyncio.sleep(.5)
    s=await line(DJS,{**DJ,"password":"wrong","beside":True}); check("nor without the password", await hear(s,"error"))
    s=await line(DJS,{**DJ,"beside":True}); m=await hear(s,"beside"); check("who is asked in sits down", m and m["name"] and m["key"], m); co=m; m=await hear(h,"guest"); check("and the host knows who", m and m["id"]==co["id"] and m.get("beside") and m["name"]=="Second", m)
    check("the host is asked how the desk is", await hear(h,"tell") is not None); await say(h,type="desk",data={"state":"idle","n":1}); m=await hear(s,"desk"); check("which the other one sees", m and m["data"]["n"]==1, m)
    await say(s,type="do",data={"do":"play","k":"a"}); m=await hear(h,"do"); check("what they press arrives, with who it was", m and m["id"]==co["id"] and m["data"]=={"do":"play","k":"a"}, m)
    await say(s,type="out",id=me["id"]); await say(s,type="desk",data={"n":9}); await say(s,type="chair",on=False); check("only that: the rest is the host's", await hear(g,"out",t=1.5) is None and await hear(s,"desk",t=1) is None)
    await say(g,type="do",data={"do":"stop"}); check("a guest does not move the desk", await hear(h,"do",t=1.5) is None)
    z=await line(DJS,{"user":"third-dj","password":"beside-1-you","beside":True}); check("there is one chair", await hear(z,"error") is not None)
    await s.close(); s=await line(DJS,{**DJ,"beside":True,"id":co["id"],"key":co["key"]}); m=await hear(s,"beside"); check("they keep it when the connection drops", m and m["id"]==co["id"] and (await hear(s,"desk"))["data"]["n"]==1, m)
    await say(h,type="chair"); check("the host takes it back", await hear(s,"out") is not None and (await hear(h,"gone"))["id"]==co["id"])
    own=await line(DJS,{**DJ}); m=await hear(own,"room"); check("each one has a studio of their own too", m and m["token"]!=room["token"], m); await own.close()
    await say(h,type="line",data={"sdp":"nonsense","layout":{}}); await say(h,type="dial",n=99,id="x"); await say(h,type="line",data=[1]); await say(g,type="line",data={"sdp":"v=0\r\n","layout":{"voices":["1"]*500}}); await say(h,type="air",id=me["id"],on=True); check("nonsense does no harm", (await hear(g,"air") or {}).get("on"))
    await h.close(); await g.close()
asyncio.run(main())
for x in a.get(S+"/streamers"):
    if x["username"] in ("second-dj","third-dj"): a.delete(f"{S}/streamers/{x['id']}")
done()
