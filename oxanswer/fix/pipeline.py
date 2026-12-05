"""FIX stage: diagnosis.json actions -> fact-checked drafts + fixes.json + review files. Nothing is published."""
from __future__ import annotations

import difflib
import hashlib
import json
import re
import time
from concurrent.futures import ThreadPoolExecutor

from oxanswer.common import models
from oxanswer.diagnose.partners import HUMAN_CHANNEL_REASON, is_human_channel
from . import util
from .factcheck import _LINK, _norm_text, attach_provenance, carry_forward, check_text, drop_units
from .expert import expert_facts, unanswered
from .facts import build_facts, load_facts
from .humanize import humanize_draft, restate_after
from .retrieve import Index
from .rules import ruleset_for
from .util import now, read_json, run_dir, trace, write_json
from .writer import ai_tells, open_questions, rewrite, write_page

MAX_ROUNDS = 2


def sha(text: str) -> str:
    return hashlib.sha256(text.encode()).hexdigest()


def _delink(md: str, known: set[str], base: str) -> tuple[str, list[str]]:
    removed = []

    def sub(m):
        url = m.group(2).strip()
        full = url if url.startswith("http") else base.rstrip("/") + "/" + url.lstrip("/")
        if full.rstrip("/") in known or url.rstrip("/") in known:
            return m.group(0)
        removed.append(url)
        return m.group(1)
    return _LINK.sub(sub, md), removed


def _bad(claims: list[dict]) -> list[dict]:
    return [c for c in claims if not c["verified"]]


def _gap_for(action: dict, gaps: list[dict]) -> dict | None:
    job = (action.get("job") or "").strip().lower()
    for g in gaps:
        if (g.get("job") or "").strip().lower() == job:
            return g
    for g in gaps:  # fall back: action title overlaps the gap job
        if job and (job in (g.get("job") or "").lower() or (g.get("job") or "").lower() in job):
            return g
    return None


def _existing_page(index: Index, url: str | None) -> list[dict]:
    if not url:
        return []
    u = url.rstrip("/")
    return [f for f in index.facts if f["kind"] == "page" and f["source_url"].rstrip("/") == u]


def check_and_repair(run_id: str, md: str, index: Index, known: set[str], base: str, query: str,
                     action_id: str, rules, allow_rewrite: bool = True) -> dict:
    """Check; rewrite flagged sentences (<= MAX_ROUNDS); finally drop anything still unverified."""
    cost, questions, first_bad, rounds = 0.0, [], None, 0
    md, bad_links = _delink(md, known, base)
    chk = check_text(md, index, known, base, rules, reread=True)
    cost += chk["cost_usd"]
    first_bad = _bad(chk["claims"])
    first_claims = list(chk["claims"])
    trace(run_id, "factcheck", "round0", f"{action_id}: {len(chk['claims'])} claims, {len(first_bad)} unverified",
          f"drafts/{action_id}.md", chk["cost_usd"])
    while _bad(chk["claims"]) and rounds < MAX_ROUNDS and allow_rewrite:
        rounds += 1
        md, qs, c = rewrite(md, _bad(chk["claims"]), index, query, rules.writer_notes)
        questions += qs
        cost += c
        md, _ = _delink(md, known, base)
        chk = check_text(md, index, known, base, rules, reread=True)
        cost += chk["cost_usd"]
        trace(run_id, "factcheck", f"round{rounds}", f"{action_id}: {len(_bad(chk['claims']))} still unverified after rewrite",
              f"drafts/{action_id}.md", chk["cost_usd"] + c)
    dropped = 0
    for _pass in range(4):
        if not _bad(chk["claims"]):
            break
        idxs = {c["sentence_idx"] for c in _bad(chk["claims"]) if c["sentence_idx"] >= 0}
        bad_units = [u for u in chk["units"] if u["idx"] in idxs]
        if not bad_units:
            break
        dropped += len(bad_units)
        md = drop_units(md, bad_units)
        chk = carry_forward(chk, md, index, known, base, rules, reread=True)
        trace(run_id, "factcheck", "drop", f"{action_id}: removed {len(bad_units)} sentence(s) that stayed unverified; "
              f"{len(_bad(chk['claims']))} unverified remain (verdicts carried forward, guards re-run)", f"drafts/{action_id}.md", 0.0)
    final_text = md
    caught = []
    for c in first_bad:
        caught.append({"text": c["text"], "verdict": c["verdict"], "check_note": c["check_note"],
                       "fact_id": c["fact_id"], "fate": "rewritten_or_removed"})
    return {"markdown": final_text, "claims": chk["claims"], "caught": caught, "questions": questions,
            "cost_usd": cost, "rounds": rounds, "dropped": dropped, "bad_links": bad_links,
            "first_pass_claims": len(first_claims)}


# ------------------------------------------------------------------ deterministic action kinds

def _fid(index: Index, fid: str) -> dict | None:
    return next((f for f in index.facts if f["id"] == fid), None)


def draft_schema(index: Index, base: str, ss: dict, title: str, target_urls: list[str], schema_type: str = "LocalBusiness") -> dict:
    """Structured data built ONLY from facts (verbatim). FAQPage when the action asks for it, else a business node of
    `schema_type` (the brief's business.schema_type, LocalBusiness by default)."""
    claims = []
    if "faq" in title.lower():
        graph = []
        urls = [u.rstrip("/") for u in target_urls] or sorted({f["source_url"].rstrip("/") for f in index.facts if f["kind"] == "page"})
        for url in urls:
            qa: dict[str, list[dict]] = {}
            for f in index.facts:
                if f["kind"] == "page" and f["source_url"].rstrip("/") == url and f["section"].endswith("?") and f["text"] != f["section"]:
                    qa.setdefault(f["section"], []).append(f)
            ents = []
            for q, fs in list(qa.items())[:8]:
                ans = " ".join(x["text"] for x in fs)
                ents.append({"@type": "Question", "name": q, "acceptedAnswer": {"@type": "Answer", "text": ans}})
                claims.append({"text": f"FAQ '{q}' answer is copied verbatim from the page", "fact_id": fs[0]["id"], "source_url": url,
                               "verified": True, "verdict": "supported", "check_note": f"verbatim from {len(fs)} fact(s) on the live page"})
            if ents:
                graph.append({"@type": "FAQPage", "@id": url + "#faq", "mainEntity": ents})
        ld = {"@context": "https://schema.org", "@graph": graph}
        return {"markdown": "```json\n" + json.dumps(ld, indent=2, ensure_ascii=False) + "\n```\n", "claims": claims}
    ld = {"@context": "https://schema.org", "@type": schema_type, "@id": base + "/#business"}
    have = {f["id"]: f for f in index.facts}

    def put(key, value, fid, label):
        f = have.get(fid)
        if value in (None, "", []) or f is None:
            return  # no fact, no field
        ld[key] = value
        ok = str(value) in f["text"]
        claims.append({"text": f"{label} is {value}", "fact_id": fid, "source_url": f["source_url"], "verified": ok,
                       "verdict": "supported" if ok else "contradicted", "check_note": "exact string match against the fact" if ok else "no exact match"})

    put("name", ss.get("businessName"), "site:name", "business name")
    put("telephone", ss.get("phone"), "site:phone", "phone")
    put("email", ss.get("email") or ss.get("contactEmail"), "site:email", "email")
    put("description", ss.get("footerBlurb"), "site:footerBlurb", "description")
    ld["url"] = base + "/"
    if ss.get("founderName"):
        put("founder", ss["founderName"], "site:founder", "founder")
    if ss.get("hours"):
        h = ss["hours"][0]
        f = have.get("site:hours:1")
        if f:
            ld["openingHours"] = f"{h['days']} {h['hours']}"
            claims.append({"text": f"opening hours are {h['days']}, {h['hours']}", "fact_id": "site:hours:1", "source_url": f["source_url"],
                           "verified": h["days"] in f["text"] and h["hours"] in f["text"], "verdict": "supported",
                           "check_note": "exact string match against the fact"})
    main = [c["name"] for c in (ss.get("serviceCities") or []) if c.get("zone") == "main"]
    if main and "site:cities-main" in have:
        f = have["site:cities-main"]
        ld["areaServed"] = main
        ok = all(c in f["text"] for c in main)
        claims.append({"text": "areaServed lists the main-area towns", "fact_id": "site:cities-main", "source_url": f["source_url"],
                       "verified": ok, "verdict": "supported" if ok else "contradicted", "check_note": "every town appears in the fact"})
    if ss.get("locality") and "site:base" in have:
        loc = ss["locality"].split(",")[0].strip()
        ld["address"] = {"@type": "PostalAddress", "addressLocality": loc, "addressRegion": "CA"}
        claims.append({"text": f"business is based in {ss['locality']}", "fact_id": "site:base", "source_url": have["site:base"]["source_url"],
                       "verified": loc in have["site:base"]["text"], "verdict": "supported", "check_note": "exact string match against the fact"})
    if ss.get("profiles"):
        ld["sameAs"] = [p["url"] for p in ss["profiles"]]
    return {"markdown": "```json\n" + json.dumps(ld, indent=2, ensure_ascii=False) + "\n```\n", "claims": claims}


def draft_llms_txt(base: str, index: Index) -> dict:
    """The live llms.txt verbatim plus a "Key facts" section whose every line is a verbatim fact (no LLM text, no invented links)."""
    from .facts import get
    text = get(base + "/llms.txt").strip()
    have = _norm_text(text)
    want_ids = ("site:hours:1", "site:phone", "site:email", "site:area", "site:coiStatement")
    claims = [{"text": "the existing llms.txt content is unchanged", "fact_id": None, "source_url": base + "/llms.txt", "verified": True,
               "verdict": "supported", "check_note": "copied verbatim from the live /llms.txt",
               "provenance": {"source_kind": "live_page", "url": base + "/llms.txt", "fetched_at": now(), "quote": "(whole file, verbatim)",
                              "reread": "not_applicable"}}]
    lines = []
    for f in index.facts:
        if (f["kind"] in ("price", "owner") or f["id"] in want_ids) and _norm_text(f["text"]) not in have:
            lines.append("- " + f["text"])
            claims.append({"text": f["text"], "fact_id": f["id"], "source_url": f["source_url"], "verified": True, "verdict": "supported",
                           "check_note": "verbatim copy of the fact"})
    attach_provenance([c for c in claims if c.get("fact_id")], index, False)
    md = text + "\n" + (("\n## Key facts\n\n" + "\n".join(lines) + "\n") if lines else "")
    return {"markdown": md, "claims": claims}


# ------------------------------------------------------------------ review file

def _review(run_id: str, d: dict, before: str | None, md: str) -> str:
    out = [f"# Review: {d['title']}", "",
           f"- action: `{d['action_id']}` ({d['kind']})  status: **{d['status']}**  approval: **{d['approval']['state']}**",
           f"- draft: `drafts/{d['action_id']}.md`  sha256: `{d['sha256'][:16]}`",
           f"- claims: {len(d['claims'])} checked, {d['unverified_count']} unverified; "
           f"{len(d['removed_claims'])} caught in the first draft and cut or rewritten",
           f"- proposed page: `{d.get('slug')}`  target to extend: {d.get('target_page_url') or 'new page'}", ""]
    if d.get("blocked_reason"):
        out += [f"**Blocked:** {d['blocked_reason']}", ""]
    if before:
        out += ["## Before -> After", "", "```diff"]
        a = [l for l in before.split("\n")]
        b = [l for l in md.split("\n")]
        diff = [l for l in difflib.unified_diff(a, b, "live page", "draft", lineterm="", n=1)]
        out += diff[:400] + ["```", ""]
    else:
        out += ["## Draft", "", md, ""]
    out += ["## Claims and evidence", "", "| verdict | claim | evidence | note |", "|---|---|---|---|"]
    for c in d["claims"]:
        src = c.get("fact_id") or "-"
        out.append(f"| {'verified' if c['verified'] else '**UNVERIFIED**'} | {c['text'].replace('|', '/')} | "
                   f"`{src}` {c.get('source_url') or ''} | {c['check_note'].replace('|', '/')} |")
    if d["removed_claims"]:
        out += ["", "## Caught by the fact-checker in the first draft (not in the final page)", "",
                "| verdict | claim | why |", "|---|---|---|"]
        for c in d["removed_claims"]:
            out.append(f"| {c['verdict']} | {c['text'].replace('|', '/')} | {c['check_note'].replace('|', '/')} |")
    if d["questions"]:
        out += ["", "## Questions for the client (facts that would complete this page)", ""] + [f"- {q}" for q in d["questions"]]
    out += ["", "## AI-tell scan", "", ", ".join(d["ai_tells"]) if d["ai_tells"] else "clean"]
    out += ["", "Nothing here is published. Approve with: "
            f"`oxanswer approve {run_id} {d['action_id']} --by <name>`", ""]
    return "\n".join(out)


# ------------------------------------------------------------------ main

def run_fix(run_id: str, only: list[str] | str | None = None, rebuild_facts: bool = False, base: str | None = None) -> dict:
    rd = run_dir(run_id)
    t0 = time.monotonic()
    diag = read_json(rd / "diagnosis.json")
    brief = read_json(rd / "brief.json") if (rd / "brief.json").exists() else {}
    domain = brief.get("business", {}).get("domain")
    if not base and not domain:
        raise SystemExit(f"run {run_id}: no site to fix; pass --base or put business.domain in brief.json")
    base = base or "https://" + domain.replace("https://", "").strip("/")
    qtext = {q["id"]: q["text"] for q in brief.get("queries", [])}
    if rebuild_facts or not (rd / "facts.json").exists():
        build_facts(run_id, base)
    fx = load_facts(run_id)
    experts = expert_facts(run_id)
    if experts:
        write_json(rd / "facts-expert.json", {"facts": experts})
    index = Index(fx["facts"] + experts)
    index.built_at = fx.get("built_at")
    rules = ruleset_for(brief, base)
    known = {u.rstrip("/") for u in fx["source_urls"]}
    (rd / "drafts").mkdir(exist_ok=True)
    (rd / "review").mkdir(exist_ok=True)

    actions = [a for a in diag.get("actions", []) if not a.get("stale")]  # a stale off-site action keeps its id but is not drafted
    only = [only] if isinstance(only, str) else only
    if only:
        actions = [a for a in actions if a["id"] in only]
    gaps = diag.get("gaps", [])
    trace(run_id, "plan", "start", f"{len(actions)} action(s) from diagnosis.json; facts={len(fx['facts'])}", "diagnosis.json")
    old = {d["action_id"]: d for d in (read_json(rd / "fixes.json")["drafts"] if (rd / "fixes.json").exists() else [])}

    def one(a: dict) -> dict:
        aid, kind = a["id"], a.get("kind", "page")
        gap = _gap_for(a, gaps)
        queries = [qtext[q] for q in (gap or {}).get("query_ids", []) if q in qtext]
        dropped_q = [q for q in queries if rules.hits(q, index.blob)]
        queries = [q for q in queries if not rules.hits(q, index.blob)]
        target = a.get("target_page_url") or (gap or {}).get("target_page_url")
        d = {"action_id": aid, "kind": kind, "path": f"drafts/{aid}.md", "title": a.get("title", aid), "claims": [],
             "unverified_count": 0, "status": "blocked", "approval": {"state": "pending", "by": None, "at": None},
             "slug": None, "meta": "", "target_page_url": target, "removed_claims": [], "questions": [], "ai_tells": [],
             "blocked_reason": None, "cost_usd": 0.0, "sha256": "", "review_path": f"review/{aid}.md", "priority": a.get("priority")}
        why = rules.block_reason(a.get("title", ""), a.get("job", ""))
        if why:
            d["blocked_reason"] = why
            md = f"# {d['title']}\n\nBlocked before drafting: {why}.\n"
            trace(run_id, "scope", "blocked", f"{aid}: {why}", "diagnosis.json")
        elif is_human_channel(a):
            d["blocked_reason"] = HUMAN_CHANNEL_REASON  # no writer, no LLM: a person answers each thread/video
            md = f"# {d['title']}\n\nNot drafted: {HUMAN_CHANNEL_REASON}.\n"
            trace(run_id, "writer", "skipped", f"{aid}: {HUMAN_CHANNEL_REASON}", "diagnosis.json")
        else:
            if dropped_q:
                trace(run_id, "scope", "queries_dropped", f"{aid}: {len(dropped_q)} buyer query(ies) out of scope removed from the brief to the writer", "brief.json")
            before = None
            if kind in ("page", "extend", "listing"):
                existing = _existing_page(index, target) if kind == "extend" or target else []
                before = "\n\n".join(f["text"] for f in existing) or None
                aa = dict(a)
                if kind == "listing":
                    aa["title"] += " (listing: plain 120-200 word business description, no headings, links, Facts or Related sections)"
                w = write_page(aa, queries, index, base, existing, rules.writer_notes,
                               [f for f in experts if aid in f["action_ids"] or not f["action_ids"]])
                trace(run_id, "writer", "drafted", f"{aid}: {len(w['markdown'].split())} words, {len(w['facts_used'])} facts supplied",
                      f"drafts/{aid}.md", w["cost_usd"])
                hz = humanize_draft(run_id, aid, w["markdown"], [f["text"] for f in existing])  # writer -> humanize -> fact-check
                d["humanize"] = hz["summary"]
                res = check_and_repair(run_id, hz["markdown"], index, known, base, " ".join(queries + [a.get("title", "")]), aid, rules)
                md, d["claims"], d["removed_claims"] = res["markdown"], res["claims"], res["caught"]
                restate_after(d["humanize"], md)
                qs, qc = open_questions(list(dict.fromkeys(w["questions"] + res["questions"])), index)
                d["questions"] = qs[:4]
                res["cost_usd"] += qc
                d["slug"], d["meta"], d["cost_usd"] = w["slug"], w["meta"], w["cost_usd"] + res["cost_usd"]
                d["rounds"], d["dropped_sentences"], d["bad_links_removed"] = res["rounds"], res["dropped"], res["bad_links"]
                d["_before"] = before
            elif kind == "schema":
                r = draft_schema(index, base, fx["site_settings"], a.get("title", ""), [g["target_page_url"] for g in gaps if g.get("target_page_url")],
                                 rules.schema_type)
                md, d["claims"] = r["markdown"], r["claims"]
                attach_provenance(d["claims"], index, False)
                d["slug"] = "schema-localbusiness"
            elif kind == "llms_txt":
                d["_defer_llms"] = True
                md = ""
            else:
                md = f"# {d['title']}\n\nUnsupported action kind {kind}.\n"
                d["blocked_reason"] = f"unsupported action kind: {kind}"
        if md or not d.get("_defer_llms"):
            d["_md"] = md
        return d

    with ThreadPoolExecutor(3) as ex:
        drafts = list(ex.map(one, actions))
    human_ids = {a["id"] for a in actions if is_human_channel(a)}

    for d in drafts:
        if d.pop("_defer_llms", False):
            r = draft_llms_txt(base, index)
            d["_md"], d["claims"], d["slug"] = r["markdown"], r["claims"], "llms.txt"

    for d in drafts:
        md = d.pop("_md", "")
        before = d.pop("_before", None)
        (rd / "drafts" / f"{d['action_id']}.md").write_text(md)
        d["sha256"] = sha(md)
        d["unverified_count"] = len(_bad(d["claims"]))
        pending_iv = unanswered(run_id, d["action_id"])
        d["interview_pending"] = pending_iv
        d["ai_tells"] = ai_tells(md, rules.no_em_dash)
        d["slug"] = d["slug"] or None
        if d["blocked_reason"]:
            d["status"] = "blocked"
        elif d["unverified_count"] > 0 or not md.strip():
            d["status"] = "blocked"
            d["blocked_reason"] = "claims still unverified after repair" if d["unverified_count"] else "empty draft"
        elif pending_iv:
            d["status"] = "needs_facts"  # the diagnose interview has unanswered questions for this action
        else:
            d["status"] = "ready"
        d["checked_at"] = now()
        # keep a human decision only if the draft text is byte-identical
        prev = old.get(d["action_id"])
        if prev and prev.get("sha256") == d["sha256"] and prev["approval"]["state"] != "pending":
            d["approval"] = prev["approval"]
        (rd / "review" / f"{d['action_id']}.md").write_text(_review(run_id, d, before, md))
        if d["action_id"] in human_ids:  # intentional block, not a failure: its own decision so reliability rules do not count it
            trace(run_id, "gate", "human_channel", f"{d['action_id']}: {d['blocked_reason']}", f"review/{d['action_id']}.md", 0.0)
            continue
        trace(run_id, "gate", d["status"], f"{d['action_id']}: {len(d['claims'])} claims, {d['unverified_count']} unverified, "
              f"{len(d['removed_claims'])} caught early, approval pending" if d["status"] != "blocked" else
              f"{d['action_id']}: {d['blocked_reason']}", f"review/{d['action_id']}.md", d["cost_usd"])

    # keep drafts of earlier runs of other actions when --only was used
    # and the drafts (with their approvals) of stale actions, which are not redrafted but must not vanish
    stale_ids = {a["id"] for a in diag.get("actions", []) if a.get("stale")}
    merged = {k: ({**v, "stale": True} if k in stale_ids else v) for k, v in old.items() if k in stale_ids or (only and k not in only)}
    merged.update({d["action_id"]: d for d in drafts})
    drafts = list(merged.values())
    out = {"run_id": run_id, "generated_at": now(), "models": {r: models.tag(r) for r in ("writer", "extractor", "verifier")}, "facts_file": "facts.json",
           "facts_count": len(fx["facts"]), "expert_facts": len(experts), "drafts": drafts,
           "summary": {"drafts": len(drafts),
                       "ready": sum(d["status"] == "ready" for d in drafts),
                       "needs_facts": sum(d["status"] == "needs_facts" for d in drafts),
                       "blocked": sum(d["status"] == "blocked" for d in drafts),
                       "claims_verified": sum(1 for d in drafts for c in d["claims"] if c["verified"]),
                       "claims_caught_and_removed": sum(len(d["removed_claims"]) for d in drafts),
                       "cost_usd": round(sum(d["cost_usd"] for d in drafts), 4)}}
    write_json(rd / "fixes.json", out)
    trace(run_id, "fix", "done", json.dumps(out["summary"]), "fixes.json", out["summary"]["cost_usd"], int((time.monotonic() - t0) * 1000))
    return out
