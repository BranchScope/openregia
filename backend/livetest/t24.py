"""More than one artist for a track: read from the files, written by hand, found and counted one by one."""
import subprocess,uuid,urllib.parse,time,re
from lib import *
c=admin(); S="/api/stations/1"; bad=[0,0]
def check(name,ok,info=""):
    bad[0 if ok else 1]+=1; print("  ok" if ok else "  FAILED",name,"" if ok else str(info)[:400])
def wait(f,s=30):
    for _ in range(s*2):
        r=f()
        if r: return r
        time.sleep(.5)
def ff(*a): subprocess.run(["ffmpeg","-v","error","-y",*a],check=True)
def upload(p,name):
    b=open(p,"rb").read(); c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":""}),raw=b)
def song(t): return wait(lambda: next((m for m in c.get(S+"/media?"+urllib.parse.urlencode({"q":t})).get("files",[]) if m["title"]==t),None))
def frame(id,body): return id.encode()+bytes([(len(body)>>21)&127,(len(body)>>14)&127,(len(body)>>7)&127,len(body)&127,0,0])+body

print("== read from the files")
ff("-f","lavfi","-i","sine=f=300:d=20","-metadata","title=Two in a FLAC","-metadata","artist=Mina;Celentano","/tmp/two.flac"); upload("/tmp/two.flac","two.flac")
m=song("Two in a FLAC"); check("FLAC",m and m["artists"]==["Mina","Celentano"] and m["artist"]=="Mina, Celentano",m)
ff("-f","lavfi","-i","sine=f=310:d=20","-metadata","title=Guest","-metadata","artist=Mina feat. Celentano","/tmp/guest.mp3"); upload("/tmp/guest.mp3","guest.mp3")
g=song("Guest"); check("a guest in the line",g and g["artists"]==["Mina","Celentano"] and g["artist"]=="Mina feat. Celentano",g)
ff("-f","lavfi","-i","sine=f=320:d=20","-map_metadata","-1","-id3v2_version","0","-write_id3v1","0","/tmp/bare.mp3")
tag=frame("TIT2",b"\x03Two in an MP3")+frame("TPE1",b"\x03Mina\x00Celentano")+frame("TXXX",b"\x03ARTISTS\x00Mina\x00Adriano Celentano\x00Lucio Battisti"); n=len(tag)
open("/tmp/two.mp3","wb").write(b"ID3\x04\x00\x00"+bytes([(n>>21)&127,(n>>14)&127,(n>>7)&127,n&127])+tag+open("/tmp/bare.mp3","rb").read()); upload("/tmp/two.mp3","two.mp3")
x=song("Two in an MP3"); check("MP3 with a list inside",x and x["artists"]==["Mina","Adriano Celentano","Lucio Battisti"],x)

def made(name,title,artist,*more):
    ff("-f","lavfi","-i",f"sine=f={330+len(name)}:d=20","-metadata","title="+title,"-metadata","artist="+artist,*more,"/tmp/"+name); upload("/tmp/"+name,name); return song(title)
y=made("a.flac","Acqua (feat. Celentano, Battisti & Tyler, The Creator) [Live]","Mina"); check("the guests in the title",y and y["artist"]=="Mina" and y["artists"]==["Mina","Celentano","Battisti","Tyler, The Creator"],y)
z=made("b.mp3","Fuoco","Mina, Celentano"); check("a comma between two artists",z and z["artists"]==["Mina","Celentano"] and z["artist"]=="Mina, Celentano",z)
w=made("cc.flac","Terra","Black Bird, White Bird","-metadata","ARTISTS=Black Bird, White Bird"); check("the list of the file counts more",w and w["artists"]==["Black Bird, White Bird"],w)

print("== written by hand")
r=c.put(f"{S}/media/{z['id']}",{"title":"Fuoco (ft. Battisti)"}); check("a guest in a new title",r.get("media",r)["artists"]==["Mina","Celentano","Battisti"],r)
r=c.put(f"{S}/media/{y['id']}",{"artists":["Mina"],"artist":"Mina"}); check("taken off by hand",r.get("media",r)["artists"]==["Mina"],r); r=c.put(f"{S}/media/{y['id']}",{"genre":"Pop"}); check("and it stays off",r.get("media",r)["artists"]==["Mina"],r)
def put(id,b): r=c.put(f"{S}/media/{id}",b); return r.get("media",r)
r=put(g["id"],{"artists":["Mina","Celentano","AC/DC"]}); check("only the list",r["artist"]=="Mina, Celentano, AC/DC",r)
r=put(g["id"],{"artists":["Mina","Celentano","AC/DC"],"artist":"Mina con Celentano e gli AC/DC"}); check("the list and the line",len(r["artists"])==3 and r["artist"]=="Mina con Celentano e gli AC/DC",r)
r=put(g["id"],{"artist":"Mina & Celentano"}); check("only the line",r["artists"]==["Mina & Celentano"],r)
r=put(g["id"],{"artists":["Mina"," celentano ","CELENTANO",""]}); check("no doubles, no blanks",r["artists"]==["Mina","celentano"],r)
r=c.post(S+"/media/batch",{"do":"edit","ids":[g["id"]],"fields":{"artist":"Mina ft. Celentano"}}); check("accepted",r.get("done")==1,r); r=c.get(f"{S}/media/{g['id']}"); check("many tracks at once",r["artists"]==["Mina","Celentano"],r)
r=c.get(S+"/media?q=Lucio%20Battisti"); check("found by the third one",[f["title"] for f in r["files"]]==["Two in an MP3"],r)
csv=c.get(S+"/media/export"); csv=csv.decode() if isinstance(csv,bytes) else str(csv); check("in the CSV","Mina; Adriano Celentano; Lucio Battisti" in csv,csv[:300])

print("== on air and in the charts")
c.post(f"{S}/media/{x['id']}/queue?when=now"); now=lambda: (c.get("/api/public/demo/nowplaying").get("now") or {})
check("on air with all of them",wait(lambda: now().get("artists")==["Mina","Adriano Celentano","Lucio Battisti"],25),now())
r=c.get(S+"/reports/artists?sort=plays&limit=200"); names={a["name"]:a for a in r["rows"]}; check("each one counts",all(n in names for n in ("Mina","Adriano Celentano","Lucio Battisti")),list(names)[:20])
r=c.get(S+"/reports/artists?format=csv"); check("the chart as a CSV",b"Lucio Battisti" in (r if isinstance(r,bytes) else str(r).encode()),str(r)[:200])
for i in (m,g,x,y,z,w): c.delete(f"{S}/media/{i['id']}")
print("---",bad[0],"ok,",bad[1],"failed")
