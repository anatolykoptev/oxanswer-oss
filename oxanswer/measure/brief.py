"""Build brief.json from a domain + questions file, and import an earlier baseline for before/after."""
from __future__ import annotations

import csv
import re
from collections import Counter
from pathlib import Path

from oxanswer.common import read_json, runs_root

from .stats import rate_block

INTENT = {"A": "vendor", "B": "symptom", "G": "vendor"}  # id prefix in the questions file


def parse_questions(paths: Path | list[Path], groups: str | None = None) -> list[dict]:
    """`id<TAB>question[<TAB>page]` lines (# comments skipped), or one plain question per line
    (ids Q01...). `groups` keeps only ids starting with one of those letters, e.g. "A"."""
    out = []
    paths = [paths] if isinstance(paths, Path) else paths
    lines = [ln for p in paths for ln in Path(p).read_text().splitlines()]
    for line in lines:
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        parts = line.split("\t")
        if len(parts) >= 2 and re.fullmatch(r"[A-Z]\d{2}", parts[0]):
            out.append({"id": parts[0], "text": parts[1].strip(), "intent": INTENT.get(parts[0][0], "vendor"),
                        **({"target_page": parts[2].strip()} if len(parts) > 2 and parts[2].strip() else {})})
        else:
            out.append({"id": f"Q{len(out) + 1:02d}", "text": line, "intent": "vendor"})
    if groups:
        out = [q for q in out if q["id"][0] in groups]
    return out


def company_queries(domain: str, groups: str | None = None) -> list[dict] | None:
    """The company's question list for future checks (runs/companies/<domain>/queries.json, kept by the
    panel's Queries page), or None when it has none. Same `groups` filter as parse_questions."""
    p = runs_root() / "companies" / domain / "queries.json"
    if not p.is_file():
        return None
    out = [{k: e[k] for k in ("id", "text", "intent", "target_page") if e.get(k)}
           for e in read_json(p).get("queries", [])]
    return [q for q in out if q["id"][0] in groups] if groups else out


def build_brief(domain: str, name: str, city: str, queries: list[dict], services: list[str],
                competitors_hint: list[str], engines: list[str], runs_per_query: int,
                budget_usd: float, aliases: list[str], location: dict) -> dict:
    return {
        "business": {"name": name, "aliases": aliases, "domain": domain, "city": city,
                     "services": services, "facts_source": f"https://{domain}"},
        "location": location,
        "competitors_hint": competitors_hint,
        "queries": queries,
        "engines": engines,
        "runs_per_query": runs_per_query,
        "budget_usd": budget_usd,
    }


def import_baseline(tsv: Path, questions: list[dict], date: str) -> dict:
    """baseline-chatgpt.tsv (one manual ChatGPT-web answer per question) -> historical baseline json."""
    texts = {q["id"]: q["text"] for q in questions}
    rows, extras = [], []
    for r in csv.DictReader(Path(tsv).open(), delimiter="\t"):
        col = {suf: next(k for k in r if k.endswith(suf) and k != "others_named") for suf in ("_named", "_rank", "_cited")}  # `<business>_named` etc.
        named = r[col["_named"]].strip().upper().startswith("Y")
        m = re.match(r"(\d+)/(\d+)", r[col["_rank"]])
        row = {"query_id": r["id"], "named": named,
               "rank": int(m.group(1)) if m else None, "of": int(m.group(2)) if m else None,
               "rank_note": r[col["_rank"]].strip(), "cited_site": r[col["_cited"]].strip().upper().startswith("Y"),
               "others_named": [x.strip() for x in r["others_named"].split(";") if x.strip() not in ("", "-")],
               "sources": [x.strip() for x in r["sources"].split(";") if x.strip()], "note": r["note"].strip()}
        if r["id"] in texts:
            rows.append({**row, "text": texts[r["id"]]})
        else:
            extras.append(row)  # reruns and bonus probes
    def block(sel):
        return rate_block(sum(x["named"] for x in sel), len(sel))
    groups = {g: block([x for x in rows if x["query_id"].startswith(g)]) for g in sorted({x["query_id"][0] for x in rows})}
    return {"date": date, "protocol": "manual app",
            "engine": "chatgpt-web (instant, unpersonalized, manual)", "source": Path(tsv).name,
            "comparability": "One person pasting each question into the ChatGPT app once. Not the same "
                             "protocol as the API measurement (4 engines, repeated runs, location set); "
                             "show it as a separate point, never as one series.",
            "overall": block(rows), "by_group": groups, "per_query": rows, "extras": extras,
            "top_competitors": [{"name": n, "answers": c} for n, c in
                                Counter(n for x in rows for n in x["others_named"]).most_common(10)]}
