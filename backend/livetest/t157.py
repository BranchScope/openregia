"""The curve of a show and of an episode: who comes in and who leaves minute by minute, next to what was on, and what is not known is said."""
import datetime, json, subprocess, time, urllib.parse
from lib import *
c=admin(); s=c.get("/api/stations")[0]; S="/api/stations/"+s["uuid"]; db=Pg(); sid=s["id"]; R=S+"/reports/curve"
start=(datetime.datetime.now(datetime.timezone.utc)-datetime.timedelta(days=40)).replace(minute=0,second=0,microsecond=0); end=start+datetime.timedelta(hours=2)
at=lambda m: (start+datetime.timedelta(minutes=m)).isoformat(); wide=f"station_id={sid} AND started_at BETWEEN '{at(-60)}' AND '{at(200)}'"
def clean():
    for t in ("listeners","song_histories","live_sessions"): db(f"DELETE FROM {t} WHERE {wide}")
    db("DELETE FROM listeners WHERE hash LIKE 't157-%'"); db("DELETE FROM song_histories WHERE song_id LIKE 't157%'") # of a run that was interrupted
clean(); n=0
def person(a,b,device="desktop",hash=None):
    global n; n+=1; db(f"INSERT INTO listeners (station_id,mount,kind,ip,hash,user_agent,client,os,device,country,region,city,started_at,ended_at,bytes) VALUES ({sid},'/live.mp3','','','{hash or 't157-'+str(n)}','','','','{device}','','','','{at(a)}','{at(b)}',0)")
def song(a,b,title,visible=True,host=False): db(f"INSERT INTO song_histories (station_id,started_at,ended_at,song_id,host,relayed,title,artist,album,duration,visible,listen_seconds) VALUES ({sid},'{at(a)}','{at(b)}','t157{a}',{str(host).lower()},'','{title}','Artist','',{(b-a)*60},{str(visible).lower()},0)")
def curve(a=0,b=120): return c.get(R+"?"+urllib.parse.urlencode({"from":at(a),"to":at(b)}))
dj=c.post(S+"/streamers",{"username":f"t157{int(time.time())}","password":"Trial-157-words","display_name":"Dj Curve","is_active":True}); check("a DJ",c.status==201,dj)
db(f"INSERT INTO live_sessions (station_id,streamer_id,started_at,ended_at,recording_path,client,host) VALUES ({sid},{dj['id']},'{at(0)}','{at(120)}','','','')")
r=curve(); check("with nobody there is a curve of zeros",c.status==200 and len(r["here"])==120 and not any(r["here"]) and r["few"],r)
for i in range(40): person(-10-i/10,109.5)                    # there from before, all away at the same second
for i in range(14): person(-5,50.2+i/20)                      # away while the long song is on
for i in range(15): person(30.1+i/20,119.9+i)                 # the ad brings them in
for i in range(6): person(70+i/10,70.15+i/10)                 # nine seconds: they never came
for i in range(5): person(-3,20.5,hash=f"t157-back{i}"); person(21.5,125,hash=f"t157-back{i}") # a tunnel
for i in range(3): person(-3,60,device="bot")
song(0,48,"Opening"); song(48,53,"Too long"); song(53,54,"Jingle",visible=False); song(54,130,"After")
r=curve(); check("who was there",r["people"]==80 and r["here"][0]==59 and r["here"][29]==59 and r["here"][40]==74 and r["here"][60]==60,(r["people"],r["here"][0],r["here"][29],r["here"][40],r["here"][60]))
check("who came in, without the nine seconds and the tunnel",sum(r["in"])==15 and r["in"][30]==15,r["in"]); check("who left",r["out"][50]==14 and r["out"][20]==0 and r["out"][70]==0,r["out"])
check("everybody at the same instant is a fault, not a judgment",r["all"]==[109],r["all"]); m=[(x["minute"],x["lost"],x["n"]) for x in r["moments"]]; check("the two minutes that matter",m==[(30,False,15),(50,True,14)],m)
k=[(x["kind"],x["title"],round(x["at"]),round(x["seconds"])) for x in r["marks"]]; check("what was on",("track","Too long",2880,300) in k and ("jingle","Jingle",3180,60) in k and any(x[0]=="live" and x[3]==7200 for x in k) and ("track","After",3240,3960) in k,k)
r=curve(45,55); check("a piece of it",len(r["here"])==10 and r["out"][5]==14,(len(r["here"]),r["out"]))
l=c.get(S+"/reports/curves"); check("the live is in the list",any(x["kind"]=="live" and x["title"]=="Dj Curve" and datetime.datetime.fromisoformat(x["from"])==start for x in l["rows"]),l["rows"][:3])
curve(0,800); check("more than twelve hours are refused",c.status==400,c.status); c.get(R+"?from=x&to=y"); check("and what is not a time",c.status==400,c.status)
c.get(R+"?episode=999999999"); check("an episode of nobody does not exist",c.status==404,c.status)
k=C(); k.get(R+"?episode=1"); a=k.status; k.get(S+"/reports/curves"); check("only who sees the statistics",(a,k.status)==(401,401),(a,k.status))
t=time.time(); c.get(R+"?"+urllib.parse.urlencode({"from":at(-300),"to":at(400)})); print(f"     almost twelve hours in {time.time()-t:.2f} s")
# An episode of ten minutes: on the page it is known what was heard, from the apps only how far they got, from a download nothing.
subprocess.run("ffmpeg -v error -y -f lavfi -i sine=300:d=600 -ac 1 -b:a 32k /tmp/t157.mp3",shell=True,check=True); data=open("/tmp/t157.mp3","rb").read()
pod=c.post(S+"/podcasts",{"title":"t157","source":"manual","is_enabled":True})["id"]; e=c.post(f"{S}/podcasts/{pod}/episodes",{"title":"t157 episode"})["id"]; c.post(f"{S}/podcasts/{pod}/episodes/{e}/audio?name=t157.mp3&id=t157-{time.time_ns()}&offset=0&total={len(data)}",raw=data)
r=c.get(f"{R}?episode={e}"); check("an episode nobody heard",c.status==200 and len(r["here"])==10 and r["people"]==r["pieces"]==r["whole"]==0,r)
def play(i,took,heard,long=600,client="page"): db(f"INSERT INTO episode_plays (station_id,podcast_id,episode_id,day,hash,country,client,device,asks,seconds,counted,length,took,heard,first_at,last_at) VALUES ({sid},{pod},{e},'2026-12-01','t157{i}','','{client}','desktop',1,{sum(b-a for a,b in took)},true,600,'{json.dumps(took)}','{json.dumps(heard)}','{at(0)}','{at(long/60)}')")
for i in range(18): play(i,[[0,600]],[[0,200+i]])
for i in range(18,30): play(i,[[0,600]],[[0,600]])
play(30,[[0,600]],[[0,60],[420,600]])
for i in range(31,35): play(i,[[0,300]],[],client="AntennaPod")
for i in range(35,40): play(i,[[0,600]],[],long=.1,client="Apple Podcasts")
r=c.get(f"{R}?episode={e}"); check("three groups, told apart",(r["people"],r["pieces"],r["whole"])==(31,4,5),(r["people"],r["pieces"],r["whole"]))
check("where they are",r["here"]==[31,30,30,30,12,12,12,13,13,13],r["here"]); check("the apps, at most",r["apps"]==[4]*5+[0]*5,r["apps"])
check("where they left, and the one who skipped comes in again",r["out"][3]==18 and r["out"][1]==1 and r["in"][7]==1 and sum(r["out"])==19,(r["in"],r["out"])); check("the minute where they were lost",[(x["minute"],x["lost"]) for x in r["moments"]]==[(3,True)],r["moments"])
l=c.get(S+"/reports/curves"); check("the episode is in the list",any(x["kind"]=="episode" and x["id"]==e for x in l["rows"]))
if "keep" not in sys.argv: clean(); c.delete(f"{S}/podcasts/{pod}"); c.delete(f"{S}/streamers/{dj['id']}"); db(f"DELETE FROM episode_plays WHERE podcast_id={pod}")
done()
