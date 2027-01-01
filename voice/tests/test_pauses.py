import numpy as np
import pytest

from tsundoku_voice.pauses import Place, apply, breaks, set_pauses
from tsundoku_voice.spell import spell
from tsundoku_voice.text import normalise

pytest.importorskip("num2words")

RATE = 24000


def found(text, lang="de", bare=True):
    text = spell(normalise(text), lang)
    return [(text[b.word[0] : b.word[1]], b.kind) for b in breaks(text, lang) if bare or b.kind != "bare"]


@pytest.mark.parametrize(
    "text, expected",
    [
        (
            "Der alte Leuchtturm stand noch – wenn auch nur auf dem Papier. Niemand hatte ihn betreten; die Treppe "
            "war morsch, das Glas zerbrochen.",
            [("noch", "dash"), ("Papier", "sentence"), ("betreten", "semicolon"), ("morsch", "bare")],
        ),
        (
            "Henrike kannte den Weg, den ihr Vater damals genommen hatte, und sie wusste, dass er nie zurückgekommen "
            "war.",
            [("Weg", "bare"), ("hatte", "comma"), ("wusste", "bare")],
        ),
        (
            "Die Luft roch nach Erde, nach nassem Holz und – ganz schwach – nach Rauch.",
            [("Erde", "bare"), ("und", "aside"), ("schwach", "aside")],
        ),
        ("Er wartete - sehr lange und ohne jede Hoffnung - dort.", [("wartete", "dash"), ("Hoffnung", "dash")]),
        ("Sie hatte nur einen Wunsch: endlich schlafen.", [("Wunsch", "colon")]),
        ("Er kam um 12:30 Uhr, es kostet 3,5 Euro.", [("dreißig", "comma")]),
        (
            "„Ich weiß, was du denkst“, sagte er, während er die Lampe löschte. „Aber du irrst dich – wie immer.“",
            [("weiß", "bare"), ("denkst", "tag"), ("er", "bare"), ("löschte", "sentence"), ("dich", "dash")],
        ),
        ("„Komm!“ rief sie. „Nein.“ Er ging.", [("Komm", "tag"), ("sie", "sentence"), ("Nein", "sentence")]),
        ("Er rief: „Halt.“", [("rief", "colon")]),
        ("Das Wort „leise“ stand dort.", []),
        ("Dann … nichts. Vielleicht... doch.", [("Dann", "ellipsis"), ("nichts", "sentence"),
                                                ("Vielleicht", "ellipsis")]),
        ("Dr. Weber kam z. B. am 3. Mai.", []),
        ("Wirklich? Nein! Gut.", [("Wirklich", "sentence"), ("Nein", "sentence")]),
        ("Er kaufte Brot, Salz, Wein und Käse.", [("Brot", "bare"), ("Salz", "bare")]),
        (
            "Der alte Mann ging langsam die lange dunkle Straße hinunter und sah sich dabei nicht um.",
            [("hinunter", "conjunction")],
        ),
        ("Der Mann ging und sah sich dabei nicht ein einziges Mal um.", []),
        ("Ein- und Ausgang sind 1914 - 1918 gebaut worden.", []),
    ],
)
def test_german_breaks(text, expected):
    assert found(text) == expected


@pytest.mark.parametrize(
    "text, expected",
    [
        (
            "“I know what you think,” he said. “But you are wrong—as always.”",
            [("think", "tag"), ("said", "sentence"), ("wrong", "dash")],
        ),
        (
            "The old house – the red one – stood empty; nobody came, nobody went, and the garden grew wild.",
            [("house", "aside"), ("one", "aside"), ("empty", "semicolon"), ("came", "bare"), ("went", "comma")],
        ),
        ("She had only one wish: to sleep. Mr. Brown left.", [("wish", "colon"), ("sleep", "sentence")]),
    ],
)
def test_english_breaks(text, expected):
    assert found(text, "en") == expected


def test_punctuation_counts_in_languages_without_a_list_of_conjunctions():
    assert found("Venez; il est tard: partons.", "fr") == [("Venez", "semicolon"), ("tard", "colon")]
    assert found("Wort und Wort; so.", "xx") == [("Wort", "semicolon")]


def test_the_rules_are_fixed():
    text = "Er kam, sah – und ging; dann: nichts. Gar nichts..."
    assert breaks(text, "de") == breaks(text, "de")
    assert [b.seconds for b in breaks(text, "de")] == [0.15, 0.45, 0.5, 0.4, 0.8]


def tone(seconds, level=0.2):
    t = np.arange(int(seconds * RATE)) / RATE
    return (level * np.sin(2 * np.pi * 150 * t)).astype(np.float32)


def silence(seconds):
    return np.zeros(int(seconds * RATE), dtype=np.float32)


def join(*pieces):
    return np.concatenate(pieces)


def quiet(x, threshold=0.03):
    """The silences inside a clip as (start, seconds), measured as the pauses are."""
    h = RATE // 100
    rms = np.sqrt(np.mean(np.square(x[: len(x) // h * h]).reshape(-1, h), axis=1))
    mask = rms <= threshold * rms.max()
    edges = np.flatnonzero(np.diff(mask.astype(np.int8))) + 1
    return [(a / 100, (b - a) / 100) for a, b in zip(edges, edges[1:]) if mask[a]]


@pytest.mark.parametrize("spoken", [0.14, 0.3, 0.45, 0.7, 1.5])
def test_a_pause_is_set_exactly_however_long_the_voice_paused(spoken):
    clip = join(tone(1), silence(spoken), tone(1))
    for target in (0.2, 0.45, 0.8):
        out = set_pauses(clip, RATE, [Place(1.0, 2.5, target)])
        assert [d for _, d in quiet(out)] == [pytest.approx(target, abs=0.02)]
        # The speech is untouched.
        assert np.array_equal(out[:RATE], clip[:RATE]) and np.array_equal(out[-RATE:], clip[-RATE:])


@pytest.mark.parametrize("level", [0.0, 0.01, 0.04])
def test_a_pause_is_put_where_the_voice_did_not_stop(level):
    """Into a dip that is quiet enough."""
    clip = join(tone(1), tone(0.03, level), tone(1))
    out = set_pauses(clip, RATE, [Place(1.0, 2.0, 0.45)])
    assert [d for _, d in quiet(out)] == [pytest.approx(0.45, abs=0.02)]
    assert np.abs(np.diff(out)).max() <= np.abs(np.diff(clip)).max() + 1e-3  # no click


def test_loud_sound_is_never_cut():
    clip = tone(2)
    assert np.array_equal(set_pauses(clip, RATE, [Place(1.0, 2.0, 0.8)]), clip)


def test_a_short_silence_near_the_end_of_the_word_beats_one_inside_it():
    # The stop of "t" in "hatte", and the real end of the word just after it.
    clip = join(tone(0.9), silence(0.06), tone(0.14), silence(0.04), tone(1))
    out = set_pauses(clip, RATE, [Place(1.12, 2.0, 0.4)])
    found = quiet(out)
    assert [d for _, d in found] == pytest.approx([0.06, 0.4], abs=0.02)
    assert found[1][0] == pytest.approx(1.1, abs=0.02)


def test_the_longest_real_silence_near_the_end_is_taken():
    clip = join(tone(0.9), silence(0.13), tone(0.1), silence(0.3), tone(1))
    out = set_pauses(clip, RATE, [Place(1.0, 2.0, 0.8)])
    assert [d for _, d in quiet(out)] == pytest.approx([0.13, 0.8], abs=0.02)


def test_a_silence_serves_one_break_only():
    clip = join(tone(1), silence(0.3), tone(0.05), tone(1))
    out = set_pauses(clip, RATE, [Place(1.0, 1.35, 0.5), Place(1.05, 2.0, 0.8)])
    assert [d for _, d in quiet(out)] == [pytest.approx(0.5, abs=0.02)]


def test_other_commas_and_silences_are_only_shortened():
    clip = join(tone(1), silence(0.4), tone(1), silence(0.08), tone(1), silence(1), tone(1))
    places = [Place(1.0, 2.4, 0.15, at_most=True), Place(2.4, 3.5, 0.15, at_most=True)]
    out = set_pauses(clip, RATE, places)
    assert [d for _, d in quiet(out)] == pytest.approx([0.15, 0.08, 0.3], abs=0.02)
    # Where there is none, none is made.
    assert np.array_equal(set_pauses(tone(2), RATE, places), tone(2))


def test_the_ends_and_tiny_clips_stay():
    clip = join(silence(1), tone(1), silence(1))
    assert np.array_equal(set_pauses(clip, RATE), clip)
    for short in (np.zeros(5), silence(1), tone(0.001)):
        assert len(set_pauses(short, RATE, [Place(0.0, None, 0.8)])) == len(short)


class Times:
    def __init__(self, text, times):
        self.words = {(text.index(w), text.index(w) + len(w)): t for w, t in times.items()}

    def times(self, start, end):
        return self.words.get((start, end))


TEXT = "Er kam. Sie ging."
CLIP = (tone(1), silence(0.3), tone(1))


def test_pauses_follow_the_times_of_the_words():
    times = Times(TEXT, {"kam": (0.5, 1.0), "Sie": (1.3, 1.6)})
    out = apply(join(*CLIP), RATE, TEXT, "de", times)
    assert [d for _, d in quiet(out)] == [pytest.approx(0.8, abs=0.02)]
    assert np.array_equal(out, apply(join(*CLIP), RATE, TEXT, "de", times))


@pytest.mark.parametrize("times", [None, Times(TEXT, {})])
def test_without_times_strong_breaks_are_found_by_the_pauses(times):
    out = apply(join(*CLIP), RATE, TEXT, "de", times)
    assert [d for _, d in quiet(out)] == [pytest.approx(0.8, abs=0.02)]
    # A comma is not one; its silence is only capped.
    out = apply(join(tone(1), silence(0.5), tone(1)), RATE, "Er kam, sie ging.", "de", times)
    assert [d for _, d in quiet(out)] == [pytest.approx(0.3, abs=0.02)]


def test_a_faint_breath_does_not_split_a_pause():
    clip = join(tone(1), silence(0.2), tone(0.04, 0.009), silence(0.4), tone(1))
    out = set_pauses(clip, RATE, [Place(1.0, 2.5, 0.8)])
    assert len(out) / RATE == pytest.approx(2.8, abs=0.02)


def test_a_quiet_spot_at_the_end_of_the_word_beats_silence_farther_off():
    """A short next word: its stop consonant is silent, but the pause belongs before it."""
    clip = join(tone(1), tone(0.03, 0.03), tone(0.08), silence(0.05), tone(1))
    out = set_pauses(clip, RATE, [Place(1.0, 2.0, 0.45, strong=True)])
    assert quiet(out) == [(pytest.approx(1.0, abs=0.04), pytest.approx(0.45, abs=0.02)),
                          (pytest.approx(1.56, abs=0.04), pytest.approx(0.05, abs=0.02))]


def test_a_strong_break_may_be_put_into_louder_sound():
    clip = join(tone(1), tone(0.03, 0.1), tone(1))  # half as loud as the speech
    assert np.array_equal(set_pauses(clip, RATE, [Place(1.0, 2.0, 0.3)]), clip)
    out = set_pauses(clip, RATE, [Place(1.0, 2.0, 0.45, strong=True)])
    assert [d for _, d in quiet(out)] == [pytest.approx(0.45, abs=0.02)]
