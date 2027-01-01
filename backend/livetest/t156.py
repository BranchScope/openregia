"""The forecast of the listeners: made from the weeks before, silent when there are few, holidays as Sundays, and a notice when far fewer people listen.
With `long` it also waits for the notice: half an hour."""
import datetime, math, random, threading, http.server, time, zoneinfo
from lib import *
c=admin(); s=c.get("/api/stations")[0]; S="/api/stations/"+s["uuid"]; db=Pg(); sid=s["id"]; F=S+"/reports/forecast"
tz=zoneinfo.ZoneInfo(c.get(S)["timezone"] if "timezone" in c.get(S) else s["timezone"]); now=datetime.datetime.now(datetime.timezone.utc).replace(minute=0,second=0,microsecond=0); rnd=random.Random(16)
def usual(at,size): # Saturday evening is the best moment, the night is empty
    l=at.astimezone(tz); v=.25+.75*math.exp(-((l.hour-12)/6)**2); v=v*1.1 if l.weekday()==6 else v; return size*(2.5 if l.weekday()==5 and l.hour==21 else v)
def past(weeks,size,low=.9,high=1.1):
    db(f"DELETE FROM analytics WHERE station_id={sid} AND period='hour' AND moment < '{now.isoformat()}'"); rows=[]
    for i in range(1,weeks*168+1):
        at=now-datetime.timedelta(hours=i); v=usual(at,size)*rnd.uniform(low,high); rows.append(f"({sid},'hour','{at.isoformat()}',{int(v*.8)},{int(v*1.2)},{v},60,{int(v)})")
    if rows: db("INSERT INTO analytics (station_id,period,moment,min,max,avg,samples,unique_listeners) VALUES "+",".join(rows))
def again(**x): r=c.put(F,{"notice":False,"country":"",**x}); return r # choosing something makes it again
before=db(f"SELECT moment,min,max,avg,samples,unique_listeners FROM analytics WHERE station_id={sid} AND period='hour' AND moment < '{now.isoformat()}'")
past(0,0); r=again(); check("a new station: nothing is invented",c.status==200 and r["hours"]==[],r)
past(3,100); r=again(); check("after three weeks it says that it is early",r["hours"]==[] and r["weeks"]==3 and r["needed"]==4,(r["weeks"],r["needed"]))
past(12,.5); r=again(); check("with half a person it says that they are too few",r["hours"]==[] and r["few"],r["few"])
past(12,100); r=again(); h=r["hours"]; check("after twelve weeks there are seven days of hours",len(h)==168 and r["weeks"]==12,(len(h),r["weeks"]))
best=max(h,key=lambda x:x["people"]); at=datetime.datetime.fromisoformat(best["t"]).astimezone(tz); check("the best hour is Saturday at nine in the evening",(at.weekday(),at.hour)==(5,21) and 220<best["people"]<280,best)
off=[abs(x["people"]/usual(datetime.datetime.fromisoformat(x["t"]),100)-1) for x in h if not x["holiday"]]; check("each hour is near the truth",max(off)<.15 and sum(off)/len(off)<.06,(max(off),sum(off)/len(off))); print(f"     off by {sum(off)/len(off)*100:.1f}% on average")
check("the truth is inside the band",sum(x["low"]*.97<=usual(datetime.datetime.fromisoformat(x["t"]),100)<=x["high"]*1.03 for x in h)>150 and all(x["low"]<=x["people"]<=x["high"] for x in h)); check("it says how wrong it usually is",0<r["wrong"]<.12,r["wrong"])
check("the country is the one of the time zone",r["found"]==("IT" if str(tz)=="Europe/Rome" else r["found"]),r["found"]); c.put(F,{"notice":False,"country":"XX"}); check("a country that does not exist is refused",c.status==400,c.status)
r=again(country="-"); check("without a country no day is a holiday",not any(x["holiday"] for x in r["hours"]))
t=time.time(); again(); print(f"     made in {time.time()-t:.2f} s")
k=C(); k.get(F); check("only who sees the statistics",k.status==401,k.status)
w=c.get("/api/webhook-types"); check("an integration can wait for it","few_listeners" in [x[0] for x in w["triggers"]])
if "long" in sys.argv:
    got=[]
    class H(http.server.BaseHTTPRequestHandler):
        def do_POST(s): got.append((time.time(),s.rfile.read(int(s.headers["Content-Length"] or 0)).decode())); s.send_response(200); s.end_headers(); s.wfile.write(b"ok")
        def log_message(s,*a): pass
    threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0",9156),H).serve_forever,daemon=True).start()
    for x in c.get(S+"/webhooks"):
        if x["name"]=="T156": c.delete(f"{S}/webhooks/{x['id']}")
    hook=c.post(S+"/webhooks",{"name":"T156","type":"discord","is_enabled":True,"triggers":["few_listeners"],"config":{"url":f"http://{socket.gethostbyname(socket.gethostname())}:9156/few","message":"{{event}}: {{listeners.total}}"}}); check("the integration",c.status==201,hook)
    again(); start=time.time()
    while time.time()-start<45*60 and not got: time.sleep(5)
    check("with a hundred people usually and nobody now, it writes",got and "0" in got[0][1],got); print(f"     after {(time.time()-start)/60:.0f} minutes: {got[:1]}"); time.sleep(300); check("only once",len(got)==1,got); c.delete(S+f"/webhooks/{hook['id']}")
db(f"DELETE FROM analytics WHERE station_id={sid} AND period='hour' AND moment < '{now.isoformat()}'")
for m in before: db(f"INSERT INTO analytics (station_id,period,moment,min,max,avg,samples,unique_listeners) VALUES ({sid},'hour','{m[0]}',{m[1]},{m[2]},{m[3]},{m[4]},{m[5]})")
again(); done()
