"""Settings from the environment."""

import os
from dataclasses import dataclass, field


@dataclass
class Config:
    engine: str = "pocket"  # VOICE_ENGINE: pocket, voxcpm2 or fake
    api_key: str = field(default="", repr=False)  # VOICE_API_KEY
    pocket_size: str = "small"  # VOICE_POCKET_SIZE: small or large
    acting: bool = True  # VOICE_ACTING: on or off; Pocket follows the text and checks its clips
    preload: tuple[str, ...] = ()  # VOICE_PRELOAD: languages whose model is loaded at start
    queue: int = 8  # VOICE_QUEUE: requests that may wait for the one being generated
    data_dir: str = "/data"  # VOICE_DATA_DIR
    port: int = 8000  # VOICE_PORT

    @classmethod
    def from_env(cls, env=os.environ) -> "Config":
        acting = env.get("VOICE_ACTING") or "on"
        if acting not in ("on", "off"):
            raise ValueError(f"VOICE_ACTING: want on or off, got {acting!r}")
        c = cls(
            engine=env.get("VOICE_ENGINE") or "pocket",
            api_key=env.get("VOICE_API_KEY", ""),
            pocket_size=env.get("VOICE_POCKET_SIZE") or "small",
            acting=acting == "on",
            preload=tuple(x.strip().lower() for x in env.get("VOICE_PRELOAD", "").split(",") if x.strip()),
            queue=int(env.get("VOICE_QUEUE") or 8),
            data_dir=env.get("VOICE_DATA_DIR") or "/data",
            port=int(env.get("VOICE_PORT") or 8000),
        )
        if c.engine not in ("pocket", "voxcpm2", "fake"):
            raise ValueError(f"VOICE_ENGINE: want pocket, voxcpm2 or fake, got {c.engine!r}")
        if c.pocket_size not in ("small", "large"):
            raise ValueError(f"VOICE_POCKET_SIZE: want small or large, got {c.pocket_size!r}")
        return c
