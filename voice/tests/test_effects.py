import numpy as np
import pytest

from tsundoku_voice.effects import LEVEL, act, cap_pauses, style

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
