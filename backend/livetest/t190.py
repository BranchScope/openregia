"""Easy to read: what an account remembers, what the page does before it is drawn, and the typefaces, which are on this server."""
from lib import *
import re
c=admin(); text=lambda x: x.decode() if isinstance(x,bytes) else str(x)
was=c.get("/api/me")["user"]; USUAL={"text":100,"contrast":False,"font":"","still":False}
print("== the account")
check("who never chose leaves it to the browser","ease" in was,was.keys())
E={"text":150,"contrast":True,"font":"dyslexic","still":True}; c.put("/api/me",{"ease":E}); check("it remembers",c.status==200 and c.get("/api/me")["user"]["ease"]==E,c.get("/api/me")["user"])
two=admin(); check("on every device",two.get("/api/me")["user"]["ease"]==E)
for why,x in (("a size",{**E,"text":900}),("a typeface",{**E,"font":"url(https://evil.example/x)"})): c.put("/api/me",{"ease":x}); check(f"not {why} that is not there",c.status==400,c.status)
c.put("/api/me",{"name":was["name"]}); check("the rest of the profile leaves it alone",c.get("/api/me")["user"]["ease"]==E); c.put("/api/me",{"theme":"dark"}); u=c.get("/api/me")["user"]; check("   and so does the theme",u["ease"]==E and u["theme"]=="dark"); c.put("/api/me",{"theme":was["theme"]})
C().put("/api/me",{"ease":E}); v=C(); v.put("/api/me",{"ease":E}); check("only one's own",v.status==401,v.status)
c.put("/api/me",{"ease":USUAL}); check("and as it was before",c.get("/api/me")["user"]["ease"]==USUAL)
print("== the page")
v=C(); h=text(v.get("/demo")); rules=v.headers.get("Content-Security-Policy",""); s=re.findall(r"<script>(.*?)</script>",h,re.S)
check("before anything is drawn it knows",any("openregia-ease" in x for x in s),len(s)); check("   and the browser may run it",any("sha256-"+base64.b64encode(hashlib.sha256(x.encode()).digest()).decode() in rules for x in s if "openregia-ease" in x),rules)
css=[x for x in re.findall(r'/assets/[\w./-]+\.css',h)]; first="".join(text(C().get(x)) for x in css); check("the letters of who did not choose them are not in the first files",css and "OpenDyslexic" not in first.replace("data-type","") and "atkinson" not in first.lower(),css)
done()
