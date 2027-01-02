"""Dates, years, times, places in a ranking and units, written the way people say them in Italian and English. The other languages
stay as they are written: there the voice knows better than these rules."""
import re

from num2words import num2words

MONTHS = {
    "it": "gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre".split(),
    "en": "January February March April May June July August September October November December".split(),
}
UNITS = {
    "it": {"km/h": "chilometri all'ora", "km": "chilometri", "kg": "chili", "cm": "centimetri", "mm": "millimetri", "°C": "gradi"},
    "en": {"km/h": "kilometers an hour", "mph": "miles an hour", "km": "kilometers", "kg": "kilos", "cm": "centimeters", "mm": "millimeters", "°F": "degrees", "°C": "degrees"},
}
RANKS = "posto|posizione|premio|classificat[oa]|tempo|anniversario|compleanno|giorno|giornata|turno|piano|edizione|puntata|episodio|secolo"


def ordinal(n, lang):
    return num2words(int(n), lang=lang, to="ordinal")


def feminine(word):
    return word[:-1] + "a"


def year(n):
    """1998 is nineteen ninety-eight, 2027 is twenty twenty-seven, 2005 is two thousand five."""
    n = int(n)
    return num2words(n).replace(" and ", " ") if 2000 <= n <= 2009 else num2words(n, to="year")


def spoken(t, lang):
    if lang not in MONTHS or not re.search(r"\d", t):
        return t
    for unit, name in UNITS[lang].items():
        t = re.sub(r"(\d) ?%s(?![\w/])" % re.escape(unit), r"\1 " + name, t)
    return italian(t) if lang == "it" else english(t)


def italian(t):
    month = "|".join(MONTHS["it"])
    t = re.sub(r"(?<![\d/.])(\d{1,2})[/.](\d{1,2})[/.]((?:19|20)\d\d)(?!\d)", lambda m: f"{m[1]} {MONTHS['it'][int(m[2]) - 1]} {m[3]}" if 1 <= int(m[2]) <= 12 and 1 <= int(m[1]) <= 31 else m[0], t)
    t = re.sub(r"(?<![\d.,:/])(?:1|01)[°º]? (?=(?:%s)\b)" % month, "primo ", t, flags=re.I)
    t = re.sub(r"(?<![\d.,:/])(\d{1,3})[°º](?= (?:%s)\b)" % RANKS, lambda m: ordinal(m[1], "it"), t, flags=re.I)
    t = re.sub(r"(?<![\d.,:/])(\d{1,3})ª", lambda m: feminine(ordinal(m[1], "it")), t)
    t = re.sub(r"(\d)°(?!\w)", r"\1 gradi", t)
    return re.sub(r"(?<![\d.,:/])([01]?\d|2[0-3]):([0-5]\d)(?![\d:])", lambda m: f"{int(m[1])} e {int(m[2])}" if int(m[2]) else str(int(m[1])), t)


def english(t):
    month = "|".join(MONTHS["en"])
    day = lambda n: ordinal(n, "en")  # noqa: E731
    t = re.sub(r"\b(%s) (\d{1,2})(?:st|nd|rd|th)?(?![\d:])(?:,? ((?:1[1-9]|20)\d\d)(?!\d))?" % month, lambda m: f"{m[1]} {day(m[2])}" + (f", {year(m[3])}" if m[3] else ""), t)
    t = re.sub(r"(?<![\d.,:/])((?i:on|from|until|by) )?(\d{1,2})(?:st|nd|rd|th)? (%s)\b(?: ((?:1[1-9]|20)\d\d)(?!\d))?" % month, lambda m: (m[1] + "the " if m[1] else "") + f"{day(m[2])} of {m[3]}" + (f", {year(m[4])}" if m[4] else ""), t)
    t = re.sub(r"(?<![\d.,:/])(\d{1,3})(?:st|nd|rd|th)\b", lambda m: day(m[1]), t)
    t = re.sub(r"'?\b((?:1[1-9]|20)?)(\d0)s\b", lambda m: (num2words(int(m[1])) + " " if m[1] else "") + (num2words(int(m[2]))[:-1] + "ies" if int(m[2]) > 10 else {0: "hundreds", 10: "tens"}[int(m[2])]), t)
    t = re.sub(r"(?<![\d.,:/$€£-])(1[3-9]\d\d)(?![\d:/%]|[.,]\d)", lambda m: year(m[1]), t)
    t = re.sub(r"\b((?:in|since|from|until|till|of|by|year|summer|spring|fall|winter|%s) )(20\d\d)(?![\d:/%%]|[.,]\d)" % month, lambda m: m[1] + year(m[2]), t, flags=re.I)

    def clock(m):
        h, least, half = int(m[1]), int(m[2]), m[3] or ""
        if least:
            return f"{num2words(h)} {'oh ' if least < 10 else ''}{num2words(least)}{half}"
        return num2words(h) + half if half else num2words(h) + (" o'clock" if 1 <= h <= 12 else " hundred")

    return re.sub(r"(?<![\d.,:/])([01]?\d|2[0-3]):([0-5]\d)(?![\d:])( ?[ap]\.?m\b\.?)?", clock, t, flags=re.I)
