import time

import numpy as np
import pytest

from tsundoku_voice.audio import even_pauses
from tsundoku_voice.spell import LANGS, spell

pytest.importorskip("num2words")


@pytest.mark.parametrize(
    "lang, text, expected",
    [
        # ALL CAPS
        ("de", "SCHATTEN DER NACHT", "Schatten Der Nacht"),
        ("de", "ERWACHEN", "Erwachen"),
        ("de", "ÄUßERE MÄCHTE ÖFFNEN ÜBER", "Äußere Mächte Öffnen Über"),
        ("de", "DIE NACHT, die kam.", "Die Nacht, die kam."),
        ("de", "TOM & JERRY", "Tom und Jerry"),
        ("en", "I AM A LEGEND", "I Am A Legend"),
        ("de", "WELTKRIEG II", "Weltkrieg II"),
        # Roman numerals
        ("de", "XII", "Zwölf"),
        ("de", "IV.", "Vier."),
        ("de", "Kapitel XII", "Kapitel zwölf"),
        ("de", "KAPITEL XII", "Kapitel zwölf"),
        ("de", "Teil I: Der Anfang", "Teil eins: Der Anfang"),
        ("en", "Chapter IX", "Chapter nine"),
        ("en", "Part I.", "Part one."),
        ("fr", "Chapitre III", "Chapitre trois"),
        ("es", "Capítulo II", "Capítulo dos"),
        ("nl", "Hoofdstuk V", "Hoofdstuk vijf"),
        # Numbers
        ("de", "Kapitel 12", "Kapitel zwölf"),
        ("de", "Kapitel 1", "Kapitel eins"),
        ("de", "Nach 1 Jahr kam 1 Frau.", "Nach ein Jahr kam eine Frau."),
        ("de", "10.000 Mann", "Zehntausend Mann"),
        ("en", "10,000 men", "Ten thousand men"),
        ("fr", "10 000 hommes", "Dix mille hommes"),
        ("de", "Es sind 3,5 Liter.", "Es sind drei Komma fünf Liter."),
        ("en", "About 3.5 litres.", "About three point five litres."),
        ("es", "Son 3,5.", "Son tres coma cinco."),
        ("de", "1984", "Neunzehnhundertvierundachtzig"),
        ("en", "In 1984.", "In nineteen eighty-four."),
        ("de", "Es waren 1500 Meter.", "Es waren eintausendfünfhundert Meter."),
        ("de", "die 1980er Jahre", "die neunzehnhundertachtziger Jahre"),
        ("en", "the 1980s", "the nineteen eighties"),
        ("de", "Agent 007", "Agent null null sieben"),
        ("de", "1914–1918", "Neunzehnhundertvierzehn bis neunzehnhundertachtzehn"),
        ("en", "pages 3-5", "pages three to five"),
        ("fr", "de 3-5", "de trois à cinq"),
        ("de", "um 23:15 Uhr", "um dreiundzwanzig Uhr fünfzehn"),
        ("de", "um 23:00 Uhr.", "um dreiundzwanzig Uhr."),
        ("de", "um 23:15", "um dreiundzwanzig Uhr fünfzehn"),
        ("en", "at 8:05", "at eight oh five"),
        ("de", "50 % und 7%", "Fünfzig Prozent und sieben Prozent"),
        ("en", "5%", "Five percent"),
        ("de", "Müller & Sohn", "Müller und Sohn"),
        ("de", "5 € oder 1 $", "Fünf Euro oder ein Dollar"),
        ("de", "3,50 €", "Drei Euro fünfzig"),
        ("en", "$5 and €1", "Five dollars and one euro"),
        ("en", "$5 million", "Five million dollars"),
        ("de", "-5 °C", "Minus fünf Grad Celsius"),
        ("de", "Version 1.2.3", "Version eins Punkt zwei Punkt drei"),
        # Ordinals
        ("de", "Er wurde am 3. Mai 1984 geboren.", "Er wurde am dritten Mai neunzehnhundertvierundachtzig geboren."),
        ("de", "Heute ist der 3. Mai.", "Heute ist der dritte Mai."),
        ("de", "1. Kapitel", "Erstes Kapitel"),
        ("de", "2. Teil", "Zweiter Teil"),
        ("de", "Der 2. Weltkrieg", "Der zweite Weltkrieg"),
        ("de", "im 19. Jahrhundert", "im neunzehnten Jahrhundert"),
        ("de", "in der 3. Klasse", "in der dritten Klasse"),
        ("de", "sein 3. großer Sieg", "sein dritter großer Sieg"),
        ("de", "am 3.5.1984", "am dritten fünften neunzehnhundertvierundachtzig"),
        ("en", "the 3rd of May, the 21st", "the third of May, the twenty-first"),
        ("fr", "le 1er mai, le 2e", "le premier mai, le deuxième"),
        # Abbreviations
        ("de", "z. B. Nr. 5 bzw. ca. 3", "zum Beispiel Nummer fünf beziehungsweise circa drei"),
        ("de", "d.h. u. a. evtl.", "das heißt unter anderem eventuell."),
        ("de", "Hunde, Katzen usw.", "Hunde, Katzen und so weiter."),
        ("de", "In der Hauptstr. 5, S. 12", "In der Hauptstraße fünf, Seite zwölf"),
    ],
)
def test_spell(lang, text, expected):
    assert spell(text, lang) == expected


@pytest.mark.parametrize(
    "lang, text",
    [
        ("de", "Er ging fort. Dann kam sie zurück, und niemand sagte etwas."),
        ("de", "Die USA, die DNA und HTML."),
        ("de", "Die Ids A4, MP3, R2-D2, H2O, B12 und 5km bleiben."),
        ("de", "St. Peter, S. Fischer und AT&T."),
        ("en", "I think I am. Mr. Smith and Mrs. Jones saw Dr. Who."),
        ("en", "The Part I liked, the book I read."),
        ("en", "A lone I, a CV and a MIX."),
        ("de", "XY ungelöst, und GmbH auch."),
    ],
)
def test_prose_is_unharmed(lang, text):
    assert spell(text, lang) == text


def test_a_sentence_end_is_no_ordinal():
    assert spell("Er war 42. Dann ging er.", "de") == "Er war zweiundvierzig. Dann ging er."
    assert spell("Es war 1984.", "de") == "Es war neunzehnhundertvierundachtzig."
    assert spell("12. Der Abschied", "de") == "Zwölf. Der Abschied"


def test_every_language_has_words():
    text = "Kapitel IV: 3,5 % & 2-4 um 12:30, -1 °C, 5 €, 2 $, 1.000.000 und 1234567890123456."
    for lang in LANGS:
        assert not any(c.isdigit() for c in spell(text, lang)), lang
    assert spell(text, "ja") == text


@pytest.mark.parametrize("piece", ["1", "1.", "1,000", "1 000 ", "1-", "A ", "AB-", "a'", "XI", "z.", "$1 ", "1:11"])
def test_long_input_is_quick_and_does_not_raise(piece):
    began = time.monotonic()
    for lang in LANGS:
        assert spell((piece * 1000)[:1000], lang)
    assert time.monotonic() - began < 5


def test_a_failing_match_stays(monkeypatch):
    def broken(*args, **kwargs):
        raise ValueError

    monkeypatch.setattr("tsundoku_voice.spell._n", broken)
    assert spell("XII", "de") == "XII"
    assert spell("Am 3. Mai 1984 um 12:30, 5 €.", "de") == "Am 3. Mai 1984 um 12:30, 5 €."


RATE = 1000


def clip(before=0.5, sound=1.0, after=0.3):
    return np.concatenate([np.zeros(int(before * RATE)), np.full(int(sound * RATE), 0.5), np.zeros(int(after * RATE))])


@pytest.mark.parametrize(
    "text, tail",
    [
        ("Er ging.", 0.8),
        ('"Wirklich?"', 0.8),
        ("(Nein!)", 0.8),
        ("Und dann…", 0.6),
        ("Und dann...", 0.6),
        ("Er ging,", 0.3),
        ("Er ging;", 0.5),
        ("Er ging —", 0.45),
        ("so:", 0.4),
        ("Kapitel 12", 0.9),
    ],
)
def test_even_pauses(text, tail):
    out = even_pauses(clip(), RATE, text)
    loud = np.flatnonzero(np.abs(out) > 0.1)
    assert out.dtype == np.float32
    assert abs(loud[0] - 0.04 * RATE) <= 10
    assert abs((len(out) - loud[-1] - 1) - (0.06 + tail) * RATE) <= 10
    assert out[0] == 0 and out[-1] == 0


def test_even_pauses_keeps_soft_sounds_and_survives_silence():
    soft = np.concatenate([clip(0, 0.5, 0), np.full(100, 0.02), np.zeros(500)])
    assert np.count_nonzero(even_pauses(soft, RATE, "a.") == np.float32(0.02)) >= 50
    assert len(even_pauses(np.zeros(0), RATE, "a.")) == 0
    assert not even_pauses(np.zeros(100), RATE, "a.").any()
    assert len(even_pauses(clip(0, 0.005, 0), RATE, "a.")) == 5 + 800


def test_a_hyphen_between_words_is_a_dash():
    assert spell("Er kam - und ging.", "de") == "Er kam – und ging."
    assert spell("Ein- und Ausgang, Nord-Süd.", "de") == "Ein- und Ausgang, Nord-Süd."
    assert "–" not in spell("1914 - 1918", "de") and spell("Es sind -5 Grad.", "de") == "Es sind minus fünf Grad."
