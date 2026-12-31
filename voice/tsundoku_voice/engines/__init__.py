"""The engines behind one small interface."""

import threading
from dataclasses import dataclass
from typing import Protocol

import numpy as np

from ..config import Config


@dataclass(frozen=True)
class Voice:
    id: str
    name: str
    langs: tuple[str, ...]  # two-letter codes


class Cancelled(Exception):
    """Nobody waits for this audio any more."""


class Engine(Protocol):
    name: str
    model: str  # changes when the same text would sound different: part of the caller's cache key

    def voices(self) -> list[Voice]:
        """All voices; the first one of a language is its default."""

    def prepare(self) -> None:
        """Downloads and loads what is wanted at start."""

    def synthesize(
        self, text: str, voice: str, lang: str, stop: threading.Event, careful: bool = False
    ) -> tuple[np.ndarray, int]:
        """Mono samples and their rate. Called by one thread at a time. Once `stop` is set, an engine that
        can breaks off and raises Cancelled. `careful`: nobody waits, so an engine that can checks the
        result and tries again."""


def create(cfg: Config) -> Engine:
    if cfg.engine == "fake":
        from .fake import FakeEngine

        return FakeEngine()
    if cfg.engine == "voxcpm2":
        from .voxcpm2 import VoxCPM2Engine

        return VoxCPM2Engine(cfg)
    from .pocket import PocketEngine

    return PocketEngine(cfg)
