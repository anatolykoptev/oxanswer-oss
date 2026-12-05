"""Information partners: the third-party sources the engines cite (directories, listings, marketplaces, media).

Ranks non-competitor, non-target domains by citation count, reads the cited pages through ox-browser, and
asks the model: what is it, who is listed, is the target listed, how does a business get listed. Output feeds
`sources[]` and off-site `listing` actions in diagnosis.json. Proposals only: nothing here submits or signs up.
"""
from __future__ import annotations

import json
import re
import subprocess
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.parse import urlparse

from . import evidence, llm

MAX_SOURCES = 10
MAX_THREADS = 15
OFFSITE_CHANNELS = ("directory", "review_marketplace", "media", "community", "video")
NON_OFFSITE_KINDS = ("official", "competitor", "other")
# Channels answered per thread/video by a person: the fix stage never drafts them (no LLM).
HUMAN_CHANNELS = ("community", "video")
HUMAN_CHANNEL_REASON = "answering threads/videos is written per thread by a person; answer drafting is a later task"
# Never "partners": engine / search plumbing and the target's own surfaces.
SKIP_HOSTS = ("google.", "bing.com", "chatgpt.com", "openai.com", "perplexity.ai", "anthropic.com", "gstatic.com", "wikipedia.org")


def _norm(s: str) -> str:
    return re.sub(r"[^a-z0-9]", "", s.lower())


def domain_of(url: str) -> str:
    h = urlparse(url).netloc.lower().removeprefix("www.")
    parts = h.split(".")
    return ".".join(parts[-3:]) if len(parts) > 2 and parts[-2] in ("co", "com", "org") else ".".join(parts[-2:])


def _is_root(url: str) -> bool:
    return urlparse(url).path.strip("/") == ""


def _slug_title(url: str) -> str:
    seg = [x for x in urlparse(url).path.split("/") if x]
    return re.sub(r"[-_+]+", " ", seg[-1]).strip() if seg else urlparse(url).netloc.removeprefix("www.")


def target_cited_answers(brief: dict, answers: list[dict]) -> int:
    """Answers whose cited_urls include the target's own domain (same unit as a source's `cited_answers`)."""
    target_dom = domain_of("https://" + brief["business"]["domain"])
    return sum(1 for a in answers if any(domain_of(u) == target_dom for u in set(a.get("cited_urls") or [])))


def rank_sources(brief: dict, answers: list[dict]) -> list[dict]:
    """Third-party domains by citation count. A domain whose name matches a business named in the answers
    is a competitor's own site, not a partner, and is dropped.

    Ranking is on CITED answers only. `retrieved` (answers whose retrieved_urls hit the domain) is a separate
    column: engines expose it unevenly (gemini never does), so it never enters the rank or any threshold; a
    domain that is only retrieved ranks after every cited one. `threads` lists every cited or retrieved URL."""
    target_dom = domain_of("https://" + brief["business"]["domain"])
    brands = {_norm(b) for a in answers for b in (a.get("brands_named") or []) if len(_norm(b)) >= 4}
    cites: dict[str, Counter] = defaultdict(Counter)
    retr: dict[str, Counter] = defaultdict(Counter)
    qids: dict[str, set] = defaultdict(set)
    rqids: dict[str, set] = defaultdict(set)
    cited_ans: Counter = Counter()
    retr_ans: Counter = Counter()
    alongside: dict[str, Counter] = defaultdict(Counter)
    th: dict[str, dict] = defaultdict(dict)

    def thread(d: str, u: str) -> dict:
        return th[d].setdefault(u, {"url": u, "cited": 0, "retrieved": 0, "query_ids": set(), "engines": set()})

    def keep(d: str) -> bool:
        return not (d == target_dom or any(h in d for h in SKIP_HOSTS))

    for a in answers:
        seen_c, seen_r = set(), set()
        for u in set(a.get("cited_urls") or []):
            d = domain_of(u)
            if not keep(d):
                continue
            cites[d][u] += 1
            qids[d].add(a["query_id"])
            seen_c.add(d)
            t = thread(d, u)
            t["cited"] += 1
            t["query_ids"].add(a["query_id"])
            t["engines"].add(a.get("engine"))
            for b in a.get("brands_named") or []:
                alongside[d][b] += 1
        for u in set(a.get("retrieved_urls") or []):
            d = domain_of(u)
            if not keep(d):
                continue
            retr[d][u] += 1
            rqids[d].add(a["query_id"])
            seen_r.add(d)
            t = thread(d, u)
            t["retrieved"] += 1
            t["query_ids"].add(a["query_id"])
            t["engines"].add(a.get("engine"))
        for d in seen_c:
            cited_ans[d] += 1
        for d in seen_r:
            retr_ans[d] += 1
    exposing = sorted({a.get("engine") for a in answers if a.get("retrieved_urls") and a.get("engine")})
    rows = []
    for d in set(cites) | set(retr):
        c = cites[d]
        labels = {_norm(d.split(".")[0]), _norm(d)}  # "av.land" is the brand "AV Land" only via the whole host
        is_competitor = any(len(lb) >= 4 and any(lb in b or b in lb for b in brands) for lb in labels)
        threads = sorted((t for u, t in th[d].items() if not _is_root(u)), key=lambda t: (-t["cited"], -t["retrieved"], t["url"]))[:MAX_THREADS]
        threads = [{**t, "query_ids": sorted(t["query_ids"]), "engines": sorted(e for e in t["engines"] if e)} for t in threads]
        rows.append({"domain": d, "citations": sum(c.values()), "cited_answers": cited_ans[d],
                     "urls": [u for u, _ in (c or retr[d]).most_common(3)],
                     "query_ids": sorted(qids[d]), "named_alongside": [b for b, _ in alongside[d].most_common(8)],
                     "retrieved": retr_ans[d], "retrieved_engines": exposing, "retrieved_query_ids": sorted(rqids[d]),
                     "threads": threads, "looks_like_competitor_site": is_competitor})
    rows.sort(key=lambda r: (-r["citations"], -r["retrieved"], r["domain"]))
    return rows


def source_counts(r: dict) -> dict:
    """The count/thread part of a `sources[]` row: pure data from answers.jsonl, no assessment."""
    return {"domain": r["domain"], "citations": r["citations"], "cited_answers": r["cited_answers"], "query_ids": r["query_ids"],
            "cited_urls": r["urls"] if r["citations"] else [], "named_alongside": r["named_alongside"], "retrieved": r["retrieved"],
            "retrieved_engines": r["retrieved_engines"], "retrieved_query_ids": r["retrieved_query_ids"], "threads": r["threads"]}


def top_sources(brief: dict, answers: list[dict]) -> list[dict]:
    return [r for r in rank_sources(brief, answers) if not r["looks_like_competitor_site"]][:MAX_SOURCES]


def rebuild_sources(brief: dict, answers: list[dict], stored: list[dict]) -> list[dict]:
    """Counts and threads from answers.jsonl, assessment (kind, route, caution) from the stored rows. No LLM, no network.
    A domain with no stored assessment is listed `assessed: false`; a stored one that dropped out is kept `stale: true`."""
    by = {s["domain"]: {k: v for k, v in s.items() if k != "stale"} for s in stored}
    pool = [r for r in rank_sources(brief, answers) if not r["looks_like_competitor_site"]]
    # Assessed and unassessed rows (no stored `kind`) have separate caps: an unassessed row can never push an assessed one out.
    ranked, n = [], {True: 0, False: 0}
    for r in pool:
        has = "kind" in by.get(r["domain"], {})
        if n[has] >= MAX_SOURCES:
            continue
        n[has] += 1
        ranked.append(r)
    out = [{**by[r["domain"]], **source_counts(r), "assessed": True} if "kind" in by.get(r["domain"], {})
           else {**source_counts(r), "assessed": False} for r in ranked]
    now = {r["domain"] for r in ranked}
    out += [{**s, "stale": True} for d, s in by.items() if d not in now]
    return out


def cached_profiles(raw: Path) -> dict[str, dict]:
    """Profiles already on disk (raw/diagnose/profiles.json); never fetches."""
    p = raw / "profiles.json"
    return json.loads(p.read_text()) if p.exists() else {}


def target_in_text(text: str, brief: dict) -> bool:
    t = _norm(text)
    biz = brief["business"]
    names = [biz["name"], biz["domain"], *biz.get("aliases", [])]
    return any(len(_norm(n)) >= 4 and _norm(n) in t for n in names)


def site_query_hits(domain: str, brief: dict) -> dict:
    """HEURISTIC: does `site:<domain> "<business>"` return pages on that domain (via go-search/mcpx)?"""
    q = f'site:{domain} "{brief["business"]["name"]}"'
    try:
        r = subprocess.run(["mcpx", "call", "search", "raw_web_search", f"query={q}", "limit=10", "--jq", "[.results[]?.url]"],
                           capture_output=True, text=True, timeout=45)
    except (OSError, subprocess.TimeoutExpired):
        return {"hits": None, "note": "site: query not run"}
    if r.returncode != 0:
        return {"hits": None, "note": f"site: query failed (exit {r.returncode})"}
    urls = [u for u in re.findall(r'"(https?://[^"]+)"', r.stdout) if domain in urlparse(u).netloc]
    return {"hits": urls[:3], "note": f"heuristic: {len(urls)} result(s) on {domain}"}


SYSTEM = """You assess third-party websites that AI answer engines cite, to decide whether a local business should be listed there.
Work only from the page excerpts and facts given. Never invent a listing process: if the pages show no submission route, say so and set submission_url to null.
Rules:
- kind: directory (business/vendor listings), review_marketplace (reviews, quotes, booking marketplace), media (editorial, roundups, blogs), community (forum, social, Q&A), video (YouTube and other video platforms), official (brand/government), competitor, other.
- who_is_listed: what the cited pages show (types of businesses and 3-6 example names present in the excerpts); do not guess beyond them.
- target_listed: yes only if the target's name or domain appears in the evidence given (target_found_in_fetched_text or site_query_hits); no only if the fetched pages are a listing/roundup of this kind and the target is absent; otherwise unknown.
- how_to_get_listed: the route as visible (submission or claim page, free or paid, criteria, curation). submission_url must be one of the URLs given in listing_links / fetched pages.
- worth_it: high = cited for several of our queries and open to the business; medium = cited and listable but one query or paid/curated; low = a competitor's site, a brand's own site, a closed or irrelevant source.
- Respect the content rules; if listing there would conflict with them set rule_conflict.
- Proposals only: no account creation, submission or outreach is performed by this system; the human acts.
"""

SCHEMA = {
    "type": "object",
    "properties": {
        "kind": {"type": "string", "enum": [*OFFSITE_CHANNELS, *NON_OFFSITE_KINDS]},
        "what_it_is": {"type": "string"},
        "who_is_listed": {"type": "string"},
        "target_listed": {"type": "string", "enum": ["yes", "no", "unknown"]},
        "target_listed_evidence": {"type": "string"},
        "how_to_get_listed": {"type": "string"},
        "submission_url": {"type": ["string", "null"]},
        "criteria": {"type": ["string", "null"]},
        "worth_it": {"type": "string", "enum": ["high", "medium", "low"]},
        "reason": {"type": "string"},
        "rule_conflict": {"type": ["string", "null"], "description": "ONLY when being listed there is itself forbidden by the content rules; otherwise null"},
        "listing_caution": {"type": ["string", "null"], "description": "what the profile must not contain to respect the content rules (e.g. no rating claims); null if nothing"},
    },
    "required": ["kind", "what_it_is", "who_is_listed", "target_listed", "target_listed_evidence", "how_to_get_listed",
                 "submission_url", "criteria", "worth_it", "reason", "rule_conflict", "listing_caution"],
}


def analyse_source(src: dict, brief: dict, rules: list[str], qtext: dict[str, str], profiles: dict[str, dict], extra: dict[str, dict]) -> tuple[dict, float, int]:
    from .gaps import profile_block
    pages = [profiles[u] for u in src["urls"] if u in profiles]
    fetched_ok = [p for p in pages if p.get("status") == 200]
    texts = " ".join((p.get("full_text") or p.get("text_excerpt") or "") for p in fetched_ok) + " ".join(e.get("text", "") for e in extra.values())
    found = target_in_text(texts, brief)
    links = [l for p in fetched_ok for l in p.get("listing_links", [])]
    allowed_urls = set(src["urls"]) | {l["url"] for l in links} | set(extra)
    block = "\n\n".join(profile_block(p) for p in pages) or "(no cited page could be fetched)"
    extra_block = "\n\n".join(f"SUBMISSION/ABOUT PAGE {u} (via {e['fetcher']}):\n{e['text'][:2500]}" for u, e in extra.items())
    user = f"""TARGET: {brief['business']['name']} ({brief['business']['domain']}), {brief['business'].get('city','')}
CONTENT RULES: {rules or 'none'}
SOURCE DOMAIN: {src['domain']}  (cited {src['citations']}x, read but not necessarily cited in {src.get('retrieved', 0)} answers, across queries: {[ (q, qtext.get(q,'')) for q in src['query_ids'][:6]]})
Businesses the engines named in those answers: {src['named_alongside']}
looks_like_competitor_site: {src['looks_like_competitor_site']}
target_found_in_fetched_text: {found}
site_query_hits: {json.dumps(src.get('site_query'))}
listing_links found on the fetched pages: {json.dumps(links[:8])}

CITED PAGES (fetched via ox-browser):
{block}

{extra_block}
"""
    out, cost, ms = llm.structured(SYSTEM, user, SCHEMA, "source", max_tokens=4500)
    if out["submission_url"] and out["submission_url"] not in allowed_urls:
        out["submission_url"] = None
    # target_listed=yes needs evidence in hand
    if out["target_listed"] == "yes" and not (found or (src.get("site_query") or {}).get("hits")):
        out["target_listed"] = "unknown"
    out["_found_in_text"] = found
    out["_fetchers"] = sorted({f for p in pages for f in p.get("fetchers", [])})
    out["_fetched"] = f"{len(fetched_ok)}/{len(pages)}"
    return out, cost, ms


def run_sources(brief: dict, answers: list[dict], rules: list[str], raw: Path, qtext: dict[str, str]) -> tuple[list[dict], float, list[dict]]:
    """Returns (sources, cost, trace_notes)."""
    top = top_sources(brief, answers)
    ranked = [r for r in top if r["citations"] > 0]  # retrieved-only domains are listed unassessed, never paid for
    notes: list[dict] = []
    urls = [u for r in ranked for u in r["urls"]]
    profiles = evidence.load_profiles(raw, urls, need_key="listing_links")
    # submission / about candidates: top 2 listing links per source, fetched through ox-browser, cached
    cache_path = raw / "source_extra.json"
    extra_cache = json.loads(cache_path.read_text()) if cache_path.exists() else {}
    from ..common import web
    cand: dict[str, list[str]] = {}
    for r in ranked:
        links = [l["url"] for u in r["urls"] if profiles.get(u, {}).get("status") == 200 for l in profiles[u].get("listing_links", [])]
        cand[r["domain"]] = list(dict.fromkeys(links))[:2]
    todo = [u for us in cand.values() for u in us if u not in extra_cache]
    def get(u):
        x = web.read(u, max_length=4000, respect_robots=True)
        return u, {"text": x.get("text", ""), "fetcher": x["fetcher"], "ok": x.get("ok", False)}
    if todo:
        with ThreadPoolExecutor(3) as ex:
            for u, v in ex.map(get, todo):
                extra_cache[u] = v
        cache_path.write_text(json.dumps(extra_cache, indent=1, ensure_ascii=False))
    with ThreadPoolExecutor(3) as ex:
        for r, sq in zip(ranked, ex.map(lambda r: site_query_hits(r["domain"], brief), ranked)):
            r["site_query"] = sq

    def one(r):
        extra = {u: extra_cache[u] for u in cand[r["domain"]] if extra_cache.get(u, {}).get("ok") and extra_cache[u]["text"].strip()}
        try:
            return r, *analyse_source(r, brief, rules, qtext, profiles, extra), extra
        except Exception as e:  # one source failing must not drop the others
            notes.append({"step": f"source:{r['domain']}", "decision": "analysis failed, skipped", "reason": f"{type(e).__name__}: {str(e)[:120]}", "cost": 0.0, "ms": 0})
            return r, None, 0.0, 0, extra

    sources, total = [], 0.0
    with ThreadPoolExecutor(3) as ex:
        for r, out, cost, ms, extra in ex.map(one, ranked):
            total += cost
            if out is None:
                continue
            sources.append({**source_counts(r), "assessed": True, **{k: v for k, v in out.items() if not k.startswith("_")},
                            "fetched_pages": out["_fetched"], "fetchers": out["_fetchers"], "target_found_in_fetched_text": out["_found_in_text"],
                            "site_query": r.get("site_query"), "submission_pages_read": list(extra)})
            notes.append({"step": f"source:{r['domain']}", "decision": f"{out['kind']} worth_it={out['worth_it']} target_listed={out['target_listed']}",
                          "reason": f"{r['citations']} citations; fetched {out['_fetched']} via {','.join(out['_fetchers']) or 'n/a'}; route: {out['how_to_get_listed'][:160]}",
                          "cost": cost, "ms": ms})
    done = {s["domain"] for s in sources}
    failed = {r["domain"] for r in ranked} - done  # an assessment that failed is skipped, not listed as "not assessed"
    sources += [{**source_counts(r), "assessed": False} for r in top if r["domain"] not in done and r["domain"] not in failed]
    return sources, total, notes


PLAYBOOK = {
    "community": [
        "A named person from the business answers from their own account and says they work there.",
        "Answer the question in the first lines; link only to the page that answers it (the thread's our_page), and only where the thread allows links.",
        "Follow the subreddit or forum rules on self-promotion.",
        "Never post as a customer; make no review or rating claims. Nothing is posted by this system: a person posts.",
    ],
    "video": [
        "Record a short video that answers one query; put the page that answers it in the description.",
        "Nothing is uploaded by this system: a person publishes.",
    ],
    "media": ["Pitch one real case (a job the business actually did) to the editor; invent no claim."],
}


def _our_page(query_ids: list[str], gaps: list[dict]) -> str | None:
    for q in query_ids:
        for g in gaps:
            if q in g.get("query_ids", []) and g.get("target_page_url"):
                return g["target_page_url"]
    return None


def _title(s: dict, ch: str, qids: list[str], n: int) -> str:
    ids = ", ".join(qids[:6]) + ("..." if len(qids) > 6 else "")
    if ch == "community":
        return f"Answer the {n} thread{'s' if n != 1 else ''} on {s['domain']} the engines read ({ids})"
    if ch == "video":
        return f"Answer on video: the {n} video{'s' if n != 1 else ''} the engines cite for {ids}"
    verb = "Verify and correct the listing on" if s.get("target_listed") == "yes" else "Get listed on"
    return f"{verb} {s['domain']}"


def _num(act_id: str) -> int:
    return int(act_id.rsplit("-", 1)[1])


def listing_actions(sources: list[dict], existing: list[dict], gaps: list[dict], profiles: dict[str, dict], on_site: list[dict]) -> list[dict]:
    """Off-site `listing` actions, proposals only, one per listable assessed source (high first, then by citations).
    `existing` are the off-site actions already on file: a source that has one keeps its id, a new one takes the next
    free id (above every on-site id too), one whose source dropped out is kept with `stale: true`. Priority is assigned by `place_offsite`."""
    order = {"high": 0, "medium": 1, "low": 2}
    picks = [s for s in sources if s.get("assessed", True) and not s.get("stale") and s.get("citations", 0) > 0 and s.get("worth_it") in order and s["worth_it"] != "low"
             and s.get("kind") in OFFSITE_CHANNELS and not s.get("rule_conflict")]
    picks.sort(key=lambda s: (order[s["worth_it"]], -s["citations"]))
    picks = picks[:6]
    ids = {a["source_domain"]: a["id"] for a in existing if a.get("source_domain")}
    nxt = max([_num(a["id"]) for a in [*existing, *on_site]] + [0])
    acts = []
    for s in picks:
        ch = s["kind"]
        if s["domain"] in ids:
            aid = ids[s["domain"]]
        else:
            nxt += 1
            aid = f"act-{nxt:02d}"
        qids = sorted(set(s["query_ids"]) | set(s.get("retrieved_query_ids", [])))
        threads = [{"url": t["url"], "title": (profiles.get(t["url"]) or {}).get("title") or _slug_title(t["url"]), "query_ids": t["query_ids"],
                    "engines": t["engines"], "cited": t["cited"], "retrieved": t["retrieved"], "our_page": _our_page(t["query_ids"], gaps)}
                   for t in s.get("threads", [])]
        read = f" Engines also read it in {s['retrieved']} answers." if s.get("retrieved") else ""
        acts.append({
            "id": aid, "kind": "listing", "channel": ch, "title": _title(s, ch, qids, len(threads)),
            "job": f"Off-site presence on a source the engines cite ({ch.replace('_', ' ')})",
            "expected_effect": f"Hypothesis: {s['domain']} is cited {s['citations']}x across {len(s['query_ids'])} queries ({', '.join(s['query_ids'][:6])});{read} "
                               f"{'being present there gives engines a second, independent source naming the business' if s['target_listed'] != 'yes' else 'a correct, complete listing keeps the existing citation accurate'}. {s['reason']}",
            "query_ids": s["query_ids"], "retrieved_query_ids": s.get("retrieved_query_ids", []), "target_url": s.get("submission_url"), "threads": threads,
            "outline": PLAYBOOK.get(ch, []) + [s["how_to_get_listed"]] + ([f"Criteria: {s['criteria']}"] if s.get("criteria") else []) + ([f"Profile must respect the content rules: {s['listing_caution']}"] if s.get("listing_caution") else []),
            "facts_needed": ["Owner's yes before any submission or account creation (proposal only; nothing is submitted by this system)"],
            "links_to": s["cited_urls"], "source_domain": s["domain"],
        })
    kept = {a["source_domain"] for a in acts}
    for a in existing:
        if a.get("source_domain") and a["source_domain"] not in kept:
            acts.append({**a, "stale": True})
    return acts


def place_offsite(on_site: list[dict], offsite: list[dict], sources: list[dict], target_cited: int) -> list[dict]:
    """Final action order and `priority`. An off-site action whose source is cited in at least as many answers as the
    target's own domain goes right after the first on-site action; the others follow the on-site work; stale ones last.
    Only `priority` (and the list order) moves; ids never do."""
    cited = {s["domain"]: s.get("cited_answers", 0) for s in sources}
    fresh = [a for a in offsite if not a.get("stale")]
    strong = [a for a in fresh if target_cited > 0 and cited.get(a["source_domain"], 0) >= target_cited]  # a target the engines never cite promotes nothing
    rest = [a for a in fresh if a not in strong]
    first = sorted(on_site, key=lambda a: a["priority"])
    seq = first[:1] + strong + first[1:] + rest + [a for a in offsite if a.get("stale")]
    return [{**a, "priority": i} for i, a in enumerate(seq, 1)]


def is_human_channel(action: dict) -> bool:
    return action.get("kind") == "listing" and action.get("channel") in HUMAN_CHANNELS


def plan_offsite(on_site: list[dict], existing: list[dict], sources: list[dict], brief: dict, answers: list[dict],
                 gaps: list[dict], profiles: dict[str, dict]) -> list[dict]:
    """THE one place off-site actions are built and placed; `run()` and `rebuild_offsite` both call it.
    `on_site` (required) is every non-off-site action: new ids start above them. `existing` are the off-site actions
    already on file (empty on a first diagnose). Returns the full ordered action list with `priority` set."""
    offsite = listing_actions(sources, existing, gaps, profiles, on_site)
    return place_offsite(on_site, offsite, sources, target_cited_answers(brief, answers))
