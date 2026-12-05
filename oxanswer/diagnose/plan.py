"""Group per-query gaps into jobs and propose prioritized actions (method: skill ai-seo)."""
from __future__ import annotations

import json

from . import llm

SYSTEM = """You turn per-query visibility gaps into a prioritized action plan for a local business site, using the ai-seo method:
- ONE page per JOB, never per query. A query list is a test list, not a page list. Merge queries that need the same page into one gap/job; their sub-queries become that page's H2s.
- Extend the page that already answers the job before creating a new one. A model, city or price named in a query is a fact ON the job's page, a link to a model page, or a job-log entry; never its own page.
- No city x service pages and no templated model x code grids (search engines demote them).
- Retrieval engines pick pages that state ONE specific thing: a service with price and scope, lead time, service area, how to book, proof of real jobs. Every service page needs a facts block.
- Never invent business facts. List `facts_needed` the client must supply (a price not on the site, a lead time, a case) instead of assuming. Missing facts stay missing.
- Respect the content rules absolutely: a job under a forbidden topic is listed in `excluded` with the reason and gets NO action about it.
- Action kinds: page (new page for a job with none), extend (add sections/facts to an existing page), schema (structured data on existing pages), llms_txt (add/refresh the llms.txt index and llms-full.txt), listing (an external profile/listing: Google Business Profile, Bing Places, a directory that the answers cite).
- Crawlability findings are deterministic facts; turn real defects into actions (e.g. job pages without Service/LocalBusiness schema, llms.txt missing sections) but do not pad: no action for something that already works.
- Also produce ONE action titled as an LLM-wiki restructure (Karpathy's LLM Wiki: an interlinked knowledge base of small pages, one entity or job per page, dense cross-links, a facts block per page, an llms.txt index). Judge honestly from the page inventory how close the site already is, and propose only the delta (link rules between page types, facts block fields, llms-full.txt, job-log pages linking services/parts/models). Put the specifics in `restructure`.
- priority: integer, 1 = do first; order by expected effect on being named per unit of work, jobs where competitors win and the target has NO page first. `expected_effect` states which queries and why, as a hypothesis, never a promised number.
- Be concise: at most 8 actions, at most 6 outline items and 5 facts_needed per action, why_competitor_wins under 70 words per gap.
- Engines differ: if the target is named by some engines and not others (see per-query stats), say so in expected_effect (an engine that never names it may not retrieve it at all).
- Use only URLs from the inputs. Use only query ids from the inputs.
"""

SCHEMA = {
    "type": "object",
    "properties": {
        "gaps": {"type": "array", "items": {"type": "object", "properties": {
            "query_ids": {"type": "array", "items": {"type": "string"}},
            "job": {"type": "string"},
            "why_competitor_wins": {"type": "string"},
            "evidence_urls": {"type": "array", "items": {"type": "string"}},
            "target_page_url": {"type": ["string", "null"]},
            "coverage": {"type": "string", "enum": ["ANSWERS", "PARTIAL", "NONE"]},
            "missing_on_target": {"type": "array", "items": {"type": "string"}},
        }, "required": ["query_ids", "job", "why_competitor_wins", "evidence_urls", "target_page_url", "coverage", "missing_on_target"]}},
        "actions": {"type": "array", "items": {"type": "object", "properties": {
            "kind": {"type": "string", "enum": ["page", "extend", "schema", "llms_txt", "listing"]},
            "title": {"type": "string"},
            "job": {"type": "string"},
            "priority": {"type": "integer"},
            "expected_effect": {"type": "string"},
            "query_ids": {"type": "array", "items": {"type": "string"}},
            "target_url": {"type": ["string", "null"], "description": "existing page to extend / change, or the proposed path for a new page"},
            "outline": {"type": "array", "items": {"type": "string"}, "description": "H2s / sections, from the sub-queries"},
            "facts_needed": {"type": "array", "items": {"type": "string"}},
            "links_to": {"type": "array", "items": {"type": "string"}},
            "restructure": {"type": ["object", "null"], "properties": {
                "summary": {"type": "string"},
                "page_types": {"type": "array", "items": {"type": "string"}},
                "facts_block_fields": {"type": "array", "items": {"type": "string"}},
                "link_rules": {"type": "array", "items": {"type": "string"}},
                "llms_txt_changes": {"type": "array", "items": {"type": "string"}},
            }, "required": ["summary", "page_types", "facts_block_fields", "link_rules", "llms_txt_changes"]},
        }, "required": ["kind", "title", "job", "priority", "expected_effect", "query_ids", "target_url", "outline", "facts_needed", "links_to", "restructure"]}},
        "excluded": {"type": "array", "items": {"type": "object", "properties": {
            "query_ids": {"type": "array", "items": {"type": "string"}}, "reason": {"type": "string"}},
            "required": ["query_ids", "reason"]}},
    },
    "required": ["gaps", "actions", "excluded"],
}


def build_plan(brief: dict, rules: list[str], per_query: list[dict], crawl_report: dict, llms_text: str, inv_text: str, planning_doc: str = "") -> tuple[dict, float, int]:
    c = {k: crawl_report[k] for k in ("robots_ai_bots", "llms_txt", "sitemap", "bing_indexed", "schema_types")}
    d = crawl_report["details"]
    c["schema_by_page"] = [(p["url"], p["types"]) for p in d["schema_by_page"]]
    c["render_without_js"] = d["render_without_js"]["verdict"]
    c["page_speed"] = d["page_speed"]
    planned = ("PLANNED PAGE MAP (client planning doc, read-only; align actions to these page jobs; a planned page missing from the inventory is not live yet):\n" + planning_doc) if planning_doc else ""
    user = f"""TARGET: {brief['business']['name']} ({brief['business']['domain']}). Client-stated services: {brief['business'].get('services')}.
CONTENT RULES (hard): {rules or 'none stated'}

PER-QUERY ANALYSES (query_id, stats, analysis):
{json.dumps(per_query, indent=1, ensure_ascii=False)}

CRAWLABILITY (measured):
{json.dumps(c, ensure_ascii=False)}

CURRENT llms.txt:
{llms_text[:6000] or '(missing)'}

TARGET PAGE INVENTORY (live, from the sitemap):
{inv_text}
{planned}
"""
    return llm.structured(SYSTEM, user, SCHEMA, "plan", max_tokens=32000)
