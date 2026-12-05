"""Per-query visibility stats from answers.jsonl and the fetched evidence (cited / competitor pages)."""
from __future__ import annotations

import json
import time
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.parse import urlparse

from . import crawl

MAX_QUERIES = 14
PAGES_PER_QUERY = 3


def host(url: str) -> str:
    return urlparse(url).netloc.lower().removeprefix("www.")


def _norm(s: str) -> str:
    return "".join(ch for ch in s.lower() if ch.isalnum())


def is_target_brand(name: str, target: str | list[str]) -> bool:
    """Name matches the business or one of its aliases ("Acme Garage" == "Acmegarage")."""
    a = _norm(name)
    return bool(a) and any(a in _norm(t) or _norm(t) in a for t in ([target] if isinstance(target, str) else target) if _norm(t))


def query_stats(brief: dict, answers: list[dict], visibility: dict | None = None) -> list[dict]:
    """One row per brief query: rate, mean rank, competitors, cited urls split by target / external.

    visibility.json (measure) is the single source of truth for per-query naming rate and competitors
    (it merges competitor identity by domain/name); when given, those numbers are copied, never recomputed.
    Rank, per-engine counts and citations are not in visibility.json and come from answers.jsonl."""
    vis_q = {x["query_id"]: x for x in (visibility or {}).get("per_query", [])}
    target = [brief["business"]["name"], *brief["business"].get("aliases", [])]
    domain = brief["business"]["domain"].lower().removeprefix("www.")
    by_q: dict[str, list[dict]] = {}
    for a in answers:
        by_q.setdefault(a["query_id"], []).append(a)
    rows = []
    for q in brief["queries"]:
        runs = by_q.get(q["id"], [])
        named = [a for a in runs if a.get("target_named")]
        ranks = [a["target_rank"] for a in named if a.get("target_rank")]
        comp: Counter[str] = Counter()
        ext: Counter[str] = Counter()
        own: Counter[str] = Counter()
        for a in runs:
            for b in set(a.get("brands_named") or []):
                if not is_target_brand(b, target):
                    comp[b] += 1
            for u in set(a.get("cited_urls") or []):
                (own if host(u).endswith(domain) else ext)[u] += 1
        n = len(runs)
        per_engine: dict[str, dict] = {}
        for a in runs:
            e = per_engine.setdefault(a.get("engine", "?"), {"named": 0, "runs": 0, "ranks": []})
            e["runs"] += 1
            if a.get("target_named"):
                e["named"] += 1
                if a.get("target_rank"):
                    e["ranks"].append(a["target_rank"])
        per_engine = {k: {"named": v["named"], "runs": v["runs"], "mean_rank": (sum(v["ranks"]) / len(v["ranks"])) if v["ranks"] else None}
                      for k, v in per_engine.items()}
        v = vis_q.get(q["id"])
        rows.append({
            "per_engine": per_engine,
            "query_id": q["id"], "text": q["text"], "intent": q.get("intent", ""),
            "runs": v["total"] if v else n, "named": v["named"] if v else len(named),
            "rate": v["rate"] if v else ((len(named) / n) if n else None),
            "mean_rank": (sum(ranks) / len(ranks)) if ranks else None,
            "competitors": [dict(c) for c in v["top_competitors"]] if v else ([{"name": k, "rate": c / n} for k, c in comp.most_common(6)] if n else []),
            "cited_external": [{"url": u, "count": c} for u, c in ext.most_common(6)],
            "cited_target": [{"url": u, "count": c} for u, c in own.most_common(4)],
        })
    return rows


def weakness(r: dict) -> float:
    """Higher = needs work sooner. No data counts as weakest."""
    if not r["runs"]:
        return 2.0
    w = 1.0 - r["rate"]
    if r["mean_rank"] and r["mean_rank"] > 2:
        w += 0.15 * (r["mean_rank"] - 2)
    top = r["competitors"][0]["rate"] if r["competitors"] else 0
    return w + 0.1 * top


def select(rows: list[dict]) -> tuple[list[dict], list[dict], str]:
    """(selected, kept_out, mode). mode 'gaps' when something is weak, else 'defend' (all named well)."""
    weak = [r for r in rows if r["runs"] == 0 or r["rate"] < 1.0 or (r["mean_rank"] or 0) > 2]
    mode = "gaps"
    pool = weak
    if not weak:
        mode, pool = "defend", rows
    pool = sorted(pool, key=weakness, reverse=True)
    return pool[:MAX_QUERIES], [r for r in rows if r not in pool[:MAX_QUERIES]], mode


def load_profiles(raw_dir: Path, urls: list[str], need_key: str | None = None) -> dict[str, dict]:
    """Fetch (and cache under raw/) a compact profile of every url."""
    cache_path = raw_dir / "profiles.json"
    cache = json.loads(cache_path.read_text()) if cache_path.exists() else {}
    todo = [u for u in dict.fromkeys(urls) if u not in cache or cache[u].get("status") != 200
            or (need_key and need_key not in cache[u])]  # failures (and entries from before `need_key` existed) are retried
    if todo:
        with ThreadPoolExecutor(6) as ex:
            for u, p in zip(todo, ex.map(crawl.fetch_profile, todo)):
                cache[u] = p
        raw_dir.mkdir(parents=True, exist_ok=True)
        cache_path.write_text(json.dumps(cache, indent=1, ensure_ascii=False))
    stamp = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(cache_path.stat().st_mtime)) if cache_path.exists() else None
    for p in cache.values():
        if p.get("status") == 200:
            p.setdefault("fetched_at", stamp)
    return {u: cache[u] for u in urls if u in cache}


def pick_urls(row: dict) -> list[str]:
    return [x["url"] for x in row["cited_external"][:PAGES_PER_QUERY]]
