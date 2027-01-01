"""Reads a text with a voice the way it asks to be read: garbled clips are made again, statements and clauses
end low, quotes are whispered, soft or shouted as their speech tags say, fast phrases are slowed down and pauses
follow the punctuation.
"""

import logging
import threading
from collections import OrderedDict
from collections.abc import Callable

import numpy as np

from .acting import Span, boundaries, directions
from .effects import CLAUSE_END, CLAUSE_KEEP, END, KEEP, act, lower_end, silences
from .engines import Cancelled
from .listen import Match, Recogniser, compare
from .pauses import apply, breaks
from .tempo import calm

log = logging.getLogger(__name__)

ATTEMPTS = 3  # generations of a clip that is checked carefully
NAMES = 2000  # words remembered as beyond the recogniser
BREAK = 0.25  # seconds: a pause that may be the end of a sentence or clause
NEAR = 1.0  # seconds between such a pause and where the letters say it should be
WORD = 0.45  # seconds taken for the last word when nobody recognised it
# Of lower_end: target, keep, extend.
LOWERING = {
    "statement": (END, KEEP, True),
    "comma": (CLAUSE_END, CLAUSE_KEEP, True),
    "conjunction": (CLAUSE_END, CLAUSE_KEEP, False),
}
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


def _by_pauses(
    clip: np.ndarray, rate: int, text: str, words: list[tuple[int, int, str]]
) -> list[tuple[float, float, str]]:
    """About when the words before sentence ends and commas are spoken, judged by the pauses alone. A
    conjunction without a comma leaves no pause to go by.
    """
    pauses, begin, end = silences(clip, rate, BREAK)
    total = sum(c.isalnum() for c in text)

    def expected(stop: int) -> float:
        return begin + (end - begin) * sum(c.isalnum() for c in text[:stop]) / total

    # Sentence ends choose first, each the longest pause near it; commas take what is left between them.
    at: dict[int, float] = {}  # index of the word -> when its pause begins
    since = begin
    for i, (_, stop, kind) in enumerate(words):
        if kind != "statement":
            continue
        if not any(c.isalnum() for c in text[stop:]):
            at[i] = end
            continue
        near = [p for p in pauses if p[0] > since and abs(p[0] - expected(stop)) <= NEAR]
        if near:
            at[i], since = max(near, key=lambda p: p[1] - p[0])
    since = begin
    for i, (_, stop, kind) in enumerate(words):
        if kind == "comma":
            until = min((t for j, t in at.items() if j > i), default=end)
            near = [p[0] for p in pauses if since < p[0] < until and abs(p[0] - expected(stop)) <= NEAR]
            if near:
                at[i] = min(near, key=lambda t: abs(t - expected(stop)))
        since = at.get(i, since)
    return [(at[i] - WORD, at[i], words[i][2]) for i in sorted(at)]


def _sound_ends(clip: np.ndarray, rate: int, times: list[tuple[float, float, str]]) -> list[tuple[float, float, str]]:
    """The times of words from the model, ending where the sound does: before a pause the model may stay with a
    word up to 0.5 s into the silence.
    """
    pauses, _, last = silences(clip, rate, 0.08)
    return [
        (start, next((a for a, b in pauses if start < a < end <= b + 0.02), min(end, last)), kind)
        for start, end, kind in times
    ]


def _lower_ends(
    clip: np.ndarray, rate: int, text: str, lang: str, match, spans: list[Span],
    stop: threading.Event,
) -> np.ndarray:
    """The clip with statements and clauses ending low; whispered and shouted ones keep their melody."""
    words = [
        (a, b, kind) for a, b, kind in boundaries(text, lang)
        if not any(s.style != "soft" and s.start <= a < s.end for s in spans)
    ]
    if not words:
        return clip
    if match is not None:
        times = [(*t, kind) for a, b, kind in words if (t := match.times(a, b))]
        if not isinstance(match, Match):
            times = _sound_ends(clip, rate, times)
    else:
        times = _by_pauses(clip, rate, text, words)
    # Statements first: what comes after cannot change how they turn out.
    for start, end, kind in sorted(times, key=lambda t: t[2] != "statement"):
        _check(stop)
        clip = lower_end(clip, rate, start, end, *LOWERING[kind])
    return clip


def perform(
    generate: Callable[[], tuple], rate: int, text: str, lang: str, careful: bool,
    stop: threading.Event, recogniser: Recogniser, fast: Recogniser, names: Names,
) -> np.ndarray:
    """`text` is what the voice reads (spelled out); `generate` makes one clip of it and, if the voice can tell,
    the times of its words (an Alignment, else None). `recogniser` listens to careful clips; `fast` to those
    somebody waits for whose words have no times.
    """
    spans = directions(text, lang)
    clip, aligned = generate()
    best: tuple[np.ndarray, object, Match] | None = None
    if careful or (aligned is None and (spans or boundaries(text, lang) or breaks(text, lang))):
        ears = recogniser if careful else fast
        tries: list[tuple[np.ndarray, object, Match]] = []
        missed: set = set()  # wrong words of any attempt so far
        for attempt in range(ATTEMPTS):
            if attempt:
                _check(stop)
                clip, aligned = generate()
            _check(stop)
            try:
                match = compare(text, ears.words(clip, rate, lang), lang)
            except Exception as e:
                _report("speech recognition", e)
                break
            tries.append((clip, aligned, match))
            for _, word in match.wrong & missed:
                names.add(lang, word)
            missed |= match.wrong
            left = [names.without(lang, m.wrong) for *_, m in tries]
            best = tries[min(range(len(left)), key=lambda i: len(left[i]))]
            # The same words again: a weakness of the recogniser rather than of the voice.
            if not careful or not left[-1] or left[-1] in left[:-1]:
                break
    _check(stop)
    match = None
    if best:
        clip, aligned, match = best
    times = aligned if aligned is not None else match
    try:
        clip = _lower_ends(clip, rate, text, lang, times, spans, stop)
    except Cancelled:
        raise
    except Exception as e:
        _report("lowering the end of a sentence or clause", e)
    _check(stop)
    if times is not None:
        parts = [(*t, span.style) for span in spans if (t := times.times(span.start, span.end))]
        if parts:
            try:
                clip = act(clip, rate, parts)
            except Exception as e:
                _report("restyling a quote", e)
    _check(stop)
    # Changes the times: nothing but the pauses may follow, which are told how.
    stretched = None
    if times is not None:
        try:
            clip, stretched = calm(clip, rate, text, lang, times)
        except Exception as e:
            _report("calming the tempo", e)
    _check(stop)
    # Last: everything before goes by times that this changes.
    try:
        clip = apply(clip, rate, text, lang, times, stretched)
    except Exception as e:
        _report("setting the pauses", e)
    return clip
