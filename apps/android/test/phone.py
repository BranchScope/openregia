"""The app of a station on a phone: what a person does with it, and what can go wrong. It needs a phone that adb can reach, and the
instance of the live tests (rust/livetest/run.sh) with its station on air.
    python3 apps/android/test/phone.py SERVER PASSWORD [page]
With "page" it also looks at the page: old emulated phones have a browser that is too old for it."""
import collections, http.client, json, re, subprocess, sys, time, urllib.parse
import xml.etree.ElementTree as X

SERVER, PASSWORD, PAGE = sys.argv[1], sys.argv[2], "page" in sys.argv[3:]
APP, S = "com.example.radio.demo", "/api/stations/demo"
ok = failed = 0
cookie = None


def ask(method, path, body=None, raw=None):
    global cookie
    c = http.client.HTTPConnection(*SERVER.split(":"), timeout=60)
    h = {"X-OpenRegia": "1", "Content-Type": "application/json"} | ({"Cookie": cookie} if cookie else {})
    c.request(method, path, raw if raw is not None else json.dumps(body) if body is not None else None, h)
    r = c.getresponse()
    b = r.read()
    if r.getheader("set-cookie"):
        cookie = r.getheader("set-cookie").split(";")[0]
    if r.status >= 400:
        raise SystemExit(f"{method} {path}: {r.status} {b[:300]}")
    return json.loads(b) if "json" in (r.getheader("content-type") or "") else b


def adb(*a, wait=60):
    try:
        p = subprocess.run(["adb", *a], capture_output=True, timeout=wait)
    except subprocess.TimeoutExpired as e:  # the checks say what is wrong, and the log at the end says why
        print(f"       no answer after {wait} s: {' '.join(a)[:120]}", flush=True)
        return ((e.stdout or b"") + (e.stderr or b"")).decode("utf-8", "replace")
    return (p.stdout + p.stderr).decode("utf-8", "replace")


def shell(s, wait=60):
    return adb("shell", s, wait=wait)


def check(name, good, info=""):
    global ok, failed
    ok, failed = ok + bool(good), failed + (not good)
    print(("  ok   " if good else "  FAIL ") + name, "" if good else str(info)[:1500], flush=True)
    return good


def until(f, seconds=30):
    end = time.time() + seconds
    while True:
        v = f()
        if v or time.time() > end:
            return v
        time.sleep(0.5)


def player():
    """State, title and position of the session of the app."""
    s = shell("dumpsys media_session")
    m = re.search(r"OpenRegia " + re.escape(APP) + r".*?(?=\n    \S|\Z)", s, re.S)
    t = m.group(0) if m else ""
    st = re.search(r"state=(?:\w+\()?(\d+)\)?, position=(-?\d+)", t)
    title = re.search(r"description=(.*)", t)
    return int(st.group(1)) if st else 0, title.group(1) if title else "", t


STOPPED, PAUSED, PLAYING, WAITING = 1, 2, 3, 6
state = lambda: player()[0]
listening = lambda: ask("GET", "/api/public/demo/nowplaying")["listeners"]["total"]


def screen():
    shell("uiautomator dump /sdcard/w.xml", 90)
    s = adb("exec-out", "cat", "/sdcard/w.xml")
    try:
        return list(X.fromstring(s[s.index("<?xml") :].encode()).iter("node"))
    except (ValueError, X.ParseError):
        return []


def find(text):
    for n in screen():
        if text.lower() in (n.get("text", "") + " " + n.get("content-desc", "")).lower():
            return n


def tap(text, seconds=40):
    n = until(lambda: find(text), seconds)
    if n is None:
        return False
    a, b, c, d = map(int, re.findall(r"\d+", n.get("bounds")))
    shell(f"input tap {(a + c) // 2} {(b + d) // 2}")
    return True


def said():
    return " | ".join(filter(None, (n.get("text") or n.get("content-desc") for n in screen())))


def net(on):
    for x in ("wifi", "data"):
        shell(f"svc {x} {'enable' if on else 'disable'}")


def fetch(name):
    open(name, "wb").write(ask("GET", "/api/public/demo/app/android.apk"))
    return name


# ---- the server
ask("POST", "/api/auth/login", {"email": "admin@example.test", "password": PASSWORD})
ask("PUT", "/api/settings", {"base_url": "http://10.0.2.2:" + SERVER.split(":")[1]})
if ask("GET", S + "/app")["there"]:
    ask("DELETE", S + "/app")
ask("PUT", S + "/app", {"name": "Radio Uno", "package": APP})
if not any(p["title"] == "For the car" for p in ask("GET", S + "/podcasts")):
    p = ask("POST", S + "/podcasts", {"title": "For the car", "source": "manual"})["id"]
    e = ask("POST", f"{S}/podcasts/{p}/episodes", {"title": "First episode"})["id"]
    subprocess.run("ffmpeg -v error -y -f lavfi -i sine=f=500:d=90 -b:a 96k /tmp/e.mp3", shell=True, check=True)
    b = open("/tmp/e.mp3", "rb").read()
    q = urllib.parse.urlencode({"id": f"car{int(time.time())}", "offset": 0, "total": len(b), "name": "e.mp3"})
    ask("POST", f"{S}/podcasts/{p}/episodes/{e}/audio?{q}", raw=b)
check("the station is on air", until(lambda: ask("GET", "/api/public/demo/nowplaying")["now"], 60))

# Who opens and who closes, for when something is wrong: the phone is the one that is not on port PORT.
PORT = SERVER.split(":")[1]
wire = subprocess.Popen(f"exec sudo -n tcpdump -i lo -nn -q -l 'tcp port {PORT} and tcp[tcpflags] & (tcp-syn|tcp-fin|tcp-rst) != 0' > /tmp/wire.txt 2>/dev/null", shell=True)

# ---- the phone
release = shell("getprop ro.build.version.sdk").strip()
print("Android", shell("getprop ro.build.version.release").strip(), "level", release, re.findall(r"versionName=(\S+)", shell("dumpsys package com.google.android.webview com.android.webview"))[:1])
adb("uninstall", APP)
adb("logcat", "-c")
r = adb("install", fetch("/tmp/one.apk"), wait=180)
check("the phone installs it", "Success" in r, r)
r = adb("install", "-r", "apps/android/test/drive.apk", wait=180)
check("and the one that plays the car", "Success" in r, r)

r = shell(f"am instrument -w -e app {APP} org.openregia.drive/.Drive", 400)
print("\n".join("       " + x for x in r.splitlines() if ": " in x)[:2500])
for x in ("connected", "live plays", "live stops", "voice plays", "episode plays", "episode moves", "episode waits", "episode goes on", "the end"):
    check("in the car: " + x, f"\n{x}: true" in r.replace("drive=", "\n").replace("\r", ""), r[-1500:])
check("in the car: the station and its podcast", "Radio Uno | live | plays" in r and "For the car | podcast/" in r)

# It never was opened: who presses play on the headphones hears the radio.
shell(f"am start -W -n {APP}/org.openregia.app.Main")
time.sleep(4)
shell("cmd media_session dispatch play" if int(release) >= 26 else "input keyevent KEYCODE_MEDIA_PLAY")
check("the play button of the headphones starts it", until(lambda: state() == PLAYING, 40), player())
check("the server sees somebody who listens", until(lambda: listening() == 1, 30), listening())
now = ask("GET", "/api/public/demo/nowplaying")["now"]["title"]
check("the lock screen says what is on", until(lambda: ask("GET", "/api/public/demo/nowplaying")["now"]["title"] in player()[1], 40), (now, player()[1]))
n = shell("dumpsys notification --noredact")
check("there is a notification with its button", APP in n and ('"Stop"' in n or "Stop" in n), n[-800:])

shell("input keyevent KEYCODE_HOME")
shell("input keyevent KEYCODE_SLEEP")
shell("dumpsys battery unplug")
shell("dumpsys deviceidle force-idle")
time.sleep(45)
check("with the screen off it goes on", state() == PLAYING and listening() == 1, (player(), listening()))
shell("dumpsys deviceidle unforce")
shell("dumpsys battery reset")
shell("input keyevent KEYCODE_WAKEUP")
shell("wm dismiss-keyguard")

net(False)
check("without the network it waits", until(lambda: state() == WAITING, 60), player())
time.sleep(10)
net(True)
check("the network is back, and so is the radio", until(lambda: state() == PLAYING, 60), player())
ask("POST", S + "/restart")
time.sleep(3)
check("the station restarts, and the radio comes back", until(lambda: state() == PLAYING and listening() == 1, 90), (player(), listening()))
shell("cmd media_session dispatch pause" if int(release) >= 26 else "input keyevent KEYCODE_MEDIA_PAUSE")
check("the pause button stops it", until(lambda: state() in (0, STOPPED), 20) and until(lambda: listening() == 0, 30), (player(), listening()))

if PAGE:
    shell(f"am start -W -n {APP}/org.openregia.app.Main")
    check("the page is there", until(lambda: find("Listen live"), 60) is not None, said())
    check("a tap plays the radio", tap("Listen live") and until(lambda: state() == PLAYING, 40), (player(), said()))
    check("with the player of the phone alone", until(lambda: listening() == 1, 30), listening())
    check("and the page knows", until(lambda: find("Stop"), 30) is not None, said())
    shell("settings put global always_finish_activities 1")
    shell("input keyevent KEYCODE_HOME")
    time.sleep(8)
    check("the page is closed and the radio goes on", state() == PLAYING, player())
    shell(f"am start -W -n {APP}/org.openregia.app.Main")
    shell("settings put global always_finish_activities 0")
    check("a page opened later knows it is playing", until(lambda: find("Stop"), 60) is not None, said())
    check("and a tap stops it", tap("Stop") and until(lambda: state() in (0, STOPPED), 20), (player(), said()))
    shell("cmd media_session dispatch play")
    check("played from the headphones, the page follows", until(lambda: find("Stop"), 40) is not None, said())
    shell("cmd media_session dispatch pause")
    check("and stopped too", until(lambda: find("Listen live"), 40) is not None, said())

    # A new version.
    ask("PUT", S + "/app", {"name": "Radio Due"})
    fetch("/tmp/two.apk")
    shell(f"am force-stop {APP}")
    shell(f"am start -W -n {APP}/org.openregia.app.Main")
    check("the app says that there is a new one", until(lambda: find("new version of the app"), 60) is not None, said())
    r = adb("install", "-r", "/tmp/two.apk", wait=180)
    check("the phone takes it in place of the old one", "Success" in r, r)
    shell(f"am start -W -n {APP}/org.openregia.app.Main")
    check("and the notice is gone", until(lambda: find("Listen live"), 60) is not None and find("new version of the app") is None, said())

    net(False)
    time.sleep(3)
    shell(f"am force-stop {APP}")
    shell(f"am start -W -n {APP}/org.openregia.app.Main")
    check("without the network it says so", until(lambda: find("does not answer"), 60) is not None, said())
    net(True)
    time.sleep(8)
    check("and tries again when asked", tap("Try again") and until(lambda: find("Listen live"), 60) is not None, said())

log = adb("logcat", "-d", "-v", "brief")
bad = [x for x in log.splitlines() if ("FATAL EXCEPTION" in x or "ANR in" in x)]
mine = re.findall(r"(?:AndroidRuntime.*\n){1,30}", log) if bad else []
check("nothing broke", not any(APP in "".join(x) for x in mine), "".join(mine)[:3000])
if failed:
    print("how busy the computer is:", open("/proc/loadavg").read().strip(), "- the phone:", shell("cat /proc/loadavg").strip())
    said_ = collections.Counter(re.sub(r"\(\s*\d+\)|0x[0-9a-f]+", "", x)[:200] for x in log.splitlines() if re.search(r"MediaPlayer|NuPlayer|GenericSource|MediaHTTP|NuCached|AudioTrack|ForegroundService", x))
    print("\n".join(f"{n} times {x}" for x, n in said_.most_common(5)))  # few lines: a note on the page of the run has room for no more
    got = shell(f"(echo 'GET /listen/demo/radio.mp3 HTTP/1.0'; echo; sleep 4) | nc -w 4 10.0.2.2 {PORT} | wc -c", 30)
    print("the phone without the app, in four seconds:", got.strip()[:200], "bytes")
    print("\n".join(open("/tmp/wire.txt").read().splitlines()[-5:]))
subprocess.run("adb exec-out screencap -p > /tmp/phone.png", shell=True)
print(f"--- {ok} ok, {failed} failed")
sys.exit(failed > 0)
