"""EXPERT INTERVIEW answers as facts.

diagnose writes runs/<id>/interview.json (questions q-NN with action_ids / unblocks_facts); the expert's answers land in
runs/<id>/expert-answers.json as [{question_id, answer, by, at}]. Each answer becomes a fact with
source_kind="expert_interview": ground truth for exactly what it says, nothing beyond it.
"""
from __future__ import annotations

import json
from pathlib import Path

from .util import read_json, run_dir


def _questions(rd: Path) -> dict:
    p = rd / "interview.json"
    if not p.exists():
        return {}
    d = read_json(p)
    qs = d.get("questions", d) if isinstance(d, dict) else d
    return {q.get("id") or q.get("question_id"): q for q in qs if isinstance(q, dict)}


def expert_facts(run_id: str) -> list[dict]:
    rd = run_dir(run_id)
    p = rd / "expert-answers.json"
    if not p.exists():
        return []
    qs = _questions(rd)
    out = []
    for a in read_json(p):
        ans = (a.get("answer") or "").strip()
        qid = a.get("question_id")
        if not ans or not qid:
            continue
        q = qs.get(qid, {})
        qtext = q.get("question") or q.get("text") or ""
        out.append({"id": f"expert:{qid}", "kind": "expert", "source_kind": "expert_interview", "source": qid,
                    "text": (f"Owner interview, answer to \"{qtext}\": {ans}" if qtext else f"Owner interview answer: {ans}"),
                    "source_url": f"interview:{qid}", "section": qtext, "by": a.get("by"), "at": a.get("at"),
                    "action_ids": q.get("action_ids", [])})
    return out


def affected_actions(run_id: str) -> list[str]:
    ids: list[str] = []
    for f in expert_facts(run_id):
        for a in f["action_ids"]:
            if a not in ids:
                ids.append(a)
    return ids


def unanswered(run_id: str, action_id: str) -> list[str]:
    """Ids of interview.json questions that name this action and have no answer yet (they gate `ready`)."""
    rd = run_dir(run_id)
    answered = {f["source"] for f in expert_facts(run_id)}
    return [qid for qid, q in _questions(rd).items() if action_id in q.get("action_ids", []) and qid not in answered]
