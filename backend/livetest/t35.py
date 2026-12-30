"""Moving from AzuraCast, with a backup made here in the same shape as its own: tar.gz, tar.zst and zip."""
from lib import *
import io, os, subprocess, tarfile, zipfile, base64, hashlib
import argon2.low_level as A

D="/tmp/az"; os.makedirs(D,exist_ok=True); MEDIA="var/azuracast/stations/old_radio/media/"
def song(n,title,artist):
    f=f"{D}/{n}.mp3"; subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"sine=f={300+n*40}:d=12","-metadata","title="+title,"-metadata","artist="+artist,f],check=True); return open(f,"rb").read()
files={MEDIA+"a.mp3":song(1,"One","Ann"),MEDIA+"news/b.mp3":song(2,"Two","Bob"),MEDIA+"jingles/j.mp3":song(3,"Jingle","Radio"),MEDIA+".albumart/x.jpg":b"x","var/azuracast/stations/old_radio/recordings/dj/r.mp3":b"r","../../../../evil.mp3":b"x"}
salt=os.urandom(16); h=A.hash_secret_raw(b"dj-secret-9",salt,4,65536,1,32,A.Type.ID); b64=lambda b: base64.b64encode(b).decode().rstrip("="); php=f"$argon2id$v=19$m=65536,t=4,p=1${b64(salt)}${b64(h)}"
def table(name,cols,*rows): return f"DROP TABLE IF EXISTS `{name}`;\nCREATE TABLE `{name}` (\n"+"".join(f"  `{c}` text DEFAULT NULL,\n" for c in cols.split())+"  PRIMARY KEY (`id`)\n) ENGINE=InnoDB;\nLOCK TABLES `"+name+"` WRITE;\n"+(f"INSERT INTO `{name}` VALUES\n"+",\n".join("("+",".join("NULL" if v is None else str(v) if isinstance(v,(int,float)) else "'"+v.replace("\\","\\\\").replace("'","\\'").replace("\n","\\n")+"'" for v in r)+")" for r in rows)+";\n" if rows else "")+"UNLOCK TABLES;\n"
sql="/*M!999999\\- enable the sandbox mode */\n-- MariaDB dump\n"+table("song_history","id text",*[(i,"INSERT INTO `station` VALUES (7,'x');") for i in range(3000)])+table("station","id name short_name backend_config description enable_requests request_delay request_threshold url genre timezone enable_public_page enable_streamers enable_on_demand enable_hls api_history_items media_storage_location_id is_enabled",
  (1,"Old Radio; \"the\" one","old_radio",json.dumps({"crossfade":4.5,"duplicate_prevention_time_range":90,"record_streams":True,"custom_config_top":"x = 1"}),"It's\nours",1,5,20,"https://example.com","Jazz","Europe/Rome",1,1,0,1,8,3,1))+table("storage_location","id type adapter path",(3,"station_media","local","/var/azuracast/stations/old_radio/media"))+\
table("station_media","id path title artist album isrc lyrics extra_metadata storage_location_id",(11,"a.mp3","One (fixed)","Ann",None,"ITB000000001","la\nla",'{"cue_in":1.5,"amplify":"-2 dB"}',3),(12,"news/b.mp3","Two","Bob",None,None,None,None,3),(13,"jingles/j.mp3","Jingle","Radio",None,None,None,None,3),(14,"gone.mp3","Gone","X",None,None,None,None,3))+\
table("station_playlists","id station_id name description type is_enabled play_per_songs play_per_minutes weight source include_in_requests playback_order remote_url remote_type is_jingle play_per_hour_minute remote_timeout backend_options include_in_on_demand avoid_duplicates",
  (1,1,"All","","default",1,0,0,3,"songs",1,"shuffle",None,None,0,0,0,"",1,1),(2,1,"Morning","","default",1,0,0,5,"songs",1,"sequential",None,None,0,0,0,"interrupt",0,1),(3,1,"Jingles","","once_per_x_songs",1,4,0,3,"songs",0,"shuffle",None,None,1,0,0,"",0,0),(4,1,"Relay","","default",0,0,0,3,"remote_url",0,"shuffle","https://example.com/x.mp3","stream",0,0,20,"",0,0),(5,1,"Group","","default",1,0,0,3,"playlists",0,"shuffle",None,None,0,0,0,"",0,0))+\
table("station_playlist_media","id playlist_id media_id weight folder_id",(1,1,11,1,None),(2,1,12,2,None),(3,2,12,1,None),(4,2,11,2,None),(5,3,13,1,1),(6,1,14,3,None))+table("station_playlist_folders","id station_id playlist_id path",(1,1,3,"jingles"))+\
table("station_schedules","id playlist_id streamer_id start_time end_time start_date end_date days loop_once",(1,2,None,700,930,None,None,"1,2,3,4,5",0),(2,None,1,2200,100,"2026-12-01","2027-06-30","5,6",0))+\
table("station_streamers","id station_id streamer_username streamer_password comments is_active display_name enforce_schedule",(1,1,"dj_anna",php,"",1,"Anna",0),(2,1,"dj_old","$2y$10$aaaaaaaaaaaaaaaaaaaaaa","",1,"Old",0))+\
table("station_mounts","id station_id name is_default enable_autodj autodj_format autodj_bitrate is_visible_on_public_pages display_name max_listener_duration",(1,1,"/radio.mp3",1,1,"mp3",192,1,"",7200),(2,1,"/low.aac",0,1,"aac",64,1,"Low",0))+table("station_hls_streams","id station_id name format bitrate",(1,1,"aac_hifi","aac",256))
def tar(mode):
    b=io.BytesIO(); t=tarfile.open(fileobj=b,mode=mode)
    for n,x in list(files.items())+[("tmp/azuracast_backup_mariadb/db.sql",sql.encode())]: i=tarfile.TarInfo(n); i.size=len(x); i.mtime=1700000000; t.addfile(i,io.BytesIO(x))
    t.close(); return b.getvalue()
def zipped():
    b=io.BytesIO(); z=zipfile.ZipFile(b,"w",zipfile.ZIP_DEFLATED)
    for n,x in list(files.items())+[("tmp/azuracast_backup_mariadb/db.sql",sql.encode())]: z.writestr(n,x)
    z.close(); return b.getvalue()
def zst(): open("/tmp/az/b.tar","wb").write(tar("w")); subprocess.run(["zstd","-q","-f","/tmp/az/b.tar","-o","/tmp/az/b.tzst"],check=True); return open("/tmp/az/b.tzst","rb").read()
c=admin(); U="/api/system/azuracast"
def wait():
    for _ in range(120):
        m=c.get(U)
        if not m["running"]: return m
        time.sleep(1)
print("== what is refused")
for what,b in (("a text",b"hello there"),("a zip of something else",(lambda b:(zipfile.ZipFile(b,"w").writestr("a.txt","x"),b.getvalue())[1])(io.BytesIO())),("a cut backup",tar("w:gz")[:40000])):
    r=c.req("POST",U,raw=b); check(what,c.status==400,r); check("  and nothing hangs",not c.get(U)["running"])
print("== moving")
for how,b in (("tar.gz",tar("w:gz")),("zip",zipped()),("tar.zst",zst())):
    r=c.req("POST",U,raw=b); check(how,c.status==200,r); m=wait(); s=m["stations"][0] if m["stations"] else {}; check("  arrived",m["error"]=="" and (s.get("tracks"),s.get("missing"),s.get("playlists"),s.get("slots"),s.get("djs"),s.get("mounts"))==(3,1,5,2,2,2),m)
    check("  notes: code, passwords, groups",len(s["notes"])==3,s["notes"]); S=f"/api/stations/{s['id']}"
    st=c.get(S); check("  the station",st["name"]=='Old Radio; "the" one' and st["description"]=="It's\nours" and st["timezone"]=="Europe/Rome" and st["broadcast"]["crossfade_seconds"]==4.5 and st["broadcast"]["duplicate_window"]==90 and st["request_threshold"]==20,st)
    pl={p["name"]:p for p in c.get(S+"/playlists")}; check("  playlists",set(pl)=={"All","Morning","Jingles","Relay","Group"} and pl["Jingles"]["is_jingle"] and pl["Jingles"]["per_songs"]==4 and pl["Morning"]["interrupt"] and pl["Morning"]["order"]=="sequential" and pl["Relay"]["source"]=="remote" and not pl["Group"]["is_enabled"],pl)
    x=pl["Morning"]["schedule"][0]; check("  its hours",(x["start_time"],x["end_time"],x["days"])==(700,930,[1,2,3,4,5]),x)
    t=c.get(f"{S}/playlists/{pl['Morning']['id']}/media"); t=t.get("rows",t) if isinstance(t,dict) else t; check("  in the order of before",[y.get("title") or y["media"]["title"] for y in t][:2]==["Two","One (fixed)"],t)
    check("  jingles come from their folder",pl["Jingles"]["num_songs"]==1 and pl["Jingles"]["folders"][0]["path"]=="jingles",pl["Jingles"])
    d=c.get(S+"/streamers"); check("  DJs",{y["username"] for y in d}=={"dj_anna","dj_old"} and [y for y in d if y["username"]=="dj_anna"][0]["schedule"][0]["end_date"]=="2027-06-30",d)
    mo={y["name"]:y for y in c.get(S+"/mounts")}; check("  same addresses for the listeners",set(mo)=={"radio.mp3","low.aac"} and mo["radio.mp3"]["max_listener_hours"]==2,mo)
    f=[y for d_ in ("",) for y in c.get(S+"/media?per_page=50&dir="+d_)["files"]]; a=[y for y in f if y["path"]=="a.mp3"][0]; full=c.get(f"{S}/media/{a['id']}"); full=full.get("media",full); check("  what was corrected there stays",full["title"]=="One (fixed)" and full["isrc"]=="ITB000000001" and full["cue_in"]==1.5 and full["amplify"]==-2 and "la\nla" in full["lyrics"],full)
    if how=="tar.gz":
        c.post(S+"/start",{}); time.sleep(5); check("  it goes on air",c.get(S+"/overview")["status"]["running"]); short=st["short_name"]
        p=subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=d=5","-c:a","libmp3lame","-f","mp3","-content_type","audio/mpeg",f"icecast://dj_anna:dj-secret-9@{HOST}:8000/{short}"],capture_output=True,text=True,timeout=40); check("  the DJ enters with the old password",p.returncode==0,p.stderr[-300:])
        p=subprocess.run(["ffmpeg","-v","error","-re","-f","lavfi","-i","sine=d=3","-c:a","libmp3lame","-f","mp3","-content_type","audio/mpeg",f"icecast://dj_anna:wrong-one@{HOST}:8000/{short}"],capture_output=True,text=True,timeout=40); check("  not with another",p.returncode!=0)
    else: check("  the name was taken: another address",st["short_name"]!=short,st["short_name"])
    c.delete(f"{S}?confirm={st['short_name']}&files=1") if how!="tar.gz" else None
c.delete(f"/api/stations/{[z['id'] for z in c.get('/api/stations') if z['short_name']==short][0]}?confirm={short}&files=1")
real=os.environ.get("AZURA_BACKUP")
if real: r=c.req("POST",U,raw=open(real,"rb").read()); check("a real one",c.status==200,r); m=wait(); print(json.dumps(m,indent=1,ensure_ascii=False)); [c.delete(f"/api/stations/{s['id']}?confirm={c.get('/api/stations/%d'%s['id'])['short_name']}&files=1") for s in m["stations"]]
done()
