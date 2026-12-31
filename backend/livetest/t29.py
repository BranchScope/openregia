# Guests of a live show: the link, who gets in, the messages between the two sides, sending someone away, the servers in the settings.
import asyncio, json
import websockets
from lib import *
a=admin(); S="/api/stations/1"
me=a.get("/api/status"); short=a.get(S)["short_name"]
W=f"ws://{HOST}:8080"
HOSTING=f"{W}{S}/studio/room"; DJS=f"{W}/api/public/{short}/studio/room"; GUEST=f"{W}/api/public/{short}/guest"
async def line(url, hello, ck=None):
    w=await websockets.connect(url, additional_headers={"Cookie":ck} if ck else {}, origin=f"http://{HOST}:8080")
    await w.send(json.dumps({"type":"hello",**hello})); return w
async def hear(w, kind=None, t=6):
    """The next message, or the next of a kind. None when the line is closed or silent."""
    try:
        async with asyncio.timeout(t):
            while True:
                m=json.loads(await w.recv())
                if kind is None or m["type"]==kind: return m
    except (TimeoutError, websockets.ConnectionClosed): return None
async def closed(w, t=6):
    try:
        async with asyncio.timeout(t): await w.wait_closed()
        return True
    except TimeoutError: return False

a.put("/api/settings",{"stun_url":"","turn_url":""},want=200)
async def main():
    print("== the link and who gets in")
    try: await line(HOSTING,{}); check("the studio is only for who has the permission",False)
    except websockets.InvalidStatus as e: check("the studio is only for who has the permission", e.response.status_code in (401,403), e)
    h=await line(HOSTING,{},a.ck); room=await hear(h,"room")
    check("the host gets a link", room and len(room["token"])>=16, room)
    check("and a server that tells the address", room["ice"] and room["ice"][0]["urls"][0].startswith("stun:"), room["ice"])
    g=await line(GUEST,{"token":"wrong","name":"Eve"}); m=await hear(g,"error")
    check("a wrong link is refused, with words", m and m["message"] and await closed(g), m)
    g=await line(GUEST,{"token":room["token"],"name":"  "}); check("a guest has a name", await hear(g,"error"))
    g=await line(GUEST,{"token":room["token"],"name":"Marta"*20}); inn=await hear(g,"in"); m=await hear(h,"guest")
    check("the guest is in", inn is not None); check("the host knows who", m and m["name"].startswith("Marta") and len(m["name"])==40, m)
    gid=m["id"]
    print("== the messages")
    await h.send(json.dumps({"type":"signal","id":gid,"data":{"sdp":{"type":"offer","sdp":"x"*60000}}})); m=await hear(g,"signal")
    check("an offer reaches the guest", m and len(m["data"]["sdp"]["sdp"])==60000)
    await g.send(json.dumps({"type":"signal","data":{"ice":None}})); m=await hear(h,"signal"); check("the answer reaches the host, with the name of who sent it", m and m["id"]==gid, m)
    await h.send(json.dumps({"type":"air","id":gid,"on":True})); m=await hear(g,"air"); check("the guest knows when they are on air", m and m.get("on"), m)
    await g.send(json.dumps({"type":"out","id":gid})); await g.send(json.dumps({"type":"air","id":gid,"on":True})); check("a guest cannot give orders", await hear(h,t=1.5) is None)
    print("== the host leaves and comes back")
    await h.close(); m=await hear(g,"host",t=40); check("the guest waits, after a while", m and not m.get("on"), m)
    h=await line(HOSTING,{},a.ck); r2=await hear(h,"room"); check("the link is the same", r2["token"]==room["token"])
    m=await hear(h,"guest"); check("the guest is still there", m and m["id"]==gid); m=await hear(g,"host"); check("and knows the host is back", m and m.get("on"), m)
    h2=await line(HOSTING,{},a.ck); await hear(h2,"room"); m=await hear(h,"moved"); check("a second window takes the place of the first", m and await closed(h), m); h=h2; await hear(h,"guest")
    print("== sending someone away")
    lost=0
    for i in range(12):
        x=await line(GUEST,{"token":room["token"],"name":f"Guest {i}"}); await hear(x,"in"); m=await hear(h,"guest")
        await h.send(json.dumps({"type":"out","id":m["id"]}))
        lost+=await hear(x,"out") is None or not await closed(x)
        await hear(h,"gone")
    check("they are always told, twelve times out of twelve", lost==0, lost)
    full=[await line(GUEST,{"token":room["token"],"name":f"G{i}"}) for i in range(5)]
    for x in full: await hear(x,"in")
    x=await line(GUEST,{"token":room["token"],"name":"Seventh"}); m=await hear(x,"error"); check("the studio has room for six", m is not None, m)
    n=await line(HOSTING,{"on":True},a.ck); r3=await hear(n,"room"); check("a new link", r3["token"]!=room["token"])
    outs=[await hear(x,"out") is not None for x in [g,*full]]; check("leaves out whoever had the old one", all(outs), outs)
    x=await line(GUEST,{"token":room["token"],"name":"Late"}); check("which stops working", await hear(x,"error"))
    await n.close()
    print("== a DJ without an account")
    d=a.post(S+"/streamers",{"username":"guesthost","password":"guest-host-1","display_name":"Host","is_active":True})
    try:
        w=await line(DJS,{"user":"guesthost","password":"wrong"}); check("a wrong password is refused", await hear(w,"error"))
        w=await line(DJS,{"user":"guesthost","password":"guest-host-1"}); r4=await hear(w,"room"); check("the DJ gets their own link", r4 and r4["token"]!=r3["token"], r4)
        await w.close()
    finally: a.delete(f"{S}/streamers/{d.get('id')}")

    print("== the servers in the settings")
    a.put("/api/settings",{"turn_url":"turn:turn.example.test:3478","turn_user":"radio","turn_password":"relay-1"},want=200)
    s=a.get("/api/settings"); check("the password never comes back", "turn_password" not in s and s["has_turn_password"], s.get("turn_url"))
    async def ice():
        w=await line(HOSTING,{},a.ck); r=await hear(w,"room"); await w.close(); return r.get("ice",[])
    r=await ice(); check("guests and host get the relay", len(r)==2 and r[1]["username"]=="radio" and r[1]["credential"]=="relay-1", r)
    a.put("/api/settings",{"turn_user":""},want=200); r=await ice(); u=r[1]["username"].split(":")
    import base64, hashlib, hmac
    check("with a shared secret the password expires", u[0].isdigit() and time.time()<int(u[0])<time.time()+90000 and r[1]["credential"]==base64.b64encode(hmac.new(b"relay-1",r[1]["username"].encode(),hashlib.sha1).digest()).decode(), r)
    a.put("/api/settings",{"turn_url":"https://example.test"}); check("an address of another kind is refused", a.status==400)
    a.put("/api/settings",{"stun_url":"none","turn_url":""},want=200); check("no servers at all", await ice()==[]); check("the password goes away with the relay", not a.get("/api/settings")["has_turn_password"])
    a.put("/api/settings",{"stun_url":""},want=200)
asyncio.run(main())
done()
