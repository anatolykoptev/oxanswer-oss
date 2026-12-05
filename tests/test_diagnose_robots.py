from oxanswer.diagnose import robots

ACME = """User-agent: *
Disallow: /admin/
Disallow: /api/
Allow: /api/media/file/
Sitemap: https://acme-garage.test/sitemap.xml
"""

BLOCKY = """# block training, allow search
User-agent: GPTBot
Disallow: /

User-agent: ClaudeBot
User-agent: Google-Extended
Disallow: /

User-agent: OAI-SearchBot
Allow: /
Disallow: /private/

User-agent: *
Disallow: /
"""


def test_wildcard_group_allows_everything_but_admin():
    r = robots.evaluate(ACME, ["/", "/services/x", "/admin/x"])
    assert set(r["status"]) == set(robots.AI_BOTS)
    assert all(v == "allowed" for v in r["status"].values())
    assert r["details"]["GPTBot"]["blocked_paths"] == ["/admin/x"]


def test_named_group_beats_wildcard_and_stacked_agents_share_rules():
    s = robots.evaluate(BLOCKY, ["/", "/private/a"])["status"]
    assert s["GPTBot"] == "blocked"
    assert s["ClaudeBot"] == "blocked" and s["Google-Extended"] == "blocked"  # stacked user-agent lines
    assert s["OAI-SearchBot"] == "allowed"  # own group overrides `*` Disallow: /
    assert s["PerplexityBot"] == "blocked"  # falls to `*`


def test_partial_block_reported_per_path():
    d = robots.evaluate(BLOCKY, ["/", "/private/a"])["details"]
    assert d["OAI-SearchBot"]["blocked_paths"] == ["/private/a"]


def test_longest_match_wins_and_allow_wins_tie():
    g = robots.parse("User-agent: *\nDisallow: /api/\nAllow: /api/media/file/\nDisallow: /x\nAllow: /x\n")
    assert robots.is_allowed(g, "ChatGPT-User", "/api/media/file/a.png")[0]
    assert not robots.is_allowed(g, "ChatGPT-User", "/api/other")[0]
    assert robots.is_allowed(g, "ChatGPT-User", "/x")[0]


def test_wildcards_and_end_anchor():
    g = robots.parse("User-agent: *\nDisallow: /*.pdf$\nDisallow: /tmp*/\n")
    assert not robots.is_allowed(g, "Bingbot", "/a/b.pdf")[0]
    assert robots.is_allowed(g, "Bingbot", "/a/b.pdf?x=1")[0]
    assert not robots.is_allowed(g, "Bingbot", "/tmp123/")[0]


def test_empty_disallow_allows_and_case_insensitive_agent():
    g = robots.parse("user-agent: gptbot\ndisallow:\n\nuser-agent: *\nDisallow: /")
    assert robots.is_allowed(g, "GPTBot", "/")[0]
    assert not robots.is_allowed(g, "ClaudeBot", "/")[0]


def test_unreachable_robots_is_unknown_and_no_robots_means_open():
    assert set(robots.evaluate(None)["status"].values()) == {"unknown"}
    assert set(robots.evaluate("")["status"].values()) == {"allowed"}


def test_sitemaps():
    assert robots.sitemaps(ACME) == ["https://acme-garage.test/sitemap.xml"]
    assert robots.sitemaps(None) == []
