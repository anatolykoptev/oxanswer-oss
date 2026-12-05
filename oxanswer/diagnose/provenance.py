"""Provenance for claims (CONTRACT Principles 1): a quote counts only if it is found verbatim in the fetched text."""
from __future__ import annotations

import re
import unicodedata


def norm(s: str) -> str:
    s = unicodedata.normalize("NFKC", s).lower()
    s = s.replace("’", "'").replace("‘", "'").replace("“", '"').replace("”", '"').replace("–", "-").replace("—", "-")
    return re.sub(r"[\s ]+", " ", s).strip()


def page_text(profile: dict) -> str:
    return profile.get("full_text") or profile.get("text_excerpt") or ""


def verify(quote: str, text: str) -> bool:
    q = norm(quote).strip(" .…\"'")
    return len(q) >= 12 and q in norm(text)


def check(items: list[dict], profiles: dict[str, dict], source_kind: str = "cited_source") -> tuple[list[dict], int]:
    """items: [{url, quote}] from the model. Returns (verified provenance entries, number rejected)."""
    out, rejected = [], 0
    seen = set()
    for it in items:
        p = profiles.get(it.get("url", ""))
        if not p or p.get("status") != 200 or not verify(it.get("quote", ""), page_text(p)):
            rejected += 1
            continue
        key = (it["url"], norm(it["quote"]))
        if key in seen:
            continue
        seen.add(key)
        out.append({"source_kind": source_kind, "url": it["url"], "fetched_at": p.get("fetched_at"), "quote": it["quote"].strip(), "verified": True})
    return out, rejected
