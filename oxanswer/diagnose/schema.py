"""Structured-data and visible-text extraction from raw (no-JS) HTML. Stdlib only."""
from __future__ import annotations

import json
import re
from html.parser import HTMLParser

_SKIP = {"script", "style", "noscript", "template", "svg"}
_BLOCK_TAGS = {"li", "p", "h1", "h2", "h3", "h4", "h5", "h6"}


class _Page(HTMLParser):
    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.title = ""
        self.h1: list[str] = []
        self.h2: list[str] = []
        self.links: list[str] = []
        self.anchors: list[tuple[str, str]] = []
        self._a_href: str | None = None
        self._a_buf: list[str] = []
        self.meta: dict[str, str] = {}
        self.ldjson: list[str] = []
        self.itemtypes: list[str] = []
        self.text: list[str] = []
        self.flow: list[str] = []  # text pieces in order, with "\n" where a block (li, p, br, h1-h6) starts or ends
        self._stack: list[str] = []
        self._buf: list[str] = []
        self._in_ld = False
        self._ld: list[str] = []
        self._canonical = ""

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == "script" and "ld+json" in (a.get("type") or ""):
            self._in_ld, self._ld = True, []
            return
        if tag in _SKIP:
            self._stack.append(tag)
            return
        if tag in _BLOCK_TAGS or tag == "br":
            self.flow.append("\n")
        if tag == "meta":
            k = a.get("name") or a.get("property")
            if k and a.get("content") is not None:
                self.meta[k.lower()] = a["content"]
        elif tag == "link" and (a.get("rel") or "").lower() == "canonical":
            self._canonical = a.get("href") or ""
        elif tag == "a" and a.get("href"):
            self.links.append(a["href"])
            self._a_href, self._a_buf = a["href"], []
        if a.get("itemtype"):
            self.itemtypes.append(a["itemtype"].rsplit("/", 1)[-1])
        if tag in ("title", "h1", "h2"):
            self._stack.append(tag)
            self._buf = []

    def handle_endtag(self, tag):
        if tag in _BLOCK_TAGS:
            self.flow.append("\n")
        if tag == "a" and self._a_href is not None:
            self.anchors.append((self._a_href, " ".join("".join(self._a_buf).split())[:80]))
            self._a_href = None
        if tag == "script" and self._in_ld:
            self._in_ld = False
            self.ldjson.append("".join(self._ld))
            return
        if self._stack and self._stack[-1] == tag:
            self._stack.pop()
            if tag in ("title", "h1", "h2"):
                s = " ".join("".join(self._buf).split())
                if s:
                    if tag == "title":
                        self.title = s
                    elif tag == "h1":
                        self.h1.append(s)
                    else:
                        self.h2.append(s)
                self._buf = []

    def handle_data(self, data):
        if self._in_ld:
            self._ld.append(data)
            return
        if self._stack and self._stack[-1] in _SKIP:
            return
        if self._stack and self._stack[-1] in ("title", "h1", "h2"):
            self._buf.append(data)
        if self._stack and self._stack[-1] == "title":
            return
        s = data.strip()
        if self._a_href is not None:
            self._a_buf.append(data)
        if s:
            self.text.append(s)
            self.flow.append(" ".join(s.split()))


def _layout(flow: list[str]) -> str:
    """Visible text with block breaks kept as newlines; spaces/tabs collapsed inside a line, blank lines to one."""
    s = "".join(piece + " " for piece in flow)
    s = re.sub(r"[ \t]+", " ", s)
    s = re.sub(r" ?\n ?", "\n", s)
    s = re.sub(r"\n{2,}", "\n", s)
    return s.strip()


def _walk_types(node, out: list[str]) -> None:
    if isinstance(node, list):
        for n in node:
            _walk_types(n, out)
    elif isinstance(node, dict):
        t = node.get("@type")
        if isinstance(t, str):
            out.append(t)
        elif isinstance(t, list):
            out.extend(x for x in t if isinstance(x, str))
        for v in node.values():
            if isinstance(v, (dict, list)):
                _walk_types(v, out)


def jsonld_types(blocks: list[str]) -> tuple[list[str], int]:
    """(@type values in order of first appearance, count of blocks that failed to parse)."""
    types: list[str] = []
    bad = 0
    for b in blocks:
        try:
            _walk_types(json.loads(b), types)
        except (ValueError, TypeError):
            bad += 1
    seen: dict[str, None] = {}
    for t in types:
        seen.setdefault(t, None)
    return list(seen), bad


_PRICE = re.compile(r"\$\s?\d[\d,]*(?:\.\d{2})?")
_PHONE = re.compile(r"\(?\b\d{3}\)?[\s.-]\d{3}[\s.-]\d{4}\b")


_LISTING_WORDS = re.compile(r"add (your )?(business|company|listing|vendor)|list your|get listed|claim (your|this)|submit|"
                            r"join( us| as| the)?|become a (vendor|member|partner)|advertis|for (vendors|businesses|pros)|"
                            r"vendor (sign|apply)|apply|pricing|free listing", re.I)


def listing_links(anchors: list[tuple[str, str]], base_url: str, limit: int = 8) -> list[dict]:
    """Same-site links whose anchor text or path looks like 'get listed / claim / submit / advertise'."""
    from urllib.parse import urljoin, urlparse
    host = urlparse(base_url).netloc.removeprefix("www.")
    out, seen = [], set()
    for href, text in anchors:
        u = urljoin(base_url, href).split("#")[0]
        if urlparse(u).netloc.removeprefix("www.") != host or u in seen:
            continue
        if _LISTING_WORDS.search(text) or _LISTING_WORDS.search(urlparse(u).path.replace("-", " ").replace("/", " ")):
            seen.add(u)
            out.append({"url": u, "text": text})
    return out[:limit]


def analyze_html(html: str) -> dict:
    """What a non-JS fetcher (which is what most retrieval bots are) sees on this page."""
    p = _Page()
    try:
        p.feed(html)
        p.close()
    except Exception:  # malformed html: use what was parsed so far
        pass
    body = " ".join(p.text)
    words = len(body.split())
    types, bad = jsonld_types(p.ldjson)
    for it in p.itemtypes:
        if it not in types:
            types.append(it)
    low = body.lower()
    return {
        "title": p.title,
        "h1": p.h1[:3],
        "h2": p.h2[:20],
        "meta_description": p.meta.get("description", ""),
        "canonical": p._canonical,
        "words": words,
        "schema_types": types,
        "jsonld_blocks": len(p.ldjson),
        "jsonld_unparsable": bad,
        "prices": sorted(set(_PRICE.findall(body)))[:8],
        "has_phone": bool(_PHONE.search(body)),
        "has_faq_schema": "FAQPage" in types,
        "mentions_reviews": bool(re.search(r"\b(reviews?|rated|stars?)\b", low)),
        "mentions_warranty": "warranty" in low,
        "mentions_lead_time": bool(re.search(r"same[- ]day|next[- ]day|turnaround|within \d+|\d+\s*(hours?|days?)\b", low)),
        "internal_links": len(p.links),
        "anchors": p.anchors,
        "text_excerpt": _layout(p.flow)[:3500],
        # SPA shell heuristic: scripts dominate, almost no server-rendered words
        "js_only_suspect": words < 80 and len(html) > 2000,
    }
