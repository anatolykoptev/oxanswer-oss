"""Interview for the company's expert: sharpening questions whose answers become UNIQUE content.

Competitor and cited-source pages are used to see what buyers and engines expect, never as copy: the output is
questions to the owner, not text for the site. -> runs/<id>/interview.json
"""
from __future__ import annotations

import json
from pathlib import Path

from . import llm, provenance

SYSTEM = """You prepare an interview for the owner/expert of a local business so that the pages we write about their work contain things only they know.
You are given: what the answer engines name and cite, what competitors and cited sources state on their pages, where the target's pages fall short, the actions planned, and the questions the drafting stage already asked.
Rules:
- 8 to 15 questions in total, each ONE thing, plain words, answerable in 1-3 sentences by the owner. No compound questions, no jargon the owner would not use.
- Order: (1) facts that block drafts: 'from' prices, minimums, fees, coverage limits, lead times, what is and is not included; (2) proprietary depth an assistant cannot generate: how a job or load-in/power plan actually runs, what goes wrong and how it is handled, venue or customer rules learned on the job, real process details, decisions the owner makes that a competitor does not.
- Competitor and source content is NEVER to be copied or paraphrased onto the site. Use it only in `why`, to say what the buyer/engines expect and the target page lacks (paraphrase briefly, name the source URL). The question itself asks for the owner's own answer.
- Never ask the owner to produce proof that does not exist. Reviews, past clients, case studies and photos only as 'do you have X you can share?' (yes_no).
- Honour the content rules: no question that invites forbidden topics.
- answer_kind: fact (a stated fact), number (a price/duration/limit), story (a real job told), process (how something works step by step), yes_no.
- why_quotes: 1-3 EXACT verbatim quotes (12+ chars) copied from the competitor / cited-source excerpts given that ground the `why`; url = that page. A quote not found verbatim in the fetched text is discarded; give none rather than paraphrase.
- why: 1-2 sentences, with the evidence: what engines/competitors/sources state versus what the target page lacks. why_urls: URLs copied exactly from the input.
- query_ids and action_ids: only ids that appear in the input. unblocks_facts: the drafting-stage question refs (like act-02#1, the Nth question of that action, 1-based) this question also answers; [] if none.
- Where a community report shows buyers asking or fearing something the target page does not answer, turn it into a question for the expert and quote the thread in why_quotes (it is labelled a community report).
- Do not repeat a drafting-stage question: merge it into a sharper one and list its ref in unblocks_facts.
- Do not ask for what the site or the known owner facts already state.
"""

SCHEMA = {
    "type": "object",
    "properties": {"questions": {"type": "array", "items": {"type": "object", "properties": {
        "question": {"type": "string"},
        "why": {"type": "string"},
        "why_urls": {"type": "array", "items": {"type": "string"}},
        "query_ids": {"type": "array", "items": {"type": "string"}},
        "action_ids": {"type": "array", "items": {"type": "string"}},
        "answer_kind": {"type": "string", "enum": ["fact", "number", "story", "process", "yes_no"]},
        "unblocks_facts": {"type": "array", "items": {"type": "string"}},
        "why_quotes": {"type": "array", "items": {"type": "object", "properties": {"url": {"type": "string"}, "quote": {"type": "string"}}, "required": ["url", "quote"]}},
        "blocks_draft": {"type": "boolean", "description": "true for group (1): facts that block drafts"},
    }, "required": ["why_quotes", "question", "why", "why_urls", "query_ids", "action_ids", "answer_kind", "unblocks_facts", "blocks_draft"]}}},
    "required": ["questions"],
}


def _owner_facts(rd: Path, limit: int = 60) -> list[str]:
    p = rd / "facts.json"
    if not p.exists():
        return []
    try:
        facts = json.loads(p.read_text()).get("facts", [])
    except ValueError:
        return []
    return [f"{f['id']}: {f['text'][:160]}" for f in facts if str(f.get("id", "")).startswith("owner:")][:limit]


def _drafting_questions(rd: Path) -> dict[str, list[str]]:
    p = rd / "fixes.json"
    if not p.exists():
        return {}
    try:
        return {d["action_id"]: d.get("questions", []) for d in json.loads(p.read_text()).get("drafts", []) if d.get("questions")}
    except ValueError:
        return {}


def build(rd: Path, brief: dict, rules: list[str], per_query: list[dict], gaps: list[dict], actions: list[dict],
          sources: list[dict], profiles: dict[str, dict], community: dict[str, dict] | None = None) -> tuple[dict, float, int]:
    community = community or {}
    profiles = {**profiles, **community}
    allowed_urls: set[str] = set()
    for p in per_query:
        allowed_urls.update(p.get("evidence_urls", []))
    for s in sources:
        allowed_urls.update(s["cited_urls"])
    allowed_urls.update(community)
    comp = []
    for u, p in profiles.items():
        if p.get("status") == 200 and u in allowed_urls and not u.startswith("https://" + brief["business"]["domain"]):
            comp.append(f"URL: {u}\n title: {p.get('title')} | h1: {p.get('h1')} | prices: {p.get('prices')} | warranty: {p.get('mentions_warranty')} | lead_time: {p.get('mentions_lead_time')}\n"
                        f" excerpt: {(p.get('text_excerpt') or '')[:1000]}")
    draft_q = _drafting_questions(rd)
    user = f"""TARGET: {brief['business']['name']} ({brief['business']['domain']}), {brief['business'].get('city','')}. Services stated: {brief['business'].get('services')}
CONTENT RULES: {rules or 'none'}

KNOWN OWNER FACTS (already stated; do not ask again):
{chr(10).join(_owner_facts(rd)) or '(none loaded)'}

PER-QUERY GAPS (what competitors win with, what the target page lacks):
{json.dumps([{k: p.get(k) for k in ('query_id','text','rate','job','coverage','target_page_url','why_competitor_wins','missing_on_target','evidence_urls')} for p in per_query], ensure_ascii=False)}

PLANNED ACTIONS (id, title, facts_needed, queries):
{json.dumps([{k: a.get(k) for k in ('id','kind','title','query_ids','facts_needed')} for a in actions], ensure_ascii=False)}

DRAFTING-STAGE QUESTIONS ALREADY ASKED (ref = action_id#n):
{json.dumps({k: [f'{k}#{i+1}: {q}' for i, q in enumerate(v)] for k, v in draft_q.items()}, ensure_ascii=False)}

THIRD-PARTY SOURCES THE ENGINES CITE:
{json.dumps([{k: s.get(k) for k in ('domain','kind','what_it_is','who_is_listed','target_listed','how_to_get_listed','cited_urls')} for s in sources], ensure_ascii=False)}

COMMUNITY REPORTS (public Reddit threads by real buyers/practitioners; use them to see what people actually ask and fear, wording included; cite as a community report in `why`; never treat as the company's fact):
{chr(10).join(f"URL: {u}  [job: {c['job']}]" + chr(10) + (c.get('text_excerpt') or '')[:1200] for u, c in list(community.items())[:8]) or '(none gathered)'}

WHAT COMPETITOR / CITED PAGES STATE (for the `why` only, never to copy):
{chr(10).join(comp[:18]) or '(none fetched)'}
"""
    out, cost, ms = llm.structured(SYSTEM, user, SCHEMA, "interview", max_tokens=9000, role="interview")
    qids = {p["query_id"] for p in per_query}
    aids = {a["id"] for a in actions}
    qs = []
    for q in out["questions"]:
        qs.append({
            "question": q["question"], "why": q["why"],
            "why_urls": [u for u in q["why_urls"] if u in allowed_urls],
            "query_ids": [x for x in q["query_ids"] if x in qids],
            "action_ids": [x for x in q["action_ids"] if x in aids],
            "provenance": [{**e, "source_kind": "forum", "label": "community report"} if e["url"] in community else e
                           for e in provenance.check(q.get("why_quotes", []), profiles)[0]],
            "answer_kind": q["answer_kind"], "unblocks_facts": q["unblocks_facts"], "blocks_draft": q["blocks_draft"],
        })
    for q in qs:
        if not q["provenance"]:
            q["provenance_note"] = "asks for the expert's own knowledge; no external claim is made, so there is nothing to quote"
    qs.sort(key=lambda q: not q["blocks_draft"])  # stable: blockers first, model order kept inside each group
    qs = qs[:15]
    for i, q in enumerate(qs, 1):
        q["id"] = f"q-{i:02d}"
    qs = [{"id": q["id"], **{k: v for k, v in q.items() if k != "id"}} for q in qs]
    return {"run_id": rd.name, "business": brief["business"]["name"], "questions": qs}, cost, ms
