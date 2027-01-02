"""A natural voice that takes its time (1.18.0): the same voice as before when it is off, pauses and takes when it is on, never late. Needs the container of the bots."""
from lib import *
import io, struct, wave
c=admin(); S="/api/stations/1"
def wait(f,t=60,every=1):
    e=time.time()+t
    while time.time()<e:
        r=f()
        if r: return r
        time.sleep(every)
    return f()
def hear(voice,text,speed=1,tries=1):
    """The sound, its seconds, and how long it took."""
    for _ in range(tries):
        t=time.time(); b=c.req("POST",S+"/announcements/listen",{"voice":voice,"speed":speed,"text":text}); took=time.time()-t
        if c.status==200:
            w=wave.open(io.BytesIO(b)); n=w.getnframes(); return struct.unpack(f"<{n}h",w.readframes(n)),n/w.getframerate(),took
        last=(None,c.status,b)
        if "%" not in str(b): return last
        time.sleep(3)
    return last
def holes(x,rate=44100,least=.3):
    """The silences inside, in seconds."""
    k=rate//100; on=[max(map(abs,x[i:i+k]))>200 for i in range(0,len(x)-k,k)]; out=[]; run=0
    for v in on[on.index(True):]:
        if v:
            if run*.01>=least: out.append(run*.01)
            run=0
        else: run+=1
    return out
if not wait(lambda: c.get(S+"/voices")["on"],40): print("   skipped: the container of the bots is not here"); done(); raise SystemExit
say=f"Buongiorno a tutti dalla vostra radio, che stamattina comincia un po' prima del solito. Il sole è già alto sulle colline e la giornata promette bene, {int(time.time())%1000} volte bene. Restate con noi."
a=hear("st3-it-F3",say,tries=200); check("the voice of before",a[0] is not None,a[1:])
b=hear("st3-it-F3-care",say); check("the same with care",b[0] is not None,b[1:]); print("   seconds of sound, seconds to make it:",[round(y,1) for y in (*a[1:],*b[1:])])
check("it takes longer, and answers all the same",b[2]>a[2]*1.5 and b[2]<100,(a[2],b[2])); ha,hb=holes(a[0]),holes(b[0]); print("   silences:",ha,hb)
check("between the sentences there is the pause of a person",len(hb)>=2 and min(hb)>.33 and len({round(y,2) for y in hb})>1,(ha,hb)); check("the voice is as loud as before, and does not break",max(map(abs,b[0]))<32767 and .6<(sum(y*y for y in b[0][::7])/len(b[0]))**.5/(sum(y*y for y in a[0][::7])/len(a[0]))**.5<1.6)
for k in ("st3-it-M3-calm-care","st3-en-M4-lively-care"): x=hear(k,"Ciao, *buona* giornata."); check(k,x[0] is not None,x[1:])
check("a key that does not exist",hear("st3-it-F3-care-calm","Ciao")[1]==400 and hear("it_IT-paola-medium-care","Ciao")[1]==400)
print("== in a hurry")
long=" ".join(f"Questa è la frase numero {i} di un testo lungo, che da sola basta per quattro o cinque secondi di voce." for i in range(1,6)); x=hear("st3-it-F3-care",long); print("   a long text:",[round(y,1) for y in x[1:]]); check("a long text stays inside the time",x[0] is not None and x[2]<170,x[1:])
r=c.post(S+"/announcements",{"name":"t173","minute":0,"voice":"st3-it-F3-care","speed":1,"text":f"Prova numero {int(time.time())%1000}. {{time}}","days":[],"is_enabled":False}); check("an announcement keeps the choice",c.status in (200,201) and r["voice"]=="st3-it-F3-care",r)
t=time.time(); c.post(S+f"/announcements/{r['id']}/play"); check("it goes on air without making anybody wait for long",c.status==200 and time.time()-t<60,(c.status,round(time.time()-t,1))); c.delete(S+f"/announcements/{r['id']}")
done()
