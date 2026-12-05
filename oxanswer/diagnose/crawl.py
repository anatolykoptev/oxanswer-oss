"""Crawlability of the target domain for AI retrieval, and a page inventory.

Everything here is a plain HTTP GET with no JavaScript: that is what most retrieval fetchers
(OAI-SearchBot, ChatGPT-User, Claude-SearchBot, PerplexityBot) do, so what this sees is what they see.
"""
from __future__ import annotations

import re
import subprocess
import time
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import urljoin, urlparse

import httpx

from . import robots, schema

BROWSER_UA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"
# Representative bot user-agents, to catch edge/WAF blocks that robots.txt does not show.
BOT_UAS = {
    "OAI-SearchBot": "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot",
    "ChatGPT-User": "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot",
    "ClaudeBot": "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)",
    "PerplexityBot": "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)",
    "Bingbot": "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm) Chrome/116.0.1938.76 Safari/537.36",
}


def client() -> httpx.Client:
    return httpx.Client(follow_redirects=True, timeout=20, headers={"User-Agent": BROWSER_UA,
                        "Accept-Encoding": "gzip"})


def get(c: httpx.Client, url: str, ua: str | None = None) -> dict:
    """GET with timing. Never raises: failures come back as status 0 + error."""
    t0 = time.monotonic()
    try:
        r = c.get(url, headers={"User-Agent": ua} if ua else None)
        return {"url": str(r.url), "status": r.status_code, "text": r.text,
                "headers": {k.lower(): v for k, v in r.headers.items()}, "bytes": len(r.content),
                "ms": int((time.monotonic() - t0) * 1000),
                "ttfb_ms": int(r.elapsed.total_seconds() * 1000)}
    except httpx.HTTPError as e:
        return {"url": url, "status": 0, "text": "", "headers": {}, "bytes": 0, "error": type(e).__name__,
                "ms": int((time.monotonic() - t0) * 1000), "ttfb_ms": None}


def sitemap_urls(c: httpx.Client, url: str, depth: int = 0, seen: set[str] | None = None) -> list[str]:
    seen = seen if seen is not None else set()
    if url in seen or depth > 2:
        return []
    seen.add(url)
    r = get(c, url)
    if r["status"] != 200:
        return []
    locs = re.findall(r"<loc>\s*([^<\s]+)\s*</loc>", r["text"])
    if "<sitemapindex" in r["text"]:
        out: list[str] = []
        for loc in locs:
            out.extend(sitemap_urls(c, loc, depth + 1, seen))
        return out
    return locs


def bing_site_query(domain: str) -> dict:
    """HEURISTIC: does `site:<domain>` return the domain on Bing-backed search via go-search (mcpx)?
    Returns {"bing_indexed": bool|None, "note": str}. None = could not check."""
    try:
        r = subprocess.run(["mcpx", "call", "search", "raw_web_search", f"query=site:{domain}", "limit=10",
                            "--jq", "[.results[]?.url]"], capture_output=True, text=True, timeout=45)
    except (OSError, subprocess.TimeoutExpired) as e:
        return {"bing_indexed": None, "note": f"site: query not run ({type(e).__name__})"}
    if r.returncode != 0:
        return {"bing_indexed": None, "note": f"site: query failed (mcpx exit {r.returncode})"}
    urls = re.findall(r'"(https?://[^"]+)"', r.stdout)
    hits = [u for u in urls if domain in urlparse(u).netloc]
    return {"bing_indexed": bool(hits), "note": f"heuristic: site:{domain} via go-search returned {len(hits)}/{len(urls)} urls on the domain"}


def _group_sample(urls: list[str], domain: str, n_per_group: int = 2) -> list[str]:
    """Pick a spread of key pages: home + a few of each first-path-segment group."""
    groups: dict[str, list[str]] = {}
    for u in urls:
        seg = urlparse(u).path.strip("/").split("/")[0]
        groups.setdefault(seg, []).append(u)
    sample = [f"https://{domain}/"]
    for seg, us in groups.items():
        if seg:
            sample.extend(us[:n_per_group])
    return list(dict.fromkeys(sample))


def inspect_page(c: httpx.Client, url: str) -> dict:
    r = get(c, url)
    info = schema.analyze_html(r["text"]) if r["status"] == 200 else {}
    info.pop("text_excerpt", None)
    info.pop("anchors", None)
    return {"url": url, "status": r["status"], "bytes": r["bytes"], "ttfb_ms": r["ttfb_ms"], "total_ms": r["ms"],
            "content_encoding": r["headers"].get("content-encoding"), "cache_control": r["headers"].get("cache-control"),
            **info}


def crawl_domain(domain: str, check_bing: bool = True) -> dict:
    """Full crawlability report. Shape: contract `crawlability` keys + `details`."""
    base = f"https://{domain}"
    with client() as c:
        rb = get(c, f"{base}/robots.txt")
        robots_text = rb["text"] if rb["status"] == 200 and "html" not in rb["headers"].get("content-type", "") else None
        sm_decl = robots.sitemaps(robots_text)
        llms = get(c, f"{base}/llms.txt")
        llms_full = get(c, f"{base}/llms-full.txt")
        sm_root = sm_decl[0] if sm_decl else f"{base}/sitemap.xml"
        urls = sitemap_urls(c, sm_root)
        sample = _group_sample(urls, domain)
        # bot reachability on home (edge blocks)
        reach = {}
        for bot, ua in BOT_UAS.items():
            rr = get(c, f"{base}/", ua)
            reach[bot] = {"status": rr["status"], "bytes": rr["bytes"]}
        with ThreadPoolExecutor(6) as ex:
            pages = list(ex.map(lambda u: inspect_page(c, u), sample))

    sample_paths = [urlparse(u).path or "/" for u in sample]
    rob = robots.evaluate(robots_text, sample_paths)
    is_llms = llms["status"] == 200 and "html" not in llms["headers"].get("content-type", "") and len(llms["text"]) > 20
    is_full = llms_full["status"] == 200 and "html" not in llms_full["headers"].get("content-type", "") and len(llms_full["text"]) > 20
    ok_pages = [p for p in pages if p["status"] == 200]
    all_types: dict[str, None] = {}
    for p in ok_pages:
        for t in p.get("schema_types", []):
            all_types.setdefault(t, None)
    no_js_ok = [p for p in ok_pages if p.get("words", 0) >= 150 and p.get("h1")]
    heavy = [p["url"] for p in ok_pages if p["bytes"] > 400_000]
    bing = bing_site_query(domain) if check_bing else {"bing_indexed": None, "note": "not checked"}
    return {
        "robots_ai_bots": rob["status"],
        "llms_txt": bool(is_llms),
        "sitemap": bool(urls),
        "bing_indexed": bing["bing_indexed"],
        "schema_types": list(all_types),
        "details": {
            "robots_txt": {"status": rb["status"], "bytes": rb["bytes"], "bots": rob["details"]},
            "llms_txt": {"status": llms["status"], "bytes": len(llms["text"]) if is_llms else 0,
                         "links": len(re.findall(r"\]\(https?://", llms["text"])) if is_llms else 0},
            "llms_full_txt": {"present": bool(is_full), "status": llms_full["status"]},
            "sitemap": {"url": sm_root, "declared_in_robots": bool(sm_decl), "urls": len(urls)},
            "bing": bing,
            "bot_reachability_home": reach,
            "render_without_js": {
                "pages_sampled": len(ok_pages), "pages_with_main_text_and_h1": len(no_js_ok),
                "js_only_suspects": [p["url"] for p in ok_pages if p.get("js_only_suspect")],
                "verdict": "main text present in raw HTML" if ok_pages and len(no_js_ok) == len(ok_pages) else "some pages thin or JS-dependent",
            },
            "page_speed": {
                "median_ttfb_ms": sorted(p["ttfb_ms"] for p in ok_pages if p["ttfb_ms"] is not None)[len(ok_pages) // 2] if ok_pages else None,
                "compressed": all(p["content_encoding"] for p in ok_pages) if ok_pages else None,
                "html_over_400kb": heavy,
            },
            "schema_by_page": [{"url": p["url"], "types": p.get("schema_types", []), "words": p.get("words"),
                                "jsonld_unparsable": p.get("jsonld_unparsable")} for p in ok_pages],
            "pages_failed": [{"url": p["url"], "status": p["status"]} for p in pages if p["status"] != 200],
            "sampled_urls": len(sample),
        },
    }


def inventory(domain: str, workers: int = 8) -> list[dict]:
    """Every sitemap URL on the target: title, h1, h2s, words, schema, facts flags (for coverage mapping)."""
    with client() as c:
        rb = get(c, f"https://{domain}/robots.txt")
        sm = robots.sitemaps(rb["text"] if rb["status"] == 200 else None)
        urls = sitemap_urls(c, sm[0] if sm else f"https://{domain}/sitemap.xml")
        with ThreadPoolExecutor(workers) as ex:
            return list(ex.map(lambda u: inspect_page(c, u), urls))


def fetch_profile(url: str) -> dict:
    """One external page (competitor / cited source) -> compact profile + text excerpt, for the LLM.

    Served by ox-browser (stealth fetch, then JS-rendering read) with plain HTTP as fallback; the profile
    records which fetcher served it. The target's own site is NOT fetched this way: crawlability there must
    show what a basic fetcher sees (see crawl_domain)."""
    from ..common import web
    h = web.fetch_html(url, respect_robots=True)
    fetchers = [h["fetcher"]]
    p: dict = {}
    if h.get("ok") and h.get("html"):
        p = schema.analyze_html(h["html"])
    if not p or p.get("words", 0) < 120:  # blocked, thin or JS shell: let ox-browser render it
        r = web.read(url, max_length=12000, respect_robots=True)
        fetchers.append(r["fetcher"])
        if r.get("ok") and r.get("text") and len(r["text"].split()) > p.get("words", 0):
            p = {**p, "title": p.get("title") or r.get("title", ""), "words": len(r["text"].split()),
                 "text_excerpt": r["text"][:3500], "full_text": r["text"][:12000], "h1": p.get("h1", []), "h2": p.get("h2", []),
                 "schema_types": p.get("schema_types", []), "prices": sorted(set(schema._PRICE.findall(r["text"])))[:8],
                 "has_phone": bool(schema._PHONE.search(r["text"])), "mentions_reviews": "review" in r["text"].lower(),
                 "mentions_warranty": "warranty" in r["text"].lower(), "mentions_lead_time": p.get("mentions_lead_time", False)}
    if not p or not p.get("words"):
        err = h.get("error") or (f"HTTP {h.get('status')}" if h.get("status") else "no content")
        return {"url": url, "status": h.get("status") or 0, "error": err, "fetchers": fetchers}
    p["url"], p["status"], p["fetchers"] = url, 200, fetchers
    p["fetched_at"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    p.setdefault("full_text", p.get("text_excerpt", ""))
    p["fetcher"] = fetchers[-1] if len(fetchers) > 1 and p.get("full_text") else fetchers[0]
    p["listing_links"] = schema.listing_links(p.pop("anchors", []), url)
    return p
