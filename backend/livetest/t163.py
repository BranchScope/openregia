"""t163.py: the database that looks after itself: its settings, what a person has chosen, the cleaning and the indexes. And the days of the statistics, which
must give the same numbers as the listens they are made of. It makes up 200,000 listens and a table of its own, and takes them away at the end."""
from lib import *
import datetime
c=admin(); S="/api/stations/demo"; D="/api/system/database"; db=Pg(); st=c.get(S)["id"]; v=lambda q: db(q)[0][0]
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def clean():
    db("DROP TABLE IF EXISTS t163"); db("ALTER SYSTEM RESET work_mem"); db("SELECT pg_reload_conf()"); db("DELETE FROM listeners WHERE mount='t163'"); db("DELETE FROM listener_days")
auto=lambda: {n:s for n,s in db("SELECT name, setting FROM pg_file_settings WHERE sourcefile LIKE '%auto.conf' ORDER BY seqno")}
clean(); was=c.get(D)["on"]

print("== the settings")
d=c.put(D,{"on":True}); s={x["name"]:x for x in d["settings"]}; check("on: it knows its memory and its settings",c.status==200 and d["own"] and d["memory"]>500 and len(s)>6,d)
check("the settings are written",auto().get("maintenance_work_mem")==s["maintenance_work_mem"]["wanted"],auto()); check("   the ones that can count at once do",s["maintenance_work_mem"]["value"]==s["maintenance_work_mem"]["wanted"] and not s["maintenance_work_mem"]["waiting"],s["maintenance_work_mem"])
check("   the other ones wait for a start, and it says so",s["shared_buffers"]["waiting"]==(s["shared_buffers"]["value"]!=s["shared_buffers"]["wanted"]),s["shared_buffers"])
db("ALTER SYSTEM SET work_mem = '7MB'"); db("SELECT pg_reload_conf()"); time.sleep(1); d=c.put(D,{"on":True}); s={x["name"]:x for x in d["settings"]}; check("what a person writes stays",auto()["work_mem"]=="7MB" and s["work_mem"]["theirs"],s["work_mem"])
d=c.put(D,{"on":False}); check("off: it takes back what it wrote, and nothing else",c.status==200 and auto()=={"work_mem":"7MB"},auto()); d=c.put(D,{"on":True}); check("on again",len(auto())>6 and auto()["work_mem"]=="7MB",auto())
n=C(); n.get(D); check("not for who is not signed in",n.status==401,n.status)

print("== the cleaning")
db("CREATE TABLE t163 (id bigint PRIMARY KEY, x int)"); db("INSERT INTO t163 SELECT g, g FROM generate_series(1, 3000000) g"); db("DELETE FROM t163 WHERE id % 20 > 0"); db("ANALYZE t163"); time.sleep(1); size=lambda: int(v("SELECT pg_relation_size('t163_pkey')")); a=size()
c.post(D+"/care"); check("started by hand",c.status==200,c.status); c.post(D+"/care"); check("   not twice together",c.status==400,c.status); wait(lambda: not c.get(D)["busy"],300); l=c.get(D)["last"]
check("it got to the end",l and not l["error"] and l["tables"]>0,l); check(f"an index that had grown is small again: {a>>20} MB, then {size()>>20}",size()<a/5 and any(x["name"]=="t163_pkey" for x in l["indexes"]),l)
check("   no dead rows are left",v("SELECT n_dead_tup FROM pg_stat_user_tables WHERE relname='t163'")=="0"); check("   and no half index either",v("SELECT count(*) FROM pg_index WHERE NOT indisvalid")=="0")

print("== the days of the statistics")
db("SELECT setseed(.3)"); db(f"""INSERT INTO listeners (station_id, mount, kind, ip, hash, country, city, client, os, device, started_at, ended_at) SELECT {st}, 't163', 'stream', '', md5('t163'||p), CASE WHEN p%9=0 THEN 'FR' ELSE 'IT' END, CASE WHEN p%5=0 THEN '' ELSE 'City '||p%60 END, 'C'||(p+(r*1.1)::int)%7, 'O'||p%4, CASE WHEN r>.97 THEN 'bot' ELSE 'mobile' END, s, s+r*r*interval '7 hours'
  FROM generate_series(1,200000) g, LATERAL (SELECT g, (random()*9000)::int p, random() r, now()-interval '2 days'-random()*interval '70 days' s) x""")
db("ANALYZE listeners")
day=lambda n: (datetime.date.today()-datetime.timedelta(days=n)).isoformat(); zone=v(f"SELECT timezone FROM stations WHERE id={st}")
def truth(a,b):
    w=f"station_id={st} AND device<>'bot' AND started_at < z.b AND ended_at > z.a AND ended_at > started_at"; z=f"(SELECT '{day(a)}'::timestamp AT TIME ZONE '{zone}' AS a, ('{day(b)}'::timestamp + interval '1 day') AT TIME ZONE '{zone}' AS b) z"
    return [float(x) for x in db(f"SELECT count(*), count(DISTINCT hash), sum(extract(epoch FROM least(ended_at,z.b)-greatest(started_at,z.a))), count(DISTINCT hash) FILTER (WHERE country='FR'), (SELECT count(DISTINCT l.hash) FROM listeners l, {z} WHERE {w} AND l.hash IN (SELECT o.hash FROM listeners o WHERE o.station_id={st} AND o.device<>'bot' AND o.ended_at>o.started_at AND o.started_at<z.a)) FROM listeners, {z} WHERE {w}")[0]]
def said(a,b):
    q=f"from={day(a)}&to={day(b)}"; o=c.get(f"{S}/reports/overview?{q}")["summary"]; x=c.get(f"{S}/reports/audience?{q}"); return [o["sessions"],o["unique"],o["seconds"]-o["elsewhere"],next((k["unique"] for k in x["countries"] if k["name"]=="FR"),0),x["returning"]]
same=lambda x,y: all(abs(p-q)<1 for p,q in zip(x,y))
for a,b in ((60,3),(30,10),(20,20)):
    t=truth(a,b); r=said(a,b); check(f"from {a} to {b} days ago, read from the listens",same(t,r),(t,r)); r=said(a,b); check("   and from the days put together",same(t,r),(t,r))
k=int(v("SELECT count(*) FROM listener_days")); check("the days are kept",k>50,k)
h=v("SELECT hash FROM listeners WHERE mount='t163' AND device<>'bot' GROUP BY 1 ORDER BY count(*) DESC LIMIT 1")
old=c.get(S); c.put(S,{**old,"timezone":"Asia/Tokyo"}); check("another time zone",c.status==200,c.status); zone="Asia/Tokyo"; t=truth(30,10); r=said(30,10); check("   its days are others, and the numbers are right",same(t,r),(t,r)); c.put(S,{**c.get(S),"timezone":old["timezone"]})
clean(); c.put(D,{"on":was}); done()
