"""A short tone instead of speech, for tests."""

import threading

import numpy as np

from . import Voice

RATE = 24000


class FakeEngine:
    name = "fake"
    model = "tone-1"

    def voices(self) -> list[Voice]:
        return [Voice("low", "Low tone", ("de", "en")), Voice("high", "High tone", ("de", "en"))]

    def prepare(self) -> None:
        pass

    def synthesize(
        self, text: str, voice: str, lang: str, stop: threading.Event, careful: bool = False
    ) -> tuple[np.ndarray, int]:
        # Longer text, longer tone, like speech.
        seconds = min(max(len(text) * 0.06, 0.3), 15)
        t = np.arange(int(seconds * RATE), dtype=np.float32) / RATE
        return 0.2 * np.sin(2 * np.pi * (220 if voice == "low" else 440) * t), RATE
