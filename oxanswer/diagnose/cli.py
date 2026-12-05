"""`oxanswer diagnose <run_id> [--skip-bing] [--refresh]` | `oxanswer diagnose --rebuild-offsite <run_id>`"""
from __future__ import annotations

import argparse


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="oxanswer diagnose", description="Why are competitors named and not the business, and what to fix.")
    ap.add_argument("run_id", nargs="?")
    ap.add_argument("--rebuild-offsite", metavar="RUN_ID", help="rebuild sources[] counts and off-site actions from cached answers and stored assessments; no LLM, no network")
    ap.add_argument("--skip-bing", action="store_true", help="skip the site: index heuristic")
    ap.add_argument("--refresh", action="store_true", help="ignore cached crawl/inventory under raw/diagnose/")
    a = ap.parse_args(argv)
    if a.rebuild_offsite:
        from .run import rebuild_offsite
        d = rebuild_offsite(a.rebuild_offsite)
        print(f"diagnosis.json: {len(d['sources'])} sources, {sum(1 for x in d['actions'] if x['kind'] == 'listing')} off-site actions rebuilt, no model or network call")
        return 0
    if not a.run_id:
        ap.error("run_id or --rebuild-offsite RUN_ID required")
    from .run import run
    d = run(a.run_id, skip_bing=a.skip_bing, refresh=a.refresh)
    print(f"diagnosis.json: {len(d['gaps'])} jobs, {len(d['actions'])} actions, cost ${d['analysis']['cost_usd']}")
    for act in d["actions"]:
        print(f"  {act['priority']:>2}. [{act['kind']}] {act['title']}")
    return 0
