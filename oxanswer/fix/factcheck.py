"""FACT-CHECKER: the reliability core.

A draft is split into sentences, an extractor LLM call turns them into atomic claims, a SEPARATE
verifier LLM call (different prompt, strict) judges each claim against retrieved facts as
supported / contradicted / no_evidence, and deterministic checks (prices, phones, hours, years,
durations, emails, links) must match a fact EXACTLY. A claim is verified only if both agree.
"""
from __future__ import annotations

import re
from concurrent.futures import ThreadPoolExecutor

from .retrieve import Index
from ..common import models
from .util import llm, now, parse_json

# ---------------------------------------------------------------- sentence units

_LINK = re.compile(r"\[([^\]]+)\]\(([^)]+)\)")
_SPLIT = re.compile(r"(?<=[.!?])\s+(?=[A-Z$\[(\"'])")


def units(markdown: str) -> list[dict]:
    """Checkable sentence units: {idx, line, text(exact substring of the line), plain}."""
    out = []
    for ln, raw in enumerate(markdown.split("\n")):
        s = raw.strip()
        if not s or s.startswith("#") or s.startswith("---") or s.startswith("<!--") or s.startswith("```"):
            continue
        body = re.sub(r"^(?:[-*]\s+|\d+\.\s+|>\s*)", "", s)
        if not _LINK.sub("", body).strip(" \t-*|·•,;:"):  # a pure link list: checked by link checker
            continue
        for part in _SPLIT.split(body):
            part = part.strip()
            if len(part) < 4:
                continue
            plain = _LINK.sub(lambda m: m.group(1), part).replace("**", "").replace("__", "").replace("`", "")
            out.append({"idx": len(out), "line": ln, "text": part, "plain": plain})
    return out


def drop_units(markdown: str, bad: list[dict]) -> str:
    lines = markdown.split("\n")
    for u in bad:
        lines[u["line"]] = lines[u["line"]].replace(u["text"], "", 1)
    kept = []
    for l in lines:
        if l.strip() and not l.strip(" -*>|·•"):
            continue  # only a bullet marker left
        kept.append(l.rstrip())
    # drop headings that now have no body
    out = []
    for i, l in enumerate(kept):
        if l.startswith("#"):
            j = i + 1
            while j < len(kept) and not kept[j].strip():
                j += 1
            if j >= len(kept) or kept[j].startswith("#"):
                if not l.startswith("# "):  # keep the H1 title
                    continue
        out.append(l)
    return re.sub(r"\n{3,}", "\n\n", "\n".join(out)).strip() + "\n"


# ---------------------------------------------------------------- deterministic checks

_NUM_WORDS = {"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9,
              "ten": 10, "eleven": 11, "twelve": 12, "sixteen": 16, "twenty": 20}
_PATTERNS = {
    "price": re.compile(r"\$\s?\d[\d,]*(?:\.\d+)?"),
    "phone": re.compile(r"\(?\b\d{3}\)?[\s.-]?\d{3}[\s.-]?\d{4}\b"),
    "email": re.compile(r"[\w.+-]+@[\w-]+\.[\w.-]+"),
    "time": re.compile(r"\b\d{1,2}(?::\d{2})?\s?(?:am|pm|a\.m\.|p\.m\.)", re.I),
    "year": re.compile(r"\b(?:19|20)\d{2}\+?"),
    "duration": re.compile(r"\b(\d+|" + "|".join(_NUM_WORDS) + r")[\s-]+(?:business |working )?(minutes?|hours?|days?|weeks?|months?|years?)\b", re.I),
    "percent": re.compile(r"\b\d+(?:\.\d+)?\s?%"),
    "count": re.compile(r"\b\d+(?:\.\d+)?\+?\s+(?:(?:five-star|google)\s+)*(?:reviews|customers|clients|cars|jobs|vehicles|years)\b", re.I),
}


def _norm(s: str) -> str:
    s = s.lower().replace(",", "").replace("–", "-").replace("—", "-")
    s = re.sub(r"[\s.]+", "", s)
    return s


def _canon(kind: str, tok: str) -> str:
    t = tok.lower().strip()
    if kind == "phone":
        return re.sub(r"\D", "", t)
    if kind == "duration":
        m = re.match(r"(\w+)[\s-]+(?:business |working )?(\w+?)s?$", t)
        if m:
            n = _NUM_WORDS.get(m.group(1), m.group(1))
            return f"{n}{m.group(2)}"
    if kind == "count":  # "9 Google reviews" and "9 reviews" are the same count; the qualifier is the verifier's job
        m = re.match(r"(\d+(?:\.\d+)?\+?)\s+(?:(?:five-star|google)\s+)*(\w+)$", t)
        if m:
            return m.group(1) + m.group(2)
    return _norm(t)


def entities(text: str) -> list[tuple[str, str]]:
    found = []
    for kind, rx in _PATTERNS.items():
        for m in rx.finditer(text):
            found.append((kind, m.group(0)))
    return found


def _fact_entities(text: str) -> set[str]:
    s = set()
    for kind, tok in entities(text):
        s.add(_canon(kind, tok))
    # "sixteen years" style number words and bare digits in facts
    for m in re.finditer(r"\b(\w+)[\s-]+(?:business |working )?(minutes?|hours?|days?|weeks?|months?|years?)\b", text, re.I):
        n = _NUM_WORDS.get(m.group(1).lower(), m.group(1).lower())
        s.add(f"{n}{m.group(2).lower().rstrip('s')}")
    return s


def deterministic(claim: str, evidence_texts: list[str]) -> list[str]:
    """Every price/phone/email/time/year/duration/percent in the claim must appear in the evidence."""
    have: set[str] = set()
    blob = " ".join(evidence_texts)
    for t in evidence_texts:
        have |= _fact_entities(t)
    problems = []
    for kind, tok in entities(claim):
        c = _canon(kind, tok)
        if c in have or _norm(tok) in _norm(blob):
            continue
        if kind == "year" and not tok.endswith("+") and re.sub(r"\D", "", tok) in re.sub(r"\D", " ", blob).split():
            continue
        problems.append(f"{kind} '{tok}' not found in the cited facts")
    return problems


# ---------------------------------------------------------------- LLM prompts

EXTRACT_SYS = """You split a marketing draft for a local business into ATOMIC CLAIMS for a fact-checker.
A claim is one checkable factual assertion: a price, fee, hour, area, location, phone/email, credential,
certification, warranty, lead time, which cars or services are covered, how a service is performed, a number,
a year, a comparison, or a technical statement about cars. Split compound sentences into separate claims
and make each claim self-contained (replace 'it', 'we', 'this' with the subject).
Skip pure calls to action ('Call us'), questions, and opinions that assert nothing checkable.
Do not drop a claim because it seems harmless; do not add claims that are not in the text.
Reply with JSON only: [{"sentence_idx": <int>, "claim": "<self-contained claim>"}]. Every claim must carry
the idx of the sentence it comes from."""

VERIFY_SYS = """You are a strict fact-checker. For each claim you get EVIDENCE: numbered facts taken from the
client's own live website and CMS. Decide using ONLY that evidence, never your own knowledge:
- "supported": the evidence states the claim, or it follows from it directly with no added detail.
- "contradicted": the evidence states something that conflicts with the claim (different price, city, hours, year range, scope, certification, affiliation).
- "no_evidence": the evidence does not settle it. ANY detail in the claim that the evidence lacks (a number, a time frame, a warranty, a certification, a place, a model, a guarantee, a comparison, a superlative) makes it no_evidence even if the rest matches.
Evidence whose id starts with "expert:" is the business owner's own statement in an interview: it is ground truth for exactly what it says, never for more.
Be skeptical: plausible is not supported. Reply with JSON only:
[{"i": <claim number>, "verdict": "supported|contradicted|no_evidence", "fact_ids": ["<ids of the facts you relied on or that conflict>"], "note": "<max 20 words>"}]"""


def extract_claims(us: list[dict]) -> tuple[list[dict], float]:
    if not us:
        return [], 0.0
    listing = "\n".join(f"[{u['idx']}] {u['plain']}" for u in us)
    text, cost = llm(EXTRACT_SYS, "Sentences:\n" + listing, max_tokens=10000, role="extractor")
    raw = parse_json(text)
    out, valid = [], {u["idx"] for u in us}
    for r in raw:
        try:
            idx = int(r["sentence_idx"])
        except (KeyError, ValueError, TypeError):
            continue
        if idx in valid and str(r.get("claim", "")).strip():
            out.append({"sentence_idx": idx, "text": r["claim"].strip()})
    return out, cost


def verify_batch(claims: list[dict], index: Index) -> tuple[list[dict], float]:
    blocks, cache = [], {}
    for n, c in enumerate(claims, 1):
        ev = index.evidence(c["text"], 10)
        for f in ev:
            cache[f["id"]] = f
        c["_ev"] = ev
        blocks.append(f"CLAIM {n}: {c['text']}\nEVIDENCE:\n" + "\n".join(f"- [{f['id']}] {f['text'][:600]}" for f in ev))
    text, cost = llm(VERIFY_SYS, "\n\n".join(blocks), max_tokens=8000, role="verifier")
    res = {int(r["i"]): r for r in parse_json(text) if isinstance(r, dict) and "i" in r}
    for attempt in range(3):  # the verifier skipped some claims: ask again, then one claim per call
        missing = [n for n in range(1, len(claims) + 1) if n not in res]
        if not missing:
            break
        groups = [missing] if attempt == 0 else [[n] for n in missing]
        for g in groups:
            sub = "\n\n".join(blocks[n - 1] for n in g)
            text2, c2 = llm(VERIFY_SYS, sub, max_tokens=8000, role="verifier")
            cost += c2
            try:
                res.update({int(r["i"]): r for r in parse_json(text2) if isinstance(r, dict) and "i" in r and int(r["i"]) in g})
            except Exception:
                pass
    out = []
    for n, c in enumerate(claims, 1):
        r = res.get(n) or {"verdict": "no_evidence", "fact_ids": [], "note": "verifier returned no verdict"}
        verdict = r.get("verdict", "no_evidence")
        if verdict not in ("supported", "contradicted", "no_evidence"):
            verdict = "no_evidence"
        ids = [i for i in r.get("fact_ids", []) if i in cache]
        out.append({"verdict": verdict, "fact_ids": ids, "note": str(r.get("note", ""))[:300]})
    return out, cost


def check_text(markdown: str, index: Index, known_urls: set[str] | None = None, base: str = "", rules=None, reread: bool = False) -> dict:
    """Full check of one draft. Returns {units, claims, cost_usd}; each claim has verified:bool."""
    us = units(markdown)
    claims, cost = extract_claims(us)
    # verify in parallel batches of 8
    batches = [claims[i:i + 8] for i in range(0, len(claims), 8)]
    with ThreadPoolExecutor(4) as ex:
        results = list(ex.map(lambda b: verify_batch(b, index), batches))
    flat = []
    for b, (rs, c) in zip(batches, results):
        cost += c
        flat += list(zip(b, rs))
    out = []
    by_id = {f["id"]: f for f in index.facts}
    for c, r in flat:
        cited = [by_id[i] for i in r["fact_ids"] if i in by_id]
        ev_texts = [f["text"] for f in (cited or c["_ev"])]
        det = deterministic(c["text"], ev_texts)
        verified = r["verdict"] == "supported" and not det and bool(cited)  # a claim with no cited fact has no provenance
        note = r["note"] if (cited or r["verdict"] != "supported") else "no fact cited by the verifier: a claim without provenance is not verified"
        if det:
            note = "DETERMINISTIC: " + "; ".join(det) + (f" | verifier: {r['verdict']}" if r["verdict"] != "supported" else "")
        first = cited[0] if cited else None
        out.append({
            "text": c["text"], "sentence_idx": c["sentence_idx"],
            "fact_id": r["fact_ids"][0] if r["fact_ids"] else None,
            "fact_ids": r["fact_ids"],
            "source_url": first["source_url"] if first else None,
            "verdict": r["verdict"], "verified": verified, "check_note": note,
        })
    # a sentence with no extracted claim at all that contains hard entities is checked directly, against a fact that carries them
    covered = {c["sentence_idx"] for c in out}
    for u in us:
        if u["idx"] in covered:
            continue
        if entities(u["plain"]):
            ev = index.evidence(u["plain"], 10)
            hit = next((f for f in ev if not deterministic(u["plain"], [f["text"]])), None)
            out.append({"text": u["plain"], "sentence_idx": u["idx"], "fact_id": hit["id"] if hit else None,
                        "fact_ids": [hit["id"]] if hit else [], "source_url": hit["source_url"] if hit else None,
                        "verdict": "supported" if hit else "no_evidence", "verified": bool(hit),
                        "check_note": "unextracted sentence with hard facts; " + ("every price/phone/hour/year matches a fact" if hit else "no fact carries these figures")})
    out += _guards(us, markdown, index, known_urls, base, rules)
    attach_provenance(out, index, reread)
    return {"units": us, "claims": out, "cost_usd": cost}


def _guards(us: list[dict], markdown: str, index: Index, known_urls, base: str, rules) -> list[dict]:
    """Deterministic per-sentence guards: the business's owner rules, and links that must point at real pages."""
    out = []
    if rules is not None:
        for u in us:
            hits = rules.hits(u["plain"], index.blob)
            if hits:
                out.append({"text": u["plain"], "sentence_idx": u["idx"], "fact_id": None, "fact_ids": [], "source_url": None,
                            "verdict": "contradicted", "verified": False, "check_note": "RULE: " + "; ".join(hits)})
    if known_urls is not None:
        for m in _LINK.finditer(markdown):
            url = m.group(2).strip()
            full = url if url.startswith("http") else (base.rstrip("/") + "/" + url.lstrip("/") if base else url)
            if full.rstrip("/") not in known_urls and url.split("#")[0].rstrip("/") not in known_urls:
                ln = markdown[: m.start()].count("\n")
                su = [u for u in us if u["line"] == ln]
                out.append({"text": f"links to {url}", "sentence_idx": su[0]["idx"] if su else -1, "fact_id": None, "fact_ids": [],
                            "source_url": None, "verdict": "no_evidence", "verified": False,
                            "check_note": "LINK: target is not a page on the live site or a page in this run"})
    return out


def carry_forward(prev: dict, markdown: str, index: Index, known_urls, base: str, rules, reread: bool = False) -> dict:
    """After sentences were DROPPED nothing new needs the LLM: surviving sentences keep their verdicts (matched by text) and only the
    deterministic guards run again. This makes the drop loop converge instead of re-rolling the extractor."""
    us = units(markdown)
    old = {u["idx"]: u["plain"] for u in prev["units"]}
    new_idx = {u["plain"]: u["idx"] for u in us}
    kept = []
    for c in prev["claims"]:
        if c["check_note"].startswith(("RULE:", "LINK:")):
            continue
        plain = old.get(c["sentence_idx"])
        if plain in new_idx:
            kept.append(dict(c, sentence_idx=new_idx[plain]))
    kept += _guards(us, markdown, index, known_urls, base, rules)
    attach_provenance(kept, index, reread)
    return {"units": us, "claims": kept, "cost_usd": 0.0}


# ---------------------------------------------------------------- provenance + re-read

_PAGE_CACHE: dict[str, str] = {}
_KIND = {"live_site": "live_page", "owner_docs": "owner_docs", "expert_interview": "expert_interview"}


def _norm_text(t: str) -> str:
    return re.sub(r"[^a-z0-9$%@.]+", " ", (t or "").lower()).strip()


def _live_text(url: str) -> str | None:
    """Current text of a live page. Uses the shared ox-browser reader when it exists, else a plain fetch."""
    if url in _PAGE_CACHE:
        return _PAGE_CACHE[url] or None
    txt = ""
    try:
        try:
            from oxanswer.common import web  # type: ignore
            txt = str(web.read(url))
        except Exception:
            from .facts import get, page_blocks
            _, blocks = page_blocks(get(url))
            txt = " ".join(b[2] for b in blocks)
    except Exception:
        txt = ""
    _PAGE_CACHE[url] = txt
    return txt or None


_OWN_CACHE: dict[str, str | None] = {}


def _own_text(url: str) -> str | None:
    if url not in _OWN_CACHE:
        try:
            from .facts import get, page_blocks
            _, blocks = page_blocks(get(url))
            _OWN_CACHE[url] = " ".join(b[2] for b in blocks)
        except Exception:
            _OWN_CACHE[url] = None
    return _OWN_CACHE[url]


def attach_provenance(claims: list[dict], index: Index, reread: bool) -> None:
    """Each claim gets provenance {source_kind, url|question_id, fetched_at|answered_at, by, quote, reread}. With reread=True the
    live page behind a verified page-quote is fetched again and the quote must still be there, else the claim is rejected."""
    by_id = {f["id"]: f for f in index.facts}
    built = getattr(index, "built_at", None)
    urls = {by_id[c["fact_id"]]["source_url"] for c in claims if c.get("verified") and c.get("fact_id") in by_id
            and by_id[c["fact_id"]]["kind"] == "page"}
    if reread and urls:
        with ThreadPoolExecutor(6) as ex:
            list(ex.map(_live_text, urls))
    stamp, (prov_name, model_id) = now(), models.spec("verifier")
    for c in claims:
        if "checked_at" not in c:  # a claim carried forward keeps the time and model of its own check
            c["checked_at"], c["checker"] = stamp, {"provider": prov_name, "model": model_id}
        f = by_id.get(c.get("fact_id") or "")
        if not f:
            c["provenance"] = None
            continue
        sk = f.get("source_kind", "live_site")
        prov = {"source_kind": _KIND.get(sk, sk), "quote": f["text"][:600], "reread": "not_applicable"}
        if sk == "expert_interview":
            prov.update({"question_id": f.get("source"), "answered_at": f.get("at"), "by": f.get("by")})
        else:
            prov.update({"url": f["source_url"], "fetched_at": built})
        if reread and sk == "live_site" and f["kind"] == "page" and c.get("verified"):
            live = _live_text(f["source_url"])
            own = _own_text(f["source_url"])  # a shared reader that parses differently must not reject what our own fetch still shows
            if any(t is not None and _norm_text(f["text"]) in _norm_text(t) for t in (live, own)):
                prov["reread"] = "quote_found"
            else:
                prov["reread"] = "quote_not_found"
                c["verified"] = False
                c["verdict"] = "no_evidence"
                c["check_note"] = "RE-READ: the supporting quote was not found on the live page now: " + (c.get("check_note") or "")
        c["provenance"] = prov
