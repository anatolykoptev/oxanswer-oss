"""Community signal: real buyer questions and pains from public Reddit threads (read via go-search's archive route).

Used only to shape interview questions and cited as "community report" (CONTRACT Principle 2); never stated as the
company's fact and never copied into a draft. Reddit's API is closed; go-search `web_url_read` reads the public archive.
"""
from __future__ import annotations

import json
import re
import subprocess
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.parse import urlparse

MAX_JOBS = 5
THREADS_PER_JOB = 2


def _mcpx(*args: str, timeout: int = 60) -> str | None:
    try:
        r = subprocess.run(["mcpx", "call", "search", *args], capture_output=True, text=True, timeout=timeout)
    except (OSError, subprocess.TimeoutExpired):
        return None
    return r.stdout if r.returncode == 0 else None


def _find(job: str) -> list[dict]:
    out = _mcpx("raw_web_search", f"query=site:reddit.com {job}", "limit=10", "--jq", "[.results[]?|{title,url}]")
    try:
        rows = json.loads(out or "[]")
    except ValueError:
        return []
    keep = [r for r in rows if urlparse(r["url"]).netloc.endswith("reddit.com") and "/comments/" in r["url"]]
    return keep[:THREADS_PER_JOB]


def _read(url: str) -> str:
    out = _mcpx("web_url_read", f"url={url}", "max_length=3500", "--jq", ".content")
    return (json.loads(out) if out and out.lstrip().startswith('"') else (out or "")).strip()


def gather(jobs: list[str], raw: Path) -> dict[str, dict]:
    """{url: {status, title, job, full_text, fetched_at, fetcher}} for threads about the jobs. Cached."""
    cache_path = raw / "community.json"
    cache = json.loads(cache_path.read_text()) if cache_path.exists() else {}
    jobs = list(dict.fromkeys(jobs))[:MAX_JOBS]
    todo = [j for j in jobs if not any(v["job"] == j for v in cache.values())]
    with ThreadPoolExecutor(3) as ex:
        found = list(ex.map(_find, todo))
    pairs = [(j, t) for j, ts in zip(todo, found) for t in ts if t["url"] not in cache]
    with ThreadPoolExecutor(3) as ex:
        texts = list(ex.map(lambda p: _read(p[1]["url"]), pairs))
    for (j, t), text in zip(pairs, texts):
        if len(text) > 200:
            cache[t["url"]] = {"status": 200, "title": t["title"], "job": j, "full_text": text, "text_excerpt": text[:3500],
                               "fetched_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "fetcher": "go-search:web_url_read (Reddit archive)"}
    raw.mkdir(parents=True, exist_ok=True)
    cache_path.write_text(json.dumps(cache, indent=1, ensure_ascii=False))
    return {u: v for u, v in cache.items() if v["job"] in jobs}
