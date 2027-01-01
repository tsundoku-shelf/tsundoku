"""Pocket TTS by Kyutai, on the CPU."""

import logging
import threading
from collections import OrderedDict
from importlib.metadata import version

import numpy as np

from ..align import Recording, head_of
from ..config import Config
from ..listen import FAST_REPO, FAST_REVISION, Recogniser
from ..perform import Names, perform
from ..spell import spell
from . import Cancelled, Voice

log = logging.getLogger(__name__)

MAX_LOADED = 2  # language models kept in memory; each takes more than a gigabyte

RECIPE = 5  # raised when the same text sounds different: part of the model name
# Pocket splits longer text into parts that are spoken independently, which breaks the melody. Its default of
# 50 tokens is about 140 German characters; 110 still loses no words.
MAX_TOKENS = 110

# Language code -> names of the small and the large model in pocket_tts/config.
MODELS = {
    "de": ("german", "german_24l"),
    "en": ("english", "english_2026-09_24l"),
    "fr": ("french", "french_24l"),
    "es": ("spanish", "spanish_24l"),
    "it": ("italian", "italian_24l"),
    "pt": ("portuguese", "portuguese_24l"),
    "nl": ("dutch", "dutch_24l"),
}

# The catalogue voices of each language, the default one first.
VOICES = {
    "de": ["juergen", "vera"],
    "en": [
        "alba", "anna", "azelma", "bill_boerst", "caro_davy", "charles", "cosette", "eponine", "eve", "fantine",
        "george", "jane", "javert", "jean", "marius", "mary", "michael", "paul", "peter_yearsley", "stuart_bell", "vera",
    ],
    "fr": ["estelle"],
    "es": ["lola"],
    "it": ["giovanni"],
    "pt": ["rafael"],
    "nl": ["daan"],
}

NAMES = {"juergen": "Jürgen", "eponine": "Éponine"}


class PocketEngine:
    name = "pocket"

    def __init__(self, cfg: Config):
        self.large = cfg.pocket_size == "large"
        self.preload = [lang for lang in cfg.preload if lang in MODELS]
        plain = "" if cfg.acting else "-plain"
        self.model = f"pocket-tts-{version('pocket-tts')}-{cfg.pocket_size}-r{RECIPE}{plain}"
        self.recogniser = Recogniser() if cfg.acting else None  # for careful clips
        # For others whose words the model gives no times for.
        self.fast = Recogniser(FAST_REPO, FAST_REVISION, beam=1) if cfg.acting else None
        self.names = Names()
        # Language -> (model, {voice -> state}), the least recently used first.
        self.loaded: OrderedDict = OrderedDict()

    def voices(self) -> list[Voice]:
        langs: dict[str, list[str]] = {}
        for lang, ids in VOICES.items():
            for voice in ids:
                langs.setdefault(voice, []).append(lang)
        ordered = dict.fromkeys(v for ids in VOICES.values() for v in ids)
        return [Voice(v, NAMES.get(v, v.replace("_", " ").title()), tuple(langs[v])) for v in ordered]

    def prepare(self) -> None:
        for lang in self.preload[:MAX_LOADED]:
            model, states = self._load(lang)
            self._state(model, states, VOICES[lang][0])
        # Without a language to preload any may come.
        deaf = any(not head_of(lang, self.large) for lang in self.preload or MODELS)
        for ears in (self.fast if deaf else None, self.recogniser):
            if ears:
                try:
                    ears.load()
                except Exception as e:  # one works without the other; tried again later
                    log.warning("loading %s failed (%s)", ears.repo, type(e).__name__)

    def _load(self, lang: str):
        if lang in self.loaded:
            self.loaded.move_to_end(lang)
            return self.loaded[lang]
        from pocket_tts import TTSModel

        while len(self.loaded) >= MAX_LOADED:
            self.loaded.popitem(last=False)
        name = MODELS[lang][self.large]
        log.info("loading model %s", name)
        # Falls back to the ungated weights without voice cloning.
        self.loaded[lang] = (TTSModel.load_model(language=name), {})
        return self.loaded[lang]

    def _state(self, model, states, voice: str):
        if voice not in states:
            states[voice] = model.get_state_for_audio_prompt(voice)
        return states[voice]

    def synthesize(
        self, text: str, voice: str, lang: str, stop: threading.Event, careful: bool = False
    ) -> tuple[np.ndarray, int]:
        model, states = self._load(lang)
        state = self._state(model, states, voice)
        spelled = spell(text, lang)

        def read() -> np.ndarray:
            chunks = list(model.generate_audio_stream(state, spelled, max_tokens=MAX_TOKENS, stop=stop))
            if stop.is_set():
                raise Cancelled()
            return np.concatenate([c.numpy() for c in chunks])

        if not self.recogniser:
            return read(), model.sample_rate
        rate = model.sample_rate
        head = head_of(lang, self.large)

        def generate() -> tuple:
            """A clip and, where the model can tell, the times of its words."""
            if not head:
                return read(), None
            with Recording(model, head) as heard:
                clip = read()
            return clip, heard.align(spelled, len(clip), rate)

        clip = perform(generate, rate, spelled, lang, careful, stop, self.recogniser, self.fast, self.names)
        return clip, rate
