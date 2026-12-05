"""Cache-only measure: the live demo run must cost $0, so a cache miss raises and no HTTP is made."""
import json
from pathlib import Path

import httpx
import pytest

from oxanswer.measure import engines as eng

LOC = None


class NoHTTP(httpx.Client):
    def post(self, *a, **k):  # pragma: no cover - reaching this is the failure
        raise AssertionError("an HTTP call was made in cache-only mode")


def test_cache_miss_raises_and_makes_no_call(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_CACHE_ONLY", "1")
    monkeypatch.setattr(eng, "dataforseo_auth", lambda: (_ for _ in ()).throw(AssertionError("auth read")))
    ledger = eng.Ledger.__new__(eng.Ledger)  # reserve() must not be reached either
    ledger.reserve = lambda: (_ for _ in ()).throw(AssertionError("ledger touched"))
    with pytest.raises(eng.CacheMiss):
        eng.fetch("chatgpt", "gpt-5.4-mini", "who?", 1, tmp_path, ledger, NoHTTP())


def test_cache_hit_still_served(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_CACHE_ONLY", "1")
    body = eng.request_body("chatgpt", "gpt-5.4-mini", "who?", 1, None)
    key = eng.cache_key("chatgpt", body)
    (tmp_path / f"{key}.json").write_text(json.dumps({"cost": 0.01}))
    raw, cached, k = eng.fetch("chatgpt", "gpt-5.4-mini", "who?", 1, tmp_path, None, NoHTTP())
    assert cached and k == key and raw["cost"] == 0.01


def test_without_the_flag_a_miss_reaches_the_ledger(tmp_path, monkeypatch):
    monkeypatch.delenv("OXANSWER_CACHE_ONLY", raising=False)
    class Stop(Exception): pass
    ledger = eng.Ledger.__new__(eng.Ledger)
    ledger.reserve = lambda: (_ for _ in ()).throw(Stop())
    with pytest.raises(Stop):
        eng.fetch("chatgpt", "gpt-5.4-mini", "who?", 1, tmp_path, ledger, NoHTTP())
