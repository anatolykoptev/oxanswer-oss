"""APPROVAL GATE: a human decision recorded in fixes.json + trace. Nothing is ever published from here."""
from __future__ import annotations

import hashlib

from .util import now, read_json, run_dir, trace, write_json


def _load(run_id: str):
    rd = run_dir(run_id)
    fx = read_json(rd / "fixes.json")
    return rd, fx


def decide(run_id: str, action_id: str, state: str, by: str, reason: str = "", accept_gaps: bool = False) -> dict:
    rd, fx = _load(run_id)
    d = next((x for x in fx["drafts"] if x["action_id"] == action_id), None)
    if d is None:
        raise SystemExit(f"no draft for action {action_id} in {run_id}")
    if state == "approved":
        if d["status"] == "needs_facts" and accept_gaps and not d["unverified_count"]:
            pass  # every sentence is verified; the human accepts that the open questions stay open
        elif d["status"] != "ready":
            raise SystemExit(f"refused: {action_id} is '{d['status']}', only 'ready' drafts can be approved"
                             + (f" ({d.get('blocked_reason')})" if d.get("blocked_reason") else
                                f" - answer the client questions, edit the draft and run: oxanswer fix {run_id} --recheck {action_id}"
                                f"{'; or approve the verified text as it stands with --accept-gaps' if d['status'] == 'needs_facts' else ''}"))
        text = (rd / d["path"]).read_text()
        if hashlib.sha256(text.encode()).hexdigest() != d["sha256"]:
            raise SystemExit(f"refused: drafts/{action_id}.md changed after it was fact-checked; run: oxanswer fix {run_id} --recheck {action_id}")
        if d["unverified_count"]:
            raise SystemExit("refused: unverified claims remain")
    d["approval"] = {"state": state, "by": by, "at": now()}
    if state == "approved" and d["status"] == "needs_facts":
        d["approval"]["accepted_open_questions"] = len(d.get("questions", []))
    if reason:
        d["approval"]["reason"] = reason
    write_json(rd / "fixes.json", fx)
    trace(run_id, "approval", state, f"{action_id} {state} by {by}" + (f": {reason}" if reason else ""), "fixes.json")
    return d
