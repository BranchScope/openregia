"""What the voice does with a text before and after reading it. It needs no files of the voice."""
import asyncio
import pathlib
import tempfile

import numpy as np

import voice
from natural import RATE, STRESS, addresses, capitals, find, marks, numbers, pieces, put, stress, stretch, trim


def said(t, lang):
    return capitals(numbers(addresses(t, lang), lang))


for lang, text, want in (
    ("it", "Sono le 15 e 5, 21 gradi.", "Sono le quindici e cinque, ventuno gradi."),
    ("it", "Costa 12,50 € e -3 gradi", "Costa dodici euro e cinquanta e meno tre gradi"),
    ("it", "Ridotto 5,00 euro, in cassa €12,05", "Ridotto cinque euro, in cassa dodici euro e cinque"),
    ("en", "It is $8.50 or 20.00 pounds", "It is eight dollars fifty or twenty pounds"),
    ("fr", "8,50 euros", "huit euros cinquante"),
    ("en", "€1.50, 1.50 euros, $1.20, 2.10 euros", "one euro fifty, one euro fifty, one dollar twenty, two euros ten"),
    ("it", "Chiama lo 0532 417 208 o il +39 347 123 4567", "Chiama lo zero cinque tre due, quattro uno sette, due zero otto o il tre nove, tre quattro sette, uno due tre, quattro cinque sei sette"),
    ("fr", "01 23 45 67 89, 1 250 personnes", "zéro un, deux trois, quatre cinq, six sept, huit neuf, mille deux cent cinquante personnes"),
    ("en", "100 200 300", "one hundred two hundred three hundred"),
    ("it", "Il dott. Bianchi e la sig.ra Neri, musica, ecc. Poi basta", "Il dottor Bianchi e la signora Neri, musica, eccetera. Poi basta"),
    ("en", "Dr. Lee vs. Mr. Hall", "Doctor Lee versus Mister Hall"),
    ("it", "Il 45% del 1.250", "Il quarantacinque per cento del milleduecentocinquanta"),
    ("it", "Scrivi a ciao@radio.it", "Scrivi a ciao chiocciola radio punto it"),
    ("en", "It's 3:05 PM, 1,250 people", "It's 3:05 PM, one thousand, two hundred and fifty people"),
    ("en", "Visit https://radio.example.com/ now", "Visit radio dot example dot com now"),
    ("it", "RADIO ROMA e RTL", "Radio Roma e RTL"),
):
    got = said(text, lang)
    assert got == want or lang == "it" and got == want.replace("cinque zero", "cinquanta") or got == want.replace(" cinque zero", " cinque"), (got, want)

assert pieces("Uno. Due. " + "tre " * 100) and all(len(p) <= 221 for p in pieces("Uno. Due. " + "tre " * 100))
assert STRESS.search("dillo *adesso* qui")[1] == "adesso" and not STRESS.search("2 * 3 * 4")

assert marks("E ora *[en: Time Signal]*, *di chi* sai [en: The Band]!") == ("E ora Time Signal, di chi sai The Band!", [(6, "Time Signal", "en", True), (19, "di chi", None, True), (30, "The Band", "en", False)])
assert marks("niente") == ("niente", []) and marks("[en: ] *!*") == ("  !", []) and marks("*il [en: Best Of] vero*")[1] == [(0, "il", None, True), (3, "Best Of", "en", True), (11, "vero", None, True)]

# A word is found where it is, and what replaces it or stresses it leaves the rest alone
t = np.arange(RATE) / RATE
tone = lambda f, s: (0.3 * np.sin(2 * np.pi * f * t[: int(RATE * s)])).astype(np.float32)  # noqa: E731
word = np.concatenate([tone(700, 0.2), tone(1800, 0.2)])
whole = np.concatenate([tone(300, 0.5), word, tone(450, 0.6)])
a, b = find(whole, word, 0.47)
assert abs(a - 0.5 * RATE) < 0.05 * RATE and abs(b - 0.9 * RATE) < 0.05 * RATE, (a / RATE, b / RATE)
other = put(whole, a, b, tone(1000, 0.7))
assert abs(len(other) - (len(whole) - (b - a) + 0.7 * RATE)) < 0.05 * RATE and np.abs(np.diff(other)).max() < 0.12
strong = stress(whole, a, b)
assert len(strong) > len(whole) and np.abs(strong).max() < 0.5 and np.allclose(strong[: a - 2000], whole[: a - 2000])
assert abs(len(trim(stretch(tone(500, 0.5), 1.2))) / RATE - 0.6) < 0.07

# The process: it answers, says what went wrong, starts again after a crash, and goes away when nobody needs it
fake = '''import json, struct, sys, os, signal, time
late = []
signal.signal(signal.SIGURG, lambda *_: late.append(1))
for line in sys.stdin:
    j = json.loads(line)
    if j.get("text") == "die": os._exit(9)
    if j.get("text") == "slow":
        end = time.time() + 20
        while time.time() < end and not late: time.sleep(0.02)
        j["text"] = "hurried" if late else "slow"
    good, a = (0, b"memory") if j.get("text") == "no" else (1, j.get("text", "").encode())
    sys.stdout.buffer.write(struct.pack("<BI", good, len(a)) + a); sys.stdout.flush()
'''


async def process():
    with tempfile.TemporaryDirectory() as d:
        (pathlib.Path(d) / "reader.py").write_text(fake)
        voice.__file__ = d + "/voice.py"
        r = voice.Reader()
        assert await r.ask({"text": "ciao"}) == b"ciao"
        first = r.p.pid
        for bad in ("no", "die"):
            try:
                await r.ask({"text": bad})
                raise AssertionError(bad)
            except voice.Wrong as e:
                assert str(e) == "memory"
        assert await r.ask({"text": "again"}) == b"again" and r.p.pid != first
        r.hurry()  # nobody is being read: nothing to hurry
        slow = asyncio.create_task(r.ask({"text": "slow"}))
        await asyncio.sleep(0.3)
        r.hurry()
        assert await asyncio.wait_for(slow, 5) == b"hurried"
        await r.rest("")
        assert r.p
        r.used -= 1000
        await r.rest("http://somewhere/")
        assert r.p
        r.used -= 1000
        await r.rest("")
        assert r.p is None


asyncio.run(process())


# Who has little time makes the one before it hurry, and is not hurried itself
async def queue():
    told, hurried, sent = [], [], []

    class Api:
        async def send(self, path, sound, wrong):
            sent.append((path, wrong))

    class Slow:
        async def ask(self, job):
            told.append((job["id"], job["hurry"]))
            await asyncio.sleep(0.05)
            return b"x"

        async def rest(self, soon):
            pass

        def hurry(self):
            hurried.append(1)

    v = voice.Voices(Api())
    v.reader = Slow()
    jobs = [{"id": 1, "name": "F1"}, {"id": 2, "name": "F1"}, {"id": 3, "name": "F1", "soon": True}, {"id": 4, "name": "F1"}]
    v.take(jobs[:1])
    await asyncio.sleep(0.01)
    v.take(jobs)
    await asyncio.sleep(0.5)
    assert told == [(1, False), (2, True), (3, False), (4, False)] and len(hurried) == 1 and len(sent) == 4 and not v.soon, (told, hurried, sent)


asyncio.run(queue())
print("ok")
