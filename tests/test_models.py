"""Role -> (provider, model) mapping, the local transport's failure mode and the per-call trace fields."""
import json

import pytest

from oxanswer.common import llm_log, local_llm, models


def test_default_is_local_and_switch_goes_to_anthropic(monkeypatch):
    for r in models.ROLES:
        monkeypatch.delenv(f"OXANSWER_PROVIDER_{r.upper()}", raising=False)
    monkeypatch.delenv("OXANSWER_PROVIDER", raising=False)
    assert {r: models.provider(r) for r in models.ROLES} == {**{r: "local" for r in models.ROLES}, "verifier": "anthropic"}
    assert models.model("verifier") == models.SONNET
    monkeypatch.setenv("OXANSWER_PROVIDER", "local")
    assert all(models.provider(r) == "local" for r in models.ROLES)
    monkeypatch.setenv("OXANSWER_PROVIDER", "anthropic")
    assert models.model("writer") == models.HAIKU and models.model("verifier") == models.SONNET
    monkeypatch.setenv("OXANSWER_PROVIDER_VERIFIER", "local")
    assert models.tag("verifier") == f"local:{models.LOCAL_MODEL}"
    assert models.cost("local", "x", 10**6, 10**6) == 0.0


def test_unreachable_local_server_fails_loudly_naming_the_switch(monkeypatch):
    monkeypatch.setattr(models, "LOCAL_URL", "http://127.0.0.1:1/v1")
    monkeypatch.delenv("OXANSWER_PROVIDER", raising=False)
    with pytest.raises(local_llm.LocalUnavailable, match="OXANSWER_PROVIDER=anthropic"):
        local_llm.chat("writer", "s", "u", 10)


def test_schema_check_rejects_wrong_shape():
    s = {"type": "object", "required": ["a"], "properties": {"a": {"type": "string", "enum": ["x"]}}}
    local_llm._check_schema({"a": "x"}, s)
    for bad in ({}, {"a": 1}, {"a": "y"}):
        with pytest.raises(ValueError):
            local_llm._check_schema(bad, s)


def test_call_trace_carries_provider_model_role_tokens(tmp_path):
    llm_log.bind(tmp_path, "fix")
    try:
        llm_log.record("verifier", "local", "local-llm", 11, 3, 250, 0.0, False)
    finally:
        llm_log.bind(None, "")
    ev = json.loads((tmp_path / "trace.jsonl").read_text())
    assert (ev["role"], ev["provider"], ev["model"], ev["tokens_in"], ev["tokens_out"], ev["duration_ms"],
            ev["cache_hit"], ev["cost_usd"]) == ("verifier", "local", "local-llm", 11, 3, 250, False, 0.0)
