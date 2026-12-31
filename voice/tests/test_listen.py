import pytest

from tsundoku_voice.listen import Word, compare
from tsundoku_voice.spell import spell

pytest.importorskip("num2words")


def heard(text, step=1.0):
    return [Word(w, i * step, i * step + 0.8) for i, w in enumerate(text.split())]


def wrong(expected, said, lang="de"):
    return [w for _, w in sorted(compare(spell(expected, lang), heard(said), lang).wrong)]


@pytest.mark.parametrize(
    "expected, said",
    [
        ('"Siehst du das auch?", flüsterte er.', "Siehst du das auch, flüsterte er."),
        ("Die Straße war groß.", "die strasse war gross"),
        ("Er kam 1984 an.", "Er kam 1984 an."),
        ("Es sind 12 Uhr.", "Es sind zwölf Uhr."),
        ("Sie trat ans Haustor.", "Sie trat ans Haus Tor."),
    ],
)
def test_the_same_words(expected, said):
    assert wrong(expected, said) == []


def test_wrong_missing_and_added_words():
    assert wrong("Jonas trat ans Fenster.", "Jonas trat ans Finster.") == ["Fenster"]
    assert wrong("Jonas trat ans Fenster.", "Jonas ans Fenster.") == ["trat"]
    assert wrong("Jonas trat ans Fenster.", "Jonas trat ans Fenster wabalubba.") == ["Fenster"]
    assert wrong("Ja, ja.", "") == ["Ja", "ja"]
    # Two places of the same word are told apart.
    assert compare("ab cd ab", heard("ab cd xy"), "de").wrong != compare("ab cd ab", heard("xy cd ab"), "de").wrong


def test_times_of_a_part():
    text = 'Er sagte. "Komm sofort her", rief sie.'
    match = compare(text, heard("Er sagte, komm sofort her, rief sie."), "de")
    start = text.index("Komm")
    assert match.times(start, text.index('",')) == (2.0, 4.8)


def test_times_with_numbers():
    text = spell('Er rief: "Es ist 1984!"', "de")
    match = compare(text, heard("Er rief, es ist 1984."), "de")
    assert match.times(text.index("Es"), len(text) - 1) == (2.0, 4.8)


def test_a_part_hardly_heard_has_no_times():
    text = '"Komm sofort zurück", rief sie.'
    match = compare(text, heard("Kamm so, rief sie."), "de")
    assert match.times(1, text.index('",')) is None


@pytest.mark.parametrize(
    "expected, said",
    [
        ("Der Hund bellte.", "Der Hund belte."),
        ("Er musste los.", "Er muste los."),
        ("Die Schifffahrt ruht.", "Die Schiff fahrt ruht."),
        ("Da kam Henrike.", "Da kam Henrik."),
        ("Henrike lachte.", "Henrik lachte."),
        ("Da kam Henrik.", "Da kam Henrike."),
    ],
)
def test_weaknesses_of_the_recogniser_are_forgiven(expected, said):
    assert wrong(expected, said) == []


@pytest.mark.parametrize(
    "expected, said, words",
    [
        ("Er flüsterte.", "Er fürsterte.", ["flüsterte"]),
        ("Er flüsterte.", "Er Früßerte.", ["flüsterte"]),
        ("Sie rannte los.", "Sie hannte los.", ["rannte"]),
        ("Er hob die Schultern.", "Er hob die Schuld.", ["Schultern"]),
        ("Sie lachte.", "Sie lacht.", ["lachte"]),  # not capitalised
        ("Er sah den Baum.", "Er sah den Bau.", ["Baum"]),  # too short
        ("Da kam Henrike.", "Da kam Henrika.", ["Henrike"]),  # another letter, not a missing one
        ("Es waren 1100.", "Es waren 100.", ["elfhundert"]),
    ],
)
def test_garbles_are_still_found(expected, said, words):
    assert wrong(expected, said) == words


def test_digits_are_not_collapsed():
    assert compare("Nummer 11", heard("Nummer 1"), "xx").wrong == {(7, "11")}


def test_times_with_repeated_letters():
    text = 'Er rief: "Renn, Anna!"'
    match = compare(text, heard("Er rief, ren Ana!"), "de")
    assert match.wrong == frozenset()
    assert match.times(text.index("Renn"), len(text) - 1) == (2.0, 3.8)
