import logging
import time
from types import SimpleNamespace

import numpy as np
import pytest

from tsundoku_voice import perform
from tsundoku_voice.align import Recording, align, head_of, viterbi

RATE = 24000
FRAME = 1920  # samples


@pytest.fixture(autouse=True)
def fresh():
    perform._reported.clear()


def offsets(prompt):
    """One token per word, with the space or mark before it."""
    ends = [i + 1 for i, c in enumerate(prompt) if c.isalnum() and not prompt[i + 1 : i + 2].isalnum()]
    return list(zip([0, *ends], ends))


def scores(path, tokens, sharp=20.0):
    x = np.zeros((len(path), tokens))
    x[np.arange(len(path)), path] = sharp
    return x


def chunk(prompt, path):
    return prompt, offsets(prompt), scores(path, len(offsets(prompt)))


def test_the_heads():
    assert head_of("fr", True)[:2] == (14, 10)
    assert head_of("de", False)[:2] == (3, 10) and head_of("en", False)[:2] == (2, 0)
    assert head_of("fr", False) is None


def test_the_path_goes_forward_only():
    path, score = viterbi(scores([0, 0, 1, 2, 0, 3, 3], 4))
    assert list(path[[0, 1, 2, 3, 5, 6]]) == [0, 0, 1, 2, 3, 3] and np.all(np.diff(path) >= 0) and -2 < score < 0


def test_chunks_follow_one_another():
    text = "Er kam. Sie ging."
    found = align([chunk("Er kam.", [0, 0, 1, 1, 1]), chunk("Sie ging.", [0, 1, 1])], text, -1.5)
    assert found.times(0, 2) == (0.0, 0.16) and found.times(3, 6) == (0.16, 0.4)
    assert found.times(8, 11) == (0.4, 0.48) and found.times(12, 16) == (0.48, 0.64)
    assert found.times(0, 6) == (0.0, 0.4) and found.times(6, 8) is None


def test_capitals_and_marks_of_the_prompt_do_not_matter():
    assert align([chunk("        Er kam.", [0, 1])], '"er kam",', -1.5).times(1, 3) == (0.0, 0.08)


@pytest.mark.parametrize("prompt", ["Er kommt.", "Er.", "Er kam an."])
def test_other_words_give_no_alignment(prompt):
    assert align([chunk(prompt, [0, 0, 0])], "Er kam.", -1.5) is None


def test_an_unlikely_path_gives_no_alignment():
    blurred = ("Er kam.", offsets("Er kam."), np.zeros((5, 2)))
    assert align([blurred], "Er kam.", -0.5) is None
    assert align([], "Er kam.", -1.5) is None


def test_the_path_takes_little_time():
    x = np.random.default_rng(0).normal(0, 5, (200, 110))
    began = time.perf_counter()
    viterbi(x)
    assert time.perf_counter() - began < 0.05


class Attention:
    """Stands in for the layer: its keys are one-hot, so a query asks for one token."""

    num_heads = num_kv_heads = 11
    dim_per_head = 8
    attn_dim = 11 * 8

    def __init__(self):
        self.hooks = []
        self.rope = lambda q, k, offset: (q, k)
        self._cache_backend = SimpleNamespace(rope_offset=lambda state, batch, device: 0)

    def register_forward_hook(self, hook):
        self.hooks.append(hook)
        return SimpleNamespace(remove=lambda: self.hooks.remove(hook))

    def get_state(self, state):
        return state

    def in_proj(self, query):
        return query

    def __call__(self, query, state):
        for hook in self.hooks:
            hook(self, (query, state), None)


class Model:
    def __init__(self):
        self.attention = Attention()
        layer = SimpleNamespace(self_attn=self.attention)
        encode = lambda text: SimpleNamespace(offsets=offsets(text))

        class Conditioner:
            tokenizer = SimpleNamespace(tokenizer=SimpleNamespace(encode=encode))

            def prepare(self, text):
                return text

        self.conditioner = Conditioner()
        self.flow_lm = SimpleNamespace(conditioner=self.conditioner, transformer=SimpleNamespace(layers=[layer]))

    def speak(self, prompt, path):
        """Like Pocket: the text, then a step per frame, and one more that ends the chunk without sound."""
        torch = pytest.importorskip("torch")
        self.conditioner.prepare(prompt)
        tokens, prompted = len(offsets(prompt)), 3  # steps of the voice before
        cache = torch.zeros(2, 1, prompted + tokens, 11, 8)
        for i in range(tokens):
            cache[0, 0, prompted + i, :, i] = 20
        state = {"offset": torch.tensor([prompted]), "cache": cache}
        self.attention(torch.zeros(1, tokens, 11 * 8 * 3), state)
        for token in [*path, path[-1]]:
            query = torch.zeros(1, 1, 11 * 8 * 3)
            query[0, 0, token] = 1  # of head 0
            self.attention(query, state)


HEAD = (0, 0, -1.5)


def test_a_generation_is_recorded_and_nothing_stays():
    model = Model()
    with Recording(model, HEAD) as heard:
        model.speak("Er kam.", [0, 0, 1])
        model.speak("Sie ging.", [0, 1])
    assert model.attention.hooks == [] and "prepare" not in vars(model.conditioner)
    found = heard.align("Er kam. Sie ging.", 5 * FRAME, RATE)
    assert found.times(3, 6) == (0.16, 0.24) and found.times(12, 16) == (0.32, 0.4)
    assert heard.chunks == []
    # The next generation starts anew.
    with Recording(model, HEAD) as again:
        model.speak("Ja.", [0, 0])
    assert again.align("Ja.", 2 * FRAME, RATE).times(0, 2) == (0.0, 0.16)


def test_a_clip_of_another_length_gives_no_alignment():
    model = Model()
    with Recording(model, HEAD) as heard:
        model.speak("Er kam.", [0, 1])
    assert heard.align("Er kam.", 7 * FRAME, RATE) is None


def test_hooks_are_removed_when_generating_fails():
    model = Model()
    with pytest.raises(RuntimeError), Recording(model, HEAD):
        raise RuntimeError
    assert model.attention.hooks == [] and "prepare" not in vars(model.conditioner)


def test_a_failure_is_reported_once_without_text_and_does_not_disturb(caplog):
    caplog.set_level(logging.DEBUG)
    for model, layer in ((Model(), 0), (Model(), 0), (SimpleNamespace(), 0)):
        with Recording(model, (layer, 0, -1.5)) as heard:
            if hasattr(model, "speak"):
                model.attention.rope = None  # fails in the hook
                model.speak("Geheim.", [0])
        assert heard.align("Geheim.", FRAME, RATE) is None
    assert caplog.text.count("(TypeError)") == 1 and caplog.text.count("(AttributeError)") == 1
    assert "Geheim" not in caplog.text
