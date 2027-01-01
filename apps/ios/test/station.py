"""A make-believe station for the app on the iPhone of the tests, where the real server cannot run: the page and the answers are the
ones that a real server gave (record.sh), and the sound is a file that never ends. The page presses its own buttons and tells how it goes.
    python3 apps/ios/test/station.py FOLDER PORT"""
import http.server, json, os, sys, threading, time, urllib.parse

ROOT, PORT = sys.argv[1], int(sys.argv[2])
SOUND = open(f"{ROOT}/sound.mp3", "rb").read()  # 128 kbit/s
DRIVE = """<script>
const say = (x) => fetch('/report', { method: 'POST', body: x })
const until = async (f, s = 40) => { for (let i = 0; i < s * 5; i++) { const v = f(); if (v) return v; await new Promise((r) => setTimeout(r, 200)) } say('GAVE UP ' + f) }
const button = (x) => document.querySelector(`[aria-label="${x}"]`)
addEventListener('error', (e) => say('ERROR ' + e.message))
;(async () => {
  say('agent ' + navigator.userAgent)
  let at = 0, on = ''
  await until(() => window.openregia)
  const was = window.openregia
  window.openregia = (o) => { if (o.event === 'time') at = o.at; else on = o.event, say('event ' + o.event); was(o) }
  await until(() => button('Listen live') || button('Stop'))
  if (localStorage.again) { say('opened again ' + !!(await until(() => button('Stop'), 20))); return }
  say('page')
  button('Listen live').click()
  await until(() => on === 'playing') && say('plays')
  await until(() => at > 8) && say('goes on')
  button('Stop').click()
  await until(() => on === 'off' && button('Listen live')) && say('stops')
  button('Listen live').click()
  await until(() => on === 'playing') && say('plays again')
  localStorage.again = 1
  say('to the background')
})()
</script>"""
began = time.time()


def note(*a):
    print(f"{time.time() - began:6.1f}", *a, flush=True)


class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def give(self, b, kind, code=200):
        self.send_response(code)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_POST(self):
        b = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path == "/report":
            note("PAGE", b.decode())
        self.give(b"{}", "application/json")

    def do_GET(self):
        p = urllib.parse.urlparse(self.path).path
        if p.startswith("/listen/"):
            return self.sound()
        if p.endswith("/events"):
            return self.events()
        for f in (ROOT + "/answers" + p + ".json", ROOT + "/web" + p):
            if os.path.isfile(f):
                kind = {"js": "text/javascript", "css": "text/css", "svg": "image/svg+xml", "json": "application/json", "woff2": "font/woff2", "html": "text/html"}
                return self.give(open(f, "rb").read(), kind.get(f.rsplit(".", 1)[-1], "application/octet-stream"))
        if p.startswith("/api/"):
            note("not known", p)
            return self.give(b"{}", "application/json", 404)
        self.give(open(ROOT + "/page.html", "rb").read().replace(b"</body>", DRIVE.encode() + b"</body>"), "text/html; charset=utf-8")

    def events(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Connection", "close")
        self.end_headers()
        try:
            while True:
                self.wfile.write(b": still here\n\n")
                time.sleep(5)
        except OSError:
            self.close_connection = True

    def sound(self):
        who = self.headers.get("User-Agent", "")
        note("LISTENS", who, self.headers.get("Range"))
        self.send_response(200)
        self.send_header("Content-Type", "audio/mpeg")
        self.send_header("Connection", "close")
        self.end_headers()
        self.close_connection = True
        sent, start = 0, time.time()
        try:
            while True:
                due = (time.time() - start + 4) * 16000
                while sent < due:
                    i = sent % len(SOUND)
                    self.wfile.write(SOUND[i : i + 4000])
                    sent += len(SOUND[i : i + 4000])
                time.sleep(0.2)
        except OSError:
            note("LEFT after", round(time.time() - start, 1), "s and", sent, "bytes")


http.server.ThreadingHTTPServer.daemon_threads = True
http.server.ThreadingHTTPServer(("127.0.0.1", PORT), H).serve_forever()
