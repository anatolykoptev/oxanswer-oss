"""`python -m oxanswer.measure.reaggregate <run_id>`: rebuild visibility.json from answers.jsonl and the
cached brand extractions in raw/. Aggregation only: no engine call, no model call, $0. A missing
extraction is an error, never a silent gap."""
from __future__ import annotations

import argparse
import json
import sys

from oxanswer.common import read_json, run_dir, trace, write_json

from .parse import cached_brands
from .stats import aggregate

STAGE = "measure"


def reaggregate(run_id: str) -> dict:
    rd = run_dir(run_id)
    brief, old = read_json(rd / "brief.json"), read_json(rd / "visibility.json")
    text_of = {q["id"]: q["text"] for q in brief["queries"]}
    rows = [json.loads(ln) for ln in (rd / "answers.jsonl").read_text().splitlines() if ln.strip()]
    for r in rows:
        hit = cached_brands(r["text"], text_of[r["query_id"]], rd / "raw")
        if hit is None:
            raise SystemExit(f"no cached brand extraction for {r['query_id']} {r['engine']} run {r['run']}: "
                             "reaggregate never calls a model")
        r["brand_objects"] = hit["brands"]
    vis = aggregate(rows, brief, old.get("cost_usd", 0.0), old.get("models", {}))
    write_json(rd / "visibility.json", vis)
    trace(rd, STAGE, "reaggregate", "rewrite visibility.json",
          f"{len(rows)} answers re-aggregated from cache, {len(vis['competitors'])} competitors; $0", "answers.jsonl", 0.0)
    return vis


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="oxanswer.measure.reaggregate")
    ap.add_argument("run_id")
    a = ap.parse_args(argv)
    vis = reaggregate(a.run_id)
    print(f"{len(vis['competitors'])} competitors; top: " + ", ".join(f"{c['name']} {c['rate']:.1%}" for c in vis["competitors"][:5]))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
