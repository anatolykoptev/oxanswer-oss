"""Chat call to the local OpenAI-compatible server (oMLX). Never falls back to a paid model."""
from __future__ import annotations

import json
import time
import urllib.error
import urllib.request

from . import llm_log, models

TIMEOUT = 900  # pi-queue shares the server, so a call can sit in a queue


class LocalUnavailable(RuntimeError):
    pass


def _check_schema(node, schema, path="$"):
    """Minimal validator for the subset our schemas use: type, enum, required, properties, items."""
    t = schema.get("type")
    types = t if isinstance(t, list) else [t] if t else []
    pymap = {"object": dict, "array": list, "string": str, "integer": int, "number": (int, float),
             "boolean": bool, "null": type(None)}
    if types and not any(isinstance(node, pymap[x]) and not (x in ("integer", "number") and isinstance(node, bool)) for x in types):
        raise ValueError(f"{path}: expected {types}, got {type(node).__name__}")
    if "enum" in schema and node not in schema["enum"]:
        raise ValueError(f"{path}: {node!r} not in enum")
    if isinstance(node, dict):
        for k in schema.get("required", []):
            if k not in node:
                raise ValueError(f"{path}: missing required key {k!r}")
        for k, sub in schema.get("properties", {}).items():
            if k in node:
                _check_schema(node[k], sub, f"{path}.{k}")
    if isinstance(node, list) and "items" in schema:
        for i, it in enumerate(node):
            _check_schema(it, schema["items"], f"{path}[{i}]")


def _post(body: dict, retries: int = 4) -> dict:
    url = models.LOCAL_URL.rstrip("/") + "/chat/completions"
    last = None
    for i in range(retries):
        req = urllib.request.Request(url, data=json.dumps(body).encode(), method="POST",
                                     headers={"content-type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=TIMEOUT) as r:
                return json.load(r)
        except urllib.error.HTTPError as e:
            last = f"HTTP {e.code}: {e.read()[:300]!r}"
            if e.code in (429, 500, 502, 503):
                time.sleep(3 * (i + 1))
                continue
            raise RuntimeError(f"local LLM {url}: {last}")
        except (urllib.error.URLError, ConnectionError, TimeoutError, OSError) as e:
            raise LocalUnavailable(
                f"local LLM server not reachable at {models.LOCAL_URL} ({e}). Start oMLX, or set "
                f"OXANSWER_PROVIDER=anthropic to run on Anthropic ({models.HAIKU}; paid). Not falling back automatically.")
    raise RuntimeError(f"local LLM {url}: gave up after {retries} tries: {last}")


def _done(role: str, mdl: str, tin: int, tout: int, t0: float) -> dict:
    ms = int((time.monotonic() - t0) * 1000)
    llm_log.record(role, "local", mdl, tin, tout, ms, 0.0, False)
    return {"in": tin, "out": tout, "ms": ms}


def _json_text(text: str) -> str:
    t = text.strip()
    if t.startswith("```"):
        t = t.split("\n", 1)[1] if "\n" in t else t[3:]
        t = t.rsplit("```", 1)[0]
    return t.strip()


def chat(role: str, system: str, user: str, max_tokens: int, schema: dict | None = None,
         name: str = "result") -> tuple[str, dict]:
    """-> (text, {"in","out","ms"}). With `schema`: the schema goes in the prompt, the reply is parsed, validated
    against the same schema and re-asked once with the error. (oMLX accepts `response_format: json_schema`, but
    in the parse probe it returned an empty list on ~40% of identical calls; the prompt route was stable.)"""
    mdl = models.model(role)
    if schema is not None:
        system = (system + "\n\nReply with ONLY one JSON object that matches this JSON schema. No prose, no code fence.\n"
                  + json.dumps(schema))
    messages = [{"role": "system", "content": system}, {"role": "user", "content": user}]
    body = {"model": mdl, "max_tokens": max_tokens, "messages": messages,
            "chat_template_kwargs": {"enable_thinking": False}}
    t0 = time.monotonic()
    tin = tout = 0
    err = None
    for attempt in range(2 if schema is not None else 1):
        d = _post(body)
        u = d.get("usage", {})
        tin += u.get("prompt_tokens", u.get("input_tokens", 0))
        tout += u.get("completion_tokens", u.get("output_tokens", 0))
        ch = d["choices"][0]
        text = ch["message"].get("content") or ""
        if schema is None:
            return text, _done(role, mdl, tin, tout, t0)
        try:
            if ch.get("finish_reason") == "length":
                raise ValueError(f"output cut at max_tokens={max_tokens}")
            clean = _json_text(text)
            _check_schema(json.loads(clean), schema)
            return clean, _done(role, mdl, tin, tout, t0)
        except ValueError as e:  # json.JSONDecodeError is a ValueError
            err = e
            body = dict(body, messages=messages + [
                {"role": "assistant", "content": text},
                {"role": "user", "content": f"That reply is invalid: {e}. Reply again with JSON that matches the schema exactly."}])
    raise RuntimeError(f"{name}: local model did not return schema-valid JSON after a retry: {err}")
