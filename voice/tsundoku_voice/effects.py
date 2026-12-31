"""Makes parts of a clip whispered, soft or shouted with the WORLD vocoder, and shortens long silences."""

import numpy as np

LEVEL = {"whisper": 0.38, "soft": 0.6, "shout": 1.5}  # of the loudness of the clip's speech
PAUSE = 0.55  # seconds: the longest silence inside a clip
TAG_PAUSE = 0.28  # between a quote and its speech tag
SHORTEST = 0.1  # seconds: less than this is not restyled


def _rms(x: np.ndarray) -> float:
    return float(np.sqrt(np.mean(np.square(x, dtype=np.float64)))) if len(x) else 0.0


def _loudness(x: np.ndarray, rate: int) -> float:
    """The RMS of the frames with speech."""
    h = rate // 50
    if len(x) < h:
        return 0.0
    q = np.sqrt(np.mean(np.square(x[: len(x) // h * h], dtype=np.float64).reshape(-1, h), axis=1))
    return float(np.sqrt(np.mean(q[q > 0.1 * q.max()] ** 2))) if q.max() > 0 else 0.0


def _tilt(x: np.ndarray, rate: int, low: float, high: float) -> np.ndarray:
    """Gain in dB below 300 Hz and above 3 kHz, none at 1 kHz."""
    spectrum = np.fft.rfft(x)
    f = np.fft.rfftfreq(len(x), 1 / rate)
    gain = np.interp(np.log2(np.maximum(f, 50)), np.log2([50, 300, 1000, 3000, 12000]), [low, low, 0, high, high])
    return np.fft.irfft(spectrum * 10 ** (gain / 20), len(x))


def style(samples: np.ndarray, rate: int, kind: str) -> np.ndarray:
    """The same words whispered, soft or shouted; silence stays as it is."""
    import pyworld as pw

    x = np.ascontiguousarray(samples, dtype=np.float64)
    loud = _rms(x)
    if loud == 0:
        return x.astype(np.float32)
    f0, t = pw.harvest(x, rate, f0_floor=60, f0_ceil=400)
    sp = pw.cheaptrick(x, f0, t, rate)
    ap = pw.d4c(x, f0, t, rate)
    if kind == "whisper":
        # No voice at all, only shaped noise.
        y = _tilt(pw.synthesize(np.zeros_like(f0), sp, np.ones_like(ap), rate), rate, -18, 4)
        gain = 0.5
    elif kind == "soft":
        y = _tilt(pw.synthesize(f0 * 0.97, sp, np.clip(ap**0.6, 0, 1), rate, 5.3), rate, 0, -1)
        gain = 0.6
    else:
        y = _tilt(pw.synthesize(f0 * 1.18, sp, ap, rate, 4.9), rate, -4, 5)
        gain = 1.45
    made = _rms(y)
    if made > 0:
        y = y * gain * loud / made
    return (np.tanh(y) if kind == "shout" else y).astype(np.float32)


def _edge(x: np.ndarray, rate: int, seconds: float) -> int:
    """The middle of the quietest 10 ms within 120 ms of a time."""
    h = rate // 100
    c = int(seconds * rate)
    found = [
        (np.abs(x[i : i + h]).mean(), i) for i in range(max(0, c - 12 * h), min(len(x) - h, c + 12 * h), h // 2)
    ]
    return min(found)[1] + h // 2 if found else min(max(c, 0), len(x))


def act(samples: np.ndarray, rate: int, parts: list[tuple[float, float, str, bool]]) -> tuple[np.ndarray, list[int]]:
    """Restyles the parts (start and end in seconds, style, whether a speech tag follows).

    Returns the clip and the samples at which a quote ends and its tag follows.
    """
    x = np.asarray(samples, dtype=np.float32).reshape(-1)
    reference = _loudness(x, rate)
    out, ends, done, length = [], [], 0, 0
    for start, end, kind, tag_follows in sorted(parts):
        i0 = max(done, _edge(x, rate, start))
        i1 = _edge(x, rate, end + 0.03)
        if i1 - i0 < SHORTEST * rate or reference == 0 or _loudness(x[i0:i1], rate) < 0.02 * reference:
            continue
        y = style(x[i0:i1], rate, kind)[: i1 - i0 + rate]
        made = _loudness(y, rate)
        if made == 0:
            continue
        y = y * np.float32(min(3.0, LEVEL[kind] * reference / made))
        if kind == "shout":
            y = np.tanh(y / 0.9) * np.float32(0.9)
        fade = min(rate // 200, len(y) // 4)  # 5 ms, against clicks
        ramp = np.linspace(0.0, 1.0, fade, dtype=np.float32)
        y[:fade] *= ramp
        y[len(y) - fade :] *= ramp[::-1]
        out += [x[done:i0], y]
        length += i0 - done + len(y)
        done = i1
        if tag_follows:
            ends.append(length)
    return np.concatenate([*out, x[done:]]), ends


def cap_pauses(samples: np.ndarray, rate: int, quote_ends: list[int] | tuple = ()) -> np.ndarray:
    """Shortens long silences inside a clip, more between a quote and its tag (at `quote_ends`)."""
    x = np.asarray(samples, dtype=np.float32).reshape(-1)
    h = rate // 100  # 10 ms
    if len(x) < h:
        return x
    rms = np.sqrt(np.mean(np.square(x[: len(x) // h * h]).reshape(-1, h), axis=1))
    silent = rms < 0.01 * np.abs(x).max()
    out, i, last = [], 0, 0
    while i < len(silent):
        j = i
        while j < len(silent) and silent[j]:
            j += 1
        if 0 < i < j < len(silent):
            tag = any(i * h - 0.15 * rate <= end <= j * h + 0.15 * rate for end in quote_ends)
            keep = int((TAG_PAUSE if tag else PAUSE) * 100)
            if j - i > keep:
                cut = i + keep * 2 // 3
                out.append(x[last : cut * h])
                last = (j - (keep - keep * 2 // 3)) * h
        i = max(j, i + 1)
    out.append(x[last:])
    return np.concatenate(out)
