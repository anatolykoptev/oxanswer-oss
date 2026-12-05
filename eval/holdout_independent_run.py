"""Run the independent hold-out sets (eval/holdout/*.json, one file per business) through the fact-checker harness.

Uses oxanswer.fix.evalset.eval_one / summarize unchanged; only the drafts differ. Usage (repo root):
    uv run python eval/holdout_independent_run.py [<label>=<run id> ...]
Each file names its default ground-truth run; `<label>=<run id>` overrides it.
"""
from __future__ import annotations

import json
import math
import os
import sys
import time
from pathlib import Path

os.environ["OXANSWER_NO_LLM_TRACE"] = "1"  # the eval reads real runs as ground truth; it must not write into their traces

from oxanswer.common import models  # noqa: E402
from oxanswer.fix import evalset  # noqa: E402

EVAL = Path(__file__).resolve().parent


def wilson(k: int, n: int, z: float = 1.96) -> list[float]:
    if n == 0:
        return [0.0, 1.0]
    p = k / n
    d = 1 + z * z / n
    c = (p + z * z / (2 * n)) / d
    h = z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n)) / d
    return [round(max(0.0, c - h), 3), round(min(1.0, c + h), 3)]


def main(argv: list[str]) -> int:
    files = [json.loads(p.read_text()) for p in sorted((EVAL / "holdout").glob("*.json"))]
    if not files:
        print("no hold-out files in eval/holdout", file=sys.stderr)
        return 2
    run_of = dict(a.split("=", 1) for a in argv if "=" in a)
    runs = [(f["label"], run_of.get(f["label"], f["default_run"]), f["ruleset"], f["drafts"]) for f in files]
    out = {"generated_at": evalset.now(), "models": {r: models.tag(r) for r in ("extractor", "verifier")},
           "set": "eval/holdout/*.json", "businesses": {}}
    allrows = []
    t0 = time.monotonic()
    for label, rid, rs, hold_drafts in runs:
        drafts = {name: [(s["text"], s["planted"]) for s in ss] for name, ss in hold_drafts.items()}
        meta = {s["text"]: s for ss in hold_drafts.values() for s in ss}
        r = evalset.eval_one(label, drafts, rid, rs)
        for row in r["rows"]:
            m = meta[row["text"]]
            row.update({"label": m["label"], "source_url": m["source_url"], "quote": m["quote"]})
        sm = evalset.summarize(r["rows"])
        sm["catch_wilson95"] = wilson(sm["caught"], sm["n_planted_false"])
        sm["false_rejection_wilson95"] = wilson(sm["false_rejections"], sm["n_true"])
        out["businesses"][label] = {"ground_truth": r["ground_truth"], "cost_usd": round(r["cost"], 4), **sm}
        allrows += r["rows"]
        print(f"{label}: caught {sm['caught']}/{sm['n_planted_false']} {sm['catch_wilson95']} | false rejections "
              f"{sm['false_rejections']}/{sm['n_true']} {sm['false_rejection_wilson95']} | ${r['cost']:.3f}")
        for m in sm["missed_items"]:
            print("  MISSED:", m["text"])
        for m in sm["false_rejection_items"]:
            print("  FALSE REJECT:", m["text"], "|", m["notes"][:1])
    ov = evalset.summarize(allrows)
    ov["catch_wilson95"] = wilson(ov["caught"], ov["n_planted_false"])
    ov["false_rejection_wilson95"] = wilson(ov["false_rejections"], ov["n_true"])
    ov["cost_usd"] = round(sum(b["cost_usd"] for b in out["businesses"].values()), 4)
    ov["wall_seconds"] = round(time.monotonic() - t0)
    out["overall"] = {k: v for k, v in ov.items() if k != "by_category"}
    out["by_category"] = ov["by_category"]
    out["rows"] = allrows
    (EVAL / "holdout_independent_results.json").write_text(json.dumps(out, indent=1, ensure_ascii=False) + "\n")
    print(f"OVERALL: caught {ov['caught']}/{ov['n_planted_false']} {ov['catch_wilson95']} | false rejections "
          f"{ov['false_rejections']}/{ov['n_true']} {ov['false_rejection_wilson95']} | ${ov['cost_usd']}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
