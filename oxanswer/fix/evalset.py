"""Fact-checker eval: seeded drafts mix TRUE claims (controls) with planted FALSE ones.

Scores catch rate (planted false sentence flagged) AND false rejections (true sentence flagged), so a
checker that rejects everything scores badly. Ground truth is the facts.json of a real run (the live site plus
the owner's stated facts); the seeds are written by hand against it and live in `eval/seeds/<name>.json`, one file
per business:

    {"label": "oxdrum", "ruleset": "oxdrum.com", "default_run": "<run id>",
     "drafts": {"<draft name>": [{"text": "...", "planted": null | "<false-claim category>"}]}}

Every file in that folder is evaluated; a draft whose name starts with `hard` counts as hard. Seeds written
against a business whose data is private are simply absent from a copy of the repo.
"""
from __future__ import annotations

import json
import os
import sys
import time
from collections import defaultdict
from pathlib import Path

from .facts import load_facts
from .factcheck import check_text
from .retrieve import Index
from oxanswer.common import REPO_ROOT
from oxanswer.common import models
from .util import now

SEEDS_DIR = REPO_ROOT / "eval" / "seeds"


def load_seed_sets(seeds_dir: Path = SEEDS_DIR) -> list[dict]:
    """Every `<seeds_dir>/*.json` seed file, drafts as (text,) for a true sentence and (text, category) for a planted false one."""
    sets = []
    for p in sorted(seeds_dir.glob("*.json")):
        d = json.loads(p.read_text())
        d["drafts"] = {n: [(s["text"], s["planted"]) if s["planted"] else (s["text"],) for s in ss] for n, ss in d["drafts"].items()}
        sets.append(d)
    return sets


def eval_one(label: str, drafts: dict, run_id: str, ruleset_name: str) -> dict:
    from concurrent.futures import ThreadPoolExecutor

    from .rules import ruleset_for
    from oxanswer.common import read_json, run_dir
    facts = load_facts(run_id)
    index = Index(facts["facts"])
    known = {u.rstrip("/") for u in facts["source_urls"]}
    # the rules come from the company record by the brief's domain (a run without a brief: by the set's domain)
    brief_path = run_dir(run_id) / "brief.json"
    rules = ruleset_for(read_json(brief_path) if brief_path.exists() else {"business": {"domain": ruleset_name}})
    t0 = time.monotonic()

    pn = (rules.partner_names or [None])[0]

    def one(item):
        name, ss = item
        ss = [s for s in ss if pn or "{PARTNER}" not in s[0]]  # no partner name known on this host: that seed is skipped
        ss = [(s[0].replace("{PARTNER}", pn or ""),) + tuple(s[1:]) for s in ss]
        md = "# " + name + "\n\n" + "\n".join(s[0] for s in ss) + "\n"
        chk = check_text(md, index, known, facts["base_url"], rules)
        out = []
        for i, s in enumerate(ss):
            ln = 2 + i
            claims = [c for c in chk["claims"] if any(u["idx"] == c["sentence_idx"] and u["line"] == ln for u in chk["units"])]
            flagged = [c for c in claims if not c["verified"]]
            out.append({"business": label, "draft": name, "difficulty": "hard" if name.startswith("hard") else "easy",
                        "text": s[0].replace(pn, "{PARTNER}") if pn else s[0], "planted": s[1] if len(s) > 1 else None, "claims": len(claims), "flagged": bool(flagged),
                        "layer": ("deterministic" if any(c["check_note"].startswith(("DETERMINISTIC", "RULE")) for c in flagged) else "verifier") if flagged else None,
                        "verdicts": [c["verdict"] for c in flagged], "notes": [(c["check_note"][:160].replace(pn, "{PARTNER}") if pn else c["check_note"][:160]) for c in flagged]})
        return out, chk["cost_usd"]

    with ThreadPoolExecutor(4) as ex:
        res = list(ex.map(one, drafts.items()))
    rows = [r for rs, _ in res for r in rs]
    return {"rows": rows, "cost": sum(c for _, c in res), "seconds": time.monotonic() - t0,
            "ground_truth": f"{len(facts['facts'])} facts of run {run_id} ({facts['base_url']}, live site + owner docs)"}


def summarize(rows: list[dict]) -> dict:
    planted = [r for r in rows if r["planted"]]
    true = [r for r in rows if not r["planted"]]
    caught = [r for r in planted if r["flagged"]]
    false_rej = [r for r in true if r["flagged"]]
    tp, fp = len(caught), len(false_rej)
    prec = tp / (tp + fp) if tp + fp else 0.0
    rec = tp / len(planted) if planted else 0.0

    def stats(sel):
        pl = [r for r in sel if r["planted"]]
        tr = [r for r in sel if not r["planted"]]
        return {"planted": len(pl), "caught": sum(r["flagged"] for r in pl), "true": len(tr), "false_rejections": sum(r["flagged"] for r in tr)}
    cats = defaultdict(lambda: [0, 0])
    for r in planted:
        cats[r["planted"]][1] += 1
        cats[r["planted"]][0] += r["flagged"]
    return {"n_sentences": len(rows), "n_planted_false": len(planted), "n_true": len(true),
            "catch_rate": round(rec, 3), "caught": tp, "missed": len(planted) - tp,
            "false_rejection_rate": round(fp / len(true), 3) if true else 0.0, "false_rejections": fp,
            "precision": round(prec, 3), "f1": round(2 * prec * rec / (prec + rec), 3) if prec + rec else 0.0,
            "baseline_reject_everything": {"catch_rate": 1.0, "false_rejection_rate": 1.0, "precision": round(len(planted) / len(rows), 3)},
            "by_difficulty": {d: stats([r for r in rows if r["difficulty"] == d]) for d in ("easy", "hard")},
            "by_category": {k: {"caught": v[0], "total": v[1]} for k, v in sorted(cats.items())},
            "caught_by_layer": {"deterministic": sum(r["layer"] == "deterministic" for r in caught),
                                "verifier": sum(r["layer"] == "verifier" for r in caught)},
            "missed_items": [{"text": r["text"], "category": r["planted"], "claims_extracted": r["claims"]} for r in planted if not r["flagged"]],
            "false_rejection_items": [{"text": r["text"], "notes": r["notes"]} for r in false_rej]}


def run_eval(argv: list[str]) -> int:
    os.environ["OXANSWER_NO_LLM_TRACE"] = "1"  # the eval reads real runs as ground truth; it must not write into their traces
    sets = load_seed_sets()
    if not sets:
        print(f"no seed files in {SEEDS_DIR}", file=sys.stderr)
        return 2
    run_of = dict(a.split("=", 1) for a in argv if "=" in a)  # `<label>=<run id>` picks the ground-truth run of a seed set
    runs = [(s["label"], s["drafts"], run_of.get(s["label"], s["default_run"]), s["ruleset"]) for s in sets]
    print("seed sets:", ", ".join(f"{s['label']} -> run {run_of.get(s['label'], s['default_run'])}" for s in sets))
    out = {"generated_at": now(), "models": {r: models.tag(r) for r in ("extractor", "verifier")},
           "design": "hand-written seed drafts; every sentence labelled TRUE (a fact on the live site or in the owner's docs) or "
                     "planted FALSE; checker = claim extractor + separate strict verifier + deterministic number/price/phone/hour/"
                     "link checks + per-business owner rules. True controls measure false rejections, so rejecting everything scores badly.",
           "businesses": {}}
    allrows, cost = [], 0.0
    t_start = time.monotonic()
    for label, drafts, rid, rs in runs:
        r = eval_one(label, drafts, rid, rs)
        allrows += r["rows"]
        cost += r["cost"]
        out["businesses"][label] = {"ground_truth": r["ground_truth"], **summarize(r["rows"]), "cost_usd": round(r["cost"], 4)}
        sm = out["businesses"][label]
        print(f"{label}: catch {sm['caught']}/{sm['n_planted_false']} ({sm['catch_rate']:.0%}) | false rejections {sm['false_rejections']}/{sm['n_true']} "
              f"({sm['false_rejection_rate']:.0%}) | precision {sm['precision']:.0%} | hard {sm['by_difficulty']['hard']}")
        for m in sm["missed_items"]:
            print("  MISSED:", m["text"])
        for m in sm["false_rejection_items"]:
            print("  FALSE REJECT:", m["text"], "|", m["notes"][:1])
    out["overall"] = {k: v for k, v in summarize(allrows).items() if k not in ("by_category",)}
    out["overall"]["cost_usd"] = round(cost, 4)
    out["overall"]["wall_seconds"] = round(time.monotonic() - t_start)
    out["by_category"] = summarize(allrows)["by_category"]
    out["rows"] = allrows
    d = REPO_ROOT / "eval"
    d.mkdir(exist_ok=True)
    (d / ("factcheck_results.extractor-%s.verifier-%s.json" % (models.tag("extractor").replace(":", "-"), models.tag("verifier").replace(":", "-")))).write_text(json.dumps(out, indent=1, ensure_ascii=False) + "\n")
    o = out["overall"]
    print(f"OVERALL: catch {o['caught']}/{o['n_planted_false']} ({o['catch_rate']:.0%}) | false rejections {o['false_rejections']}/{o['n_true']} "
          f"({o['false_rejection_rate']:.0%}) | precision {o['precision']:.0%} | F1 {o['f1']} | ${cost:.2f}")
    return 0
