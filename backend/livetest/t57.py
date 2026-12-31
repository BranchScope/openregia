"""Advice from the statistics, on a station with a month of listening made up by t57.sql: what should be told is told, with its
numbers, and what is only chance is not."""
from lib import *
c=admin(); step=sys.argv[1]; N="t57-advice"; S=f"/api/stations/{N}"
if step=="new":
    r=c.post("/api/stations",{"name":"T57","short_name":N}); check("station",c.status in (200,201),r); a=c.get("/api/stations/demo/reports/advice"); check("too early",a["left"]<100 and a["tips"]==[] and a["needed"]==100 and not a["off"],a)
    p=c.post(S+"/playlists",{"name":"All","type":"default"}); print("STATION",r["id"],p["id"],r["media_storage_id"])
else:
    a=c.get(S+"/reports/advice"); t={(x["kind"],x["name"]):x for x in a["tips"]}; [print("   ",x) for x in a["tips"]]
    x=t.get(("song_loses","Song 7")); check("the track that makes people leave",x and x["left"]>2*x["expected"] and x["plays"]>50 and x["artist"]=="Artist 7",x)
    x=t.get(("song_keeps","Song 8")); check("the track that keeps them",x and x["left"]<x["expected"]/2,x)
    x=t.get(("genre_more","Rock")); check("the music for nine o'clock",x and x["hour"]==9 and x["day"]==-1 and .2<x["share"]<.5,x)
    check("whoever comes back at once never left",("song_loses","Song 11") not in t,t.get(("song_loses","Song 11"))); check("a restart of the server isn't a track's fault",("song_loses","Song 12") not in t)
    x=t.get(("ads","")); check("people leave during the sponsors",x and x["left"]>x["expected"]*1.4,x); check("little else",len(a["tips"])<=7,len(a["tips"]))
    c2=C(); c2.get(S+"/reports/advice"); check("not for everybody",c2.status==401,c2.status)
    t0=time.time(); c.get(S+"/reports/advice"); check("made once, then remembered",time.time()-t0<.2,time.time()-t0)
    c.delete(S+"?files=1&confirm="+N); check("gone",c.status==200,c.status)
done()
