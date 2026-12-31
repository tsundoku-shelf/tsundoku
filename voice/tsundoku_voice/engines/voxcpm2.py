"""VoxCPM2 by OpenBMB, for NVIDIA GPUs (it also runs on a CPU, very slowly).

A voice described in words sounds different in every call. So each narrator is made once: a reference
clip is generated from its description with a fixed seed, kept with its transcript in the data
volume, and every sentence is spoken with that clip as the reference.
"""

import hashlib
import logging
import os
import threading
from pathlib import Path

import numpy as np
import soundfile as sf

from ..config import Config
from ..text import without_brackets
from . import Cancelled, Voice

log = logging.getLogger(__name__)

REPO = "openbmb/VoxCPM2"
REVISION = "7936080b41163874f38610f46f438e2c0757f9fd"
SEED = 1
CFG_VALUE = 2.0
STEPS = 10
RECIPE = 2  # raised when the same text sounds different: part of the model name

LANGS = (
    "de", "en", "ar", "da", "el", "es", "fi", "fr", "he", "hi", "id", "it", "ja", "km", "ko", "lo", "ms", "my",
    "nl", "no", "pl", "pt", "ru", "sv", "sw", "th", "tl", "tr", "vi", "zh",
)

TRANSCRIPT = "Es war ein stiller Abend, und niemand hatte es eilig. Also begann sie, die Geschichte zu erzählen."

NARRATORS = {
    "narrator-m": ("Jonas", "(Ein ruhiger, warmer deutscher Hörbuchsprecher mittleren Alters)"),
    "narrator-f": ("Clara", "(Eine ruhige, warme deutsche Hörbuchsprecherin mittleren Alters)"),
}


class VoxCPM2Engine:
    name = "voxcpm2"

    def __init__(self, cfg: Config):
        recipe = hashlib.sha256(repr((REVISION, SEED, TRANSCRIPT, NARRATORS)).encode()).hexdigest()[:12]
        self.model = f"voxcpm2-{recipe}-r{RECIPE}"
        # Without RECIPE: the reference clips stay.
        self.dir = Path(cfg.data_dir) / "voices" / f"voxcpm2-{recipe}"
        self.tts = None

    def voices(self) -> list[Voice]:
        return [Voice(i, name, LANGS) for i, (name, _) in NARRATORS.items()]

    def prepare(self) -> None:
        self._load()
        for voice in NARRATORS:
            self._reference(voice)

    def _load(self):
        if self.tts is None:
            from huggingface_hub import snapshot_download
            from voxcpm import VoxCPM

            log.info("loading %s", REPO)
            try:
                path = snapshot_download(REPO, revision=REVISION, local_files_only=True)
            except Exception:
                path = snapshot_download(REPO, revision=REVISION)
            self.tts = VoxCPM.from_pretrained(path, load_denoiser=False, optimize=False)
        return self.tts

    def _generate(self, **kwargs) -> tuple[np.ndarray, int]:
        import torch

        tts = self._load()
        torch.manual_seed(SEED)
        wav = tts.generate(cfg_value=CFG_VALUE, inference_timesteps=STEPS, **kwargs)
        return wav, tts.tts_model.sample_rate

    def _reference(self, voice: str) -> Path:
        path = self.dir / f"{voice}.wav"
        if not path.exists():
            log.info("creating the reference clip of %s", voice)
            wav, rate = self._generate(text=NARRATORS[voice][1] + TRANSCRIPT)
            self.dir.mkdir(parents=True, exist_ok=True)
            path.with_suffix(".txt").write_text(TRANSCRIPT, encoding="utf-8")
            tmp = path.with_suffix(".tmp")
            sf.write(tmp, wav, rate, format="WAV")
            os.replace(tmp, path)
        return path

    def synthesize(
        self, text: str, voice: str, lang: str, stop: threading.Event, careful: bool = False
    ) -> tuple[np.ndarray, int]:
        # A sentence that has begun is finished: on a GPU that takes a few seconds at most.
        ref = self._reference(voice)
        if stop.is_set():
            raise Cancelled()
        return self._generate(
            text=without_brackets(text),
            reference_wav_path=str(ref),
            prompt_wav_path=str(ref),
            prompt_text=ref.with_suffix(".txt").read_text(encoding="utf-8"),
        )
