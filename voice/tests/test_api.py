import asyncio
import io
import json
import logging
import threading
import time

import numpy as np
import pytest
import soundfile as sf
from fastapi.testclient import TestClient

from tsundoku_voice.app import Full, Gone, Queue, create_app
from tsundoku_voice.config import Config
from tsundoku_voice.engines import Cancelled
from tsundoku_voice.engines.fake import FakeEngine
from tsundoku_voice.text import normalise, without_brackets

SECRET = "Der geheime Satz aus dem Buch."


def client(**kw):
    return TestClient(create_app(Config(engine="fake", **kw)))


def speak(c, **kw):
    return c.post("/v1/audio/speech", json={"voice": "low", "input": SECRET, **kw})


def test_health_and_voices():
    with client() as c:
        assert c.get("/health").json()["engine"] == "fake"
        body = c.get("/v1/voices", params={"lang": "de-AT"}).json()
        assert body["engine"] == "fake" and body["model"]
        assert [v["id"] for v in body["voices"]] == ["low", "high"]
        assert c.get("/v1/voices", params={"lang": "xx"}).json()["voices"] == []


def test_speech_is_mono_mp3():
    with client() as c:
        r = speak(c, response_format="mp3", language="de", model="ignored")
        assert r.status_code == 200 and r.headers["content-type"] == "audio/mpeg"
        info = sf.info(io.BytesIO(r.content))
        assert info.format == "MP3" and info.channels == 1 and info.duration > 1


@pytest.mark.parametrize(
    "body, status",
    [
        ({"voice": "low", "input": "a" * 1001}, 413),
        ({"voice": "low", "input": "a" * 20000}, 413),
        ({"voice": "low", "input": "  ... "}, 400),
        ({"voice": "low"}, 400),
        ({"voice": "low", "input": 5}, 400),
        ({"voice": "low", "input": "Hallo", "careful": "yes"}, 400),
        ({"voice": "low", "input": "Hallo", "careful": None}, 400),
        ([1], 400),
        ({"voice": "nobody", "input": "Hallo"}, 404),
        ({"voice": "low", "input": "Hallo", "language": "fr"}, 400),
        ({"voice": "low", "input": "Hallo", "response_format": "wav"}, 400),
    ],
)
def test_bad_requests(body, status):
    with client() as c:
        r = c.post("/v1/audio/speech", json=body)
        assert r.status_code == status and r.json()["error"]["message"]


def test_careful_reaches_the_engine():
    seen = []

    class Watching(FakeEngine):
        def synthesize(self, text, voice, lang, stop, careful=False):
            seen.append(careful)
            return super().synthesize(text, voice, lang, stop)

    with TestClient(create_app(Config(engine="fake"), Watching())) as c:
        for body in ({}, {"careful": False}, {"careful": True}):
            assert speak(c, **body).status_code == 200
    assert seen == [False, False, True]


def test_token():
    with client(api_key="s3cret") as c:
        assert c.get("/health").status_code == 200
        assert c.get("/v1/voices").status_code == 401
        assert speak(c).status_code == 401
        assert c.get("/v1/voices", headers={"Authorization": "Bearer wrong"}).status_code == 401
        assert c.get("/v1/voices", headers={"Authorization": "Bearer s3cret"}).status_code == 200


def test_failures_do_not_log_the_text(caplog):
    class Broken(FakeEngine):
        def synthesize(self, text, voice, lang, stop, careful=False):
            raise RuntimeError(text)

    caplog.set_level(logging.DEBUG)
    with TestClient(create_app(Config(engine="fake"), Broken())) as c:
        r = speak(c)
        assert r.status_code == 500 and SECRET not in r.text
        assert speak(c).status_code == 500  # the lock was released
    assert "RuntimeError" in caplog.text and SECRET not in caplog.text


def test_queue_is_bounded_ordered_and_skips_clients_that_left():
    async def run():
        q = Queue(1, poll=0.01)
        left = False

        async def stays():
            return False

        async def gone():
            return left

        await q.acquire(stays)
        waiting = asyncio.ensure_future(q.acquire(gone))
        await asyncio.sleep(0.03)
        with pytest.raises(Full):
            await q.acquire(stays)
        left = True
        with pytest.raises(Gone):
            await waiting
        q.lock.release()
        await asyncio.wait_for(q.acquire(stays), 1)  # nobody else holds it

    asyncio.run(run())


def test_full_queue_answers_503():
    app = create_app(Config(engine="fake", queue=0))
    with TestClient(app) as c:
        c.portal.call(app.state.queue.lock.acquire)
        r = speak(c)
        assert r.status_code == 503 and r.headers["retry-after"] == "5"


def test_a_client_that_leaves_stops_the_generation():
    stopped = threading.Event()

    class Slow(FakeEngine):
        def synthesize(self, text, voice, lang, stop, careful=False):
            if stop.wait(10):
                stopped.set()
                raise Cancelled()
            return super().synthesize(text, voice, lang, stop)

    app = create_app(Config(engine="fake"), Slow())
    body = json.dumps({"voice": "low", "input": SECRET}).encode()
    request = [{"type": "http.request", "body": body, "more_body": False}]
    sent = []
    began = time.monotonic()

    async def receive():
        if request:
            return request.pop()
        if time.monotonic() - began < 0.5:  # the client leaves while the sentence is being made
            await asyncio.sleep(60)  # is_disconnected does not wait
        return {"type": "http.disconnect"}

    async def send(message):
        sent.append(message)

    scope = {"type": "http", "method": "POST", "path": "/v1/audio/speech", "raw_path": b"/v1/audio/speech",
             "query_string": b"", "headers": [], "http_version": "1.1", "scheme": "http", "root_path": ""}

    async def run():
        await asyncio.wait_for(app(scope, receive, send), 8)

    asyncio.run(run())
    assert stopped.is_set() and sent[0]["status"] == 499


def test_text_preparation():
    assert normalise(" „Ja“,  sagte\n sie\u00ad. ") == '"Ja", sagte sie.'
    assert without_brackets("(leise) Er ging (spät) fort.") == "leise, Er ging, spät, fort."
    assert without_brackets("Er ging (spät).") == "Er ging, spät."


def test_config():
    assert Config.from_env({"VOICE_PRELOAD": "de, EN"}).preload == ("de", "en")
    with pytest.raises(ValueError):
        Config.from_env({"VOICE_ENGINE": "cloud"})
    assert Config.from_env({}).acting and not Config.from_env({"VOICE_ACTING": "off"}).acting
    with pytest.raises(ValueError):
        Config.from_env({"VOICE_ACTING": "yes"})


def test_pocket_voices():
    pytest.importorskip("pocket_tts")
    from tsundoku_voice.engines.pocket import MODELS, VOICES, PocketEngine

    voices = PocketEngine(Config()).voices()
    assert [v.id for v in voices if "de" in v.langs] == ["juergen", "vera"]
    assert set(MODELS) == set(VOICES)


def test_pocket_model_name_tells_acting_apart():
    pytest.importorskip("pocket_tts")
    from tsundoku_voice.engines.pocket import PocketEngine

    on, off = PocketEngine(Config()), PocketEngine(Config(acting=False))
    assert on.model != off.model and on.recogniser and off.recogniser is None


def test_pocket_has_a_recogniser_of_its_own_for_live_clips(monkeypatch, caplog):
    pytest.importorskip("pocket_tts")
    from tsundoku_voice.engines.pocket import PocketEngine
    from tsundoku_voice.listen import Recogniser

    engine = PocketEngine(Config())
    assert (engine.recogniser.repo, engine.recogniser.beam) == ("Systran/faster-whisper-small", 3)
    assert (engine.fast.repo, engine.fast.beam) == ("Systran/faster-whisper-base", 1)
    assert PocketEngine(Config(acting=False)).fast is None

    def load(self):
        if "base" in self.repo:
            raise OSError("no network")
        return "small"

    # Both are loaded at start, and one that fails does not keep the other from it.
    monkeypatch.setattr(Recogniser, "_load", load)
    engine.prepare()
    assert engine.recogniser.model == "small" and engine.fast.model is None
    assert "faster-whisper-base failed (OSError)" in caplog.text


@pytest.mark.parametrize(
    "size, preload, loads_fast",
    [("large", (), False), ("large", ("fr",), False), ("small", ("de", "en"), False), ("small", ("de", "fr"), True),
     ("small", (), True)],
)
def test_pocket_loads_the_live_recogniser_only_where_it_may_be_needed(size, preload, loads_fast, monkeypatch):
    pytest.importorskip("pocket_tts")
    from tsundoku_voice.engines.pocket import PocketEngine
    from tsundoku_voice.listen import Recogniser

    loaded = []
    monkeypatch.setattr(Recogniser, "_load", lambda self: loaded.append(self.repo.split("-")[-1]) or "model")
    engine = PocketEngine(Config(pocket_size=size, preload=preload))
    monkeypatch.setattr(engine, "_load", lambda lang: (None, {}))
    monkeypatch.setattr(engine, "_state", lambda *args: None)
    engine.prepare()
    assert loaded == (["base", "small"] if loads_fast else ["small"])
