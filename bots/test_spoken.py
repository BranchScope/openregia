"""Dates, years, times and units, the way people say them."""
from natural import addresses, capitals, numbers
from spoken import spoken

for lang, text, want in (
    ("it", "Il 1 maggio 2027 alle 21:30", "Il primo maggio duemilaventisette alle ventuno e trenta"),
    ("it", "Dal 14/02/2027, ore 9:00", "Dal quattordici febbraio duemilaventisette, ore nove"),
    ("it", "Al 3° posto, 27° a Roma, la 2ª serata", "Al terzo posto, ventisette gradi a Roma, la seconda serata"),
    ("it", "In via Garibaldi 12: vi aspettiamo", "In via Garibaldi dodici: vi aspettiamo"),
    ("it", "Vento a 35 km/h, 12 km", "Vento a trentacinque chilometri all'ora, dodici chilometri"),
    ("it", "È finita 3:1 e 10/12", "È finita 3:1 e 10/12"),
    ("en", "February 14, 2027, at 9:30 p.m.", "February fourteenth, twenty twenty-seven, at nine thirty p.m."),
    ("en", "On 1 May 2005", "On the first of May, two thousand five"),
    ("en", "May 21st at 9:05", "May twenty-first at nine oh five"),
    ("en", "Hits of the 90s, the 1980s and the '70s", "Hits of the nineties, the nineteen eighties and the seventies"),
    ("en", "A song from 1998, at 9:00", "A song from nineteen ninety-eight, at nine o'clock"),
    ("en", "In 2026, 2026 people", "In twenty twenty-six, two thousand and twenty-six people"),
    ("en", "Our 3rd year: 81°F", "Our third year: eighty-one degrees"),
    ("en", "1,998 votes and $1500", "one thousand, nine hundred and ninety-eight votes and one thousand, five hundred dollars"),
    ("de", "Am 14. Februar 1998", None),
):
    got = capitals(numbers(spoken(addresses(text, lang), lang), lang))
    if want is None:
        assert spoken(text, lang) == text
    else:
        assert got == want, (got, want)
print("ok")
