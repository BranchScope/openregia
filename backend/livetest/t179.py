"""Posts: an episode goes to YouTube, Telegram and Mastodon together, each with its own words, and nothing leaves before the yes. The three places are pretend ones."""
from lib import *
import datetime, email.parser, email.policy, http.server, threading, uuid
c=admin(); NAME="t179"; sql=Pg(); T="http://openregia-ci-tool:9179"
for n in (NAME,"t179b"): c.delete(f"/api/stations/{n}?confirm={n}&files=1")
st=c.post("/api/stations",{"name":NAME}); I=st["id"]; S=f"/api/stations/{I}"; c.put(S,{"timezone":"Europe/Rome"}); now=lambda: datetime.datetime.now(datetime.timezone.utc)
def wait(f,s=60):
    e=time.time()+s
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(.4)
def form(h,b): # the fields and the files of a form
    m=email.parser.BytesParser(policy=email.policy.HTTP).parsebytes(b"Content-Type: "+h["Content-Type"].encode()+b"\r\n\r\n"+b); return {p.get_param("name",header="content-disposition"):(p.get_payload(decode=True) if p.get_filename() else p.get_payload(decode=True).decode()) for p in m.iter_parts()}
GOOD,BAD="179179:"+"g"*35,"179179:"+"b"*35 # as long as real ones
class Base(http.server.BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"
    def body(s): return s.rfile.read(int(s.headers.get("Content-Length") or 0))
    def say(s,j=None,code=200,**h):
        b=json.dumps(j).encode() if j is not None else b""; s.send_response(code)
        for k,v in h.items(): s.send_header(k.replace("_","-"),v)
        s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def log_message(s,*a): pass
class Tg(Base):
    got=[]; can=True; hang=False
    def do_POST(s):
        b=s.body(); _,bot,m=s.path.split("/")
        if bot!="bot"+GOOD: return s.say({"ok":False,"error_code":401,"description":"Unauthorized"},401)
        if m=="getMe": return s.say({"ok":True,"result":{"id":9}})
        if m=="getChat": return s.say({"ok":True,"result":{"id":-100179,"type":"channel","title":"Radio 179","username":"radio179"}}) if json.loads(b)["chat_id"]=="@radio179" else s.say({"ok":False,"error_code":400,"description":"Bad Request: chat not found"},400)
        if m=="getChatMember": return s.say({"ok":True,"result":{"status":"administrator","can_post_messages":Tg.can}})
        Tg.got.append((m,form(s.headers,b)))
        if Tg.hang: Tg.hang=False; s.close_connection=True; return
        s.say({"ok":True,"result":{"message_id":len(Tg.got),"chat":{"id":-100179,"username":"radio179"}}})
class Ma(Base):
    got={}; media=[]; busy=0; tries=[]
    def do_GET(s):
        if s.headers["Authorization"]!="Bearer ma-good": return s.say({"error":"The access token is invalid"},401)
        if s.path.endswith("verify_credentials"): return s.say({"acct":"radio","url":T+"/@radio"})
        if s.path.endswith("/instance"): return s.say({"configuration":{"statuses":{"max_characters":400,"characters_reserved_per_url":23},"media_attachments":{"image_size_limit":1<<24,"video_size_limit":1<<26}}})
        s.say({"id":"5"},200)
    def do_POST(s):
        b=s.body()
        if s.path=="/api/v2/media": Ma.media.append(form(s.headers,b)); return s.say({"id":"5"},202)
        k=s.headers["Idempotency-Key"]; Ma.tries.append(k)
        if Ma.busy: Ma.busy-=1; return s.say({"error":"Busy"},503)
        Ma.got.setdefault(k,json.loads(b)); s.say({"url":T+"/@radio/"+str(len(Ma.got))})
class Yt(Base):
    asked=0; yes=False; videos=[]; up={}; slow=0; gone=[]
    def do_POST(s):
        b=s.body(); f=dict(urllib.parse.parse_qsl(b.decode(errors="replace")))
        if s.path=="/auth/device/code": return s.say({"error":"invalid_client"},401) if "wrong" in f["client_id"] else s.say({"device_code":"dev-179","user_code":"ABCD-EFGH","verification_url":"https://device.example.com","expires_in":600,"interval":1})
        if s.path=="/auth/token":
            if f["grant_type"]=="refresh_token": return s.say({"access_token":"yt-key","expires_in":3600})
            Yt.asked+=1; return s.say({"access_token":"yt-key","refresh_token":"yt-refresh-179","expires_in":3600}) if Yt.yes else s.say({"error":"authorization_pending"},428)
        if s.path=="/auth/revoke": Yt.gone.append(f["token"]); return s.say({})
        n=str(len(Yt.up)+1); Yt.up[n]=[json.loads(b),int(s.headers["X-Upload-Content-Length"]),b""]; s.say({},200,Location=f"http://openregia-ci-tool:9107/upload/s/{n}")
    def do_GET(s): s.say({"items":[{"id":"UC179","snippet":{"title":"Channel 179"}}]} if s.headers["Authorization"]=="Bearer yt-key" else {"error":{"message":"no"}},200 if s.headers["Authorization"]=="Bearer yt-key" else 401)
    def do_PUT(s):
        u=Yt.up[s.path.split("/")[-1]]; b=s.body(); time.sleep(Yt.slow); u[2]+=b
        if len(u[2])<u[1]: return s.say(None,308,**({"Range":f"bytes=0-{len(u[2])-1}"} if u[2] else {}))
        Yt.videos.append(u); s.say({"id":f"vid{len(Yt.videos)}","status":{"privacyStatus":u[0]["status"]["privacyStatus"]}})
for p,h in ((9103,Tg),(9179,Ma),(9107,Yt)):
    class Srv(http.server.ThreadingHTTPServer): allow_reuse_address=True
    threading.Thread(target=Srv(("",p),h).serve_forever,daemon=True).start()
add=lambda kind,place,token,**k: c.post(S+"/social",{"kind":kind,"place":place,"token":token},**k)
post=lambda p,**k: c.get(f"{S}/posts/{p}",**k)
def ready(p,s=90): return wait(lambda: (lambda x: x if x["state"]=="done" else None)(post(p)),s) or post(p)
of=lambda p,k: next(x for x in p["parts"] if x["kind"]==k)
SURE=["music","guests"]
yes=lambda p,**k: c.post(f"{S}/posts/{p}/yes",{"sure":SURE,**k})
print("== the accounts")
check("none at the beginning",c.get(S+"/social",want=200)==[]); r=add("telegram","@radio179",BAD); check("refused: a token that Telegram does not know",c.status==400 and BAD not in json.dumps(r),r)
r=add("telegram","@nobody",GOOD); check("refused: a channel that is not there",c.status==400,r); Tg.can=False; r=add("telegram","@radio179",GOOD); check("refused: the bot cannot write there",c.status==400,r); Tg.can=True; check("nothing was saved",c.get(S+"/social")==[])
tg=add("telegram","https://t.me/radio179",GOOD,want=200); check("Telegram",tg["name"]=="Radio 179" and tg["link"]=="https://t.me/radio179",tg); add("telegram","radio179",GOOD); check("not twice",c.status==400)
r=add("mastodon",T,"ma-bad"); check("refused: a key that Mastodon does not know",c.status==400,r); r=add("mastodon","http://127.0.0.1:8080","x"); check("refused: an address inside the server",c.status==400,r); ma=add("mastodon",T,"ma-good",want=200); check("Mastodon",ma["name"].startswith("@radio@") and ma["visibility"]=="public",ma)
G=S+"/social-google"; c.post(G,{"client_id":"wrong-client-179","client_secret":"s"}); check("refused: a project that Google does not know",c.status==400); g=c.post(G,{"client_id":"client-id-179","client_secret":"client-secret-179"},want=200); check("a code to write at Google",g["code"]=="ABCD-EFGH" and g["every"]==1,g)
time.sleep(1.2); r=c.post(f"{G}/{g['key']}",want=200); check("not written yet",r["account"] is None and Yt.asked==1,r); c.post(f"{G}/{g['key']}"); check("Google is not asked too often",Yt.asked==1,Yt.asked); c.post(f"{G}/made-up"); check("nor for a code that nobody had",c.status==400); Yt.yes=True; time.sleep(1.2); r=c.post(f"{G}/{g['key']}",want=200); yt=r["account"]; check("YouTube",yt and yt["name"]=="Channel 179",r)
all_=json.dumps(c.get(S+"/social")); check("no key is ever shown",not any(k in all_ for k in (GOOD,"ma-good","yt-refresh","client-secret")),all_); d=str(sql(f"SELECT token,secret FROM social_accounts WHERE station_id={I}")); check("and they are sealed in the database",not any(k in d for k in (GOOD,"ma-good","yt-refresh","client-secret")),d)
print("== an episode, everywhere")
subprocess.run("ffmpeg -v error -y -f lavfi -i sine=440:d=20 -b:a 128k e.mp3",shell=True,check=True); b=open("e.mp3","rb").read(); P=c.post(S+"/podcasts",{"title":"Talks","is_enabled":True})["id"]; B=f"{S}/podcasts/{P}/episodes"
def episode(title,**k): e=c.post(B,{"title":title,"description":"<p>About the sea &amp; the wind.</p>",**k})["id"]; c.req("POST",f"{B}/{e}/audio?id={uuid.uuid4()}&offset=0&total={len(b)}&name=e.mp3",raw=b,want=200); return e
E=episode("The <sea>",is_published=True); c.post(S+"/posts",{"about":"episode-999999"}); check("refused: an episode that is not there",c.status==404,c.status); p=c.post(S+"/posts",{"about":f"episode-{E}"},want=200); ID=p["id"]
check("a draft with the three places",p["state"]=="draft" and {x["kind"]:x["with"] for x in p["parts"]}=={"telegram":"sound","mastodon":"picture","youtube":"video"},p["parts"]); y=of(p,"youtube"); check("each with its words",y["title"]=="The sea" and "<" not in y["text"] and of(p,"telegram")["text"].startswith("The <sea>\n\nAbout the sea & the wind.") and f"/podcast/{P}" in of(p,"mastodon")["text"],p["parts"])
check("the same draft again, not another",c.post(S+"/posts",{"about":f"episode-{E}"})["id"]==ID); sent=lambda: (len(Tg.got),len(Ma.got),len(Yt.videos)); time.sleep(3); check("nothing leaves before the yes",sent()==(0,0,0) and not Yt.up and not Ma.media,sent())
c.post(f"{S}/posts/{ID}/yes",{"sure":[]}); check("first: may this music be published?",c.status==400 and post(ID)["state"]=="draft",c.status); w=[{k:x[k] for k in("id","on","title","text","visibility","with")} for x in p["parts"]]; mw=next(x for x in w if x["id"]==of(p,"mastodon")["id"]); mw["text"]="x"*401; yes(ID,parts=w); check("refused: too long for that server",c.status==400,c.status); mw["text"]="Only for Mastodon"; mw["visibility"]="unlisted"
next(x for x in w if x["id"]==y["id"])["visibility"]="private"; yes(ID,parts=w,want=None); check("the yes",c.status==200,c.status); yes(ID); check("one yes is enough",c.status==400); p=ready(ID); check("it is everywhere",p["state"]=="done" and {x["state"] for x in p["parts"]}=={"sent"},p["parts"]); check("once",sent()==(1,1,1),sent())
m,f=Tg.got[0]; check("Telegram: the sound, its picture and its words",m=="sendAudio" and f["caption"].startswith("The <sea>") and f["title"]=="The <sea>" and f["performer"]=="Talks" and f["audio"]==b and f["thumbnail"][:2]==b"\xff\xd8",(m,{k:v[:80] for k,v in f.items()})); check("  and where it is",of(p,"telegram")["url"]=="https://t.me/radio179/1",of(p,"telegram")["url"])
x=list(Ma.got.values())[0]; check("Mastodon: the poster and other words",x["status"]=="Only for Mastodon" and x["visibility"]=="unlisted" and x["media_ids"]==["5"] and Ma.media[0]["file"][:2]==b"\xff\xd8" and "The <sea>" in Ma.media[0]["description"],x)
v=Yt.videos[0]; open("v.mp4","wb").write(v[2]); r=json.loads(subprocess.run(["ffprobe","-v","error","-show_streams","-show_format","-of","json","v.mp4"],capture_output=True).stdout); k={x["codec_type"]:x for x in r["streams"]}; check("YouTube: a video of the same length",abs(float(r["format"]["duration"])-20)<.5 and (k["video"]["width"],k["video"]["height"],k["video"]["pix_fmt"])==(1920,1080,"yuv420p") and k["audio"]["codec_name"]=="aac",r["format"]); check("  private, as it was asked",v[0]["status"]["privacyStatus"]=="private" and v[0]["snippet"]["title"]=="The sea",v[0]); check("  and where it is",of(p,"youtube")["url"]=="https://youtu.be/vid1")
print("== when something goes wrong")
def only(about,*kinds,**k): p=c.post(S+"/posts",{"about":about}); w=[{k:x[k] for k in("id","title","text","visibility","with")}|{"on":x["kind"] in kinds} for x in p["parts"]]; return p["id"],c.put(f"{S}/posts/{p['id']}",{"at":k.get("at"),"shape":"square","parts":w},want=200)
Tg.hang=True; n=len(Tg.got); q,_=only(f"episode-{E}","telegram"); yes(q); p=ready(q); check("Telegram does not answer at the end: nobody knows",of(p,"telegram")["state"]=="unsure" and of(p,"telegram")["error"],of(p,"telegram")); time.sleep(3); check("and it is not sent twice",len(Tg.got)==n+1,len(Tg.got)); c.post(f"{S}/posts/{q}/parts/{of(p,'telegram')['id']}/again",want=200); p=ready(q); check("until somebody who has looked asks for it",of(p,"telegram")["state"]=="sent" and len(Tg.got)==n+2,p["parts"]); c.post(f"{S}/posts/{q}/parts/{of(p,'telegram')['id']}/again"); check("refused: again what is there",c.status==400)
Ma.busy=1; Ma.tries.clear(); n=len(Ma.got); q,_=only(f"episode-{E}","mastodon"); yes(q); p=wait(lambda: (lambda x: x if of(x,"mastodon")["next_at"] else None)(post(q)),20); check("Mastodon is busy: later",p and of(p,"mastodon")["state"]=="waiting" and of(p,"mastodon")["error"],p and p["parts"]); p=ready(q,150); check("a minute later it is there, once",of(p,"mastodon")["state"]=="sent" and len(Ma.got)==n+1 and len(Ma.tries)==2 and len(set(Ma.tries))==1,(p["parts"],Ma.tries))
def wake(): # the sender sleeps until the next post is due: another one, for tomorrow, makes it look
    z,_=only(f"episode-{E}","mastodon",at=(datetime.datetime.now(datetime.UTC)+datetime.timedelta(days=1)).isoformat()); yes(z); c.post(f"{S}/posts/{z}/stop"); c.delete(f"{S}/posts/{z}")
q,_=only(f"episode-{E}","telegram"); pid=of(post(q),"telegram")["id"]; n=len(Tg.got); sql(f"UPDATE posts SET state='ready',approved_at=now() WHERE id={q}"); sql(f"UPDATE post_parts SET state='sending' WHERE id={pid}"); wake(); p=ready(q,90); check("the server went off while it was sending: nobody knows",of(p,"telegram")["state"]=="unsure" and len(Tg.got)==n,p["parts"]); c.delete(f"{S}/posts/{q}",want=200)
q,_=only(f"episode-{E}","telegram"); n=len(Tg.got); pid=of(post(q),"telegram")["id"]; sql(f"UPDATE posts SET state='ready',approved_at=now(),at=now()-interval '30 hours' WHERE id={q}"); sql(f"UPDATE post_parts SET state='waiting' WHERE id={pid}"); wake(); p=ready(q,90); check("its time passed a day ago: old news does not leave by itself",of(p,"telegram")["state"]=="error" and len(Tg.got)==n,p["parts"]); c.delete(f"{S}/posts/{q}",want=200)
Yt.slow=6; n=len(Yt.videos); q,_=only(f"episode-{E}","youtube"); yes(q); check("on its way",wait(lambda: of(post(q),"youtube")["state"]=="sending",60)); c.delete(f"{S}/posts/{q}"); check("not deleted while it leaves",c.status==400); at=time.time(); p=c.post(f"{S}/posts/{q}/stop",want=200); check("stopped at once",time.time()-at<4 and p["state"]=="draft" and of(p,"youtube")["state"]=="",(time.time()-at,p["state"],p["parts"])); Yt.slow=0; time.sleep(8); check("and it does not go on",post(q)["state"]=="draft"); c.delete(f"{S}/posts/{q}",want=200)
print("== at its time")
at=(now()+datetime.timedelta(hours=3)).isoformat(); n=sent(); q,x=only(f"episode-{E}","telegram",at=at); yes(q,at=at); time.sleep(3); p=post(q); check("it waits",p["state"]=="ready" and of(p,"telegram")["state"]=="waiting" and sent()==n,p["state"]); p=c.post(f"{S}/posts/{q}/stop",want=200); check("and can be stopped",p["state"]=="draft"); at=(now()+datetime.timedelta(seconds=5)).isoformat(); yes(q,at=at,parts=[{k:x[k] for k in("id","on","title","text","visibility","with")} for x in p["parts"]]); p=ready(q,100); check("then it leaves by itself",of(p,"telegram")["state"]=="sent" and sent()[0]==n[0]+1,(p["parts"],sent()))
F=episode("Tomorrow",is_published=True,publish_at=(now()+datetime.timedelta(days=1)).isoformat()); q,x=only(f"episode-{F}","telegram"); check("an episode of tomorrow",bool(x["subject"]["until"]),x["subject"]); n=sent(); yes(q); time.sleep(4); p=post(q); check("does not leave before it comes out",p["state"]=="ready" and sent()==n and of(p,"telegram")["next_at"],p["parts"]); c.post(f"{S}/posts/{q}/stop",want=200)
print("== a poster"); sh=c.post(S+"/shows",{"name":"Late Shift"}); n=sent(); q,x=only(f"show-{sh['id']}","telegram","mastodon"); check("YouTube does not take pictures",{z["kind"] for z in x["parts"]}=={"telegram","mastodon"} and x["doubts"]==[],x["parts"]); c.post(f"{S}/posts/{q}/yes",{"sure":[]}); p=ready(q); check("the picture is on the other two",p["state"]=="done" and sent()==(n[0]+1,n[1]+1,n[2]) and Tg.got[-1][0]=="sendPhoto" and Tg.got[-1][1]["photo"][:2]==b"\xff\xd8",(p["parts"],sent()))
print("== who can"); c.post("/api/stations",{"name":"t179b"}); O=f"/api/stations/{c.get('/api/stations/t179b')['id']}" if c.status<300 else S; c.get(f"{O}/posts/{ID}"); check("another station does not see it",c.status==404,c.status); c.post(f"{O}/posts/{ID}/yes",{"sure":SURE}); check("nor says yes",c.status==404,c.status); c.delete(f"{O}/social/{tg['id']}"); check("nor forgets its accounts",c.status==404,c.status); z=C(); z.get(S+"/posts"); check("nor who is not signed in",z.status==401,z.status)
print("== the end"); c.delete(f"{S}/social/{yt['id']}",want=200); check("Google is told that the key is over",wait(lambda: Yt.gone==["yt-refresh-179"],10),Yt.gone); check("what was published stays in the list",of(post(ID),"youtube")["url"]=="https://youtu.be/vid1")
for n in (NAME,"t179b"): c.delete(f"/api/stations/{n}?confirm={n}&files=1")
check("nothing left",all(str(sql(f"SELECT count(*) FROM {t} WHERE station_id={I}")[0][0])=="0" for t in("posts","social_accounts")) and str(sql("SELECT count(*) FROM post_parts WHERE post_id NOT IN (SELECT id FROM posts)")[0][0])=="0"); done()
