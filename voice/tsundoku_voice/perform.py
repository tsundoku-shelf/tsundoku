"""Reads a text with a voice the way it asks to be read: garbled clips are made again, statements end low,
quotes are whispered, soft or shouted as their speech tags say, and long silences are shortened.
"""

import logging
import threading
from collections import OrderedDict
from collections.abc import Callable

import numpy as np

from .acting import Span, directions, statement_ends
from .effects import act, cap_pauses, lower_end, silences
from .engines import Cancelled
from .listen import Match, Recogniser, compare

log = logging.getLogger(__name__)

ATTEMPTS = 3  # generations of a clip that is checked carefully
NAMES = 2000  # words remembered as beyond the recogniser
BREAK = 0.25  # seconds: a pause that may be the end of a sentence
NEAR = 1.0  # seconds between such a pause and where the letters say it should be
WORD = 0.45  # seconds taken for the last word when nobody recognised it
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


def _by_pauses(clip: np.ndarray, rate: int, text: str, words: list[tuple[int, int]]) -> list[tuple[float, float]]:
    """About when the last words of sentences are spoken, judged by the pauses alone."""
    pauses, begin, end = silences(clip, rate, BREAK)
    total = sum(c.isalnum() for c in text)
    found, since = [], begin
    for _, stop in words:
        if not any(c.isalnum() for c in text[stop:]):
            found.append((end - WORD, end))
            continue
        expected = begin + (end - begin) * sum(c.isalnum() for c in text[:stop]) / total
        near = [p for p in pauses if p[0] > since and abs(p[0] - expected) <= NEAR]
        if near:
            at, since = max(near, key=lambda p: p[1] - p[0])
            found.append((at - WORD, at))
    return found


def _lower_ends(
    clip: np.ndarray, rate: int, text: str, match: Match | None, spans: list[Span], stop: threading.Event
) -> np.ndarray:
    """The clip with the statements ending low; whispered and shouted ones keep their melody."""
    words = [
        (a, b) for a, b in statement_ends(text)
        if not any(s.style != "soft" and s.start <= a < s.end for s in spans)
    ]
    if not words:
        return clip
    if match:
        times = [t for t in (match.times(a, b) for a, b in words) if t]
    else:
        times = _by_pauses(clip, rate, text, words)
    for start, end in times:
        _check(stop)
        clip = lower_end(clip, rate, start, end)
    return clip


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
    match = None
    if best:
        clip, match = best
    try:
        clip = _lower_ends(clip, rate, text, match, spans, stop)
    except Cancelled:
        raise
    except Exception as e:
        _report("lowering a sentence end", e)
    _check(stop)
    ends: list[int] = []
    if match:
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
