"""Speech recognition (faster-whisper) to check what a clip says and to find when."""

import difflib
import logging
import math
import re
import time
from dataclasses import dataclass

import numpy as np

from .spell import spell

log = logging.getLogger(__name__)

REPO = "Systran/faster-whisper-small"
REVISION = "536b0662742c02347bc0e980a01041f333bce120"
# For clips somebody waits for: several times faster and good enough for the times of words.
FAST_REPO = "Systran/faster-whisper-base"
FAST_REVISION = "ebe41f70d5b6dfa9166e2c581c45c9c0cfc57b66"
RATE = 16000  # what Whisper takes
RELOAD_AFTER = 600  # seconds before loading is tried again
ENOUGH = 0.6  # of a quote's letters have to be heard to restyle it
EXTRA = 4  # letters heard in one place that are not in the text: something was added


@dataclass(frozen=True)
class Word:
    text: str
    start: float  # seconds
    end: float


@dataclass(frozen=True)
class Match:
    """How what was heard fits the text."""

    wrong: frozenset[tuple[int, str]]  # words of the text not heard as written: (offset, word)
    words: list[Word]
    # Per letter of the text: its offset, the heard word it was aligned with (or None), whether it matches.
    letters: list[tuple[int, int | None, bool]]

    def times(self, start: int, end: int) -> tuple[float, float] | None:
        """When the part of the text between two offsets is spoken, or None if too little of it was heard."""
        inside: dict[int, int] = {}
        outside: dict[int, int] = {}
        total = matched = 0
        for offset, word, same in self.letters:
            within = start <= offset < end
            total += within
            matched += within and same
            if word is not None:
                count = inside if within else outside
                count[word] = count.get(word, 0) + 1
        mine = [w for w, n in inside.items() if n > outside.get(w, 0)]
        if not total or matched < ENOUGH * total or not mine:
            return None
        return self.words[min(mine)].start, self.words[max(mine)].end


ENDING = 5  # letters of a capitalised word from which a missing last one is forgiven: "Henrike" heard as "Henrik"


def _letters(text: str) -> list[tuple[int, str]]:
    """(offset, letter) of every letter and digit, without case; "ß" is "ss". A letter repeated counts once,
    since the recogniser hardly tells "bellte" from "belte"; digits are all kept.
    """
    out: list[tuple[int, str]] = []
    for i, c in enumerate(text):
        for f in c.casefold():
            if f.isalnum() and (f.isdigit() or not out or out[-1][1] != f):
                out.append((i, f))
    return out


def _heard(words: list[Word], lang: str) -> list[tuple[str, int]]:
    """(letter, word) of what was heard, with numbers written out like in the text."""
    raw, owner = "", []
    for i, word in enumerate(words):
        piece = (" " if raw else "") + word.text.strip()
        raw += piece
        owner += [i] * len(piece)
    spelled = spell(raw, lang)
    if spelled != raw:
        moved = []
        for _, i1, i2, j1, j2 in difflib.SequenceMatcher(None, raw, spelled, autojunk=False).get_opcodes():
            for k in range(j2 - j1):
                at = i1 + k * (i2 - i1) // (j2 - j1) if i2 > i1 else max(i1 - 1, 0)
                moved.append(owner[at])
        owner = moved
    return [(letter, owner[i]) for i, letter in _letters(spelled)]


def compare(expected: str, heard: list[Word], lang: str) -> Match:
    """Aligns the letters of the text, as given to the voice (spelled out), with the heard words."""
    text, sound = _letters(expected), _heard(heard, lang)
    word: list[int | None] = [None] * len(text)
    same = [False] * len(text)
    extra = []
    missing = set()  # offsets of letters that were not heard at all, with nothing else in their place
    matcher = difflib.SequenceMatcher(None, [c for _, c in text], [c for c, _ in sound], autojunk=False)
    for tag, i1, i2, j1, j2 in matcher.get_opcodes():
        if tag == "insert":
            if j2 - j1 >= EXTRA and text:
                extra.append(text[max(i1 - 1, 0)][0])
            continue
        if tag == "delete":
            missing.update(offset for offset, _ in text[i1:i2])
            continue
        for i in range(i1, i2):
            word[i] = sound[j1 + (i - i1) * (j2 - j1) // (i2 - i1)][1]
            same[i] = tag == "equal"
    bad = {offset for (offset, _), ok in zip(text, same) if not ok} | set(extra)
    wrong = set()
    for m in re.finditer(r"[^\W_]+", expected):
        off = [i for i in range(*m.span()) if i in bad]
        name = m.group(0)[0].isupper() and len(m.group(0)) >= ENDING
        if off and not (name and off == [m.end() - 1] and off[0] in missing and off[0] not in extra):
            wrong.add((m.start(), m.group(0)))
    return Match(frozenset(wrong), heard, [(offset, w, ok) for (offset, _), w, ok in zip(text, word, same)])


class Recogniser:
    """Whisper on the CPU. Used by the one generating thread only."""

    def __init__(self, repo: str = REPO, revision: str = REVISION, beam: int = 3):
        self.repo, self.revision, self.beam = repo, revision, beam
        self.model = None
        self.failed: tuple[float, Exception] | None = None

    def load(self):
        if self.model is None:
            if self.failed and time.monotonic() - self.failed[0] < RELOAD_AFTER:
                raise self.failed[1].with_traceback(None)
            try:
                self.model = self._load()
            except Exception as e:
                self.failed = (time.monotonic(), e)
                raise
        return self.model

    def _load(self):
        from faster_whisper import WhisperModel
        from huggingface_hub import snapshot_download

        log.info("loading %s", self.repo)
        try:
            path = snapshot_download(self.repo, revision=self.revision, local_files_only=True)
        except Exception:
            path = snapshot_download(self.repo, revision=self.revision)
        return WhisperModel(path, device="cpu", compute_type="int8")

    def words(self, samples: np.ndarray, rate: int, lang: str) -> list[Word]:
        from scipy.signal import resample_poly

        model = self.load()
        # Arrays only: faster-whisper's decoding of files does not work with this version of PyAV.
        common = math.gcd(RATE, rate)
        audio = resample_poly(samples, RATE // common, rate // common).astype(np.float32)
        segments, _ = model.transcribe(audio, language=lang, beam_size=self.beam, word_timestamps=True)
        return [Word(w.word.strip(), w.start, w.end) for s in segments for w in s.words or ()]
