import pytest

from tsundoku_voice.acting import Span, boundaries, directions
from tsundoku_voice.text import normalise


def found(text, lang):
    text = normalise(text)
    return [(text[s.start : s.end], s.style) for s in directions(text, lang)]


@pytest.mark.parametrize(
    "text, style",
    [
        ("„Siehst du das auch?“, flüsterte er.", "whisper"),
        ("„Still“, wisperte sie ihm ins Ohr.", "whisper"),
        ("„Nein“, hauchte sie.", "whisper"),
        ("„Komm“, sagte er im Flüsterton.", "whisper"),
        ("„Da wohnt niemand mehr“, sagte sie leise.", "soft"),
        ("„Schon gut“, antwortete er sanft.", "soft"),
        ("„Na ja“, murmelte er.", "soft"),
        ("„Heute Nacht“, raunte der Wirt.", "soft"),
        ("„Ich weiß“, sagte sie mit gedämpfter Stimme.", "soft"),
        ("„Komm sofort zurück!“, rief sie ihm nach.", "shout"),
        ("„Raus!“, schrie er.", "shout"),
        ("„Halt!“, brüllte der Wächter.", "shout"),
        ("„Iiih!“, kreischte sie.", "shout"),
        ("„Hallo!“ rief er.", "shout"),
        ("„Hierher!“, rief er lauthals.", "shout"),
        ("„Nein“, sagte er laut.", "shout"),
        ("„Still“, flüsterte er leise, als jemand schrie.", "whisper"),
        ("„Nein“, rief sie leise.", "soft"),
    ],
)
def test_german_tags(text, style):
    assert [s for _, s in found(text, "de")] == [style]


@pytest.mark.parametrize(
    "text, style",
    [
        ("“Do you see that?” he whispered.", "whisper"),
        ("“Quiet,” she said in a whisper.", "whisper"),
        ("“Nobody lives there,” she said softly.", "soft"),
        ("“Fine,” he murmured.", "soft"),
        ("“Fine,” he replied quietly.", "soft"),
        ("“Come back!” she shouted.", "shout"),
        ("“Run!” Tom yelled.", "shout"),
        ("“No!” he screamed.", "shout"),
        ("“Over here,” she called out.", "shout"),
        ("“Wait!” the man cried.", "shout"),
    ],
)
def test_english_tags(text, style):
    assert [s for _, s in found(text, "en")] == [style]


@pytest.mark.parametrize(
    "lang, text",
    [
        ("de", "„Geh!“ Die Tür fiel leise zu."),
        ("de", "„Geh!“ Er flüsterte noch lange."),
        ("de", "„Geh.“, sagte er. Dann rief jemand."),
        ("de", "„Ich komme“, sagte er, als draußen jemand schrie."),
        ("de", "„Ich komme“, sagte sie und lächelte sanft."),
        ("de", "„Ich komme“, sagte er nicht leise."),
        ("de", "„Ich komme“, sagte er, ohne zu flüstern."),
        ("de", "„Ich komme“, sagte er kaum leise."),
        ("de", "„Morgen“, rief er seine Mutter an."),
        ("de", "„Morgen“, sagte er und rief sie an."),
        ("de", "„Ich schreibe“, sagte er."),
        ("de", "„Laut“, las er vor."),
        ("de", "„Nein“, sagte er laut der Zeitung."),
        ("de", "Das Wort „leise“ stand dort."),
        ("de", "„Komm“, sagte er. Sie flüsterte."),
        ("de", "„Wir sollten sie rufen“, sagte er."),
        ("de", "Er sagte leise „Nein“ und ging."),
        ("de", "„Siehst du das?, flüsterte er."),
        ("en", "“Go.” He whispered something else."),
        ("en", "“Go!” The door closed softly."),
        ("en", "“Go,” he did not shout."),
        ("en", "“Go,” she said without whispering."),
        ("en", "“Go,” he didn't yell."),
        ("en", "“Go,” she said, while the crowd shouted."),
        ("fr", "« Viens », murmura-t-il, she whispered."),
    ],
)
def test_nothing_to_act(lang, text):
    assert found(text, lang) == []


def test_a_tag_before_the_quote():
    assert found("Er beugte sich vor und flüsterte: „Jetzt.“", "de") == [("Jetzt.", "whisper")]
    assert found("Sie rief: „Halt!“", "de") == [("Halt!", "shout")]
    assert found("Er schrie. Sie sagte: „Halt!“", "de") == []
    assert found("She whispered: “Now.”", "en") == [("Now.", "whisper")]


def test_an_interrupted_quote():
    assert found("„Komm“, flüsterte er, „schnell.“", "de") == [("Komm", "whisper"), ("schnell.", "whisper")]
    assert found("“Come,” she shouted, “now!”", "en") == [("Come,", "shout"), ("now!", "shout")]
    assert found("„Komm“, flüsterte er. „Schnell.“", "de") == [("Komm", "whisper")]


def test_offsets_and_the_place_of_the_tag():
    text = 'Er rief: "Ja." "Nein", flüsterte er.'
    assert directions(text, "de") == [Span(10, 13, "shout", False), Span(16, 20, "whisper", True)]


@pytest.mark.parametrize(
    "text, words",
    [
        ("Er kam. Sie ging.", ["kam", "ging"]),
        ('"Ich komme.", sagte er.', ["komme", "er"]),
        ('Er rief: "Komm." Dann nicht.', ["Komm", "nicht"]),
        ("Kapitel eins", ["eins"]),
        ("Er ging. 1984 war das Jahr.", ["ging", "Jahr"]),
        ("Kommst du? Nein! Oder… Doch... So: ja; und,", []),
        ("Er nahm z. B. Brot und Dr. Weber kam", ["kam"]),
        ("Es kostet ca. zehn Euro?", []),
        ("He left.She stayed?", []),
        ("", []),
        ('"', []),
    ],
)
def test_statement_ends(text, words):
    assert [text[a:b] for a, b, kind in boundaries(text, "de") if kind == "statement"] == words


@pytest.mark.parametrize(
    "text, lang, clauses",
    [
        ("Er kam, sah; und ging – dann nichts.", "de", [("kam", ","), ("sah", ","), ("ging", ",")]),
        ('"Ich weiß es nicht", sagte sie.', "de", [("nicht", ",")]),
        ('"Gut," sagte er.', "de", [("Gut", ",")]),
        ('"Kommst du?", fragte er. "Nein!", rief sie.', "de", []),
        ("Es sind 3,5 Meter.", "de", []),
        ("Brot und Salz oder nichts aber gut, denn so.", "de",
         [("Brot", "&"), ("Salz", "&"), ("nichts", "&"), ("gut", ",")]),
        ("Rundum die Uhr, und oderso.", "de", [("Uhr", ",")]),
        ("Bread and butter or jam but no und.", "en", [("Bread", "&"), ("butter", "&"), ("jam", "&")]),
        ("Lui et moi ou toi mais non.", "fr", [("Lui", "&"), ("moi", "&"), ("toi", "&")]),
        ("Tú y yo o él pero no.", "es", [("Tú", "&"), ("yo", "&"), ("él", "&")]),
        ("Io e te o lui ma no.", "it", [("Io", "&"), ("te", "&"), ("lui", "&")]),
        ("Eu e tu ou ele mas não.", "pt", [("Eu", "&"), ("tu", "&"), ("ele", "&")]),
        ("Jij en ik of hij maar nee.", "nl", [("Jij", "&"), ("ik", "&"), ("hij", "&")]),
        ("Wort und Wort.", "xx", []),
    ],
)
def test_clause_ends(text, lang, clauses):
    kinds = {"comma": ",", "conjunction": "&"}
    found = boundaries(text, lang)
    assert found == sorted(found)
    assert [(text[a:b], kinds[kind]) for a, b, kind in found if kind != "statement"] == clauses
