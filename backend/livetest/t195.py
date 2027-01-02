"""The calls of Telegram and Discord while the container of OpenRegia is replaced, as an update does, and after it crashes.
   The program of the bots is the real one, with its libraries: install/calls.py takes the place of the two services, and writes in /out
   what the people in the calls receive and when.   t195.py open, t195.py look UPDATE|CRASH (the files of /out are in /tmp/out)."""
from lib import *
import array, glob
c=admin(); S="/api/stations/demo"; what=sys.argv[1]; G="-1001234567890"; MARK="/tmp/t195.json"
def wait(f,t=90,every=1):
    e=time.time()+t
    while time.time()<e:
        if r:=f(): return r
        time.sleep(every)
    return f()
on=lambda: [x["status"] for x in c.get(S+"/calls")]
if what=="open":
    for b in c.get(S+"/bots"): c.delete(f"{S}/bots/{b['id']}")
    for kind,more,place,video in (("telegram",{"api_id":12345,"api_hash":"0123456789abcdef0123456789abcdef"},G,True),("discord",{},"112233445566",False)):
        b=c.post(S+"/bots",{"kind":kind,"token":"1234567890:AAExampleExampleExampleExampleExample",**more}); x=c.post(S+"/calls",{"account_id":b["id"],"place":place,"title":"t195","video":video,"quality":"720"}); check("a call on "+kind,x.get("id"),(b,x))
elif what=="ready":
    check("both are on air",wait(lambda: on()==["on_air"]*2),(on(),c.get(S+"/bots"))); time.sleep(20); json.dump({"from":time.time()},open(MARK,"w"))
elif what=="end":
    for b in c.get(S+"/bots"): c.delete(f"{S}/bots/{b['id']}")
else:
    begin=json.load(open(MARK))["from"]; end=time.time()-3; json.dump({"from":end},open(MARK,"w"))
    news=[json.loads(x) for x in open("/tmp/out/calls.jsonl")]; news=[x for x in news if begin<x["t"]<end]; check("nobody leaves, and nothing starts again",not news,news[:5]); check("both are still on air",on()==["on_air"]*2,on())
    def rows(f): return [float(x.split()[0]) for x in open(f) if x.endswith("\n")]
    longest=lambda l: max(len(x) for x in "".join("-X"[bool(x)] for x in l).split("-"))
    for who in ("telegram","discord"):
        files=sorted(glob.glob(f"/tmp/out/{who}-*-sound.txt")); check(f"{who}: one call from the beginning",len(files)==1,files); a=rows(files[0])
        sound=array.array("h"); b=open(files[0].replace(".txt",".raw"),"rb").read(); sound.frombytes(b[:len(b)//480*480]); k=[i for i,x in enumerate(a) if begin<x<end and (i+1)*240<=len(sound)]; t=[a[i] for i in k]; hole=max(y-x for x,y in zip(t,t[1:])); missing=(t[-1]-t[0])-(len(t)-1)*.02
        silent=longest(max(map(abs,sound[i*240:i*240+240]))<8 for i in k)*.02
        print(f"     {who}: {len(t)} packets of sound in {t[-1]-t[0]:.1f} s, {hole*1000:.0f} ms at most between two, {missing*1000:.0f} ms missing in all, silent for {silent:.2f} s at most")
        check(f"{who}: the sound never stops",hole<.25 and abs(missing)<.3,(hole,missing)); check(f"{who}: and it is never silence",silent<.15,silent)
    f=glob.glob("/tmp/out/telegram-*-picture.txt")[0]; t=[x for x in rows(f) if begin<x<end]; d=[y-x for x,y in zip(t,t[1:])]; still=sum(x for i,x in enumerate(d) if sum(d[max(i-2,0):i+3])/len(d[max(i-2,0):i+3])>.09)
    print(f"     telegram: {len(t)} pictures, {max(d)*1000:.0f} ms at most between two, the last one stayed for {still:.1f} s"); check("the picture never stops",max(d)<(2 if os.environ.get("CI") else .5),max(d)); check("and it goes on" if sys.argv[2]=="update" else "and it goes on again",still<(1 if sys.argv[2]=="update" else 15),still)
    r=subprocess.run(["ffmpeg","-v","error","-f","h264","-i",f.replace(".txt",".h264"),"-f","null","-"],capture_output=True,text=True); bad=[x for x in r.stderr.splitlines() if "DTS" not in x and "dts" not in x and "Last message" not in x]; check("every picture is complete",not bad,bad[:5])
done()
