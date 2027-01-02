"""Reads texts aloud with Supertonic 3: the same voice speaks 31 languages, and words of another one in the middle of a sentence.

The way the model is run comes from https://github.com/supertone-inc/supertonic (MIT). What is added here: numbers in words, *emphasis*
on some words, and [it: words] read the way another language does."""
import json
import re
import unicodedata

import numpy as np

from spoken import spoken

RATE = 44100
HOP = 441  # 10 ms, the step of everything that looks at the sound
LANGS = "ar bg cs da de el en es et fi fr hi hr hu id it ja ko lt lv nl pl pt ro ru sk sl sv tr uk vi".split()
TONES = {"calm": (0.75, 0.95), "": (1.0, 1.05), "lively": (1.6, 1.09)}  # how much of what makes the voice its own, and how fast

SWAP = {"–": "-", "‑": "-", "—": ", ", "_": " ", "“": '"', "”": '"', "«": '"', "»": '"', "‘": "'", "’": "'", "´": "'", "`": "'", "|": " ", "#": " ", "→": " ", "←": " ", "@": " at ", "\\": " ", "*": " ", "[": " ", "]": " ", "&": " & "}
STRESS = re.compile(r"\*(\S(?:[^*\n]{0,80}\S)?)\*")
OTHER = re.compile(r"\[([a-z]{2}): ?([^\[\]]{1,120})\]")


def marks(text):
    """The text without its marks, and for each: where its words begin, the words, the language they are in, whether to stress them."""
    out, found, at = "", [], 0

    def other(piece, strong):
        nonlocal out
        last = 0
        for m in OTHER.finditer(piece):
            plain(piece[last : m.start()], strong)
            if re.search(r"\w", m[2]):
                found.append((len(out), m[2], m[1], strong))
            out, last = out + m[2], m.end()
        plain(piece[last:], strong)

    def plain(piece, strong):
        nonlocal out
        words = piece.strip()
        if strong and re.search(r"\w", words):
            found.append((len(out) + piece.index(words), words, None, True))
        out += piece

    for m in STRESS.finditer(text):
        other(text[at : m.start()], False)
        other(m[1], True)
        at = m.end()
    other(text[at:], False)
    return out, found

# ---------------------------------------------------------------- numbers and abbreviations

PERCENT = {"it": "per cento", "en": "percent", "de": "Prozent", "fr": "pour cent", "es": "por ciento", "pt": "por cento", "nl": "procent", "pl": "procent", "ro": "la sută", "ru": "процентов", "uk": "відсотків", "ja": "パーセント", "sv": "procent", "da": "procent", "cs": "procent", "sk": "percent", "hu": "százalék", "fi": "prosenttia"}
MINUS = {"it": "meno", "en": "minus", "de": "minus", "fr": "moins", "es": "menos", "pt": "menos", "nl": "min", "pl": "minus", "ro": "minus", "ru": "минус", "uk": "мінус", "tr": "eksi", "ja": "マイナス", "sv": "minus", "da": "minus", "cs": "minus", "sk": "mínus", "hu": "mínusz", "fi": "miinus"}
MONEY = {"€": "euro", "$": {"it": "dollari", "en": "dollars", "es": "dólares", "pt": "dólares", "fr": "dollars", "de": "Dollar", "nl": "dollar", "ro": "dolari", "pl": "dolarów"}, "£": {"it": "sterline", "en": "pounds", "es": "libras", "pt": "libras", "fr": "livres", "de": "Pfund", "nl": "pond", "ro": "lire", "pl": "funtów"}}
POINT = {"en", "ja", "ko", "hi"}  # 1,250.5 and not 1.250,5
DOT = {"it": "punto", "en": "dot", "de": "Punkt", "fr": "point", "es": "punto", "pt": "ponto", "nl": "punt", "pl": "kropka", "ro": "punct", "tr": "nokta", "ru": "точка", "uk": "крапка", "ja": "ドット"}
AT = {"it": "chiocciola", "en": "at", "de": "ät", "fr": "arobase", "es": "arroba", "pt": "arroba", "nl": "apenstaartje", "pl": "małpa", "ro": "arond", "ru": "собака", "uk": "собака"}
SPACED = {"fr", "ru", "uk", "pl", "cs", "sk", "sv", "fi", "bg", "hu", "lt", "lv", "et"}  # 1 250
CASES = {"ru", "uk", "pl", "cs", "sk", "sl", "hr", "bg", "lt", "lv", "ar", "hi", "ko", "el", "et"}  # where a small number changes with the word that follows: the voice knows better

CENTS = {"it": " e ", "es": " con ", "pt": " e ", "ro": " și "}  # eight euro "and" fifty
SHORT = {  # words written short, which a voice would read as they are
    "it": {"dott.ssa": "dottoressa", "dott.": "dottor", "sig.ra": "signora", "sig.": "signor", "prof.ssa": "professoressa", "prof.": "professor", "avv.": "avvocato", "ing.": "ingegner", "tel.": "telefono", "ecc.": "eccetera"},
    "en": {"dr.": "doctor", "mr.": "mister", "mrs.": "missus", "ms.": "miss", "prof.": "professor", "vs.": "versus", "tel.": "telephone", "etc.": "et cetera"},
    "de": {"dr.": "Doktor", "hr.": "Herr", "fr.": "Frau", "prof.": "Professor", "usw.": "und so weiter", "z. b.": "zum Beispiel", "z.b.": "zum Beispiel", "tel.": "Telefon"},
    "es": {"sr.": "señor", "sra.": "señora", "dr.": "doctor", "dra.": "doctora", "prof.": "profesor", "tel.": "teléfono", "etc.": "etcétera"},
    "pt": {"sr.": "senhor", "sra.": "senhora", "dr.": "doutor", "dra.": "doutora", "prof.": "professor", "tel.": "telefone", "etc.": "et cetera"},
    "fr": {"mme": "madame", "mlle": "mademoiselle", "dr": "docteur", "tél.": "téléphone", "etc.": "et cetera"},
}


def count(n, lang):
    from num2words import num2words

    try:
        return num2words(n, lang=lang)
    except Exception:  # not in this language
        return None


def addresses(t, lang):
    """radio.example.com and people@example.com, the way they are said."""
    t = words(t, lang)
    dot, at = f" {DOT.get(lang, '.')} ", f" {AT.get(lang, 'at')} "
    t = re.sub(r"\bhttps?://(\S+?)/?(?=[\s,;]|[.!?]*(?:\s|$))", r"\1", t)
    return re.sub(r"(?<![\w.])(?:www\.)?((?:[\w-]+@)?(?:[\w-]+\.)+[a-z]{2,10})\b(?!\()", lambda m: m[1].replace(".", dot).replace("@", at), t)


def words(t, lang):
    """Titles and other words written short. At the end of a sentence the full stop stays."""
    short = SHORT.get(lang)
    if not short:
        return t

    def whole(m):
        w = short[m[1].lower()]
        last = m[1].endswith(".") and re.match(r"\s*$|\s+[A-ZÀ-Ý]", t[m.end() :]) and m[1].lower() in ("ecc.", "etc.", "usw.")
        return (w[0].upper() + w[1:] if m[1][0].isupper() else w) + ("." if last else "")

    return re.sub(r"(?<![\w.])(%s)(?!\w)" % "|".join(re.escape(k) for k in sorted(short, key=len, reverse=True)), whole, t, flags=re.I)


def telephone(m):
    """Nine digits or more in groups: a number to call. One that only separates the thousands is not."""
    groups = re.findall(r"\d+", m[0])
    if len("".join(groups)) < 9 or (m[0][0] not in "+0" and all(len(g) == 3 for g in groups[1:])):
        return m[0]
    return "\x01" + "\x01".join(groups) + "\x01"


def numbers(t, lang):
    t = re.sub(r"(?<![\d.,:/-])(?:\+ ?)?\d{1,4}(?:[ -]\d{2,4}){2,5}(?![\d:/-])(?![.,]\d)", telephone, t)
    if lang in SPACED:
        t = re.sub(r"(?<![\d.,])\d{1,3}(?:[ \u00a0\u202f]\d{3})+(?!\d)", lambda m: re.sub(r"\D", "", m[0]), t)
    group, dot = (",", ".") if lang in POINT else (".", ",")
    digits = lambda s: ", ".join(" ".join(count(int(c), lang) or c for c in s[i : i + 3]) for i in range(0, len(s), 3))  # noqa: E731
    t = re.sub(r"\x01[\d\x01]+\x01", lambda m: ", ".join(" ".join(count(int(c), lang) or c for c in p) for p in re.findall(r"\d+", m[0])), t)
    t = re.sub(r"(?<![\d.,:/])\+?\d{2,4}[ /-]\d{5,}\b|(?<![\d.,:/])\+?\d{7,}\b", lambda m: ", ".join(digits(p) for p in re.findall(r"\d+", m[0])), t)  # telephones
    t = re.sub(r"\b(\d{1,2})[/.](\d{1,2})[/.](\d{4})\b", lambda m: ", ".join((count(int(x), lang) or x) for x in m.groups()), t)
    t = re.sub(r"\b([A-Z]{1,2})(\d{1,3})\b", r"\1 \2", t)
    for sign, name in MONEY.items():
        name = name if isinstance(name, str) else name.get(lang)
        if name:
            t = re.sub(r"%s ?(\d[\d.,]*\d|\d)" % re.escape(sign), r"\1 " + name, t)
            t = re.sub(r"(\d) ?%s" % re.escape(sign), r"\1 " + name, t)
    coins = "|".join({x if isinstance(x, str) else x.get(lang, "euro") for x in MONEY.values()} | {"евро"})
    t = re.sub(r"(?<![\d.,])(\d[\d.,]*)%s(\d\d) (%s)(s?)\b" % (re.escape(dot), coins), lambda m: m[1] + " " + ((m[3] + m[4]).rstrip("s") if lang == "en" and m[1] == "1" else m[3] + m[4]) + (CENTS.get(lang, " ") + str(int(m[2])) if int(m[2]) else ""), t, flags=re.I)
    if lang in PERCENT:
        t = re.sub(r"(\d) ?%", r"\1 " + PERCENT[lang], t)
    if lang in MINUS:
        t = re.sub(r"(?<![\w.,])-(\d)", MINUS[lang] + r" \1", t)

    def one(m):
        s = m[0].replace(group, "") if re.fullmatch(r"\d{1,3}(%s\d{3})+(%s\d+)?" % (re.escape(group), re.escape(dot)), m[0]) else m[0]
        s = s.replace(dot, ".")
        try:
            n = float(s) if "." in s else int(s)
        except ValueError:
            return m[0]
        if lang in CASES and isinstance(n, int) and n < 1000:
            return m[0]
        words = count(n, lang) or m[0]
        return words.replace(" punto ", " coma ") if lang == "es" else words

    return re.sub(r"(?<![\d.,:/])\d[\d.,]*\d(?!\d|[:/]\d)|(?<![\d.,:/])\d(?![\d.,:/]*\d)", one, t)


def capitals(t):
    """Whole words in capitals would be spelled: RADIO becomes Radio, RTL stays."""
    t = re.sub(r"\b[^\W\d_]{4,}\b", lambda m: m[0].capitalize() if m[0].isupper() and re.search("[AEIOUYÀÈÉÌÒÙАЕИОУЫЭЮЯІ]", m[0]) else m[0], t)
    return re.sub(r"\b([^\W\d_]{2,3})((?: [^\W\d_]{2,3})+)\b", lambda m: m[0].title() if m[0].isupper() and re.search("[AEIOU]", m[1]) else m[0], t)


# ---------------------------------------------------------------- the voice


class Natural:
    def __init__(self, get, threads=2):
        """get gives the content of one of the files of the voice."""
        import onnxruntime as ort

        ort.disable_telemetry_events()
        o = ort.SessionOptions()
        o.intra_op_num_threads, o.inter_op_num_threads = threads, 1
        o.enable_cpu_mem_arena = o.enable_mem_pattern = False  # it gives the memory back between one sentence and the other
        o.add_session_config_entry("session.intra_op.allow_spinning", "0")
        self.length, self.text, self.paint, self.sound = (ort.InferenceSession(get(n + ".onnx"), o, providers=["CPUExecutionProvider"]) for n in ("duration_predictor", "text_encoder", "vector_estimator", "vocoder"))
        self.ids, c = json.loads(get("unicode_indexer.json")), json.loads(get("tts.json"))
        k = c["ttl"]["chunk_compress_factor"]
        self.step, self.dim = c["ae"]["base_chunk_size"] * k, c["ttl"]["latent_dim"] * k
        self.get, self.styles = get, {}
        self.take = 0  # the same words read another way: see care.py

    def style(self, name, much=1.0):
        """much moves the voice away from the average of the others: more of its own character."""
        if name not in self.styles:
            s = json.loads(self.get(name + ".json"))
            self.styles[name] = [np.array(s[k]["data"], np.float32).reshape(s[k]["dims"]) for k in ("style_ttl", "style_dp")]
        if much == 1:
            return self.styles[name]
        mean = np.mean([self.style(name[0] + n)[0] for n in "12345"], 0)
        look, pace = self.styles[name]
        return [mean + np.float32(much) * (look - mean), pace]

    def clean(self, t):
        t = "".join(SWAP.get(c, c) for c in t)
        t = "".join(c for c in unicodedata.normalize("NFKD", t) if ord(c) < len(self.ids) and self.ids[ord(c)] >= 0)
        return re.sub(r"\s+", " ", re.sub(r" +([,.!?;:'])", r"\1", t)).strip()

    def lasts(self, text, lang, style):
        """How many seconds a text takes, and the text the way the voice wants it."""
        t = self.clean(text)
        t = f"<{lang}>{t if re.search(r'[.!?;:,)…。」]$|[\"\'´]$', t) else t + '.'}</{lang}>"
        ids, mask = np.array([[self.ids[ord(c)] for c in t]], np.int64), np.ones((1, 1, len(t)), np.float32)
        return self.length.run(None, {"text_ids": ids, "style_dp": style[1], "text_mask": mask})[0], t, ids, mask

    def say(self, text, lang, style, speed, steps=8):
        """One sentence, or a few short ones."""
        if not re.search(r"\w", text):
            return np.zeros(0, np.float32)
        look = style[0]
        d, t, ids, mask = self.lasts(text, lang, style)
        d = d / speed
        emb = self.text.run(None, {"text_ids": ids, "style_ttl": look, "text_mask": mask})[0]
        n = int(d[0] * RATE)
        size = (n + self.step - 1) // self.step
        x = np.random.default_rng(len(t) + 7919 * self.take).standard_normal((1, self.dim, size)).astype(np.float32)  # the same words, and the same take, always sound the same
        room = np.ones((1, 1, size), np.float32)
        for i in range(steps):
            x = self.paint.run(None, {"noisy_latent": x, "text_emb": emb, "style_ttl": look, "text_mask": mask, "latent_mask": room, "current_step": np.array([i], np.float32), "total_step": np.array([steps], np.float32)})[0]
        return self.sound.run(None, {"latent": x})[0].reshape(-1)[:n]

    def marked(self, text, lang, style, speed):
        """A sentence with *words to stress* and [en: words of another language]."""
        out, todo = marks(text)
        x = self.say(out, lang, style, speed)
        found = []
        till = lambda n: float(self.lasts(out[:n], lang, style)[0][0]) if out[:n].strip() else 0.0  # noqa: E731
        for start, words, other, strong in todo:
            alone = trim(self.say(words, lang, style, speed))
            place = find(x, alone, (till(start) + till(start + len(words))) / 2 / till(len(out)))
            if place:
                found.append((*place, words, other, strong))
        for a, b, words, other, strong in sorted(found, reverse=True):
            if other in LANGS and other != lang:
                y, before = trim(self.say(words + ",", other, style, speed)), len(x)
                x = put(x, a, b, y)
                b += len(x) - before
            if strong:
                x = stress(x, a, b)
        return x

    def read(self, text, lang, name, speed=1.0, tone=""):
        much, pace = TONES.get(tone, TONES[""])
        style = self.style(name, much)
        speed = min(max(speed * pace, 0.5), 2)
        parts = []
        for block in re.split(r"\n+", text):
            for s in pieces(capitals(numbers(spoken(addresses(block, lang), lang), lang))):
                x = self.marked(s, lang, style, speed)
                if len(x):
                    parts += [x, np.zeros(int(RATE * 0.22 / speed), np.float32)]
            if parts:
                parts.append(np.zeros(int(RATE * 0.3), np.float32))
        x = np.concatenate(parts[:-2] or [np.zeros(1, np.float32)])
        return level(x)


def pieces(t, most=220):
    """Sentences, the short ones together."""
    out = []
    for s in re.findall(r".+?(?:[.!?…。！？]+[\"')\]]*(?=\s|$)|$|(?<=[。！？]))", t.strip()):
        if out and len(out[-1]) + len(s) < most and len(out[-1]) < 60:
            out[-1] += " " + s.strip()
        else:
            out.append(s.strip())
    long = []
    for s in out:
        while len(s) > most:  # a sentence too long is cut where there is a comma, or at least a space
            i = max(s.rfind(c, 40, most) for c in (", ", "; ", ": "))
            i = i if i > 0 else s.rfind(" ", 40, most)
            i = i if i > 0 else most
            long.append(s[: i + 1].strip())
            s = s[i + 1 :].strip()
        long.append(s)
    return [s for s in long if s]


def level(x):
    """Every voice as loud as the others, whatever they say."""
    on = np.abs(x) > 0.01
    if not on.any():
        return x
    g = 0.14 / np.sqrt(np.mean(x[on] ** 2))
    x = x * g
    return np.where(np.abs(x) > 0.7, np.sign(x) * (0.7 + 0.27 * np.tanh((np.abs(x) - 0.7) / 0.27)), x)  # the peaks bend, and never break


# ---------------------------------------------------------------- where some words are, and what to do with them


def looks(x):
    """What a sound looks like, every 10 ms."""
    w = 4 * HOP
    x = np.pad(x, (w // 2, w // 2 + HOP))
    f = np.abs(np.fft.rfft(np.lib.stride_tricks.sliding_window_view(x, w)[::HOP] * np.hanning(w), 2048)) ** 2
    hz = np.fft.rfftfreq(2048, 1 / RATE)
    e = 700 * np.expm1(np.linspace(np.log1p(80 / 700), np.log1p(7600 / 700), 34))
    bank = np.stack([np.clip(np.minimum((hz - a) / (b - a), (c - hz) / (c - b)), 0, None) for a, b, c in zip(e, e[1:], e[2:])], 1)
    s = np.log(f @ bank + 1e-6)
    return s - s.mean(1, keepdims=True)


def trim(x):
    e = np.convolve(x**2, np.ones(HOP) / HOP, "same")
    on = np.flatnonzero(e > e.max() * 1e-3) if len(x) else []
    return x[on[0] : on[-1]] if len(on) else x


def find(whole, part, near, spread=0.12):
    """Where the words of part are, in samples: the same voice says them alone, and the most similar stretch is looked for around the
    place where they should be, from 0 to 1."""
    a, b = looks(part), looks(whole)
    lo, hi = max(0, int((near - spread) * len(b)) - len(a) // 2), min(len(b), int((near + spread) * len(b)) + len(a) // 2)
    b = b[lo:hi]
    if len(a) < 5 or len(b) < len(a) // 2 + 3:
        return None
    d = np.sqrt(((a[:, None] - b[None]) ** 2).mean(2))
    cost, start = d[0], np.arange(len(b))
    for row in d[1:]:  # at most twice as fast, and as slow as it likes
        ways = np.stack([cost + 0.3, np.r_[np.inf, cost[:-1]], np.r_[np.inf, np.inf, cost[:-2]] + 0.3])
        from_ = np.stack([start, np.r_[0, start[:-1]], np.r_[0, 0, start[:-2]]])
        k = ways.argmin(0)
        i = np.arange(len(b))
        cost, start = ways[k, i] + row, from_[k, i]
    e = int(cost.argmin())
    return int(start[e] + lo) * HOP, min(int(e + 3 + lo) * HOP, len(whole))


def stretch(x, k):
    """Lasts k times longer, with the same pitch."""
    n, hop = 4 * HOP, 2 * HOP
    w = np.hanning(n + 1)[:n]
    out = np.zeros(int(len(x) * k) + 2 * n, np.float32)
    x = np.pad(x, (n, 3 * n))
    at, last = 0, None
    while at + n < len(out):
        p = int(at / k) + n
        if p + 2 * n > len(x):
            break
        if last is not None:  # the wave goes on from where it was
            want = x[last + hop : last + hop + n]
            p = max(range(max(0, p - HOP), min(len(x) - n, p + HOP), 4), key=lambda q: float(want[::3] @ x[q : q + n : 3]), default=p)
        out[at : at + n] += w * x[p : p + n]
        at, last = at + hop, p
    return out


def put(x, a, b, y, edge=HOP):
    """Puts y in the place of a stretch of x, without a click."""
    a, b = max(edge, a), min(len(x) - edge, b)
    if b - a < 4 * edge or len(y) < 4 * edge:
        return x
    y, f = y.copy(), np.linspace(0, 1, 2 * edge, dtype=np.float32)
    y[: 2 * edge] = y[: 2 * edge] * f + x[a - edge : a + edge] * (1 - f)
    y[-2 * edge :] = y[-2 * edge :] * (1 - f) + x[b - edge : b + edge] * f
    return np.concatenate([x[: a - edge], y, x[b + edge :]])


def stress(x, a, b, longer=1.16, higher=1.4, louder=3.0):
    """The way a speaker stresses some words: slower, higher and louder."""
    p, edge = 2 ** (higher / 12), HOP
    a, b = max(edge, a), min(len(x) - edge, b)
    if b - a < 4 * edge:
        return x
    n = int((b - a + 2 * edge) * longer)
    y = stretch(x[a - edge : b + edge], longer * p)
    y = np.interp(np.arange(n) * p, np.arange(len(y)), y).astype(np.float32)
    rise = np.minimum(np.minimum(np.arange(n), np.arange(n)[::-1]) / (4 * HOP), 1)
    y *= (1 + (10 ** (louder / 20) - 1) * (0.5 - 0.5 * np.cos(np.pi * rise))).astype(np.float32)
    return put(x, a, b, y)
