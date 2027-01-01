"""1.12: tracks recognized by their sound, for who has a key of AcoustID: also those without a name, and those with a wrong one."""
from lib import *
import http.server, threading, uuid
c=admin(); S="/api/stations/1"; D=S+"/media/details"; KEY="sample-key-1"
class Book(http.server.BaseHTTPRequestHandler):
    """AcoustID and MusicBrainz. The sound of a file is told by its length: 41, 42, 43 seconds."""
    at=[]; asked=[]; down=False; seen=[]
    def say(s,b,code=200):
        b=json.dumps(b).encode(); s.send_response(code); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def do_POST(s):
        Book.at.append(time.time()); f={k:v[0] for k,v in urllib.parse.parse_qs(s.rfile.read(int(s.headers["Content-Length"])).decode()).items()}; Book.seen.append((s.path,s.headers["User-Agent"]))
        if Book.down: return s.say({"status":"error"},500)
        if f.get("client")!=KEY: return s.say({"error":{"code":4,"message":"invalid API key"},"status":"error"},400)
        if len(f["fingerprint"])<20: return s.say({"error":{"code":3,"message":"invalid fingerprint"},"status":"error"},400)
        Book.asked.append(f); r=lambda i,t,a,d,n=5: {"id":i,"title":t,"duration":d,"sources":n,"artists":[{"id":"a","name":a}]}
        return s.say({"status":"ok","results":{"41":[{"id":"x","score":.97,"recordings":[r("other","Nine","Nobody",300),r("nameless","Red Door","The Nameless",41),{"id":"empty"}]}],"42":[{"id":"y","score":.95,"recordings":[r("real","Real Name","Real Band",42)]}],"43":[{"id":"z","score":.5,"recordings":[r("real","Real Name","Real Band",43)]}]}.get(f["duration"],[])})
    def do_GET(s):
        Book.at.append(time.time()); p=urllib.parse.urlparse(s.path); q=urllib.parse.parse_qs(p.query); Book.seen.append((s.path,s.headers["User-Agent"]))
        T={"nameless":("Red Door","The Nameless","1979",41),"real":("Real Name","Real Band","1982-05",42)}
        def rec(i): t=T[i]; return {"id":i,"score":100,"title":t[0],"length":t[3]*1000,"first-release-date":t[2],"artist-credit":[{"name":t[1],"artist":{"genres":[]}}],"genres":[{"name":"rock","count":3}],"isrcs":[],"releases":[{"id":"r","title":"Album of "+t[1],"status":"Official","date":t[2],"release-group":{"id":"g","primary-type":"Album","secondary-types":[]}}]}
        if p.path.startswith("/caa/"): return s.say({},404)
        if p.path.endswith("/recording"): return s.say({"recordings":[rec(i) for i in T if T[i][0] in q["query"][0]]})
        if "/recording/" in p.path: return s.say(rec(p.path.split("/")[-1]))
        return s.say({"label-info":[]})
    def log_message(*a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("",9104),Book).serve_forever,daemon=True).start()
def wait(f,most=60,every=.5):
    end=time.time()+most
    while time.time()<end:
        x=f()
        if x: return x
        time.sleep(every)
def tone(n,hz,long,*tags):
    subprocess.run(["ffmpeg","-v","error","-y","-f","lavfi","-i",f"sine=f={hz}:d={long}",*[x for t in tags for x in ("-metadata",t)],"-b:a","96k",f"/tmp/{n}.mp3"],check=True)
    b=open(f"/tmp/{n}.mp3","rb").read(); r=c.req("POST",S+"/media/upload?"+urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":n+".mp3","dir":"Nameless"}),raw=b); assert c.status==200,(c.status,r); return r["media"]["id"]
track=lambda id: (lambda m: m.get("media",m))(c.get(f"{S}/media/{id}")); names=lambda st="open": {t["id"]:t["details"] for t in c.get(D+f"?state={st}&limit=100")["tracks"]}; has=lambda: c.get(D)["search"]["key"]
c.post(D+"/search",{"mode":""}); c.put(D+"/key",{"key":""}); c.post(S+"/media/batch",{"do":"delete","dirs":["Nameless"]})
a=tone("Track 01",500,41); b=tone("wrong name",520,42,"title=Blue Sky","artist=Somebody"); z=tone("no idea",540,43,"title=No Idea","artist=Somebody")
print("== without a key"); ids=[a,b,z]; c.post(D+"/search",{"ids":ids}); check("nobody knows them by their names",bool(wait(lambda: set(ids)<=set(names("none")),90,1)),names("none").keys()); check("and nobody was sent the sound",not Book.asked)
print("== the key")
r=c.put(D+"/key",{"key":"wrong-key"}); check("a wrong key is not kept, and it says where to find the right one",c.status==400 and "acoustid.org" in r["error"] and not has(),r)
r=c.put(D+"/key",{"key":"two words"}); check("nor something that is not a key",c.status==400 and not has(),r); Book.down=True; r=c.put(D+"/key",{"key":KEY}); check("nor one that could not be checked",c.status==400 and "checked" in r["error"] and not has(),r); Book.down=False
Book.at.clear(); r=c.put(D+"/key",{"key":" "+KEY+" "}); check("a good one is",c.status==200 and has(),r); check("nobody can read it again",KEY not in json.dumps([c.get(D),c.get(S),c.get("/api/storages"),c.get(S+"/activity?limit=20")]))
print("== by the sound"); c.post(D+"/search",{"ids":ids}); ok_=wait(lambda: {a,b}<=set(names()) and z in names("none"),120,1); check("looked for again, with the sound",bool(ok_),(names().keys(),names("none").keys())); o=names()
check("one without a name gets one",o[a]["how"]=="sound" and o[a]["sure"] and o[a]["fields"]["artist"]=="The Nameless" and o[a]["fields"]["title"]=="Red Door" and o[a]["fields"]["year"]=="1979",o[a]); check("one with another name is to check, and keeps its own",o[b]["how"]=="sound" and not o[b]["sure"] and o[b]["heard"]=="Real Band - Real Name" and not {"artist","title"}&set(o[b]["fields"]),o[b])
f=Book.asked[0]; check("only the fingerprint, the length and the key are sent",set(f)=={"client","duration","fingerprint","meta","format"} and len(f["fingerprint"])>50,{k:v[:30] for k,v in f.items()}); gaps=[y-x for x,y in zip(Book.at,Book.at[1:])]; check("one question per second in all, whoever it is for",min(gaps)>=1,min(gaps)); check("it says which program asks",all("github.com/BranchScope/openregia" in u for _,u in Book.seen))
c.post(D+"/accept",{"tracks":[{"id":a}]}); m=track(a); check("the name is accepted",[m["title"],m["artist"],m["artists"],m["year"]]==["Red Door","The Nameless",["The Nameless"],"1979"],m)
print("== new tracks"); c.post(D+"/search",{"mode":"always"}); n=tone("Track 02",560,41); wait(lambda: track(n)["analyzed"],30); c.post(D+"/search",{"mode":"always"}); check("they are looked for too",bool(wait(lambda: n in names(),240,1)),c.get(D)["search"]); check("and it stays on",c.get(D)["search"]["mode"]=="always"); c.post(D+"/search",{"mode":""}); check("until it is turned off",wait(lambda: c.get(D)["search"]["mode"]=="",5))
c.put(D+"/key",{"key":""}); check("the key goes away",c.status==200 and not has()); c.post(S+"/media/batch",{"do":"delete","dirs":["Nameless"]})
done()
