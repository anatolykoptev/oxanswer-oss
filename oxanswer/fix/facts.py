"""FACTS: the only ground truth a draft may rely on.

Built ONLY from the client's live, published site: every sitemap URL rendered as HTML (text blocks)
plus the site's public read-only REST (site settings: phone/hours/area; service price facts).
Nothing here is written by an LLM. Every fact has an id and a source URL.
"""
from __future__ import annotations

import json
import re
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from html.parser import HTMLParser

from .util import now, read_json, run_dir, trace, write_json

UA = {"User-Agent": "oxanswer-fix/0.1 (read-only fact collection)"}
SKIP_TAGS = {"script", "style", "noscript", "svg", "nav", "footer", "form", "button", "picture", "iframe"}
BLOCK_TAGS = {"h1", "h2", "h3", "h4", "p", "li", "dt", "dd", "blockquote", "td", "th", "figcaption", "summary"}


def get(url: str, timeout: int = 30) -> str:
    req = urllib.request.Request(url, headers=UA)
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return r.read().decode("utf-8", "replace")


class _Text(HTMLParser):
    """Collect text blocks (with the nearest heading) from <main> only."""

    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.in_main = 0
        self.skip = 0
        self.cur: list[str] | None = None
        self.cur_tag = ""
        self.heading = ""
        self.blocks: list[tuple[str, str, str]] = []  # (tag, heading, text)

    def handle_starttag(self, tag, attrs):
        if tag == "main":
            self.in_main += 1
        if not self.in_main:
            return
        if tag in SKIP_TAGS:
            self.skip += 1
        if tag in BLOCK_TAGS and not self.skip:
            self._flush()
            self.cur, self.cur_tag = [], tag
        a = dict(attrs)
        if tag == "a" and self.cur is not None and a.get("href", "").startswith(("tel:", "mailto:")):
            pass

    def handle_endtag(self, tag):
        if tag == "main" and self.in_main:
            self._flush()
            self.in_main -= 1
        if not self.in_main:
            return
        if tag in SKIP_TAGS and self.skip:
            self.skip -= 1
        if tag in BLOCK_TAGS:
            self._flush()

    def handle_data(self, data):
        if self.in_main and not self.skip and self.cur is not None:
            self.cur.append(data)

    def _flush(self):
        if self.cur is None:
            return
        text = re.sub(r"\s+", " ", " ".join(self.cur)).strip()
        if text:
            if self.cur_tag in ("h1", "h2", "h3"):
                self.heading = text
            self.blocks.append((self.cur_tag, self.heading, text))
        self.cur = None


def page_blocks(html: str) -> tuple[str, list[tuple[str, str, str]]]:
    m = re.search(r"<title>(.*?)</title>", html, re.S)
    title = re.sub(r"\s+", " ", m.group(1)).strip() if m else ""
    p = _Text()
    p.feed(html)
    p._flush()
    return title, p.blocks


def sitemap_urls(base: str) -> list[str]:
    urls: list[str] = []
    idx = get(base + "/sitemap.xml")
    for sm in re.findall(r"<loc>([^<]+)</loc>", idx):
        if sm.endswith(".xml"):
            urls += re.findall(r"<loc>([^<]+)</loc>", get(sm))
        else:
            urls.append(sm)
    seen, out = set(), []
    for u in urls:
        u = u.strip()
        if u not in seen:
            seen.add(u)
            out.append(u)
    return out


def _slug(url: str, base: str) -> str:
    p = url.replace(base, "").strip("/")
    return re.sub(r"[^a-z0-9]+", "-", p.lower()).strip("-") or "home"


def build_facts(run_id: str, base: str) -> dict:
    rd = run_dir(run_id)
    t0 = __import__("time").monotonic()
    facts: list[dict] = []

    def add(fid, text, url, kind, section=""):
        facts.append({"id": fid, "kind": kind, "source_kind": "live_site", "text": text, "source_url": url, "section": section})

    # 1. live pages
    urls = sitemap_urls(base)
    urls = [u for u in urls if u.rstrip('/') != base] + [u for u in urls if u.rstrip('/') == base]  # home last: detail pages own shared text
    with ThreadPoolExecutor(8) as ex:
        htmls = list(ex.map(lambda u: _safe(get, u), urls))
    seen_text: dict[str, str] = {}
    raw = rd / "raw" / "fix"
    raw.mkdir(parents=True, exist_ok=True)
    for u, h in zip(urls, htmls):
        if not h:
            continue
        title, blocks = page_blocks(h)
        s = _slug(u, base)
        n = 0
        for tag, heading, text in blocks:
            if len(text) < 12 or text in seen_text:  # drop boilerplate repeated across pages
                continue
            seen_text[text] = u
            n += 1
            add(f"page:{s}:{n}", text, u, "page", heading if tag not in ("h1", "h2", "h3") else text)
    # 2. site settings (structured, read-only public REST; tolerant of each CMS's field names)
    ss = _json(base + "/api/globals/site-settings") or {}
    bname = ss.get("businessName") or "the business"
    su = base + "/contact"
    add("site:name", f"The business is called {bname}.", base + "/", "site")
    if ss.get("phone"):
        add("site:phone", f"Phone: {ss['phone']}", su, "site")
    email = ss.get("email") or ss.get("contactEmail")
    if email:
        add("site:email", f"Email: {email}", su, "site")
    for i, h in enumerate(ss.get("hours") or []):
        add(f"site:hours:{i+1}", f"Hours: {h['days']}, {h['hours']}", su, "site")
    if ss.get("locality"):
        add("site:base", f"Based in {ss['locality']}.", base + "/", "site")
    if "streetAddress" in ss:
        if ss.get("streetAddress"):
            add("site:address", f"Street address: {ss['streetAddress']}", su, "site")
        else:
            add("site:no-address", "No public street address is published.", su, "site")
    if ss.get("pendingNote"):
        add("site:mobile", ss["pendingNote"], su, "site")
    if ss.get("serviceArea"):
        add("site:area", ss["serviceArea"], su, "site")
    cities = ss.get("serviceCities") or []
    main = [c["name"] for c in cities if c.get("zone") == "main"]
    other = [c["name"] for c in cities if c.get("zone") != "main"]
    if main:
        add("site:cities-main", "Main service area towns: " + ", ".join(main), su, "site")
    if other:
        add("site:cities-outer", "Further out (call first): " + ", ".join(other), su, "site")
    for k in ("disclaimer", "footerBlurb", "coiStatement"):
        if ss.get(k):
            add(f"site:{k}", ss[k], base + "/", "site")
    if ss.get("founderName"):
        add("site:founder", f"{ss['founderName']}, {ss.get('founderRole') or 'Founder'}, leads {bname}.", base + "/about", "site")
    if ss.get("googleRating"):
        add("site:rating", f"Google rating {ss['googleRating']} out of 5 from {ss['googleReviewCount']} reviews (as of {str(ss['googleReviewsAsOf'])[:10]}).",
            ss.get("googleProfileUrl") or base + "/reviews", "site")
    # 3. service prices / facts (published docs only; CMS drafts are never ground truth)
    sv = (_json(base + "/api/services?limit=100&depth=0") or {}).get("docs", [])
    for s in sv:
        if s.get("_status") != "published":
            continue
        url = f"{base}/services/{s['slug']}"
        add(f"service:{s['slug']}:title", f"{s['title']} is a service {bname} offers.", url, "service")
        if s.get("summary"):
            add(f"service:{s['slug']}:summary", s["summary"], url, "service")
        for i, f in enumerate(s.get("facts") or []):
            note = f" ({f['note']})" if f.get("note") else ""
            add(f"service:{s['slug']}:fact{i+1}", f"{s['title']}: {f['label']} {f['value']}{note}", url, "price")
    # 4. the owner's own written statements (read-only docs), curated per business
    from .owner_facts import owner_facts
    for fid, text, src, kind in owner_facts(base):
        facts.append({"id": fid, "kind": kind, "source_kind": "owner_docs", "text": text, "source_url": src, "section": ""})
    brief = read_json(rd / "brief.json") if (rd / "brief.json").exists() else {}
    out = {"business": (brief.get("business") or {}).get("name") or bname, "base_url": base, "built_at": now(),
           "pages_crawled": len([h for h in htmls if h]), "source_urls": urls,
           "site_settings": {k: ss.get(k) for k in ("businessName", "phone", "email", "contactEmail", "hours", "serviceCities", "profiles", "locality", "founderName", "founderRole", "footerBlurb")},
           "facts": facts}
    write_json(rd / "facts.json", out)
    trace(run_id, "facts", "built", f"{len(facts)} facts from {out['pages_crawled']} live pages + site-settings + services REST",
          "runs/%s/facts.json" % run_id, 0.0, int((__import__('time').monotonic() - t0) * 1000))
    return out


def _json(url: str):
    try:
        return json.loads(get(url))
    except Exception:
        return None


def _safe(fn, *a):
    try:
        return fn(*a)
    except Exception:
        return None


def load_facts(run_id: str) -> dict:
    return read_json(run_dir(run_id) / "facts.json")
