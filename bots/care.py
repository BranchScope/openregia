"""A natural voice that takes its time: it reads every sentence a few times and keeps the take that moves most like a person who reads,
leaves the pauses a person leaves, and comes out with the sound of a voice on the radio. It costs processor time, not memory."""
import time
import zlib

import numpy as np

from natural import HOP, RATE, TONES, addresses, capitals, level, looks, numbers, pieces
from spoken import spoken

TAKES = 4
PAUSES = {".": 0.45, "!": 0.42, "?": 0.48, "…": 0.55, ":": 0.26, ";": 0.3}  # seconds after a sentence that ends like this
PAUSE, PARAGRAPH = 0.2, 0.75
BREATH = 0  # after how many letters without one the voice breathes in before the next sentence; 0 is never
# How people move when they read: what is in the middle, and how far from it they usually go. Measured with this same code on recordings
# of FLEURS-R (CC BY 4.0), sixty in Italian and sixty in English. In the other languages, what is between the two.
PEOPLE = {
    "it": {"move": (1.94, 0.46), "wide": (6.39, 1.62), "fall": (-2.63, 1.02)},
    "en": {"move": (3.41, 0.56), "wide": (11.41, 1.94), "fall": (-4.32, 2.7)},
    "": {"move": (2.7, 0.9), "wide": (8.9, 3.0), "fall": (-3.3, 2.1)},
}


def pitch(x):
    """The note of the voice every 10 ms, in semitones from its middle one. Not a number where there is no voice."""
    y = x[: len(x) // 4 * 4].reshape(-1, 4).mean(1)
    n, hop, low, high = 440, HOP // 4, RATE // 4 // 420, RATE // 4 // 65
    if len(y) < 2 * n:
        return np.full(1, np.nan)
    f = np.lib.stride_tricks.sliding_window_view(y, n)[::hop]
    f = (f - f.mean(1, keepdims=True)) * np.hanning(n)
    same = np.fft.irfft(np.abs(np.fft.rfft(f, 1024)) ** 2)[:, : high + 2]
    loud = same[:, 0].copy()
    same /= (loud[:, None] + 1e-9) * (1 - np.arange(high + 2) / n * 0.9)  # the window takes away from the low notes: give it back
    look = same[:, low:high] * (1 - 0.0006 * np.arange(low, high))  # of two octaves, the one above
    at = look.argmax(1) + low
    k = np.arange(len(at))
    a, b, c = same[k, at - 1], same[k, at], same[k, at + 1]
    lag = at + np.where(np.abs(a - 2 * b + c) > 1e-6, 0.5 * (a - c) / (a - 2 * b + c + 1e-12), 0).clip(-0.5, 0.5)
    on = (b > 0.55) & (loud > np.percentile(loud, 95) * 0.01)
    if on.sum() < 10:
        return np.full(1, np.nan)
    st = -12 * np.log2(lag)
    st = np.where(on, st - np.median(st[on]), np.nan)
    return np.where(np.abs(st) < 11, st, np.nan)


def manner(x):
    """How a take moves, how wide, and where it ends compared with where it was."""
    st = pitch(x)
    v = st[~np.isnan(st)]
    if len(v) < 30:
        return None
    return {"move": float(v.std()), "wide": float(np.percentile(v, 95) - np.percentile(v, 5)), "fall": float(v[-12:].mean()), "start": float(v[:12].mean())}


def far(a, b):
    """How different two takes of the same words are. A take with a word wrong is far from all the others."""
    a, b = looks(a)[::2], looks(b)[::2]
    d = np.sqrt(((a[:, None] - b[None]) ** 2).mean(2))
    cost = np.full(len(b), np.inf)
    cost[: max(3, len(b) // 20)] = d[0, : max(3, len(b) // 20)]
    for row in d[1:]:
        cost = np.minimum(np.minimum(cost + 0.3, np.r_[np.inf, cost[:-1]]), np.r_[np.inf, np.inf, cost[:-2]] + 0.3) + row
    return float(cost[-max(3, len(b) // 20) :].min() / len(a))


def best(takes, lang="", before=None):
    """The number of the take to keep: not one that differs from the others, and of the rest the one that reads most like a person.
    before is the manner of the sentence that came just before: two that begin and end on the same note sound like a machine."""
    good = list(range(len(takes)))
    if len(takes) > 2:
        gap = np.array([[far(a, b) if i != j else 0 for j, b in enumerate(takes)] for i, a in enumerate(takes)])
        alone = np.array([np.median(np.delete(g, i)) for i, g in enumerate(gap)])
        good = [i for i in good if alone[i] <= np.median(alone) * 1.25] or good
    score = {}
    for i in good:
        m = manner(takes[i])
        if m is None:
            continue
        score[i] = sum(min(abs(m[k] - mid) / wide, 3) for k, (mid, wide) in PEOPLE.get(lang, PEOPLE[""]).items())
        if before:
            score[i] += 0.5 * max(0, 1 - abs(m["start"] - before["start"])) + 0.5 * max(0, 1 - abs(m["fall"] - before["fall"]))
    return min(score, key=score.get) if score else good[0]


def bare(x):
    """Without the silence around it, which changes from take to take. Soft endings stay whole."""
    e = np.convolve(x**2, np.ones(HOP) / HOP, "same")
    on = np.flatnonzero(e > max(e.max() * 1e-4, 1e-9))
    if len(x) < 3 * HOP or not len(on):
        return x[:0]
    x = x[max(0, on[0] - 3 * HOP) : on[-1] + 5 * HOP].copy()
    edge = np.linspace(0, 1, HOP, dtype=np.float32)
    x[:HOP] *= edge
    x[-HOP:] *= edge[::-1]
    return x


def breaths(todo):
    """Who has read a lot breathes in before going on."""
    if not BREATH:
        return todo
    out, since = [], 0
    for s, last in todo:
        out.append(("<breath> " + s if since >= BREATH else s, last))
        since = len(s) + (since if since < BREATH else 0)
    return out


def pause(sentence, last, speed):
    """Nobody leaves the same silence twice: it changes a little with the words."""
    s = PARAGRAPH if last else PAUSES.get(sentence.rstrip("\"')] ")[-1:], PAUSE)
    return s * (0.88 + zlib.crc32(sentence.encode()) % 25 / 100) / speed


def radio(x):
    """What a radio does to a voice: no rumble, less mud, a little presence, and the quiet words closer to the loud ones. No echo."""
    if len(x) < RATE // 10:
        return x
    n = len(x) + RATE // 10
    hz = np.fft.rfftfreq(n, 1 / RATE) + 1e-3
    bell = lambda at, wide, db: db * np.exp(-0.5 * (np.log2(hz / at) / wide) ** 2)  # noqa: E731
    db = bell(320, 0.6, -2.0) + bell(3400, 0.7, 2.0) + bell(11000, 0.6, 1.0) - 10 * np.log10(1 + (75 / hz) ** 4)
    y = np.fft.irfft(np.fft.rfft(x, n) * 10 ** (db / 20), n)[: len(x)]
    k = np.sqrt(np.convolve(y**2, np.ones(2 * HOP) / (2 * HOP), "same")[::HOP] + 1e-10)
    loud = 20 * np.log10(k)
    top = np.percentile(loud, 90)
    down = -np.maximum(loud - (top - 12), 0) * (1 - 1 / 2.2)  # above this, 2.2 dB become one
    down = np.convolve(np.pad(down, 4, "edge"), np.hanning(11)[1:-1] / np.hanning(11).sum(), "valid")
    return (y * 10 ** (np.interp(np.arange(len(y)), np.arange(len(down)) * HOP, down) / 20)).astype(np.float32)


def careful(voice, text, lang, name, speed=1.0, tone="", within=100.0, enough=lambda: False):
    """Reads a text with care. The first take of every sentence comes first: if the time within which it is wanted is short, or somebody
    else is waiting (enough), there are fewer takes to choose from, and never a missing sentence."""
    began = time.monotonic()
    much, pace = TONES.get(tone, TONES[""])
    style, speed = voice.style(name, much), min(max(speed * pace, 0.5), 2)
    todo = []
    for block in filter(str.strip, text.split("\n")):
        l = pieces(capitals(numbers(spoken(addresses(block, lang), lang), lang)))
        todo += [(s, i == len(l) - 1) for i, s in enumerate(l)]
    todo = breaths(todo)
    takes = [[] for _ in todo]
    for n in range(TAKES):
        for i, (s, _) in enumerate(todo):
            if n and (enough() or (time.monotonic() - began) * (1 + 1 / (n * len(todo) + i)) > within):
                break
            voice.take = n
            takes[i].append(voice.marked(s, lang, style, speed * (1 + (0, 0.03, -0.03, 0.015)[n % 4])))
    voice.take = 0
    parts, before = [], None
    for (s, last), l in zip(todo, takes):
        l = [x for x in l if len(x)]
        if not l:
            continue
        x = l[best(l, lang, before)]
        before = manner(x)
        parts += [bare(x), np.zeros(int(RATE * pause(s, last, speed)), np.float32)]
    return level(radio(np.concatenate(parts[:-1] or [np.zeros(1, np.float32)])))
