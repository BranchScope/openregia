"""The library and what goes on air, looked at again: what went wrong with many tracks, in other languages and with files that come and go.
   python3 t90.py [csv …]: only these parts"""
from lib import *
import csv, hashlib, io, struct, uuid, wave
c=admin(); S="/api/stations/demo"; only=sys.argv[1:]
def part(name):
    if only and name not in only: return False
    print("==",name); return True
def sound(n,sec=1.0,rate=8000):
    """A short file, different for each number."""
    b=io.BytesIO(); w=wave.open(b,"wb"); w.setnchannels(1); w.setsampwidth(2); w.setframerate(rate)
    w.writeframes(b"".join(struct.pack("<h",(i*(n+7))%4000-2000) for i in range(int(sec*rate)))); w.close(); return b.getvalue()
def up(b,name,dir=""):
    q=urllib.parse.urlencode({"id":str(uuid.uuid4()),"offset":0,"total":len(b),"name":name,"dir":dir})
    r=c.req("POST",S+"/media/upload?"+q,raw=b)
    if c.status!=200: print("upload",c.status,r)
    return r.get("media")
def table(lang="en"):
    t=c.req("GET",S+"/media/export",headers={"X-Language":lang}).decode("utf-8-sig"); d=";" if t.split("\n")[0].count(";")>t.split("\n")[0].count(",") else ","
    return list(csv.reader(io.StringIO(t,newline=""),delimiter=d)),d

if part("csv"):
    for i in range(520): up(sound(i),hashlib.md5(str(i).encode()).hexdigest()+".wav","Many")
    n=c.get(S+"/media?flat=1&per_page=1")["total"]; rows,_=table(); ids=[r[0] for r in rows[1:]]
    check("every track is in the file, once",n>520 and len(ids)==n==len(set(ids)),(n,len(ids),len(set(ids))))
    c.post(S+"/media/batch",{"do":"delete","dirs":["Many"]},want=200)
    m=up(sound(1,20),"Back.wav")
    for lang,title,fade in (("en","New English",1.5),("it","Nuovo Italiano",2.5),("de","Neues Deutsch",3.5),("ja","新しい",0.5)):
        rows,d=table(lang); head=rows[0]; row=next(r for r in rows if r[0]==m["unique_id"]); row[2],row[3],row[15]=title,"Artist "+lang,str(fade)
        o=io.StringIO(); csv.writer(o,delimiter=d).writerows([head,row]); r=c.req("POST",S+"/media/import",raw=o.getvalue().encode())
        x=c.get(S+f"/media/{m['id']}"); check(f"the file comes back as it was exported: {lang}",(x["title"],x["artist"],x["fade_in"])==(title,"Artist "+lang,fade),(x["title"],x["artist"],x["fade_in"],r))
    c.post(S+"/media/batch",{"do":"delete","ids":[m["id"]]})
done()
