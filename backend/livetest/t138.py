"""t138.py: nobody takes the stream without asking. The sites that are not on the list hear an invitation, also in pieces and in place of the player; programs, apps, directories and the station's own pages do not notice anything."""
from lib import *
import voices, re
c=admin(); S="/api/stations/demo"; a=c.get(S)["access"]; c.put(S,{"access":{**a,"only_sites":False,"no_directories":False,"sites":[],"invite":{"text":"","voice":"","media_id":None}}}); was=c.get(S); M=next(m["name"] for m in c.get(S+"/mounts") if m["format"]=="mp3"); BAD="https://thief.example/page"
def rules(**k): r=c.put(S,{"access":{**was["access"],**k}}); return r
def ask(p,ref=None,org=None,n=4000,sec=0,host=HOST,port=8080,m="GET",**h):
    x=http.client.HTTPConnection(host,port,timeout=15); H={**({"Referer":ref} if ref else {}),**({"Origin":org} if org else {}),**{k.replace("_","-"):v for k,v in h.items()}}
    x.request(m,p,headers=H); r=x.getresponse(); t=time.time(); b=b""
    while len(b)<n and m!="HEAD":
        try: d=r.read1(min(8192,n-len(b)))
        except Exception: break
        if not d: break
        b+=d
        if sec and time.time()-t>sec: break
    took=time.time()-t; x.close(); return r.status,dict(r.getheaders()),b,took
def kbps(b,name="/tmp/t138.mp3"):
    open(name,"wb").write(b); o=subprocess.run(["ffprobe","-v","error","-show_entries","stream=codec_name,bit_rate,channels,duration","-of","json",name],capture_output=True,text=True).stdout
    return json.loads(o)["streams"][0] if o else {}
L=f"/listen/demo/{M}"; invited=lambda x: x[0]==200 and x[1].get("Content-Type")=="audio/mpeg" and "icy-br" not in {k.lower() for k in x[1]} and kbps(x[2]).get("channels")==1
check("turned off, every site has the station",ask(L,BAD)[0]==200 and not invited(ask(L,BAD)) and "frame-ancestors" not in ask("/demo/embed",BAD)[1]["Content-Security-Policy"])
for bad in ("radio","two words.example","javascript:alert(1)","exam;ple.com"):
    r=rules(only_sites=True,sites=[bad]); check(f"  {bad!r} is not a site",c.status==400 and bad[:5] in r["error"],r)
rules(only_sites=True,sites=[f"s{i}.example" for i in range(51)]); check("  51 sites are too many",c.status==400)
r=rules(only_sites=True,sites=["https://www.Friend.example/radio","friend.example",""]); check("a list written like people do",r["access"]["sites"]==["friend.example"],r.get("access"))
x=ask(L,BAD); check("without an invitation yet, the others are told where to go",x[0]==403 and b"its own page" in x[2] and x[1].get("Cache-Control")=="no-store",x[:3])

# a recording of the library as the invitation
one=c.get(S+"/media?q=a&limit=5")["files"][0]["id"]
rules(only_sites=True,sites=["friend.example"],invite={"text":"","voice":"","media_id":one})
d=voices.wait(lambda: (lambda d: d if d["ready"] or d["wrong"] else None)(c.get(S+"/sites"))) or {}; check("the invitation is ready",d.get("ready"),d)
x=ask(L,BAD,n=60000); k=kbps(x[2]); check("another site hears the invitation",invited(x),(x[0],x[1],k)); check("   small: 32 kbps, in mono",28000<int(k.get("bit_rate",0))<36000 and k["channels"]==1,k)
check("   also when only Origin says it",invited(ask(L,None,BAD))); check("   also from the port for the radios",invited(ask(L,BAD,port=8000)),ask(L,BAD,port=8000)[:2]) if os.environ.get("RADIO_PORT","1")=="1" else None
check("   HEAD ends at once",ask(L,BAD,m="HEAD")[0]==200)
n=c.get(S+"/listeners"); check("   who hears it is not a listener",not any("t138" in str(z) for z in (n if isinstance(n,list) else [])))
size=int(ask("/hls/demo/invite.mp3")[1]["Content-Length"]); x=ask(L,BAD,n=size+1,sec=12); check("   it comes at the pace at which it is heard",len(x[2])==size if size/4000>12 else True,(size,len(x[2])))
for name,ref in {"a friend":"https://friend.example/","a page under it":"https://blog.friend.example/x","this server":f"http://{HOST}:8080/demo","nobody: a program":None,"a directory":"https://tunein.com/","the Chromecast":"https://www.gstatic.com/","an app":"capacitor://localhost","a player at home":"http://192.168.1.9:8123/"}.items():
    x=ask(L,ref); check(f"  {name} has the station",x[0]==200 and not invited(x),x[:2])
check("  nor is the file for the players closed",ask(L+".m3u",BAD)[0]==200 and b"#EXTM3U" in ask(L+".m3u",BAD)[2])
rules(only_sites=True,no_directories=True,sites=["friend.example"],invite={"text":"","voice":"","media_id":one}); check("  the directories only if the station wants them",invited(ask(L,"https://tunein.com/")))

# in pieces
c.put(S,{"enable_hls":True}); x=ask("/hls/demo/live.m3u8",BAD,n=10**6); p=x[2].decode(); check("in pieces too: one piece, many times",x[0]==200 and p.count("invite.mp3")>5 and "#EXT-X-ENDLIST" in p and len(set(re.findall("invite.mp3.*",p)))==1,p[:300])
srv=subprocess.run(["ffmpeg","-v","error","-headers","Referer: "+BAD+"\r\n","-t","5","-i",f"http://{HOST}:8080/hls/demo/live.m3u8","-f","null","-"],capture_output=True,text=True,timeout=60); check("   ffmpeg plays it",srv.returncode==0 and not srv.stderr.strip(),srv.stderr)
check("   a piece of the station is refused",ask("/hls/demo/x_1.aac",BAD)[0]==403); x=ask("/hls/demo/live.m3u8","https://friend.example/"); check("   a friend has the real list",b"invite" not in x[2],x[:3])

# the player in a frame
x=ask("/demo/embed",BAD,n=10**6,Sec_Fetch_Dest="iframe"); check("in place of the player, a link to the station",x[0]==200 and b'href="/demo"' in x[2] and b"<script" not in x[2] and "default-src 'none'" in x[1]["Content-Security-Policy"],x[:3])
check("   in the language of who looks",b"Ascolta" in ask("/demo/embed",BAD,n=10**6,Sec_Fetch_Dest="iframe",Accept_Language="it")[2])
x=ask("/demo/embed","https://friend.example/",Sec_Fetch_Dest="iframe"); p=x[1]["Content-Security-Policy"]; check("   a friend has the player, and the browser knows who may",b"its own page" not in x[2] and "frame-ancestors 'self' http://friend.example:* http://*.friend.example:*" in p and "thief" not in p and p.count("frame-ancestors")==1,p)
check("   opened from a link, it is the player",b"its own page" not in ask("/demo/embed",BAD,n=10**6,Sec_Fetch_Dest="document")[2]); check("   the other pages stay closed to everybody","frame-ancestors 'self'" in ask("/demo",BAD)[1]["Content-Security-Policy"])
d=c.get(S+"/sites"); t={z["site"]:z["times"] for z in d["turned"]}; check("the station sees which sites",t.get("thief.example",0)>=5 and "friend.example" not in t and "tunein.com" in t,t)
rules(only_sites=True,no_directories=True,sites=["friend.example","thief.example"],invite={"text":"","voice":"","media_id":one}); check("   let in, it has the station and leaves the list",not invited(ask(L,BAD)) and "thief.example" not in [z["site"] for z in c.get(S+"/sites")["turned"]])

# a voice
os.makedirs("/tmp/none",exist_ok=True); voices.start(c,S); rules(only_sites=True,sites=[],invite={"text":"Come to us <b>now</b>","voice":voices.VOICE,"media_id":None})
d=voices.wait(lambda: (lambda d: d if d["ready"] or d["wrong"] else None)(c.get(S+"/sites")),90) or {}; check("read by a voice",d.get("ready") and invited(ask(L,BAD)),d)
check("   its words are words in the page",b"Come to us &lt;b&gt;now&lt;/b&gt;" in ask("/demo/embed",BAD,n=10**6,Sec_Fetch_Dest="iframe")[2])
g=[http.client.HTTPConnection(HOST,8080,timeout=20) for _ in range(205)]; codes=[]
for z in g: z.request("GET",L,headers={"Referer":BAD}); codes.append(z.getresponse().status)
check("200 at a time, the others are told where to go",codes.count(200)==200 and codes.count(403)==5,(codes.count(200),codes.count(403)))
for z in g: z.close()
time.sleep(1); check("   when they leave there is room again",invited(ask(L,BAD)))
c.put(S,{"access":was["access"],"enable_hls":was["enable_hls"]}); check("turned off again, everybody has the station",not invited(ask(L,BAD)) and "frame-ancestors" not in ask("/demo/embed",BAD)[1]["Content-Security-Policy"])
voices.stop(); done()
