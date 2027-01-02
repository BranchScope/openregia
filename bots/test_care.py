"""The voice that takes its time: which take it keeps, the pauses, and what happens when there is no time. It needs no files of the voice."""
import time

import numpy as np

import care
from care import bare, best, careful, far, manner, pause, pitch, radio
from natural import RATE


def hum(notes, each=0.16, noise=0.0, seed=1):
    """Something like a voice: a buzz that follows some notes, in semitones above 120 Hz."""
    f = np.repeat(120 * 2 ** (np.array(notes) / 12), int(RATE * each))
    f = np.convolve(np.pad(f, 2000, "edge"), np.ones(4001) / 4001, "valid")
    p = 2 * np.pi * np.cumsum(f) / RATE
    x = sum(np.sin(k * p) / k for k in range(1, 20))
    beat = 0.55 + 0.45 * np.sin(2 * np.pi * np.arange(len(x)) / RATE / each)
    return (0.08 * x * beat + noise * np.random.default_rng(seed).standard_normal(len(x))).astype(np.float32)


melody = [0, 2, 4, 3, 1, -1, 2, 5, 3, 0, -2, -4, -1, 1, 0, -3]
m = manner(hum(melody))
assert abs(m["move"] - np.std(melody)) < 0.8 and 6 < m["wide"] < 11, m
assert manner(hum([0] * 16))["move"] < 0.2 and manner(np.zeros(RATE, np.float32)) is None and np.isnan(pitch(np.zeros(10))).all()

# The flat take loses, and so does the one that says something else
flat = hum([0, 0.1] * 8)
assert best([flat, hum(melody)]) == 1 and best([hum(melody), flat]) == 0
noise = np.random.default_rng(3).standard_normal(len(flat)).astype(np.float32) * 0.1
same = [hum(melody, noise=0.002, seed=s) for s in range(3)]
assert far(same[0], same[1]) < far(same[0], noise)
assert best([noise, *same]) != 0

assert len(bare(np.zeros(RATE, np.float32))) == 0 and len(bare(np.zeros(5, np.float32))) == 0
b = bare(np.concatenate([np.zeros(RATE), hum(melody), np.zeros(RATE)]).astype(np.float32))
assert 0 <= len(b) - len(hum(melody)) < RATE / 4 and b[0] == b[-1] == 0

# No two silences alike, longer after a sentence than after a comma, and in the same place always the same
p = [pause(f"Sentence number {i}.", False, 1) for i in range(20)]
assert len(set(p)) > 8 and 0.38 < min(p) < max(p) < 0.55 and pause("A comma,", False, 1) < min(p) < max(p) < pause("The end.", True, 1)
assert pause("Once.", False, 1) == pause("Once.", False, 1) == 2 * pause("Once.", False, 2)

# The sound of the radio changes the tone, not the length, and never breaks
x = hum(melody * 3)
y = radio(x)
assert len(y) == len(x) and np.isfinite(y).all() and np.abs(y).max() < 1.5 * np.abs(x).max()
quiet, loud = hum(melody) * 0.3, hum(melody)
span = lambda z: np.sqrt(np.mean(z[len(z) // 2 :] ** 2)) / np.sqrt(np.mean(z[: len(z) // 2] ** 2))  # noqa: E731
assert span(radio(np.concatenate([quiet, loud]))) < span(np.concatenate([quiet, loud]))

todo = [("a" * 60, False), ("b" * 60, False), ("c" * 60, True), ("d" * 60, False)]
assert care.breaths(todo) == todo
care.BREATH = 100
assert [s.startswith("<breath> ") for s, _ in care.breaths(todo)] == [False, False, True, False] and [e for _, e in care.breaths(todo)] == [e for _, e in todo]
care.BREATH = 0


class Fake:
    take, slow = 0, 0.0

    def __init__(self):
        self.said = []

    def style(self, name, much):
        return name

    def marked(self, text, lang, style, speed):
        time.sleep(self.slow)
        self.said.append((text, self.take))
        return hum(melody if self.take == 2 else [0, 0.1] * 8)


v = Fake()
a = careful(v, "One sentence that is long enough to stay by itself, with many words in it. Another one, which is as long as the first was, or nearly.\nThe end of it.", "en", "F1")
assert v.take == 0 and [t for _, t in v.said] == [0] * 3 + [1] * 3 + [2] * 3 + [3] * 3 and np.abs(a).max() <= 1
v = Fake()
v.slow = 0.05
b = careful(v, "One sentence that is long enough to stay by itself, with many words in it. Another one, which is as long as the first was, or nearly.\nThe end of it.", "en", "F1", within=0.2)
assert 3 <= len(v.said) < 12 and [t for _, t in v.said[:3]] == [0] * 3 and abs(len(a) - len(b)) < RATE
v = Fake()
careful(v, "One sentence that is long enough to stay by itself, with many words in it. Another one, which is as long as the first was, or nearly.", "en", "F1", enough=lambda: len(v.said) > 2)
assert [t for _, t in v.said] == [0, 0, 1]  # somebody else came: what is there is enough
assert len(careful(Fake(), "", "en", "F1")) == 1
assert care.TAKES == 4
print("ok")
