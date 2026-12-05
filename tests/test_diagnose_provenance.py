from oxanswer.common import web
from oxanswer.diagnose import partners, provenance

PROFILES = {
    "https://c.test/rates": {"status": 200, "fetched_at": "2026-12-04T20:00:00Z",
                             "text_excerpt": "Module coding from $190.\nSame-day  service in Santa Clara — warranty included."},
    "https://c.test/down": {"status": 403},
}


def test_quote_must_appear_verbatim_in_fetched_text():
    items = [{"url": "https://c.test/rates", "quote": "Module coding from $190."},
             {"url": "https://c.test/rates", "quote": "same-day service in santa clara - warranty included"},  # whitespace/case/dash tolerant
             {"url": "https://c.test/rates", "quote": "Lifetime warranty on every module"},  # invented
             {"url": "https://c.test/down", "quote": "anything at all here"},  # page never fetched
             {"url": "https://unknown.test/", "quote": "anything at all here"}]
    ok, rejected = provenance.check(items, PROFILES)
    assert [e["quote"] for e in ok] == ["Module coding from $190.", "same-day service in santa clara - warranty included"]
    assert rejected == 3 and ok[0]["fetched_at"] == "2026-12-04T20:00:00Z" and ok[0]["source_kind"] == "cited_source"


def test_too_short_quote_is_rejected():
    assert provenance.check([{"url": "https://c.test/rates", "quote": "$190"}], PROFILES)[1] == 1


def test_rank_sources_skips_target_competitor_sites_and_engine_plumbing():
    brief = {"business": {"name": "OxDrum", "domain": "oxdrum.com"}}
    ans = [{"query_id": "O1", "brands_named": ["AV Land", "Party Co"], "cited_urls": ["https://av.land/x", "https://partyslate.com/a", "https://oxdrum.com/", "https://www.google.com/maps"]},
           {"query_id": "O2", "brands_named": ["AV Land"], "cited_urls": ["https://partyslate.com/b", "https://partyslate.com/a"]}]
    rows = {r["domain"]: r for r in partners.rank_sources(brief, ans)}
    assert set(rows) == {"av.land", "partyslate.com"}
    assert rows["av.land"]["looks_like_competitor_site"] and not rows["partyslate.com"]["looks_like_competitor_site"]
    assert rows["partyslate.com"]["citations"] == 3 and rows["partyslate.com"]["query_ids"] == ["O1", "O2"]


def test_web_falls_back_to_plain_http_and_names_the_fetcher(monkeypatch):
    monkeypatch.setattr(web, "_wowa", lambda tool, args: None)  # ox-browser unavailable
    monkeypatch.setattr(web, "_plain", lambda url, as_html: {"url": url, "ok": True, "status": 200, "title": "", "fetcher": "httpx", "html" if as_html else "text": "<p>hi</p>"})
    assert web.read("https://x.test/")["fetcher"] == "httpx"
    assert web.fetch_html("https://x.test/")["fetcher"] == "httpx"


def test_web_prefers_ox_browser_and_reads_json_envelope(monkeypatch):
    calls = []
    def fake(tool, args):
        calls.append((tool, args["format"] if "format" in args else None))
        return '{"title":"T","content":"' + ("word " * 200) + '"}' if tool == "read" else '{"status":200,"body":"<html>x</html>"}'
    monkeypatch.setattr(web, "_wowa", fake)
    r = web.read("https://x.test/")
    assert r["fetcher"] == "wowa:read" and r["title"] == "T" and len(r["text"]) > 600
    assert web.fetch_html("https://x.test/")["fetcher"] == "wowa:fetch"
    assert ("read", "text") in calls
