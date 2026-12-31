"""MP3 encoding through libsndfile."""

import io

import numpy as np
import soundfile as sf


def to_mp3(samples: np.ndarray, rate: int) -> bytes:
    """Mono audio in [-1, 1] as MP3 with a constant bitrate of 80 (24 kHz) or 96 kbit/s (48 kHz)."""
    mono = np.clip(np.asarray(samples, dtype=np.float32).reshape(-1), -1.0, 1.0)
    out = io.BytesIO()
    # libsndfile sets the bitrate through the compression level, on a different scale above 24 kHz.
    level = 0.5 if rate <= 24000 else 0.75
    sf.write(out, mono, rate, format="MP3", subtype="MPEG_LAYER_III", bitrate_mode="CONSTANT", compression_level=level)
    return out.getvalue()
