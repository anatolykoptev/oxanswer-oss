"""One structured-output call to Anthropic (model per role, see common/models.py). Cost is logged."""
from __future__ import annotations

import json
import os
import time

import anthropic

from ..common import anthropic_key
from ..common import llm_log, local_llm, models


_client: anthropic.Anthropic | None = None


def _c() -> anthropic.Anthropic:
    global _client
    if _client is None:
        _client = anthropic.Anthropic(api_key=anthropic_key(), max_retries=3, timeout=180)
    return _client


def _strict(node):
    """Structured outputs need additionalProperties:false on every object."""
    if isinstance(node, dict):
        if node.get("type") == "object" or (isinstance(node.get("type"), list) and "object" in node["type"]):
            node.setdefault("additionalProperties", False)
        for v in node.values():
            _strict(v)
    elif isinstance(node, list):
        for v in node:
            _strict(v)
    return node


def structured(system: str, user: str, schema: dict, name: str = "result", max_tokens: int = 8000, role: str = "diagnose") -> tuple[dict, float, int]:
    """Return (parsed_json, cost_usd, duration_ms) using output_config json_schema (this model rejects forced tool_choice)."""
    t0 = time.monotonic()
    prov, mdl = models.spec(role)
    schema = _strict(json.loads(json.dumps(schema)))
    if prov == "local":
        text, u = local_llm.chat(role, system, user, max_tokens, schema=schema, name=name)
        return json.loads(text), 0.0, u["ms"]
    with _c().messages.stream(
        model=mdl, max_tokens=max_tokens, system=system,
        messages=[{"role": "user", "content": user}],
        output_config={"format": {"type": "json_schema", "schema": schema}},
    ) as stream:
        resp = stream.get_final_message()
    text = "".join(b.text for b in resp.content if b.type == "text")
    if resp.stop_reason == "max_tokens":
        raise RuntimeError(f"{name}: output cut at max_tokens={max_tokens}")
    cost = models.cost(prov, mdl, resp.usage.input_tokens, resp.usage.output_tokens)
    ms = int((time.monotonic() - t0) * 1000)
    llm_log.record(role, prov, mdl, resp.usage.input_tokens, resp.usage.output_tokens, ms, cost, False)
    return json.loads(text), cost, ms
