"""DIAGNOSE stage: crawlability + per-query gaps + actions -> runs/<id>/diagnosis.json (+ trace.jsonl)."""
from __future__ import annotations

import json
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from ..common.run import company_rules
from ..common import llm_log, local_llm, read_json, read_jsonl, run_dir as _run_dir, timed, trace, write_json
from . import community as community_mod, crawl, evidence, gaps, interview, partners, plan, provenance

STAGE = "diagnose"
ACTION_OPTIONAL = ("query_ids", "target_url", "outline", "facts_needed", "links_to", "restructure", "source_domain", "retrieved_query_ids", "channel", "threads", "stale")
def _planning_doc(brief: dict) -> str:
    """A read-only page map the company's record points at (rules.planning_doc); none when the record has none."""
    path = company_rules(brief["business"]["domain"]).get("planning_doc")
    if not path:
        return ""
    p = Path(path).expanduser()
    return p.read_text()[:11000] if p.exists() else ""


def _rules(brief: dict) -> list[str]:
    """What the diagnosis must not propose: the company record's rules.content_rules (no record: none)."""
    return company_rules(brief["business"]["domain"]).get("content_rules") or []


def _validate(plan_out: dict, per_query: list[dict], inv_urls: set[str], allowed: set[str], valid_qids: set[str]) -> tuple[dict, list[str]]:
    """Drop anything the model made up: unknown URLs / query ids. Returns (clean plan, notes)."""
    notes: list[str] = []
    gaps_out = []
    by_q = {p["query_id"]: p for p in per_query}
    for g in plan_out["gaps"]:
        qids = [q for q in g["query_ids"] if q in valid_qids]
        ev = [u for u in g["evidence_urls"] if u in allowed]
        if len(ev) < len(g["evidence_urls"]):
            notes.append(f"dropped {len(g['evidence_urls']) - len(ev)} unknown evidence url(s) from gap '{g['job']}'")
        if not ev:  # fall back to the member queries' own evidence (cited/fetched), never to nothing
            for q in qids:
                ev += by_q.get(q, {}).get("evidence_urls", [])
            ev = [u for u in dict.fromkeys(ev) if u in allowed]
            notes.append(f"gap '{g['job']}': evidence rebuilt from member queries")
        tp = g["target_page_url"] if g["target_page_url"] in inv_urls else None
        if g["target_page_url"] and tp is None:
            notes.append(f"gap '{g['job']}': target_page_url not in inventory -> null")
        cov = g["coverage"] if tp or g["coverage"] == "NONE" else "NONE"
        if not qids or not ev:
            notes.append(f"gap '{g['job']}' dropped: no valid query ids/evidence")
            continue
        prov, seen_p = [], set()
        for q in qids:  # provenance is code-built from verified quotes of the member queries, never taken from the plan model
            for e in by_q.get(q, {}).get("provenance", []):
                k = (e["source_kind"], e["url"], e["quote"])
                if k not in seen_p:
                    seen_p.add(k)
                    prov.append(e)
        gaps_out.append({**g, "query_ids": qids, "evidence_urls": ev, "target_page_url": tp, "coverage": cov, "provenance": prov})
    acts = []
    for i, a in enumerate(sorted(plan_out["actions"], key=lambda a: a["priority"]), 1):
        a = dict(a)
        a["id"] = f"act-{i:02d}"
        a["priority"] = i
        a["query_ids"] = [q for q in a["query_ids"] if q in valid_qids]
        acts.append(a)
    return {"gaps": gaps_out, "actions": acts, "excluded": plan_out["excluded"]}, notes


def _action_out(a: dict) -> dict:
    return {k: a[k] for k in ("id", "kind", "title", "job", "priority", "expected_effect")} | {k: a[k] for k in ACTION_OPTIONAL if a.get(k)}


def run(run_id: str, skip_bing: bool = False, refresh: bool = False) -> dict:
    rd = _run_dir(run_id)
    llm_log.bind(rd, STAGE)
    raw = rd / "raw" / "diagnose"
    raw.mkdir(parents=True, exist_ok=True)
    brief = read_json(rd / "brief.json")
    answers = read_jsonl(rd / "answers.jsonl")
    vis_path = rd / "visibility.json"
    visibility = read_json(vis_path) if vis_path.exists() else {}
    domain = brief["business"]["domain"].removeprefix("www.")
    rules = _rules(brief)
    total_cost = 0.0

    # 1. crawlability
    with timed() as t:
        cached = raw / "crawl.json"
        if cached.exists() and not refresh:
            crawl_report = read_json(cached)
        else:
            crawl_report = crawl.crawl_domain(domain, check_bing=not skip_bing)
            write_json(cached, crawl_report)
    blocked = [b for b, s in crawl_report["robots_ai_bots"].items() if s == "blocked"]
    trace(rd, STAGE, "crawlability", f"robots: {len(blocked)} AI bots blocked" + (f" ({', '.join(blocked)})" if blocked else ""),
          f"llms.txt={crawl_report['llms_txt']} sitemap={crawl_report['sitemap']} bing_indexed={crawl_report['bing_indexed']} "
          f"schema_types={len(crawl_report['schema_types'])}; {crawl_report['details']['render_without_js']['verdict']}", f"raw/diagnose/crawl.json", 0, t.ms)

    # 2. target inventory
    with timed() as t:
        inv_path = raw / "inventory.json"
        if inv_path.exists() and not refresh:
            inv = read_json(inv_path)
        else:
            inv = crawl.inventory(domain)
            write_json(inv_path, inv)
    inv_stamp = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime((raw / "inventory.json").stat().st_mtime))
    inv_text = gaps.inventory_lines(inv)
    inv_urls = {p["url"] for p in inv if p.get("status") == 200}
    trace(rd, STAGE, "inventory", f"{len(inv_urls)} target pages inventoried", "sitemap -> raw HTML (no JS): title/h1/schema/price/lead-time flags", "raw/diagnose/inventory.json", 0, t.ms)
    llms_text = ""
    try:
        import httpx
        llms_text = httpx.get(f"https://{domain}/llms.txt", timeout=20, follow_redirects=True).text if crawl_report["llms_txt"] else ""
    except Exception:
        pass

    # 3. which queries get work
    rows = evidence.query_stats(brief, answers, visibility or None)
    selected, kept_out, mode = evidence.select(rows)
    trace(rd, STAGE, "select_queries", f"{len(selected)} of {len(rows)} queries analysed (mode={mode})",
          "weak = rate<1 or mean rank>2 or no data; " + ("all queries named well -> defending the weakest" if mode == "defend" else
          f"{len(kept_out)} queries named reliably are left alone: {[r['query_id'] for r in kept_out]}"), "answers.jsonl")

    # 4. fetch competitor/cited pages, then analyse each query
    urls = [u for r in selected for u in evidence.pick_urls(r)]
    _pp = raw / "profiles.json"
    _old = json.loads(_pp.read_text()) if _pp.exists() else {}
    before = {"profiles": len(_old), "ok": sum(1 for p in _old.values() if p.get("status") == 200)}
    with timed() as t:
        profiles = evidence.load_profiles(raw, urls)
    ok = sum(1 for p in profiles.values() if p.get("status") == 200)
    for u, p in profiles.items():
        was_ok = _old.get(u, {}).get("status") == 200
        if not was_ok:  # fetched (or retried) in this run
            trace(rd, STAGE, "fetch", f"{'ok' if p.get('status') == 200 else 'FAILED'} {u[:100]}",
                  f"fetchers tried: {p.get('fetchers')}; served by {p.get('fetcher', '-')}" + (f"; {p.get('error')}" if p.get("error") else ""))
    trace(rd, STAGE, "fetch_evidence", f"{ok}/{len(urls)} cited/competitor pages fetched", "top cited non-target URLs per weak query", "raw/diagnose/profiles.json", 0, t.ms)

    def one(r):
        out, cost, ms, allowed = gaps.analyze_query(r, brief, rules, inv_text, profiles)
        return r, out, cost, ms, allowed

    per_query, allowed_all = [], set(inv_urls)
    with ThreadPoolExecutor(4) as ex:
        for r, out, cost, ms, allowed in ex.map(one, selected):
            total_cost += cost
            allowed_all |= allowed
            ev = [u for u in out["evidence_urls"] if u in allowed]
            if not ev:
                ev = [x["url"] for x in r["cited_external"][:2]] or [x["url"] for x in r["cited_target"][:1]]
            prov, rejected = provenance.check(out.get("why_quotes", []), profiles)
            if rejected:
                trace(rd, STAGE, f"provenance:{r['query_id']}", f"{rejected} quote(s) rejected", "not found verbatim in the fetched page text; removed, not softened")
            tpu = out.get("target_page_url")
            tp_inv = next((p for p in inv if p["url"] == tpu and p.get("status") == 200 and p.get("h1")), None)
            if tp_inv:
                prov.append({"source_kind": "live_page", "url": tpu, "fetched_at": inv_stamp, "quote": tp_inv["h1"][0], "verified": True,
                             "note": "target page as fetched; what it lacks was measured on its HTML, not quoted"})
            per_query.append({"provenance": prov, "query_id": r["query_id"], "text": r["text"], "rate": r["rate"], "mean_rank": r["mean_rank"],
                              "per_engine": r["per_engine"], "competitors": r["competitors"][:3], **{**out, "evidence_urls": ev}})
            trace(rd, STAGE, f"gap:{r['query_id']}", f"coverage={out['coverage']} job='{out['job']}'",
                  out["why_competitor_wins"][:300] + (f" [BLOCKED BY RULE: {out['blocked_by_rule']}]" if out.get("blocked_by_rule") else ""),
                  "answers.jsonl", cost, ms)
    per_query.sort(key=lambda p: p["query_id"])

    # 5. group into jobs, actions
    plan_out, cost, ms = plan.build_plan(brief, rules, per_query, crawl_report, llms_text, inv_text, _planning_doc(brief))
    total_cost += cost
    clean, notes = _validate(plan_out, per_query, inv_urls, allowed_all, {r["query_id"] for r in rows})
    for n in notes:
        trace(rd, STAGE, "validate", "model output corrected", n)
    trace(rd, STAGE, "plan", f"{len(clean['gaps'])} jobs, {len(clean['actions'])} actions, {len(clean['excluded'])} excluded",
          "one page per job; kinds: " + ", ".join(sorted({a['kind'] for a in clean['actions']})), None, cost, ms)

    # 6. information partners: third-party sources the engines cite -> off-site `listing` actions (proposals only)
    sources, listing_acts = [], []
    try:
        with timed() as t:
            sources, cost, notes_s = partners.run_sources(brief, answers, rules, raw, {r["query_id"]: r["text"] for r in rows})
        total_cost += cost
        for n in notes_s:
            trace(rd, STAGE, n["step"], n["decision"], n["reason"], "raw/diagnose/profiles.json", n["cost"], n["ms"])
        clean["actions"] = partners.plan_offsite(clean["actions"], [], sources, brief, answers, clean["gaps"], partners.cached_profiles(raw))
        listing_acts = [a for a in clean["actions"] if a["kind"] == "listing"]
        trace(rd, STAGE, "sources", f"{len(sources)} third-party sources assessed, {len(listing_acts)} listing actions",
              "ranked by cited answers (retrieved is a separate column); competitor sites excluded; proposals only, nothing submitted", None, 0, t.ms)
    except local_llm.LocalUnavailable:
        raise  # a missing local model is never an 'optional add-on failed'
    except Exception as e:  # sources are an add-on: never lose the diagnosis over them
        trace(rd, STAGE, "sources", "failed", f"{type(e).__name__}: {str(e)[:200]}")

    all_profiles = json.loads((raw / "profiles.json").read_text()) if (raw / "profiles.json").exists() else {}
    fetch_stats = {"before_this_run": before, "profiles_total": len(all_profiles), "profiles_ok": sum(1 for p in all_profiles.values() if p.get("status") == 200),
                   "by_fetcher": {}}
    for p in all_profiles.values():
        if p.get("status") == 200:
            f = p.get("fetcher", "httpx")
            fetch_stats["by_fetcher"][f] = fetch_stats["by_fetcher"].get(f, 0) + 1

    # 7. interview for the company's expert (questions only; source content is never copied onto the site)
    try:
        with timed() as t:
            try:
                comm = community_mod.gather([g["job"] for g in clean["gaps"]], raw)
            except Exception as e:  # community signal is optional
                comm = {}
                trace(rd, STAGE, "community", "skipped", f"{type(e).__name__}: {str(e)[:160]}")
            trace(rd, STAGE, "community", f"{len(comm)} Reddit thread(s) read for the jobs",
                  "go-search web_url_read via the public Reddit archive; cited as 'community report', never as the company's fact", "raw/diagnose/community.json")
            iv, cost, ms = interview.build(rd, brief, rules, per_query, clean["gaps"], clean["actions"], sources, all_profiles, comm)
        total_cost += cost
        write_json(rd / "interview.json", iv)
        trace(rd, STAGE, "interview", f"{len(iv['questions'])} questions for the expert",
              f"{sum(q['blocks_draft'] for q in iv['questions'])} block drafts; competitor/source content used only as the 'why'", "interview.json", cost, ms)
    except local_llm.LocalUnavailable:
        raise
    except Exception as e:
        trace(rd, STAGE, "interview", "failed", f"{type(e).__name__}: {str(e)[:200]}")

    diagnosis = {
        "crawlability": {k: crawl_report[k] for k in ("robots_ai_bots", "llms_txt", "sitemap", "bing_indexed", "schema_types")},
        "gaps": [{k: g[k] for k in ("query_ids", "job", "why_competitor_wins", "evidence_urls", "target_page_url", "coverage")} | {"missing_on_target": g.get("missing_on_target", []), "provenance": g.get("provenance", [])} for g in clean["gaps"]],
        "actions": [_action_out(a) for a in clean["actions"]],
        "excluded": clean["excluded"],
        "sources": sources,
        "query_summary": [{"per_engine": r["per_engine"], "query_id": r["query_id"], "text": r["text"], "named": r["named"], "runs": r["runs"], "rate": r["rate"],
                           "mean_rank": r["mean_rank"], "named_alongside": r["competitors"],
                           "cited_target": r["cited_target"], "cited_external": r["cited_external"][:4],
                           "analysed": r in selected} for r in rows],
        "crawl_details": crawl_report["details"],
        "analysis": {"fetch": fetch_stats, "mode": mode, "queries_analysed": [r["query_id"] for r in selected], "queries_left_alone": [r["query_id"] for r in kept_out],
                     "model": llm_model(), "cost_usd": round(total_cost, 4), "cost_note": "estimated from token counts",
                     "visibility_overall": visibility.get("overall"), "content_rules": rules,
                     "heuristics": ["bing_indexed is a site: query heuristic via go-search, not Bing Webmaster data"]},
    }
    write_json(rd / "diagnosis.json", diagnosis)
    trace(rd, STAGE, "done", "diagnosis.json written", f"cost ${total_cost:.3f}", "diagnosis.json", total_cost, 0)
    return diagnosis


def llm_model() -> str:
    from ..common import models
    return f"diagnose={models.tag('diagnose')} interview={models.tag('interview')}"


def rebuild_query_summary(run_id: str) -> dict:
    """Re-derive diagnosis.json `query_summary` from visibility.json without any LLM or network call."""
    rd = _run_dir(run_id)
    d = read_json(rd / "diagnosis.json")
    rows = evidence.query_stats(read_json(rd / "brief.json"), read_jsonl(rd / "answers.jsonl"), read_json(rd / "visibility.json"))
    analysed = set(d["analysis"]["queries_analysed"])
    d["query_summary"] = [{"per_engine": r["per_engine"], "query_id": r["query_id"], "text": r["text"], "named": r["named"], "runs": r["runs"],
                           "rate": r["rate"], "mean_rank": r["mean_rank"], "named_alongside": r["competitors"],
                           "cited_target": r["cited_target"], "cited_external": r["cited_external"][:4],
                           "analysed": r["query_id"] in analysed} for r in rows]
    write_json(rd / "diagnosis.json", d)
    return d


def rebuild_offsite(run_id: str) -> dict:
    """Rebuild diagnosis.json `sources[]` counts/threads and the off-site actions from answers.jsonl, the cached
    profiles and the assessments already stored in `sources[]`. No LLM call, no network call. Existing off-site
    action ids are kept (interview.json, fixes.json and expert answers reference them); a domain with no stored
    assessment is listed `assessed: false` and gets no action."""
    rd = _run_dir(run_id)
    d = read_json(rd / "diagnosis.json")
    brief, answers = read_json(rd / "brief.json"), read_jsonl(rd / "answers.jsonl")
    sources = partners.rebuild_sources(brief, answers, d.get("sources", []))
    existing = [a for a in d["actions"] if a.get("kind") == "listing" and a.get("source_domain")]
    on_site = [a for a in d["actions"] if a not in existing]
    placed = partners.plan_offsite(on_site, existing, sources, brief, answers, d.get("gaps", []), partners.cached_profiles(rd / "raw" / "diagnose"))
    offsite = [a for a in placed if a["kind"] == "listing"]
    d["sources"] = sources
    d["actions"] = [_action_out(a) for a in placed]
    write_json(rd / "diagnosis.json", d)
    trace(rd, STAGE, "rebuild_offsite", f"{len(sources)} sources ({sum(1 for s in sources if s.get('assessed') is False)} not assessed), "
          f"{sum(1 for a in offsite if not a.get('stale'))} off-site actions, {sum(1 for a in offsite if a.get('stale'))} stale",
          "counts from answers.jsonl; assessments from the stored sources[]; no LLM or network call", "diagnosis.json", 0, 0)
    return d
