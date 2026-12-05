"""Gap analysis: for each weak query, why competitors are named/cited instead of the target."""
from __future__ import annotations

import json

from . import llm

SYSTEM = """You diagnose why AI answer engines (ChatGPT search, Gemini, Claude, Perplexity) name competitors instead of a local business.
You know how those engines retrieve: a search index (Bing for ChatGPT) returns pages, a fetcher reads raw HTML without running JavaScript,
and the answer cites pages that state ONE specific thing for the asked job: a service with price and scope, lead time, service area, proof of real jobs.
Being crawled is not being picked. Work only from the evidence given: the answer statistics, the competitor/cited page profiles and the target's page inventory.
Rules:
- Never invent a fact about the business. Describe what the target page lacks, never claim the business offers something that is not in its inventory or rules.
- evidence_urls must be copied exactly from the URLs listed in the input; every gap needs at least one.
- coverage: ANSWERS = the target has a page that answers exactly this job with the facts a buyer needs; PARTIAL = a page touches it but lacks the job, a fact (price, lead time, area, model) or proof; NONE = no page for this job.
- target_page_url must be one of the target inventory URLs, or null when coverage is NONE.
- If the query touches a topic the content rules forbid, set blocked_by_rule to the reason and do not recommend publishing about it (still fill the rest with what the answer shows).
- why_quotes: copy exact text from the FETCHED COMPETITOR / CITED PAGES excerpts only (never from memory, never paraphrased); a quote that is not verbatim in the excerpt is discarded.
- why_competitor_wins: concrete and short (2-4 sentences): the specific things on the cited pages (price shown, area list, schema, case pages) that the target page lacks. If no competitor page was fetched, say what the answers show and state that page-level evidence is missing.
"""

SCHEMA = {
    "type": "object",
    "properties": {
        "job": {"type": "string", "description": "the buyer's job in 3-8 words; one page per job"},
        "coverage": {"type": "string", "enum": ["ANSWERS", "PARTIAL", "NONE"]},
        "target_page_url": {"type": ["string", "null"]},
        "why_competitor_wins": {"type": "string"},
        "missing_on_target": {"type": "array", "items": {"type": "string"}, "description": "specific facts/elements the target page lacks (price, lead time, area, model, proof, schema...)"},
        "evidence_urls": {"type": "array", "items": {"type": "string"}},
        "blocked_by_rule": {"type": ["string", "null"]},
        "why_quotes": {"type": "array", "items": {"type": "object", "properties": {"url": {"type": "string"}, "quote": {"type": "string"}},
                                                  "required": ["url", "quote"]},
                       "description": "1-3 EXACT quotes (verbatim, 12+ chars) copied from the fetched competitor/cited page excerpts that support why_competitor_wins; url = that page. Empty if no fetched page supports it."},
    },
    "required": ["why_quotes", "job", "coverage", "target_page_url", "why_competitor_wins", "missing_on_target", "evidence_urls", "blocked_by_rule"],
}


def inventory_lines(inv: list[dict]) -> str:
    lines = []
    for p in inv:
        if p.get("status") != 200:
            continue
        sch = ",".join(t for t in p.get("schema_types", []) if t not in ("ListItem", "Question", "Answer", "WebSite", "WebPage", "City", "State", "PostalAddress"))
        flags = []
        if p.get("prices"):
            flags.append("price:" + "/".join(p["prices"][:3]))
        if p.get("mentions_lead_time"):
            flags.append("leadtime")
        if p.get("mentions_warranty"):
            flags.append("warranty")
        h1 = (p.get("h1") or [""])[0]
        lines.append(f"{p['url']} | h1={h1[:90]} | words={p.get('words')} | schema={sch or '-'} | {' '.join(flags) or '-'}")
    return "\n".join(lines)


def profile_block(p: dict) -> str:
    if p.get("status") != 200:
        return f"URL: {p['url']}\n(fetch failed: {p.get('error') or p.get('status')})"
    return (f"URL: {p['url']}\ntitle: {p['title']}\nh1: {p['h1']}\nh2: {p['h2'][:12]}\nwords: {p['words']} schema: {p['schema_types']}\n"
            f"prices: {p['prices']} phone: {p['has_phone']} reviews_mention: {p['mentions_reviews']} warranty: {p['mentions_warranty']} lead_time: {p['mentions_lead_time']}\n"
            f"excerpt: {p['text_excerpt'][:1500]}")


def analyze_query(row: dict, brief: dict, rules: list[str], inv_text: str, profiles: dict[str, dict]) -> tuple[dict, float, int, set[str]]:
    biz = brief["business"]
    ext = [x["url"] for x in row["cited_external"]]
    own = [x["url"] for x in row["cited_target"]]
    allowed = set(ext) | set(own)
    for line in inv_text.splitlines():
        allowed.add(line.split(" | ")[0])
    prof_text = "\n\n".join(profile_block(profiles[u]) for u in ext[:3] if u in profiles) or "(no external cited page was available)"
    user = f"""TARGET: {biz['name']} ({biz['domain']}), {biz.get('city','')}. Services stated by the client: {biz.get('services')}.
CONTENT RULES (hard): {rules or 'none stated'}

QUERY {row['query_id']}: "{row['text']}" (intent: {row['intent']})
STATS over {row['runs']} answers: target named {row['named']}/{row['runs']}, mean rank when named: {row['mean_rank']}\nPer engine (named/runs, mean rank): {json.dumps(row['per_engine'])}
Competitors named (share of answers): {json.dumps(row['competitors'])}
URLs the engines cited, external: {json.dumps(row['cited_external'])}
URLs the engines cited, target: {json.dumps(row['cited_target'])}

TARGET PAGE INVENTORY (every page in its sitemap; fetched without JavaScript):
{inv_text}

FETCHED COMPETITOR / CITED PAGES:
{prof_text}
"""
    out, cost, ms = llm.structured(SYSTEM, user, SCHEMA, "query_gap", max_tokens=2500)
    return out, cost, ms, allowed
