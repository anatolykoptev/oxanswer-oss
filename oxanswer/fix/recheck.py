"""Re-run the fact-checker on a draft file a human edited (e.g. after the client answered questions)."""
from __future__ import annotations

from .expert import expert_facts
from .facts import load_facts
from oxanswer.diagnose.partners import HUMAN_CHANNEL_REASON, is_human_channel
from .pipeline import _bad, _review, sha
from .factcheck import check_text
from .retrieve import Index
from .rules import ruleset_for
from .util import now, read_json, run_dir, trace, write_json
from .writer import ai_tells


def recheck(run_id: str, action_id: str) -> dict:
    rd = run_dir(run_id)
    fx = read_json(rd / "fixes.json")
    d = next(x for x in fx["drafts"] if x["action_id"] == action_id)
    diag = read_json(rd / "diagnosis.json") if (rd / "diagnosis.json").exists() else {}
    if is_human_channel(next((a for a in diag.get("actions", []) if a["id"] == action_id), {})):
        # a placeholder, not a draft: an edit cannot make it ready (answers are written per thread by a person)
        d["status"], d["blocked_reason"] = "blocked", HUMAN_CHANNEL_REASON
        write_json(rd / "fixes.json", fx)
        trace(run_id, "gate", "human_channel", f"{action_id}: {HUMAN_CHANNEL_REASON}", d["review_path"])
        return d
    facts = load_facts(run_id)
    index = Index(facts["facts"] + expert_facts(run_id))
    known = {u.rstrip("/") for u in facts["source_urls"]}
    md = (rd / d["path"]).read_text()
    brief = read_json(rd / "brief.json") if (rd / "brief.json").exists() else {}
    rules = ruleset_for(brief, facts["base_url"])
    index.built_at = facts.get("built_at")
    chk = check_text(md, index, known, facts["base_url"], rules, reread=True)
    d["claims"], d["unverified_count"] = chk["claims"], len(_bad(chk["claims"]))
    d["sha256"], d["ai_tells"], d["checked_at"] = sha(md), ai_tells(md, rules.no_em_dash), now()
    d["approval"] = {"state": "pending", "by": None, "at": None}
    d["cost_usd"] = round(d.get("cost_usd", 0) + chk["cost_usd"], 5)
    d["status"] = "ready" if d["unverified_count"] == 0 and not rules.hits(md, index.blob) else "blocked"
    if d["status"] == "ready":
        d["questions"], d["blocked_reason"] = [], None
    else:
        d["blocked_reason"] = "claims unverified after edit"
    (rd / d["review_path"]).write_text(_review(run_id, d, None, md))
    write_json(rd / "fixes.json", fx)
    trace(run_id, "gate", d["status"], f"{action_id} rechecked after edit: {d['unverified_count']} unverified", d["review_path"], chk["cost_usd"])
    return d
