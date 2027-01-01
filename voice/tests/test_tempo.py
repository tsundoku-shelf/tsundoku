import numpy as np
import pytest

from tsundoku_voice import tempo
from tsundoku_voice.pauses import apply
from tsundoku_voice.tempo import calm, curve, factors, stretch, syllables

RATE = 24000


@pytest.mark.parametrize(
    "word, lang, count",
    [
        ("Haus", "de", 1), ("Leuchtturm", "de", 2), ("beiden", "de", 2), ("Mühe", "de", 2), ("psst", "de", 1),
        ("house", "en", 1), ("the", "en", 1), ("table", "en", 2), ("rattle", "en", 2), ("take", "en", 1),
        ("see", "en", 1), ("take", "de", 2),
    ],
)
def test_syllables(word, lang, count):
    assert syllables(word, lang) == count


def tone(seconds, f=150.0, level=0.2):
    t = np.arange(int(seconds * RATE)) / RATE
    return (level * sum(np.sin(2 * np.pi * f * k * t) / k for k in range(1, 6))).astype(np.float32)


def silence(seconds):
    return np.zeros(int(seconds * RATE), dtype=np.float32)


class Times:
    """Each word of the text with its time."""

    def __init__(self, text, times):
        self.at, i = {}, 0
        for word, t in times:
            i = text.index(word, i)
            self.at[i, i + len(word)] = t

    def times(self, start, end):
        return self.at.get((start, end))


def spoken(text, seconds):
    """Words of equal length, one after the other, in `seconds`."""
    words = [w.strip('.,;:!?"…') for w in text.split() if w.strip('.,;:!?"…–')]
    step = seconds / len(words)
    return Times(text, [(w, (i * step, (i + 1) * step)) for i, w in enumerate(words)])


# Nine syllables.
TEXT = "Aber sie lachen immer wieder"


@pytest.mark.parametrize("speed", [3.0, 4.8])
def test_a_slow_clip_stays_bit_for_bit(speed):
    clip = tone(10 / speed)
    text = "Aber sie lachen immer wieder da."
    out, stretched = calm(clip, RATE, text, "de", spoken(text, 10 / speed))
    assert out is clip and stretched is None


def test_a_fast_phrase_is_slowed_and_its_last_word_more():
    text = "Aber sie lachen immer wieder."  # 9 syllables
    times = spoken(text, 1.5)  # 6 a second
    parts = factors(tone(1.5), RATE, text, "de", times)
    factor = 6 / (4.9 + 0.3 * 1.1)
    assert [f for *_, f in parts if f] == pytest.approx([factor, factor * 1.1], rel=0.01)
    assert (parts[1][0], parts[1][1]) == pytest.approx((1.2, 1.5))
    # No long break: no slower end.
    assert {round(f, 3) for *_, f in factors(tone(1.5), RATE, text[:-1] + ",", "de", times)} == {round(factor, 3)}


def test_the_factor_is_bounded():
    text = "Aber sie lachen immer wieder."
    parts = factors(tone(0.9), RATE, text, "de", spoken(text, 0.9))  # 10 a second
    assert max(f for *_, f in parts) == tempo.MOST_TOTAL and min(f for *_, f in parts) == tempo.MOST
    # Faster than anybody speaks: the times are wrong.
    assert factors(tone(0.5), RATE, text, "de", spoken(text, 0.5)) == []


def test_phrases_have_their_own_tempo_and_short_ones_join_a_neighbour():
    first, second = "Nein, aber sie lachen", "dann gehen wir wieder nach Hause"
    text = f"{first}, {second}"
    times = Times(text, [(w, t) for w, t in zip(
        text.replace(",", "").split(),
        [(0, .2), (.2, .4), (.4, .6), (.6, 1.0),  # "Nein" joins: 6 syllables in 1.0 s
         (1.0, 1.4), (1.4, 1.8), (1.8, 2.2), (2.2, 2.6), (2.6, 3.0), (3.0, 3.5)],  # 9 in 2.5 s
    )])
    parts = factors(tone(3.5), RATE, text, "de", times)
    assert [(a, b) for a, b, _ in parts] == [(0.0, 1.0)]
    assert parts[0][2] == pytest.approx(6 / 5.23, rel=0.01)


def test_silence_is_not_counted():
    text = "Aber sie lachen immer wieder"
    clip = np.concatenate([tone(0.75), silence(1), tone(0.75)])
    times = spoken(text, 2.5)
    assert factors(clip, RATE, text, "de", times)[0][2] == pytest.approx(6 / 5.23, rel=0.03)


def test_other_languages_stay():
    text = "Aber sie lachen immer wieder."
    clip = tone(1.5)
    for lang in ("fr", "es", "it", "pt", "nl", "xx"):
        assert calm(clip, RATE, text, lang, spoken(text, 1.5))[0] is clip
    assert calm(clip, RATE, text, "en", spoken(text, 1.5))[0] is not clip


def pitch(x):
    import pyworld as pw

    f0, _ = pw.harvest(x.astype(np.float64), RATE, f0_floor=60, f0_ceil=400)
    return float(np.median(f0[f0 > 0]))


@pytest.mark.parametrize("factor", [1.1, 1.25, 1.45])
def test_stretching_lasts_longer_at_the_same_pitch_without_clicks(factor):
    clip = tone(2)
    out, old, new = stretch(clip, RATE, np.full(len(clip) // 120, factor))
    assert len(out) == pytest.approx(factor * len(clip), rel=0.01)
    assert abs(12 * np.log2(pitch(out) / pitch(clip))) < 0.2
    assert np.abs(np.diff(out)).max() < 1.1 * np.abs(np.diff(clip)).max()
    assert np.all(np.diff(new) > 0) and new[-1] == pytest.approx(factor * old[-1])


def test_the_time_map_tells_where_things_went():
    clip = np.concatenate([tone(1), silence(0.5), tone(1)])
    factor = curve(clip, RATE, [(0.0, 1.0, 1.4)])
    out, old, new = stretch(clip, RATE, factor)
    assert np.all(np.diff(new) > 0) and (old[-1], new[-1]) == pytest.approx((2.5, 2.9), rel=0.01)
    assert len(out) / RATE == pytest.approx(new[-1], abs=0.001)
    assert np.interp([1.0, 1.5], old, new) == pytest.approx([1.4, 1.9], abs=0.04)
    # The silence begins and ends where the map says.
    loud = np.flatnonzero(np.abs(out[RATE : 2 * RATE]) > 0.005) / RATE + 1
    gap = int(np.argmax(np.diff(loud)))
    assert (loud[gap], loud[gap + 1]) == pytest.approx((1.4, 1.9), abs=0.03)
    # What is not stretched is the same sound.
    tail, reach = out[-RATE // 2 : -RATE // 10], int(tempo.SEARCH * RATE)
    begin = len(clip) - RATE // 2
    assert min(np.abs(tail - clip[begin + d : begin + d + len(tail)]).max() for d in range(-reach, reach + 1)) < 1e-3


def test_the_factor_changes_smoothly():
    factor = curve(tone(1), RATE, [(0.3, 0.7, 1.4)])
    assert factor.sum() * tempo.STEP == pytest.approx(1 + 0.4 * 0.4, rel=0.01)
    assert np.abs(np.diff(factor)).max() < 0.05 and factor[0] == pytest.approx(1) and factor[100] == pytest.approx(1.4)


def test_pauses_are_still_exact_afterwards():
    text = "Aber sie lachen immer wieder. Dann gehen wir."
    clip = np.concatenate([tone(1.4), silence(0.2), tone(0.9)])
    words = [(0, .3), (.3, .5), (.5, .8), (.8, 1.1), (1.1, 1.4), (1.6, 1.9), (1.9, 2.2), (2.2, 2.5)]
    times = Times(text, list(zip(text.replace(".", "").split(), words)))
    out, stretched = calm(clip, RATE, text, "de", times)
    assert len(out) > 1.1 * len(clip)
    paused = apply(out, RATE, text, "de", times, stretched)
    quiet = np.flatnonzero(np.abs(paused) <= 0.004)
    longest = max(np.split(quiet, np.flatnonzero(np.diff(quiet) > 1) + 1), key=len)
    assert len(longest) / RATE == pytest.approx(0.8, abs=0.03)


def test_a_silence_that_got_longer_by_stretching_is_not_taken_for_a_pause():
    """A stop consonant of 0.1 s, stretched to 0.14: the end of the word just before it is quiet enough."""
    clip = np.concatenate([tone(1), tone(0.03, level=0.004), tone(0.1), silence(0.1), tone(1)])
    old, new = np.array([0, len(clip) / RATE]), np.array([0, 1.4 * len(clip) / RATE])
    longer, *_ = stretch(clip, RATE, np.full(len(clip) // 120, 1.4))
    text = "Er kam. Sie ging."
    times = Times(text, [("Er", (0, .5)), ("kam", (.5, 1.0)), ("Sie", (1.23, 1.6)), ("ging", (1.6, 2.2))])
    out = apply(longer, RATE, text, "de", times, (old, new))
    first = np.flatnonzero(np.abs(out) <= 0.0008)
    gaps = np.split(first, np.flatnonzero(np.diff(first) > 1) + 1)
    long = max(gaps, key=len)
    assert long[0] / RATE == pytest.approx(1.4, abs=0.05) and len(long) / RATE == pytest.approx(0.8, abs=0.05)


def test_nothing_to_go_by_stays():
    for clip, text in ((tone(0.05), "Ja."), (silence(1), TEXT), (tone(1), "..."), (tone(1), TEXT)):
        assert calm(clip, RATE, text, "de", Times(text, []))[0] is clip
