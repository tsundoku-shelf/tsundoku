"""The HTTP API: /health, /v1/voices and an OpenAI-compatible /v1/audio/speech.

The text of a request is never logged and never put into an error.
"""

import asyncio
import hmac
import json
import logging
import threading
from concurrent.futures import ThreadPoolExecutor
from contextlib import asynccontextmanager

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse, Response

from .audio import even_pauses, to_mp3
from .config import Config
from .engines import Engine, create
from .text import normalise, speakable

log = logging.getLogger("tsundoku_voice")

MAX_INPUT = 1000  # characters
MAX_BODY = 16 * 1024  # bytes
RETRY_AFTER = 5  # seconds


class Full(Exception):
    """Too many requests are waiting."""


class Gone(Exception):
    """The client left while waiting."""


class Queue:
    """One generation at a time, with a bounded number of waiting requests."""

    def __init__(self, size: int, poll: float = 0.2):
        self.size = size
        self.poll = poll
        self.waiting = 0
        self.lock = asyncio.Lock()

    async def acquire(self, gone) -> None:
        """Takes the lock in the order of arrival; `gone` tells whether the client left meanwhile."""
        if self.lock.locked() and self.waiting >= self.size:
            raise Full()
        self.waiting += 1
        task = asyncio.ensure_future(self.lock.acquire())
        taken = False
        try:
            while not task.done():
                await asyncio.wait({task}, timeout=self.poll)
                if await gone():
                    raise Gone()
            taken = True
        finally:
            self.waiting -= 1
            if not taken:
                if task.done() and not task.cancelled():
                    self.lock.release()
                else:
                    task.cancel()


def error(status: int, message: str, headers: dict | None = None) -> JSONResponse:
    return JSONResponse({"error": {"message": message}}, status_code=status, headers=headers)


def create_app(cfg: Config, engine: Engine | None = None) -> FastAPI:
    engine = engine or create(cfg)
    queue = Queue(cfg.queue)
    worker = ThreadPoolExecutor(max_workers=1, thread_name_prefix="tts")
    ready = threading.Event()

    def prepare() -> None:
        try:
            engine.prepare()
        except Exception as e:
            log.error("loading the model failed (%s); it is tried again with the first request", type(e).__name__)
        ready.set()

    @asynccontextmanager
    async def lifespan(_app):
        # In the generating thread, so requests wait until it is done.
        worker.submit(prepare)
        yield
        worker.shutdown(wait=False, cancel_futures=True)

    app = FastAPI(lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
    app.state.queue = queue
    voices = {v.id: v for v in engine.voices()}

    def authorised(request: Request) -> bool:
        if not cfg.api_key:
            return True
        got = request.headers.get("authorization", "")
        return hmac.compare_digest(got.encode(), f"Bearer {cfg.api_key}".encode())

    unauthorised = lambda: error(401, "a valid bearer token is required", {"WWW-Authenticate": "Bearer"})

    @app.get("/health")
    async def health():
        return {"status": "ok" if ready.is_set() else "loading", "engine": engine.name, "model": engine.model}

    @app.get("/v1/voices")
    async def list_voices(request: Request, lang: str = ""):
        if not authorised(request):
            return unauthorised()
        short = lang.replace("_", "-").split("-")[0].lower()
        found = [v for v in voices.values() if not short or short in v.langs]
        return {
            "engine": engine.name,
            "model": engine.model,
            "voices": [{"id": v.id, "name": v.name, "langs": list(v.langs)} for v in found],
        }

    @app.post("/v1/audio/speech")
    async def speech(request: Request):
        if not authorised(request):
            return unauthorised()
        body = bytearray()
        async for chunk in request.stream():
            body += chunk
            if len(body) > MAX_BODY:
                return error(413, "request body too large")
        try:
            data = json.loads(bytes(body))
            voice_id, text = data["voice"], data["input"]
            fmt, lang = data.get("response_format", "mp3"), data.get("language") or ""
            careful = data.get("careful", False)
            if not all(isinstance(x, str) for x in (voice_id, text, fmt, lang)):
                raise TypeError
            if not isinstance(careful, bool):
                return error(400, '"careful" is true or false')
        except (ValueError, KeyError, TypeError, AttributeError):
            return error(400, 'want JSON with the strings "voice" and "input"')
        if fmt != "mp3":
            return error(400, 'only the response_format "mp3" is supported')
        if len(text) > MAX_INPUT:
            return error(413, f"input is longer than {MAX_INPUT} characters")
        text = normalise(text)
        if not speakable(text):
            return error(400, "input has nothing to speak")
        voice = voices.get(voice_id)
        if voice is None:
            return error(404, "unknown voice")
        lang = lang.replace("_", "-").split("-")[0].lower() or voice.langs[0]
        if lang not in voice.langs:
            return error(400, "this voice does not speak that language")

        try:
            await queue.acquire(request.is_disconnected)
        except Full:
            return error(503, "busy, try again later", {"Retry-After": str(RETRY_AFTER)})
        except Gone:
            return Response(status_code=499)

        stop = threading.Event()

        def generate() -> bytes:
            samples, rate = engine.synthesize(text, voice.id, lang, stop, careful)
            if engine.name != "fake":
                samples = even_pauses(samples, rate, text)
            return to_mp3(samples, rate)

        future = asyncio.get_running_loop().run_in_executor(worker, generate)
        # Released when the generation ends, even if this request is cancelled before.
        future.add_done_callback(lambda _: queue.lock.release())
        try:
            # A client that leaves (the reader turned the page) ends the generation too.
            while not future.done():
                await asyncio.wait({future}, timeout=queue.poll)
                if not future.done() and await request.is_disconnected():
                    stop.set()
        except asyncio.CancelledError:
            stop.set()
            raise
        failed = future.exception()
        if stop.is_set():
            return Response(status_code=499)
        if failed:
            # Only the type: a message of a library may quote the text.
            log.error("generating speech failed: %s", type(failed).__name__)
            return error(500, "generating speech failed")
        return Response(future.result(), media_type="audio/mpeg")

    return app
