"""`oxanswer new-brief --domain D --name N --city C --questions FILE`: create runs/<id>/brief.json."""
from __future__ import annotations

import argparse
from pathlib import Path

import sys

from oxanswer.common import new_run_id, run_dir, write_json
from oxanswer.common.run import company_dir, company_rules, domain_of

from .brief import build_brief, company_queries, import_baseline, parse_questions
from .engines import ENGINES


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="oxanswer new-brief")
    ap.add_argument("--domain", required=True)
    ap.add_argument("--name", required=True, help="business name as customers say it")
    ap.add_argument("--city", required=True)
    ap.add_argument("--questions", required=True, type=Path, nargs="+", help="one or more questions files")
    ap.add_argument("--groups", help="keep question ids starting with these letters, e.g. A")
    ap.add_argument("--aliases", default="", help="semicolon-separated name variants that count as a mention")
    ap.add_argument("--country", default="US", help="ISO code for web_search_country_iso_code")
    ap.add_argument("--search-city", help="web_search_city (default: --city's first word group before a comma)")
    ap.add_argument("--services", default="", help="semicolon-separated")
    ap.add_argument("--competitors", default="", help="semicolon-separated hints")
    ap.add_argument("--engines", default=",".join(ENGINES))
    ap.add_argument("--runs", type=int, default=3, help="runs_per_query")
    ap.add_argument("--budget", type=float, default=7.0, help="budget_usd for this run's measurement")
    ap.add_argument("--slug", help="run id slug (default: domain root)")
    ap.add_argument("--baseline", type=Path, help="baseline TSV to import as a historical baseline")
    ap.add_argument("--baseline-date", default="2026-11-24")
    a = ap.parse_args(argv)
    # The company's own list (panel Queries page) is the one source once it exists; --questions seeds a company that has none.
    queries = company_queries(a.domain, a.groups)
    if queries is None:
        queries = parse_questions(a.questions, a.groups)
    split = lambda s: [x.strip() for x in s.split(";") if x.strip()]
    run_id = new_run_id(a.slug or a.domain.split(".")[0])
    rd = run_dir(run_id, create=True)
    comps = split(a.competitors)
    location = {"country_iso_code": a.country, "city": a.search_city or a.city.split(",")[0],
                "applies_to": [e for e in a.engines.split(",") if ENGINES[e].get("location")]}
    base = None
    if a.baseline:
        base = import_baseline(a.baseline, parse_questions(a.questions[0]), a.baseline_date)
        write_json(rd / f"baseline-{a.baseline_date}.json", base)
        comps = comps or [c["name"] for c in base["top_competitors"][:8]]
    write_json(rd / "brief.json", build_brief(a.domain, a.name, a.city, queries, split(a.services), comps,
                                              a.engines.split(","), a.runs, a.budget, split(a.aliases), location))
    print(_record_note(a.domain), file=sys.stderr)
    print(run_id)
    return 0


def _record_note(domain: str) -> str:
    """Which company record the run's rules will come from (read at run time by this domain), or that there is none."""
    d = domain_of(domain)
    path = company_dir(d) / "company.json" if d else Path("runs/companies/<domain>/company.json")
    block = company_rules(d) if d else {}
    if not block:
        return f"company record: none with rules for {domain!r} -> generic rules (add a `rules` block to {path})"
    return f"company record: {path} -> rules: {', '.join(sorted(block))}"
