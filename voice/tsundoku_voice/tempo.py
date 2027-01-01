"""A calm tempo, by fixed rules: phrases spoken faster than an audiobook reader's are slowed down a little, without
changing the pitch, and so is the last word before a long break. The same clip and text give the same result.

A phrase is what stands between two breaks of the text (`pauses.breaks`).
"""

import re

import numpy as np
from scipy.fft import irfft, rfft

from .pauses import after, breaks

# Syllables per second of sound an audiobook is read at; other languages have other rates and stay as they are.
# German from 30 LibriVox readers (median 5.0); the English value is taken over, not measured.
TARGET = {"de": 4.9, "en": 4.9}
KEEP = 0.3  # of what a phrase is faster than that
MOST = 1.4  # times longer a phrase gets at most
FINAL = 1.1  # the last word before a long break, in a phrase that is slowed, lasts this much longer still
LONG = 0.5  # seconds: such a break
MOST_TOTAL = 1.45
SHORT = 4  # syllables: a shorter phrase is counted with its neighbour
IMPLAUSIBLE = 12.0  # syllables per second: then the times are wrong, and the phrase stays
GAP = 0.1  # seconds: a silence this long is not sound
SILENT = 0.03  # of the loudest 10 ms: less is silence
STEP = 0.005  # seconds: the factor is given per step
RAMP = 0.05  # seconds over which it changes
WINDOW = 0.03  # seconds of the overlapping pieces
SEARCH = 0.015  # seconds a piece may be moved to fit the one before: a low voice's period is 10 ms

_WORD = re.compile(r"[^\W_]+")
_VOWELS = re.compile(r"[aeiouyäöüàâáéèêëíìîïóòôúùûœ]+")


def syllables(word: str, lang: str) -> int:
    """Groups of vowels, at least one. A silent "e" at the end of an English word does not count."""
    word = word.lower()
    found = len(_VOWELS.findall(word))
    if lang == "en" and found > 1 and word.endswith("e") and word[-2] not in "aeiouy" and not word.endswith("le"):
        found -= 1
    return max(1, found)


def _levels(x: np.ndarray, size: int) -> np.ndarray:
    return np.sqrt(np.mean(np.square(x[: len(x) // size * size]).reshape(-1, size), axis=1))


def _sound(quiet: np.ndarray, a: float, b: float) -> float:
    """Seconds from the first to the last sound between two times, without the silences of GAP inside."""
    part = quiet[int(a * 100) : int(b * 100 + 0.5)]
    loud = np.flatnonzero(~part)
    if not len(loud):
        return 0.0
    gaps = np.diff(loud) - 1
    return float(loud[-1] - loud[0] + 1 - gaps[gaps >= GAP * 100].sum()) / 100


def factors(
    samples: np.ndarray, rate: int, text: str, lang: str, times
) -> list[tuple[float, float, float]]:
    """(from, to, factor) in seconds: which parts of the clip last how many times longer. `times` tells when words
    are spoken (an Alignment or Match).
    """
    target = TARGET.get(lang)
    if target is None or len(samples) < rate // 10:
        return []
    duration = len(samples) / rate
    rms = _levels(samples, rate // 100)
    quiet = rms <= SILENT * rms.max()
    found = breaks(text, lang)
    stops = [b.word[1] for b in found]
    # Per word with a time: offset, syllables, when it ends.
    words, last = [], 0.0
    for m in _WORD.finditer(text):
        t = times.times(*m.span())
        if t:
            last = min(duration, max(last, t[1]))
            words.append((m.start(), syllables(m.group(0), lang), last))
    if not words:
        return []
    # Phrases as [syllables, first word, last word].
    phrases: list[list[int]] = []
    for i, (offset, count, _) in enumerate(words):
        if not phrases or any(words[i - 1][0] < stop <= offset for stop in stops):
            phrases.append([count, i, i])
        else:
            phrases[-1] = [phrases[-1][0] + count, phrases[-1][1], i]
    i = 0
    while len(phrases) > 1 and i < len(phrases):
        if phrases[i][0] >= SHORT:
            i += 1
            continue
        j = i if i + 1 < len(phrases) else i - 1
        a, b = phrases[j], phrases.pop(j + 1)
        phrases[j] = [a[0] + b[0], a[1], b[2]]
        i = j

    # The words before a long break, by index.
    slowing = {
        max((i for i, w in enumerate(words) if w[0] < b.word[1]), default=-1)
        for b in found if b.kind != "bare" and b.seconds >= LONG
    }
    if after(text) >= LONG:
        slowing.add(len(words) - 1)

    parts, begin = [], 0.0
    for count, first, end in phrases:
        until = duration if end == len(words) - 1 else words[end][2]
        seconds = _sound(quiet, begin, until)
        speed = count / seconds if seconds else 0.0
        if target < speed <= IMPLAUSIBLE:
            factor = min(MOST, speed / (target + KEEP * (speed - target)))
            at = begin
            for i in sorted(i for i in slowing if first <= i <= end):
                start = max(at, words[i - 1][2] if i else 0.0)
                stop = until if i == end else words[i][2]
                parts += [(at, start, factor), (start, stop, min(MOST_TOTAL, factor * FINAL))]
                at = stop
            parts.append((at, until, factor))
        begin = until
    return [p for p in parts if p[1] > p[0]]


def curve(samples: np.ndarray, rate: int, parts: list[tuple[float, float, float]]) -> np.ndarray:
    """The factor of every STEP of the clip, changing smoothly.

    Sudden onsets (a "p" or "t" bursting) are stretched like the rest: holding them back made the words harder to
    recognise, and they were not heard twice less often.
    """
    out = np.ones(len(samples) // int(STEP * rate))
    for a, b, factor in parts:
        out[round(a / STEP) : round(b / STEP)] = factor
    n = round(RAMP / STEP) // 2
    return np.convolve(np.pad(out, n, mode="edge"), np.ones(2 * n + 1) / (2 * n + 1), "valid")


def stretch(samples: np.ndarray, rate: int, factor: np.ndarray) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
    """The clip with every STEP lasting `factor` times as long, by overlapping pieces of it (WSOLA): each is moved a
    little so that it goes on like the one before, which keeps the pitch.

    Returns also the time map as old and new times in seconds.
    """
    x = np.asarray(samples, dtype=np.float32).reshape(-1)
    h = int(STEP * rate)
    old = np.append(np.arange(len(factor)) * h, len(x)).astype(float)
    lengths = np.diff(old) * factor
    new = np.concatenate([[0.0], np.cumsum(lengths)])
    size = 2 * (int(WINDOW * rate) // 2)
    hop, reach = size // 2, int(SEARCH * rate)
    pad = size + reach
    y = np.concatenate([np.zeros(pad), x, np.zeros(pad + size)])
    energy = np.concatenate([[0.0], np.cumsum(y**2)])
    window = np.hanning(size + 1)[:-1]  # adds up to one at half overlap
    total = int(round(new[-1]))
    out = np.zeros(total + 2 * size)
    centres = np.arange(0, total + hop, hop)
    ideal = np.rint(np.interp(centres, new, old)).astype(int) + pad - hop
    points = 1 << (size + 2 * reach).bit_length()
    last = None
    for k, position in enumerate(ideal):
        if last is not None:
            natural = last + hop
            # Where nothing is stretched the piece just goes on.
            if abs(natural - position) <= reach and abs(ideal[k] - ideal[k - 1] - hop) <= 1:
                position = natural
            else:
                low = position - reach
                area = y[low : low + size + 2 * reach]
                match = irfft(rfft(area, points) * np.conj(rfft(y[natural : natural + size], points)), points)
                match = match[: 2 * reach + 1]
                norm = energy[low + size : low + size + 2 * reach + 1] - energy[low : low + 2 * reach + 1]
                position = low + int(np.argmax(match / np.sqrt(np.maximum(norm, 1e-9))))
        out[k * hop : k * hop + size] += y[position : position + size] * window
        last = position
    return out[hop : hop + total].astype(np.float32), old / rate, new / rate


def calm(
    samples: np.ndarray, rate: int, text: str, lang: str, times
) -> tuple[np.ndarray, tuple[np.ndarray, np.ndarray] | None]:
    """The clip at a calm tempo, and the time map (old and new times in seconds) to it. Unchanged, with no map,
    where nothing is too fast.
    """
    parts = factors(samples, rate, text, lang, times)
    if not any(f > 1.005 for _, _, f in parts):
        return samples, None
    out, old, new = stretch(samples, rate, curve(samples, rate, parts))
    return out, (old, new)
