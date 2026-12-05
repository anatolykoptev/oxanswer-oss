"""DRAFT WRITER: one page per job, in the ai-seo method, from facts only."""
from __future__ import annotations

import re

from .retrieve import Index
from .util import llm

WRITER_SYS = """You write web pages for a small local business so that AI answer engines (ChatGPT, Gemini,
Perplexity) and Google can quote them. You are given FACTS (each with an id) taken from the client's own live
site. You may state ONLY what the FACTS state. Never invent or "improve" a price, warranty, certification,
lead time, year, place, hours, guarantee, statistic, customer, review or comparison. If a page would normally
carry a detail the FACTS lack (for example lead time or turnaround), leave it out and ask for it in <questions>.
A shorter true page beats a longer page with one unsupported sentence.

Facts with an id starting `expert:` are the business owner's own words from an interview. Use their depth, process detail and
specifics (they are the strongest facts you have), but state only what the answer says.

Method (ai-seo, "LLM-wiki" shape: one job per page, dense cross-links):
1. H1 = the buyer's question in the buyer's words, the job's main noun first.
2. The first paragraph answers it: who does it, for which cars, where, what it costs (only if FACTS say).
3. H2s = the job's sub-queries (4-6), each phrased as a question a buyer would ask; the first sentence under
   each H2 answers it. No separate pages per sub-query.
4. A "Facts" section as plain bullet lines: Price / Service area / Hours / How to book (phone, email), each ONLY if
   a FACT states it, using the exact figures. No lead-time line unless a FACT has it. Facts marked LIMIT are things you must never claim and never print.
5. A "Related" section: bullet links `[Title](URL)` ONLY from the LINK CANDIDATES list, 3-6 of them, chosen for
   relevance. Link inline from the body as well when natural.
Style: first person singular like the site ("I come to the car"), plain positive wording, short sentences, concrete
nouns. No hype, no "seamless/elevate/cutting-edge/game-changer/in today's world/look no further/delve", no
rhetorical question openers, no em-dash chains, no disclaimers about the business, never "only/never/not verified"
about the client's own work. Write for a car owner at 11 pm, not for a search engine.

Output exactly these tags:
<slug>kebab-case-slug</slug>
<meta>one-sentence meta description (<=155 chars), facts only</meta>
<markdown>
the full page in markdown
</markdown>
<questions>
at most 3 lines: the questions for the client about facts this page essentially needs (e.g. price, lead time, warranty) but the FACTS lack; empty if none
</questions>"""

REWRITE_SYS = """You are the editor of a fact-checked page. A fact-checker flagged sentences that the FACTS do not
support. Return the FULL corrected markdown. For each flagged sentence: delete it, or rewrite it so it states only
what the FACTS support. Do not add any new claim, number or link. Do not touch unflagged text. Keep the structure
(H1, H2s, Facts, Related). Output only <markdown>...</markdown> and then <questions>...</questions> (one question per
line for facts the client would need to supply, may be empty)."""


def _tag(text: str, tag: str) -> str:
    m = re.search(rf"<{tag}>(.*?)</{tag}>", text, re.S)
    return m.group(1).strip() if m else ""


def fact_block(facts: list[dict], limit_chars: int = 700) -> str:
    return "\n".join(f"- [{f['id']}] {f['text'][:limit_chars]}" for f in facts)


def link_candidates(index: Index, query: str, base: str, k: int = 14) -> list[tuple[str, str]]:
    """Live pages worth linking to: best-matching titles/headings, one per URL."""
    seen, out = set(), []
    for f in index.search(query, 60):
        u = f["source_url"]
        if u in seen or u.rstrip("/") == base.rstrip("/") or not u.startswith(base):
            continue
        if any(x in u for x in ("/terms", "/privacy", "/blog/")):
            continue
        seen.add(u)
        first = next((g for g in index.facts if g["source_url"] == u and g["kind"] == "page"), f)
        out.append((u, (first["text"] or u)[:90]))
        if len(out) >= k:
            break
    return out


def write_page(action: dict, queries: list[str], index: Index, base: str, existing: list[dict] | None, notes: str = "", must_include: list[dict] | None = None) -> dict:
    query = " ".join([action.get("title", ""), action.get("job", "")] + queries)
    ev = index.evidence(query, 28)
    for f in (existing or [])[:40]:
        if f not in ev:
            ev.append(f)
    for f in (must_include or []):
        if f not in ev:
            ev.insert(0, f)
    for fid in ("site:phone", "site:email", "site:hours:1", "site:area", "site:base"):
        f = next((g for g in index.facts if g["id"] == fid), None)
        if f and f not in ev:
            ev.append(f)
    links = link_candidates(index, query, base)
    user = (f"ACTION: {action.get('kind')} - {action.get('title')}\nJOB: {action.get('job')}\n"
            f"BUYER QUERIES THIS PAGE MUST ANSWER:\n" + "\n".join(f"- {q}" for q in queries) + "\n\n"
            f"FACTS:\n{fact_block(ev)}\n\nLINK CANDIDATES (only these may be linked):\n"
            + "\n".join(f"- [{t}]({u})" for u, t in links))
    if existing:
        user += ("\n\nEXISTING PAGE (this is an EXTEND: keep every true passage, add the missing sub-query "
                 "answers as new H2 sections, tighten the opening answer; copy unchanged passages verbatim):\n"
                 + "\n".join(f["text"] for f in existing[:60]))
    text, cost = llm(WRITER_SYS + ("\n\nBUSINESS RULES (override anything above that conflicts):\n" + notes if notes else ""), user, max_tokens=5000)
    return {"slug": _tag(text, "slug") or re.sub(r"[^a-z0-9]+", "-", action.get("title", "page").lower()).strip("-"),
            "meta": _tag(text, "meta"), "markdown": _tag(text, "markdown"),
            "questions": [q.strip("- ").strip() for q in _tag(text, "questions").split("\n") if q.strip()],
            "cost_usd": cost, "links": links, "facts_used": [f["id"] for f in ev]}


def rewrite(markdown: str, flagged: list[dict], index: Index, query: str, notes: str = "") -> tuple[str, list[str], float]:
    ev = index.evidence(query, 24)
    flag = "\n".join(f"- \"{c['text']}\" -> {c['verdict']}: {c['check_note']}" for c in flagged)
    user = f"FACTS:\n{fact_block(ev)}\n\nFLAGGED:\n{flag}\n\nPAGE:\n{markdown}"
    text, cost = llm(REWRITE_SYS + ("\n\nBUSINESS RULES:\n" + notes if notes else ""), user, max_tokens=5000)
    md = _tag(text, "markdown")
    qs = [q.strip("- ").strip() for q in _tag(text, "questions").split("\n") if q.strip()]
    return (md or markdown), qs, cost


AI_TELLS = re.compile(
    r"\b(delve|seamless(?:ly)?|elevate[sd]?|cutting-edge|game-?changer|in today'?s|look no further|"
    r"unlock the (?:power|potential)|tapestry|testament to|navigate the complexities|robust|leverage[sd]?|"
    r"holistic|state-of-the-art|world-class|unparalleled|rest assured|whether you(?:'re| are))\b", re.I)


def ai_tells(markdown: str, no_em_dash: bool = False) -> list[str]:
    """`no_em_dash` is the company record's flag (rules.no_em_dash): zero em dashes instead of the generic three."""
    tells = sorted({m.group(0).lower() for m in AI_TELLS.finditer(markdown)})
    if markdown.count("—") > (0 if no_em_dash else 3):
        tells.append("em dash" if no_em_dash else "em-dash overuse")
    return tells


QFILTER_SYS = """You get QUESTIONS a copywriter wants to ask the client and the FACTS already known. For each question, say whether the
FACTS already answer it. Reply with JSON only: [{"i": <n>, "answered": true|false}]."""


def open_questions(questions: list[str], index: Index) -> tuple[list[str], float]:
    """Keep only the questions the facts really leave open (the writer over-asks)."""
    import json as _json

    from .util import parse_json
    if not questions:
        return [], 0.0
    ev, seen = [], set()
    for q in questions:
        for f in index.evidence(q, 6):
            if f["id"] not in seen:
                seen.add(f["id"])
                ev.append(f)
    user = "FACTS:\n" + fact_block(ev, 400) + "\n\nQUESTIONS:\n" + "\n".join(f"{i}. {q}" for i, q in enumerate(questions, 1))
    text, cost = llm(QFILTER_SYS, user, max_tokens=800)
    try:
        ans = {int(r["i"]): bool(r["answered"]) for r in parse_json(text)}
    except Exception:
        return questions, cost
    return [q for i, q in enumerate(questions, 1) if not ans.get(i, False)], cost
