"""Shared helpers for the FIX stage: run dirs, trace, Anthropic calls (stdlib only)."""
from __future__ import annotations

import json
import os
from pathlib import Path
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pathlib import Path



from oxanswer.common import anthropic_key, llm_log, models, read_json, run_dir as _run_dir, write_json
from oxanswer.common import trace as _trace

__all__ = ["read_json", "write_json"]


def run_dir(run_id: str):
    rd = _run_dir(run_id, create=True)
    llm_log.bind(rd, "fix")
    return rd


def now() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def trace(run_id: str, step: str, decision: str, reason: str = "", inputs_ref: str = "",
          cost_usd: float = 0.0, duration_ms: int = 0) -> None:
    _trace(run_dir(run_id), "fix", step, decision, reason, inputs_ref, cost_usd, duration_ms)


def api_key() -> str:
    return os.environ.get("ANTHROPIC_API_KEY") or anthropic_key()


_KEY: str | None = None
TOTAL_COST = {"usd": 0.0, "calls": 0}
BY_ROLE: dict = {}  # role -> {model, calls, in, out, usd} for this process (token log)


def llm(system: str, user: str, max_tokens: int = 4000, temperature: float = 0.0,
        role: str = "writer", retries: int = 4) -> tuple[str, float]:
    """One Messages API call. Returns (text, cost_usd)."""
    global _KEY
    import hashlib
    prov, model = models.spec(role)
    ck = Path(os.path.expanduser("~/tmp/oxanswer-llm-cache")) / (hashlib.sha256(json.dumps([prov, model, system, user, max_tokens]).encode()).hexdigest() + ".json")
    if ck.exists() and not os.environ.get("OXANSWER_NO_CACHE"):
        d = json.loads(ck.read_text())
        llm_log.record(role, prov, model, 0, 0, 0, 0.0, True)
        return d["text"], 0.0  # a cached response costs nothing; reruns are free
    if prov == "local":
        from oxanswer.common import local_llm
        text, u = local_llm.chat(role, system, user, max_tokens)
        b = BY_ROLE.setdefault(role, {"provider": prov, "model": model, "calls": 0, "in": 0, "out": 0, "usd": 0.0, "ms": 0})
        b["calls"] += 1; b["in"] += u["in"]; b["out"] += u["out"]; b["ms"] += u["ms"]
        TOTAL_COST["calls"] += 1
        ck.parent.mkdir(parents=True, exist_ok=True)
        ck.write_text(json.dumps({"text": text, "cost": 0.0}))
        return text, 0.0
    t0 = time.monotonic()
    _KEY = _KEY or api_key()
    body = json.dumps({"model": model, "max_tokens": max_tokens,
                       "system": system, "messages": [{"role": "user", "content": user}]}).encode()
    last = None
    for i in range(retries):
        req = urllib.request.Request(
            "https://api.anthropic.com/v1/messages", data=body, method="POST",
            headers={"x-api-key": _KEY, "anthropic-version": "2023-06-01", "content-type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=180) as r:
                d = json.load(r)
            text = "".join(b.get("text", "") for b in d["content"] if b.get("type") == "text")
            u = d.get("usage", {})
            cost = models.cost(prov, model, u.get("input_tokens", 0), u.get("output_tokens", 0))
            b = BY_ROLE.setdefault(role, {"provider": prov, "model": model, "calls": 0, "in": 0, "out": 0, "usd": 0.0, "ms": 0})
            b["calls"] += 1; b["in"] += u.get("input_tokens", 0); b["out"] += u.get("output_tokens", 0); b["usd"] += cost
            llm_log.record(role, prov, model, u.get("input_tokens", 0), u.get("output_tokens", 0), int((time.monotonic() - t0) * 1000), cost, False)
            TOTAL_COST["usd"] += cost
            TOTAL_COST["calls"] += 1
            ck.parent.mkdir(parents=True, exist_ok=True)
            ck.write_text(json.dumps({"text": text, "cost": cost}))
            return text, cost
        except urllib.error.HTTPError as e:
            last = f"HTTP {e.code}: {e.read()[:200]!r}"
            if e.code in (429, 500, 502, 503, 529):
                time.sleep(2 * (i + 1))
                continue
            raise RuntimeError(last)
        except Exception as e:  # network blips
            last = repr(e)
            time.sleep(2 * (i + 1))
    raise RuntimeError(f"llm failed: {last}")


def parse_json(text: str):
    """Extract the first JSON object/array from model text."""
    t = text.strip()
    if t.startswith("```"):
        t = t.split("\n", 1)[1] if "\n" in t else t
        t = t.rsplit("```", 1)[0]
    for opener, closer in (("{", "}"), ("[", "]")):
        a, b = t.find(opener), t.rfind(closer)
        if a != -1 and b > a:
            try:
                return json.loads(t[a:b + 1])
            except json.JSONDecodeError:
                continue
    a = t.find("[")
    if a != -1:  # a truncated array: keep every complete object
        cut = t.rfind("}")
        while cut > a:
            try:
                return json.loads(t[a:cut + 1] + "]")
            except json.JSONDecodeError:
                cut = t.rfind("}", a, cut)
    raise ValueError("no JSON in model output: " + text[:200])
