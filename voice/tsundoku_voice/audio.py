"""The pauses around a clip and MP3 encoding through libsndfile."""

import io

import numpy as np
import soundfile as sf

SILENCE = 0.02  # of the clip's peak
LEAD = 0.04  # seconds of silence kept at the start
MARGIN = 0.06  # seconds kept after the last loud frame


def _tail(text: str) -> float:
    """Seconds of silence after a clip, by how its text ends."""
    end = text.rstrip(" \"')]}»”’“‘›")[-1:]
    if end and end in ".!?…。！？؟":
        return 0.6
    if end and end in ",;:—–-，、；：،؛":
        return 0.2
    return 0.9  # no punctuation: a heading


def even_pauses(samples: np.ndarray, rate: int, text: str) -> np.ndarray:
    """Replaces the irregular silence around a clip: about 40 ms before it, a pause by the punctuation after."""
    mono = np.asarray(samples, dtype=np.float32).reshape(-1)
    peak = float(np.max(np.abs(mono), initial=0.0))
    if peak <= 0:
        return mono
    frame = max(1, rate // 100)  # 10 ms
    loud = np.flatnonzero(np.maximum.reduceat(np.abs(mono), np.arange(0, len(mono), frame)) > peak * SILENCE)
    start = max(0, int(loud[0]) * frame - int(LEAD * rate))
    # The margin keeps soft consonants at the end.
    end = min(len(mono), (int(loud[-1]) + 1) * frame + int(MARGIN * rate))
    out = mono[start:end].copy()
    fade = min(len(out), rate // 200)  # 5 ms, against clicks
    ramp = np.linspace(0.0, 1.0, fade, dtype=np.float32)
    out[:fade] *= ramp
    out[len(out) - fade :] *= ramp[::-1]
    return np.concatenate([out, np.zeros(int(_tail(text) * rate), dtype=np.float32)])


def to_mp3(samples: np.ndarray, rate: int) -> bytes:
    """Mono audio in [-1, 1] as MP3 with a constant bitrate of 80 (24 kHz) or 96 kbit/s (48 kHz)."""
    mono = np.clip(np.asarray(samples, dtype=np.float32).reshape(-1), -1.0, 1.0)
    out = io.BytesIO()
    # libsndfile sets the bitrate through the compression level, on a different scale above 24 kHz.
    level = 0.5 if rate <= 24000 else 0.75
    sf.write(out, mono, rate, format="MP3", subtype="MPEG_LAYER_III", bitrate_mode="CONSTANT", compression_level=level)
    return out.getvalue()
