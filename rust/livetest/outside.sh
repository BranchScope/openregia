#!/usr/bin/env bash
# What only another server can prove: a certificate from an authority (Pebble, the one Let's Encrypt gives out for tests) and a letter (Mailpit).
#   ./outside.sh        BIN: the volume with the program
set -e
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); W=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd)); N=omega-out
clean() { docker rm -f -v $N-app $N-db $N-pebble $N-mail $N-tool >/dev/null 2>&1 || true; docker volume rm $N-tls >/dev/null 2>&1 || true; docker network rm $N >/dev/null 2>&1 || true; }
trap clean EXIT; clean; docker network create $N >/dev/null; docker volume create $N-tls >/dev/null
# The authorities of this test: the one of Pebble, and one for the mail server.
docker create --name $N-pebble --network $N --network-alias pebble -e PEBBLE_VA_NOSLEEP=1 -v $N-tls:/tls ghcr.io/letsencrypt/pebble:latest -config /tls/pebble.json >/dev/null
docker cp $N-pebble:/test/certs/pebble.minica.pem - | docker run --rm -i -v $N-tls:/tls alpine tar -x -C /tls
docker run --rm -i -v $N-tls:/tls -w /tls alpine sh -e <<'S'
apk add -q openssl
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout ca.key -out ca.pem -days 2 -subj /CN=test 2>/dev/null
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout mail.key -out mail.csr -subj /CN=mail 2>/dev/null
printf 'subjectAltName=DNS:mail\nbasicConstraints=CA:FALSE\n' > ext; openssl x509 -req -in mail.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 2 -extfile ext -out mail.pem 2>/dev/null
cat pebble.minica.pem ca.pem > trust.pem; chmod a+r ./*
cat > pebble.json <<'J'
{"pebble":{"listenAddress":"0.0.0.0:14000","managementListenAddress":"0.0.0.0:15000","certificate":"/test/certs/localhost/cert.pem","privateKey":"/test/certs/localhost/key.pem","httpPort":80,"tlsPort":443,"ocspResponderURL":"","externalAccountBindingRequired":false}}
J
S
docker start $N-pebble >/dev/null
docker run -d --name $N-mail --network $N --network-alias mail -v $N-tls:/tls:ro -e MP_SMTP_TLS_CERT=/tls/mail.pem -e MP_SMTP_TLS_KEY=/tls/mail.key -e MP_SMTP_REQUIRE_STARTTLS=1 -e MP_SMTP_AUTH="radio:letters" axllent/mailpit >/dev/null
docker run -d --name $N-db --network $N -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
# The domain leads straight to the program, without nginx in between: it takes port 80.
docker run -d --init --cpus 2 --user 100:101 --name $N-app --network $N --network-alias radio.example.test --network-alias guest.example.test -e SETUP_CODE=off -e DOMAIN=radio.example.test -e HTTP_ADDR=:80 -e HTTPS_ADDR=:443 -e ACME_DIRECTORY=https://pebble:14000/dir -e SSL_CERT_FILE=/tls/trust.pem \
	-e "DATABASE_URL=postgres://openregia:openregia@$N-db:5432/openregia?sslmode=disable" -v $N-tls:/tls:ro -v "${BIN:-omega-ci-bin}:/app:ro" -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales \
	--entrypoint /app/openregia omega-base serve >/dev/null
docker run --rm -i --network $N --name $N-tool -v $N-tls:/tls:ro -v "$W/backend/livetest:/t:ro" -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 -e ADMIN_PASS="$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')" omega-tool python3 -u - $N-app <<'P'
import sys, time, ssl, socket, json, urllib.request
sys.argv=["x"]+sys.argv[1:]; import lib; from lib import *
H="radio.example.test"; way="http"; loose=ssl.create_default_context(); loose.check_hostname=False; loose.verify_mode=ssl.CERT_NONE
def call(m,p,b=None,ck="",at=H):
    r=urllib.request.Request(f"{way}://{at}{p}",json.dumps(b).encode() if b is not None else None,{"X-OpenRegia":"1","Content-Type":"application/json","Cookie":ck},method=m)
    try: a=urllib.request.urlopen(r,timeout=20,context=loose)
    except urllib.error.HTTPError as e: return e.code,e.read().decode(),""
    return a.status,a.read().decode(),(a.headers.get("Set-Cookie") or "").split(";")[0]
def wait(f,t=90):
    e=time.time()+t
    while time.time()<e:
        try: v=f()
        except Exception as x: v=None
        if v: return v
        time.sleep(1)
wait(lambda: call("GET","/healthz")[0]==200); PWD=os.environ["ADMIN_PASS"]
s=call("POST","/api/setup",{"name":"A","email":"admin@example.test","password":PWD,"demo":False}); ck=s[2]
def shown(at=H,port=443):
    with socket.create_connection((at,port),5) as c, loose.wrap_socket(c,server_hostname=at) as t: d=t.getpeercert(True)
    p=ssl.DER_cert_to_PEM_cert(d); open("/tmp/c.pem","w").write(p); return subprocess.run(["openssl","x509","-in","/tmp/c.pem","-noout","-issuer","-ext","subjectAltName"],capture_output=True,text=True).stdout
c=wait(shown); check("the certificate arrives by itself",c and H in c and "Pebble" in c,c); way="https"
# A station with a domain of its own.
G="guest.example.test"; n=json.loads(call("GET","/api/stations",ck=ck)[1]); n=n[0]["id"] if n else json.loads(call("POST","/api/stations",{"name":"Guest","short_name":"guest"},ck)[1])["id"]
r=call("PUT",f"/api/stations/{n}",{"domain":G,"short_name":"guest"},ck); check("a station takes a domain",r[0]==200,r)
c=wait(lambda: shown(G)); check("its certificate arrives too",c and G in c and H not in c and "Pebble" in c,c); check("the one of the server is still its own",H in shown() and G not in shown(),shown())
p=call("GET","/",at=G); check("there its page is the first one",p[0]==200 and '"/public/guest"' in p[1],p[1][:200])
k=http.client.HTTPConnection(G,80,timeout=10); k.request("GET","/x?y=1"); a=k.getresponse(); check("who comes without HTTPS goes to the same address with it",a.status==308 and a.getheader("Location")==f"https://{G}/x?y=1",(a.status,a.getheader("Location")))
st=json.loads(call("GET","/api/settings",ck=ck)[1]); st.update({"smtp_host":"mail","smtp_port":1025,"smtp_secure":True,"smtp_user":"radio","smtp_password":"wrong","smtp_from":"radio@example.test","smtp_from_name":"Radio Però"}); r=call("PUT","/api/settings",st,ck); check("settings",r[0]==200,r)
r=call("POST","/api/settings/test-email",{"to":"who@example.test"},ck); check("a wrong password is told",r[0]==400 and "535" in r[1],r)
st["smtp_password"]="letters"; call("PUT","/api/settings",st,ck); r=call("POST","/api/settings/test-email",{"to":"Who <who@example.test>"},ck); check("a letter leaves, encrypted",r[0]==200,r)
m=json.load(urllib.request.urlopen("http://mail:8025/api/v1/messages"))["messages"]; check("and arrives",len(m)==1 and m[0]["To"][0]["Address"]=="who@example.test" and m[0]["From"]=={"Name":"Radio Però","Address":"radio@example.test"},m)
b=json.load(urllib.request.urlopen(f"http://mail:8025/api/v1/message/{m[0]['ID']}")) if m else {}; check("whole",len(b.get("Text","").strip())>20,b.get("Text")); print("   ",b.get("Subject"),"|",b.get("Text","").strip())
done()
P
