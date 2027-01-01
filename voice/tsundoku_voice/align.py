"""When each word of a clip is spoken, read from the model while it speaks.

One attention head of Pocket TTS follows the text, within about 0.1 s where a word ends (it may move on to the
next word up to 0.4 s early, while still silent). Its scores over the text tokens are recorded for every 80 ms
frame, and the most likely way through the text that never goes back gives the words their times.

Pocket speaks a long text in chunks, one after the other, each prepared once and generated in a thread of its own.
"""

import re

import numpy as np

from .perform import _report

FRAMES = 12.5  # per second
# (layer, head) that follows the text, and the mean path score below which it evidently did not.
LARGE = (14, 10, -1.5)  # the large models of all languages
SMALL = {"de": (3, 10, -1.5), "en": (2, 0, -2.0)}  # small models of other languages have no such head
STEP = (0.0, 0.0, 1.0, 2.0)  # cost of moving on 0 to 3 tokens from one frame to the next
FLOOR = -8.0  # of a log probability: one stray frame says nothing
_WORD = re.compile(r"[^\W_]+")


def head_of(lang: str, large: bool) -> tuple[int, int, float] | None:
    return LARGE if large else SMALL.get(lang)


def viterbi(scores: np.ndarray) -> tuple[np.ndarray, float]:
    """The token of every frame on the best monotone path through frames x tokens, and its mean score."""
    x = scores - scores.max(-1, keepdims=True)
    x = np.maximum(x - np.log(np.exp(x).sum(-1, keepdims=True)), FLOOR)
    frames, tokens = x.shape
    best = np.full(tokens, -np.inf)
    best[:3] = x[0, :3]
    back = np.zeros((frames, tokens), np.int8)
    from_ = np.full((len(STEP), tokens), -np.inf)
    for t in range(1, frames):
        for step, cost in enumerate(STEP):
            from_[step, step:] = best[: max(0, tokens - step)] - cost
        back[t] = from_.argmax(0)
        best = from_.max(0) + x[t]
    k = tokens - 1 - int(np.argmax(best[::-1][:3]))
    score = float(best[k]) / frames
    path = np.empty(frames, int)
    for t in range(frames - 1, -1, -1):
        path[t] = k
        k -= back[t, k]
    return path, score


class Alignment:
    """The words of a text with their times."""

    def __init__(self, words: list[tuple[int, int, float, float]]):
        self.words = words  # (offset, end offset, start and end in seconds)

    def times(self, start: int, end: int) -> tuple[float, float] | None:
        """When the part of the text between two offsets is spoken."""
        inside = [w for w in self.words if w[0] < end and w[1] > start]
        return (inside[0][2], inside[-1][3]) if inside else None


def align(
    chunks: list[tuple[str, list[tuple[int, int]], np.ndarray]], text: str, min_score: float
) -> Alignment | None:
    """`chunks`: per chunk the prompt as the model got it, the offsets of its tokens and the scores (frames x
    tokens). None unless the prompts have exactly the words of `text` and the path through every one is likely.
    """
    ours = list(_WORD.finditer(text))
    words: list[tuple[int, int, float, float]] = []
    before = 0  # frames
    for prompt, offsets, scores in chunks:
        theirs = list(_WORD.finditer(prompt))
        mine = ours[len(words) : len(words) + len(theirs)]
        if [w.group(0).casefold() for w in theirs] != [w.group(0).casefold() for w in mine]:
            return None
        if not len(scores) or scores.shape[1] != len(offsets):
            return None
        path, score = viterbi(np.asarray(scores, dtype=np.float64))
        if not score >= min_score:
            return None
        starts = np.array([a for a, _ in offsets])
        ends = np.array([b for _, b in offsets])
        for word, own in zip(theirs, mine):
            tokens = np.flatnonzero((starts < word.end()) & (ends > word.start()))
            if not len(tokens):
                return None
            # The path never goes back, so it can be searched.
            first = int(np.searchsorted(path, tokens[0], "left"))
            last = int(np.searchsorted(path, tokens[-1], "right"))
            words.append((*own.span(), (before + first) / FRAMES, (before + max(first, last)) / FRAMES))
        before += len(scores)
    return Alignment(words) if words and len(words) == len(ours) else None


class Recording:
    """Listens to one generation of `model`: `with Recording(model, head) as heard: ...`, then `heard.align()`.

    The hook and the wrapper of the tokenizing are there only inside the `with`. Nothing that fails here disturbs
    the generation; there is no alignment then.
    """

    def __init__(self, model, head: tuple[int, int, float]):
        self.model = model
        self.layer, self.head, self.min_score = head
        self.chunks: list[dict] = []
        self.failed: Exception | None = None
        self.hook = self.conditioner = None

    def __enter__(self):
        try:
            flow = self.model.flow_lm
            conditioner = flow.conditioner
            tokenizer = conditioner.tokenizer.tokenizer  # a JsonTokenizer: it tells the offsets
            prepare = conditioner.prepare

            def recording(text):
                tokens = prepare(text)
                try:
                    offsets = tokenizer.encode(text).offsets
                    self.chunks.append({"text": text, "offsets": offsets, "span": None, "scores": []})
                except Exception as e:
                    self.failed = e
                return tokens

            self.hook = flow.transformer.layers[self.layer].self_attn.register_forward_hook(self._listen)
            conditioner.prepare = recording
            self.conditioner = conditioner
        except Exception as e:
            self.failed = e
        return self

    def __exit__(self, *exc):
        if self.hook:
            self.hook.remove()
        if self.conditioner is not None:
            del self.conditioner.prepare  # the method of the class again
        self.hook = self.conditioner = None

    def _listen(self, module, args, output) -> None:
        if self.failed or not self.chunks:
            return
        try:
            query, state = args[0], module.get_state(args[1])
            batch, length, _ = query.shape
            chunk = self.chunks[-1]
            offset = int(state["offset"].view(-1)[0])
            if chunk["span"] is None:  # the first step after preparing: the text
                chunk["span"] = (offset, offset + length)
                return
            d = module.dim_per_head
            projected = module.in_proj(query)
            q = projected[..., : module.attn_dim].view(batch, length, module.num_heads, d)
            kv = projected[..., module.attn_dim :].view(batch, length, 2, module.num_kv_heads, d)
            rope_offset = module._cache_backend.rope_offset(state, batch, q.device)
            q, _ = module.rope(q, kv[:, :, 0], offset=rope_offset)
            start, end = chunk["span"]
            keys = state["cache"][0, 0, start:end, self.head // (module.num_heads // module.num_kv_heads)]
            chunk["scores"].append((keys @ q[0, 0, self.head] / d**0.5).float().cpu().numpy())
        except Exception as e:
            self.failed = e

    def align(self, text: str, samples: int, rate: int) -> Alignment | None:
        """The times of the words of `text`, spoken in a clip of so many samples."""
        try:
            if self.failed:
                raise self.failed
            frames = round(samples * FRAMES / rate)
            # The step that ends a chunk makes no sound.
            extra = sum(len(c["scores"]) for c in self.chunks) - frames
            if not 0 <= extra <= len(self.chunks):
                return None
            chunks = []
            for i, chunk in enumerate(self.chunks):
                scores = chunk["scores"][: len(chunk["scores"]) - (i < extra)]
                chunks.append((chunk["text"], chunk["offsets"], np.stack(scores)))
            return align(chunks, text, self.min_score)
        except Exception as e:
            _report("reading the times of words from the model", e)
            return None
        finally:
            self.chunks = []
