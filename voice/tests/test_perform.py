import logging
import threading

import numpy as np
import pytest

from tsundoku_voice import perform as module
from tsundoku_voice.engines import Cancelled
from tsundoku_voice.listen import Recogniser, Word
from tsundoku_voice.perform import Names, perform

pytest.importorskip("num2words")

RATE = 1000
TEXT = "Der geheime Satz aus dem Buch."
QUOTE = '"Der geheime Satz", flüsterte er.'


@pytest.fixture(autouse=True)
def fresh():
    module._reported.clear()


class Ears:
    """Hears the given texts one after the other."""

    def __init__(self, *texts):
        self.texts = list(texts)
        self.calls = 0

    def words(self, samples, rate, lang):
        text = self.texts[self.calls]
        self.calls += 1
        if isinstance(text, Exception):
            raise text
        return [Word(w, i * 0.5, i * 0.5 + 0.4) for i, w in enumerate(text.split())]


class Voice:
    """Makes clips; `aligned` are the times of their words, one per clip, if the voice can tell."""

    def __init__(self, *aligned):
        self.aligned = aligned
        self.made = 0

    def __call__(self):
        self.made += 1
        times = self.aligned[self.made - 1] if self.aligned else None
        return np.full(3 * RATE, self.made / 10, dtype=np.float32), times


def run(ears, text=TEXT, careful=True, stop=None, names=None, lang="de", fast=None):
    voice = Voice()
    stop = stop or threading.Event()
    clip = perform(voice, RATE, text, lang, careful, stop, ears, fast or ears, names or Names())
    return voice.made, round(float(clip[0]), 1)


def test_nothing_is_recognised_without_need():
    ears = Ears()
    assert run(ears, "Wirklich?", careful=False) == (1, 0.1) and ears.calls == 0


@pytest.mark.parametrize("text", [TEXT, QUOTE, "Ja, und?"])
def test_careful_clips_and_live_clips_have_their_own_recogniser(text, monkeypatch):
    monkeypatch.setattr(module, "act", lambda clip, rate, parts: clip)
    for careful in (True, False):
        small, base = Ears(text), Ears(text)
        run(small, text, careful, fast=base)
        assert (small.calls, base.calls) == ((1, 0) if careful else (0, 1))


def test_live_statements_are_lowered_at_the_recognised_words(monkeypatch):
    seen = lowered(monkeypatch)
    run(Ears(), "Er kam. Ja.", careful=False, fast=Ears("Er kam. Ja."))
    assert seen == [(0.5, 0.9), (1.0, 1.4)]


def test_a_good_clip_is_enough():
    assert run(Ears(TEXT)) == (1, 0.1)


def test_a_garbled_clip_is_made_again():
    assert run(Ears("Der geheime Salat aus dem Buch.", TEXT)) == (2, 0.2)


def test_the_same_wrong_words_again_end_the_tries():
    name = "Der geheime Satz aus dem Bach."
    assert run(Ears(name, name)) == (2, 0.1)


def test_the_best_of_three_is_kept():
    ears = Ears("Der Salat aus Buch.", "Der geheime Satz aus im Buch.", "Der gemeine Satz aus dem Loch.")
    assert run(ears) == (3, 0.2)


def test_live_requests_are_not_tried_again(monkeypatch):
    monkeypatch.setattr(module, "act", lambda clip, rate, parts: clip)
    ears = Ears("Unsinn.")
    assert run(ears, QUOTE, careful=False) == (1, 0.1) and ears.calls == 1


def test_the_quote_is_restyled(monkeypatch):
    seen = []
    monkeypatch.setattr(module, "act", lambda clip, rate, parts: seen.extend(parts) or clip)
    run(Ears("Der geheime Satz, flüsterte er."), QUOTE)
    assert seen == [(0.0, 1.4, "whisper")]


@pytest.mark.parametrize("careful", [True, False])
def test_a_failing_recogniser_is_passed_over_and_reported_once(careful, caplog):
    caplog.set_level(logging.DEBUG)
    for _ in range(2):
        assert run(Ears(RuntimeError(QUOTE)), QUOTE, careful) == (1, 0.1)
    assert caplog.text.count("RuntimeError") == 1 and "geheime" not in caplog.text


def test_a_failure_in_a_later_try_keeps_the_earlier_clip():
    assert run(Ears("Unsinn.", OSError())) == (2, 0.1)


def test_nothing_of_the_text_is_logged(caplog, monkeypatch):
    def broken(*args):
        raise ValueError(QUOTE)

    monkeypatch.setattr(module, "act", broken)
    caplog.set_level(logging.DEBUG)
    assert run(Ears("Der geheime Satz, flüsterte er."), QUOTE) == (1, 0.1)
    assert "ValueError" in caplog.text and "geheime" not in caplog.text


def test_stop_ends_between_the_steps():
    stop = threading.Event()

    class Leaving(Ears):
        def words(self, *args):
            stop.set()
            return super().words(*args)

    with pytest.raises(Cancelled):
        run(Leaving("Unsinn."), stop=stop)


def test_a_recogniser_that_does_not_load_is_not_tried_again_at_once(monkeypatch):
    tried = []

    def fail(self):
        tried.append(1)
        raise OSError("no network")

    monkeypatch.setattr(Recogniser, "_load", fail)
    ears = Recogniser()
    for _ in range(2):
        with pytest.raises(OSError):
            ears.load()
    assert len(tried) == 1


NAMED = "Dann rannte Xaver los."
MISHEARD = "Dann rannte Zafer los."


def test_a_name_heard_wrong_twice_is_remembered():
    names = Names()
    assert run(Ears(MISHEARD, MISHEARD), NAMED, names=names) == (2, 0.1)
    # The next clip with it needs no second try; another language does.
    assert run(Ears(MISHEARD), NAMED, names=names) == (1, 0.1)
    assert run(Ears(MISHEARD, NAMED), NAMED, names=names, lang="en") == (2, 0.2)


def test_a_name_is_enough_when_it_is_all_that_stays_wrong():
    # Different other words around it: only the name is wrong both times, and it no longer counts.
    ears = Ears("Dann hannte Zafer los.", "Dann rannte Safer los.")
    assert run(ears, NAMED) == (2, 0.2)


def test_lower_case_words_are_never_remembered():
    names = Names()
    assert run(Ears("Dann hannte Xaver los.", "Dann hannte Xaver los."), NAMED, names=names) == (2, 0.1)
    assert not names.known
    assert run(Ears("Dann hannte Xaver los.", NAMED), NAMED, names=names) == (2, 0.2)


def test_names_are_bounded_and_the_least_used_goes():
    names = Names(2)
    names.add("de", "Anna")
    names.add("de", "Bert")
    assert names.without("de", frozenset({(0, "Anna")})) == frozenset()
    names.add("de", "Cleo")
    names.add("de", "dora")
    assert list(names.known) == [("de", "Anna"), ("de", "Cleo")]


def lowered(monkeypatch):
    """The (start, end) that are lowered, and what else happens to the clip, in order."""
    seen = []
    monkeypatch.setattr(module, "lower_end", lambda clip, rate, *at: seen.append(at[:2]) or clip)
    monkeypatch.setattr(module, "act", lambda clip, rate, parts: seen.append("act") or clip)
    return seen


def test_statements_are_lowered_at_the_recognised_words(monkeypatch):
    seen = lowered(monkeypatch)
    text = "Er kam. Kommst du? Ja."
    run(Ears(text), text)
    assert seen == [(0.5, 0.9), (2.0, 2.4)]


def test_whispered_and_shouted_ends_keep_their_melody(monkeypatch):
    seen = lowered(monkeypatch)
    for tag, times in (("flüsterte er", []), ("rief er", []), ("sagte er leise", [(1.0, 1.4)])):
        text = f'"Ich gehe jetzt.", {tag}?'
        run(Ears(text), text)
        assert seen == [*times, "act"]
        seen.clear()


def test_without_recognition_the_pauses_tell_where_sentences_end(monkeypatch):
    seen = lowered(monkeypatch)
    sound, pause = np.full(RATE, 0.5, np.float32), np.zeros(RATE // 2, np.float32)
    clip = np.concatenate([sound, pause, sound, pause, sound, pause])
    ears = Ears(*[OSError()] * 2)
    text = "Er kam an. Sie ging weg. Dann war es still."
    perform(lambda: (clip, None), RATE, text, "de", False, threading.Event(), ears, ears, Names())
    assert np.ravel(seen) == pytest.approx([0.55, 1.0, 2.05, 2.5, 3.55, 4.0])
    # No pause near the expected place: the sentence is left alone. A question at the end too.
    seen.clear()
    clip = np.concatenate([sound, sound, sound])
    perform(lambda: (clip, None), RATE, "Er kam an. Wirklich?", "de", False, threading.Event(), ears, ears, Names())
    assert seen == []


def test_a_failing_lowering_is_passed_over(monkeypatch, caplog):
    def broken(*args):
        raise ValueError(TEXT)

    monkeypatch.setattr(module, "lower_end", broken)
    assert run(Ears(TEXT)) == (1, 0.1)
    assert "ValueError" in caplog.text and "geheime" not in caplog.text


def test_stop_ends_between_two_sentences(monkeypatch):
    stop, seen = threading.Event(), []
    monkeypatch.setattr(module, "lower_end", lambda clip, *at: stop.set() or seen.append(at) or clip)
    with pytest.raises(Cancelled):
        run(Ears("Er kam. Er ging."), "Er kam. Er ging.", stop=stop)
    assert len(seen) == 1


def test_clauses_are_lowered_less_and_after_the_statements(monkeypatch):
    seen = []
    monkeypatch.setattr(module, "lower_end", lambda clip, rate, *at: seen.append(at) or clip)
    text = "Er kam, sah und ging."
    run(Ears(text), text)
    assert seen == [
        (2.0, 2.4, -4.0, -1.5, True),
        (0.5, 0.9, -1.5, 0.0, True),
        (1.0, 1.4, -1.5, 0.0, False),
    ]


def test_without_recognition_commas_take_the_pauses_left_over(monkeypatch):
    seen = lowered(monkeypatch)
    sound, pause = np.full(RATE, 0.5, np.float32), np.zeros(RATE * 3 // 10, np.float32)
    long = np.zeros(RATE // 2, np.float32)
    clip = np.concatenate([sound, pause, sound, long, sound])
    ears = Ears(*[OSError()] * 2)
    for text, ends in (
        ("Er kam an, sah. Dann ging er.", [2.3, 3.8, 1.0]),
        # No pause left for the comma, and none to go by for the conjunction.
        ("Er kam an und sah. Dann, ja, ging er.", [2.3, 3.8]),
    ):
        perform(lambda: (clip, None), RATE, text, "de", False, threading.Event(), ears, ears, Names())
        assert [end for _, end in seen] == pytest.approx(ends)
        seen.clear()


class Times:
    """An alignment that has every word from `at` on."""

    def __init__(self, at):
        self.at = at

    def times(self, start, end):
        return self.at, self.at + 0.25


TOLD = '"Der geheime Satz", flüsterte er. Er kam. Dann ging er.'


def test_live_clips_with_times_of_the_model_need_no_recogniser(monkeypatch):
    seen = lowered(monkeypatch)
    paused = []
    monkeypatch.setattr(module, "apply", lambda clip, rate, text, lang, times, stretched: paused.append(times) or clip)
    ears, times = Ears(), Times(1.0)
    voice = Voice(times)
    perform(voice, RATE, TOLD, "de", False, threading.Event(), ears, ears, Names())
    assert ears.calls == 0 and voice.made == 1 and paused == [times]
    assert seen == [(1.0, 1.25)] * (len(seen) - 1) + ["act"] and len(seen) > 1


def test_careful_clips_are_still_checked_and_keep_the_times_of_the_chosen_try(monkeypatch):
    paused = []
    monkeypatch.setattr(module, "apply", lambda clip, rate, text, lang, times, stretched: paused.append(times) or clip)
    ears = Ears("Der Salat aus Buch.", "Der geheime Satz aus im Buch.", "Der gemeine Satz aus dem Loch.")
    times = [Times(0.1), Times(0.2), Times(0.3)]
    voice = Voice(*times)
    clip = perform(voice, RATE, TEXT, "de", True, threading.Event(), ears, ears, Names())
    assert ears.calls == 3 and round(float(clip[0]), 1) == 0.2 and paused == [times[1]]


def test_without_times_of_the_model_those_of_the_recogniser_set_the_pauses(monkeypatch):
    paused = []
    monkeypatch.setattr(module, "apply", lambda clip, rate, text, lang, times, stretched: paused.append(times) or clip)
    run(Ears("Er kam. Ja."), "Er kam. Ja.", careful=False)
    run(Ears(), "Wirklich?", careful=False)
    assert isinstance(paused[0], module.Match) and paused[1] is None


def test_a_failing_pause_setting_is_passed_over(monkeypatch, caplog):
    def broken(*args):
        raise ValueError(TEXT)

    monkeypatch.setattr(module, "apply", broken)
    assert run(Ears(TEXT)) == (1, 0.1)
    assert "setting the pauses failed (ValueError)" in caplog.text and "geheime" not in caplog.text


def test_a_time_of_the_model_that_runs_into_a_pause_ends_with_the_sound(monkeypatch):
    seen = lowered(monkeypatch)
    sound, pause = np.full(RATE, 0.5, np.float32), np.zeros(RATE // 2, np.float32)
    clip = np.concatenate([sound, pause, sound, pause])

    class Late:
        def times(self, start, end):
            return (0.5, 1.4) if start < 5 else (1.6, 2.9)

    ears = Ears()
    perform(lambda: (clip, Late()), RATE, "Er kam. Er ging.", "de", False, threading.Event(), ears, ears, Names())
    assert np.ravel(seen) == pytest.approx([0.5, 1.0, 1.6, 2.5])


def test_the_tempo_is_calmed_before_the_pauses_which_are_told_how(monkeypatch):
    seen = []
    stretched = (np.array([0.0, 3.0]), np.array([0.0, 3.6]))
    monkeypatch.setattr(module, "calm", lambda clip, *args: (seen.append("calm") or clip, stretched))
    monkeypatch.setattr(module, "apply", lambda clip, rate, text, lang, times, how: seen.append(how) or clip)
    run(Ears(TEXT))
    assert seen == ["calm", stretched]


def test_a_failing_tempo_is_passed_over(monkeypatch, caplog):
    def broken(*args):
        raise ValueError(TEXT)

    monkeypatch.setattr(module, "calm", broken)
    assert run(Ears(TEXT)) == (1, 0.1)
    assert "calming the tempo failed (ValueError)" in caplog.text and "geheime" not in caplog.text
