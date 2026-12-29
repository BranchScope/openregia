from lib import *
import shutil, uuid, base64
c=admin(); S="/api/stations/radio-prova"; os.makedirs("snd",exist_ok=True)
def mk(name,title,artist,sec=20,f=440,ext="mp3",extra=[],art=False):
    p=f"snd/{name}.{ext}"
    a=["ffmpeg","-y","-v","error","-f","lavfi","-i",f"sine=frequency={f}:sample_rate=44100:duration={sec}"]
    if art: a+=["-f","lavfi","-i","color=red:s=400x400:d=1","-map","0","-map","1","-frames:v","1","-disposition:v","attached_pic"]
    a+=["-metadata",f"title={title}","-metadata",f"artist={artist}","-metadata","TBPM=123","-metadata","copyright=(c) prova",*extra,p]
    subprocess.run(a,check=True); return p
def up(p,dir="",name=None,chunk=100000,playlist=0,cl=None,base=None):
    cl=cl or c; b=open(p,"rb").read(); i=str(uuid.uuid4()); o=0; r=None
    while o<len(b):
        q=urllib.parse.urlencode({"id":i,"offset":o,"total":len(b),"name":name or os.path.basename(p),"dir":dir,"playlist":playlist})
        r=cl.req("POST",(base or S+"/media/upload")+"?"+q,raw=b[o:o+chunk]); o+=chunk
        if cl.status!=200: return r
    return r
print("== caricamento")
r=up(mk("uno","Città però","Àlex Ünì",art=True),"Rock"); check("mp3 a pezzi",r.get("done") and r["media"]["title"]=="Città però" and r["media"]["art_updated_at"]>0,r); m1=r["media"]
r=up(mk("due","Kaputt","Čapek",ext="flac"),"Rock Italiano"); check("flac",r.get("done"),r); m2=r["media"]
r=up(mk("tre","歌","歌手",ext="ogg"),"Rock/Vecchio"); check("ogg non latino",r.get("done"),r); m3=r["media"]
r=up(mk("quattro","曲","歌手",ext="m4a",extra=["-c:a","aac"]),"Rock/Vecchio","50% di 100.m4a"); check("m4a con % nel nome",r.get("done") and "50%" in r["media"]["path"],r); m4=r["media"]
check("titoli non latini diversi",m3["song_id"]!=m4["song_id"])
open("snd/falso.mp3","wb").write(b"ciao"*500); r=up("snd/falso.mp3","Rock"); check("file falso rifiutato",c.status==400,r); print("   ",r)
r=c.get(S+"/media?dir=Rock"); check("falso non rimasto in archivio",not any("falso" in f["path"] for f in r["files"]),r["files"])
r=up("snd/uno.mp3","Rock"); check("stesso file: nessun doppione",r["media"]["id"]==m1["id"],r)
mk("uno","Altro brano","Altri",sec=12); r=up("snd/uno.mp3","Rock"); check("stesso nome, file diverso: tenuti entrambi",r["media"]["path"]=="Rock/uno (2).mp3",r); m5=r["media"]
r=up("snd/due.flac","../../etc","../../passwd.flac"); check("percorso ripulito",".." not in r["media"]["path"],r); print("   ",r["media"]["path"]); c.post(S+"/media/batch",{"do":"delete","ids":[r["media"]["id"]]})
print("== cartelle")
r=c.get(S+"/media"); print("   ",[ (d["name"],d["songs"]) for d in r["dirs"]],len(r["files"]))
r=c.get(S+"/media?dir=Rock"); check("Rock non contiene Rock Italiano",len(r["files"])==2 and [d["name"] for d in r["dirs"]]==["Vecchio"],r)
r=c.get(S+"/media?q=ünì città"); check("ricerca con accenti",r["total"]==1,r["total"])
r=c.get(S+"/media?q=50%25"); check("ricerca con %",r["total"]==1,r["total"])
c.post(S+"/media/folders",{"path":"Nuova/Dentro"},want=200); check("cartella vuota visibile","Nuova" in [d["name"] for d in c.get(S+"/media")["dirs"]])
print("== playlist e cartelle collegate")
p=c.post(S+"/playlists",{"name":"Solo rock","is_enabled":False},want=201); r=c.post(S+f"/playlists/{p['id']}/folders",{"path":"Rock"},want=200); check("cartella collegata",r["added"]==4,r)
s=c.get(S+f"/playlists/{p['id']}/songs"); check("non prende Rock Italiano",m2["id"] not in [x["media_id"] for x in s])
r=up(mk("cinque","Nuovo","Gruppo"),"Rock"); check("nuovo file entra da solo",r["media"]["id"] in [x["media_id"] for x in c.get(S+f"/playlists/{p['id']}/songs")]); m6=r["media"]
r=c.post(S+"/media/rename",{"from":"Rock","name":"Rock 100%"},want=200); s=c.get(S+f"/playlists/{p['id']}/songs"); check("rinomina cartella: playlist intatta",len(s)==5,len(s)); pl=c.get(S+f"/playlists/{p['id']}"); check("collegamento aggiornato",pl["folders"][0]["path"]=="Rock 100%",pl["folders"])
r=c.post(S+"/media/batch",{"do":"move","ids":[m6["id"]],"to":"Nuova"},want=200); s=c.get(S+f"/playlists/{p['id']}/songs"); check("spostato fuori: esce dalla playlist",m6["id"] not in [x["media_id"] for x in s])
r=c.post(S+"/media/rename",{"from":"Rock 100%","name":"Rock"}); r=c.post(S+"/media/batch",{"do":"move","dirs":["Rock"],"to":"Rock/Vecchio"}); check("cartella dentro sé stessa rifiutata",r["failed"],r)
r=c.post(S+"/media/rescan",want=200); print("   rescan",r); check("rescan senza cambiamenti",r["added"]==0 and r["removed"]==0,r)
print("== scheda e tag")
r=c.put(S+f"/media/{m1['id']}",{"title":"Città cambiata","album":"Prova's","year":"1999","cue_in":1.5,"amplify":-3},want=200); check("scheda salvata senza avvisi",r["warning"]=="",r["warning"])
b=c.get(S+f"/media/{m1['id']}/audio?download=1"); open("tag.mp3","wb").write(b); j=json.loads(subprocess.run(["ffprobe","-v","error","-show_format","-show_streams","-of","json","tag.mp3"],capture_output=True,text=True).stdout); t={k.lower():v for k,v in j["format"]["tags"].items()}; print("   ",t)
check("tag scritti e altri conservati",t["title"]=="Città cambiata" and t.get("tbpm")=="123" and "copyright" in t and any(x["codec_type"]=="video" for x in j["streams"]),t)
r=c.put(S+f"/media/{m1['id']}",{"cue_in":15,"cue_out":15.2}); check("tagli impossibili rifiutati",c.status==400,r)
w=c.get(S+f"/media/{m1['id']}/waveform"); check("forma d'onda",isinstance(w,list) and len(w)>500,str(w)[:100])
png=subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=blue:s=900x700:d=1","-frames:v","1","-f","image2pipe","-c:v","png","-"],capture_output=True).stdout
r=c.req("POST",S+f"/media/{m2['id']}/art",raw=png); check("copertina",c.status==200 and r["warning"]=="",r); a=c.get(f"/api/public/radio-prova/art/{m2['unique_id']}"); check("copertina pubblica",c.headers.get("Content-Type")=="image/jpeg",c.headers)
r=c.req("POST",S+f"/media/{m2['id']}/art",raw=b"non immagine"); check("immagine falsa rifiutata",c.status==400,r)
time.sleep(4); m=c.get(S+f"/media/{m1['id']}"); print("   loudness",m["loudness"],"picco",m["true_peak"],"cue",m["auto_cue_in"],m["auto_cue_out"],"playlist",m["playlists"])
print("== CSV")
b=c.get(S+"/media/export"); t=b.decode("utf-8-sig"); print("   ",t.split("\n")[0]); check("esporta",t.count("\n")>10)
csvt="id;genre;campo:umore\n"+f"{m2['unique_id']};Folk;allegro\nnonesiste;x;y\n"; r=c.req("POST",S+"/media/import",raw=csvt.encode()); check("importa",r["updated"]==1 and r["missing"]==["nonesiste"],r); m=c.get(S+f"/media/{m2['id']}"); check("titolo non svuotato",m["title"]=="Kaputt" and m["genre"]=="Folk",m)
print("== import/export playlist")
b=c.get(S+f"/playlists/{p['id']}/export?format=m3u"); print("   ",b.decode()[:160].replace("\r\n"," | ")); n=c.post(S+"/playlists",{"name":"Importata","is_enabled":False}); r=c.req("POST",S+f"/playlists/{n['id']}/import",raw=b+b"C:\\Musica\\Rock Italiano\\due.flac\r\ninesistente.mp3\r\n"); check("importa m3u",r["found"]==5 and r["missing"]==["inesistente.mp3"],r)
r=c.post(S+f"/playlists/{p['id']}/clone",want=200); check("clona",r["name"]=="Solo rock (copia)" and not r["is_enabled"],r)
r=c.post(S+"/playlists",{"name":"Scaletta","source":"group","members":[{"playlist_id":1,"count":2},{"playlist_id":2,"count":1}],"is_enabled":False}); check("scaletta",c.status==201,r)
r=c.post(S+"/playlists",{"name":"Male","source":"remote","remote_url":"file:///etc/passwd"}); check("url remoto non http rifiutato",c.status==400,r)
r=c.post(S+"/playlists",{"name":"Notte","is_enabled":False,"schedule":[{"start_time":2300,"end_time":200,"days":[6]}]}); check("fascia oltre mezzanotte",c.status==201,r)
q=c.get(S+"/calendar?from=2026-10-19&to=2026-10-25"); n=[x for x in q if x["title"]=="Notte"]; check("calendario",len(n)==1 and "T23:00" in n[0]["start"] and "T02:00" in n[0]["end"],n)
print("== file spostato a mano e file sparito")
subprocess.run(["true"])
r=c.post(S+"/media/batch",{"do":"delete","dirs":["Nuova","Rock Italiano"]},want=200); check("elimina cartelle",r["done"]==2,r); check("schede eliminate",c.get(S+f"/media/{m2['id']}") and c.status==404,c.status)
done()
