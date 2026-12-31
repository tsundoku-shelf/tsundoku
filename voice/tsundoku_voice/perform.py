"""Reads a text with a voice the way it asks to be read: garbled clips are made again, quotes are whispered,
soft or shouted as their speech tags say, and long silences are shortened.
"""

import logging
import threading
from collections import OrderedDict
from collections.abc import Callable

import numpy as np

from .acting import directions
from .effects import act, cap_pauses
from .engines import Cancelled
from .listen import Match, Recogniser, compare

log = logging.getLogger(__name__)

ATTEMPTS = 3  # generations of a clip that is checked carefully
NAMES = 2000  # words remembered as beyond the recogniser
_reported: set[str] = set()


def _report(what: str, e: Exception) -> None:
    """Once per kind of failure, and only its type: a message of a library may quote the text."""
    kind = f"{what} failed ({type(e).__name__})"
    if kind not in _reported:
        _reported.add(kind)
        log.warning("%s; reading goes on without it", kind)


class Names:
    """Capitalised words the recogniser got wrong twice in one clip, mostly names it cannot spell. They are book
    text: kept in memory only, never logged. The least recently met go first.
    """

    def __init__(self, size: int = NAMES):
        self.size = size
        self.known: OrderedDict[tuple[str, str], None] = OrderedDict()

    def add(self, lang: str, word: str) -> None:
        if word[:1].isupper():
            self.known[lang, word] = None
            self.known.move_to_end((lang, word))
            while len(self.known) > self.size:
                self.known.popitem(last=False)

    def without(self, lang: str, wrong: frozenset) -> frozenset:
        """The wrong words (offset, word) that still count."""
        left = set()
        for offset, word in wrong:
            if (lang, word) in self.known:
                self.known.move_to_end((lang, word))
            else:
                left.add((offset, word))
        return frozenset(left)


def _check(stop: threading.Event) -> None:
    if stop.is_set():
        raise Cancelled()


def perform(
    generate: Callable[[], np.ndarray], rate: int, text: str, lang: str, careful: bool,
    stop: threading.Event, recogniser: Recogniser, names: Names,
) -> np.ndarray:
    """`text` is what the voice reads (spelled out); `generate` makes one clip of it."""
    spans = directions(text, lang)
    clip = generate()
    best: tuple[np.ndarray, Match] | None = None
    if spans or careful:
        tries: list[tuple[np.ndarray, Match]] = []
        missed: set = set()  # wrong words of any attempt so far
        for attempt in range(ATTEMPTS):
            if attempt:
                _check(stop)
                clip = generate()
            _check(stop)
            try:
                match = compare(text, recogniser.words(clip, rate, lang), lang)
            except Exception as e:
                _report("speech recognition", e)
                break
            tries.append((clip, match))
            for _, word in match.wrong & missed:
                names.add(lang, word)
            missed |= match.wrong
            left = [names.without(lang, m.wrong) for _, m in tries]
            best = tries[min(range(len(left)), key=lambda i: len(left[i]))]
            # The same words again: a weakness of the recogniser rather than of the voice.
            if not careful or not left[-1] or left[-1] in left[:-1]:
                break
    _check(stop)
    ends: list[int] = []
    if best:
        clip, match = best
        parts = []
        for span in spans:
            times = match.times(span.start, span.end)
            if times:
                parts.append((*times, span.style, span.tag_follows))
        if parts:
            try:
                clip, ends = act(clip, rate, parts)
            except Exception as e:
                _report("restyling a quote", e)
    _check(stop)
    return cap_pauses(clip, rate, ends)
