from lib import *
import shutil, uuid, base64
c=admin(); S="/api/stations/demo"; os.makedirs("snd",exist_ok=True)
def mk(name,title,artist,sec=20,f=440,ext="mp3",extra=[],art=False):
    p=f"snd/{name}.{ext}"
    a=["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency={f}:sample_rate=44100:duration={sec}"]
    if art:
        subprocess.run(["ffmpeg","-y","-v","error","-f","lavfi","-i","color=red:s=400x400:d=1","-frames:v","1","snd/art.png"],check=True)
        a+=["-i","snd/art.png","-map","0","-map","1","-c:v","copy","-disposition:v","attached_pic"]
    a+=["-metadata",f"title={title}","-metadata",f"artist={artist}","-metadata","TBPM=123","-metadata","copyright=(c) test",*extra,p]
    subprocess.run(a,check=True); return p
def up(p,dir="",name=None,chunk=100000,playlist=0,cl=None,base=None):
    cl=cl or c; b=open(p,"rb").read(); i=str(uuid.uuid4()); o=0; r=None
    while o<len(b):
        q=urllib.parse.urlencode({"id":i,"offset":o,"total":len(b),"name":name or os.path.basename(p),"dir":dir,"playlist":playlist})
        r=cl.req("POST",(base or S+"/media/upload")+"?"+q,raw=b[o:o+chunk]); o+=chunk
        if cl.status!=200: return r
    return r
print("== upload")
r=up(mk("one","Città però","Àlex Ünì",art=True),"Rock"); check("mp3 in parts",r.get("done") and r["media"]["title"]=="Città però" and r["media"]["art_updated_at"]>0,r); m1=r["media"]
r=up(mk("two","Kaputt","Čapek",ext="flac"),"Rock Classics"); check("flac",r.get("done"),r); m2=r["media"]
r=up(mk("three","歌","歌手",ext="ogg"),"Rock/Old"); check("non-Latin ogg",r.get("done"),r); m3=r["media"]
r=up(mk("four","曲","歌手",ext="m4a",extra=["-c:a","aac"]),"Rock/Old","50% of 100.m4a"); check("m4a with % in its name",r.get("done") and "50%" in r["media"]["path"],r); m4=r["media"]
check("non-Latin titles are different",m3["song_id"]!=m4["song_id"])
open("snd/fake.mp3","wb").write(b"fake"*500); r=up("snd/fake.mp3","Rock"); check("fake file refused",c.status==400,r); print("   ",r)
r=c.get(S+"/media?dir=Rock"); check("the fake file is not left in the storage",not any("fake" in f["path"] for f in r["files"]),r["files"])
r=up("snd/one.mp3","Rock"); check("same file: no duplicate",r["media"]["id"]==m1["id"],r)
mk("one","Another Track","Others",sec=12); r=up("snd/one.mp3","Rock"); check("same name, different file: both kept",r["media"]["path"]=="Rock/one (2).mp3",r); m5=r["media"]
r=up("snd/two.flac","../../etc","../../passwd.flac"); check("path cleaned up",".." not in r["media"]["path"],r); print("   ",r["media"]["path"]); c.post(S+"/media/batch",{"do":"delete","ids":[r["media"]["id"]]})
print("== folders")
r=c.get(S+"/media"); print("   ",[ (d["name"],d["songs"]) for d in r["dirs"]],len(r["files"]))
r=c.get(S+"/media?dir=Rock"); check("Rock does not contain Rock Classics",len(r["files"])==2 and [d["name"] for d in r["dirs"]]==["Old"],r)
r=c.get(S+"/media?q=ünì città"); check("search with accents",r["total"]==1,r["total"])
r=c.get(S+"/media?q=50%25"); check("search with %",r["total"]==1,r["total"])
c.post(S+"/media/folders",{"path":"New/Inside"},want=200); check("empty folder visible","New" in [d["name"] for d in c.get(S+"/media")["dirs"]])
print("== playlists and linked folders")
p=c.post(S+"/playlists",{"name":"Only rock","is_enabled":False},want=201); r=c.post(S+f"/playlists/{p['id']}/folders",{"path":"Rock"},want=200); check("folder linked",r["added"]==4,r)
s=c.get(S+f"/playlists/{p['id']}/songs"); check("it does not take Rock Classics",m2["id"] not in [x["media_id"] for x in s])
r=up(mk("five","Brand New","Band"),"Rock"); check("a new file gets in by itself",r["media"]["id"] in [x["media_id"] for x in c.get(S+f"/playlists/{p['id']}/songs")]); m6=r["media"]
r=c.post(S+"/media/rename",{"from":"Rock","name":"Rock 100%"},want=200); s=c.get(S+f"/playlists/{p['id']}/songs"); check("rename a folder: playlist intact",len(s)==5,len(s)); pl=c.get(S+f"/playlists/{p['id']}"); check("link updated",pl["folders"][0]["path"]=="Rock 100%",pl["folders"])
r=c.post(S+"/media/batch",{"do":"move","ids":[m6["id"]],"to":"New"},want=200); s=c.get(S+f"/playlists/{p['id']}/songs"); check("moved out: it leaves the playlist",m6["id"] not in [x["media_id"] for x in s])
r=c.post(S+"/media/rename",{"from":"Rock 100%","name":"Rock"}); r=c.post(S+"/media/batch",{"do":"move","dirs":["Rock"],"to":"Rock/Old"}); check("a folder inside itself is refused",r["failed"],r)
r=c.post(S+"/media/rescan",want=200); print("   rescan",r); check("rescan without changes",r["added"]==0 and r["removed"]==0,r)
print("== details and tags")
r=c.put(S+f"/media/{m1['id']}",{"title":"Città Changed","album":"Test's","year":"1999","cue_in":1.5,"amplify":-3},want=200); check("details saved without warnings",r["warning"]=="",r["warning"])
b=c.get(S+f"/media/{m1['id']}/audio?download=1"); open("tag.mp3","wb").write(b); j=json.loads(subprocess.run(["ffprobe","-v","error","-show_format","-show_streams","-of","json","tag.mp3"],capture_output=True,text=True).stdout); t={k.lower():v for k,v in j["format"]["tags"].items()}; print("   ",t)
check("tags written and others kept",t["title"]=="Città Changed" and t.get("tbpm")=="123" and "copyright" in t and any(x["codec_type"]=="video" for x in j["streams"]),t)
r=c.put(S+f"/media/{m1['id']}",{"cue_in":15,"cue_out":15.2}); check("impossible cue points refused",c.status==400,r)
w=c.get(S+f"/media/{m1['id']}/waveform"); check("waveform",isinstance(w,list) and len(w)>500,str(w)[:100])
png=subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=blue:s=900x700:d=1","-frames:v","1","-f","image2pipe","-c:v","png","-"],capture_output=True).stdout
r=c.req("POST",S+f"/media/{m2['id']}/art",raw=png); check("cover",c.status==200 and r["warning"]=="",r); a=c.get(f"/api/public/demo/art/{m2['unique_id']}"); check("public cover",c.headers.get("Content-Type")=="image/jpeg",c.headers)
r=c.req("POST",S+f"/media/{m2['id']}/art",raw=b"not an image"); check("fake image refused",c.status==400,r)
time.sleep(4); m=c.get(S+f"/media/{m1['id']}"); print("   loudness",m["loudness"],"peak",m["true_peak"],"cue",m["auto_cue_in"],m["auto_cue_out"],"playlist",m["playlists"])
print("== CSV")
b=c.get(S+"/media/export"); t=b.decode("utf-8-sig"); print("   ",t.split("\n")[0]); check("export",t.count("\n")>10)
csvt="id;genre;field:mood\n"+f"{m2['unique_id']};Folk;happy\nmissing;x;y\n"; r=c.req("POST",S+"/media/import",raw=csvt.encode()); check("import",r["updated"]==1 and r["missing"]==["missing"],r); m=c.get(S+f"/media/{m2['id']}"); check("title not wiped",m["title"]=="Kaputt" and m["genre"]=="Folk",m)
print("== import/export playlist")
b=c.get(S+f"/playlists/{p['id']}/export?format=m3u"); print("   ",b.decode()[:160].replace("\r\n"," | ")); n=c.post(S+"/playlists",{"name":"Imported","is_enabled":False}); r=c.req("POST",S+f"/playlists/{n['id']}/import",raw=b+b"C:\\Music\\Rock Classics\\two.flac\r\nnothere.mp3\r\n"); check("import m3u",r["found"]==5 and r["missing"]==["nothere.mp3"],r)
r=c.post(S+f"/playlists/{p['id']}/clone",want=200); check("clone",r["name"]=="Only rock (copy)" and not r["is_enabled"],r)
r=c.post(S+"/playlists",{"name":"Lineup","source":"group","members":[{"playlist_id":1,"count":2},{"playlist_id":2,"count":1}],"is_enabled":False}); check("lineup",c.status==201,r)
r=c.post(S+"/playlists",{"name":"Bad","source":"remote","remote_url":"file:///etc/passwd"}); check("remote url other than http refused",c.status==400,r)
r=c.post(S+"/playlists",{"name":"Night","is_enabled":False,"schedule":[{"start_time":2300,"end_time":200,"days":[6]}]}); check("time slot across midnight",c.status==201,r)
q=c.get(S+"/calendar?from=2026-10-19&to=2026-10-25"); n=[x for x in q if x["title"]=="Night"]; check("calendar",len(n)==1 and "T23:00" in n[0]["start"] and "T02:00" in n[0]["end"],n)
print("== deleting folders")
subprocess.run(["true"])
r=c.post(S+"/media/batch",{"do":"delete","dirs":["New","Rock Classics"]},want=200); check("delete folders",r["done"]==2,r); check("details deleted",c.get(S+f"/media/{m2['id']}") and c.status==404,c.status)
done()
