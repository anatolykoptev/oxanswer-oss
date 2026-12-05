"""`oxanswer measure <run_id>`: ask every engine every query runs_per_query times, parse the answers,
write answers.jsonl + visibility.json. Raw responses are cached, so a rerun costs $0."""
from __future__ import annotations

import argparse
import fcntl
import os
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import anthropic
import httpx

from oxanswer.common import (llm_log, anthropic_key, append_jsonl, dataforseo_auth, read_json, run_dir,
                             timed, trace, write_json)

from oxanswer.common import models as llm_models

from . import engines as eng
from .parse import PARSE_MODEL, extract_brands, locate_target
from .stats import aggregate

STAGE = "measure"
DAILY_CAP = float(os.environ.get("OXANSWER_DAILY_CAP", "35"))
WORKERS = 6


def measure(run_id: str, workers: int = WORKERS, dry_run: bool = False) -> dict:
    """One measure at a time per run: a second caller blocks until the first finishes, then reads the
    cache for free (two concurrent runs once double-paid ~$1 for the same calls)."""
    rd = run_dir(run_id)
    llm_log.bind(rd, STAGE)
    with open(rd / ".measure.lock", "w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        return _measure(run_id, rd, workers, dry_run)


def _measure(run_id: str, rd, workers: int, dry_run: bool) -> dict:
    brief = read_json(rd / "brief.json")
    biz, raw_dir = brief["business"], rd / "raw"
    location = brief.get("location")
    models = {e: brief.get("models", {}).get(e, eng.ENGINES[e]["model"]) for e in brief["engines"]}
    jobs = [(q, e, r) for q in brief["queries"] for e in brief["engines"]
            for r in range(1, brief["runs_per_query"] + 1)]
    ledger = eng.Ledger(run_id, brief.get("budget_usd", DAILY_CAP), DAILY_CAP)
    if dry_run:
        uncached = [j for j in jobs if not (raw_dir / f"{eng.cache_key(j[1], eng.request_body(j[1], models[j[1]], j[0]['text'], j[2], location))}.json").exists()]
        est = sum(eng.ENGINES[j[1]]["est_usd"] for j in uncached)
        print(f"{len(jobs)} calls, {len(uncached)} uncached, ~${est:.2f} estimated")
        return {}
    trace(rd, STAGE, "start", "measure", f"{len(jobs)} calls: {len(brief['queries'])} queries x "
          f"{len(brief['engines'])} engines x {brief['runs_per_query']} runs; models {models}; "
          f"daily cap ${DAILY_CAP:.2f}", inputs_ref="brief.json")
    if eng.cache_only() and llm_models.provider("parse") != "local":
        raise SystemExit("cache-only run refuses the Anthropic parse role: set OXANSWER_PROVIDER=local")
    # cache-only: no DataForSEO client (no key read), no Anthropic client
    http = None if eng.cache_only() else httpx.Client(auth=dataforseo_auth(), timeout=240)
    claude = None if eng.cache_only() else anthropic.Anthropic(api_key=anthropic_key())

    def one(job):
        q, e, r = job
        try:
            with timed() as t:
                raw, cached, key = eng.fetch(e, models[e], q["text"], r, raw_dir, ledger, http, location=location)
            n = eng.normalize(raw)
            if not n["ok"]:
                trace(rd, STAGE, f"call {e} {q['id']} run{r}", "skip", f"task failed: {n['error']}",
                      f"raw/{key}", n["cost_usd"], t.ms)
                return None
            with timed() as tp:
                parsed = extract_brands(n["text"], q["text"], raw_dir, claude)
            named, rank = locate_target(parsed["brands"], n["text"], biz)
            trace(rd, STAGE, f"call {e} {q['id']} run{r}", "cache hit" if cached else "paid call",
                  f"model {n['model']}; target_named={named} rank={rank}; {len(parsed['brands'])} brands "
                  f"({PARSE_MODEL} {'cached' if parsed['cached'] else 'parsed'})",
                  f"raw/{key}", 0.0 if cached else n["cost_usd"], t.ms + tp.ms)
            return {"query_id": q["id"], "engine": e, "model": n["model"], "run": r,
                    "ts": _ts(raw),
                    "text": n["text"], "brands_named": [b["name"] for b in parsed["brands"]],
                    "target_named": named, "target_rank": rank, "cited_urls": n["cited_urls"],
                    "cost_usd": n["cost_usd"],
                    "retrieved_urls": n["retrieved_urls"], "brand_objects": parsed["brands"]}
        except eng.CacheMiss as ex:
            trace(rd, STAGE, f"call {e} {q['id']} run{r}", "skip", f"cache miss: {ex}")
            return None
        except eng.BudgetExceeded as ex:
            trace(rd, STAGE, f"call {e} {q['id']} run{r}", "skip", f"budget: {ex}")
            return None
        except Exception as ex:  # one bad call must not sink the run; rerun resumes from cache
            trace(rd, STAGE, f"call {e} {q['id']} run{r}", "skip", f"error {type(ex).__name__}: {ex}")
            return None

    with ThreadPoolExecutor(workers) as pool:
        results = [r for r in pool.map(one, jobs) if r]
    if http:
        http.close()
    # answers.jsonl keeps the contract fields first; brand_objects is stripped (aggregation input only)
    rows = [{k: v for k, v in r.items() if k != "brand_objects"} for r in results]
    (rd / "answers.jsonl").write_text("")
    for row in rows:
        append_jsonl(rd / "answers.jsonl", row)
    spent = sum(r["cost_usd"] for r in results)  # total cost of these answers, cached or not
    vis = aggregate(results, brief, spent, models)
    write_json(rd / "visibility.json", vis)
    trace(rd, STAGE, "aggregate", "write visibility.json",
          f"{len(results)}/{len(jobs)} answers; overall {vis['overall']['named']}/{vis['overall']['total']} "
          f"named; run cost ${spent:.4f} (cache hits cost $0 this invocation)", "answers.jsonl", spent)
    return vis


def _ts(raw: dict) -> str:
    """The engine's own timestamp of the answer."""
    res = (raw.get("tasks") or [{}])[0].get("result") or [{}]
    return res[0].get("datetime") or ""


def summary(vis: dict) -> str:
    o = vis["overall"]
    lines = [f"{vis['target']['name']}: named in {o['named']}/{o['total']} answers "
             f"({o['rate']:.0%}, Wilson {o['ci_low']:.0%}-{o['ci_high']:.0%}, bootstrap "
             f"{o['boot_ci_low']:.0%}-{o['boot_ci_high']:.0%}), run cost ${vis['cost_usd']:.2f}"]
    for e, b in vis["per_engine"].items():
        lines.append(f"  {e:<11} {b['model']:<20} {b['named']:>3}/{b['total']:<3} {b['rate']:>4.0%}  "
                     f"boot CI {b['boot_ci_low']:.0%}-{b['boot_ci_high']:.0%}  cited site in {b['cited_pages']}")
    lines.append("  top competitors: " + ", ".join(f"{c['name']} {c['rate']:.0%}" for c in vis["competitors"][:6]))
    return "\n".join(lines)


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="oxanswer measure")
    ap.add_argument("run_id")
    ap.add_argument("--dry-run", action="store_true", help="count calls and uncached calls, spend nothing")
    ap.add_argument("--workers", type=int, default=WORKERS)
    ap.add_argument("--cache-only", action="store_true", help="answer only from raw/; a cache miss is skipped, no paid call is made")
    a = ap.parse_args(argv)
    if a.cache_only:
        os.environ["OXANSWER_CACHE_ONLY"] = "1"
    vis = measure(a.run_id, a.workers, a.dry_run)
    if vis:
        print(summary(vis))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
