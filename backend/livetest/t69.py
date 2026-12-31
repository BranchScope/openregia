"""The natural voices of 1.10.0: foreign titles, emphasis, words that are taught, and what the public page says. Needs the container of the bots."""
from lib import *
import io, wave
c=admin(); S="/api/stations/1"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
pub=lambda: C().get("/api/public/demo").get("synthetic")
def hear(voice,text,speed=1,tries=1):
    """Seconds of sound, and how long they took."""
    for _ in range(tries):
        t=time.time(); b=c.req("POST",S+"/announcements/listen",{"voice":voice,"speed":speed,"text":text})
        if c.status==200: w=wave.open(io.BytesIO(b)); return w.getnframes()/w.getframerate(),time.time()-t
        last=(c.status,b)
        if "%" not in str(b): return last
        time.sleep(3)
    return last
wait(lambda: c.get(S+"/voices")["on"],40); v=c.get(S+"/voices"); n=v["natural"]
check("the simple voices stay, the natural ones are apart",v["on"] and len(v["voices"])>20 and not any(x["key"].startswith("st3") for x in v["voices"]) and {"it","en","de","fr","es","pl","ja"}<=set(n["langs"]),(v["on"],n))
check("how big they are, and under which license",n["size"]>300e6 and "RAIL" in n["license"],n)

print("== reading")
a=hear("st3-it-F3","State ascoltando {station}.",tries=200); check("it reads, after downloading them the first time",isinstance(a[0],float) and a[0]>1,a); check("they are ready",c.get(S+"/voices")["natural"]["ready"] and c.get(S+"/voices")["natural"]["progress"] is None)
long="E adesso, *Vasco Rossi*, con [en: Another Brick in the Wall]. Il prezzo sale del 3,5% e arriva a 1.250 euro. Sono le 15 e 5."
a=hear("st3-it-M3",long); b=hear("st3-it-M3-calm",long); d=hear("st3-it-M3-lively",long); print("   seconds of sound, seconds to make it:",[tuple(round(x,1) for x in y) for y in (a,b,d)])
check("faster than it speaks",all(y[1]<y[0] for y in (a,b,d)),(a,b,d)); check("calm is slower than lively",b[0]>d[0],(b,d)); check("the speed counts",hear("st3-it-M3",long,1.3)[0]<a[0]*0.9)
check("a simple voice does not read the marks",hear("it_IT-paola-medium","Ciao *a tutti*.")[0]<2.6); check("a voice that does not exist",hear("st3-it-X9","Ciao")[0]==400 and hear("st3-zh-F1","Ciao")[0]==400 and hear("st3-it-F1-angry","Ciao")[0]==400)
check("signs alone are no reason to stop",isinstance(hear("st3-it-F1","*[en: Hello]* ** [xx: y] [en: ] *")[0],float)); check("the next one reads all the same",isinstance(hear("st3-en-F1","It works.")[0],float))

print("== the host")
host={"enabled":True,"voice":"st3-it-F3","speed":1,"every":2,"days":[],"start_time":0,"end_time":0,"before":True,"after":True,"requests":True,"station":True,"clock":True,"lines":["Scriveteci *adesso*, su [en: the best radio]."],"over":3}
says=lambda t,**k: c.get(S+"/host/words?host="+urllib.parse.quote(json.dumps({**host,**k}))+f"&turn={t}")
w=[says(t) for t in range(8)]; [print("   ",x["say"]) for x in w[:3]]
check("what people read has no marks",all("*" not in x["text"] and "[" not in x["text"] for x in w),w); check("the titles in English are read in English",any("[en:" in x["say"] for x in w),w); check("own sentences keep their marks",any("*adesso*, su [en: the best radio]" in x["say"] for x in w),w); check("a simple voice gets none",all("[en:" not in says(t,voice="it_IT-paola-medium",lines=[])["say"] for t in range(4)))
check("nobody is told yet",pub() is False,pub()); c.put(S,{"host":host}); check("saved",c.status==200); check("the public page says that a voice is made by a computer",wait(lambda: pub() is True,20),pub())
c.post(S+"/host/play"); check("on air",c.status==200); line=lambda: c.get(S+"/reports/timeline?jingles=1").get("rows",[]); c.post(S+"/skip"); check("it talked",wait(lambda: any("host" in y["title"].lower() for y in line()),60,2),[y["title"] for y in line()[:5]])

print("== words that are taught")
r=c.put(S,{"pronunciations":[{"word":" U2 ","say":"iu tu"},{"word":"AC/DC","say":"[en: AC DC]"},{"word":"","say":"x"}]}); l=c.get(S)["pronunciations"]; check("saved, without the empty one",c.status==200 and l==[{"word":"U2","say":"iu tu"},{"word":"AC/DC","say":"[en: AC DC]"}],l)
x=says(0,lines=["Stasera gli U2 e gli AC/DC, non U23."],before=False,after=False,station=False,clock=False,requests=False); print("   ",x); check("people still read the real name","U2" in x["text"] and "AC/DC" in x["text"],x)
short=hear("st3-it-F1","U2")[0]; c.put(S,{"pronunciations":[{"word":"U2","say":"questa è una parola che si dice con una frase molto lunga"}]}); check("the voice says what it was taught",hear("st3-it-F1","U2")[0]>short*2,short); c.put(S,{"pronunciations":[]}); check("and forgets it",c.get(S)["pronunciations"] in (None,[]))
c.put(S,{"host":{**host,"enabled":False}}); check("with no voice on, nothing to tell",wait(lambda: pub() is False,20),pub())
done()
