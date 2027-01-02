"""Everything about a track: how many times, who stayed, what people said, its words and the other versions. What only the history remembers too."""
from lib import *
import uuid
c=admin(); db=Pg(); NAME="t180"; c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); I=c.post("/api/stations",{"name":NAME})["id"]; S=f"/api/stations/{I}"; c.put(S,{"timezone":"Europe/Rome","enable_requests":True})
for p in c.get(S+"/playlists"): c.delete(f"{S}/playlists/{p['id']}") # only what is written here goes on air
subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","sine=440:d=12:r=44100","-b:a","96k","/tmp/t180.mp3"],check=True)
def up(name,title,artist,hz=440,**k):
    f=f"/tmp/t180-{name}.mp3"; subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine={hz}:d=12:r=44100","-b:a","96k","-metadata",f"title={title}","-metadata",f"artist={artist}",*[y for a,b in k.items() for y in ("-metadata",f"{a}={b}")],f],check=True); b=open(f,"rb").read()
    r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name+".mp3","dir":""}),raw=b); return (r.get("media") or r)["id"]
RAIN=up("rain","Blue Rain","Anna",album="Weather"); LIVE=up("live","Blue Rain (Live)","Anna",550); OTHER=up("other","Blue Rain","Marco",660); SUN=up("sun","Yellow Sun","Anna",770)
m=c.get(f"{S}/media/{RAIN}"); K=m["song_id"]; get=lambda r,who=c: who.get(f"{S}/tracks/{r}")
print("== never on air"); v=get(RAIN); n=v["numbers"]
check("it is the one",v["track"]["title"]=="Blue Rain" and v["track"]["media"]["id"]==RAIN and v["track"]["album"]=="Weather",v["track"]); check("nothing to count",n["plays"]==0 and n["first"] is None and n["stay"] is None and n["list"]==[] and sum(n["hours"])==0,n)
why={x["id"]:(x["why"],x["version"]) for x in v["versions"]}; check("the same song, and the same title by others",why.get(LIVE,("",))[0]=="artist" and why.get(OTHER,("",))[0]=="title" and SUN not in why,why); check("it says which version",why[LIVE][1].lower()=="live",why); check("no words",v["words"] is None)
print("== on air for ten days"); day="date_trunc('day',now() at time zone 'Europe/Rome') at time zone 'Europe/Rome'"; PL=c.post(S+"/playlists",{"name":"Evening"})["id"]; c.post(f"{S}/playlists/{PL}/songs",{"ids":[RAIN]})
def play(song,title,artist,media,d,h,long,stay): # who leaves halfway, who stays, who arrives meanwhile
    at=f"{day}-interval '{d} days'+interval '{h} hours'"; db(f"INSERT INTO song_histories (station_id,started_at,ended_at,song_id,media_id,playlist_id,relayed,title,artist,album,duration,visible,host,listeners_start,listeners_end) VALUES ({I},{at},{at}+interval '{long} seconds','{song}',{media or 'NULL'},{PL if media else 'NULL'},'','{title}','{artist}','',{long},true,false,{stay+1},{stay})")
    for k in range(stay+2):
        a,b=(at+"-interval '60 seconds'",at+f"+interval '{long/2 if k==0 else long+60} seconds'") if k<=stay else (at+"+interval '30 seconds'",at+f"+interval '{long+60} seconds'")
        db(f"INSERT INTO listeners (station_id,mount,kind,ip,hash,user_agent,client,os,device,country,region,city,started_at,ended_at,bytes) VALUES ({I},'/radio.mp3','','','t180-{song[:4]}-{d}-{h}-{k}','','','','desktop','','','',{a},{b},0)")
for d in range(1,11): play(K,"Blue Rain","Anna",RAIN,d,21,200,3); play(c.get(f"{S}/media/{SUN}")["song_id"],"Yellow Sun","Anna",SUN,d,9,200,9)
play("0"*31+"a","Gone Away","Nobody",None,3,15,180,2)
v=get(RAIN); n=v["numbers"]; check("ten times, at nine in the evening",n["plays"]==10 and n["hours"][21]==10 and sum(n["hours"])==10,(n["plays"],n["hours"])); check("the months add up",sum(x["plays"] for x in n["months"])==10 and len(n["months"]) in (1,2),n["months"])
check("how long it was listened to",abs(n["seconds"]-10*(100+3*200+170))<60,n["seconds"]); check("and on average by how many",abs(n["seconds"]/n["air"]-4.35)<.1,n["seconds"]/max(n["air"],1)); check("each time, with its playlist",len(n["list"])==10 and n["list"][0]["source"]=="Evening" and n["list"][0]["listeners_start"]==4 and n["list"][0]["listeners_end"]==3,n["list"][0]); check("the playlists it is in",[x["name"] for x in v["playlists"]]==["Evening"],v["playlists"])
s=n["stay"]; check("who was there when it began",s and s["people"]==40 and s["plays"]==10 and s["joined"]==10,s); check("one in four left halfway",s["left"][0]==1 and abs(s["left"][-1]-.75)<.001 and s["left"][9]==1 and s["left"][11]==.75,s["left"]); check("next to the other tracks",len(s["usual"])==len(s["left"]) and abs(s["usual"][-1]-92/103)<.001,s["usual"])
print("== what people said"); [db(f"INSERT INTO song_votes (station_id,song_id,ip_hash,value,title,artist,created_at) VALUES ({I},'{K}','h{i}',{x},'Blue Rain','Anna',now())") for i,x in enumerate((1,1,1,-1))]
rows=json.dumps([{"place":2,"song_id":K,"title":"Blue Rain","artist":"Anna"}]); [db(f"INSERT INTO chart_weeks (station_id,made_at,rows) VALUES ({I},now()-interval '{7*w} days','{rows.replace('2',str(p),1)}')") for w,p in ((1,5),(2,2),(3,4))]
n=get(RAIN)["numbers"]; check("the votes",(n["likes"],n["dislikes"])==(3,1),n); check("its places in the chart, the last first",n["best"]==2 and n["weeks"]==3 and [x["place"] for x in n["chart"]]==[5,2,4],n["chart"])
print("== its words"); c.put(f"{S}/media/{RAIN}",{**m,"lyrics":"[00:01.50]Falling down\n[00:04.00]On my town"}); w=get(RAIN)["words"]; check("with their times",w and not w["found"] and [(x["at"],x["text"]) for x in w["lines"]]==[(1.5,"Falling down"),(4,"On my town")],w)
c.put(f"{S}/media/{RAIN}",{**m,"lyrics":"Falling down\nOn my town"}); w=get(RAIN)["words"]; check("or without",w and w["lines"]==[] and w["text"]=="Falling down\nOn my town",w)
print("== by another name, and by nobody"); check("from the song",get(K)["track"]["media"]["id"]==RAIN); g=get("0"*31+"a"); check("the one that is gone: what the history knows",g["track"]["media"] is None and g["track"]["title"]=="Gone Away" and g["numbers"]["plays"]==1 and g["versions"]==[],g["track"])
c.put(f"{S}/media/{RAIN}",{**m,"title":"Blue Rain, again"}); n=get(RAIN)["numbers"]["plays"]; check("with a new name it keeps its past",n in (10,11),n) # it may be on air by now
for r in ("999999","f"*32,"abc","-1","1%20OR%201"): get(r); check("no track "+r[:12],c.status==404,c.status)
print("== who may see what"); o=c.post("/api/stations",{"name":"t180b"}); c.get(f"/api/stations/{o['id']}/tracks/{K}"); check("another station knows nothing of it",c.status==404,c.status); c.delete("/api/stations/t180b?confirm=t180b&files=1")
role=c.post("/api/roles",{"name":"T180","global":[],"stations":[{"station_id":I,"actions":["view"]}]}); lia=c.post("/api/users",{"email":"t180@example.test","name":"Lia","password":"long enough 180","role_ids":[role["id"]]}); u=C(); u.post("/api/auth/login",{"email":"t180@example.test","password":"long enough 180"}); x=get(RAIN,u); check("without the statistics, no numbers",u.status==200 and x["numbers"] is None and x["track"]["title"].startswith("Blue Rain"),(u.status,x))
c.delete(f"/api/users/{lia['id']}"); c.delete(f"/api/roles/{role['id']}")
c.delete(f"/api/stations/{NAME}?confirm={NAME}&files=1"); done()
