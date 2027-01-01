"""Pauses like an audiobook reader's, by fixed rules: how long each break of a text lasts, and setting the silence
of a clip to that. The same clip and text give the same pauses. Seconds.
"""

import re
from bisect import bisect_right
from dataclasses import dataclass

import numpy as np

from .acting import CONJUNCTIONS, TITLES
from .effects import _loudness, silences

# How long the silence at a break is.
SENTENCE = 0.8
ELLIPSIS = 0.6
SEMICOLON = 0.5
DASH = 0.45
ASIDE = 0.3  # on each side of a few words between two dashes
COLON = 0.4
TAG = 0.28  # between a quote and its speech tag
COMMA = 0.3
CONJUNCTION = 0.2  # "und", "or" and the like without a comma
HEADING = 0.9  # after a clip without punctuation
# The longest it may be elsewhere.
BARE_COMMA = 0.15  # a comma that gets no pause
ELSEWHERE = 0.3

ASIDE_WORDS = 3  # between two dashes, at most
# A comma gets its pause only with so many letters since the last pause and until the next strong break (any but
# a comma or conjunction, or the end), and so many words up to the next comma or strong break.
COMMA_SINCE, COMMA_UNTIL, COMMA_WORDS = 20, 15, 3
CONJUNCTION_SINCE, CONJUNCTION_UNTIL = 45, 20  # letters

# Setting them.
SILENT = 0.03  # of the loudest 10 ms: less is silence
# A breath or noise of at most BLIP seconds and FAINT times that level does not end a silence.
BLIP, FAINT = 0.05, 2.0
REAL = 0.12  # a shorter silence may be a stop consonant inside a word ("hatte")
SEARCH = (0.15, 0.35)  # before and after the end of a word: where a real silence is looked for
# Without one, the spot is the 10 ms near the end of the word where this is least: its level (of the speech's
# loudness) plus AWAY per second from that end. Farther off it would be inside or after a short next word.
CLOSE = (0.04, 0.08)
AWAY = 3.0
# In louder sound no pause is put; at a strong break the voice may be a little louder, with longer fades.
LOUD, LOUD_STRONG = 0.35, 0.6
FADE, FADE_LOUD = 0.02, 0.03
# Without times of words: silences of at least this are matched with strong breaks, by the letters.
MATCH, NEAR = 0.25, 1.0

_WORD = re.compile(r"[^\W_]+(?:['\-][^\W_]+)*")
# What stands between two words. A closing quote comes before any space.
_CLOSING = re.compile(r'[^\s"]*"')
_ENDING = re.compile(r"""[.!?]["')\]]*\s""")
_DOTS = re.compile(r"…|\.\.\.")
# A single hyphen is none: where it stood for a dash, spell() has made it one.
_DASH = re.compile(r"—|\s(?:–|-{2,})\s")
_COLON = re.compile(r""":["')\]]*\s""")
_COMMA = re.compile(r""",["')\]]*\s""")
_CONJUNCTION = {lang: re.compile(rf"(?:{words})", re.IGNORECASE) for lang, words in CONJUNCTIONS.items()}

STRONG = {
    "tag": TAG, "ellipsis": ELLIPSIS, "sentence": SENTENCE, "semicolon": SEMICOLON, "colon": COLON,
    "dash": DASH, "aside": ASIDE,
}


@dataclass(frozen=True)
class Break:
    word: tuple[int, int]  # offsets of the word before
    following: tuple[int, int]
    kind: str  # of STRONG, comma, conjunction or bare
    seconds: float  # for "bare" at most, else exactly


@dataclass(frozen=True)
class Place:
    end: float  # when the word before the break ends
    limit: float | None  # the end of the word after it
    seconds: float
    at_most: bool = False
    strong: bool = False


def _strong(before: str, gap: str, following: str) -> str | None:
    """The kind of the strong break in the gap between two words, if any."""
    if _CLOSING.match(gap) and re.search(r"[.!?,…]", gap) and ("," in gap or following[:1].islower()):
        return "tag"
    if _DOTS.search(gap):
        return "ellipsis"
    title = before in TITLES and gap.startswith(".")
    if _ENDING.search(gap) and not title and (following[0].isupper() or following[0].isdigit() or '"' in gap):
        return "sentence"
    if ";" in gap:
        return "semicolon"
    if _COLON.search(gap):
        return "colon"
    if _DASH.search(gap):
        return "dash"
    return None


def breaks(text: str, lang: str) -> list[Break]:
    """The breaks between the words of a text, as given to the voice (spelled out)."""
    words = list(_WORD.finditer(text))
    gaps = [text[a.end() : b.start()] for a, b in zip(words, words[1:])]
    kinds = [_strong(words[i].group(0), gap, words[i + 1].group(0)) for i, gap in enumerate(gaps)]
    strong = [i for i, kind in enumerate(kinds) if kind]
    for i, j in zip(strong, strong[1:]):
        if j - i <= ASIDE_WORDS and kinds[i] == kinds[j] == "dash":
            kinds[i] = kinds[j] = "aside"

    letters = [0]  # before each offset
    for c in text:
        letters.append(letters[-1] + c.isalnum())
    # For each gap: the next one with a strong break, and with a comma or a strong break.
    stop = part = len(gaps)
    next_stop, next_part = [0] * len(gaps), [0] * len(gaps)
    for i in range(len(gaps) - 1, -1, -1):
        next_stop[i], next_part[i] = stop, part
        if kinds[i]:
            stop = part = i
        elif _COMMA.search(gaps[i]):
            part = i

    found: list[Break] = []
    last = 0  # where the last pause was
    conjunction = _CONJUNCTION.get(lang)
    for i, gap in enumerate(gaps):
        word, following = words[i], words[i + 1]
        kind = kinds[i]
        if not kind:
            since = letters[word.end()] - letters[last]
            until = letters[words[next_stop[i]].end()] - letters[following.start()]
            if _COMMA.search(gap):
                long = since >= COMMA_SINCE and until >= COMMA_UNTIL and next_part[i] - i >= COMMA_WORDS
                kind = "comma" if long else "bare"
            elif (
                conjunction and conjunction.fullmatch(following.group(0)) and not gap.strip(" \"'()[]")
                and since >= CONJUNCTION_SINCE and until >= CONJUNCTION_UNTIL
            ):
                kind = "conjunction"
        if kind:
            seconds = STRONG.get(kind) or {"comma": COMMA, "conjunction": CONJUNCTION, "bare": BARE_COMMA}[kind]
            found.append(Break(word.span(), following.span(), kind, seconds))
            if kind != "bare":
                last = word.end()
    return found


def after(text: str) -> float:
    """Seconds of silence after a clip, by how its text ends."""
    end = text.rstrip(" \"')]}»”’“‘›")
    if end.endswith(("…", "...")):
        return ELLIPSIS
    for marks, seconds in (
        (".!?。！？؟", SENTENCE), (";；؛", SEMICOLON), ("—–-", DASH), (":：", COLON), (",，、،", COMMA),
    ):
        if end and end[-1] in marks:
            return seconds
    return HEADING


def _timed(found: list[Break], times) -> list[Place]:
    places = []
    for b in found:
        word, following = times.times(*b.word), times.times(*b.following)
        if word or following:
            places.append(Place(
                word[1] if word else following[0], following[1] if following else None,
                b.seconds, b.kind == "bare", b.kind in STRONG,
            ))
    return places


def _guessed(samples: np.ndarray, rate: int, text: str, found: list[Break]) -> list[Place]:
    """Without times: each strong break takes the longest silence near where its letters say it should be."""
    pauses, begin, end = silences(samples, rate, MATCH)
    total = sum(c.isalnum() for c in text)
    places, since = [], begin
    for b in found:
        if b.kind not in STRONG:
            continue
        expected = begin + (end - begin) * sum(c.isalnum() for c in text[: b.word[1]]) / total
        near = [p for p in pauses if p[0] > since and abs(p[0] - expected) <= NEAR]
        if near:
            since = max(near, key=lambda p: p[1] - p[0])[0]
            places.append(Place(since, None, b.seconds, strong=True))
    return places


# (from, to, samples of silence put there instead, fade before, fade after), in samples
Edit = tuple[int, int, int, int, int]


TimeMap = tuple[np.ndarray, np.ndarray]  # old and new times of a clip whose tempo was changed


def plan(
    x: np.ndarray, rate: int, places: list[Place] | tuple, stretched: TimeMap | None = None
) -> tuple[list[Edit], list[int | None]]:
    """The changes that set the pauses, and per place the sample where its pause is (None: none is set).

    The times of the places are those of the clip as it was spoken. If it has been stretched since, `stretched`
    maps them: where to look and what counts as a real silence is judged as spoken, or a stop consonant that
    got longer would pass for a pause.
    """
    h = rate // 100  # 10 ms
    spots: list[int | None] = [None] * len(places)
    if len(x) < h:
        return [], spots
    rms = np.sqrt(np.mean(np.square(x[: len(x) // h * h]).reshape(-1, h), axis=1))
    threshold = SILENT * float(rms.max())
    quiet = rms <= threshold
    loud = _loudness(x, rate)
    still = np.flatnonzero(quiet)
    for a, b in zip(still, still[1:]):
        if 1 < b - a <= BLIP * 100 + 1 and rms[a + 1 : b].max() <= FAINT * threshold:
            quiet[a + 1 : b] = True
    # Silences inside the clip, in frames.
    edges = np.flatnonzero(np.diff(quiet.astype(np.int8))) + 1
    runs = [(int(a), int(b)) for a, b in zip(edges, edges[1:]) if quiet[a]]
    run_ends = [b for _, b in runs]
    # Where each 10 ms starts and has its middle in the clip as spoken, in units of 10 ms.
    frames = np.arange(len(rms) + 1.0)
    at = frames if stretched is None else np.interp(frames / 100, stretched[1], stretched[0]) * 100
    mid = (at[:-1] + at[1:]) / 2
    fade = int(FADE * rate)
    edits: list[Edit] = []
    used: set[int] = set()
    done = 0  # frame: nothing before it is used again

    def resize(a: int, b: int, want: int) -> None:
        a, b = a * h, b * h
        if want > b - a:
            middle, ramp = (a + b) // 2, min(fade, (b - a) // 2)
            edits.append((middle, middle, want - (b - a), ramp, ramp))
        elif want < b - a:
            head = want // 2
            edits.append((a + head, b - (want - head), 0, min(fade, head), min(fade, want - head)))

    for n, place in enumerate(places):
        end = place.end * 100
        limit = None if place.limit is None else place.limit * 100

        def near(before: float, after: float) -> list[int]:
            low, high = end - before * 100, end + after * 100
            high = high if limit is None else min(high, limit)
            low, high = np.interp((low, high), at, frames)
            out = []
            i = bisect_right(run_ends, max(low, done))
            while i < len(runs) and runs[i][0] < high:
                if i not in used:
                    out.append(i)
                i += 1
            return out

        def take(i: int) -> None:
            nonlocal done
            a, b = runs[i]
            want = int(place.seconds * rate)
            resize(a, b, min(want, (b - a) * h) if place.at_most else want)
            spots[n] = (a + b) * h // 2
            used.add(i)
            done = b

        def spoken(i: int) -> float:
            return at[runs[i][1]] - at[runs[i][0]]

        real = [i for i in near(*SEARCH) if spoken(i) >= REAL * 100 - 1e-6]
        if real:
            take(max(real, key=spoken))
            continue
        # Frames whose middle is close to the end of the word.
        low = max(done, int(np.searchsorted(mid, end - CLOSE[0] * 100 - 1e-6)), 1)
        high = min(len(rms) - 1, int(np.searchsorted(mid, end + CLOSE[1] * 100 + 1e-6, "right")))
        if limit is not None:
            high = min(high, int(np.interp(limit, at, frames)))
        if high <= low:
            continue
        away = np.abs(mid[low:high] - end) / 100
        # A short silence is just a very low level.
        m = low + int(np.argmin(rms[low:high] / max(loud, 1e-9) + AWAY * away))
        if quiet[m]:
            i = bisect_right(run_ends, m)
            if i < len(runs) and runs[i][0] <= m and i not in used:
                take(i)
            continue
        if place.at_most or rms[m] > (LOUD_STRONG if place.strong else LOUD) * loud:
            continue
        ramp = fade if rms[m] <= LOUD * loud else int(FADE_LOUD * rate)
        # The fades are partly heard as silence: that much less is put in.
        zeros = int(place.seconds * rate) - int(2 * ramp * threshold / rms[m])
        middle = m * h + h // 2
        edits.append((middle, middle, max(0, zeros), ramp, ramp))
        done = m + 1
        spots[n] = middle
    for i, (a, b) in enumerate(runs):
        if i not in used and (b - a) > ELSEWHERE * 100:
            resize(a, b, int(ELSEWHERE * rate))
    return sorted(edits), spots


def set_pauses(
    samples: np.ndarray, rate: int, places: list[Place] | tuple = (), stretched: TimeMap | None = None
) -> np.ndarray:
    """Makes the silence at each place (in their order) as long as it says, whether the voice paused longer,
    shorter or not at all; silences elsewhere inside the clip are shortened to ELSEWHERE. Takes time linear in
    the length of the clip.
    """
    x = np.asarray(samples, dtype=np.float32).reshape(-1)
    edits, _ = plan(x, rate, places, stretched)
    if not edits:
        return x
    out, position, rising = [], 0, 0

    def piece(until: int, falling: int) -> None:
        y = x[position:until].copy()
        n = min(rising, len(y))
        y[:n] *= np.linspace(0, 1, n, dtype=np.float32)
        n = min(falling, len(y))
        y[len(y) - n :] *= np.linspace(1, 0, n, dtype=np.float32)
        out.append(y)

    for a, b, zeros, falling, following in edits:
        piece(a, falling)
        out.append(np.zeros(zeros, dtype=np.float32))
        position, rising = b, following
    piece(len(x), 0)
    return np.concatenate(out)


def apply(
    samples: np.ndarray, rate: int, text: str, lang: str, times, stretched: TimeMap | None = None
) -> np.ndarray:
    """The clip with the pauses of its text. `times` tells when words are spoken (an Alignment or Match, or
    None if nothing does), in the clip as spoken; `stretched` is the change of tempo since.
    """
    found = breaks(text, lang)
    places = _timed(found, times) if times is not None else []
    if found and not places:
        places, stretched = _guessed(samples, rate, text, found), None  # times of this very clip
    return set_pauses(samples, rate, places, stretched)
