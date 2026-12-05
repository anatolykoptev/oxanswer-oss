"""oxanswer fix <run_id> [--only ACTION] [--recheck ACTION] [--rebuild-facts]
   oxanswer fix approve <run_id> <action_id> --by NAME   (also: oxanswer approve ...)
   oxanswer fix reject  <run_id> <action_id> --by NAME [--reason TEXT]
   oxanswer fix apply <run_id> <action_id> [--dry-run]   (approved actions only; drafts/branches, never publishes)
   oxanswer fix preflight <run_id> [--action A]   (checklist of every unpublished CMS draft; read-only)
   oxanswer fix publish-dry <run_id> <action_id> --basis B [--note N]   (publishDraft dryRun: diff + digest; read-only)
   oxanswer fix publish <run_id> <action_id> --by NAME --digest D --basis B   (only behind the workflow's publish_approve gate)
   oxanswer fix redraft <run_id> [--actions a,b]   (re-draft after expert-answers.json)
   oxanswer fix needs <run_id>   (write facts-needed.md)
   oxanswer fix eval  (fact-checker eval on the seeded test set)
"""
from __future__ import annotations

import argparse
import sys


def main(argv: list[str]) -> int:
    if argv and argv[0] in ("approve", "reject"):
        p = argparse.ArgumentParser(prog=f"oxanswer {argv[0]}")
        p.add_argument("run_id")
        p.add_argument("action_id")
        p.add_argument("--by", required=True, help="who is deciding")
        p.add_argument("--reason", default="")
        p.add_argument("--accept-gaps", action="store_true", help="approve a verified needs_facts draft as it stands")
        a = p.parse_args(argv[1:])
        from .gate import decide
        d = decide(a.run_id, a.action_id, "approved" if argv[0] == "approve" else "rejected", a.by, a.reason, a.accept_gaps)
        print(f"{a.action_id}: {d['approval']['state']} by {d['approval']['by']} at {d['approval']['at']} (not published; publishing is a human step in the CMS)")
        return 0
    if argv and argv[0] == "apply":
        p = argparse.ArgumentParser(prog="oxanswer fix apply")
        p.add_argument("run_id")
        p.add_argument("action_id")
        p.add_argument("--dry-run", action="store_true", help="build the payload, send nothing")
        a = p.parse_args(argv[1:])
        from .apply import apply
        r = apply(a.run_id, a.action_id, dry_run=a.dry_run)
        print(f"{a.action_id}: {r['status']}" + (f" ({r['reason']})" if r.get("reason") else "") + (f" branch {r['branch']}" if r.get("branch") else "")
              + (f" digest {r['digest']}" if r.get("digest") else "") + "  [nothing published]")
        return 0
    if argv and argv[0] == "preflight":
        p = argparse.ArgumentParser(prog="oxanswer fix preflight")
        p.add_argument("run_id")
        p.add_argument("--action")
        a = p.parse_args(argv[1:])
        from .preflight import preflight, preflight_run
        outs = [preflight(a.run_id, a.action)] if a.action else preflight_run(a.run_id)
        for o in outs:
            print(f"{o['action_id']}: " + ("all green" if o["all_green"] else "red: " + ", ".join(o["red"])))
            for r in o["rows"]:
                print(f"  {r['word']:<15} {r['label']}: {r['reason']}")
        print("[nothing published]")
        return 0
    if argv and argv[0] == "publish-dry":
        p = argparse.ArgumentParser(prog="oxanswer fix publish-dry")
        p.add_argument("run_id")
        p.add_argument("action_id")
        p.add_argument("--basis", default="")
        p.add_argument("--note", default="")
        a = p.parse_args(argv[1:])
        from .publish import dry_run
        r = dry_run(a.run_id, a.action_id, a.basis, a.note)
        print(f"{a.action_id}: {r['status']}" + (f" ({r['reason']})" if r.get("reason") else "") + f" digest {r.get('digest')}  [nothing published]")
        return 0 if r["status"] == "dry_run_ok" else 1
    if argv and argv[0] == "publish":
        p = argparse.ArgumentParser(prog="oxanswer fix publish")
        p.add_argument("run_id")
        p.add_argument("action_id")
        p.add_argument("--by", required=True)
        p.add_argument("--digest", required=True)
        p.add_argument("--basis", required=True)
        p.add_argument("--note", default="")
        a = p.parse_args(argv[1:])
        from .publish import publish
        r = publish(a.run_id, a.action_id, a.by, a.digest, a.basis, a.note)
        print(f"{a.action_id}: {r['status']}" + (f" ({r['reason']})" if r.get("reason") else "") + (f" {r['live_url']}" if r.get("live_url") else ""))
        return 0 if r["published"] else 1
    if argv and argv[0] == "needs":
        from .needs import needs
        print(needs(argv[1]))
        return 0
    if argv and argv[0] == "redraft":
        p = argparse.ArgumentParser(prog="oxanswer fix redraft")
        p.add_argument("run_id")
        p.add_argument("--actions", help="comma-separated action ids (default: the actions the expert answers touch, else every needs_facts draft)")
        a = p.parse_args(argv[1:])
        from .expert import affected_actions
        from .pipeline import run_fix
        from .util import read_json, run_dir
        ids = a.actions.split(",") if a.actions else affected_actions(a.run_id)
        if not ids:
            ids = [d["action_id"] for d in read_json(run_dir(a.run_id) / "fixes.json")["drafts"] if d["status"] == "needs_facts"]
        out = run_fix(a.run_id, ids)
        print(f"redraft {a.run_id}: {', '.join(ids)}")
        for d in out["drafts"]:
            if d["action_id"] in ids:
                print(f"  {d['status']:<11} {d['action_id']:<24} {len(d['claims'])} claims, {d['unverified_count']} unverified, {len(d['questions'])} open questions")
        return 0
    if argv and argv[0] == "eval":
        from .evalset import run_eval
        return run_eval(argv[1:])
    p = argparse.ArgumentParser(prog="oxanswer fix")
    p.add_argument("run_id")
    p.add_argument("--only", help="one action id")
    p.add_argument("--recheck", metavar="ACTION", help="re-run the fact-checker on the current draft file")
    p.add_argument("--rebuild-facts", action="store_true")
    a = p.parse_args(argv)
    from .pipeline import run_fix
    from .recheck import recheck
    if a.recheck:
        d = recheck(a.run_id, a.recheck)
        print(f"{a.recheck}: {d['status']}, {len(d['claims'])} claims, {d['unverified_count']} unverified")
        return 0
    out = run_fix(a.run_id, a.only.split(',') if a.only else None, a.rebuild_facts)
    s = out["summary"]
    print(f"fix {a.run_id}: {s['drafts']} drafts | ready {s['ready']} needs_facts {s['needs_facts']} blocked {s['blocked']} | "
          f"claims verified {s['claims_verified']}, caught+removed {s['claims_caught_and_removed']} | ${s['cost_usd']}")
    for d in out["drafts"]:
        print(f"  {d['status']:<11} {d['action_id']:<28} {d['unverified_count']} unverified  review/{d['action_id']}.md")
    print(f"next: oxanswer approve {a.run_id} <action_id> --by <name>")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
