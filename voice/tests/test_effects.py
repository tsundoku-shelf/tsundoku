import numpy as np
import pytest

from tsundoku_voice.effects import (
    CLAUSE_END,
    CLAUSE_KEEP,
    END,
    KEEP,
    LEVEL,
    act,
    cap_pauses,
    lower_end,
    silences,
    style,
)

pytest.importorskip("pyworld")

RATE = 24000


def tone(seconds, level=0.2):
    """A buzz with harmonics, as voiced as speech."""
    t = np.arange(int(seconds * RATE)) / RATE
    x = sum(np.sin(2 * np.pi * 150 * k * t) / k for k in range(1, 20))
    return (level * x / np.abs(x).max()).astype(np.float32)


def silence(seconds):
    return np.zeros(int(seconds * RATE), dtype=np.float32)


def rms(x):
    return float(np.sqrt(np.mean(np.square(x, dtype=np.float64))))


def periodicity(x):
    """How much the signal repeats at the period of the tone."""
    x = x[len(x) // 4 : -len(x) // 4].astype(np.float64)
    lag = RATE // 150
    return float(np.dot(x[:-lag], x[lag:]) / np.dot(x, x))


@pytest.mark.parametrize("kind, length", [("whisper", 1.0), ("soft", 5.3 / 5), ("shout", 4.9 / 5)])
def test_style_length(kind, length):
    out = style(tone(1), RATE, kind)
    assert out.dtype == np.float32 and abs(len(out) / RATE - length) < 0.02 and np.abs(out).max() <= 1


def test_a_whisper_has_no_voice():
    assert periodicity(tone(1)) > 0.8
    assert abs(periodicity(style(tone(1), RATE, "whisper"))) < 0.3


def test_silence_stays():
    assert not style(silence(0.5), RATE, "whisper").any()


@pytest.mark.parametrize("kind", ["whisper", "soft", "shout"])
def test_levels_of_a_part(kind):
    clip = np.concatenate([tone(1), silence(0.2), tone(1), silence(0.2), tone(1)])
    out, ends = act(clip, RATE, [(1.2, 2.2, kind, True)])
    assert out.dtype == np.float32 and abs(len(out) - len(clip)) < 0.1 * RATE
    assert np.array_equal(out[:RATE], clip[:RATE]) and np.array_equal(out[-RATE:], clip[-RATE:])
    part = out[int(1.3 * RATE) : int(2.1 * RATE)]
    assert rms(part) / rms(clip[:RATE]) == pytest.approx(LEVEL[kind], rel=0.2)
    assert len(ends) == 1 and abs(ends[0] / RATE - 2.3) < 0.2


def test_several_parts_and_hopeless_ones():
    clip = np.concatenate([tone(1), silence(1), tone(1)])
    for parts in ([(1.3, 1.6, "shout", False)], [(0.5, 0.52, "soft", False)], [(9.0, 10.0, "whisper", True)]):
        out, ends = act(clip, RATE, parts)
        assert np.array_equal(out, clip) and ends == []
    out, ends = act(clip, RATE, [(2.0, 3.0, "soft", True), (0.0, 1.0, "whisper", True)])
    assert len(ends) == 2 and ends[0] < ends[1]
    for short in (np.zeros(0), np.zeros(10), tone(0.001)):
        assert len(act(short, RATE, [(0.0, 1.0, "shout", False)])[0]) == len(short)


def test_long_pauses_are_shortened():
    clip = np.concatenate([silence(1), tone(1), silence(1.5), tone(1), silence(0.3), tone(1), silence(1)])
    out = cap_pauses(clip, RATE)
    # Only the pause inside that is longer than 0.55 s; the ends are left for even_pauses.
    assert len(clip) - len(out) == pytest.approx(0.95 * RATE, abs=0.03 * RATE)
    assert np.array_equal(out[: 2 * RATE], clip[: 2 * RATE])


def test_the_pause_before_a_tag_is_shorter():
    clip = np.concatenate([tone(1), silence(1), tone(1)])
    assert len(cap_pauses(clip, RATE)) / RATE == pytest.approx(2.55, abs=0.03)
    assert len(cap_pauses(clip, RATE, [RATE])) / RATE == pytest.approx(2.28, abs=0.03)
    assert len(cap_pauses(np.zeros(5), RATE)) == 5 and len(cap_pauses(silence(1), RATE)) == RATE


def glide(*pieces):
    """A buzz whose pitch moves through pieces of (seconds, from, to) in Hz."""
    f = np.concatenate([np.linspace(a, b, int(s * RATE)) for s, a, b in pieces])
    phase = 2 * np.pi * np.cumsum(f) / RATE
    return (0.08 * sum(np.sin(k * phase) / k for k in range(1, 15))).astype(np.float32)


def pitch(x, start, end):
    import pyworld as pw

    f0, t = pw.harvest(np.ascontiguousarray(x, dtype=np.float64), RATE, f0_floor=60, f0_ceil=400)
    return float(np.median(f0[(t >= start) & (t < end) & (f0 > 0)]))


RISING = (silence(0.2), glide((1.2, 150, 150), (0.4, 150, 200)), silence(0.5))


def test_a_rising_end_is_made_to_fall():
    clip = np.concatenate(RISING)
    out = lower_end(clip, RATE, 1.4, 1.8)
    assert out.dtype == np.float32 and len(out) == len(clip)
    assert pitch(clip, 1.65, 1.78) > 180
    assert 12 * np.log2(pitch(out, 1.65, 1.78) / 150) < -2.5
    # The region is at most 0.7 s before the end, and the crossfade 30 ms before that.
    assert np.array_equal(out[: int(1.05 * RATE)], clip[: int(1.05 * RATE)])
    assert np.array_equal(out[int(2.1 * RATE) :], clip[int(2.1 * RATE) :])


def test_the_real_end_of_the_sound_is_lowered_when_the_time_stops_short():
    out = lower_end(np.concatenate(RISING), RATE, 1.3, 1.65)
    assert pitch(out, 1.7, 1.78) < 140


def test_an_end_that_falls_already_stays():
    clip = np.concatenate([glide((1.2, 150, 150), (0.4, 150, 110)), silence(0.3)])
    assert np.array_equal(lower_end(clip, RATE, 1.2, 1.6), clip)


def test_an_end_without_enough_voice_stays():
    noise = np.random.default_rng(0).normal(0, 0.05, 2 * RATE).astype(np.float32)
    creaky = np.concatenate([glide((1.2, 150, 150), (0.4, 72, 72)), silence(0.3)])
    for clip in (silence(2), noise, creaky, silence(0), tone(0.1), glide((0.4, 150, 200))):
        assert np.array_equal(lower_end(clip, RATE, 1.2, 1.6), clip)
    clip = np.concatenate(RISING)
    for start, end in ((5.0, 6.0), (0.0, 0.1), (-1.0, 0.0)):
        assert np.array_equal(lower_end(clip, RATE, start, end), clip)


def test_pauses_and_the_ends_of_the_sound():
    clip = np.concatenate([silence(0.5), tone(1), silence(0.4), tone(1), silence(0.1), tone(1), silence(1)])
    found, begin, end = silences(clip, RATE, 0.25)
    assert found == [pytest.approx((1.5, 1.9), abs=0.02)]
    assert (begin, end) == pytest.approx((0.5, 4.0), abs=0.02)
    assert silences(silence(1), RATE, 0.25) == ([], 0.0, 0.0) == silences(silence(0), RATE, 0.25)


def test_a_clause_end_falls_less():
    clip = np.concatenate(RISING)
    out = lower_end(clip, RATE, 1.4, 1.8, CLAUSE_END, CLAUSE_KEEP)
    assert -2.5 < 12 * np.log2(pitch(out, 1.7, 1.78) / 150) < -0.5
    level = np.concatenate([glide((1.6, 150, 150)), silence(0.3)])
    assert np.array_equal(lower_end(level, RATE, 1.2, 1.6), lower_end(level, RATE, 1.2, 1.6, END, KEEP, True))
    assert not np.array_equal(lower_end(level, RATE, 1.2, 1.6, CLAUSE_END, -0.5), level)


def test_without_extension_the_next_word_keeps_its_pitch():
    # A rising word, then the next one at once.
    clip = np.concatenate([glide((1.2, 150, 150), (0.4, 150, 200), (0.5, 150, 150)), silence(0.3)])
    out = lower_end(clip, RATE, 1.2, 1.6, CLAUSE_END, CLAUSE_KEEP, extend=False)
    assert pitch(out, 1.5, 1.58) < 160
    assert pitch(out, 1.65, 1.8) == pytest.approx(150, rel=0.02)
