"""Wilson interval and the aggregation of answers.jsonl into visibility.json (see CONTRACT.md)."""
from __future__ import annotations

import math
import random
from collections import Counter, defaultdict

from .engines import domain_of
from .parse import competitor_key, is_target, root_domain

Z95 = 1.959964


def wilson(named: int, total: int, z: float = Z95) -> tuple[float, float]:
    """95% Wilson score interval for a binomial proportion. (0, 0) when total == 0."""
    if total == 0:
        return 0.0, 0.0
    p = named / total
    denom = 1 + z * z / total
    centre = (p + z * z / (2 * total)) / denom
    half = z * math.sqrt(p * (1 - p) / total + z * z / (4 * total * total)) / denom
    return max(0.0, centre - half), min(1.0, centre + half)


def cluster_bootstrap(groups: list[tuple[int, int]], reps: int = 2000, seed: int = 0) -> tuple[float, float]:
    """95% percentile interval of the pooled rate, resampling whole QUESTIONS with replacement.
    groups = [(named, total)] per question. Answers to one question are correlated (same page, same
    competitors), so this is wider than Wilson and is the honest one when questions are few."""
    groups = [g for g in groups if g[1]]
    if not groups:
        return 0.0, 0.0
    rng = random.Random(seed)
    rates = []
    for _ in range(reps):
        pick = [groups[rng.randrange(len(groups))] for _ in groups]
        rates.append(sum(g[0] for g in pick) / sum(g[1] for g in pick))
    rates.sort()
    return rates[int(0.025 * reps)], rates[int(0.975 * reps) - 1]


def rate_block(named: int, total: int, groups: list[tuple[int, int]] | None = None) -> dict:
    lo, hi = wilson(named, total)
    out = {"named": named, "total": total, "rate": round(named / total, 4) if total else 0.0,
           "ci_low": round(lo, 4), "ci_high": round(hi, 4)}
    if groups is not None:
        blo, bhi = cluster_bootstrap(groups)
        out.update({"boot_ci_low": round(blo, 4), "boot_ci_high": round(bhi, 4)})
    return out


def _by_question(rows: list[dict]) -> list[tuple[int, int]]:
    g: dict[str, list[int]] = defaultdict(lambda: [0, 0])
    for a in rows:
        g[a["query_id"]][0] += a["target_named"]
        g[a["query_id"]][1] += 1
    return [(n, t) for n, t in g.values()]


def _competitors(answers: list[dict], biz: dict) -> dict[str, dict]:
    """key -> {name, idx:set(answer idx), engines:set} for every non-target business, once per answer.

    One business is one entry however the answers spell it: names are merged on name_key, and names
    that share a domain are merged too (union-find). The display name is the most frequent spelling."""
    parent: dict[str, str] = {}

    def find(x: str) -> str:
        parent.setdefault(x, x)
        while parent[x] != x:
            parent[x] = parent[parent[x]]
            x = parent[x]
        return x

    rows = []  # (answer idx, engine, name, name key)
    for i, a in enumerate(answers):
        for b in a.get("brand_objects", []):
            if is_target(b, biz):
                continue
            k = competitor_key(b)
            find(k)
            if root_domain(b.get("domain")):
                parent[find(k)] = find("d:" + root_domain(b["domain"]))
            rows.append((i, a["engine"], b["name"], k))
    comp: dict[str, dict] = {}
    names: dict[str, Counter] = defaultdict(Counter)
    for i, engine, name, k in rows:
        root = find(k)
        c = comp.setdefault(root, {"idx": set(), "engines": set()})
        c["idx"].add(i)
        c["engines"].add(engine)
        names[root][name] += 1
    out = {}
    for root, c in comp.items():
        c["name"] = min(names[root].items(), key=lambda kv: (-kv[1], kv[0]))[0]
        out[competitor_key({"name": c["name"]})] = c
    return out


def aggregate(answers: list[dict], brief: dict, cost_usd: float, models: dict[str, str]) -> dict:
    """answers: answers.jsonl rows, each carrying `brand_objects` ([{name, domain}]) for competitor
    identity. Returns the visibility.json document."""
    biz = brief["business"]
    tn, td = biz["name"], biz["domain"]
    n = len(answers)
    engines = sorted({a["engine"] for a in answers})
    per_engine = {}
    for e in engines:
        rows = [a for a in answers if a["engine"] == e]
        cited = sum(1 for a in rows if any(domain_of(u) == td or domain_of(u).endswith("." + td)
                                           for u in a["cited_urls"]))
        per_engine[e] = {**rate_block(sum(a["target_named"] for a in rows), len(rows), _by_question(rows)),
                         "model": models.get(e), "cited_pages": cited,
                         "cited_rate": round(cited / len(rows), 4) if rows else 0.0}
    comp = _competitors(answers, biz)
    competitors = sorted(
        ({"name": c["name"], "key": k, "rate": round(len(c["idx"]) / n, 4) if n else 0.0,
          "engines": sorted(c["engines"])} for k, c in comp.items()),
        key=lambda x: (-x["rate"], x["name"]))
    per_query = []
    for q in brief["queries"]:
        idx = [i for i, a in enumerate(answers) if a["query_id"] == q["id"]]
        top = Counter()
        for k, c in comp.items():
            hits = len(c["idx"] & set(idx))
            if hits:
                top[k] = hits
        per_query.append({
            "query_id": q["id"], "text": q["text"],
            **rate_block(sum(answers[i]["target_named"] for i in idx), len(idx)),
            "top_competitors": [{"name": comp[k]["name"], "rate": round(h / len(idx), 4)}
                                for k, h in top.most_common(5)]})
    domains = Counter(domain_of(u) for a in answers for u in a["cited_urls"])
    return {
        "protocol": "API: DataForSEO llm_responses/live, web search on, fresh call per run",
        "location": brief.get("location"),
        "target": {"name": tn, "domain": td},
        "runs_per_query": brief.get("runs_per_query"),
        "models": models,
        "overall": rate_block(sum(a["target_named"] for a in answers), n, _by_question(answers)),
        "per_engine": per_engine,
        "per_query": per_query,
        "competitors": competitors[:25],
        "cited_domains": [{"domain": d, "count": c} for d, c in domains.most_common(30)],
        "cost_usd": round(cost_usd, 4),
        "note": "ci_* = 95% Wilson interval treating every answer as independent (too narrow: answers to one "
                "question are correlated). boot_ci_* = 95% cluster-bootstrap interval resampling questions "
                "(2000 reps, seed 0); prefer it. One answer is not evidence.",
    }
