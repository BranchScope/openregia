"""What is written inside the files: the details, the words of a song and the cover, in files of each kind, read back with
another program. And a second reading, which has to give the same things again."""
from lib import *
import base64, os, subprocess, tempfile, uuid
from mutagen import File
from mutagen.flac import FLAC, Picture
from mutagen.id3 import ID3, USLT, TSRC, APIC, TXXX
from mutagen.mp4 import MP4, MP4Cover
c=admin(); S="/api/stations/1"; D=tempfile.mkdtemp()
def ff(*a): subprocess.run(["ffmpeg","-v","error","-y",*a],check=True)
def jpg(color,f): ff("-f","lavfi","-i",f"color={color}:s=400x400:d=0.1","-frames:v","1",f); return open(f,"rb").read()
RED,BLUE=jpg("red",D+"/r.jpg"),jpg("blue",D+"/b.jpg")
def sound(ext):
    f=f"{D}/t129 {ext}.{ext}"; codec={"m4a":"aac","opus":"libopus","ogg":"libvorbis","flac":"flac","wav":"pcm_s16le","mp3":"libmp3lame","aiff":"pcm_s16be","wma":"wmav2","aac":"aac"}[ext]
    ff("-f","lavfi","-i","sine=440:d=6","-c:a",codec,*(["-write_id3v2","1"] if ext=="aiff" else []),"-metadata","title=First","-metadata","artist=One","-metadata","album=Old album","-metadata","date=2011-05-06",f)
    if ext=="mp3":
        t=ID3(f); t.add(USLT(encoding=3,lang="eng",desc="",text="old words\nsecond line")); t.add(TSRC(encoding=3,text="ITOLD1100001")); t.add(APIC(encoding=0,mime="image/jpeg",type=3,desc="",data=RED)); t.save(f,v2_version=3)
    elif ext=="m4a":
        t=MP4(f); t["\xa9lyr"]="old words\nsecond line"; t["covr"]=[MP4Cover(RED,MP4Cover.FORMAT_JPEG)]; t.save()
    elif ext in ("flac","opus","ogg"):
        t=File(f); t["lyrics"]="old words\nsecond line"; t["isrc"]="ITOLD1100001"; p=Picture(); p.type,p.mime,p.width,p.height,p.depth,p.data=3,"image/jpeg",400,400,24,RED
        if ext=="flac": t.add_picture(p)
        else: t["metadata_block_picture"]=base64.b64encode(p.write()).decode()
        t.save()
    return f
def inside(b,ext):
    """What another program finds: title, words, ISRC, covers, date."""
    f=D+"/back."+ext; open(f,"wb").write(b); t=File(f) if ext in WRITES else None; one=lambda *k: next((str(t[x][0] if isinstance(t[x],list) else t[x]) for x in k if t is not None and t.tags is not None and x in t),"")
    if ext=="mp3":
        t=ID3(f); w=[str(x) for x in t.getall("USLT")]; return dict(title=str(t.get("TIT2","")),words=w,isrc=str(t.get("TSRC","")),covers=[x.data for x in t.getall("APIC")],date=str(t.get("TDRC","")),more=[k for k in t if k.startswith("TXXX") and ("lyr" in k.lower() or "uslt" in k.lower())])
    if ext=="m4a": return dict(title=one("\xa9nam"),words=[str(x) for x in t.get("\xa9lyr",[])],isrc=one("----:com.apple.iTunes:ISRC"),covers=[bytes(x) for x in t.get("covr",[])],date=one("\xa9day"),more=[])
    if ext in ("flac","opus","ogg"): return dict(title=one("title"),words=list(t.get("lyrics",[])),isrc=one("isrc"),covers=[x.data for x in t.pictures] if ext=="flac" else [Picture(base64.b64decode(x)).data for x in t.get("metadata_block_picture",[])],date=one("date"),more=[k for k in t.keys() if "lyr" in k.lower() and k.lower()!="lyrics"])
    return dict(title="",words=[],isrc="",covers=[],date="",more=[])
def color(b):
    if not b: return ""
    p=subprocess.run(["ffmpeg","-v","error","-i","-","-vf","scale=1:1","-frames:v","1","-f","rawvideo","-pix_fmt","rgb24","-"],input=b,capture_output=True).stdout
    return "red" if p[0]>p[2] else "blue"
def up(f):
    b=open(f,"rb").read(); return c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":os.path.basename(f),"dir":"t129"}),raw=b)
c.put(S,{"broadcast":{**c.get(S)["broadcast"],"write_tags":True}})
clean=lambda: c.post(S+"/media/batch",{"do":"delete","ids":[m["id"] for m in c.get(S+"/media?dir=t129")["files"]]}); clean()
WRITES={"mp3","m4a","flac","opus","ogg"}
for ext in ("mp3","m4a","flac","opus","ogg","wav","aiff","aac","wma"):
    r=up(sound(ext)); time.sleep(1); l=[m for m in c.get(S+"/media?dir=t129")["files"] if m["path"].endswith("."+ext)]
    check(f"{ext}: it is in the library",len(l)==1,(c.status,r)); 
    if not l: continue
    i=l[0]["id"]; M=f"{S}/media/{i}"; get=lambda: c.get(M); audio=lambda: c.req("GET",M+"/audio?download=1"); m=get(); m=m.get("media",m)
    w=ext in WRITES
    if w: check(f"{ext}: words and cover are read from the file",m["lyrics"].startswith("old words") and m["art_updated_at"]>0,(m["lyrics"],m["art_updated_at"]))
    r=c.put(M,{"title":"Second"}); check(f"{ext}: a new title, without a warning",c.status==200 and not r.get("warning"),r)
    x=inside(audio(),ext)
    if w:
        check(f"{ext}: the title is in the file",x["title"]=="Second",x["title"]); check(f"{ext}: the words are still there, once, where the other programs look",[s.startswith("old words") for s in x["words"]]==[True] and not x["more"],(x["words"],x["more"]))
        check(f"{ext}: the cover is still there",[color(b) for b in x["covers"]]==["red"],len(x["covers"])); check(f"{ext}: and so is the whole date",x["date"].startswith("2011-05-06"),x["date"])
    r=c.put(M,{"lyrics":"new words","isrc":"ITNEW2200002"}); check(f"{ext}: new words",c.status==200 and not r.get("warning"),r); x=inside(audio(),ext)
    if w: check(f"{ext}: only the new ones are in the file",x["words"]==["new words"] and not x["more"],(x["words"],x["more"])); check(f"{ext}: and the new ISRC",x["isrc"]==("" if ext=="m4a" else "ITNEW2200002"),x["isrc"]) # an M4A has no place for it
    r=c.put(M,{"lyrics":"","isrc":""}); x=inside(audio(),ext)
    if w: check(f"{ext}: words and ISRC taken away leave the file too",not "".join(x["words"]) and not x["isrc"] and not x["more"],x)
    r=c.req("POST",M+"/art",raw=BLUE); check(f"{ext}: another cover",c.status==200 and not r.get("warning"),r); x=inside(audio(),ext)
    if w: check(f"{ext}: it takes the place of the old one",[color(b) for b in x["covers"]]==["blue"],[color(b) for b in x["covers"]])
    r=c.delete(M+"/art"); check(f"{ext}: the cover taken away",c.status==200,r); x=inside(audio(),ext); m=get(); m=m.get("media",m); check(f"{ext}: is nowhere",not x["covers"] and not m["art_updated_at"],(len(x["covers"]),m["art_updated_at"]))
    r=c.req("POST",M+"/art",raw=BLUE); r=c.put(M,{"title":"Third è","artist":"Ada, Bea","album":"New album","year":"1999","genre":"Folk","lyrics":"la la\nlà","isrc":"ITNEW2200002"}); b=audio(); f=f"{D}/again {ext}.{ext}"; open(f,"wb").write(b); up(f); time.sleep(1)
    l=[m for m in c.get(S+"/media?dir=t129")["files"] if "/again" in m["path"] and m["path"].endswith("."+ext)]; n=l[0] if l else {}
    want={"title":"Third è","artist":"Ada, Bea","album":"New album","year":"1999","genre":"Folk"}; got={k:n.get(k) for k in want}; check(f"{ext}: read again from the beginning, the file says the same",got==want,got)
    if w: n=c.get(f"{S}/media/{n['id']}"); n=n.get("media",n); check(f"{ext}: with words, cover and ISRC",n["lyrics"]=="la la\nlà" and n["art_updated_at"]>0 and n["isrc"]==("" if ext=="m4a" else "ITNEW2200002"),(n["lyrics"],n["art_updated_at"],n["isrc"]))
# The cover taken away by mistake.
m=[m for m in c.get(S+"/media?dir=t129")["files"] if m["path"].endswith("t129 mp3.mp3")][0]; M=f"{S}/media/{m['id']}"; art=lambda: color(C().req("GET",f"/api/public/demo/art/{m['unique_id']}"))
c.req("POST",M+"/art",raw=RED); time.sleep(1); check("the cover is on the page",art()=="red",art()); c.delete(M+"/art"); check("taken away",not c.get(M).get("art_updated_at"),0)
x=c.req("GET",M+"/audio?download=1"); check("and not in the file",not inside(x,"mp3")["covers"],0)
def back(target):
    a=next((x for x in c.get(S+"/activity?limit=10")["rows"] if x["target"]==target and x["can_undo"]),None); return a and (c.post(f"/api/changes/{a['change']}/undo",{}),c.status)[1]
check("an undo brings it back",back("Third è")==200,c.status); time.sleep(2); m2=c.get(M); m2=m2.get("media",m2); check("on the page",art()=="red" and m2["art_updated_at"]>0,(art(),m2["art_updated_at"]))
x=inside(c.req("GET",M+"/audio?download=1"),"mp3"); check("and in the file",[color(b) for b in x["covers"]]==["red"],len(x["covers"]))
# The pictures of everything else: each change is in the activity, and goes back.
d=c.post(S+"/streamers",{"username":"t129","display_name":"T129 DJ","password":"secret999"}); p=c.post(S+"/podcasts",{"title":"T129 podcast","description":"x","language":"en"}); w=c.post(S+"/shows",{"name":"T129 show"}); e=c.post(f"{S}/podcasts/{p['id']}/episodes",{"title":"T129 episode"})
PUB="/api/public/demo"; pic=lambda u: (lambda b: color(b) if isinstance(b,bytes) and c.status==200 else "")(c.req("GET",u))
for what,put,name in (("the photo of a DJ",f"{S}/streamers/{d['id']}/art","T129 DJ"),("the cover of a podcast",f"{S}/podcasts/{p['id']}/art","T129 podcast"),("the cover of an episode",f"{S}/podcasts/{p['id']}/episodes/{e['id']}/art","T129 episode"),("the picture of a show",f"{S}/shows/{w['id']}/art","T129 show"),("the logo",S+"/branding/logo",c.get(S)["name"])):
    c.req("POST",put,raw=RED); check(f"{what}: uploaded",c.status==200,c.status); c.req("POST",put,raw=BLUE); a=[x for x in c.get(S+"/activity?limit=4")["rows"] if x["target"]==name]; check(f"{what}: both are in the activity",len(a)>=2 and a[0]["can_undo"],a[:2])
    check(f"{what}: goes back",back(name)==200,c.status)
c.req("POST",S+"/branding/logo",raw=RED); c.delete(S+"/branding/logo"); check("the logo taken away",c.status==200 and not c.get(S)["branding"]["logo"],c.status); check("comes back",back(c.get(S)["name"])==200 and c.get(S)["branding"]["logo"]!="",c.get(S)["branding"]["logo"]); check("with its picture",pic(PUB+"/branding/logo")=="red",c.status)
c.delete(S+"/branding/logo"); c.delete(f"{S}/streamers/{d['id']}"); c.delete(f"{S}/podcasts/{p['id']}"); c.delete(f"{S}/shows/{w['id']}")
clean(); done()
