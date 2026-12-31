"""Runs the service: python -m tsundoku_voice (or healthcheck)."""

import logging
import os
import sys
import urllib.request

import uvicorn

from .app import create_app
from .config import Config


def main() -> None:
    cfg = Config.from_env()
    if sys.argv[1:] == ["healthcheck"]:
        urllib.request.urlopen(f"http://127.0.0.1:{cfg.port}/health", timeout=5)
        return
    logging.basicConfig(level=logging.WARNING, format="%(asctime)s %(levelname)s %(name)s: %(message)s")
    logging.getLogger("tsundoku_voice").setLevel(logging.INFO)
    if not cfg.api_key:
        logging.getLogger("tsundoku_voice").warning("VOICE_API_KEY is not set: anyone who can reach this port can use the service")
    uvicorn.run(create_app(cfg), host=os.environ.get("VOICE_HOST", "0.0.0.0"), port=cfg.port)


if __name__ == "__main__":
    main()
