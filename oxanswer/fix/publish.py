"""PUBLISH: a CMS draft goes live only by a named person's click after a green preflight and a dry-run diff.

Three entry points, all through `python -m oxanswer.fix ...` and the workflow runner:
- `dry_run`   publishDraft dryRun:true. Read-only on the site. Stores the diff and the digest in runs/<id>/publish/<act>.json.
              Refused while any preflight row is red.
- `publish`   publishDraft with the digest. Runs only as the workflow's `publish` step, after the human `publish_approve`
              gate. It re-checks the gate in the workflow store (the gate completed, with this action id, this reviewer name
              and this digest), re-runs the preflight, and refuses on any mismatch. The agent never reaches it by itself.
- the reviewer's "what is this based on" is recorded with every publish and sent as `verification` only where the
  collection takes one (publishDraft's own schema says which).
"""
from __future__ import annotations

import json
import re
from pathlib import Path

from .apply import CMS_WRITES_OFF, MCP, _token, cms_writes_allowed, host_of, mcp_url
from .preflight import CMS, CouldNotCheck, preflight, provenance_summary  # noqa: F401  (re-exported)
from .util import now, read_json, run_dir, trace, write_json

GATE_STEP = "publish_approve"
# publishDraft's `verification.basis` enum (the schema's), used only to validate the reviewer's choice early.
BASES = ("own-experience", "linked-job", "documented-source")
DIGEST_RE = re.compile(r'digest["\s:=`*]+([A-Za-z0-9+/=_-]{16,})')


class Refused(SystemExit):
    pass


def _refuse(run_id: str, action_id: str, why: str):
    trace(run_id, "publish", "refused", f"{action_id}: {why}", f"publish/{action_id}.json")
    raise Refused(f"refused: {why}")


def _load(run_id: str, action_id: str):
    rd = run_dir(run_id)
    fx = read_json(rd / "fixes.json")
    d = next((x for x in fx["drafts"] if x["action_id"] == action_id), None)
    if d is None:
        raise SystemExit(f"no draft for action {action_id}")
    return rd, fx, d


def _connect(base: str) -> MCP:
    host = host_of(base)
    token = _token(host)
    if not token:
        raise CouldNotCheck(f"no CMS credential (Keychain mcp-auth:{host})")
    return MCP(mcp_url(base), token, timeout=60)


def _verification(cms: CMS, basis: str, note: str) -> dict | None:
    if not cms.accepts_verification():
        return None
    v = {"basis": basis}
    if basis == "documented-source" and note:
        v["sourceNote"] = note
    return v


def _target(rd: Path, d: dict, action_id: str):
    ap = d.get("apply") or {}
    if ap.get("status") not in ("drafted", "drafted_no_digest") or ap.get("published"):
        raise SystemExit(f"refused: {action_id} has no unpublished CMS draft (apply status: {ap.get('status')}, published: {ap.get('published')})")
    arec = read_json(rd / "apply" / f"{action_id}.json")
    t = arec.get("target") or {}
    return arec["base_url"].rstrip("/"), t["collection"], t["id"]


def dry_run(run_id: str, action_id: str, basis: str = "", note: str = "") -> dict:
    """Fresh preflight, then publishDraft dryRun:true. Returns the stored record (diff text, digest)."""
    rd, fx, d = _load(run_id, action_id)
    base, collection, doc_id = _target(rd, d, action_id)
    pf = preflight(run_id, action_id)
    rec = {"action_id": action_id, "collection": collection, "doc_id": doc_id, "dry_run_at": now(), "preflight_green": pf["all_green"],
           "status": "dry_run_refused", "basis": basis, "note": note}
    if not pf["all_green"]:
        rec["reason"] = "Fix the red fields first: " + ", ".join(pf["red"])
        write_json(rd / "publish" / f"{action_id}.json", rec)
        trace(run_id, "publish", "dry_run_refused", f"{action_id}: {rec['reason']}", f"publish/{action_id}.json")
        return rec
    try:
        c = _connect(base)
        cms = CMS(base, collection, doc_id, mcp=c)
        args = {"collection": collection, "id": doc_id, "dryRun": True}
        v = _verification(cms, basis or "own-experience", note) if basis else None
        if v:
            args["verification"] = v
        r = c.call("publishDraft", args)
        m = DIGEST_RE.search(r["text"])
        rec.update({"diff": r["text"][:60000], "digest": m.group(1) if m else None, "verification_sent": v,
                    "status": "dry_run_ok" if (not r["is_error"] and m) else "dry_run_failed"})
        if r["is_error"] or not m:
            rec["reason"] = "the CMS refused the dry run" if r["is_error"] else "the dry run returned no digest"
    except Exception as e:
        rec.update({"status": "dry_run_failed", "reason": f"{type(e).__name__}: {str(e)[:300]}"})
    write_json(rd / "publish" / f"{action_id}.json", rec)
    trace(run_id, "publish", rec["status"], f"{action_id}: {rec.get('reason') or 'diff ready, digest ' + (rec.get('digest') or '')[:12]}", f"publish/{action_id}.json")
    return rec


def gate_passed(run_id: str, action_id: str, by: str, digest: str) -> str | None:
    """The workflow store says a human completed `publish_approve` for exactly this action, name and digest.
    Returns None when it did, else the reason it did not."""
    store = run_dir(run_id) / "flow" / "store"
    for f in sorted(store.glob("*.json"), reverse=True):
        try:
            w = json.loads(f.read_text())
        except (OSError, ValueError):
            continue
        for s in w.get("steps", []):
            if s.get("id") == GATE_STEP and s.get("state") == "completed":
                r = s.get("result") or {}
                if action_id in (r.get("actions") or []) and r.get("by") == by and r.get("digest") == digest:
                    return None
    return f"the workflow's {GATE_STEP} gate was not approved for {action_id} by {by!r} with this digest"


def publish(run_id: str, action_id: str, by: str, digest: str, basis: str, note: str = "") -> dict:
    by, digest, basis = (by or "").strip(), (digest or "").strip(), (basis or "").strip()
    if not by or by.startswith(("$", "-")):
        _refuse(run_id, action_id, "a named reviewer is required (--by)")
    if not digest or digest.startswith("$"):
        _refuse(run_id, action_id, "no digest from the approved dry run")
    if basis not in BASES:
        _refuse(run_id, action_id, f"'What is this based on' must be one of {', '.join(BASES)}")
    why = gate_passed(run_id, action_id, by, digest)
    if why:
        _refuse(run_id, action_id, why)
    rd, fx, d = _load(run_id, action_id)
    base, collection, doc_id = _target(rd, d, action_id)
    stored = read_json(rd / "publish" / f"{action_id}.json") if (rd / "publish" / f"{action_id}.json").exists() else {}
    if stored.get("digest") != digest or stored.get("status") != "dry_run_ok":
        _refuse(run_id, action_id, "the digest is not the one from the last dry run the reviewer saw")
    if not cms_writes_allowed(base):
        _refuse(run_id, action_id, CMS_WRITES_OFF)
    pf = preflight(run_id, action_id)
    if not pf["all_green"]:
        _refuse(run_id, action_id, "preflight is red again: " + ", ".join(pf["red"]))
    rec = dict(stored, published_by=by, basis=basis, note=note, publish_at=now(), status="publish_failed", published=False)
    try:
        c = _connect(base)
        cms = CMS(base, collection, doc_id, mcp=c)
        args = {"collection": collection, "id": doc_id, "digest": digest}
        v = _verification(cms, basis, note)
        if v:
            args["verification"] = v
        if (stored.get("verification_sent") or None) != v:  # the digest covers `verification`: the dry run must have sent the same
            _refuse(run_id, action_id, "the basis changed since the dry run; run the dry run again")
        r = c.call("publishDraft", args)
        rec["answer"] = r["text"][:4000]
        if r["is_error"]:
            rec["reason"] = "the CMS refused the publish"
        else:
            rec.update({"status": "published", "published": True})
            m = re.search(r"https?://\S+", r["text"])
            rec["live_url"] = m.group(0).rstrip(").,") if m else None
    except Refused:
        raise
    except Exception as e:
        rec["reason"] = f"{type(e).__name__}: {str(e)[:300]}"
    write_json(rd / "publish" / f"{action_id}.json", rec)
    if rec["published"]:
        d["apply"]["published"] = True
        d["publish"] = {"status": "published", "by": by, "at": rec["publish_at"], "digest": digest, "basis": basis, "url": rec.get("live_url")}
        write_json(rd / "fixes.json", fx)
    trace(run_id, "publish", rec["status"], f"{action_id} by {by}: {rec.get('reason') or rec.get('live_url') or 'published'}", f"publish/{action_id}.json")
    return rec
