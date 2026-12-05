"""DataForSEO AI Optimization `llm_responses/live` client: one call per engine x query x run.

Raw responses are cached under runs/<id>/raw/<engine>-<hash>.json, keyed by the request body, so a
rerun costs $0. Every paid call is booked in a spend ledger that enforces the daily cap."""
from __future__ import annotations

import hashlib
import json
import os
import re
import threading
import time
from datetime import date
from pathlib import Path
from urllib.parse import urlsplit, urlunsplit, parse_qsl, urlencode

import httpx

from oxanswer.common import append_jsonl, dataforseo_auth, read_jsonl, runs_root

BASE = "https://api.dataforseo.com/v3/ai_optimization"

# Real model names from each engine's /llm_responses/models endpoint (2026-12-04). Web search is on
# everywhere so answers reflect live retrieval. `location`: the engine accepts web_search_country_iso_code
# and web_search_city (chatgpt, claude; gemini and perplexity reject them with 40501). Prices measured on one query: chatgpt $0.029,
# gemini $0.032, claude $0.046, perplexity $0.006 per call. Override per brief via `models`.
ENGINES = {
    "chatgpt": {"path": "chat_gpt", "model": "gpt-5.4-mini", "est_usd": 0.029,
                "location": True, "extra": {"web_search": True}},
    "gemini": {"path": "gemini", "model": "gemini-3.6-flash", "est_usd": 0.032, "extra": {"web_search": True}},
    "claude": {"path": "claude", "model": "claude-sonnet-5-5", "est_usd": 0.046,
               "location": True, "extra": {"web_search": True, "force_web_search": True}},
    "perplexity": {"path": "perplexity", "model": "sonar", "est_usd": 0.006, "extra": {}},
}
EST_COST = 0.10  # reserved per in-flight call until the real cost is known


class BudgetExceeded(RuntimeError):
    pass


class CacheMiss(RuntimeError):
    """Cache-only mode (`measure --cache-only` or OXANSWER_CACHE_ONLY=1): the answer is not in raw/, and no call is made."""


def cache_only() -> bool:
    return os.environ.get("OXANSWER_CACHE_ONLY") == "1"


class Ledger:
    """Daily DataForSEO spend across all runs (runs/spend-ledger.jsonl) plus a per-run cap."""

    def __init__(self, run_id: str, run_cap: float, daily_cap: float):
        self.path = runs_root() / "spend-ledger.jsonl"
        self.run_id, self.run_cap, self.daily_cap = run_id, run_cap, daily_cap
        self._lock = threading.Lock()
        self._reserved = 0.0
        today = date.today().isoformat()
        rows = read_jsonl(self.path)
        self._day = sum(r["cost_usd"] for r in rows if r["date"] == today)
        self._run = sum(r["cost_usd"] for r in rows if r["run_id"] == run_id)

    def reserve(self) -> None:
        with self._lock:
            if self._day + self._reserved + EST_COST > self.daily_cap:
                raise BudgetExceeded(f"daily cap ${self.daily_cap:.2f} reached (spent ${self._day:.2f})")
            if self._run + self._reserved + EST_COST > self.run_cap:
                raise BudgetExceeded(f"run cap ${self.run_cap:.2f} reached (spent ${self._run:.2f})")
            self._reserved += EST_COST

    def commit(self, engine: str, model: str, cost: float) -> None:
        with self._lock:
            self._reserved -= EST_COST
            self._day += cost
            self._run += cost
            append_jsonl(self.path, {"ts": time.strftime("%Y-%m-%dT%H:%M:%S"), "date": date.today().isoformat(),
                                     "run_id": self.run_id, "engine": engine, "model": model,
                                     "cost_usd": round(cost, 6)})

    def release(self) -> None:
        with self._lock:
            self._reserved -= EST_COST


def request_body(engine: str, model: str, prompt: str, run: int, location: dict | None = None) -> dict:
    """The request body. The cache key hashes engine, model, prompt, location and run number (`tag`),
    so run 2..N are fresh calls. `location` = {country_iso_code, city} where the engine supports it."""
    loc = {}
    if location and ENGINES[engine].get("location"):
        loc = {"web_search_country_iso_code": location["country_iso_code"], "web_search_city": location["city"]}
    return {"user_prompt": prompt, "model_name": model, **ENGINES[engine]["extra"], **loc, "tag": f"run{run}"}


def cache_key(engine: str, body: dict) -> str:
    blob = json.dumps({"engine": engine, "body": body}, sort_keys=True)
    return f"{engine}-{hashlib.sha256(blob.encode()).hexdigest()[:16]}"


def clean_url(url: str) -> str:
    """Drop tracking params (utm_*) that engines append to cited URLs."""
    p = urlsplit(url)
    q = [(k, v) for k, v in parse_qsl(p.query) if not k.startswith("utm_")]
    return urlunsplit((p.scheme, p.netloc, p.path, urlencode(q), ""))


def domain_of(url: str) -> str:
    host = urlsplit(url).netloc.lower().split("@")[-1].split(":")[0]
    return host[4:] if host.startswith("www.") else host


def normalize(raw: dict) -> dict:
    """Raw DataForSEO response -> {ok, model, text, cited_urls, retrieved_urls, cost_usd, error}.
    Text = every message item; cited URLs = annotation links (Gemini: `direct_url`, not the redirect)."""
    task = (raw.get("tasks") or [{}])[0]
    cost = float(raw.get("cost") or 0)
    if task.get("status_code") != 20000 or not task.get("result"):
        return {"ok": False, "error": f"{task.get('status_code')} {task.get('status_message')}",
                "cost_usd": cost}
    res = task["result"][0]
    texts, cited = [], []
    for item in res.get("items") or []:
        if item.get("type") != "message":
            continue
        for sec in item.get("sections") or []:
            texts.append(sec.get("text") or "")
            for a in sec.get("annotations") or []:
                url = a.get("direct_url") or a.get("url")
                if url and "grounding-api-redirect" in url and not a.get("direct_url"):
                    # Gemini redirect with no resolved target: its title is the source domain
                    title = (a.get("title") or "").strip().lower()
                    url = f"https://{title}/" if re.fullmatch(r"[a-z0-9.-]+\.[a-z]{2,}", title) else None
                if url:
                    cited.append(clean_url(url))
    retrieved = [clean_url(r["url"]) for r in res.get("search_results") or [] if r.get("url")]
    return {"ok": True, "model": res.get("model_name"), "text": "".join(texts).strip(),
            "cited_urls": list(dict.fromkeys(cited)), "retrieved_urls": list(dict.fromkeys(retrieved)),
            "cost_usd": cost}


def fetch(engine: str, model: str, prompt: str, run: int, raw_dir: Path, ledger: Ledger,
          client: httpx.Client | None = None, retries: int = 2,
          location: dict | None = None) -> tuple[dict, bool, str]:
    """Return (raw response, from_cache, cache key). Paid calls are retried on transport/HTTP errors."""
    body = request_body(engine, model, prompt, run, location)
    key = cache_key(engine, body)
    path = raw_dir / f"{key}.json"
    if path.exists():
        return json.loads(path.read_text()), True, key
    if cache_only():  # before any client, key lookup or ledger touch: a live demo run must cost $0
        raise CacheMiss(f"{engine} answer is not cached ({key}); cache-only mode makes no paid call")
    own = client is None
    client = client or httpx.Client(auth=dataforseo_auth(), timeout=240)
    try:
        ledger.reserve()
        last: Exception | None = None
        for attempt in range(retries + 1):
            try:
                r = client.post(f"{BASE}/{ENGINES[engine]['path']}/llm_responses/live", json=[body])
                r.raise_for_status()
                raw = r.json()
                break
            except (httpx.HTTPError, ValueError) as e:
                last = e
                time.sleep(2 * (attempt + 1))
        else:
            ledger.release()
            raise RuntimeError(f"{engine} call failed after retries: {type(last).__name__}")
        ledger.commit(engine, model, float(raw.get("cost") or 0))
        if normalize(raw)["ok"]:  # cache only good answers; a failed task is retried next time
            raw_dir.mkdir(parents=True, exist_ok=True)
            path.write_text(json.dumps({"request": body, "engine": engine, **raw}, ensure_ascii=False))
        return raw, False, key
    finally:
        if own:
            client.close()
