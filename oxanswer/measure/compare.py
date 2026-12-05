"""`python -m oxanswer.measure.compare <baseline_run_id> <later_run_id>`: did the visibility move by
more than the measurement noise? Reads the two runs' visibility.json, writes runs/<later>/comparison.json.
Files only: no engine call, no model call, $0.

The comparison (`compare`) is a pure function of two visibility documents.

How the noise is judged:
  * Each side gets a Wilson interval at its EFFECTIVE sample size, n_eff = total / design effect. Answers to
    one question are correlated (same page, same competitors), so 30 answers to 15 questions carry less
    information than 30 independent answers. The design effect is estimated from the cluster bootstrap that
    measure already stored (boot_ci_*, resampling whole questions): deff = (bootstrap width / Wilson width)^2.
  * The bootstrap interval itself is never compared. A percentile bootstrap collapses to [0, 0] when nothing
    was named, and "from nothing to something" is the main case. Wilson at n_eff never collapses.
  * The verdict is interval non-overlap: later above baseline's upper end, or below its lower end. That is
    stricter than a 95% test on the difference (two 95% intervals that just touch correspond to roughly 99%),
    so `outside_noise_*` is a claim that can be shown on a chart and `within_noise` means "cannot say".
  * A single question is one cluster, so a per-question block gets plain Wilson on its own answers.
"""
from __future__ import annotations

import argparse
import re
import sys

from oxanswer.common import read_json, run_dir, trace, write_json

from .stats import wilson

STAGE = "measure"

# Smallest EFFECTIVE sample (answers / design effect, each side) at which a verdict is allowed.
# Wilson 0/n against 50% only separates from n = 11 (n = 10: [0, .278] vs [.237, .763] overlap), and
# 25% against 75% from n = 16. Below 11 every real move up to 0 -> 50% would read "within_noise", so the
# honest answer is too_few_runs. A 30-answer engine at the largest design effect it can have (2, two
# answers per question) is still 15, so a bootstrap wobble cannot flip an engine to too_few_runs.
MIN_EFFECTIVE_N = 11

UP, DOWN, NOISE, FEW = "outside_noise_up", "outside_noise_down", "within_noise", "too_few_runs"

METHOD = ("Wilson 95% interval at effective n = answers / design effect (design effect from the stored "
          "question-level cluster bootstrap, clamped to [1, answers per question]); a verdict needs both sides "
          f"at effective n >= {MIN_EFFECTIVE_N}; outside_noise = the two intervals do not overlap. "
          "A single question is one cluster: plain Wilson on its answers.")

_RUN_ID = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]*$")


def _design_effect(block: dict, per_query_n: int) -> float:
    """deff of a pooled block (overall or one engine), in [1, answers per question]. No stored cluster
    bootstrap -> the cap (answers fully correlated within a question), never 1."""
    total = block["total"]
    cap = max(1.0, total / per_query_n) if per_query_n else float(max(total, 1))
    if "boot_ci_low" not in block or "boot_ci_high" not in block or not total:
        return cap
    lo, hi = wilson(block["named"], total)
    if hi - lo <= 0:
        return cap
    deff = ((block["boot_ci_high"] - block["boot_ci_low"]) / (hi - lo)) ** 2
    return min(max(deff, 1.0), cap)


def _side(block: dict, deff: float) -> dict:
    named, total = block["named"], block["total"]
    n_eff = total / deff if total else 0.0
    lo, hi = wilson(named / total * n_eff, n_eff) if total else (0.0, 0.0)
    return {"named": named, "total": total,
            "rate": round(named / total, 4) if total else 0.0,
            "ci_low": round(lo, 4), "ci_high": round(hi, 4), "effective_n": round(n_eff, 1)}


def _verdict(base: dict, later: dict) -> str:
    if min(base["effective_n"], later["effective_n"]) < MIN_EFFECTIVE_N:
        return FEW
    # Mutation: `>`/`<` -> `>=`/`<=`, or the two branches swapped, or the floor test removed; the
    # per-verdict tests in tests/test_compare.py go red.
    if later["ci_low"] > base["ci_high"]:
        return UP
    if later["ci_high"] < base["ci_low"]:
        return DOWN
    return NOISE


def _block(base: dict, later: dict, deff: float | None) -> dict:
    """deff None = per-question block (plain Wilson on the answers)."""
    d = 1.0 if deff is None else deff
    b, a = _side(base, d), _side(later, d)
    out = {"verdict": _verdict(b, a), "baseline": b, "later": a, "change": round(a["rate"] - b["rate"], 4)}
    if deff is not None:
        out["design_effect"] = round(deff, 2)
    return out


def compare(baseline: dict, later: dict) -> dict:
    """Two visibility.json documents of the SAME question set -> per overall, per engine, per question:
    the change in rate, both intervals and a verdict. Raises ValueError when the question sets differ
    (the runs are not comparable)."""
    bq = {q["query_id"]: q for q in baseline.get("per_query", [])}
    lq = {q["query_id"]: q for q in later.get("per_query", [])}
    if set(bq) != set(lq):
        raise ValueError("the two runs asked different questions; a before/after needs the same set "
                         f"(only in baseline: {sorted(set(bq) - set(lq))}, only in later: {sorted(set(lq) - set(bq))})")

    def pooled(b: dict, a: dict) -> dict:
        # One shared design effect per block (the larger of the two sides), so a side with nothing named
        # (bootstrap width 0) is not judged on a narrower interval than the side it is compared with.
        deff = max(_design_effect(b, len(bq)), _design_effect(a, len(lq)))
        return _block(b, a, deff)

    engines = sorted(set(baseline["per_engine"]) & set(later["per_engine"]))
    return {
        "method": METHOD,
        "min_effective_n": MIN_EFFECTIVE_N,
        "overall": pooled(baseline["overall"], later["overall"]),
        "per_engine": {e: pooled(baseline["per_engine"][e], later["per_engine"][e]) for e in engines},
        "engines_not_compared": sorted(set(baseline["per_engine"]) ^ set(later["per_engine"])),
        "per_query": [{"query_id": qid, "text": lq[qid].get("text", ""), **_block(bq[qid], lq[qid], None)}
                      for qid in (q["query_id"] for q in later.get("per_query", []))],
    }


def compare_runs(baseline_id: str, later_id: str) -> dict:
    for rid in (baseline_id, later_id):
        if not _RUN_ID.match(rid):
            raise SystemExit(f"not a run id: {rid!r}")
    if baseline_id == later_id:
        raise SystemExit("baseline and later are the same run")
    bd, ld = run_dir(baseline_id), run_dir(later_id)
    try:
        result = compare(read_json(bd / "visibility.json"), read_json(ld / "visibility.json"))
    except (ValueError, FileNotFoundError) as e:
        raise SystemExit(f"cannot compare {baseline_id} with {later_id}: {e}")
    result = {"baseline_run": baseline_id, "later_run": later_id, **result}
    write_json(ld / "comparison.json", result)
    o = result["overall"]
    # step "done": a terminal line, which the panel does not read as "the agent is working now".
    trace(ld, STAGE, "done", "compare",
          f"re-measure vs {baseline_id}: {o['baseline']['named']} -> {o['later']['named']} of {o['later']['total']}, "
          f"{o['verdict']}; $0", "visibility.json", 0.0)
    return result


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="oxanswer.measure.compare")
    ap.add_argument("baseline_run_id")
    ap.add_argument("later_run_id")
    a = ap.parse_args(argv)
    r = compare_runs(a.baseline_run_id, a.later_run_id)
    o = r["overall"]
    print(f"overall {o['baseline']['named']} -> {o['later']['named']} of {o['later']['total']}: {o['verdict']}")
    for e, b in r["per_engine"].items():
        print(f"  {e}: {b['baseline']['named']} -> {b['later']['named']} of {b['later']['total']}: {b['verdict']}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
